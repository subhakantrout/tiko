package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
	"candle/pine"
)

// Taking a script from a link: a raw Pine file's, a GitHub file's, or a
// GitHub Gist's. What comes opens in the editor, which shows its name, its
// code and whether it runs, to be saved and put on the chart from there.

// maxScriptBytes is the most a fetched script may hold.
const maxScriptBytes = 1 << 20

// scriptImport is the dialog that takes a script from a link.
type scriptImport struct {
	Open     bool
	URL      string
	Busy     bool
	Err      string
	fromList bool // opened from the indicator list, which it goes back to as it closes
	rev      int  // bumped by each change the dialog shows
	gen      int  // the fetch the dialog waits for
	cancel   context.CancelFunc
}

// scriptFetcher fetches scripts from links, refusing all but http and https
// and hosts on this machine's network.
type scriptFetcher struct {
	HTTP    *http.Client
	GistAPI string                                                   // "https://api.github.com/gists/"
	lookup  func(ctx context.Context, host string) ([]net.IP, error) // nil: the system's
}

var (
	cgnatPrefix = netip.MustParsePrefix("100.64.0.0/10")
	gistIDRe    = regexp.MustCompile(`^[0-9A-Za-z]+$`)
)

func isBlockedIP(ip net.IP) bool {
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return true
	}
	addr = addr.Unmap()
	return addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() || addr.IsUnspecified() || addr.IsMulticast() ||
		cgnatPrefix.Contains(addr)
}

func safeOutboundTransport(lookup func(context.Context, string) ([]net.IP, error)) *http.Transport {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		var ips []net.IP
		if lookup != nil {
			ips, err = lookup(ctx, host)
		} else {
			res, lerr := net.DefaultResolver.LookupIPAddr(ctx, host)
			err = lerr
			for _, ipAddr := range res {
				ips = append(ips, ipAddr.IP)
			}
		}
		if err != nil {
			return nil, err
		}
		if len(ips) == 0 {
			return nil, errors.New(lang.T("Cannot import from this machine or its local network"))
		}
		for _, ip := range ips {
			if isBlockedIP(ip) {
				return nil, errors.New(lang.T("Cannot import from this machine or its local network"))
			}
		}
		// Connect strictly to the validated IP so DNS rebinding cannot redirect it.
		var lastErr error
		for _, ip := range ips {
			conn, derr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if derr == nil {
				return conn, nil
			}
			lastErr = derr
		}
		return nil, lastErr
	}
	return tr
}

func newScriptFetcher() *scriptFetcher {
	f := &scriptFetcher{GistAPI: "https://api.github.com/gists/"}
	f.HTTP = &http.Client{
		Timeout:   15 * time.Second,
		Transport: safeOutboundTransport(nil),
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New(lang.T("Too many redirects"))
			}
			return f.allowed(req.Context(), req.URL)
		},
	}
	return f
}

// allowed refuses a link that is not http or https, or whose host is this
// machine or on its network.
func (f *scriptFetcher) allowed(ctx context.Context, u *url.URL) error {
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	if (scheme != "http" && scheme != "https") || host == "" {
		return errors.New(lang.T("Only http or https links can be imported"))
	}
	lookup := f.lookup
	if lookup == nil {
		lookup = func(ctx context.Context, host string) ([]net.IP, error) {
			return net.DefaultResolver.LookupIP(ctx, "ip", host)
		}
	}
	ips, err := lookup(ctx, host)
	if err != nil {
		return err
	}
	if len(ips) == 0 {
		return errors.New(lang.T("Cannot import from this machine or its local network"))
	}
	for _, ip := range ips {
		if isBlockedIP(ip) {
			return errors.New(lang.T("Cannot import from this machine or its local network"))
		}
	}
	return nil
}

// fetch is the script at link, and the name of the file it came from.
func (f *scriptFetcher) fetch(ctx context.Context, link string) (src, name string, err error) {
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil {
		return "", "", errors.New(lang.T("The link is malformed"))
	}
	switch strings.ToLower(u.Hostname()) {
	case "gist.github.com":
		return f.gist(ctx, u)
	case "github.com": // a file's page: its raw text
		if parts := strings.SplitN(strings.Trim(u.Path, "/"), "/", 5); len(parts) == 5 && parts[2] == "blob" {
			u = &url.URL{Scheme: "https", Host: "raw.githubusercontent.com", Path: "/" + strings.Join([]string{parts[0], parts[1], parts[3], parts[4]}, "/")}
		}
	}
	body, err := f.get(ctx, u)
	return body, path.Base(u.Path), err
}

// gist is the Pine file of the Gist at u: the one its #file- anchor names,
// else the first ending in .pine, else its first.
func (f *scriptFetcher) gist(ctx context.Context, u *url.URL) (string, string, error) {
	id := path.Base(strings.TrimSuffix(u.Path, "/"))
	if id == "" || id == "." || id == "/" || !gistIDRe.MatchString(id) {
		return "", "", errors.New(lang.T("The link has no Gist ID"))
	}
	api, err := url.Parse(f.GistAPI + id)
	if err != nil {
		return "", "", err
	}
	body, err := f.get(ctx, api)
	if err != nil {
		return "", "", err
	}
	var g struct {
		Files map[string]struct {
			Filename  string `json:"filename"`
			RawURL    string `json:"raw_url"`
			Content   string `json:"content"`
			Truncated bool   `json:"truncated"`
		} `json:"files"`
	}
	if err := json.Unmarshal([]byte(body), &g); err != nil || len(g.Files) == 0 {
		return "", "", errors.New(lang.T("This Gist has no files"))
	}
	names := make([]string, 0, len(g.Files))
	for n := range g.Files {
		names = append(names, n)
	}
	slices.Sort(names)
	pick := names[0]
	anchor := strings.TrimPrefix(u.Fragment, "file-")
	for _, n := range slices.Backward(names) {
		if strings.HasSuffix(strings.ToLower(n), ".pine") {
			pick = n
		}
	}
	for _, n := range names {
		if anchor != "" && gistAnchor(n) == anchor {
			pick = n
		}
	}
	file := g.Files[pick]
	if !file.Truncated && file.Content != "" {
		return file.Content, pick, nil
	}
	raw, err := url.Parse(file.RawURL)
	if err != nil {
		return "", "", err
	}
	src, err := f.get(ctx, raw)
	return src, pick, err
}

// gistAnchor is how a Gist's page names a file in its #file- anchors.
func gistAnchor(name string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, strings.ToLower(name))
}

// get is the text at u: refused when it is too big, a web page or not text.
func (f *scriptFetcher) get(ctx context.Context, u *url.URL) (string, error) {
	if err := f.allowed(ctx, u); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Tiko")
	res, err := f.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", errors.New(lang.F("The link did not open: %s", res.Status))
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxScriptBytes+1))
	if err != nil {
		return "", err
	}
	if len(data) > maxScriptBytes {
		return "", errors.New(lang.T("Over 1 MB: that is not a Pine script"))
	}
	text := strings.TrimSpace(string(data))
	mt, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if mt == "text/html" || strings.HasPrefix(strings.ToLower(text), "<!doctype") || strings.HasPrefix(strings.ToLower(text), "<html") {
		return "", errors.New(lang.T("This link opens a web page, not a script: use a raw link or a Gist link"))
	}
	if !utf8.ValidString(text) {
		return "", errors.New(lang.T("The link's content is not text"))
	}
	return text, nil
}

func (a *application) openScriptImport() {
	defer a.publishUI()
	a.urlImport = scriptImport{Open: true, fromList: a.indList, rev: a.urlImport.rev + 1, gen: a.urlImport.gen}
	a.indList = false
}

func (a *application) closeScriptImport() {
	defer a.publishUI()
	if a.urlImport.cancel != nil {
		a.urlImport.cancel()
		a.urlImport.cancel = nil
	}
	a.indList = a.urlImport.fromList
	a.urlImport.Open = false
	a.urlImport.Busy = false
	a.urlImport.gen++
}

// fetchScript takes the script at the dialog's link and opens it in the
// editor.
func (a *application) fetchScript() {
	defer a.publishUI()
	im := &a.urlImport
	link := strings.TrimSpace(im.URL)
	if link == "" || im.Busy {
		return
	}
	if im.cancel != nil {
		im.cancel()
	}
	ctx, cancel := context.WithCancel(a.lifecycleCtx())
	im.cancel = cancel
	im.gen++
	im.Busy, im.Err = true, ""
	im.rev++
	gen, fetcher := im.gen, a.scripts
	a.spawn(func() {
		src, name, err := fetcher.fetch(ctx, link)
		a.post(func() {
			if !im.Open || im.gen != gen {
				return
			}
			defer a.publishUI()
			im.Busy = false
			im.cancel = nil
			im.rev++
			if err != nil {
				im.Err = err.Error()
				return
			}
			title := strings.TrimSuffix(name, ".pine")
			if s, err := pine.Compile(src); err == nil {
				title = s.Title
			}
			fromList := im.fromList
			im.Open = false
			a.indList = fromList
			a.openEditor("", src+"\n")
			msg := lang.F("Fetched \"%s\": look over the code, then save", title)
			if tab := a.ed.cur(); tab != nil {
				tab.message = msg
				a.ed.syncActive()
				a.ed.rev++
			} else {
				a.ed.message = msg
			}
		})
	})
}

func (a *application) scriptImportDialog(t *ui.Theme, k palette) {
	if !a.urlImport.Open {
		return
	}
	closeIt := a.closeScriptImport
	dialogBase(&a.urlImport.Open, func(backdrop, panel ui.Element) {
		backdrop.Style(mygostyle.Background(mygostyle.RGBA(0, 0, 0, 0.45)))
		panel.Style(mygostyle.Width(560), mygostyle.Radius(10), mygostyle.Background(k.bg), mygostyle.BorderWidth(1), mygostyle.BorderColor(k.line), mygostyle.Shadow(mygostyle.BoxShadow{Y: 12, Blur: 40, Color: mygostyle.RGBA(0, 0, 0, 0.35)})).Label(lang.T("Import from URL / Gist"))
		ui.Column().Style(mygostyle.Width(mygostyle.Fill)).Children(func() {
			dialogHeader(t, k, "Import from URL / Gist", "Close import", closeIt)
			ui.DynamicOn(modelValue(a, func() int { return a.urlImport.rev }).Get, func(int) { a.scriptImportBody(t, k) })
		})
	}, closeIt)
}

func (a *application) scriptImportBody(t *ui.Theme, k palette) {
	im := &a.urlImport
	ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(0, 24, 20, 24), mygostyle.Gap(12)).Children(func() {
		ui.Text(lang.T("Paste a Pine script's raw link, a GitHub file link or a Gist link. It opens in the editor, to look over before saving.")).Style(mygostyle.FontSize(12), mygostyle.TextColor(t.TextMuted), mygostyle.Width(mygostyle.Fill))
		ui.Row().Style(mygostyle.Gap(8), mygostyle.Width(mygostyle.Fill), mygostyle.Align(mygostyle.Center)).Children(func() {
			link := ui.NewSignal(im.URL)
			in := ui.TextInput(link).OnChange(func() { im.URL = link.Peek() }).Placeholder("https://gist.github.com/…")
			in.Key("script-url").Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Height(32), mygostyle.FontSize(12.5), mygostyle.Background(k.field)).Label(lang.T("Script link"))
			in.OnSubmit(a.fetchScript)
			label := lang.T("Fetch")
			if im.Busy {
				label = lang.T("Fetching…")
			}
			ui.PrimaryButton(label).Key("script-fetch").Label(lang.T("Fetch script")).OnClick(a.fetchScript)
		})
		if im.Err != "" {
			ui.Text(im.Err).Key("script-url-error").Style(mygostyle.FontSize(12), mygostyle.TextColor(k.down), mygostyle.Width(mygostyle.Fill))
		}
	})
}

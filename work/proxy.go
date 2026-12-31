package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
	"candle/market"
)

// proxySettings are the app's own proxy, Mode "" for the system's. It is
// this machine's: no export has it, and the sync folder only sealed.
type proxySettings struct {
	Mode string `json:",omitempty"` // "http", "https" or "socks5"
	Host string `json:",omitempty"`
	Port string `json:",omitempty"`
	User string `json:",omitempty"`
	// Pass is kept in the system's vault where there is one, as TqPass is:
	// in the file PassIn names it, Pass blank.
	Pass   string `json:",omitempty"`
	PassIn string `json:",omitempty"`
}

var proxyModes = []option{{"", "System"}, {"http", "HTTP"}, {"https", "HTTPS"}, {"socks5", "SOCKS5"}}

// url is the proxy to go through, nil for the system's.
func (p proxySettings) url() (*url.URL, error) {
	switch p.Mode {
	case "":
		return nil, nil
	case "http", "https", "socks5":
	default:
		return nil, errors.New(lang.T("Unsupported proxy type"))
	}
	host := strings.Trim(strings.TrimSpace(p.Host), "[]")
	if host == "" || strings.ContainsAny(host, "/@ ") {
		return nil, errors.New(lang.T("The host is a name or an IP only, such as 127.0.0.1"))
	}
	port, err := strconv.Atoi(strings.TrimSpace(p.Port))
	if err != nil || port < 1 || port > 65535 {
		return nil, errors.New(lang.T("The port is a number from 1 to 65535"))
	}
	u := &url.URL{Scheme: p.Mode, Host: net.JoinHostPort(host, strconv.Itoa(port))}
	if p.User != "" {
		u.User = url.UserPassword(p.User, p.Pass)
	}
	return u, nil
}

// applyProxy goes through the proxy of the settings from now on; one that
// cannot be is told, the system's taking its place.
func (a *application) applyProxy() {
	u, err := a.set.Proxy.url()
	if err != nil {
		a.notify(lang.F("Invalid proxy settings, following the system for now: %s", err.Error()), "")
	}
	market.SetProxy(u)
}

// reconnect has all that streams connect again, as through a new proxy.
func (a *application) reconnect() {
	var open []*cell
	for _, c := range a.allCells() {
		if c.share != nil {
			open = append(open, c)
		}
	}
	for _, c := range open { // all first: a feed goes with the last chart on it
		a.on(c, a.park)
	}
	for _, c := range open {
		a.on(c, func() { a.open(c.symbol, c.interval) })
	}
	for sym, f := range a.books {
		f.stop()
		delete(a.books, sym)
	}
	for sym, f := range a.liqs {
		f.stop()
		delete(a.liqs, sym)
	}
	a.syncBooks()
	a.syncLiqs()
	a.watchQuotes()
	a.loadAll()
	a.loadPerps()
	a.loadExchanges()
	a.loadStocks()
}

// proxyTest is the settings' 测试连接: gen tells its answers apart.
type proxyTest struct {
	gen     int
	running bool
	ok      bool
	text    string
}

// proxyTestURL answers from anywhere, so that what fails is the proxy.
var proxyTestURL = "https://data-api.binance.vision/api/v3/ping"

func (a *application) testProxy() {
	t := &a.proxyTest
	t.gen++
	gen := t.gen
	u, err := a.set.Proxy.url()
	if err != nil {
		t.running, t.ok, t.text = false, false, err.Error()
		return
	}
	t.running, t.ok, t.text = true, false, lang.T("Connecting…")
	a.spawn(func() {
		took, err := tryProxy(u)
		a.post(func() {
			if t.gen != gen {
				return
			}
			t.running, t.ok = false, err == nil
			if err != nil {
				t.text = proxyErrText(err)
			} else {
				t.text = lang.F("Connected in %d ms", took.Milliseconds())
			}
		})
	})
}

// tryProxy asks for proxyTestURL through u, the system's proxy for nil.
func tryProxy(u *url.URL) (time.Duration, error) {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	defer tr.CloseIdleConnections()
	tr.Proxy = market.SystemProxy
	if u != nil {
		tr.Proxy = http.ProxyURL(u)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, proxyTestURL, nil)
	if err != nil {
		return 0, err
	}
	began := time.Now()
	res, err := tr.RoundTrip(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	io.Copy(io.Discard, io.LimitReader(res.Body, 1<<16))
	if res.StatusCode == http.StatusProxyAuthRequired {
		return 0, errors.New(http.StatusText(res.StatusCode))
	}
	if res.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("HTTP %s", res.Status)
	}
	return time.Since(began), nil
}

// proxyErrText is why the test failed, in the user's words.
func proxyErrText(err error) string {
	text := err.Error()
	var dns *net.DNSError
	var netErr net.Error
	switch {
	case strings.Contains(text, http.StatusText(http.StatusProxyAuthRequired)),
		strings.Contains(text, "username/password authentication failed"),
		strings.Contains(text, "no acceptable authentication methods"):
		return lang.T("The proxy asks for a login: check the username and password")
	case errors.As(err, &dns):
		return lang.F("Host %s not found", dns.Name)
	case strings.Contains(text, "refused"):
		return lang.T("Cannot reach the proxy: check the host and port, and that the proxy is running")
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		return lang.T("Timed out: no answer in 10 seconds")
	case strings.Contains(text, "first record does not look like a TLS handshake"),
		strings.Contains(text, "proxyconnect") && (strings.Contains(text, "reset by peer") || strings.HasSuffix(text, "EOF")),
		strings.Contains(text, "malformed HTTP response"),
		strings.Contains(text, "unexpected protocol version"):
		return lang.T("Wrong proxy type: try HTTP or SOCKS5")
	}
	return lang.F("Connection failed: %s", shorten(text, 160))
}

// networkPage is the app's own proxy, and the mail account.
func (a *application) networkPage(t *ui.Theme, k palette) {
	p := &a.set.Proxy
	field := func(label, key, hint string, value *string, password bool) {
		row(label, func() {
			text := ui.NewSignal(*value)
			ui.TextInput(text).OnChange(func() { *value = text.Peek() }).Password(password).Placeholder(hint).Key(key).
				Style(s.Grow(1), s.MinWidth(0), s.Height(32), s.FontSize(13), s.Background(k.field)).Label(lang.T(label))
		})
	}
	section(t, "Proxy")
	sectionNote(t, "Market data, trading, alerts and updates go through the proxy chosen here, as soon as you confirm, without a restart. Following the system uses its proxy or the HTTPS_PROXY environment variable.")
	ui.DynamicOn(modelValue(a, func() string { return p.Mode }).Get, func(mode string) {
		row("Proxy type", func() {
			a.dropdown("Proxy type", proxyModes, mode, func(v string) {
				p.Mode = v
				a.publishUI()
			})
		})
		if mode != "" {
			field("Host", "proxy-host", "127.0.0.1", &p.Host, false)
			field("Port", "proxy-port", "7890", &p.Port, false)
			field("Username", "proxy-user", lang.T("Leave blank if none"), &p.User, false)
			field("Password", "proxy-pass", lang.T("Leave blank if none"), &p.Pass, true)
		}
	})
	test := modelValue(a, func() proxyTest { return a.proxyTest })
	row("Connection", func() {
		ui.Button(lang.T("Test connection")).Key("proxy-test").Disabled(func() bool { return test.Get().running }).OnClick(func() {
			a.testProxy()
			a.publishUI()
		})
		ui.Text(func() string { return test.Get().text }).Style(s.FontSize(12), s.Grow(1), s.MinWidth(0), s.Padding(s.Pad(0, 0, 0, 10).Logical()), s.TextColor(func() s.Color {
			switch r := test.Get(); {
			case r.running:
				return t.TextMuted
			case r.ok:
				return k.up
			}
			return k.down
		}))
	})
	rowHint(func() {
		where := "The password stays in this computer's settings file and is never exported. It syncs, encrypted, only with a sync password set."
		if vault != nil {
			where = "The password stays in the system's credential store and is never exported. It syncs, encrypted, only with a sync password set."
		}
		ui.Text(lang.T(where)).Style(s.FontSize(12), s.TextColor(t.TextMuted))
		ui.Text(lang.T("Not proxied: this computer's own addresses (MT5, the local API) and Tongdaxin quotes. PAC scripts and SOCKS4 are not supported.")).Style(s.FontSize(12), s.TextColor(t.TextMuted))
	})
	a.mailSection(t, k)
}

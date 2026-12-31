package main

import (
	"cmp"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
)

// mailSettings is the user's own mail account, which the alerts asked to go by
// mail are sent through. It is this machine's alone: no export has it.
//
// After hgfs7273-pixel's Android port of Tiko (MIT).
type mailSettings struct {
	Host string `json:",omitempty"`
	Port string `json:",omitempty"` // "" for 465
	User string `json:",omitempty"` // the address it is sent from
	// Pass is kept in the system's vault where there is one, as TqPass is.
	Pass   string `json:",omitempty"`
	PassIn string `json:",omitempty"`
	To     string `json:",omitempty"` // addresses, a comma between them; "" for User
}

func (m mailSettings) ready() bool { return m.Host != "" && m.User != "" }

// mailTest is the settings' 发送测试邮件: gen tells its answers apart.
type mailTest struct {
	gen     int
	running bool
	ok      bool
	text    string
}

// mailRoots checks a mail server's certificate; the tests have their own.
var mailRoots = &tls.Config{}

// sendMail sends a plain text through m's server, encrypted from the start on
// port 465, else once the server has agreed to it (STARTTLS). It sends nothing,
// the password least of all, to one that does not encrypt.
func sendMail(m mailSettings, subject, body string) error {
	from, err := mail.ParseAddress(strings.TrimSpace(m.User))
	if err != nil {
		return errors.New(lang.T("Enter the full email address, as name@example.com"))
	}
	to, err := mail.ParseAddressList(cmp.Or(strings.TrimSpace(strings.ReplaceAll(m.To, "，", ",")), from.Address))
	if err != nil {
		return errors.New(lang.T("A recipient's address is wrong. Put a comma between several"))
	}
	host, port := strings.TrimSpace(m.Host), cmp.Or(strings.TrimSpace(m.Port), "465")
	conf := mailRoots.Clone()
	conf.ServerName = host
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conn, err := (&net.Dialer{Timeout: 15 * time.Second}).DialContext(ctx, "tcp", net.JoinHostPort(host, port))
	if err != nil {
		return err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(30 * time.Second))
	if port == "465" {
		conn = tls.Client(conn, conf)
	}
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		return err
	}
	defer c.Close()
	if port != "465" {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return errors.New(lang.T("This port does not encrypt, so nothing was sent. Try 465 or 587"))
		}
		if err := c.StartTLS(conf); err != nil {
			return err
		}
	}
	if m.Pass != "" {
		if err := c.Auth(smtp.PlainAuth("", from.Address, m.Pass, host)); err != nil {
			return errors.New(lang.F("Could not sign in: %s. Many providers need an app password, not your usual one", shorten(err.Error(), 120)))
		}
	}
	if err := c.Mail(from.Address); err != nil {
		return err
	}
	var all []string
	for _, a := range to {
		if err := c.Rcpt(a.Address); err != nil {
			return err
		}
		all = append(all, a.String())
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "From: Tiko <%s>\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: base64\r\n\r\n",
		from.Address, strings.Join(all, ", "), mime.BEncoding.Encode("UTF-8", subject), time.Now().Format(time.RFC1123Z))
	for text := base64.StdEncoding.EncodeToString([]byte(body)); text != ""; {
		n := min(len(text), 76)
		fmt.Fprintf(w, "%s\r\n", text[:n])
		text = text[n:]
	}
	if err := w.Close(); err != nil {
		return err
	}
	c.Quit() // it is sent, whatever the server says to this
	return nil
}

// mailAlert sends an alert that fired by mail, and says so if it could not.
func (a *application) mailAlert(text, msg string) {
	if !a.set.Mail.ready() {
		return
	}
	m, send, body := a.set.Mail, a.sendMail, text
	if msg != "" {
		body += "\n\n" + msg
	}
	a.spawn(func() {
		if err := send(m, "Tiko · "+text, body); err != nil {
			a.post(func() { a.notify(lang.F("The alert email was not sent: %s", shorten(err.Error(), 200)), "") })
		}
	})
}

func (a *application) testMail() {
	t := &a.mailTest
	t.gen++
	gen, m, send := t.gen, a.set.Mail, a.sendMail
	t.running, t.ok, t.text = true, false, lang.T("Sending…")
	subject, body := lang.T("Tiko test email"), lang.T("If you got this, alert emails are set up.")
	a.spawn(func() {
		err := send(m, subject, body)
		a.post(func() {
			if t.gen != gen {
				return
			}
			if t.running, t.ok, t.text = false, err == nil, lang.T("Sent. Check your inbox"); err != nil {
				t.text = lang.F("Not sent: %s", shorten(err.Error(), 200))
			}
			a.publishUI()
		})
	})
}

// mailSection is the mail account, on the settings' 网络 page.
func (a *application) mailSection(t *ui.Theme, k palette) {
	m := &a.set.Mail
	field := func(label, key, hint string, value *string, password bool) {
		row(label, func() {
			text := ui.NewSignal(*value)
			ui.TextInput(text).OnChange(func() { *value = text.Peek(); a.publishUI() }).Password(password).Placeholder(hint).Key(key).
				Style(s.Grow(1), s.MinWidth(0), s.Height(32), s.FontSize(13), s.Background(k.field)).Label(lang.T(label))
		})
	}
	section(t, "Alert email")
	sectionNote(t, "Once your mail account is set up, alerts can also notify you by email.")
	field("SMTP server", "mail-host", "smtp.gmail.com", &m.Host, false)
	field("SMTP port", "mail-port", "465", &m.Port, false)
	field("Email address", "mail-user", "name@example.com", &m.User, false)
	field("App password", "mail-pass", lang.T("An app password from your mail provider"), &m.Pass, true)
	field("Send to", "mail-to", lang.T("Leave empty to send to yourself"), &m.To, false)
	test := modelValue(a, func() mailTest { return a.mailTest })
	ready := modelValue(a, func() bool { return a.set.Mail.ready() })
	row("Try it", func() {
		ui.Button(lang.T("Send test email")).Key("mail-test").Disabled(func() bool { return test.Get().running || !ready.Get() }).OnClick(func() {
			a.testMail()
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
		where := "The password is kept in this device's settings file and never exported. It syncs, encrypted, only with a sync password set."
		if vault != nil {
			where = "The password is kept in the system's credential store and never exported. It syncs, encrypted, only with a sync password set."
		}
		ui.Text(lang.T(where)).Style(s.FontSize(12), s.TextColor(t.TextMuted))
		ui.Text(lang.T("Mail goes straight to the server, not through the proxy.")).Style(s.FontSize(12), s.TextColor(t.TextMuted))
	})
}

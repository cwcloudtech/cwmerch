package email

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

// SMTP is the second way of sending the emails, when no CWCloud API key is
// set (CWCloud always wins when both are configured): any mail server
// (OVH, Gmail, Brevo, the host's own...), with STARTTLS, implicit TLS (465)
// or neither.

// SMTP security modes.
const (
	SMTPStartTLS = "starttls"
	SMTPTLS      = "tls"
	SMTPNone     = "none"
)

// SMTPConfig is a mail server and its account.
type SMTPConfig struct {
	Host     string
	Port     int
	Username string
	Password string
	Security string // starttls (default), tls, none
	// From replaces the sender address when set (servers that only send
	// from their account's address)
	From string
}

// Configured tells whether the server is set.
func (c SMTPConfig) Configured() bool { return strings.TrimSpace(c.Host) != "" }

func (c SMTPConfig) port() int {
	if c.Port > 0 {
		return c.Port
	}
	if c.Security == SMTPTLS {
		return 465
	}
	return 587
}

const smtpTimeout = 20 * time.Second

// sendSMTP sends one email through the server.
func sendSMTP(ctx context.Context, c SMTPConfig, p request) error {
	from, err := mail.ParseAddress(p.From)
	if err != nil {
		return fmt.Errorf("invalid sender %q", p.From)
	}
	if c.From != "" {
		if from, err = mail.ParseAddress(c.From); err != nil {
			return fmt.Errorf("invalid sender %q", c.From)
		}
	}
	rcpts := []string{}
	for _, list := range []string{p.To, p.Cc, p.Bcc} {
		if strings.TrimSpace(list) == "" {
			continue
		}
		addrs, err := mail.ParseAddressList(list)
		if err != nil {
			return fmt.Errorf("invalid recipient %q", list)
		}
		for _, a := range addrs {
			rcpts = append(rcpts, a.Address)
		}
	}
	if len(rcpts) == 0 {
		return errors.New("no recipient")
	}
	msg, err := buildMessage(from, p)
	if err != nil {
		return err
	}
	host := strings.TrimSpace(c.Host)
	addr := net.JoinHostPort(host, strconv.Itoa(c.port()))
	timeout := smtpTimeout
	if len(p.Attachments) > 0 {
		timeout = attachmentsTimeout
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()
	dialer := &net.Dialer{}
	var conn net.Conn
	if c.Security == SMTPTLS {
		conn, err = (&tls.Dialer{NetDialer: dialer, Config: &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}}).DialContext(ctx, "tcp", addr)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return err
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	cl, err := smtp.NewClient(conn, host)
	if err != nil {
		conn.Close()
		return err
	}
	defer cl.Close()
	if err := cl.Hello("localhost"); err != nil {
		return err
	}
	if c.Security != SMTPTLS && c.Security != SMTPNone {
		if ok, _ := cl.Extension("STARTTLS"); !ok {
			return errors.New("the server does not offer STARTTLS (choose TLS or none)")
		}
		if err := cl.StartTLS(&tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}); err != nil {
			return err
		}
	}
	if c.Username != "" {
		if ok, _ := cl.Extension("AUTH"); !ok {
			return errors.New("the server does not accept authentication")
		}
		if err := cl.Auth(plainAuth{c.Username, c.Password, host}); err != nil {
			return err
		}
	}
	if err := cl.Mail(from.Address); err != nil {
		return err
	}
	for _, r := range rcpts {
		if err := cl.Rcpt(r); err != nil {
			return fmt.Errorf("%s: %w", r, err)
		}
	}
	w, err := cl.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return cl.Quit()
}

// plainAuth is PLAIN authentication, also over a connection the security
// mode "none" left in clear (net/smtp only allows it on TLS or localhost:
// the administrator chose it).
type plainAuth struct{ username, password, host string }

func (a plainAuth) Start(_ *smtp.ServerInfo) (string, []byte, error) {
	return "PLAIN", []byte("\x00" + a.username + "\x00" + a.password), nil
}

func (a plainAuth) Next(_ []byte, more bool) ([]byte, error) {
	if more {
		return nil, errors.New("unexpected server challenge")
	}
	return nil, nil
}

func boundary() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return "cwmerch-" + hex.EncodeToString(b)
}

func encodeHeader(v string) string { return mime.QEncoding.Encode("utf-8", v) }

// wrap76 splits base64 in lines of 76 characters.
func wrap76(s string) string {
	var b strings.Builder
	for len(s) > 76 {
		b.WriteString(s[:76] + "\r\n")
		s = s[76:]
	}
	b.WriteString(s)
	return b.String()
}

// buildMessage is the MIME message: the HTML part, then the attachments.
func buildMessage(from *mail.Address, p request) ([]byte, error) {
	var b bytes.Buffer
	h := func(k, v string) { b.WriteString(k + ": " + v + "\r\n") }
	h("From", from.String())
	h("To", p.To)
	if p.Cc != "" {
		h("Cc", p.Cc)
	}
	if p.ReplyTo != "" {
		h("Reply-To", p.ReplyTo)
	}
	h("Subject", encodeHeader(p.Subject))
	h("Date", time.Now().Format(time.RFC1123Z))
	host := "cwmerch"
	if i := strings.LastIndex(from.Address, "@"); i >= 0 {
		host = from.Address[i+1:]
	}
	h("Message-ID", fmt.Sprintf("<%s@%s>", boundary(), host))
	h("MIME-Version", "1.0")
	htmlPart := func() {
		h("Content-Type", `text/html; charset="utf-8"`)
		h("Content-Transfer-Encoding", "base64")
		b.WriteString("\r\n" + wrap76(base64.StdEncoding.EncodeToString([]byte(p.Content))) + "\r\n")
	}
	if len(p.Attachments) == 0 {
		htmlPart()
		return b.Bytes(), nil
	}
	bd := boundary()
	h("Content-Type", `multipart/mixed; boundary="`+bd+`"`)
	b.WriteString("\r\n--" + bd + "\r\n")
	htmlPart()
	for _, a := range p.Attachments {
		if _, err := base64.StdEncoding.DecodeString(a.B64); err != nil {
			return nil, fmt.Errorf("attachment %s: invalid content", a.FileName)
		}
		ctype := a.MimeType
		if ctype == "" {
			ctype = "application/octet-stream"
		}
		name := mime.QEncoding.Encode("utf-8", a.FileName)
		b.WriteString("--" + bd + "\r\n")
		h("Content-Type", ctype+`; name="`+name+`"`)
		h("Content-Transfer-Encoding", "base64")
		h("Content-Disposition", `attachment; filename="`+name+`"`)
		b.WriteString("\r\n" + wrap76(strings.Join(strings.Fields(a.B64), "")) + "\r\n")
	}
	b.WriteString("--" + bd + "--\r\n")
	return b.Bytes(), nil
}

package email

import (
	"bufio"
	"context"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/mail"
	"strings"
	"testing"
)

// fakeSMTP accepts one session in clear (security "none") and records it.
type fakeSMTP struct {
	auth, from string
	rcpts      []string
	data       string
}

func serveFake(t *testing.T, f *fakeSMTP) (string, int) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		r, w := bufio.NewReader(c), c
		say := func(s string) { _, _ = io.WriteString(w, s+"\r\n") }
		say("220 fake ESMTP")
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			cmd := strings.TrimRight(line, "\r\n")
			up := strings.ToUpper(cmd)
			switch {
			case strings.HasPrefix(up, "EHLO"):
				say("250-fake")
				say("250 AUTH PLAIN")
			case strings.HasPrefix(up, "AUTH PLAIN"):
				f.auth = strings.TrimSpace(cmd[len("AUTH PLAIN"):])
				say("235 ok")
			case strings.HasPrefix(up, "MAIL FROM:"):
				f.from = strings.Trim(cmd[len("MAIL FROM:"):], "<> ")
				say("250 ok")
			case strings.HasPrefix(up, "RCPT TO:"):
				f.rcpts = append(f.rcpts, strings.Trim(cmd[len("RCPT TO:"):], "<> "))
				say("250 ok")
			case up == "DATA":
				say("354 go")
				var b strings.Builder
				for {
					l, err := r.ReadString('\n')
					if err != nil || l == ".\r\n" {
						break
					}
					b.WriteString(l)
				}
				f.data = b.String()
				say("250 queued")
			case up == "QUIT":
				say("221 bye")
				return
			default:
				say("250 ok")
			}
		}
	}()
	addr := ln.Addr().(*net.TCPAddr)
	return "127.0.0.1", addr.Port
}

func TestSendSMTP(t *testing.T) {
	f := &fakeSMTP{}
	host, port := serveFake(t, f)
	c := SMTPConfig{Host: host, Port: port, Username: "shop@example.test", Password: "s3cret", Security: SMTPNone}
	att := Attachment{MimeType: "application/pdf", FileName: "facture n°1.pdf", B64: base64.StdEncoding.EncodeToString([]byte("%PDF-1.4 test"))}
	err := sendSMTP(context.Background(), c, request{From: "Boutique <noreply@example.test>", To: "client@example.test", Bcc: "admin@example.test",
		Subject: "Votre commande n°42 — merci", Content: "<p>Merci beaucoup !</p>", Attachments: []Attachment{att}})
	if err != nil {
		t.Fatal(err)
	}
	if want := base64.StdEncoding.EncodeToString([]byte("\x00shop@example.test\x00s3cret")); f.auth != want {
		t.Errorf("auth %q, want %q", f.auth, want)
	}
	if f.from != "noreply@example.test" || strings.Join(f.rcpts, ",") != "client@example.test,admin@example.test" {
		t.Errorf("envelope %s → %v", f.from, f.rcpts)
	}
	msg, err := mail.ReadMessage(strings.NewReader(f.data))
	if err != nil {
		t.Fatal(err)
	}
	if msg.Header.Get("Bcc") != "" {
		t.Error("the blind copy must not be in the headers")
	}
	subject, _ := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	if subject != "Votre commande n°42 — merci" {
		t.Errorf("subject %q", subject)
	}
	mt, params, _ := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if mt != "multipart/mixed" {
		t.Fatalf("content type %s", mt)
	}
	mr := multipart.NewReader(msg.Body, params["boundary"])
	html, _ := mr.NextPart()
	raw, _ := io.ReadAll(base64.NewDecoder(base64.StdEncoding, html))
	if string(raw) != "<p>Merci beaucoup !</p>" {
		t.Errorf("html %q", raw)
	}
	pdf, _ := mr.NextPart()
	raw, _ = io.ReadAll(base64.NewDecoder(base64.StdEncoding, pdf))
	name, _ := new(mime.WordDecoder).DecodeHeader(pdf.FileName())
	if string(raw) != "%PDF-1.4 test" || name != "facture n°1.pdf" {
		t.Errorf("attachment %q %q", name, raw)
	}
}

func TestSenderPrefersCWCloud(t *testing.T) {
	s := NewSender("", "", "noreply@example.test", "")
	s.Fallback = func(context.Context) Provider { return Provider{SMTP: SMTPConfig{Host: "smtp.example.test"}} }
	if got := s.Transport(context.Background()); got != "smtp" {
		t.Fatalf("no CWCloud key: %s", got)
	}
	s.Resolve = func(context.Context) (string, string) { return "https://api.cwcloud.tech", "key" }
	if got := s.Transport(context.Background()); got != "cwcloud" {
		t.Fatalf("both set: %s, want cwcloud", got)
	}
}

package email

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
)

// The other ways of sending the emails, when no CWCloud API key is set: by
// priority Brevo, SendGrid (their HTTP APIs, as comwork-cloud-api's adapters
// call them), then an SMTP server (smtp.go). The first one configured
// sends: cwcloud > brevo > sendgrid > smtp.

// The providers.
const (
	ProviderSMTP     = "smtp"
	ProviderBrevo    = "brevo"
	ProviderSendgrid = "sendgrid"
)

// Default API addresses.
const (
	BrevoAPIURL    = "https://api.brevo.com/v3"
	SendgridAPIURL = "https://api.sendgrid.com/v3"
)

// Provider is the other ways of sending and their credentials (any of them
// set: the first one by priority sends, see Kind).
type Provider struct {
	SMTP        SMTPConfig
	BrevoKey    string
	BrevoURL    string
	SendgridKey string
	SendgridURL string
	// From replaces the sender address when set (an address verified at
	// the provider)
	From string
}

// Kind is the one that sends: brevo > sendgrid > smtp ("" = none set).
func (p Provider) Kind() string {
	switch {
	case strings.TrimSpace(p.BrevoKey) != "":
		return ProviderBrevo
	case strings.TrimSpace(p.SendgridKey) != "":
		return ProviderSendgrid
	case p.SMTP.Configured():
		return ProviderSMTP
	}
	return ""
}

// Configured tells whether one of them can send.
func (p Provider) Configured() bool { return p.Kind() != "" }

var listSep = regexp.MustCompile(`[;,]`)

// recipients splits and dedupes to, cc and bcc (an address keeps its
// highest place: to > cc > bcc), since providers like SendGrid reject an
// address twice in one send.
func recipients(to, cc, bcc string) (t, c, b []string) {
	seen := map[string]bool{}
	split := func(v string) []string {
		out := []string{}
		for _, part := range listSep.Split(v, -1) {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			addr := part
			if a, err := mail.ParseAddress(part); err == nil {
				addr = a.Address
			}
			if k := strings.ToLower(addr); !seen[k] {
				seen[k] = true
				out = append(out, addr)
			}
		}
		return out
	}
	return split(to), split(cc), split(bcc)
}

type namedAddr struct {
	Email string `json:"email"`
	Name  string `json:"name,omitempty"`
}

func addrs(list []string) []namedAddr {
	out := make([]namedAddr, 0, len(list))
	for _, a := range list {
		out = append(out, namedAddr{Email: a})
	}
	return out
}

func sender(from string) namedAddr {
	if a, err := mail.ParseAddress(from); err == nil {
		return namedAddr{Email: a.Address, Name: a.Name}
	}
	return namedAddr{Email: strings.TrimSpace(from)}
}

// postJSON posts body and fails on a status of 300 or more (with the
// provider's answer).
func postJSON(ctx context.Context, client *http.Client, url string, headers map[string]string, body any) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(context.WithoutCancel(ctx), http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<10))
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return nil
}

// sendBrevo sends through Brevo's transactional API (POST /smtp/email).
func sendBrevo(ctx context.Context, client *http.Client, p Provider, r request) error {
	to, cc, bcc := recipients(r.To, r.Cc, r.Bcc)
	if len(to) == 0 {
		return fmt.Errorf("no recipient")
	}
	body := map[string]any{"sender": sender(r.From), "to": addrs(to), "subject": r.Subject, "htmlContent": r.Content}
	if len(cc) > 0 {
		body["cc"] = addrs(cc)
	}
	if len(bcc) > 0 {
		body["bcc"] = addrs(bcc)
	}
	if r.ReplyTo != "" {
		body["replyTo"] = sender(r.ReplyTo)
	}
	atts := []map[string]string{}
	for _, a := range r.Attachments {
		if a.B64 != "" && a.FileName != "" {
			atts = append(atts, map[string]string{"content": a.B64, "name": a.FileName})
		}
	}
	if len(atts) > 0 {
		body["attachment"] = atts
	}
	base := strings.TrimRight(orDefault(p.BrevoURL, BrevoAPIURL), "/")
	return postJSON(ctx, client, base+"/smtp/email", map[string]string{"api-key": strings.TrimSpace(p.BrevoKey)}, body)
}

// sendSendgrid sends through SendGrid's v3 API (POST /mail/send).
func sendSendgrid(ctx context.Context, client *http.Client, p Provider, r request) error {
	to, cc, bcc := recipients(r.To, r.Cc, r.Bcc)
	if len(to) == 0 {
		return fmt.Errorf("no recipient")
	}
	pers := map[string]any{"to": addrs(to)}
	if len(cc) > 0 {
		pers["cc"] = addrs(cc)
	}
	if len(bcc) > 0 {
		pers["bcc"] = addrs(bcc)
	}
	body := map[string]any{"personalizations": []any{pers}, "from": sender(r.From), "subject": r.Subject,
		"content": []map[string]string{{"type": "text/html", "value": r.Content}}}
	if r.ReplyTo != "" {
		body["reply_to"] = sender(r.ReplyTo)
	}
	atts := []map[string]string{}
	for _, a := range r.Attachments {
		if a.B64 != "" && a.FileName != "" {
			ctype := orDefault(a.MimeType, "application/octet-stream")
			atts = append(atts, map[string]string{"content": a.B64, "filename": a.FileName, "type": ctype, "disposition": "attachment"})
		}
	}
	if len(atts) > 0 {
		body["attachments"] = atts
	}
	base := strings.TrimRight(orDefault(p.SendgridURL, SendgridAPIURL), "/")
	return postJSON(ctx, client, base+"/mail/send", map[string]string{"Authorization": "Bearer " + strings.TrimSpace(p.SendgridKey)}, body)
}

func orDefault(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

// sendVia sends with the provider.
func (s *Sender) sendVia(ctx context.Context, p Provider, r request) error {
	if p.From != "" {
		r.From = p.From
	}
	switch p.Kind() {
	case ProviderSMTP:
		c := p.SMTP
		if p.From != "" {
			c.From = p.From
		}
		return sendSMTP(ctx, c, r)
	case ProviderBrevo:
		return sendBrevo(ctx, s.clientFor(r), p, r)
	case ProviderSendgrid:
		return sendSendgrid(ctx, s.clientFor(r), p, r)
	}
	return fmt.Errorf("no email provider")
}

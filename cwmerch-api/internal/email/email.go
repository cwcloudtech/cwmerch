// Package email sends transactional emails through CWCloud's email API
// (POST {CWCLOUD_API_URL}/v1/email, X-Auth-Token), else through a second
// provider when no CWCloud key is set: the first one configured by priority,
// cwcloud > brevo > sendgrid > smtp (providers.go).
package email

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"cwmerch-api/internal/templates"
	"cwmerch-api/internal/utils"
)

// Attachment is a base64 file attached to an email.
type Attachment struct {
	MimeType string `json:"mime_type"`
	FileName string `json:"file_name"`
	B64      string `json:"b64"`
}

type request struct {
	From        string       `json:"from"`
	To          string       `json:"to"`
	Cc          string       `json:"cc,omitempty"`
	Bcc         string       `json:"bcc,omitempty"`
	ReplyTo     string       `json:"replyto,omitempty"` // CWCloud's name for it
	Subject     string       `json:"subject"`
	Content     string       `json:"content"`
	Attachments []Attachment `json:"attachments,omitempty"`
	// onFail is also told why the email could not be sent (a test)
	onFail func(detail string)
	// quiet: no OnFailure alert (a newsletter retries its failures itself
	// and reports them per campaign)
	quiet bool
}

// Sender posts emails to CWCloud's email API.
type Sender struct {
	apiURL      string
	apiKey      string
	from        string
	selfBaseURL string
	client      *http.Client
	// OnFailure is told about every email that could not be sent (Discord alert).
	OnFailure func(ctx context.Context, to, subject, detail string)
	// Resolve reads the CWCloud URL and key at send time (the WordPress
	// option shared with the CWCloud plugin, set from the administration).
	Resolve func(ctx context.Context) (apiURL, apiKey string)
	// Fallback reads the second provider at send time (the shop's settings,
	// else the environment): used when no CWCloud key is set.
	Fallback func(ctx context.Context) Provider
	// ShopFrom is the shop's sender address (its "From" setting): whatever
	// the transport, the emails sent without one (contact form, account
	// emails) go from it rather than the default address (CWMERCH_MAIL_FROM)
	ShopFrom func(ctx context.Context) string
}

func (s *Sender) fallback(ctx context.Context) Provider {
	if s.Fallback == nil {
		return Provider{}
	}
	return s.Fallback(ctx)
}

// Transport is how the emails go out: cwcloud, smtp, brevo, sendgrid or ""
// (not configured).
func (s *Sender) Transport(ctx context.Context) string {
	if url, key := s.creds(ctx); utils.IsNotBlank(url) && utils.IsNotBlank(key) {
		return "cwcloud"
	}
	if p := s.fallback(ctx); p.Configured() {
		return p.Kind()
	}
	return ""
}

func (s *Sender) creds(ctx context.Context) (string, string) {
	if s.Resolve != nil {
		if url, key := s.Resolve(ctx); url != "" && key != "" {
			return url, key
		}
	}
	return s.apiURL, s.apiKey
}

// NewSender builds a Sender; a blank apiURL/apiKey disables sending (logged).
func NewSender(apiURL, apiKey, from, selfBaseURL string) *Sender {
	return &Sender{apiURL: apiURL, apiKey: apiKey, from: from, selfBaseURL: selfBaseURL, client: &http.Client{Timeout: 15 * time.Second}}
}

// Configured reports whether emails can actually be sent.
func (s *Sender) Configured() bool {
	return s.Transport(context.Background()) != ""
}

// From is the default sender address.
func (s *Sender) From() string { return s.from }

var bodyTemplate = template.Must(template.New("email").Parse(templates.EmailHTML))

const buttonStyle = "display:inline-block;margin-top:8px;padding:10px 20px;background-color:#3b8fe0;color:#ffffff;" +
	"font-weight:600;border-radius:6px;text-decoration:none;"
const mutedStyle = "color:#64748b;"
const centerStyle = "text-align:center;"

// RenderLayout wraps body in cwmerch's account-email layout.
func (s *Sender) RenderLayout(title string, body template.HTML) (string, error) {
	var buf bytes.Buffer
	err := bodyTemplate.Execute(&buf, struct {
		Title string
		Logo  template.URL
		Body  template.HTML
	}{Title: title, Logo: template.URL(s.LogoURL()), Body: body})
	return buf.String(), err
}

// LogoURL is the hosted logo emails reference (mail clients strip data: URIs).
func (s *Sender) LogoURL() string { return s.selfBaseURL + "/v1/assets/logo.png" }

// Send posts one email best-effort (from "" = the default address).
func (s *Sender) Send(ctx context.Context, from, to, cc, replyTo, subject, htmlContent string, attachments []Attachment) bool {
	return s.send(ctx, request{From: from, To: to, Cc: cc, ReplyTo: replyTo, Subject: subject, Content: htmlContent, Attachments: attachments})
}

// SendBcc is Send with a blind copy (e.g. the shop's administration address).
func (s *Sender) SendBcc(ctx context.Context, from, to, bcc, subject, htmlContent string, attachments []Attachment) bool {
	return s.send(ctx, request{From: from, To: to, Bcc: bcc, Subject: subject, Content: htmlContent, Attachments: attachments})
}

// SendBulk sends one email of a newsletter campaign and answers why it was
// not sent (nil: sent). Unlike Send, a failure raises no OnFailure alert:
// the campaign retries it and counts it.
func (s *Sender) SendBulk(ctx context.Context, from, to, replyTo, subject, htmlContent string, attachments []Attachment) error {
	var detail string
	if s.send(ctx, request{From: from, To: to, ReplyTo: replyTo, Subject: subject, Content: htmlContent, Attachments: attachments, quiet: true,
		onFail: func(d string) { detail = d }}) {
		return nil
	}
	if detail == "" {
		detail = "no email transport configured (CWCloud key, SMTP server, Brevo or SendGrid)"
	}
	return errors.New(detail)
}

// SendTest sends a test email and answers the transport used and, on
// failure, why (the administration shows it).
func (s *Sender) SendTest(ctx context.Context, from, to, subject, htmlContent string) (string, error) {
	transport := s.Transport(ctx)
	if transport == "" {
		return "", errors.New("no email transport configured (CWCloud key, SMTP server, Brevo or SendGrid)")
	}
	var detail string
	sent := s.send(ctx, request{From: from, To: to, Subject: subject, Content: htmlContent, onFail: func(d string) { detail = d }})
	if !sent {
		if detail == "" {
			detail = "not sent"
		}
		return transport, errors.New(detail)
	}
	return transport, nil
}

// attachmentsTimeout is the time given to an email with files: several
// megabytes to upload, then to be passed on.
const attachmentsTimeout = 90 * time.Second

func (s *Sender) clientFor(r request) *http.Client {
	if len(r.Attachments) == 0 {
		return s.client
	}
	c := *s.client
	c.Timeout = attachmentsTimeout
	return &c
}

func (s *Sender) send(ctx context.Context, payload request) bool {
	from, to, subject := payload.From, payload.To, payload.Subject
	// no sender: the shop's (its "From" address setting), else
	// CWMERCH_MAIL_FROM — whatever the transport
	if utils.IsBlank(from) && s.ShopFrom != nil {
		from = strings.TrimSpace(s.ShopFrom(ctx))
	}
	if utils.IsBlank(from) {
		from = s.from
	}
	payload.From = from
	apiURL, apiKey := s.creds(ctx)
	if utils.IsBlank(apiURL) || utils.IsBlank(apiKey) {
		if p := s.fallback(ctx); p.Configured() {
			if err := s.sendVia(ctx, p, payload); err != nil {
				detail := p.Kind() + ": " + err.Error()
				slog.ErrorContext(ctx, "the email provider refused the email", "provider", p.Kind(), "error", err, "to", to, "subject", subject)
				s.fail(ctx, payload.quiet, to, subject, detail)
				if payload.onFail != nil {
					payload.onFail(detail)
				}
				return false
			}
			slog.InfoContext(ctx, "email sent", "to", to, "subject", subject, "transport", p.Kind())
			return true
		}
		slog.WarnContext(ctx, "no email transport configured (CWCloud key, SMTP, Brevo or SendGrid), skipping email", "to", to, "subject", subject)
		return false
	}
	body, err := json.Marshal(payload)
	if err != nil {
		slog.ErrorContext(ctx, "failed to marshal email payload", "error", err)
		return false
	}
	req, err := http.NewRequestWithContext(context.WithoutCancel(ctx), http.MethodPost, apiURL+"/v1/email", bytes.NewReader(body))
	if err != nil {
		slog.ErrorContext(ctx, "failed to build cwcloud email request", "error", err)
		return false
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Auth-Token", apiKey)
	resp, err := s.clientFor(payload).Do(req)
	if err != nil {
		slog.ErrorContext(ctx, "cwcloud email api is not available", "error", err, "to", to, "subject", subject)
		s.fail(ctx, payload.quiet, to, subject, err.Error())
		if payload.onFail != nil {
			payload.onFail(err.Error())
		}
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		slog.ErrorContext(ctx, "cwcloud email api returned an error", "status", resp.StatusCode, "to", to, "subject", subject)
		s.fail(ctx, payload.quiet, to, subject, fmt.Sprintf("HTTP %d", resp.StatusCode))
		if payload.onFail != nil {
			payload.onFail(fmt.Sprintf("CWCloud: HTTP %d", resp.StatusCode))
		}
		return false
	}
	slog.InfoContext(ctx, "email sent", "to", to, "subject", subject)
	return true
}

func (s *Sender) fail(ctx context.Context, quiet bool, to, subject, detail string) {
	if s.OnFailure != nil && !quiet {
		s.OnFailure(ctx, to, subject, detail)
	}
}

func (s *Sender) cta(ctx context.Context, to, title, intro, button, link string) {
	body := template.HTML(fmt.Sprintf(`<p>%s</p><p style="%s"><a href="%s" style="%s">%s</a></p><p style="%s">%s</p>`,
		template.HTMLEscapeString(intro), centerStyle, template.HTMLEscapeString(link), buttonStyle, template.HTMLEscapeString(button),
		mutedStyle, "If you did not ask for this, you can safely ignore this email."))
	html, err := s.RenderLayout(title, body)
	if err != nil {
		slog.ErrorContext(ctx, "failed to render email", "error", err)
		return
	}
	s.Send(ctx, "", to, "", "", title, html, nil)
}

// SendConfirmation emails the account-confirmation link (activation mode "email").
func (s *Sender) SendConfirmation(ctx context.Context, to, confirmURL string) {
	s.cta(ctx, to, "Confirm your account", "Welcome! Please confirm your account by clicking the button below.", "Confirm my account", confirmURL)
}

// SendEmailChange emails the link confirming a new email address (sent to
// the NEW address: the change only happens once it is clicked).
func (s *Sender) SendEmailChange(ctx context.Context, to, confirmURL string) {
	s.cta(ctx, to, "Confirm your new email address", "Please confirm that this is your new email address by clicking the button below. Until then, your account keeps its current email.", "Confirm my new email", confirmURL)
}

// SendEmailChangeNotice tells the CURRENT address that a change to another
// one was requested (nothing changes until the new address confirms it).
func (s *Sender) SendEmailChangeNotice(ctx context.Context, to, newEmail string) {
	body := template.HTML(fmt.Sprintf(`<p>%s</p><p style="%s">%s</p>`,
		template.HTMLEscapeString("A change of your account's email address to "+newEmail+" was requested. It only takes effect once confirmed from that address."),
		mutedStyle, "If you did not ask for this, change your password and ignore the confirmation email."))
	title := "Email address change requested"
	html, err := s.RenderLayout(title, body)
	if err != nil {
		slog.ErrorContext(ctx, "failed to render email", "error", err)
		return
	}
	s.Send(ctx, "", to, "", "", title, html, nil)
}

// SendPasswordReset emails the password-renewal link.
func (s *Sender) SendPasswordReset(ctx context.Context, to, resetURL string) {
	s.cta(ctx, to, "Reset your password", "We received a request to reset your password.", "Choose a new password", resetURL)
}

package email

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type captured struct {
	path, auth string
	body       map[string]any
}

func fakeAPI(t *testing.T, status int, authHeader string, got *captured) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.path, got.auth = r.URL.Path, r.Header.Get(authHeader)
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &got.body)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"message":"bad sender"}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func js(v any) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return strings.TrimSpace(b.String())
}

var testMail = request{From: "Boutique <shop@example.test>", To: "client@example.test, Client@example.test", Cc: "client@example.test; boss@example.test",
	Bcc: "admin@example.test", ReplyTo: "visitor@example.test", Subject: "Commande n°42", Content: "<p>Merci</p>",
	Attachments: []Attachment{{MimeType: "application/pdf", FileName: "facture.pdf", B64: base64.StdEncoding.EncodeToString([]byte("%PDF"))}}}

func TestBrevo(t *testing.T) {
	var got captured
	srv := fakeAPI(t, http.StatusCreated, "api-key", &got)
	s := NewSender("", "", "noreply@example.test", "")
	s.Fallback = func(context.Context) Provider {
		return Provider{BrevoKey: "brevo-key", BrevoURL: srv.URL + "/v3", SendgridKey: "sg", SMTP: SMTPConfig{Host: "smtp.example.test"}}
	}
	if tr, err := s.SendTest(context.Background(), "", "x@example.test", "t", "<p>t</p>"); err != nil || tr != "brevo" {
		t.Fatalf("%s %v", tr, err)
	}
	if !s.send(context.Background(), testMail) {
		t.Fatal("not sent")
	}
	if got.path != "/v3/smtp/email" || got.auth != "brevo-key" {
		t.Fatalf("%s %s", got.path, got.auth)
	}
	want := map[string]string{
		"sender":     `{"email":"shop@example.test","name":"Boutique"}`,
		"to":         `[{"email":"client@example.test"}]`,
		"cc":         `[{"email":"boss@example.test"}]`,
		"bcc":        `[{"email":"admin@example.test"}]`,
		"replyTo":    `{"email":"visitor@example.test"}`,
		"attachment": `[{"content":"JVBERg==","name":"facture.pdf"}]`,
	}
	for k, v := range want {
		if js(got.body[k]) != v {
			t.Errorf("%s = %s, want %s", k, js(got.body[k]), v)
		}
	}
	if got.body["htmlContent"] != "<p>Merci</p>" || got.body["subject"] != "Commande n°42" {
		t.Errorf("content %v", got.body)
	}
}

func TestSendgrid(t *testing.T) {
	var got captured
	srv := fakeAPI(t, http.StatusAccepted, "Authorization", &got)
	s := NewSender("", "", "noreply@example.test", "")
	s.Fallback = func(context.Context) Provider {
		return Provider{SendgridKey: "sg-key", SendgridURL: srv.URL + "/v3", SMTP: SMTPConfig{Host: "smtp.example.test"}, From: "verified@example.test"}
	}
	if s.Transport(context.Background()) != "sendgrid" {
		t.Fatal(s.Transport(context.Background()))
	}
	if !s.send(context.Background(), testMail) {
		t.Fatal("not sent")
	}
	if got.path != "/v3/mail/send" || got.auth != "Bearer sg-key" {
		t.Fatalf("%s %s", got.path, got.auth)
	}
	want := map[string]string{
		"personalizations": `[{"bcc":[{"email":"admin@example.test"}],"cc":[{"email":"boss@example.test"}],"to":[{"email":"client@example.test"}]}]`,
		"from":             `{"email":"verified@example.test"}`,
		"reply_to":         `{"email":"visitor@example.test"}`,
		"content":          `[{"type":"text/html","value":"<p>Merci</p>"}]`,
		"attachments":      `[{"content":"JVBERg==","disposition":"attachment","filename":"facture.pdf","type":"application/pdf"}]`,
	}
	for k, v := range want {
		if js(got.body[k]) != v {
			t.Errorf("%s = %s, want %s", k, js(got.body[k]), v)
		}
	}
}

func TestProviderError(t *testing.T) {
	var got captured
	srv := fakeAPI(t, http.StatusBadRequest, "api-key", &got)
	s := NewSender("", "", "noreply@example.test", "")
	s.Fallback = func(context.Context) Provider { return Provider{BrevoKey: "k", BrevoURL: srv.URL} }
	tr, err := s.SendTest(context.Background(), "", "x@example.test", "t", "<p>t</p>")
	if tr != "brevo" || err == nil || err.Error() != `brevo: HTTP 400: {"message":"bad sender"}` {
		t.Fatalf("%s %v", tr, err)
	}
}

func TestPriority(t *testing.T) {
	cases := []struct {
		p    Provider
		want string
	}{
		{Provider{}, ""},
		{Provider{SMTP: SMTPConfig{Host: "h"}}, "smtp"},
		{Provider{SMTP: SMTPConfig{Host: "h"}, SendgridKey: "s"}, "sendgrid"},
		{Provider{SMTP: SMTPConfig{Host: "h"}, SendgridKey: "s", BrevoKey: "b"}, "brevo"},
	}
	for _, c := range cases {
		if got := c.p.Kind(); got != c.want {
			t.Errorf("%+v: %s, want %s", c.p, got, c.want)
		}
	}
	s := NewSender("", "", "", "")
	s.Fallback = func(context.Context) Provider { return Provider{BrevoKey: "b"} }
	s.Resolve = func(context.Context) (string, string) { return "https://api.cwcloud.tech", "key" }
	if s.Transport(context.Background()) != "cwcloud" {
		t.Fatal("cwcloud first")
	}
}

func TestShopFromOnEveryTransport(t *testing.T) {
	var got captured
	srv := fakeAPI(t, http.StatusCreated, "X-Auth-Token", &got)
	s := NewSender("", "", "noreply@example.test", "")
	shop := "boutique@example.test"
	s.ShopFrom = func(context.Context) string { return shop }
	s.Resolve = func(context.Context) (string, string) { return srv.URL, "cw-key" }
	s.SendPasswordReset(context.Background(), "client@example.test", "https://shop.example.test/reset")
	if got.path != "/v1/email" || got.body["from"] != "boutique@example.test" {
		t.Fatalf("cwcloud from = %v (%s)", got.body["from"], got.path)
	}
	shop = "" // no shop address: the default one
	s.SendPasswordReset(context.Background(), "client@example.test", "https://shop.example.test/reset")
	if got.body["from"] != "noreply@example.test" {
		t.Fatalf("default from = %v", got.body["from"])
	}
	// an explicit sender is kept
	s.Send(context.Background(), "orders@example.test", "client@example.test", "", "", "t", "<p>t</p>", nil)
	if got.body["from"] != "orders@example.test" {
		t.Fatalf("explicit from = %v", got.body["from"])
	}
}

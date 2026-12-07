package ai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cwmerch-api/internal/models"
)

func TestNormalizeHeaders(t *testing.T) {
	ok, err := NormalizeHeaders([]models.AIHeader{{Name: " X-Tenant ", Value: "acme"}, {Name: "X-Trace", Value: ""}})
	if err != nil || len(ok) != 2 || ok[0].Name != "X-Tenant" || !ok[0].HasValue || ok[1].HasValue {
		t.Fatalf("got %+v, %v", ok, err)
	}
	if empty, err := NormalizeHeaders(nil); err != nil || len(empty) != 0 {
		t.Errorf("nil list: %+v, %v", empty, err)
	}

	tooMany := make([]models.AIHeader, models.MaxAIHeaders+1)
	for i := range tooMany {
		tooMany[i] = models.AIHeader{Name: "X-H" + strings.Repeat("a", i+1), Value: "v"}
	}
	refused := map[string][]models.AIHeader{
		"empty name":         {{Name: " ", Value: "v"}},
		"space in name":      {{Name: "X Tenant", Value: "v"}},
		"colon in name":      {{Name: "X-Tenant:", Value: "v"}},
		"non-ascii name":     {{Name: "X-Ténant", Value: "v"}},
		"authorization":      {{Name: "authorization", Value: "Bearer x"}},
		"x-api-key":          {{Name: "X-API-KEY", Value: "x"}},
		"x-goog-api-key":     {{Name: "X-Goog-Api-Key", Value: "x"}},
		"anthropic-version":  {{Name: "Anthropic-Version", Value: "x"}},
		"content-type":       {{Name: "content-type", Value: "x"}},
		"accept":             {{Name: "Accept", Value: "x"}},
		"x-auth-token":       {{Name: "x-auth-token", Value: "x"}},
		"duplicate":          {{Name: "X-Tenant", Value: "a"}, {Name: "x-tenant", Value: "b"}},
		"CR in value":        {{Name: "X-Tenant", Value: "a\rb"}},
		"LF in value":        {{Name: "X-Tenant", Value: "a\nX-Evil: 1"}},
		"more than 20 items": tooMany,
	}
	for name, headers := range refused {
		_, err := NormalizeHeaders(headers)
		var invalid ErrInvalidHeaders
		if !errors.As(err, &invalid) {
			t.Errorf("%s: err = %v, want ErrInvalidHeaders", name, err)
			continue
		}
		for _, h := range headers {
			if len(h.Value) > 2 && strings.Contains(invalid.Reason, h.Value) {
				t.Errorf("%s: the reason leaks the value: %q", name, invalid.Reason)
			}
		}
	}
}

// Every provider format sends the extra headers, and the app's own headers win
// even when a reserved one slipped into the stored list.
func TestExtraHeadersSentAndNotOverriding(t *testing.T) {
	headers := []models.AIHeader{
		{Name: "X-Tenant", Value: "acme"},
		{Name: "X-Gateway-Key", Value: "gw-secret"},
		{Name: "Authorization", Value: "Bearer hijack"}, // never saved, but never sent either
		{Name: "x-api-key", Value: "hijack"},
		{Name: "x-goog-api-key", Value: "hijack"},
		{Name: "X-Auth-Token", Value: "hijack"},
		{Name: "Content-Type", Value: "text/plain"},
	}
	cases := []struct {
		format string
		check  func(r *http.Request) string
		answer string
	}{
		{models.AIFormatOpenAI, func(r *http.Request) string {
			return strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ") + "|" + r.Header.Get("x-api-key")
		},
			`{"choices":[{"message":{"content":"ok"}}]}`},
		{models.AIFormatAnthropic, func(r *http.Request) string { return r.Header.Get("x-api-key") + "|" + r.Header.Get("Authorization") },
			`{"content":[{"type":"text","text":"ok"}]}`},
		{models.AIFormatGemini, func(r *http.Request) string {
			return r.Header.Get("x-goog-api-key") + "|" + r.Header.Get("Authorization")
		},
			`{"candidates":[{"content":{"parts":[{"text":"ok"}]}}]}`},
		{models.AIFormatCWCloud, func(r *http.Request) string {
			return r.Header.Get("X-Auth-Token") + "|" + r.Header.Get("Authorization")
		},
			`{"status":"ok","response":"ok"}`},
	}
	for _, tc := range cases {
		t.Run(tc.format, func(t *testing.T) {
			var auth string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Tenant") != "acme" || r.Header.Get("X-Gateway-Key") != "gw-secret" {
					t.Errorf("extra headers missing: %v", r.Header)
				}
				if r.Header.Get("Content-Type") != "application/json" {
					t.Errorf("Content-Type overridden: %q", r.Header.Get("Content-Type"))
				}
				auth = tc.check(r)
				_, _ = w.Write([]byte(tc.answer))
			}))
			defer srv.Close()
			connection := models.AIConnection{Format: tc.format, Provider: tc.format, BaseURL: srv.URL, Model: "m", Token: "tok", Headers: headers}
			if _, err := New().Ask(context.Background(), connection, Request{Messages: []Turn{TurnOf(models.AIChatRoleUser, "hi")}}); err != nil {
				t.Fatalf("ask: %v", err)
			}
			if auth != "tok|" {
				t.Errorf("auth headers = %q, want the connection's token only", auth)
			}
		})
	}
}

// litellm-oidc-pkjwt: the extra headers go to the gateway, never to the token endpoint.
func TestExtraHeadersNotSentToOIDCTokenEndpoint(t *testing.T) {
	_, p12 := testP12(t, "pw")
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Tenant") != "" {
			t.Errorf("extra header sent to the token endpoint")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "at", "expires_in": 3600})
	}))
	defer idp.Close()
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Tenant") != "acme" {
			t.Errorf("extra header missing on the gateway: %v", r.Header)
		}
		if r.Header.Get("Authorization") != "Bearer at" {
			t.Errorf("auth = %q", r.Header.Get("Authorization"))
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer gateway.Close()
	connection := models.AIConnection{ID: "oidc-headers", Format: models.AIFormatLiteLLMOIDC, Provider: models.AIFormatLiteLLMOIDC,
		Standard: models.AIStandardOpenAI, BaseURL: gateway.URL + "/v1", TokenURL: idp.URL, Token: b64(p12),
		P12Password: "pw", ClientID: "cid", KeyID: "kid", Model: "m",
		Headers: []models.AIHeader{{Name: "X-Tenant", Value: "acme"}, {Name: "Authorization", Value: "Bearer hijack"}}}
	if _, err := New().Ask(context.Background(), connection, Request{Messages: []Turn{TurnOf(models.AIChatRoleUser, "hi")}}); err != nil {
		t.Fatalf("ask: %v", err)
	}
}

package handlers

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"cwmerch-api/internal/ai"
	"cwmerch-api/internal/middleware"
	"cwmerch-api/internal/models"
	"cwmerch-api/internal/store"
)

// fakeAILookup serves the provider catalogue and one stored subscription.
type fakeAILookup struct {
	stored models.AIConnection
}

func (f fakeAILookup) FindProvider(_ context.Context, name string) (models.AIProvider, error) {
	switch name {
	case "openai":
		return models.AIProvider{Name: name, Format: models.AIFormatOpenAI, BaseURL: "https://api.example.com/v1", DefaultModel: "gpt"}, nil
	case "litellm-oidc-pkjwt":
		return models.AIProvider{Name: name, Format: models.AIFormatLiteLLMOIDC, DefaultModel: "m"}, nil
	case "litellm":
		return models.AIProvider{Name: name, Format: models.AIFormatLiteLLM}, nil
	}
	return models.AIProvider{}, store.ErrNotFound
}

func (f fakeAILookup) FindByID(_ context.Context, id string) (models.AIConnection, error) {
	if id == f.stored.ID {
		return f.stored, nil
	}
	return models.AIConnection{}, store.ErrNotFound
}

type alerts struct {
	mu    sync.Mutex
	texts []string
}

func (a *alerts) add(text string) { a.mu.Lock(); a.texts = append(a.texts, text); a.mu.Unlock() }

func probeHandler(stored models.AIConnection) (*AIHandler, *alerts) {
	got := &alerts{}
	return &AIHandler{lookups: fakeAILookup{stored: stored}, client: ai.New(), alert: got.add}, got
}

func probeCall(t *testing.T, h *AIHandler, handler http.HandlerFunc, user string, payload any) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	raw, _ := json.Marshal(payload)
	r := httptest.NewRequest(http.MethodPost, "/v1/ai/connections/test", bytes.NewReader(raw))
	r.Header.Set("X-Cid", "cid-123")
	r = r.WithContext(middleware.WithUserEmail(middleware.WithUserID(r.Context(), user), "owner@example.com"))
	w := httptest.NewRecorder()
	handler(w, r)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w, out
}

var openAIStored = models.AIConnection{ID: "c1", OwnerID: "u1", Name: "Main", Provider: "openai",
	Format: models.AIFormatOpenAI, Token: "sk-stored-secret",
	Headers: []models.AIHeader{{Name: "X-Gw", Value: "gw-stored-secret", HasValue: true}}}

// The blank secrets of the form come from the stored subscription; the request
// to reproduce has placeholders; a success notifies nothing.
func TestTestConnectionBlankSecretsFromStored(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-stored-secret" || r.Header.Get("X-Gw") != "gw-stored-secret" {
			t.Errorf("headers = %v", r.Header)
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"pong"}}]}`)
	}))
	defer srv.Close()
	h, got := probeHandler(openAIStored)
	w, out := probeCall(t, h, h.TestConnection, "u1", map[string]any{"id": "c1", "name": "Main", "provider": "openai",
		"baseUrl": srv.URL, "headers": []map[string]string{{"name": "X-Gw", "value": ""}}})
	if w.Code != 200 || out["ok"] != true || out["http_code"] != float64(200) || out["cid"] != "cid-123" {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	headers := out["request"].(map[string]any)["headers"].(map[string]any)
	if headers["Authorization"] != "Bearer <API key>" || headers["X-Gw"] != "<value of X-Gw>" {
		t.Errorf("headers = %v", headers)
	}
	if strings.Contains(w.Body.String(), "stored-secret") || len(got.texts) != 0 {
		t.Errorf("body = %s, alerts = %v", w.Body, got.texts)
	}
}

// A provider error: ok false with its code and body, the secrets masked in the
// body, and a Discord/log notice without any secret.
func TestTestConnectionProviderErrorMasked(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":"bad key sk-stored-secret / gw-stored-secret"}`)
	}))
	defer srv.Close()
	h, got := probeHandler(openAIStored)
	w, out := probeCall(t, h, h.TestConnection, "u1", map[string]any{"id": "c1", "name": "Main", "provider": "openai",
		"baseUrl": srv.URL, "headers": []map[string]string{{"name": "X-Gw"}}})
	if w.Code != 200 || out["ok"] != false || out["http_code"] != float64(401) || out["step"] != "model" ||
		!strings.Contains(out["body"].(string), "bad key ***") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), "stored-secret") {
		t.Errorf("secret returned: %s", w.Body)
	}
	if len(got.texts) != 1 {
		t.Fatalf("alerts = %v", got.texts)
	}
	text := got.texts[0]
	for _, want := range []string{"owner@example.com", "Main (openai)", "http code: 401", "cid: cid-123", "step: model", "/chat/completions"} {
		if !strings.Contains(text, want) {
			t.Errorf("alert lacks %q: %s", want, text)
		}
	}
	if strings.Contains(text, "stored-secret") || strings.Contains(text, "<API key>") {
		t.Errorf("alert leaks: %s", text)
	}
}

// OIDC: the Bearer is in clear in the request to reproduce only — masked in
// the body and never in the notice.
func TestTestConnectionOIDCBearerNeverNotified(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	pemKey := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			_, _ = io.WriteString(w, `{"access_token":"at-bearer-secret","expires_in":300}`)
			return
		}
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"error":"token at-bearer-secret not allowed"}`)
	}))
	defer srv.Close()
	h, got := probeHandler(models.AIConnection{})
	w, out := probeCall(t, h, h.TestConnection, "u1", map[string]any{"name": "Gateway", "provider": "litellm-oidc-pkjwt",
		"baseUrl": srv.URL, "token": pemKey, "clientId": "client", "keyId": "kid", "tokenUrl": srv.URL + "/token"})
	if w.Code != 200 || out["ok"] != false || out["http_code"] != float64(403) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	request := out["request"].(map[string]any)
	if request["headers"].(map[string]any)["Authorization"] != "Bearer at-bearer-secret" || request["bearer_expires_at"] == nil {
		t.Errorf("request = %v", request)
	}
	if strings.Contains(out["body"].(string), "at-bearer-secret") || out["token_request"] == nil {
		t.Errorf("out = %v", out)
	}
	if len(got.texts) != 1 || strings.Contains(got.texts[0], "at-bearer-secret") || strings.Contains(got.texts[0], "BEGIN") ||
		strings.Contains(got.texts[0], "client_assertion") {
		t.Errorf("alerts = %v", got.texts)
	}
}

// Validated like a save; somebody else's id is a 404.
func TestTestConnectionValidation(t *testing.T) {
	h, got := probeHandler(openAIStored)
	w, out := probeCall(t, h, h.TestConnection, "u1", map[string]any{"provider": "openai", "token": "k",
		"headers": []map[string]string{{"name": "Authorization", "value": "x"}}})
	if w.Code != 400 || out["i18n_code"] != codeAIHeaders {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	w, _ = probeCall(t, h, h.TestConnection, "u1", map[string]any{"provider": "openai"})
	if w.Code != 400 {
		t.Errorf("no key: %d %s", w.Code, w.Body)
	}
	w, _ = probeCall(t, h, h.TestConnection, "u2", map[string]any{"id": "c1", "provider": "openai"})
	if w.Code != 404 {
		t.Errorf("not owner: %d %s", w.Code, w.Body)
	}
	if len(got.texts) != 0 {
		t.Errorf("alerts = %v", got.texts)
	}
}

// A refused save is notified with its code and body, the payload's secrets masked.
func TestSaveFailureNotified(t *testing.T) {
	h, got := probeHandler(openAIStored)
	w, _ := probeCall(t, h, h.Create, "u1", map[string]any{"name": "New", "provider": "openai", "baseUrl": "ftp://x",
		"token": "sk-payload-secret", "headers": []map[string]string{{"name": "X-Gw", "value": "gw-payload-secret"}}})
	if w.Code != 400 || len(got.texts) != 1 {
		t.Fatalf("%d %s %v", w.Code, w.Body, got.texts)
	}
	text := got.texts[0]
	if !strings.Contains(text, "creating the AI subscription failed") || !strings.Contains(text, "http code: 400") ||
		!strings.Contains(text, "errors.aiInvalidBaseUrl") || !strings.Contains(text, "New (openai)") ||
		strings.Contains(text, "payload-secret") {
		t.Errorf("alert = %s", text)
	}
}

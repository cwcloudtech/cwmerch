package ai

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"cwmerch-api/internal/models"
)

func pemCredentials(t *testing.T) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
}

// A success: 200, the request to reproduce with the API key and the extra
// headers' values as placeholders, the body as sent.
func TestProbeSuccessPlaceholders(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-secret-key" || r.Header.Get("X-Tenant") != "tenant-secret" {
			t.Errorf("headers = %v", r.Header)
		}
		raw, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(raw), `"max_tokens":16`) {
			t.Errorf("body = %s", raw)
		}
		_, _ = io.WriteString(w, `{"model":"gpt-x","choices":[{"message":{"content":"pong"}}]}`)
	}))
	defer srv.Close()

	result := New().Probe(t.Context(), models.AIConnection{Provider: "openai", Format: models.AIFormatOpenAI,
		BaseURL: srv.URL, Model: "gpt", Token: "sk-secret-key",
		Headers: []models.AIHeader{{Name: "X-Tenant", Value: "tenant-secret"}}})
	if !result.OK || result.HTTPCode == nil || *result.HTTPCode != 200 || result.Answer != "pong" || result.Model != "gpt-x" {
		t.Fatalf("result = %+v", result)
	}
	if result.Endpoint != "POST "+srv.URL+"/chat/completions" || result.Step != "" {
		t.Errorf("endpoint/step = %q %q", result.Endpoint, result.Step)
	}
	req := result.Request
	if req == nil || req.Method != "POST" || req.URL != srv.URL+"/chat/completions" {
		t.Fatalf("request = %+v", req)
	}
	if req.Headers["Authorization"] != "Bearer <API key>" || req.Headers["X-Tenant"] != "<value of X-Tenant>" ||
		req.Headers["Content-Type"] != "application/json" || !strings.Contains(req.Body, `"ping"`) {
		t.Errorf("request = %+v", req)
	}
	raw, _ := json.Marshal(result)
	if strings.Contains(string(raw), "sk-secret-key") || strings.Contains(string(raw), "tenant-secret") {
		t.Errorf("secret leaked: %s", raw)
	}
}

// The other formats' keys are placeholders too.
func TestProbeKeyPlaceholders(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/messages"):
			_, _ = io.WriteString(w, `{"content":[{"type":"text","text":"pong"}]}`)
		case strings.HasSuffix(r.URL.Path, "/ai/prompt"):
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"status":"ok","response":"pong"}`)
		default:
			_, _ = io.WriteString(w, `{"candidates":[{"content":{"parts":[{"text":"pong"}]}}]}`)
		}
	}))
	defer srv.Close()
	for format, header := range map[string]string{models.AIFormatAnthropic: "X-Api-Key",
		models.AIFormatCWCloud: "X-Auth-Token", models.AIFormatGemini: "X-Goog-Api-Key"} {
		result := New().Probe(t.Context(), models.AIConnection{Provider: format, Format: format, BaseURL: srv.URL, Model: "m", Token: "the-secret-key"})
		if !result.OK || result.Request == nil || result.Request.Headers[header] != PlaceholderAPIKey {
			t.Errorf("%s: %+v", format, result.Request)
		}
	}
}

// A provider refusal: ok false, its code and body, step model.
func TestProbeProviderError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"error":{"message":"quota exceeded"}}`)
	}))
	defer srv.Close()
	result := New().Probe(t.Context(), models.AIConnection{Provider: "openai", Format: models.AIFormatOpenAI, BaseURL: srv.URL, Model: "m", Token: "k"})
	if result.OK || result.HTTPCode == nil || *result.HTTPCode != 429 || result.Step != ProbeStepModel ||
		!strings.Contains(result.Body, "quota exceeded") || result.Request == nil {
		t.Errorf("result = %+v", result)
	}
}

// A network error: no HTTP code, the error as body.
func TestProbeNetworkError(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	result := New().Probe(t.Context(), models.AIConnection{Provider: "openai", Format: models.AIFormatOpenAI, BaseURL: url, Model: "m", Token: "k"})
	if result.OK || result.HTTPCode != nil || result.Body == "" || result.Step != ProbeStepModel {
		t.Errorf("result = %+v", result)
	}
}

// The OIDC token endpoint refusing: step token, the token request to
// reproduce (signed assertion in clear), no model request.
func TestProbeOIDCTokenError(t *testing.T) {
	gatewayCalled := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":"invalid_client"}`)
			return
		}
		gatewayCalled = true
	}))
	defer srv.Close()
	result := New().Probe(t.Context(), models.AIConnection{ID: "probe-token-error", Provider: "litellm-oidc-pkjwt",
		Format: models.AIFormatLiteLLMOIDC, BaseURL: srv.URL, Model: "m", Token: pemCredentials(t),
		ClientID: "client", KeyID: "kid", TokenURL: srv.URL + "/token", Standard: models.AIStandardOpenAI})
	if gatewayCalled || result.OK || result.Step != ProbeStepToken || result.HTTPCode == nil || *result.HTTPCode != 401 ||
		!strings.Contains(result.Body, "invalid_client") || result.Endpoint != "POST "+srv.URL+"/token" {
		t.Fatalf("result = %+v", result)
	}
	if result.Request != nil || result.TokenRequest == nil || !strings.Contains(result.TokenRequest.Body, "client_assertion=ey") ||
		result.TokenRequest.URL != srv.URL+"/token" {
		t.Errorf("token request = %+v / %+v", result.TokenRequest, result.Request)
	}
	if len(result.Secrets) != 1 || !strings.HasPrefix(result.Secrets[0], "ey") {
		t.Errorf("secrets = %v", result.Secrets)
	}
}

// OIDC success: the Bearer (the access token) is in clear in the request, with
// its expiry, the extra header still a placeholder; never the cached token.
func TestProbeOIDCBearerInClear(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			_, _ = io.WriteString(w, `{"access_token":"at-bearer-123","expires_in":600}`)
			return
		}
		if r.Header.Get("Authorization") != "Bearer at-bearer-123" || r.URL.Path != "/v1/chat/completions" {
			t.Errorf("gateway got %s %v", r.URL.Path, r.Header)
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"pong"}}]}`)
	}))
	defer srv.Close()
	result := New().Probe(t.Context(), models.AIConnection{ID: "probe-ok", Provider: "litellm-oidc-pkjwt",
		Format: models.AIFormatLiteLLMOIDC, BaseURL: srv.URL, Model: "m", Token: pemCredentials(t),
		ClientID: "client", KeyID: "kid", TokenURL: srv.URL + "/token", Standard: models.AIStandardOpenAI,
		Headers: []models.AIHeader{{Name: "APIKEY", Value: "gw-secret"}}})
	if !result.OK || result.Request == nil || result.TokenRequest == nil {
		t.Fatalf("result = %+v", result)
	}
	if result.Request.Headers["Authorization"] != "Bearer at-bearer-123" || result.Request.Headers["APIKEY"] != "<value of APIKEY>" {
		t.Errorf("headers = %v", result.Request.Headers)
	}
	if e := result.Request.BearerExpiresAt; e == nil || time.Until(*e) < 9*time.Minute || time.Until(*e) > 11*time.Minute {
		t.Errorf("expires = %v", e)
	}
	if len(result.Secrets) != 2 {
		t.Errorf("secrets = %v", result.Secrets)
	}
}

// Without a token URL the signed JWT is the Bearer, 5 minutes.
func TestProbeOIDCDirectJWT(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"content":[{"type":"text","text":"pong"}]}`)
	}))
	defer srv.Close()
	result := New().Probe(t.Context(), models.AIConnection{ID: "probe-direct", Provider: "litellm-oidc-pkjwt",
		Format: models.AIFormatLiteLLMOIDC, BaseURL: srv.URL, Model: "m", Token: pemCredentials(t),
		ClientID: "client", KeyID: "kid", Standard: models.AIStandardAnthropic})
	if !result.OK || result.TokenRequest != nil || result.Request == nil ||
		!strings.HasPrefix(result.Request.Headers["Authorization"], "Bearer ey") || result.Request.URL != srv.URL+"/v1/messages" {
		t.Fatalf("result = %+v", result)
	}
	if e := result.Request.BearerExpiresAt; e == nil || time.Until(*e) > 5*time.Minute+time.Second {
		t.Errorf("expires = %v", e)
	}
}

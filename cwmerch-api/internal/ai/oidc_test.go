package ai

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"software.sslmate.com/src/go-pkcs12"

	"cwmerch-api/internal/models"
)

// testP12 builds a throwaway RSA key, a self-signed certificate and a PKCS#12
// bundle protected by password.
func testP12(t *testing.T, password string) (*rsa.PrivateKey, []byte) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	p12, err := pkcs12.Modern.Encode(key, cert, nil, password)
	if err != nil {
		t.Fatal(err)
	}
	return key, p12
}

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

func TestDetectOIDCCredentials(t *testing.T) {
	key, p12 := testP12(t, "secret")
	pemKey := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
	doc := `{"client_id":"c","kid":"k","pkcs12":"` + b64(p12) + `","password":"secret"}`
	wrapped := b64(p12)
	wrapped = wrapped[:40] + "\n" + wrapped[40:] // line breaks are ignored

	cases := map[string]string{
		doc:                                      OIDCCredentialsJSON,
		"  " + doc + "\n":                        OIDCCredentialsJSON,
		b64([]byte(doc)):                         OIDCCredentialsJSON,
		strings.TrimRight(b64([]byte(doc)), "="): OIDCCredentialsJSON,
		b64(p12):                                 OIDCCredentialsP12,
		wrapped:                                  OIDCCredentialsP12,
		b64([]byte(b64(p12))):                    OIDCCredentialsP12,
		pemKey:                                   OIDCCredentialsPEM,
		b64([]byte(pemKey)):                      OIDCCredentialsPEM,
		"":                                       OIDCCredentialsEmpty,
	}
	for in, want := range cases {
		got, err := DetectOIDCCredentials(in)
		if err != nil || got != want {
			t.Errorf("DetectOIDCCredentials(%.30q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"not credentials", b64([]byte("hello world")), "sk-abc123"} {
		var e ErrOIDCCredentials
		if _, err := DetectOIDCCredentials(bad); !errors.As(err, &e) {
			t.Errorf("DetectOIDCCredentials(%q) err = %v, want ErrOIDCCredentials", bad, err)
		}
	}
}

func TestParseOIDCConfig(t *testing.T) {
	key, p12 := testP12(t, "secret\n")
	tokenURL := "https://idp.example.com/oauth2/token"

	// JSON: client_id, kid, password and scope from the document; uid is ignored.
	doc := `{"client_id":"cid","uid":"technical-account","kid":"kid1","scope":"a,b","pkcs12":"` +
		b64([]byte(b64(p12))) + `","password":"secret"}`
	cfg, err := ParseOIDCConfig(models.AIConnection{Token: doc, TokenURL: tokenURL})
	if err != nil {
		t.Fatalf("json: %v", err)
	}
	if cfg.Kind != OIDCCredentialsJSON || cfg.ClientID != "cid" || cfg.KeyID != "kid1" ||
		strings.Join(cfg.Scopes, " ") != "a b" || !cfg.PrivateKey.Equal(key) {
		t.Errorf("json config = %+v", cfg)
	}

	// The settings win over the document.
	cfg, err = ParseOIDCConfig(models.AIConnection{Token: doc, TokenURL: tokenURL, ClientID: "other", KeyID: "k2", Scopes: "x"})
	if err != nil || cfg.ClientID != "other" || cfg.KeyID != "k2" || strings.Join(cfg.Scopes, " ") != "x" {
		t.Errorf("override = %+v, %v", cfg, err)
	}

	// uid is never the client ID.
	noClient := `{"uid":"technical-account","kid":"kid1","pkcs12":"` + b64(p12) + `","password":"secret"}`
	if _, err := ParseOIDCConfig(models.AIConnection{Token: noClient, TokenURL: tokenURL}); err == nil ||
		!strings.Contains(err.Error(), "client ID") {
		t.Errorf("uid as client ID: err = %v", err)
	}

	// Bare P12: client ID, key ID and password from the settings.
	cfg, err = ParseOIDCConfig(models.AIConnection{Token: b64(p12), P12Password: "secret", ClientID: "cid", KeyID: "kid", TokenURL: tokenURL})
	if err != nil || cfg.Kind != OIDCCredentialsP12 || !cfg.PrivateKey.Equal(key) || len(cfg.Scopes) != 0 {
		t.Errorf("p12 = %+v, %v", cfg, err)
	}
	if _, err := ParseOIDCConfig(models.AIConnection{Token: b64(p12), P12Password: "wrong", ClientID: "cid", KeyID: "kid", TokenURL: tokenURL}); err == nil ||
		!strings.Contains(err.Error(), "password") {
		t.Errorf("wrong password: err = %v", err)
	}
	if _, err := ParseOIDCConfig(models.AIConnection{Token: b64(p12), P12Password: "secret", ClientID: "cid", KeyID: "kid", TokenURL: "ftp://x"}); err == nil {
		t.Error("ftp token URL accepted")
	}
	if _, err := ParseOIDCConfig(models.AIConnection{Token: "garbage", ClientID: "cid", KeyID: "kid", TokenURL: tokenURL}); err == nil {
		t.Error("garbage accepted")
	}

	// PEM (PKCS#8).
	der, _ := x509.MarshalPKCS8PrivateKey(key)
	pemKey := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	cfg, err = ParseOIDCConfig(models.AIConnection{Token: pemKey, ClientID: "cid", KeyID: "kid", TokenURL: tokenURL})
	if err != nil || cfg.Kind != OIDCCredentialsPEM || !cfg.PrivateKey.Equal(key) {
		t.Errorf("pem = %+v, %v", cfg, err)
	}
}

func TestOIDCClientAssertion(t *testing.T) {
	key, _ := testP12(t, "x")
	cfg := OIDCConfig{ClientID: "cid", KeyID: "kid1", TokenURL: "https://idp.example.com/token", PrivateKey: key}
	now := time.Now().Truncate(time.Second)
	signed, err := cfg.ClientAssertion(now)
	if err != nil {
		t.Fatal(err)
	}
	claims := jwt.RegisteredClaims{}
	token, err := jwt.ParseWithClaims(signed, &claims, func(tk *jwt.Token) (any, error) { return &key.PublicKey, nil },
		jwt.WithValidMethods([]string{"RS256"}), jwt.WithTimeFunc(func() time.Time { return now }))
	if err != nil {
		t.Fatal(err)
	}
	if token.Header["kid"] != "kid1" || claims.Issuer != "cid" || claims.Subject != "cid" ||
		len(claims.Audience) != 1 || claims.Audience[0] != cfg.TokenURL {
		t.Errorf("header %v claims %+v", token.Header, claims)
	}
	if !claims.IssuedAt.Equal(now) || !claims.NotBefore.Equal(now) || !claims.ExpiresAt.Equal(now.Add(5*time.Minute)) {
		t.Errorf("times iat=%v nbf=%v exp=%v", claims.IssuedAt, claims.NotBefore, claims.ExpiresAt)
	}
	if len(claims.ID) != 32 {
		t.Errorf("jti = %q, want 16 bytes hex", claims.ID)
	}
}

func TestOIDCEndpoint(t *testing.T) {
	cases := []struct{ base, standard, want string }{
		{"https://llm.example.com", models.AIStandardOpenAI, "https://llm.example.com/v1/chat/completions"},
		{"https://llm.example.com/", models.AIStandardOpenAI, "https://llm.example.com/v1/chat/completions"},
		{"https://llm.example.com/v1", models.AIStandardOpenAI, "https://llm.example.com/v1/chat/completions"},
		{"https://llm.example.com/v1/", models.AIStandardAnthropic, "https://llm.example.com/v1/messages"},
		{"https://llm.example.com/proxy", models.AIStandardAnthropic, "https://llm.example.com/proxy/v1/messages"},
	}
	for _, c := range cases {
		if got := OIDCEndpoint(c.base, c.standard); got != c.want {
			t.Errorf("OIDCEndpoint(%q, %q) = %q, want %q", c.base, c.standard, got, c.want)
		}
	}
}

// The token is requested once and reused; a 401 from the gateway drops it and
// retries once; anthropic gets a Bearer and anthropic-version, no x-api-key.
func TestOIDCAskTokenCacheAndRetry(t *testing.T) {
	_, p12 := testP12(t, "pw")
	var tokenCalls atomic.Int32
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.Form.Get("grant_type") != "client_credentials" || r.Form.Get("client_assertion_type") != OIDCAssertionType ||
			r.Form.Get("client_assertion") == "" {
			t.Errorf("token form = %v", r.Form)
		}
		if _, ok := r.Form["scope"]; ok {
			t.Errorf("scope sent while empty: %q", r.Form.Get("scope"))
		}
		n := tokenCalls.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "at" + string(rune('0'+n)), "expires_in": 3600})
	}))
	defer idp.Close()

	var gatewayCalls atomic.Int32
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := gatewayCalls.Add(1)
		if r.URL.Path != "/v1/messages" || r.Header.Get("anthropic-version") != "2023-06-01" || r.Header.Get("x-api-key") != "" {
			t.Errorf("path %s headers %v", r.URL.Path, r.Header)
		}
		if n == 1 {
			if r.Header.Get("Authorization") != "Bearer at1" {
				t.Errorf("auth = %q", r.Header.Get("Authorization"))
			}
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Header.Get("Authorization") != "Bearer at2" {
			t.Errorf("auth after retry = %q", r.Header.Get("Authorization"))
		}
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"hello"}],"usage":{"input_tokens":1,"output_tokens":2}}`))
	}))
	defer gateway.Close()

	connection := models.AIConnection{ID: "oidc-test", Format: models.AIFormatLiteLLMOIDC, Provider: models.AIFormatLiteLLMOIDC,
		Standard: models.AIStandardAnthropic, BaseURL: gateway.URL + "/v1", TokenURL: idp.URL, Token: b64(p12),
		P12Password: "pw", ClientID: "cid", KeyID: "kid", Model: "m"}
	ask := func() string {
		resp, err := New().Ask(context.Background(), connection, Request{Messages: []Turn{TurnOf(models.AIChatRoleUser, "hi")}})
		if err != nil {
			t.Fatalf("ask: %v", err)
		}
		return resp.Message
	}
	if got := ask(); got != "hello" {
		t.Errorf("message = %q", got)
	}
	if got := ask(); got != "hello" {
		t.Errorf("second message = %q", got)
	}
	if tokenCalls.Load() != 2 || gatewayCalls.Load() != 3 {
		t.Errorf("token calls = %d (want 2: first + after 401), gateway calls = %d (want 3)", tokenCalls.Load(), gatewayCalls.Load())
	}
}

func TestOIDCTokenError(t *testing.T) {
	_, p12 := testP12(t, "pw")
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_client","error_description":"bad assertion"}`))
	}))
	defer idp.Close()
	connection := models.AIConnection{ID: "oidc-err", Format: models.AIFormatLiteLLMOIDC, Provider: models.AIFormatLiteLLMOIDC, BaseURL: "http://127.0.0.1:1",
		TokenURL: idp.URL, Token: b64(p12), P12Password: "pw", ClientID: "cid", KeyID: "kid", Scopes: "s"}
	_, err := New().Ask(context.Background(), connection, Request{Messages: []Turn{TurnOf(models.AIChatRoleUser, "hi")}})
	var refused ErrRefused
	if !errors.As(err, &refused) || refused.Status != 400 || !strings.Contains(refused.Detail, "invalid_client: bad assertion") {
		t.Errorf("err = %v", err)
	}
}

// No token URL: no token request, the signed JWT (aud = base URL, scope claim)
// is the Bearer, cached across calls, re-signed once on a 401.
func TestOIDCDirectJWTWithoutTokenURL(t *testing.T) {
	key, p12 := testP12(t, "pw")
	var calls atomic.Int32
	var bearers []string
	var baseURL string
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path = %s (no token request expected)", r.URL.Path)
		}
		bearer := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		bearers = append(bearers, bearer)
		claims := jwt.MapClaims{}
		parsed, err := jwt.ParseWithClaims(bearer, claims, func(*jwt.Token) (any, error) { return &key.PublicKey, nil })
		if err != nil || parsed.Header["kid"] != "kid" || parsed.Method.Alg() != "RS256" {
			t.Errorf("bearer is not the signed JWT: %v %v", err, parsed)
		} else {
			aud, _ := claims.GetAudience()
			if len(aud) != 1 || aud[0] != baseURL || claims["iss"] != "cid" || claims["sub"] != "cid" ||
				claims["scope"] != "a b" || claims["jti"] == "" || claims["nbf"] == nil || claims["iat"] == nil {
				t.Errorf("claims = %v", claims)
			}
		}
		if r.Header.Get("APIKEY") != "gw" {
			t.Errorf("extra header missing: %v", r.Header)
		}
		if n == 2 {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer gateway.Close()
	baseURL = gateway.URL

	connection := models.AIConnection{ID: "oidc-direct", Format: models.AIFormatLiteLLMOIDC, Provider: models.AIFormatLiteLLMOIDC,
		Standard: models.AIStandardOpenAI, BaseURL: gateway.URL, Token: b64(p12), P12Password: "pw",
		ClientID: "cid", KeyID: "kid", Scopes: "a b", Model: "m",
		Headers: []models.AIHeader{{Name: "APIKEY", Value: "gw"}}}
	if _, err := ParseOIDCConfig(connection); err != nil {
		t.Fatalf("the token URL must be optional: %v", err)
	}
	for i := 0; i < 2; i++ {
		if _, err := New().Ask(context.Background(), connection, Request{Messages: []Turn{TurnOf(models.AIChatRoleUser, "hi")}}); err != nil {
			t.Fatalf("ask %d: %v", i, err)
		}
	}
	// call 1: JWT A; call 2 (second ask, cached A) -> 401; call 3: re-signed B.
	if calls.Load() != 3 || bearers[0] != bearers[1] || bearers[1] == bearers[2] {
		t.Errorf("calls = %d, bearers cached/re-signed wrongly", calls.Load())
	}
}

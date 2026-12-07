package ai

// The litellm-oidc-pkjwt connection: an AI gateway (typically LiteLLM) behind an
// OIDC authorization server. The gateway takes a Bearer access token obtained with
// the client credentials grant, the client authenticating with a JWT assertion
// signed by its own private key (private_key_jwt, RFC 7523). Bodies, tool calls and
// answers are the OpenAI or Anthropic ones (the connection's standard): only the
// authentication and the URL change.

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"software.sslmate.com/src/go-pkcs12"

	"cwmerch-api/internal/models"
)

const (
	// OIDCAssertionType is the client_assertion_type of a private_key_jwt request.
	OIDCAssertionType = "urn:ietf:params:oauth:client-assertion-type:jwt-bearer"
	oidcAssertionTTL  = 5 * time.Minute
	// oidcExpiryDelta: a cached access token is renewed this long before it expires.
	oidcExpiryDelta  = 60 * time.Second
	oidcTokenTimeout = 30 * time.Second
	anthropicVersion = "2023-06-01"
)

// The kinds of credentials DetectOIDCCredentials recognizes.
const (
	OIDCCredentialsJSON  = "json"
	OIDCCredentialsP12   = "p12"
	OIDCCredentialsPEM   = "pem"
	OIDCCredentialsEmpty = ""
)

// ErrOIDCCredentials is credentials that are none of the accepted shapes, or that
// do not decode (wrong password, not an RSA key, missing client ID...).
type ErrOIDCCredentials struct{ Reason string }

func (e ErrOIDCCredentials) Error() string { return "ai: OIDC credentials: " + e.Reason }

const oidcExpected = "expected a credentials JSON (client_id, kid, pkcs12, password, scope), " +
	"a PKCS#12 bundle (.p12) in base64 or a PEM RSA private key"

// oidcCredentialsJSON is the credentials JSON document. Other fields (such as uid)
// are ignored: uid is never the client ID.
type oidcCredentialsJSON struct {
	ClientID string `json:"client_id"`
	KID      string `json:"kid"`
	PKCS12   string `json:"pkcs12"`
	Password string `json:"password"`
	Scope    string `json:"scope"`
}

// OIDCConfig is a connection's credentials, decoded and merged with its settings.
type OIDCConfig struct {
	Kind     string
	ClientID string
	KeyID    string
	// TokenURL is optional: empty, no token request is made and the signed JWT
	// (aud = Audience, the connection's base URL) is sent directly as Bearer.
	TokenURL   string
	Audience   string
	Scopes     []string
	PrivateKey *rsa.PrivateKey
}

// ParseOIDCScopes splits a scope list separated by spaces or commas.
func ParseOIDCScopes(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == '\t' })
}

// decodeBase64Loose decodes std or raw base64, whitespace and line breaks ignored.
func decodeBase64Loose(s string) ([]byte, error) {
	s = strings.Join(strings.Fields(s), "")
	if s == "" {
		return nil, errors.New("empty")
	}
	if b, err := base64.StdEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.RawStdEncoding.DecodeString(strings.TrimRight(s, "="))
}

// decodePKCS12 decodes a base64 PKCS#12 bundle, tolerating a second base64 layer.
func decodePKCS12(s string) ([]byte, bool) {
	der, err := decodeBase64Loose(s)
	if err != nil || len(der) == 0 {
		return nil, false
	}
	if der[0] == 0x30 { // ASN.1 SEQUENCE
		return der, true
	}
	if inner, err := decodeBase64Loose(string(der)); err == nil && len(inner) > 0 && inner[0] == 0x30 {
		return inner, true
	}
	return nil, false
}

// credentialsJSON reads raw as a credentials JSON, plain or in base64.
func credentialsJSON(raw string) (oidcCredentialsJSON, bool) {
	var doc oidcCredentialsJSON
	try := func(b []byte) bool {
		b = []byte(strings.TrimSpace(string(b)))
		return len(b) > 0 && b[0] == '{' && json.Unmarshal(b, &doc) == nil
	}
	if try([]byte(raw)) {
		return doc, true
	}
	if decoded, err := decodeBase64Loose(raw); err == nil && try(decoded) {
		return doc, true
	}
	return oidcCredentialsJSON{}, false
}

// pemOf returns the PEM text in raw, plain or in base64.
func pemOf(raw string) (string, bool) {
	if strings.Contains(raw, "-----BEGIN ") {
		return raw, true
	}
	if decoded, err := decodeBase64Loose(raw); err == nil && strings.Contains(string(decoded), "-----BEGIN ") {
		return string(decoded), true
	}
	return "", false
}

// DetectOIDCCredentials tells which kind of credentials raw holds (json, p12,
// pem), without decrypting anything; "" when it is empty, an error when it is
// none of them.
func DetectOIDCCredentials(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return OIDCCredentialsEmpty, nil
	}
	if _, ok := credentialsJSON(raw); ok {
		return OIDCCredentialsJSON, nil
	}
	if _, ok := pemOf(raw); ok {
		return OIDCCredentialsPEM, nil
	}
	if _, ok := decodePKCS12(raw); ok {
		return OIDCCredentialsP12, nil
	}
	return "", ErrOIDCCredentials{Reason: oidcExpected}
}

// decodeP12Key opens a PKCS#12 bundle, trying each password as given, trimmed,
// then trimmed with a trailing newline; the key must be RSA.
func decodeP12Key(der []byte, passwords ...string) (*rsa.PrivateKey, error) {
	var candidates []string
	seen := map[string]bool{}
	for _, p := range passwords {
		t := strings.TrimSpace(p)
		for _, c := range []string{p, t, t + "\n"} {
			if !seen[c] {
				seen[c] = true
				candidates = append(candidates, c)
			}
		}
	}
	var (
		key any
		err error
	)
	for _, password := range candidates {
		key, _, _, err = pkcs12.DecodeChain(der, password)
		if err == nil || !errors.Is(err, pkcs12.ErrIncorrectPassword) {
			break
		}
	}
	if err != nil {
		if errors.Is(err, pkcs12.ErrIncorrectPassword) {
			return nil, ErrOIDCCredentials{Reason: "incorrect PKCS#12 password"}
		}
		return nil, ErrOIDCCredentials{Reason: "cannot decode the PKCS#12 bundle: " + err.Error()}
	}
	rsaKey, ok := key.(*rsa.PrivateKey)
	if !ok {
		return nil, ErrOIDCCredentials{Reason: fmt.Sprintf("the PKCS#12 private key is %T, RSA required", key)}
	}
	return rsaKey, nil
}

// parsePEMKey reads the first PKCS#8 or PKCS#1 RSA private key of a PEM text.
func parsePEMKey(text string) (*rsa.PrivateKey, error) {
	data := []byte(text)
	for {
		var block *pem.Block
		block, data = pem.Decode(data)
		if block == nil {
			return nil, ErrOIDCCredentials{Reason: "no PRIVATE KEY block in the PEM text"}
		}
		if block.Type != "PRIVATE KEY" && block.Type != "RSA PRIVATE KEY" {
			continue
		}
		if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
			return key, nil
		}
		key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
		if err != nil {
			return nil, ErrOIDCCredentials{Reason: "cannot parse the PEM private key: " + err.Error()}
		}
		rsaKey, ok := key.(*rsa.PrivateKey)
		if !ok {
			return nil, ErrOIDCCredentials{Reason: fmt.Sprintf("the PEM private key is %T, RSA required", key)}
		}
		return rsaKey, nil
	}
}

// ParseOIDCConfig decodes a litellm-oidc-pkjwt connection's credentials (its
// Token) and merges them with its settings: client ID, key ID and password from
// the settings win over the JSON ones; the settings' scopes override the JSON
// scope. Errors say what is missing or wrong, never the secret.
func ParseOIDCConfig(connection models.AIConnection) (OIDCConfig, error) {
	raw := strings.TrimSpace(connection.Token)
	kind, err := DetectOIDCCredentials(raw)
	if err != nil {
		return OIDCConfig{}, err
	}
	cfg := OIDCConfig{Kind: kind, ClientID: strings.TrimSpace(connection.ClientID),
		KeyID: strings.TrimSpace(connection.KeyID), TokenURL: strings.TrimSpace(connection.TokenURL),
		Audience: strings.TrimSpace(connection.BaseURL),
		Scopes:   ParseOIDCScopes(connection.Scopes)}

	switch kind {
	case OIDCCredentialsEmpty:
		return OIDCConfig{}, ErrOIDCCredentials{Reason: "missing: " + oidcExpected}
	case OIDCCredentialsJSON:
		doc, _ := credentialsJSON(raw)
		if cfg.ClientID == "" {
			cfg.ClientID = strings.TrimSpace(doc.ClientID)
		}
		if cfg.KeyID == "" {
			cfg.KeyID = strings.TrimSpace(doc.KID)
		}
		if len(cfg.Scopes) == 0 {
			cfg.Scopes = ParseOIDCScopes(doc.Scope)
		}
		der, ok := decodePKCS12(doc.PKCS12)
		if !ok {
			return OIDCConfig{}, ErrOIDCCredentials{Reason: "the credentials JSON has no valid \"pkcs12\" (base64 PKCS#12 bundle)"}
		}
		passwords := []string{}
		if connection.P12Password != "" {
			passwords = append(passwords, connection.P12Password)
		}
		passwords = append(passwords, doc.Password)
		if cfg.PrivateKey, err = decodeP12Key(der, passwords...); err != nil {
			return OIDCConfig{}, err
		}
	case OIDCCredentialsP12:
		der, _ := decodePKCS12(raw)
		if cfg.PrivateKey, err = decodeP12Key(der, connection.P12Password); err != nil {
			return OIDCConfig{}, err
		}
	case OIDCCredentialsPEM:
		text, _ := pemOf(raw)
		if cfg.PrivateKey, err = parsePEMKey(text); err != nil {
			return OIDCConfig{}, err
		}
	}

	var missing []string
	if cfg.ClientID == "" {
		missing = append(missing, "client ID")
	}
	if cfg.KeyID == "" {
		missing = append(missing, "key ID")
	}
	if len(missing) > 0 {
		return OIDCConfig{}, ErrOIDCCredentials{Reason: "missing " + strings.Join(missing, ", ") +
			" (set it, or add client_id / kid to the credentials JSON)"}
	}
	if cfg.TokenURL != "" {
		if u, err := url.Parse(cfg.TokenURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return OIDCConfig{}, ErrOIDCCredentials{Reason: "the token URL must be an http or https URL"}
		}
	}
	return cfg, nil
}

// oidcDirectClaims is the JWT sent directly as Bearer (no token URL): the
// assertion's claims, plus the scopes when there are any.
type oidcDirectClaims struct {
	jwt.RegisteredClaims
	Scope string `json:"scope,omitempty"`
}

// ClientAssertion signs a private_key_jwt client assertion (RS256, kid header,
// iss = sub = client ID, aud = token URL, 5 minutes, random jti). Without a
// token URL, aud is the connection's base URL and the scopes go in a scope
// claim: that JWT is the Bearer itself.
func (cfg OIDCConfig) ClientAssertion(now time.Time) (string, error) {
	jti := make([]byte, 16)
	if _, err := rand.Read(jti); err != nil {
		return "", err
	}
	audience := cfg.TokenURL
	if audience == "" {
		audience = cfg.Audience
	}
	registered := jwt.RegisteredClaims{
		Issuer:    cfg.ClientID,
		Subject:   cfg.ClientID,
		Audience:  jwt.ClaimStrings{audience},
		IssuedAt:  jwt.NewNumericDate(now),
		NotBefore: jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(oidcAssertionTTL)),
		ID:        hex.EncodeToString(jti),
	}
	var claims jwt.Claims = registered
	if cfg.TokenURL == "" {
		claims = oidcDirectClaims{RegisteredClaims: registered, Scope: strings.Join(cfg.Scopes, " ")}
	}
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	token.Header["kid"] = cfg.KeyID
	return token.SignedString(cfg.PrivateKey)
}

// OIDCEndpoint is the gateway URL for a standard: <base>/v1/chat/completions or
// <base>/v1/messages, without doubling a /v1 the base already ends with.
func OIDCEndpoint(baseURL, standard string) string {
	base := oidcAPIBase(baseURL)
	if standard == models.AIStandardAnthropic {
		return base + "/messages"
	}
	return base + "/chat/completions"
}

// oidcAPIBase is the gateway root with exactly one trailing /v1.
func oidcAPIBase(baseURL string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if !strings.HasSuffix(base, "/v1") {
		base += "/v1"
	}
	return base
}

// oidcEntry is one connection's decoded config and cached access token.
type oidcEntry struct {
	mu     sync.Mutex
	cfg    OIDCConfig
	token  string
	expiry time.Time
}

// oidcCache keeps the decoded credentials and tokens per connection settings
// (a hash of them, so an edit starts afresh), in this process.
var (
	oidcCache  sync.Map // settings hash -> *oidcEntry
	oidcLatest sync.Map // connection id -> its current settings hash
)

func oidcCacheKey(c models.AIConnection) string {
	h := sha256.New()
	for _, part := range []string{c.ID, c.Token, c.P12Password, c.ClientID, c.KeyID, c.TokenURL, c.Scopes, c.BaseURL} {
		h.Write([]byte(part))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func oidcEntryFor(c models.AIConnection) (*oidcEntry, error) {
	key := oidcCacheKey(c)
	if e, ok := oidcCache.Load(key); ok {
		return e.(*oidcEntry), nil
	}
	cfg, err := ParseOIDCConfig(c)
	if err != nil {
		return nil, err
	}
	e, _ := oidcCache.LoadOrStore(key, &oidcEntry{cfg: cfg})
	// One entry per connection: an edited connection forgets its old one.
	if previous, ok := oidcLatest.Swap(c.ID, key); ok && previous.(string) != key {
		oidcCache.Delete(previous)
	}
	return e.(*oidcEntry), nil
}

func (e *oidcEntry) invalidate() {
	e.mu.Lock()
	e.token = ""
	e.mu.Unlock()
}

// accessToken returns the cached token, or requests one at the token endpoint;
// without a token URL, the signed JWT itself (re-signed 60 s before it expires).
func (e *oidcEntry) accessToken(ctx context.Context, client *http.Client) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := time.Now()
	if e.token != "" && (e.expiry.IsZero() || e.expiry.Sub(now) > oidcExpiryDelta) {
		return e.token, nil
	}
	assertion, err := e.cfg.ClientAssertion(now)
	if err != nil {
		return "", fmt.Errorf("ai: sign the OIDC client assertion: %w", err)
	}
	if e.cfg.TokenURL == "" {
		e.token, e.expiry = assertion, now.Add(oidcAssertionTTL)
		return e.token, nil
	}
	form := url.Values{
		"grant_type":            {"client_credentials"},
		"client_assertion_type": {OIDCAssertionType},
		"client_assertion":      {assertion},
	}
	if len(e.cfg.Scopes) > 0 {
		form.Set("scope", strings.Join(e.cfg.Scopes, " "))
	}
	ctx, cancel := context.WithTimeout(ctx, oidcTokenTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.cfg.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("ai: OIDC token request: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", ErrRefused{Status: resp.StatusCode, Detail: "OIDC token endpoint: " + oidcErrorDetail(raw),
			Body: bodyDump(raw), Endpoint: endpointOf(req)}
	}
	var parsed struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || parsed.AccessToken == "" {
		return "", errors.New("ai: the OIDC token endpoint returned no access_token")
	}
	e.token, e.expiry = parsed.AccessToken, time.Time{}
	if parsed.ExpiresIn > 0 {
		e.expiry = now.Add(time.Duration(parsed.ExpiresIn) * time.Second)
	}
	return e.token, nil
}

// oidcErrorDetail reads an OAuth error ("error", "error_description"), else the raw body.
func oidcErrorDetail(raw []byte) string {
	var body struct {
		Error       string `json:"error"`
		Description string `json:"error_description"`
	}
	if json.Unmarshal(raw, &body) == nil && body.Error != "" {
		if body.Description != "" {
			return body.Error + ": " + body.Description
		}
		return body.Error
	}
	return snippet(raw)
}

// askOIDC gets an access token and speaks the connection's standard to the
// gateway with it; a 401 from the gateway drops the token and retries once.
func (c *Client) askOIDC(ctx context.Context, connection models.AIConnection,
	model string, request Request) (Response, error) {
	var entry *oidcEntry
	if c.probe {
		cfg, err := ParseOIDCConfig(connection)
		if err != nil {
			return Response{}, err
		}
		entry = &oidcEntry{cfg: cfg}
		c.oidc = entry
	} else {
		var err error
		if entry, err = oidcEntryFor(connection); err != nil {
			return Response{}, err
		}
	}
	tokenClient := &http.Client{Transport: c.http.Transport, Timeout: oidcTokenTimeout}
	for attempt := 0; ; attempt++ {
		token, err := entry.accessToken(ctx, tokenClient)
		if err != nil {
			return Response{}, err
		}
		gateway := connection
		gateway.Token = token
		gateway.BaseURL = oidcAPIBase(connection.BaseURL)
		var response Response
		if connection.Standard == models.AIStandardAnthropic {
			response, err = c.askAnthropic(ctx, gateway, model, request)
		} else {
			response, err = c.askOpenAI(ctx, gateway, model, request)
		}
		var refused ErrRefused
		if attempt == 0 && !c.probe && errors.As(err, &refused) && refused.Status == http.StatusUnauthorized {
			entry.invalidate()
			continue
		}
		return response, err
	}
}

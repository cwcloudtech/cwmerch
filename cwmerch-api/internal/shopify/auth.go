package shopify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Scopes are the Admin API access scopes the import needs (declared on the
// app's version in the Dev Dashboard, and asked for in the OAuth flow).
const Scopes = "read_products,read_inventory,read_customers"

// Since 2026 a shop's data is read through an app made in Shopify's Dev
// Dashboard, with a client ID and secret:
//   - client credentials grant: when the app and the store belong to the
//     same organization (an app the merchant made for their own store), a
//     token valid 24 h is asked for directly, no browser involved;
//   - authorization code grant (OAuth): otherwise, the merchant approves the
//     app in their Shopify admin and is sent back with a code exchanged for
//     an expiring token (1 h) and its refresh token (90 days).
// A legacy custom app's static Admin API token is still accepted.

// TokenSource gives the access token of each request, renewing it when it
// expires.
type TokenSource interface {
	Token(ctx context.Context) (string, error)
}

// StaticToken is a legacy custom app's Admin API access token (shpat_…).
type StaticToken string

func (t StaticToken) Token(context.Context) (string, error) { return string(t), nil }

// tokenResponse is the answer of /admin/oauth/access_token.
type tokenResponse struct {
	AccessToken      string `json:"access_token"`
	Scope            string `json:"scope"`
	ExpiresIn        int64  `json:"expires_in"`
	RefreshToken     string `json:"refresh_token"`
	RefreshExpiresIn int64  `json:"refresh_token_expires_in"`
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description"`
	Errors           any    `json:"errors"`
}

// ErrInvalidClient: Shopify refuses the client ID or secret.
var ErrInvalidClient = errors.New("Shopify refused the client ID or secret")

// CleanCredential drops what a copy-paste can add to a client ID or secret:
// spaces, line breaks, zero-width and other invisible characters (neither
// ever contains any).
func CleanCredential(v string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || !unicode.IsPrint(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, v)
}

// ErrNotSameOrganization: the client credentials grant is refused because the
// app and the store aren't in the same organization (OAuth is needed).
var ErrNotSameOrganization = errors.New("the app and the store are not in the same Shopify organization")

func httpClient(c *http.Client) *http.Client {
	if c != nil {
		return c
	}
	return &http.Client{Timeout: 30 * time.Second}
}

// tokenRequest posts a grant to the shop's token endpoint.
func tokenRequest(ctx context.Context, hc *http.Client, shop string, form url.Values) (tokenResponse, error) {
	endpoint := "https://" + shop + "/admin/oauth/access_token"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return tokenResponse{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := httpClient(hc).Do(req)
	if err != nil {
		return tokenResponse{}, unreachable("POST", endpoint, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var tr tokenResponse
	_ = json.Unmarshal(raw, &tr)
	if tr.Error == "shop_not_permitted" {
		e := answered(400, ErrNotSameOrganization.Error(), "POST", endpoint, resp, raw)
		e.Err = ErrNotSameOrganization
		return tr, e
	}
	if resp.StatusCode != http.StatusOK || tr.AccessToken == "" {
		msg := strings.TrimSpace(tr.ErrorDescription)
		if msg == "" {
			msg = tr.Error
		}
		if msg == "" && tr.Errors != nil {
			msg = fmt.Sprint(tr.Errors)
		}
		if msg == "" {
			msg = strings.TrimSpace(string(raw[:min(len(raw), 200)]))
		}
		status := resp.StatusCode
		if status == http.StatusOK {
			status = http.StatusBadGateway
		}
		low := strings.ToLower(msg)
		if status == http.StatusUnauthorized || status == http.StatusForbidden || tr.Error == "invalid_client" ||
			strings.Contains(low, "client secret") || strings.Contains(low, "client_secret") || strings.Contains(low, "client id") {
			e := answered(400, "Shopify refused the client ID or secret: "+msg, "POST", endpoint, resp, raw)
			e.Err = ErrInvalidClient
			return tr, e
		}
		return tr, answered(status, fmt.Sprintf("Shopify refused the token request (%d): %s", resp.StatusCode, msg), "POST", endpoint, resp, raw)
	}
	return tr, nil
}

// ClientCredentials asks for tokens with the client credentials grant,
// again a little before each expires.
type ClientCredentials struct {
	Shop, ClientID, ClientSecret string
	HTTP                         *http.Client

	mu      sync.Mutex
	token   string
	scope   string
	expires time.Time
}

func (c *ClientCredentials) Token(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && time.Until(c.expires) > 2*time.Minute {
		return c.token, nil
	}
	tr, err := tokenRequest(ctx, c.HTTP, c.Shop, url.Values{"grant_type": {"client_credentials"}, "client_id": {c.ClientID}, "client_secret": {c.ClientSecret}})
	if err != nil {
		return "", err
	}
	c.token, c.scope = tr.AccessToken, tr.Scope
	c.expires = time.Now().Add(time.Duration(max(tr.ExpiresIn, 60)) * time.Second)
	return c.token, nil
}

// Scope is what the store granted (after a first token).
func (c *ClientCredentials) Scope() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.scope
}

// OAuthToken is an authorization code grant's expiring token, refreshed with
// its refresh token.
type OAuthToken struct {
	Shop, ClientID, ClientSecret string
	HTTP                         *http.Client

	mu      sync.Mutex
	access  string
	refresh string
	scope   string
	expires time.Time // zero: a non-expiring offline token
}

func (o *OAuthToken) set(tr tokenResponse) {
	o.access, o.scope = tr.AccessToken, tr.Scope
	if tr.RefreshToken != "" {
		o.refresh = tr.RefreshToken
	}
	o.expires = time.Time{}
	if tr.ExpiresIn > 0 {
		o.expires = time.Now().Add(time.Duration(tr.ExpiresIn) * time.Second)
	}
}

func (o *OAuthToken) Token(ctx context.Context) (string, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.expires.IsZero() || time.Until(o.expires) > 2*time.Minute || o.refresh == "" {
		return o.access, nil
	}
	tr, err := tokenRequest(ctx, o.HTTP, o.Shop, url.Values{"grant_type": {"refresh_token"}, "client_id": {o.ClientID},
		"client_secret": {o.ClientSecret}, "refresh_token": {o.refresh}})
	if err != nil {
		return "", err
	}
	o.set(tr)
	return o.access, nil
}

// Scope is what the merchant granted.
func (o *OAuthToken) Scope() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.scope
}

// AuthorizeURL is where the merchant approves the app (authorization code
// grant); Shopify sends them back to redirectURI with a code.
func AuthorizeURL(shop, clientID, redirectURI, state string) string {
	q := url.Values{"client_id": {clientID}, "scope": {Scopes}, "redirect_uri": {redirectURI}, "state": {state}}
	return "https://" + shop + "/admin/oauth/authorize?" + q.Encode()
}

// ExchangeCode trades the callback's code for an expiring offline token.
func ExchangeCode(ctx context.Context, hc *http.Client, shop, clientID, clientSecret, code string) (*OAuthToken, error) {
	tr, err := tokenRequest(ctx, hc, shop, url.Values{"client_id": {clientID}, "client_secret": {clientSecret}, "code": {code}, "expiring": {"1"}})
	if err != nil {
		return nil, err
	}
	o := &OAuthToken{Shop: shop, ClientID: clientID, ClientSecret: clientSecret, HTTP: hc}
	o.set(tr)
	return o, nil
}

// VerifyCallback checks the HMAC Shopify signs the callback's query with
// (every parameter but hmac, sorted, joined as key=value with &, HMAC-SHA256
// with the client secret, hex).
func VerifyCallback(q url.Values, clientSecret string) bool {
	given := q.Get("hmac")
	if given == "" {
		return false
	}
	keys := []string{}
	for k := range q {
		if k != "hmac" && k != "signature" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+strings.Join(q[k], ","))
	}
	mac := hmac.New(sha256.New, []byte(clientSecret))
	mac.Write([]byte(strings.Join(parts, "&")))
	want := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(strings.ToLower(given)), []byte(want))
}

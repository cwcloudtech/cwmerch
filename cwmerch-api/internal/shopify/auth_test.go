package shopify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
)

// tokenServer answers /admin/oauth/access_token from the form it receives.
func tokenServer(t *testing.T, seen *[]url.Values, answer func(url.Values) (int, string)) *http.Client {
	return &http.Client{Transport: roundTrip(func(r *http.Request) *http.Response {
		if r.URL.Path != "/admin/oauth/access_token" || r.Method != http.MethodPost ||
			r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
			t.Errorf("unexpected request %s %s %s", r.Method, r.URL, r.Header.Get("Content-Type"))
		}
		raw, _ := io.ReadAll(r.Body)
		form, _ := url.ParseQuery(string(raw))
		*seen = append(*seen, form)
		status, body := answer(form)
		return jsonResp(status, body)
	})}
}

func TestClientCredentials(t *testing.T) {
	var seen []url.Values
	hc := tokenServer(t, &seen, func(f url.Values) (int, string) {
		return 200, `{"access_token":"tok-1","scope":"read_products,read_customers","expires_in":86399}`
	})
	cc := &ClientCredentials{Shop: "s.myshopify.com", ClientID: "id", ClientSecret: "sec", HTTP: hc}
	for i := 0; i < 2; i++ {
		tok, err := cc.Token(context.Background())
		if err != nil || tok != "tok-1" {
			t.Fatalf("token: %s %v", tok, err)
		}
	}
	if len(seen) != 1 || seen[0].Get("grant_type") != "client_credentials" || seen[0].Get("client_id") != "id" || seen[0].Get("client_secret") != "sec" {
		t.Fatalf("requests: %v", seen)
	}
	if cc.Scope() != "read_products,read_customers" {
		t.Fatal(cc.Scope())
	}
	var seen2 []url.Values
	other := &ClientCredentials{Shop: "s.myshopify.com", ClientID: "id", ClientSecret: "sec", HTTP: tokenServer(t, &seen2, func(url.Values) (int, string) {
		return 400, `{"error":"shop_not_permitted","error_description":"Client credentials cannot be performed on this shop."}`
	})}
	if _, err := other.Token(context.Background()); !errors.Is(err, ErrNotSameOrganization) {
		t.Fatalf("not same org: %v", err)
	}
	bad := &ClientCredentials{Shop: "s.myshopify.com", ClientID: "id", ClientSecret: "x", HTTP: tokenServer(t, &seen2, func(url.Values) (int, string) {
		return 401, `{"error":"invalid_client","error_description":"Client authentication failed"}`
	})}
	var apiErr *APIError
	if _, err := bad.Token(context.Background()); !errors.As(err, &apiErr) || apiErr.Status != 400 || !strings.Contains(apiErr.Msg, "client ID or secret") {
		t.Fatalf("bad secret: %v", err)
	}
}

func TestExchangeAndRefresh(t *testing.T) {
	var seen []url.Values
	hc := tokenServer(t, &seen, func(f url.Values) (int, string) {
		if f.Get("grant_type") == "refresh_token" {
			return 200, `{"access_token":"tok-2","scope":"read_products","expires_in":3600,"refresh_token":"ref-2","refresh_token_expires_in":7776000}`
		}
		// a token about to expire: the next use refreshes it
		return 200, `{"access_token":"tok-1","scope":"read_products","expires_in":60,"refresh_token":"ref-1","refresh_token_expires_in":7776000}`
	})
	o, err := ExchangeCode(context.Background(), hc, "s.myshopify.com", "id", "sec", "the-code")
	if err != nil {
		t.Fatal(err)
	}
	if seen[0].Get("code") != "the-code" || seen[0].Get("expiring") != "1" {
		t.Fatalf("exchange: %v", seen[0])
	}
	tok, err := o.Token(context.Background())
	if err != nil || tok != "tok-2" {
		t.Fatalf("refreshed: %s %v", tok, err)
	}
	if seen[1].Get("grant_type") != "refresh_token" || seen[1].Get("refresh_token") != "ref-1" {
		t.Fatalf("refresh: %v", seen[1])
	}
	if tok, _ = o.Token(context.Background()); tok != "tok-2" || len(seen) != 2 {
		t.Fatalf("cached: %s %d", tok, len(seen))
	}
}

func TestVerifyCallback(t *testing.T) {
	q := url.Values{"code": {"abc"}, "shop": {"s.myshopify.com"}, "state": {"xyz"}, "timestamp": {"1700000000"}, "host": {"YWRtaW4="}}
	mac := hmac.New(sha256.New, []byte("sec"))
	mac.Write([]byte("code=abc&host=YWRtaW4=&shop=s.myshopify.com&state=xyz&timestamp=1700000000"))
	q.Set("hmac", hex.EncodeToString(mac.Sum(nil)))
	if !VerifyCallback(q, "sec") {
		t.Fatal("valid signature refused")
	}
	if VerifyCallback(q, "other") {
		t.Fatal("wrong secret accepted")
	}
	q.Set("code", "tampered")
	if VerifyCallback(q, "sec") {
		t.Fatal("tampered query accepted")
	}
	if !strings.Contains(AuthorizeURL("s.myshopify.com", "id", "https://api/cb", "st"), "scope=read_products%2Cread_inventory%2Cread_customers") {
		t.Fatal("authorize url scopes")
	}
}

func TestResolveCandidates(t *testing.T) {
	for in, want := range map[string]string{
		"my-shop": "my-shop.myshopify.com",
		"https://admin.shopify.com/store/my-shop/orders": "my-shop.myshopify.com",
		"My-Shop.myshopify.com":                          "my-shop.myshopify.com",
		"https://www.Jardins.com/products/x":             "www.jardins.com",
		"Jardins Sidi Amor":                              "jardins-sidi-amor.myshopify.com|jardinssidiamor.myshopify.com",
		"Épicerie fine":                                  "epicerie-fine.myshopify.com|epiceriefine.myshopify.com",
		"bad host.com":                                   "",
		"localhost:8080":                                 "localhost.myshopify.com",
	} {
		if got := strings.Join(candidates(in), "|"); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestResolveLookup(t *testing.T) {
	hc := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: roundTrip(func(r *http.Request) *http.Response {
			switch r.URL.Host {
			case "shop-a.myshopify.com": // redirected to its primary domain
				resp := jsonResp(301, "")
				resp.Header.Set("Location", "https://www.shop-a.com/meta.json")
				return resp
			case "www.shop-a.com":
				return jsonResp(200, `{"name":"Shop A","currency":"TND","url":"https://www.shop-a.com","myshopify_domain":"shop-a.myshopify.com"}`)
			case "dev-shop.myshopify.com":
				resp := jsonResp(302, "")
				resp.Header.Set("Location", "https://dev-shop.myshopify.com/password")
				return resp
			case "www.not-shopify.com":
				return jsonResp(200, `{"hello":"world"}`)
			}
			return jsonResp(404, "")
		})}
	ref, err := Resolve(context.Background(), hc, "shop-a")
	if err != nil || ref.Domain != "shop-a.myshopify.com" || ref.Name != "Shop A" || ref.Currency != "TND" {
		t.Fatalf("shop-a: %+v %v", ref, err)
	}
	if ref, err = Resolve(context.Background(), hc, "www.shop-a.com"); err != nil || ref.Domain != "shop-a.myshopify.com" {
		t.Fatalf("domain: %+v %v", ref, err)
	}
	if ref, err = Resolve(context.Background(), hc, "Dev Shop"); err != nil || ref.Domain != "dev-shop.myshopify.com" || !ref.Protected {
		t.Fatalf("protected: %+v %v", ref, err)
	}
	if _, err = Resolve(context.Background(), hc, "www.not-shopify.com"); !errors.Is(err, ErrShopNotFound) {
		t.Fatalf("not shopify: %v", err)
	}
	if _, err = Resolve(context.Background(), hc, "nothing-here"); !errors.Is(err, ErrShopNotFound) {
		t.Fatalf("missing: %v", err)
	}
}

func TestResolvePublicOnly(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:443", "10.0.0.5:443", "192.168.1.1:443", "169.254.169.254:443", "[::1]:443"} {
		if publicOnly("tcp", addr, nil) == nil {
			t.Errorf("%s allowed", addr)
		}
	}
	if err := publicOnly("tcp", "23.227.38.65:443", nil); err != nil {
		t.Errorf("public refused: %v", err)
	}
}

// TestResolveLive asks the real Shopify (SHOPIFY_LIVE=1 only).
func TestResolveLive(t *testing.T) {
	if os.Getenv("SHOPIFY_LIVE") != "1" {
		t.Skip("SHOPIFY_LIVE=1 to run")
	}
	for _, in := range []string{"www.allbirds.com", "weareallbirds", "Allbirds", "this-shop-does-not-exist-xyz123"} {
		ref, err := Resolve(context.Background(), nil, in)
		t.Logf("%s → %+v %v", in, ref, err)
	}
}

func TestInvalidClientAndClean(t *testing.T) {
	var seen []url.Values
	cc := &ClientCredentials{Shop: "s.myshopify.com", ClientID: "id", ClientSecret: "x", HTTP: tokenServer(t, &seen, func(url.Values) (int, string) {
		return 400, `{"error":"invalid_request","error_description":"Missing or invalid client secret"}`
	})}
	_, err := cc.Token(context.Background())
	var apiErr *APIError
	if !errors.Is(err, ErrInvalidClient) || !errors.As(err, &apiErr) || apiErr.Upstream != 400 || !strings.Contains(apiErr.Body, "invalid client secret") ||
		apiErr.Endpoint != "POST https://s.myshopify.com/admin/oauth/access_token" {
		t.Fatalf("invalid client: %v %+v", err, apiErr)
	}
	if got := CleanCredential(" shpss_ab​cd\n12 "); got != "shpss_abcd12" {
		t.Fatalf("clean: %q", got)
	}
}

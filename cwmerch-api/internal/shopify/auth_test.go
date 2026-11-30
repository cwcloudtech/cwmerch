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

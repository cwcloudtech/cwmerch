package shopify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"syscall"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// ShopRef is a store found from what the merchant typed: its handle, its
// myshopify.com address, its own domain or its name.
type ShopRef struct {
	Domain   string `json:"domain"` // xxx.myshopify.com
	Name     string `json:"name,omitempty"`
	Currency string `json:"currency,omitempty"`
	URL      string `json:"url,omitempty"` // the storefront's primary address
	// Protected: the storefront is password-protected (a development or
	// unlaunched store): it exists but its name can't be read.
	Protected bool `json:"protected,omitempty"`
}

// ErrShopNotFound: nothing answers as a Shopify store for this input.
var ErrShopNotFound = errors.New("no Shopify store found for this name or address")

var handlePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

var hostName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)

// publicOnly refuses to connect anywhere but a public address (the domain is
// typed by the merchant: no loopback, private or link-local hosts).
func publicOnly(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsUnspecified() || ip.IsMulticast() || ip.IsInterfaceLocalMulticast() {
		return fmt.Errorf("refused address %s", host)
	}
	return nil
}

// ResolveClient is the HTTP client of the resolution: public addresses only,
// https only, redirects not followed (they are read).
func ResolveClient() *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second, Control: publicOnly}
	return &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{DialContext: dialer.DialContext, TLSHandshakeTimeout: 5 * time.Second,
			ResponseHeaderTimeout: 8 * time.Second, MaxResponseHeaderBytes: 64 << 10},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// handleOf makes a store name a handle candidate ("Jardins Sidi Amor" →
// "jardins-sidi-amor"), the way Shopify suggests it at creation.
func handleOf(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range norm.NFD.String(strings.ToLower(name)) {
		switch {
		case unicode.Is(unicode.Mn, r):
			continue
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case !dash && b.Len() > 0:
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

// candidates are the hosts to ask, from the input.
func candidates(input string) []string {
	v := strings.ToLower(strings.TrimSpace(input))
	v = strings.TrimPrefix(strings.TrimPrefix(v, "https://"), "http://")
	if rest, ok := strings.CutPrefix(v, "admin.shopify.com/store/"); ok {
		v = rest
	}
	if i := strings.IndexAny(v, "/?#"); i >= 0 {
		v = v[:i]
	}
	if i := strings.LastIndexByte(v, ':'); i >= 0 {
		v = v[:i]
	}
	if strings.Contains(v, ".") {
		if !strings.ContainsAny(v, " \t") && hostName.MatchString(v) {
			return []string{v} // xxx.myshopify.com or the store's own domain
		}
		return nil
	}
	if handlePattern.MatchString(v) {
		return []string{v + ".myshopify.com"} // a handle as is
	}
	// a name: the handles Shopify would have suggested from it
	h := handleOf(v)
	if h == "" {
		return nil
	}
	out := []string{h + ".myshopify.com"}
	if compact := strings.ReplaceAll(h, "-", ""); compact != h {
		out = append(out, compact+".myshopify.com")
	}
	return out
}

type metaJSON struct {
	Name            string `json:"name"`
	Currency        string `json:"currency"`
	URL             string `json:"url"`
	MyshopifyDomain string `json:"myshopify_domain"`
}

// lookup asks one host's public /meta.json (following at most two
// redirections, e.g. myshopify.com → the primary domain).
func lookup(ctx context.Context, hc *http.Client, host string) (ShopRef, bool, error) {
	target := "https://" + host + "/meta.json"
	for hop := 0; hop < 3; hop++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			return ShopRef{}, false, err
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "cwmerch-shopify-import")
		resp, err := hc.Do(req)
		if err != nil {
			return ShopRef{}, false, err
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
		resp.Body.Close()
		cur, _ := url.Parse(target)
		switch {
		case resp.StatusCode == http.StatusOK:
			var m metaJSON
			if json.Unmarshal(raw, &m) != nil || !strings.HasSuffix(m.MyshopifyDomain, ".myshopify.com") {
				return ShopRef{}, false, nil // not a Shopify store
			}
			return ShopRef{Domain: m.MyshopifyDomain, Name: m.Name, Currency: m.Currency, URL: m.URL}, true, nil
		case resp.StatusCode >= 300 && resp.StatusCode < 400:
			loc, err := cur.Parse(resp.Header.Get("Location"))
			if err != nil || loc.Scheme != "https" {
				return ShopRef{}, false, nil
			}
			if strings.HasPrefix(loc.Path, "/password") {
				// a password-protected storefront: it exists, its name is hidden
				if strings.HasSuffix(cur.Hostname(), ".myshopify.com") {
					return ShopRef{Domain: cur.Hostname(), Protected: true}, true, nil
				}
				if strings.HasSuffix(loc.Hostname(), ".myshopify.com") {
					return ShopRef{Domain: loc.Hostname(), Protected: true}, true, nil
				}
				return ShopRef{}, false, nil
			}
			if !hostName.MatchString(loc.Hostname()) {
				return ShopRef{}, false, nil
			}
			target = "https://" + loc.Hostname() + "/meta.json"
		default:
			return ShopRef{}, false, nil
		}
	}
	return ShopRef{}, false, nil
}

// Resolve finds the store behind what the merchant typed: its handle
// ("my-shop"), its myshopify.com address, an admin URL, its own domain
// ("www.my-shop.com") or its name ("My Shop", tried as a handle), through
// the storefront's public /meta.json.
func Resolve(ctx context.Context, hc *http.Client, input string) (ShopRef, error) {
	if hc == nil {
		hc = ResolveClient()
	}
	var lastErr error
	for _, host := range candidates(input) {
		ref, ok, err := lookup(ctx, hc, host)
		if err != nil {
			lastErr = err
			continue
		}
		if ok {
			return ref, nil
		}
	}
	if lastErr != nil && ctx.Err() != nil {
		return ShopRef{}, ctx.Err()
	}
	return ShopRef{}, ErrShopNotFound
}

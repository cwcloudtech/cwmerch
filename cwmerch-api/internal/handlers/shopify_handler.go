package handlers

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"cwmerch-api/internal/models"
	"cwmerch-api/internal/shopify"
	"cwmerch-api/internal/store"
	"cwmerch-api/internal/woo"
)

// ShopifyHandler imports a Shopify shop: its CSV exports (products,
// customers, inventory), or its Admin API with a custom app's token.
type ShopifyHandler struct {
	svc        *shopify.Service
	woo        *woo.Store
	audit      auditor
	apiVersion string
	maxBytes   int64
	apiBase    string
	uiBase     string
	// resolve finds a store from its name or address (tests replace it)
	resolve func(ctx context.Context, in string) (shopify.ShopRef, error)

	mu sync.Mutex
	// pending OAuth authorizations, by state (15 minutes)
	pending map[string]shopifyPending
	// OAuth connections, by id, usable by the user who made them (2 hours)
	conns map[string]shopifyConn
	// client credentials token sources, by shop + client id + secret digest
	creds map[string]*shopify.ClientCredentials
}

type shopifyPending struct {
	shop, clientID, clientSecret string
	user                         uint64
	at                           time.Time
}

type shopifyConn struct {
	shop  string
	auth  *shopify.OAuthToken
	user  uint64
	until time.Time
}

// shopifyMaxUpload caps the CSV files of one request.
const shopifyMaxUpload = 100 << 20

func NewShopifyHandler(w *woo.Store, users *store.UserStore, audit *store.AuditStore, imageMaxBytes int64, apiVersion, uiBase string) *ShopifyHandler {
	h := &ShopifyHandler{woo: w, audit: newAuditor(audit), apiVersion: apiVersion, maxBytes: shopifyMaxUpload,
		apiBase: strings.TrimRight(w.APIBase, "/"), uiBase: strings.TrimRight(uiBase, "/"),
		pending: map[string]shopifyPending{}, conns: map[string]shopifyConn{}, creds: map[string]*shopify.ClientCredentials{}}
	h.svc = &shopify.Service{Woo: w, Users: users, Hash: hashPassword, Importer: woo.Importer{APIBase: w.APIBase, MaxBytes: imageMaxBytes}}
	rc := shopify.ResolveClient()
	h.resolve = func(ctx context.Context, in string) (shopify.ShopRef, error) { return shopify.Resolve(ctx, rc, in) }
	return h
}

type shopifyAnalysis struct {
	Files    []shopify.FileReport `json:"files"`
	Currency string               `json:"currency"`
}

// readFiles parses the uploaded CSV files ("files", several allowed).
func (h *ShopifyHandler) readFiles(w http.ResponseWriter, r *http.Request) ([]shopify.FileReport, shopify.Data, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, h.maxBytes)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid upload: send the CSV files in the \"files\" field (100 MB at most)", CodeInvalidRequestBody)
		return nil, shopify.Data{}, false
	}
	files := r.MultipartForm.File["files"]
	if len(files) == 0 {
		writeError(w, http.StatusBadRequest, "No file", "errors.shopifyNoFile")
		return nil, shopify.Data{}, false
	}
	reports := []shopify.FileReport{}
	var all shopify.Data
	for _, fh := range files {
		f, err := fh.Open()
		if err != nil {
			reports = append(reports, shopify.FileReport{Name: fh.Filename, Kind: shopify.KindUnknown, Error: err.Error()})
			continue
		}
		rep, d, err := shopify.ParseFile(fh.Filename, f)
		f.Close()
		if err != nil {
			rep.Error = err.Error()
		}
		reports = append(reports, rep)
		all.Merge(d)
	}
	return reports, all, true
}

// Analyze is POST /v1/admin/shopify/analyze: what the files are and hold
// (nothing is written).
func (h *ShopifyHandler) Analyze(w http.ResponseWriter, r *http.Request) {
	reports, _, ok := h.readFiles(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, shopifyAnalysis{Files: reports, Currency: h.woo.Currency(r.Context())})
}

// ImportFiles is POST /v1/admin/shopify/import: imports the files (202, then
// poll /job). The options are the "options" field (JSON).
func (h *ShopifyHandler) ImportFiles(w http.ResponseWriter, r *http.Request) {
	reports, data, ok := h.readFiles(w, r)
	if !ok {
		return
	}
	opts := shopify.Options{Categories: true, Products: true, Customers: true, Images: true, UpdateExisting: true}
	if raw := r.FormValue("options"); raw != "" {
		if err := json.Unmarshal([]byte(raw), &opts); err != nil {
			writeError(w, http.StatusBadRequest, "Invalid options", CodeInvalidRequestBody)
			return
		}
	}
	if len(data.Products) == 0 && len(data.Customers) == 0 && len(data.Stock) == 0 {
		writeError(w, http.StatusBadRequest, "None of the files is a Shopify products, customers or inventory export", "errors.shopifyNothingToImport")
		return
	}
	job, err := h.svc.StartFiles(data, opts, callerID(r))
	if err != nil {
		writeShopifyError(w, err)
		return
	}
	names := []string{}
	for _, rep := range reports {
		names = append(names, rep.Name+" ("+rep.Kind+")")
	}
	h.audit.record(r, models.AuditShopifyImported, models.AuditSubjectSetting, "shopify", map[string]any{
		"source": "files", "files": names, "products": len(data.Products), "customers": len(data.Customers), "job": job.ID})
	writeJSON(w, http.StatusAccepted, job)
}

// shopifyCredentials: the shop and one way to read it, in this order: an
// OAuth connection made with "Connect with Shopify", a Dev Dashboard app's
// client ID and secret (client credentials grant), or a legacy custom app's
// access token. Nothing of it is stored.
type shopifyCredentials struct {
	Shop         string          `json:"shop"`
	Connection   string          `json:"connection"`
	ClientID     string          `json:"clientId"`
	ClientSecret string          `json:"clientSecret"`
	Token        string          `json:"token"`
	Options      shopify.Options `json:"options"`
}

func randomID() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// sweep drops the expired authorizations and connections (under h.mu).
func (h *ShopifyHandler) sweep() {
	now := time.Now()
	for k, p := range h.pending {
		if now.Sub(p.at) > 15*time.Minute {
			delete(h.pending, k)
		}
	}
	for k, c := range h.conns {
		if now.After(c.until) {
			delete(h.conns, k)
		}
	}
	if len(h.creds) > 50 {
		h.creds = map[string]*shopify.ClientCredentials{}
	}
}

func (h *ShopifyHandler) apiClient(w http.ResponseWriter, r *http.Request) (*shopify.Client, shopifyCredentials, bool) {
	var p shopifyCredentials
	if !decodeJSON(w, r, &p) {
		return nil, p, false
	}
	if p.Connection != "" {
		h.mu.Lock()
		h.sweep()
		c, ok := h.conns[p.Connection]
		h.mu.Unlock()
		if !ok || c.user != callerID(r) {
			writeError(w, http.StatusBadRequest, "The Shopify connection has expired: connect again", "errors.shopifyConnectionExpired")
			return nil, p, false
		}
		p.Shop = c.shop
		return &shopify.Client{Shop: c.shop, Auth: c.auth, Version: h.apiVersion}, p, true
	}
	shop, ok := h.shopDomain(w, r, p.Shop)
	if !ok {
		return nil, p, false
	}
	p.Shop = shop
	id, secret := shopify.CleanCredential(p.ClientID), shopify.CleanCredential(p.ClientSecret)
	switch {
	case id != "" && secret != "":
		sum := sha256.Sum256([]byte(secret))
		key := shop + "|" + id + "|" + hex.EncodeToString(sum[:])
		h.mu.Lock()
		h.sweep()
		cc := h.creds[key]
		if cc == nil {
			cc = &shopify.ClientCredentials{Shop: shop, ClientID: id, ClientSecret: secret}
			h.creds[key] = cc
		}
		h.mu.Unlock()
		return &shopify.Client{Shop: shop, Auth: cc, Version: h.apiVersion}, p, true
	case strings.TrimSpace(p.Token) != "":
		return &shopify.Client{Shop: shop, Auth: shopify.StaticToken(strings.TrimSpace(p.Token)), Version: h.apiVersion}, p, true
	}
	writeError(w, http.StatusBadRequest, "The app's client ID and secret are required", "errors.shopifyCredentialsRequired")
	return nil, p, false
}

// shopDomain is the store's myshopify.com address: what was typed when it is
// one (or a handle), else what its storefront says (its own domain, its name).
func (h *ShopifyHandler) shopDomain(w http.ResponseWriter, r *http.Request, in string) (string, bool) {
	v := strings.ToLower(strings.TrimSpace(in))
	if shop, err := shopify.NormalizeShop(v); err == nil && (strings.HasSuffix(strings.SplitN(strings.TrimPrefix(strings.TrimPrefix(v, "https://"), "http://"), "/", 2)[0], ".myshopify.com") || !strings.ContainsAny(v, ". ")) {
		return shop, true
	}
	ref, err := h.resolve(r.Context(), in)
	if err != nil {
		writeError(w, http.StatusBadRequest, "No Shopify store found for this name or address", "errors.shopifyShopNotFound")
		return "", false
	}
	return ref.Domain, true
}

// redirectURI is the OAuth callback to add to the app's redirect URLs.
func (h *ShopifyHandler) redirectURI() string { return h.apiBase + "/v1/shopify/oauth/callback" }

// Config is GET /v1/admin/shopify/config: what the app's configuration needs.
func (h *ShopifyHandler) Config(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"redirectUri": h.redirectURI(), "scopes": shopify.Scopes, "apiVersion": h.apiVersion})
}

// OAuthStart is POST /v1/admin/shopify/oauth/start {shop, clientId,
// clientSecret}: the Shopify page where the merchant approves the app.
func (h *ShopifyHandler) OAuthStart(w http.ResponseWriter, r *http.Request) {
	var p shopifyCredentials
	if !decodeJSON(w, r, &p) {
		return
	}
	shop, ok := h.shopDomain(w, r, p.Shop)
	if !ok {
		return
	}
	id, secret := shopify.CleanCredential(p.ClientID), shopify.CleanCredential(p.ClientSecret)
	if id == "" || secret == "" {
		writeError(w, http.StatusBadRequest, "The app's client ID and secret are required", "errors.shopifyCredentialsRequired")
		return
	}
	if h.apiBase == "" {
		writeError(w, http.StatusServiceUnavailable, "The API's public URL (CWMERCH_API_URL) is not configured", "errors.uploadsNotConfigured")
		return
	}
	state := randomID()
	h.mu.Lock()
	h.sweep()
	h.pending[state] = shopifyPending{shop: shop, clientID: id, clientSecret: secret, user: callerID(r), at: time.Now()}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]string{"url": shopify.AuthorizeURL(shop, id, h.redirectURI(), state), "redirectUri": h.redirectURI()})
}

// OAuthCallback is GET /v1/shopify/oauth/callback (public: Shopify sends the
// merchant's browser back here): checks the state and the HMAC, exchanges the
// code and goes back to the import page with a connection id.
func (h *ShopifyHandler) OAuthCallback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	back := func(params url.Values) {
		http.Redirect(w, r, h.uiBase+"/admin/shopify-import?"+params.Encode(), http.StatusFound)
	}
	fail := func(code string) { back(url.Values{"shopifyError": {code}}) }
	h.mu.Lock()
	h.sweep()
	p, ok := h.pending[q.Get("state")]
	delete(h.pending, q.Get("state"))
	h.mu.Unlock()
	if !ok {
		fail("state")
		return
	}
	if q.Get("error") != "" {
		fail("denied")
		return
	}
	if shop, err := shopify.NormalizeShop(q.Get("shop")); err != nil || shop != p.shop || !shopify.VerifyCallback(q, p.clientSecret) {
		fail("signature")
		return
	}
	auth, err := shopify.ExchangeCode(r.Context(), nil, p.shop, p.clientID, p.clientSecret, q.Get("code"))
	if err != nil {
		// what Shopify answered, for the page's error console
		detail := err.Error()
		var apiErr *shopify.APIError
		if errors.As(err, &apiErr) {
			detail = fmt.Sprintf("provider: shopify\nHTTP %d\n%s\n\n%s", apiErr.Upstream, apiErr.Endpoint, apiErr.Body)
		}
		if len(detail) > 1500 {
			detail = detail[:1500]
		}
		back(url.Values{"shopifyError": {"exchange"}, "shopifyDetail": {detail}})
		return
	}
	id := randomID()
	h.mu.Lock()
	h.conns[id] = shopifyConn{shop: p.shop, auth: auth, user: p.user, until: time.Now().Add(2 * time.Hour)}
	h.mu.Unlock()
	back(url.Values{"connection": {id}, "shop": {p.shop}})
}

type shopifyTest struct {
	shopify.ShopInfo
	LocalCurrency string `json:"localCurrency"`
}

// Test is POST /v1/admin/shopify/test: checks the shop and token, and
// counts what there is to import. The token is never stored.
func (h *ShopifyHandler) Test(w http.ResponseWriter, r *http.Request) {
	c, _, ok := h.apiClient(w, r)
	if !ok {
		return
	}
	info, err := c.Info(r.Context())
	if err != nil {
		writeShopifyError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, shopifyTest{ShopInfo: info, LocalCurrency: h.woo.Currency(r.Context())})
}

// ImportAPI is POST /v1/admin/shopify/import-api: imports from the Admin API
// (202, then poll /job). The token is only kept for the import's duration.
func (h *ShopifyHandler) ImportAPI(w http.ResponseWriter, r *http.Request) {
	c, p, ok := h.apiClient(w, r)
	if !ok {
		return
	}
	info, err := c.Info(r.Context())
	if err != nil {
		writeShopifyError(w, err)
		return
	}
	job, err := h.svc.StartAPI(c, info, p.Options, callerID(r))
	if err != nil {
		writeShopifyError(w, err)
		return
	}
	h.audit.record(r, models.AuditShopifyImported, models.AuditSubjectSetting, "shopify", map[string]any{
		"source": "api", "shop": c.Shop, "options": p.Options, "job": job.ID})
	writeJSON(w, http.StatusAccepted, job)
}

// Job is GET /v1/admin/shopify/job: the running or last import.
func (h *ShopifyHandler) Job(w http.ResponseWriter, r *http.Request) {
	j := h.svc.Current()
	if j == nil {
		writeError(w, http.StatusNotFound, "No import has been run", "errors.shopifyNoJob")
		return
	}
	writeJSON(w, http.StatusOK, j)
}

// writeShopifyError answers a failed Shopify call with, for the back
// office's error console, what Shopify actually answered (HTTP status,
// endpoint, request id, body) - the same detail as a failed AI call.
func writeShopifyError(w http.ResponseWriter, err error) {
	var apiErr *shopify.APIError
	if errors.Is(err, shopify.ErrRunning) {
		writeError(w, http.StatusConflict, err.Error(), "errors.shopifyImportRunning")
		return
	}
	d := aiErrorDetail{Provider: "shopify", CID: w.Header().Get("X-Cid")}
	status, code, msg := http.StatusBadGateway, "errors.shopifyUnreachable", "Shopify could not be reached: "+err.Error()
	if errors.As(err, &apiErr) {
		d.Status, d.Endpoint, d.Body = apiErr.Upstream, apiErr.Endpoint, apiErr.Body
		if apiErr.RequestID != "" {
			d.Endpoint += " (x-request-id: " + apiErr.RequestID + ")"
		}
		if apiErr.Upstream == 0 {
			d.Error = apiErr.Msg
		}
		status, code, msg = http.StatusBadGateway, "errors.shopifyAPI", apiErr.Msg
		if apiErr.Status == 400 || apiErr.Status == 401 || apiErr.Status == 403 || apiErr.Status == 404 {
			status = http.StatusBadRequest
		}
	} else {
		d.Error = err.Error()
	}
	if errors.Is(err, shopify.ErrInvalidClient) {
		status, code = http.StatusBadRequest, "errors.shopifyInvalidClient"
	}
	if errors.Is(err, shopify.ErrNotSameOrganization) {
		status, code = http.StatusBadRequest, "errors.shopifyNotSameOrganization"
		msg = "The app and the store are not in the same Shopify organization: connect with Shopify (OAuth) instead"
	}
	// written as is (not as a server error): the cause is Shopify's, shown
	writeJSON(w, status, map[string]any{"message": msg, "i18n_code": code, "detail": d})
}

// Resolve is GET /v1/admin/shopify/resolve?shop=: the store behind a
// handle, a myshopify.com address, the store's own domain or its name.
func (h *ShopifyHandler) Resolve(w http.ResponseWriter, r *http.Request) {
	in := strings.TrimSpace(r.URL.Query().Get("shop"))
	if in == "" || len(in) > 200 {
		writeError(w, http.StatusBadRequest, "The store's name or address is required", "errors.shopifyInvalidShop")
		return
	}
	ref, err := h.resolve(r.Context(), in)
	if err != nil {
		writeError(w, http.StatusNotFound, "No Shopify store found for this name or address", "errors.shopifyShopNotFound")
		return
	}
	writeJSON(w, http.StatusOK, ref)
}

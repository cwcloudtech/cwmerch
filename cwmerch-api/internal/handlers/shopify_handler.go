package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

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
	// client builds the API client (tests point it elsewhere).
	client func(shop, token string) *shopify.Client
}

// shopifyMaxUpload caps the CSV files of one request.
const shopifyMaxUpload = 100 << 20

func NewShopifyHandler(w *woo.Store, users *store.UserStore, audit *store.AuditStore, imageMaxBytes int64, apiVersion string) *ShopifyHandler {
	h := &ShopifyHandler{woo: w, audit: newAuditor(audit), apiVersion: apiVersion, maxBytes: shopifyMaxUpload}
	h.svc = &shopify.Service{Woo: w, Users: users, Hash: hashPassword, Importer: woo.Importer{APIBase: w.APIBase, MaxBytes: imageMaxBytes}}
	h.client = func(shop, token string) *shopify.Client {
		return &shopify.Client{Shop: shop, Token: token, Version: h.apiVersion}
	}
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

type shopifyCredentials struct {
	Shop    string          `json:"shop"`
	Token   string          `json:"token"`
	Options shopify.Options `json:"options"`
}

func (h *ShopifyHandler) apiClient(w http.ResponseWriter, r *http.Request) (*shopify.Client, shopifyCredentials, bool) {
	var p shopifyCredentials
	if !decodeJSON(w, r, &p) {
		return nil, p, false
	}
	shop, err := shopify.NormalizeShop(p.Shop)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error(), "errors.shopifyInvalidShop")
		return nil, p, false
	}
	if strings.TrimSpace(p.Token) == "" {
		writeError(w, http.StatusBadRequest, "The Admin API access token is required", "errors.shopifyTokenRequired")
		return nil, p, false
	}
	return h.client(shop, strings.TrimSpace(p.Token)), p, true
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

func writeShopifyError(w http.ResponseWriter, err error) {
	var apiErr *shopify.APIError
	switch {
	case errors.Is(err, shopify.ErrRunning):
		writeError(w, http.StatusConflict, err.Error(), "errors.shopifyImportRunning")
	case errors.As(err, &apiErr):
		status := http.StatusBadGateway
		if apiErr.Status == 401 || apiErr.Status == 403 || apiErr.Status == 404 {
			status = http.StatusBadRequest
		}
		writeError(w, status, apiErr.Msg, "errors.shopifyAPI")
	default:
		writeError(w, http.StatusBadGateway, "Shopify could not be reached: "+err.Error(), "errors.shopifyUnreachable")
	}
}

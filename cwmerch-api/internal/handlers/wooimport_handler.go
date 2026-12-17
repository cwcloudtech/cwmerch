package handlers

import (
	"context"
	"errors"
	"net/http"
	"time"

	"cwmerch-api/internal/db"
	"cwmerch-api/internal/infra"
	"cwmerch-api/internal/models"
	"cwmerch-api/internal/secrets"
	"cwmerch-api/internal/shopify"
	"cwmerch-api/internal/store"
	"cwmerch-api/internal/woo"
	"cwmerch-api/internal/wooimport"
)

// WooImportHandler imports another WooCommerce shop (a WordPress +
// WooCommerce site or another cwmerch shop): read from its MySQL / MariaDB or
// PostgreSQL database (SELECT only), its images downloaded from its address,
// written by the Shopify import's importer (package shopify: the same rules).
// The database clone copies a database of THIS shop; this brings another
// shop's content into it.
type WooImportHandler struct {
	// Infra shares the import lock between instances (in the database): one
	// import from another shop at a time.
	Infra  *infra.Service
	svc    *shopify.Service
	woo    *woo.Store
	audit  auditor
	sealer *secrets.Sealer
	// main is this shop's database (an import from itself is refused)
	main db.Config
	// open connects (tests replace it)
	open func(ctx context.Context, c wooimport.Conn, main db.Config) (*wooimport.Reader, error)
}

func NewWooImportHandler(w *woo.Store, main db.Config, users *store.UserStore, audit *store.AuditStore, imageMaxBytes int64, sealer *secrets.Sealer) *WooImportHandler {
	return &WooImportHandler{woo: w, main: main, sealer: sealer, audit: newAuditor(audit), open: wooimport.Open,
		svc: &shopify.Service{Woo: w, Users: users, Hash: hashPassword, Importer: woo.Importer{APIBase: w.APIBase, MaxBytes: imageMaxBytes}}}
}

// wooImportSettingName is the cwmerch_settings row of the saved connection.
const wooImportSettingName = "woocommerceImport"

// wooImportSaved is the last connection that worked (its password sealed).
type wooImportSaved struct {
	wooimport.Conn
	SavedAt time.Time `json:"savedAt,omitempty"`
	SavedBy uint64    `json:"savedBy,omitempty"`
}

type wooImportPayload struct {
	wooimport.Conn
	Options shopify.Options `json:"options"`
}

// wooImportConfig is GET /config: the saved connection, never its password.
type wooImportConfig struct {
	wooimport.Conn
	HasPassword bool `json:"hasPassword"`
	// CanSave: a secret key is configured (a password is never stored in
	// clear: without it, it is asked each time)
	CanSave bool      `json:"canSave"`
	SavedAt time.Time `json:"savedAt,omitempty"`
}

func (h *WooImportHandler) saved(ctx context.Context) wooImportSaved {
	var sv wooImportSaved
	_, _, _ = h.woo.Setting(ctx, wooImportSettingName, &sv)
	return sv
}

// Config is GET /v1/admin/woocommerce/config.
func (h *WooImportHandler) Config(w http.ResponseWriter, r *http.Request) {
	sv := h.saved(r.Context())
	out := wooImportConfig{Conn: sv.Conn, HasPassword: sv.Password != "", CanSave: h.sealer.Configured(), SavedAt: sv.SavedAt}
	out.Password = ""
	writeJSON(w, http.StatusOK, out)
}

// fill completes the request with the saved password (same host, database
// and user, the password left empty).
func (h *WooImportHandler) fill(ctx context.Context, c *wooimport.Conn) {
	if c.Password != "" || !h.sealer.Configured() {
		return
	}
	sv := h.saved(ctx)
	if sv.Password == "" || sv.Host != c.Host || sv.Database != c.Database || sv.Type != c.Type || sv.User != c.User {
		return
	}
	if plain, err := h.sealer.Open(sv.Password); err == nil {
		c.Password = plain
	}
}

// remember stores the connection that just worked (its password sealed).
func (h *WooImportHandler) remember(r *http.Request, c wooimport.Conn) {
	if !h.sealer.Configured() {
		return
	}
	sv := wooImportSaved{Conn: c, SavedAt: time.Now().UTC(), SavedBy: callerID(r)}
	if c.Password != "" {
		sealed, err := h.sealer.Seal(c.Password)
		if err != nil {
			return
		}
		sv.Password = sealed
	}
	old := h.saved(r.Context())
	oldPlain := ""
	if old.Password != "" {
		oldPlain, _ = h.sealer.Open(old.Password)
	}
	same := old.Conn
	same.Password = ""
	cur := c
	cur.Password = ""
	if same == cur && oldPlain == c.Password {
		return // unchanged
	}
	if err := h.woo.SaveSetting(r.Context(), wooImportSettingName, sv, callerID(r)); err == nil {
		h.audit.record(r, models.AuditSettingsUpdated, models.AuditSubjectSetting, wooImportSettingName,
			map[string]any{"host": c.Host, "database": c.Database, "user": c.User})
	}
}

// ForgetCredentials is DELETE /v1/admin/woocommerce/credentials.
func (h *WooImportHandler) ForgetCredentials(w http.ResponseWriter, r *http.Request) {
	if err := h.woo.SaveSetting(r.Context(), wooImportSettingName, wooImportSaved{}, callerID(r)); err != nil {
		writeWooError(w, err)
		return
	}
	h.audit.record(r, models.AuditSettingsUpdated, models.AuditSubjectSetting, wooImportSettingName, map[string]any{"forgotten": true})
	w.WriteHeader(http.StatusNoContent)
}

// connect opens the database of the request.
func (h *WooImportHandler) connect(w http.ResponseWriter, r *http.Request) (*wooimport.Reader, wooImportPayload, bool) {
	var p wooImportPayload
	if !decodeJSON(w, r, &p) {
		return nil, p, false
	}
	h.fill(r.Context(), &p.Conn)
	rd, err := h.open(r.Context(), p.Conn, h.main)
	if err != nil {
		writeWooImportError(w, err)
		return nil, p, false
	}
	_ = p.Conn.Clean() // the defaults (port, prefix) Open applied
	return rd, p, true
}

func writeWooImportError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, shopify.ErrRunning):
		writeError(w, http.StatusConflict, err.Error(), "errors.shopifyImportRunning")
	case errors.Is(err, wooimport.ErrSettings):
		writeError(w, http.StatusBadRequest, err.Error(), "errors.wooImportSettings")
	case errors.Is(err, wooimport.ErrNotWoo):
		writeError(w, http.StatusBadRequest, err.Error(), "errors.wooImportNotFound")
	case errors.Is(err, wooimport.ErrSameDB):
		writeError(w, http.StatusBadRequest, err.Error(), "errors.wooImportSameDb")
	default:
		// the database's own answer (wrong password, unknown host...),
		// the password kept out: the admin needs it to fix the settings
		writeError(w, http.StatusBadRequest, err.Error(), "errors.wooImportConnection")
	}
}

type wooImportTest struct {
	wooimport.Info
	LocalCurrency string `json:"localCurrency"`
}

// Test is POST /v1/admin/woocommerce/test: connects, shows the shop (its
// name, counts) and remembers the connection.
func (h *WooImportHandler) Test(w http.ResponseWriter, r *http.Request) {
	rd, p, ok := h.connect(w, r)
	if !ok {
		return
	}
	defer rd.Close()
	info, err := rd.Info(r.Context())
	if err != nil {
		writeWooImportError(w, err)
		return
	}
	h.remember(r, p.Conn)
	writeJSON(w, http.StatusOK, wooImportTest{Info: info, LocalCurrency: h.woo.Currency(r.Context())})
}

// Import is POST /v1/admin/woocommerce/import: imports (202, then poll /job).
func (h *WooImportHandler) Import(w http.ResponseWriter, r *http.Request) {
	rd, p, ok := h.connect(w, r)
	if !ok {
		return
	}
	info, err := rd.Info(r.Context())
	if err != nil {
		rd.Close()
		writeWooImportError(w, err)
		return
	}
	h.remember(r, p.Conn)
	lease, ok := jobLock(w, r, h.Infra, "shopify-import", shopify.ErrRunning.Error(), "errors.shopifyImportRunning")
	if !ok {
		rd.Close()
		return
	}
	p.Options.Theme = false // the look is not brought
	job, err := h.svc.StartSource("woocommerce", rd.Label(), rd, info.Products, info.Customers, p.Options, callerID(r))
	if err != nil {
		rd.Close()
		lease.Release()
		writeWooImportError(w, err)
		return
	}
	// the connection closes with the job
	go func() {
		for !h.importDone() {
			time.Sleep(2 * time.Second)
		}
		rd.Close()
	}()
	lease.ReleaseWhen(h.importDone)
	h.audit.record(r, models.AuditWooCommerceImported, models.AuditSubjectSetting, "woocommerce", map[string]any{
		"shop": rd.Label(), "type": p.Type, "cwmerch": info.CWMerch, "options": p.Options, "job": job.ID})
	writeJSON(w, http.StatusAccepted, job)
}

func (h *WooImportHandler) importDone() bool {
	j := h.svc.Current()
	return j == nil || j.Status != "running"
}

// Job is GET /v1/admin/woocommerce/job: the running or last import.
func (h *WooImportHandler) Job(w http.ResponseWriter, r *http.Request) {
	j := h.svc.Current()
	if j == nil {
		writeError(w, http.StatusNotFound, "No import has been run", "errors.shopifyNoJob")
		return
	}
	writeJSON(w, http.StatusOK, j)
}

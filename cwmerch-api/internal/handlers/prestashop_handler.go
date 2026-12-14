package handlers

import (
	"context"
	"errors"
	"net/http"
	"time"

	"cwmerch-api/internal/infra"
	"cwmerch-api/internal/models"
	"cwmerch-api/internal/prestashop"
	"cwmerch-api/internal/secrets"
	"cwmerch-api/internal/shopify"
	"cwmerch-api/internal/store"
	"cwmerch-api/internal/woo"
)

// PrestashopHandler imports a PrestaShop shop: read from its MySQL / MariaDB
// database (SELECT only), its images downloaded from its address, written by
// the Shopify import's importer (package shopify: the same rules).
type PrestashopHandler struct {
	// Infra shares the import lock between instances (in the database): one
	// import from another shop (Shopify or PrestaShop) at a time.
	Infra  *infra.Service
	svc    *shopify.Service
	woo    *woo.Store
	audit  auditor
	sealer *secrets.Sealer
	// open connects (tests replace it)
	open func(ctx context.Context, c prestashop.Conn) (*prestashop.Reader, error)
}

func NewPrestashopHandler(w *woo.Store, users *store.UserStore, audit *store.AuditStore, imageMaxBytes int64, sealer *secrets.Sealer) *PrestashopHandler {
	return &PrestashopHandler{woo: w, sealer: sealer, audit: newAuditor(audit), open: prestashop.Open,
		svc: &shopify.Service{Woo: w, Users: users, Hash: hashPassword, Importer: woo.Importer{APIBase: w.APIBase, MaxBytes: imageMaxBytes}}}
}

// prestashopSettingName is the cwmerch_settings row of the saved connection.
const prestashopSettingName = "prestashopImport"

// prestashopSaved is the last connection that worked (its password sealed).
type prestashopSaved struct {
	prestashop.Conn
	SavedAt time.Time `json:"savedAt,omitempty"`
	SavedBy uint64    `json:"savedBy,omitempty"`
}

type prestashopPayload struct {
	prestashop.Conn
	Options shopify.Options `json:"options"`
}

// prestashopConfig is GET /config: the saved connection, never its password.
type prestashopConfig struct {
	prestashop.Conn
	HasPassword bool `json:"hasPassword"`
	// CanSave: a secret key is configured (a password is never stored in
	// clear: without it, it is asked each time)
	CanSave bool      `json:"canSave"`
	SavedAt time.Time `json:"savedAt,omitempty"`
}

func (h *PrestashopHandler) saved(ctx context.Context) prestashopSaved {
	var sv prestashopSaved
	_, _, _ = h.woo.Setting(ctx, prestashopSettingName, &sv)
	return sv
}

// Config is GET /v1/admin/prestashop/config.
func (h *PrestashopHandler) Config(w http.ResponseWriter, r *http.Request) {
	sv := h.saved(r.Context())
	out := prestashopConfig{Conn: sv.Conn, HasPassword: sv.Password != "", CanSave: h.sealer.Configured(), SavedAt: sv.SavedAt}
	out.Password = ""
	writeJSON(w, http.StatusOK, out)
}

// fill completes the request with the saved password (same host, database
// and user, the password left empty).
func (h *PrestashopHandler) fill(ctx context.Context, c *prestashop.Conn) {
	if c.Password != "" || !h.sealer.Configured() {
		return
	}
	sv := h.saved(ctx)
	if sv.Password == "" || sv.Host != c.Host || sv.Database != c.Database || sv.User != c.User {
		return
	}
	if plain, err := h.sealer.Open(sv.Password); err == nil {
		c.Password = plain
	}
}

// remember stores the connection that just worked (its password sealed).
func (h *PrestashopHandler) remember(r *http.Request, c prestashop.Conn) {
	if !h.sealer.Configured() {
		return
	}
	sv := prestashopSaved{Conn: c, SavedAt: time.Now().UTC(), SavedBy: callerID(r)}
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
	if err := h.woo.SaveSetting(r.Context(), prestashopSettingName, sv, callerID(r)); err == nil {
		h.audit.record(r, models.AuditSettingsUpdated, models.AuditSubjectSetting, prestashopSettingName,
			map[string]any{"host": c.Host, "database": c.Database, "user": c.User})
	}
}

// ForgetCredentials is DELETE /v1/admin/prestashop/credentials.
func (h *PrestashopHandler) ForgetCredentials(w http.ResponseWriter, r *http.Request) {
	if err := h.woo.SaveSetting(r.Context(), prestashopSettingName, prestashopSaved{}, callerID(r)); err != nil {
		writeWooError(w, err)
		return
	}
	h.audit.record(r, models.AuditSettingsUpdated, models.AuditSubjectSetting, prestashopSettingName, map[string]any{"forgotten": true})
	w.WriteHeader(http.StatusNoContent)
}

// connect opens the database of the request.
func (h *PrestashopHandler) connect(w http.ResponseWriter, r *http.Request) (*prestashop.Reader, prestashopPayload, bool) {
	var p prestashopPayload
	if !decodeJSON(w, r, &p) {
		return nil, p, false
	}
	h.fill(r.Context(), &p.Conn)
	rd, err := h.open(r.Context(), p.Conn)
	if err != nil {
		writePrestashopError(w, err)
		return nil, p, false
	}
	rd.IncludeTax = h.woo.OptionOr(r.Context(), "woocommerce_prices_include_tax", "no") == "yes"
	_ = p.Conn.Clean() // the defaults (prefix, port) Open applied
	return rd, p, true
}

func writePrestashopError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, shopify.ErrRunning):
		writeError(w, http.StatusConflict, err.Error(), "errors.shopifyImportRunning")
	case errors.Is(err, prestashop.ErrSettings):
		writeError(w, http.StatusBadRequest, err.Error(), "errors.prestashopSettings")
	case errors.Is(err, prestashop.ErrNotPresta):
		writeError(w, http.StatusBadRequest, err.Error(), "errors.prestashopNotFound")
	default:
		// the database's own answer (wrong password, unknown host...),
		// the password kept out: the admin needs it to fix the settings
		writeError(w, http.StatusBadRequest, err.Error(), "errors.prestashopConnection")
	}
}

type prestashopTest struct {
	prestashop.Info
	Theme         prestashop.Theme `json:"theme"`
	LocalCurrency string           `json:"localCurrency"`
}

// Test is POST /v1/admin/prestashop/test: connects, shows the shop (version,
// languages, counts, look) and remembers the connection.
func (h *PrestashopHandler) Test(w http.ResponseWriter, r *http.Request) {
	rd, p, ok := h.connect(w, r)
	if !ok {
		return
	}
	defer rd.Close()
	info, err := rd.Info(r.Context())
	if err != nil {
		writePrestashopError(w, err)
		return
	}
	h.remember(r, p.Conn)
	writeJSON(w, http.StatusOK, prestashopTest{Info: info, Theme: rd.Theme(r.Context()), LocalCurrency: h.woo.Currency(r.Context())})
}

// Import is POST /v1/admin/prestashop/import: imports (202, then poll /job).
func (h *PrestashopHandler) Import(w http.ResponseWriter, r *http.Request) {
	rd, p, ok := h.connect(w, r)
	if !ok {
		return
	}
	info, err := rd.Info(r.Context())
	if err != nil {
		rd.Close()
		writePrestashopError(w, err)
		return
	}
	h.remember(r, p.Conn)
	lease, ok := jobLock(w, r, h.Infra, "shopify-import", shopify.ErrRunning.Error(), "errors.shopifyImportRunning")
	if !ok {
		rd.Close()
		return
	}
	job, err := h.svc.StartSource("prestashop", rd.Label(), rd, info.Products, info.Customers, p.Options, callerID(r))
	if err != nil {
		rd.Close()
		lease.Release()
		writePrestashopError(w, err)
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
	h.audit.record(r, models.AuditPrestashopImported, models.AuditSubjectSetting, "prestashop", map[string]any{
		"shop": rd.Label(), "version": info.Version, "options": p.Options, "job": job.ID})
	writeJSON(w, http.StatusAccepted, job)
}

func (h *PrestashopHandler) importDone() bool {
	j := h.svc.Current()
	return j == nil || j.Status != "running"
}

// Job is GET /v1/admin/prestashop/job: the running or last import.
func (h *PrestashopHandler) Job(w http.ResponseWriter, r *http.Request) {
	j := h.svc.Current()
	if j == nil {
		writeError(w, http.StatusNotFound, "No import has been run", "errors.shopifyNoJob")
		return
	}
	writeJSON(w, http.StatusOK, j)
}

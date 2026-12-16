package handlers

import (
	"context"
	"errors"
	"net/http"
	"time"

	"cwmerch-api/internal/infra"
	"cwmerch-api/internal/magento"
	"cwmerch-api/internal/models"
	"cwmerch-api/internal/secrets"
	"cwmerch-api/internal/shopify"
	"cwmerch-api/internal/store"
	"cwmerch-api/internal/woo"
)

// MagentoHandler imports a Magento 2 shop: read from its MySQL / MariaDB
// database (SELECT only), its images downloaded from its media address,
// written by the Shopify import's importer (package shopify: the same
// rules).
type MagentoHandler struct {
	// Infra shares the import lock between instances (in the database): one
	// import from another shop at a time.
	Infra  *infra.Service
	svc    *shopify.Service
	woo    *woo.Store
	audit  auditor
	sealer *secrets.Sealer
	// open connects (tests replace it)
	open func(ctx context.Context, c magento.Conn) (*magento.Reader, error)
}

func NewMagentoHandler(w *woo.Store, users *store.UserStore, audit *store.AuditStore, imageMaxBytes int64, sealer *secrets.Sealer) *MagentoHandler {
	return &MagentoHandler{woo: w, sealer: sealer, audit: newAuditor(audit), open: magento.Open,
		svc: &shopify.Service{Woo: w, Users: users, Hash: hashPassword, Importer: woo.Importer{APIBase: w.APIBase, MaxBytes: imageMaxBytes}}}
}

// magentoSettingName is the cwmerch_settings row of the saved connection.
const magentoSettingName = "magentoImport"

// magentoSaved is the last connection that worked (its password sealed).
type magentoSaved struct {
	magento.Conn
	SavedAt time.Time `json:"savedAt,omitempty"`
	SavedBy uint64    `json:"savedBy,omitempty"`
}

type magentoPayload struct {
	magento.Conn
	Options shopify.Options `json:"options"`
}

// magentoConfig is GET /config: the saved connection, never its password.
type magentoConfig struct {
	magento.Conn
	HasPassword bool `json:"hasPassword"`
	// CanSave: a secret key is configured (a password is never stored in
	// clear: without it, it is asked each time)
	CanSave bool      `json:"canSave"`
	SavedAt time.Time `json:"savedAt,omitempty"`
}

func (h *MagentoHandler) saved(ctx context.Context) magentoSaved {
	var sv magentoSaved
	_, _, _ = h.woo.Setting(ctx, magentoSettingName, &sv)
	return sv
}

// Config is GET /v1/admin/magento/config.
func (h *MagentoHandler) Config(w http.ResponseWriter, r *http.Request) {
	sv := h.saved(r.Context())
	out := magentoConfig{Conn: sv.Conn, HasPassword: sv.Password != "", CanSave: h.sealer.Configured(), SavedAt: sv.SavedAt}
	out.Password = ""
	writeJSON(w, http.StatusOK, out)
}

// fill completes the request with the saved password (same host, database
// and user, the password left empty).
func (h *MagentoHandler) fill(ctx context.Context, c *magento.Conn) {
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
func (h *MagentoHandler) remember(r *http.Request, c magento.Conn) {
	if !h.sealer.Configured() {
		return
	}
	sv := magentoSaved{Conn: c, SavedAt: time.Now().UTC(), SavedBy: callerID(r)}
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
	if err := h.woo.SaveSetting(r.Context(), magentoSettingName, sv, callerID(r)); err == nil {
		h.audit.record(r, models.AuditSettingsUpdated, models.AuditSubjectSetting, magentoSettingName,
			map[string]any{"host": c.Host, "database": c.Database, "user": c.User})
	}
}

// ForgetCredentials is DELETE /v1/admin/magento/credentials.
func (h *MagentoHandler) ForgetCredentials(w http.ResponseWriter, r *http.Request) {
	if err := h.woo.SaveSetting(r.Context(), magentoSettingName, magentoSaved{}, callerID(r)); err != nil {
		writeWooError(w, err)
		return
	}
	h.audit.record(r, models.AuditSettingsUpdated, models.AuditSubjectSetting, magentoSettingName, map[string]any{"forgotten": true})
	w.WriteHeader(http.StatusNoContent)
}

// connect opens the database of the request.
func (h *MagentoHandler) connect(w http.ResponseWriter, r *http.Request) (*magento.Reader, magentoPayload, bool) {
	var p magentoPayload
	if !decodeJSON(w, r, &p) {
		return nil, p, false
	}
	h.fill(r.Context(), &p.Conn)
	rd, err := h.open(r.Context(), p.Conn)
	if err != nil {
		writeMagentoError(w, err)
		return nil, p, false
	}
	rd.IncludeTax = h.woo.OptionOr(r.Context(), "woocommerce_prices_include_tax", "no") == "yes"
	_ = p.Conn.Clean() // the defaults (port) Open applied
	return rd, p, true
}

func writeMagentoError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, shopify.ErrRunning):
		writeError(w, http.StatusConflict, err.Error(), "errors.shopifyImportRunning")
	case errors.Is(err, magento.ErrSettings):
		writeError(w, http.StatusBadRequest, err.Error(), "errors.magentoSettings")
	case errors.Is(err, magento.ErrNotMagento):
		writeError(w, http.StatusBadRequest, err.Error(), "errors.magentoNotFound")
	case errors.Is(err, magento.ErrVersion):
		writeError(w, http.StatusBadRequest, err.Error(), "errors.magentoVersion")
	default:
		// the database's own answer (wrong password, unknown host...),
		// the password kept out: the admin needs it to fix the settings
		writeError(w, http.StatusBadRequest, err.Error(), "errors.magentoConnection")
	}
}

type magentoTest struct {
	magento.Info
	LocalCurrency string `json:"localCurrency"`
}

// Test is POST /v1/admin/magento/test: connects, shows the shop (store
// views, counts) and remembers the connection.
func (h *MagentoHandler) Test(w http.ResponseWriter, r *http.Request) {
	rd, p, ok := h.connect(w, r)
	if !ok {
		return
	}
	defer rd.Close()
	info, err := rd.Info(r.Context())
	if err != nil {
		writeMagentoError(w, err)
		return
	}
	h.remember(r, p.Conn)
	writeJSON(w, http.StatusOK, magentoTest{Info: info, LocalCurrency: h.woo.Currency(r.Context())})
}

// Import is POST /v1/admin/magento/import: imports (202, then poll /job).
func (h *MagentoHandler) Import(w http.ResponseWriter, r *http.Request) {
	rd, p, ok := h.connect(w, r)
	if !ok {
		return
	}
	info, err := rd.Info(r.Context())
	if err != nil {
		rd.Close()
		writeMagentoError(w, err)
		return
	}
	h.remember(r, p.Conn)
	lease, ok := jobLock(w, r, h.Infra, "shopify-import", shopify.ErrRunning.Error(), "errors.shopifyImportRunning")
	if !ok {
		rd.Close()
		return
	}
	p.Options.Theme = false // not read from Magento
	p.Options.Only = rd.ResolveOnly(r.Context(), p.Options.Only)
	job, err := h.svc.StartSource("magento", rd.Label(), rd, info.Products, info.Customers, p.Options, callerID(r))
	if err != nil {
		rd.Close()
		lease.Release()
		writeMagentoError(w, err)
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
	h.audit.record(r, models.AuditMagentoImported, models.AuditSubjectSetting, "magento", map[string]any{
		"shop": rd.Label(), "store": info.Store, "options": p.Options, "job": job.ID})
	writeJSON(w, http.StatusAccepted, job)
}

func (h *MagentoHandler) importDone() bool {
	j := h.svc.Current()
	return j == nil || j.Status != "running"
}

// Job is GET /v1/admin/magento/job: the running or last import.
func (h *MagentoHandler) Job(w http.ResponseWriter, r *http.Request) {
	j := h.svc.Current()
	if j == nil {
		writeError(w, http.StatusNotFound, "No import has been run", "errors.shopifyNoJob")
		return
	}
	writeJSON(w, http.StatusOK, j)
}

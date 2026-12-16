package handlers

import (
	"context"
	"errors"
	"net/http"
	"time"

	"cwmerch-api/internal/infra"
	"cwmerch-api/internal/models"
	"cwmerch-api/internal/odoo"
	"cwmerch-api/internal/secrets"
	"cwmerch-api/internal/shopify"
	"cwmerch-api/internal/store"
	"cwmerch-api/internal/woo"
)

// OdooHandler imports an Odoo shop: read from its PostgreSQL database
// (SELECT only) or through its external API (a user's API key), its images
// downloaded from its website, written by the Shopify import's importer
// (package shopify: the same rules).
type OdooHandler struct {
	// Infra shares the import lock between instances (in the database): one
	// import from another shop at a time.
	Infra  *infra.Service
	svc    *shopify.Service
	woo    *woo.Store
	audit  auditor
	sealer *secrets.Sealer
	// open connects (tests replace it)
	open func(ctx context.Context, c odoo.Conn) (*odoo.Reader, error)
}

func NewOdooHandler(w *woo.Store, users *store.UserStore, audit *store.AuditStore, imageMaxBytes int64, sealer *secrets.Sealer) *OdooHandler {
	return &OdooHandler{woo: w, sealer: sealer, audit: newAuditor(audit), open: odoo.Open,
		svc: &shopify.Service{Woo: w, Users: users, Hash: hashPassword, Importer: woo.Importer{APIBase: w.APIBase, MaxBytes: imageMaxBytes}}}
}

// odooSettingName is the cwmerch_settings row of the saved connections.
const odooSettingName = "odooImport"

// odooSaved are the last connections that worked, one per mode (their
// password or API key sealed).
type odooSaved struct {
	DB  odoo.Conn `json:"db"`
	API odoo.Conn `json:"api"`
	// SavedAt / SavedBy: the last change
	SavedAt time.Time `json:"savedAt,omitempty"`
	SavedBy uint64    `json:"savedBy,omitempty"`
}

func (sv *odooSaved) of(mode string) *odoo.Conn {
	if mode == odoo.ModeAPI {
		return &sv.API
	}
	return &sv.DB
}

// secret is a connection's password (db) or API key (api).
func secret(c *odoo.Conn) *string {
	if c.Mode == odoo.ModeAPI {
		return &c.APIKey
	}
	return &c.Password
}

type odooPayload struct {
	odoo.Conn
	Options shopify.Options `json:"options"`
}

// odooConfigConn is a saved connection without its secret.
type odooConfigConn struct {
	odoo.Conn
	HasSecret bool `json:"hasSecret"`
}

// odooConfig is GET /config: the saved connections, never their secrets.
type odooConfig struct {
	DB  odooConfigConn `json:"db"`
	API odooConfigConn `json:"api"`
	// CanSave: a secret key is configured (a password or API key is never
	// stored in clear: without it, it is asked each time)
	CanSave bool      `json:"canSave"`
	SavedAt time.Time `json:"savedAt,omitempty"`
}

func (h *OdooHandler) saved(ctx context.Context) odooSaved {
	var sv odooSaved
	_, _, _ = h.woo.Setting(ctx, odooSettingName, &sv)
	return sv
}

// Config is GET /v1/admin/odoo/config.
func (h *OdooHandler) Config(w http.ResponseWriter, r *http.Request) {
	sv := h.saved(r.Context())
	view := func(c odoo.Conn) odooConfigConn {
		out := odooConfigConn{Conn: c, HasSecret: c.Password != "" || c.APIKey != ""}
		out.Password, out.APIKey = "", ""
		return out
	}
	writeJSON(w, http.StatusOK, odooConfig{DB: view(sv.DB), API: view(sv.API), CanSave: h.sealer.Configured(), SavedAt: sv.SavedAt})
}

// sameTarget: the same database / Odoo and user.
func sameTarget(a, b odoo.Conn) bool {
	if a.Mode == odoo.ModeAPI {
		return a.URL == b.URL && a.Database == b.Database && a.Login == b.Login
	}
	return a.Host == b.Host && a.Database == b.Database && a.User == b.User
}

// fill completes the request with the saved secret (same target, the
// secret left empty).
func (h *OdooHandler) fill(ctx context.Context, c *odoo.Conn) {
	if c.Mode == "" {
		c.Mode = odoo.ModeDB
	}
	if *secret(c) != "" || !h.sealer.Configured() {
		return
	}
	sv := h.saved(ctx)
	old := sv.of(c.Mode)
	if *secret(old) == "" || !sameTarget(*c, *old) {
		return
	}
	if plain, err := h.sealer.Open(*secret(old)); err == nil {
		*secret(c) = plain
	}
}

// remember stores the connection that just worked (its secret sealed).
func (h *OdooHandler) remember(r *http.Request, c odoo.Conn) {
	if !h.sealer.Configured() {
		return
	}
	sv := h.saved(r.Context())
	old := *sv.of(c.Mode)
	oldPlain := ""
	if *secret(&old) != "" {
		oldPlain, _ = h.sealer.Open(*secret(&old))
	}
	plain := *secret(&c)
	cur, prev := c, old
	*secret(&cur), *secret(&prev) = "", ""
	if cur == prev && oldPlain == plain {
		return // unchanged
	}
	if plain != "" {
		sealed, err := h.sealer.Seal(plain)
		if err != nil {
			return
		}
		*secret(&cur) = sealed
	}
	*sv.of(c.Mode) = cur
	sv.SavedAt, sv.SavedBy = time.Now().UTC(), callerID(r)
	if err := h.woo.SaveSetting(r.Context(), odooSettingName, sv, callerID(r)); err == nil {
		h.audit.record(r, models.AuditSettingsUpdated, models.AuditSubjectSetting, odooSettingName,
			map[string]any{"mode": c.Mode, "host": c.Host, "url": c.URL, "database": c.Database, "user": c.User, "login": c.Login})
	}
}

// ForgetCredentials is DELETE /v1/admin/odoo/credentials?mode=db|api
// (both when absent).
func (h *OdooHandler) ForgetCredentials(w http.ResponseWriter, r *http.Request) {
	sv := h.saved(r.Context())
	switch mode := r.URL.Query().Get("mode"); mode {
	case odoo.ModeDB, odoo.ModeAPI:
		*sv.of(mode) = odoo.Conn{}
	default:
		sv = odooSaved{}
	}
	sv.SavedAt, sv.SavedBy = time.Now().UTC(), callerID(r)
	if err := h.woo.SaveSetting(r.Context(), odooSettingName, sv, callerID(r)); err != nil {
		writeWooError(w, err)
		return
	}
	h.audit.record(r, models.AuditSettingsUpdated, models.AuditSubjectSetting, odooSettingName, map[string]any{"forgotten": r.URL.Query().Get("mode")})
	w.WriteHeader(http.StatusNoContent)
}

// connect opens the shop of the request.
func (h *OdooHandler) connect(w http.ResponseWriter, r *http.Request) (*odoo.Reader, odooPayload, bool) {
	var p odooPayload
	if !decodeJSON(w, r, &p) {
		return nil, p, false
	}
	h.fill(r.Context(), &p.Conn)
	rd, err := h.open(r.Context(), p.Conn)
	if err != nil {
		writeOdooError(w, err)
		return nil, p, false
	}
	rd.IncludeTax = h.woo.OptionOr(r.Context(), "woocommerce_prices_include_tax", "no") == "yes"
	_ = p.Conn.Clean() // the defaults Open applied
	if p.Conn.Mode == odoo.ModeAPI && p.Conn.Database == "" {
		if in, err := rd.Info(r.Context()); err == nil {
			p.Conn.Database = in.Database
		}
	}
	return rd, p, true
}

func writeOdooError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, shopify.ErrRunning):
		writeError(w, http.StatusConflict, err.Error(), "errors.shopifyImportRunning")
	case errors.Is(err, odoo.ErrSettings):
		writeError(w, http.StatusBadRequest, err.Error(), "errors.odooSettings")
	case errors.Is(err, odoo.ErrNotOdoo):
		writeError(w, http.StatusBadRequest, err.Error(), "errors.odooNotFound")
	case errors.Is(err, odoo.ErrVersion):
		writeError(w, http.StatusBadRequest, err.Error(), "errors.odooVersion")
	case errors.Is(err, odoo.ErrAuth):
		writeError(w, http.StatusBadRequest, err.Error(), "errors.odooAuth")
	default:
		// the server's own answer (wrong password, unknown host...), the
		// secret kept out: the admin needs it to fix the settings
		writeError(w, http.StatusBadRequest, err.Error(), "errors.odooConnection")
	}
}

type odooTest struct {
	odoo.Info
	LocalCurrency string `json:"localCurrency"`
}

// Test is POST /v1/admin/odoo/test: connects, shows the shop (version,
// languages, counts) and remembers the connection.
func (h *OdooHandler) Test(w http.ResponseWriter, r *http.Request) {
	rd, p, ok := h.connect(w, r)
	if !ok {
		return
	}
	defer rd.Close()
	info, err := rd.Info(r.Context())
	if err != nil {
		writeOdooError(w, err)
		return
	}
	h.remember(r, p.Conn)
	writeJSON(w, http.StatusOK, odooTest{Info: info, LocalCurrency: h.woo.Currency(r.Context())})
}

// Import is POST /v1/admin/odoo/import: imports (202, then poll /job).
func (h *OdooHandler) Import(w http.ResponseWriter, r *http.Request) {
	rd, p, ok := h.connect(w, r)
	if !ok {
		return
	}
	info, err := rd.Info(r.Context())
	if err != nil {
		rd.Close()
		writeOdooError(w, err)
		return
	}
	h.remember(r, p.Conn)
	lease, ok := jobLock(w, r, h.Infra, "shopify-import", shopify.ErrRunning.Error(), "errors.shopifyImportRunning")
	if !ok {
		rd.Close()
		return
	}
	p.Options.Theme = false // not read from Odoo
	p.Options.Only = rd.ResolveOnly(r.Context(), p.Options.Only)
	job, err := h.svc.StartSource("odoo", rd.Label(), rd, info.Products, info.Customers, p.Options, callerID(r))
	if err != nil {
		rd.Close()
		lease.Release()
		writeOdooError(w, err)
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
	h.audit.record(r, models.AuditOdooImported, models.AuditSubjectSetting, "odoo", map[string]any{
		"shop": rd.Label(), "mode": p.Conn.Mode, "version": info.Version, "options": p.Options, "job": job.ID})
	writeJSON(w, http.StatusAccepted, job)
}

func (h *OdooHandler) importDone() bool {
	j := h.svc.Current()
	return j == nil || j.Status != "running"
}

// Job is GET /v1/admin/odoo/job: the running or last import.
func (h *OdooHandler) Job(w http.ResponseWriter, r *http.Request) {
	j := h.svc.Current()
	if j == nil {
		writeError(w, http.StatusNotFound, "No import has been run", "errors.shopifyNoJob")
		return
	}
	writeJSON(w, http.StatusOK, j)
}

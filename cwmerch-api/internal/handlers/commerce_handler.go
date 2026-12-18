package handlers

import (
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"cwmerch-api/internal/email"
	"cwmerch-api/internal/invoicing"
	"cwmerch-api/internal/middleware"
	"cwmerch-api/internal/models"
	"cwmerch-api/internal/payments"
	"cwmerch-api/internal/store"
	"cwmerch-api/internal/woo"
	"cwmerch-api/internal/wooemail"
)

// CommerceHandler serves the shop switch, online payments and invoices.
type CommerceHandler struct {
	auditor
	woo      *woo.Store
	payments *payments.Service
	invoices *invoicing.Service
	mailer   *wooemail.Mailer
	// notify posts to Discord (optional)
	notify func(text string)
	users  *store.UserStore
	sender *email.Sender
}

// WithSender wires the raw email sender (test emails).
func (h *CommerceHandler) WithSender(s *email.Sender) *CommerceHandler {
	h.sender = s
	return h
}

// WithNotifier sets the Discord notifications (invoices issued by hand,
// number changes).
func (h *CommerceHandler) WithNotifier(fn func(text string)) *CommerceHandler {
	h.notify = fn
	return h
}

func (h *CommerceHandler) discord(text string) {
	if h.notify != nil {
		h.notify(text)
	}
}

func docLabel(inv invoicing.Invoice) string {
	if inv.Model.Document == invoicing.DocPurchaseOrder {
		return "purchase order"
	}
	return "invoice"
}

func NewCommerceHandler(w *woo.Store, p *payments.Service, inv *invoicing.Service, mailer *wooemail.Mailer, users *store.UserStore, audit *store.AuditStore) *CommerceHandler {
	return &CommerceHandler{auditor: newAuditor(audit), woo: w, payments: p, invoices: inv, mailer: mailer, users: users}
}

// ------------------------------------------------------------------ shop switch

// RequireShopOpen refuses the public storefront when the shop is switched off.
func (h *CommerceHandler) RequireShopOpen(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !h.woo.ShopConfig(r.Context()).ShopEnabled {
			writeError(w, http.StatusForbidden, "The shop is closed", "errors.shopDisabled")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// PreprodGate reserves a route to the shop's administrators (WordPress
// administrators and shop managers) while the shop is in preprod mode:
// signed out 401 (errors.preprodSignIn), any other account 403
// (errors.preprod). Off, the route is unchanged (an expired token is still
// ignored where it was). auth is the API's authentication (JWT or API key).
func (h *CommerceHandler) PreprodGate(auth func(http.Handler) http.Handler) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		check := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			userID, _ := middleware.UserIDFromContext(r.Context())
			user, err := h.users.FindByID(r.Context(), userID)
			if err != nil || !models.CanManageShop(user.Role) {
				writeError(w, http.StatusForbidden, "The shop is in preprod: administrators only", "errors.preprod")
				return
			}
			next.ServeHTTP(w, r)
		})
		authed := auth(check)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !h.woo.Preprod(r.Context()) {
				next.ServeHTTP(w, r)
				return
			}
			w.Header().Set("X-Robots-Tag", "noindex, nofollow")
			if r.Header.Get("X-Api-Key") == "" && !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
				writeError(w, http.StatusUnauthorized, "The shop is in preprod: sign in as an administrator", "errors.preprodSignIn")
				return
			}
			authed.ServeHTTP(w, r)
		})
	}
}

// RegistrationAllowed tells the user handler whether sign-up is open.
func (h *CommerceHandler) RegistrationAllowed(r *http.Request) bool {
	c := h.woo.ShopConfig(r.Context())
	// preprod: only the administrators' sign-in
	return c.RegistrationEnabled && (c.Preprod == nil || !*c.Preprod)
}

func (h *CommerceHandler) ShopConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.woo.ShopConfig(r.Context()))
}

// UpdateShopConfig is PUT /v1/admin/shop-config: a partial update, the
// fields left out keep their value (the body is decoded over the current
// config: {"shippingAddressFirst":true} must not close the shop).
func (h *CommerceHandler) UpdateShopConfig(w http.ResponseWriter, r *http.Request) {
	c := h.woo.ShopConfig(r.Context())
	if !decodeJSON(w, r, &c) {
		return
	}
	saved, err := h.woo.SaveShopConfig(r.Context(), c, callerID(r))
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditSettingsUpdated, models.AuditSubjectSetting, "shop", map[string]any{"shopEnabled": saved.ShopEnabled,
		"registrationEnabled": saved.RegistrationEnabled, "preprod": saved.Preprod != nil && *saved.Preprod})
	writeJSON(w, http.StatusOK, saved)
}

// ------------------------------------------------------------------ payment providers (admin)

func (h *CommerceHandler) Providers(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.payments.Providers(r.Context()))
}

func (h *CommerceHandler) UpdateProvider(w http.ResponseWriter, r *http.Request) {
	var u payments.ProviderUpdate
	if !decodeJSON(w, r, &u) {
		return
	}
	p, err := h.payments.Update(r.Context(), chi.URLParam(r, "id"), u, callerID(r))
	if err != nil {
		writeWooError(w, err)
		return
	}
	changed := []string{}
	for k, v := range u.Secrets {
		if strings.TrimSpace(v) != "" {
			changed = append(changed, k)
		}
	}
	h.record(r, models.AuditGatewayUpdated, models.AuditSubjectSetting, "payment:"+p.ID,
		map[string]any{"enabled": p.Enabled, "mode": p.Mode, "secretsChanged": changed})
	writeJSON(w, http.StatusOK, p)
}

func (h *CommerceHandler) TestProvider(w http.ResponseWriter, r *http.Request) {
	if err := h.payments.Test(r.Context(), chi.URLParam(r, "id")); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "message": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Connection OK"})
}

// ------------------------------------------------------------------ payments (shop)

func (h *CommerceHandler) orderByKey(w http.ResponseWriter, r *http.Request) (woo.Order, bool) {
	o, err := h.woo.OrderByKey(r.Context(), idParam(r, "id"), r.URL.Query().Get("key"))
	if err != nil {
		writeWooError(w, err)
		return woo.Order{}, false
	}
	return o, true
}

func publicOrder(o woo.Order) woo.Order {
	o.CustomerIPAddress, o.CustomerUserAgent = "", ""
	return o
}

// PaymentStatus is GET /v1/shop/orders/{id}/payment?key=: asks the provider.
func (h *CommerceHandler) PaymentStatus(w http.ResponseWriter, r *http.Request) {
	o, ok := h.orderByKey(w, r)
	if !ok {
		return
	}
	status := payments.StatusPending
	if h.payments.IsOnline(o.PaymentMethod) {
		var err error
		status, o, err = h.payments.Sync(r.Context(), o.ID)
		if err != nil {
			writeWooError(w, err)
			return
		}
	} else if o.PaidAt != nil || o.Status == "processing" || o.Status == "completed" {
		status = payments.StatusPaid
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": status, "order": publicOrder(o)})
}

// Pay is POST /v1/shop/orders/{id}/pay?key=: a new payment for a pending order.
func (h *CommerceHandler) Pay(w http.ResponseWriter, r *http.Request) {
	o, ok := h.orderByKey(w, r)
	if !ok {
		return
	}
	if status, synced, err := h.payments.Sync(r.Context(), o.ID); err == nil && status == payments.StatusPaid {
		writeJSON(w, http.StatusConflict, map[string]any{"message": "This order is already paid", "i18n_code": "errors.orderAlreadyPaid", "order": publicOrder(synced)})
		return
	}
	if o.Status == "failed" {
		var err error
		if o, err = h.woo.SetStatus(r.Context(), o.ID, "pending", "New payment attempt.", false); err != nil {
			writeWooError(w, err)
			return
		}
	}
	sess, err := h.payments.Start(r.Context(), o)
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"payment": sess})
}

// Webhook is the providers' callback: /v1/payments/{provider}/webhook.
func (h *CommerceHandler) Webhook(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	status, err := h.payments.Webhook(r.Context(), chi.URLParam(r, "provider"), r, body)
	if err != nil {
		writeError(w, status, err.Error(), "errors.paymentWebhook")
		return
	}
	writeJSON(w, status, map[string]string{"status": "ok"})
}

// ------------------------------------------------------------------ invoicing (admin)

func (h *CommerceHandler) InvoicingSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.invoices.Settings(r.Context()))
}

func (h *CommerceHandler) UpdateInvoicingSettings(w http.ResponseWriter, r *http.Request) {
	var s invoicing.Settings
	if !decodeJSON(w, r, &s) {
		return
	}
	saved, err := h.invoices.SaveSettings(r.Context(), s, callerID(r))
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditSettingsUpdated, models.AuditSubjectSetting, "invoicing", map[string]any{"taxMode": saved.TaxMode, "country": saved.Country})
	writeJSON(w, http.StatusOK, saved)
}

func (h *CommerceHandler) CountryDefaults(w http.ResponseWriter, r *http.Request) {
	rows, err := h.invoices.CountryDefaults(r.Context())
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (h *CommerceHandler) CountryDefault(w http.ResponseWriter, r *http.Request) {
	row, err := h.invoices.CountryDefault(r.Context(), chi.URLParam(r, "iso"))
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, row)
}

func (h *CommerceHandler) SaveCountryDefault(w http.ResponseWriter, r *http.Request) {
	var row invoicing.CountryDefaults
	if !decodeJSON(w, r, &row) {
		return
	}
	saved, err := h.invoices.SaveCountryDefault(r.Context(), chi.URLParam(r, "iso"), row)
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditSettingsUpdated, models.AuditSubjectSetting, "countryDefaults:"+strings.ToUpper(chi.URLParam(r, "iso")),
		map[string]any{"taxMode": saved.TaxMode, "vatRate": saved.DefaultVatRate, "stamp": saved.StampAmount})
	writeJSON(w, http.StatusOK, saved)
}

func (h *CommerceHandler) DeleteCountryDefault(w http.ResponseWriter, r *http.Request) {
	iso := strings.ToUpper(chi.URLParam(r, "iso"))
	if err := h.invoices.DeleteCountryDefault(r.Context(), iso); err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditSettingsUpdated, models.AuditSubjectSetting, "countryDefaults:"+iso, map[string]any{"deleted": true})
	writeJSON(w, http.StatusOK, map[string]string{"country": iso})
}

type applyDefaultsPayload struct {
	Country       string `json:"country"`
	CreateTaxRate bool   `json:"createTaxRate"`
}

func (h *CommerceHandler) ApplyDefaults(w http.ResponseWriter, r *http.Request) {
	var p applyDefaultsPayload
	if !decodeJSON(w, r, &p) {
		return
	}
	set, err := h.invoices.ApplyDefaults(r.Context(), p.Country, p.CreateTaxRate, callerID(r))
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditSettingsUpdated, models.AuditSubjectSetting, "invoicing", map[string]any{"appliedCountry": p.Country, "taxRate": p.CreateTaxRate})
	writeJSON(w, http.StatusOK, set)
}

func (h *CommerceHandler) Template(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"default": invoicing.DefaultTemplate, "variables": invoicing.Variables})
}

type previewPayload struct {
	Template string `json:"template"`
	OrderID  uint64 `json:"orderId"`
}

func writePDF(w http.ResponseWriter, filename string, pdf []byte, inline bool) {
	w.Header().Set("Content-Type", "application/pdf")
	disp := "attachment"
	if inline {
		disp = "inline"
	}
	w.Header().Set("Content-Disposition", disp+`; filename="`+filename+`"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(pdf)))
	_, _ = w.Write(pdf)
}

func (h *CommerceHandler) Preview(w http.ResponseWriter, r *http.Request) {
	var p previewPayload
	if !decodeJSON(w, r, &p) {
		return
	}
	pdf, err := h.invoices.Preview(r.Context(), p.Template, p.OrderID)
	if err != nil {
		writeWooError(w, err)
		return
	}
	writePDF(w, "invoice-preview.pdf", pdf, true)
}

func (h *CommerceHandler) Invoices(w http.ResponseWriter, r *http.Request) {
	res, err := h.invoices.List(r.Context(), r.URL.Query().Get("search"), queryInt(r, "page", 1), queryInt(r, "perPage", 20))
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *CommerceHandler) Invoice(w http.ResponseWriter, r *http.Request) {
	inv, err := h.invoices.Get(r.Context(), idParam(r, "id"))
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, inv)
}

func (h *CommerceHandler) InvoicePDF(w http.ResponseWriter, r *http.Request) {
	inv, err := h.invoices.Get(r.Context(), idParam(r, "id"))
	if err != nil {
		writeWooError(w, err)
		return
	}
	pdf, err := h.invoices.PDF(r.Context(), inv)
	if err != nil {
		writeWooError(w, err)
		return
	}
	writePDF(w, invoicing.Filename(inv), pdf, false)
}

func (h *CommerceHandler) InvoiceMarkdown(w http.ResponseWriter, r *http.Request) {
	inv, err := h.invoices.Get(r.Context(), idParam(r, "id"))
	if err != nil {
		writeWooError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+strings.TrimSuffix(invoicing.Filename(inv), ".pdf")+`.md"`)
	_, _ = w.Write([]byte(inv.Markdown))
}

func (h *CommerceHandler) SendInvoice(w http.ResponseWriter, r *http.Request) {
	inv, err := h.invoices.Get(r.Context(), idParam(r, "id"))
	if err != nil {
		writeWooError(w, err)
		return
	}
	sent := h.sendInvoice(r, inv)
	h.record(r, models.AuditOrderEmailSent, models.AuditSubjectOrder, sid(inv.OrderID), map[string]any{"invoice": inv.Number, "sent": sent})
	writeJSON(w, http.StatusOK, map[string]any{"sent": sent})
}

// sendInvoice emails the document again (its first issue date recalled);
// replaces is the former number when its number just changed.
func (h *CommerceHandler) sendInvoice(r *http.Request, inv invoicing.Invoice, replaces ...string) bool {
	o, err := h.woo.Order(r.Context(), inv.OrderID)
	if err != nil || h.mailer == nil {
		return false
	}
	pdf, err := h.invoices.PDF(r.Context(), inv)
	if err != nil {
		return false
	}
	opt := wooemail.InvoiceMail{PurchaseOrder: inv.Model.Document == invoicing.DocPurchaseOrder, IssuedAt: inv.IssuedAt, Resend: true}
	if len(replaces) > 0 {
		opt.Replaces = replaces[0]
	}
	return h.mailer.SendInvoice(r.Context(), o, inv.Number, invoicing.Filename(inv), pdf, opt)
}

// InvoiceNumber is PUT /v1/admin/invoices/{id}/number {number}: changes an
// issued document's number (refused when another document has it).
func (h *CommerceHandler) InvoiceNumber(w http.ResponseWriter, r *http.Request) {
	var p struct {
		Number string `json:"number"`
		// Notify: email the customer the document with its new number,
		// cancelling and replacing the previous one
		Notify bool `json:"notify"`
	}
	if !decodeJSON(w, r, &p) {
		return
	}
	inv, old, err := h.invoices.SetNumber(r.Context(), idParam(r, "id"), p.Number)
	if err != nil {
		writeWooError(w, err)
		return
	}
	sent := false
	if old != inv.Number {
		h.discord(fmt.Sprintf("[INVOICE] :pencil2: %s number of order #%d changed from %s to %s", docLabel(inv), inv.OrderID, old, inv.Number))
		if p.Notify {
			sent = h.sendInvoice(r, inv, old)
		}
		h.record(r, models.AuditOrderUpdated, models.AuditSubjectOrder, sid(inv.OrderID), map[string]any{"invoice": inv.Number, "previousNumber": old, "sent": sent})
	}
	writeJSON(w, http.StatusOK, map[string]any{"invoice": inv, "previousNumber": old, "sent": sent})
}

func (h *CommerceHandler) OrderInvoice(w http.ResponseWriter, r *http.Request) {
	inv, err := h.invoices.ByOrder(r.Context(), idParam(r, "id"))
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, inv)
}

// IssueOrderInvoice is POST /v1/admin/orders/{id}/invoice [{number}]: issues
// the order's invoice (purchase order), with the next number or one typed by
// hand (never another document's).
func (h *CommerceHandler) IssueOrderInvoice(w http.ResponseWriter, r *http.Request) {
	var p struct {
		Number string `json:"number"`
	}
	if r.ContentLength > 0 && !decodeJSON(w, r, &p) {
		return
	}
	inv, created, err := h.invoices.IssueNumbered(r.Context(), idParam(r, "id"), p.Number)
	if err != nil {
		writeWooError(w, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
		h.record(r, models.AuditOrderUpdated, models.AuditSubjectOrder, sid(inv.OrderID), map[string]any{"invoice": inv.Number})
		how := ""
		if strings.TrimSpace(p.Number) != "" {
			how = " (number typed by hand)"
		}
		h.discord(fmt.Sprintf("[INVOICE] :receipt: %s %s issued for order #%d%s", docLabel(inv), inv.Number, inv.OrderID, how))
	}
	writeJSON(w, status, inv)
}

// OrderDocument is GET /v1/shop/orders/{id}/document?key=…: the order's
// invoice / purchase order for the customer (the link of the emails and of
// the "Order received" page; the order key protects it). A purchase order is
// issued on the first opening.
func (h *CommerceHandler) OrderDocument(w http.ResponseWriter, r *http.Request) {
	o, err := h.woo.OrderByKey(r.Context(), idParam(r, "id"), r.URL.Query().Get("key"))
	if err != nil {
		writeWooError(w, err)
		return
	}
	inv, created, err := h.invoices.CustomerDocument(r.Context(), o)
	if err != nil {
		writeWooError(w, err)
		return
	}
	if created {
		h.discord(fmt.Sprintf("[INVOICE] :receipt: %s %s issued for order #%d (opened by the customer)", docLabel(inv), inv.Number, inv.OrderID))
	}
	pdf, err := h.invoices.PDF(r.Context(), inv)
	if err != nil {
		writeWooError(w, err)
		return
	}
	writePDF(w, invoicing.Filename(inv), pdf, r.URL.Query().Get("download") == "")
}

// MyInvoice is GET /v1/users/me/orders/{id}/invoice: the customer's PDF.
func (h *CommerceHandler) MyInvoice(w http.ResponseWriter, r *http.Request) {
	uid, _ := middleware.UserIDFromContext(r.Context())
	o, err := h.woo.Order(r.Context(), idParam(r, "id"))
	if err != nil || strconv.FormatUint(o.CustomerID, 10) != uid {
		writeError(w, http.StatusNotFound, "Invoice not found", CodeNotFound)
		return
	}
	inv, err := h.invoices.ByOrder(r.Context(), o.ID)
	if err != nil {
		writeWooError(w, err)
		return
	}
	pdf, err := h.invoices.PDF(r.Context(), inv)
	if err != nil {
		writeWooError(w, err)
		return
	}
	writePDF(w, invoicing.Filename(inv), pdf, false)
}

// Permalinks is GET /v1/admin/permalinks (WooCommerce's URL bases).
func (h *CommerceHandler) Permalinks(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.woo.Permalinks(r.Context()))
}

// UpdatePermalinks is PUT /v1/admin/permalinks: writes woocommerce_permalinks
// (WordPress serves the same URLs after rebuilding its rewrite rules).
func (h *CommerceHandler) UpdatePermalinks(w http.ResponseWriter, r *http.Request) {
	var in woo.PermalinksInput
	if !decodeJSON(w, r, &in) {
		return
	}
	pl, err := h.woo.SavePermalinks(r.Context(), in)
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditSettingsUpdated, models.AuditSubjectSetting, "permalinks",
		map[string]any{"productBase": pl.ProductBase, "categoryBase": pl.CategoryBase, "tagBase": pl.TagBase})
	writeJSON(w, http.StatusOK, pl)
}

// CWCloudSettings is GET /v1/admin/cwcloud-settings: the email API key
// (shared with the CWCloud WordPress plugin) and the contact form settings,
// all read from WordPress' tables.
func (h *CommerceHandler) CWCloudSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.woo.CWCloudSettings(r.Context()))
}

func (h *CommerceHandler) UpdateCWCloudSettings(w http.ResponseWriter, r *http.Request) {
	var in woo.CWCloudSettingsInput
	if !decodeJSON(w, r, &in) {
		return
	}
	set, err := h.woo.SaveCWCloudSettings(r.Context(), in)
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditSettingsUpdated, models.AuditSubjectSetting, "cwcloud",
		map[string]any{"apiKeyChanged": in.ClearAPIKey || (in.APIKey != nil && strings.TrimSpace(*in.APIKey) != ""), "contactMode": set.ContactMode,
			"providersChanged": in.SMTP != nil, "transport": set.Transport})
	writeJSON(w, http.StatusOK, set)
}

type testEmailPayload struct {
	To string `json:"to"`
}

// TestCWCloud is POST /v1/admin/cwcloud-settings/test-connection
// {apiUrl?, apiKey?}: calls GET {apiUrl}/v1/user with the key (the form's
// values, else the saved ones). On failure, the troubleshooting detail (HTTP
// status, endpoint, body: the key masked), as for the AI subscriptions.
func (h *CommerceHandler) TestCWCloud(w http.ResponseWriter, r *http.Request) {
	var p struct {
		APIURL string `json:"apiUrl"`
		APIKey string `json:"apiKey"`
	}
	if r.ContentLength > 0 && !decodeJSON(w, r, &p) {
		return
	}
	savedURL, savedKey := h.woo.CWCloudAPI(r.Context())
	base := strings.TrimRight(strings.TrimSpace(p.APIURL), "/")
	if base == "" {
		base = savedURL
	}
	// a pasted key may carry spaces or line breaks (never part of a key)
	key := strings.Map(func(r rune) rune {
		if r <= ' ' || r == 0x7f {
			return -1
		}
		return r
	}, p.APIKey)
	if key == "" {
		key = savedKey
	}
	if key == "" {
		writeError(w, http.StatusBadRequest, "No CWCloud API key: add one first", "errors.cwcloudNoKey")
		return
	}
	u, err := url.Parse(base)
	if base == "" || err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		writeError(w, http.StatusBadRequest, "Invalid CWCloud API URL", "errors.cwcloudInvalidURL")
		return
	}
	endpoint := base + "/v1/user"
	mask := func(s string) string {
		if len(key) >= 6 {
			s = strings.ReplaceAll(s, key, "***")
		}
		return s
	}
	d := aiErrorDetail{Provider: "cwcloud", Endpoint: "GET " + endpoint, CID: w.Header().Get("X-Cid")}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, endpoint, nil)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid CWCloud API URL", "errors.cwcloudInvalidURL")
		return
	}
	req.Header.Set("X-Auth-Token", key)
	req.Header.Set("Accept", "application/json")
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		d.Error = mask(err.Error())
		writeJSON(w, http.StatusBadGateway, map[string]any{"message": "CWCloud could not be reached", "i18n_code": "errors.cwcloudUnreachable", "detail": d})
		return
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
	if resp.StatusCode != http.StatusOK {
		d.Status, d.Body = resp.StatusCode, mask(string(raw))
		writeJSON(w, http.StatusBadGateway, map[string]any{"message": fmt.Sprintf("CWCloud refused the key (HTTP %d)", resp.StatusCode),
			"i18n_code": "errors.cwcloudRefused", "detail": d})
		return
	}
	var user struct {
		Email    string `json:"email"`
		Username string `json:"username"`
	}
	_ = json.Unmarshal(raw, &user)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "email": user.Email, "username": user.Username})
}

// TestEmail sends a test email with the configured CWCloud key.
func (h *CommerceHandler) TestEmail(w http.ResponseWriter, r *http.Request) {
	var p testEmailPayload
	if !decodeJSON(w, r, &p) || !strings.Contains(p.To, "@") {
		if !strings.Contains(p.To, "@") {
			writeError(w, http.StatusBadRequest, "Please add a valid email", CodeInvalidEmail)
		}
		return
	}
	if h.mailer == nil || h.sender == nil {
		writeJSON(w, http.StatusOK, map[string]any{"sent": false})
		return
	}
	body := map[string]string{"smtp": "<p>This is a test email sent with your SMTP server.</p>",
		"brevo": "<p>This is a test email sent with your Brevo API key.</p>", "sendgrid": "<p>This is a test email sent with your SendGrid API key.</p>",
	}[h.sender.Transport(r.Context())]
	if body == "" {
		body = "<p>This is a test email sent with your CWCloud API key.</p>"
	}
	html, _ := h.sender.RenderLayout("cwmerch", htmlSafe(body))
	transport, err := h.sender.SendTest(r.Context(), h.woo.Option(r.Context(), "woocommerce_email_from_address"), p.To, "cwmerch test email", html)
	out := map[string]any{"sent": err == nil, "transport": transport}
	if err != nil {
		out["error"] = err.Error()
	}
	writeJSON(w, http.StatusOK, out)
}

// Analytics is GET /v1/admin/analytics: Google Analytics, Matomo, CWCloud.
func (h *CommerceHandler) Analytics(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.woo.Analytics(r.Context()))
}

// UpdateAnalytics is PUT /v1/admin/analytics (the parts sent only).
func (h *CommerceHandler) UpdateAnalytics(w http.ResponseWriter, r *http.Request) {
	var in woo.AnalyticsInput
	if !decodeJSON(w, r, &in) {
		return
	}
	out, err := h.woo.SaveAnalytics(r.Context(), in, callerID(r))
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditSettingsUpdated, models.AuditSubjectSetting, "analytics",
		map[string]any{"google": out.Google.Enabled, "matomo": out.Matomo.Enabled, "cwcloud": out.CWCloud.Enabled})
	writeJSON(w, http.StatusOK, out)
}

// htmlSafe marks a constant HTML snippet as safe for the email layout.
func htmlSafe(s string) template.HTML { return template.HTML(s) } //nolint:gosec // constant snippets only

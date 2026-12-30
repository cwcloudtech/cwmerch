package handlers

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"cwmerch-api/internal/geoip"
	"cwmerch-api/internal/models"
	"cwmerch-api/internal/notify"
	"cwmerch-api/internal/store"
	"cwmerch-api/internal/utils"
	"cwmerch-api/internal/woo"
	"cwmerch-api/internal/wooemail"
)

// ShopAdminHandler is the shop's back office (shop managers and administrators).
type ShopAdminHandler struct {
	auditor
	woo            *woo.Store
	users          *store.UserStore
	mailer         *wooemail.Mailer
	reports        *ReportsHandler
	maxUploadBytes int64
	maxModelBytes  int64
	geo            *geoip.Service
	disc           *notify.Notifier
}

// WithNotifier posts every order created from the back office to Discord.
func (h *ShopAdminHandler) WithNotifier(disc *notify.Notifier) *ShopAdminHandler {
	h.disc = disc
	return h
}

// WithModelLimit sets a 3D model's size limit (.glb).
func (h *ShopAdminHandler) WithModelLimit(n int64) *ShopAdminHandler {
	if n > 0 {
		h.maxModelBytes = n
	}
	return h
}

// WithGeo locates the orders' customer addresses.
func (h *ShopAdminHandler) WithGeo(g *geoip.Service) *ShopAdminHandler {
	h.geo = g
	return h
}

func NewShopAdminHandler(w *woo.Store, users *store.UserStore, mailer *wooemail.Mailer, reports *ReportsHandler, audit *store.AuditStore, maxUploadBytes int64) *ShopAdminHandler {
	if maxUploadBytes <= 0 {
		maxUploadBytes = 10 << 20
	}
	return &ShopAdminHandler{auditor: newAuditor(audit), woo: w, users: users, mailer: mailer, reports: reports, maxUploadBytes: maxUploadBytes}
}

func sid(id uint64) string { return strconv.FormatUint(id, 10) }

// Dashboard is GET /v1/admin/dashboard: the reports' dashboard plus recent orders.
func (h *ShopAdminHandler) Dashboard(w http.ResponseWriter, r *http.Request) {
	resp, ok := h.reports.BuildDashboard(w, r)
	if !ok {
		return
	}
	recent, err := h.woo.Orders(r.Context(), woo.OrderQuery{Page: 1, PerPage: 8})
	if err == nil {
		resp.RecentOrders = make([]any, 0, len(recent.Items))
		for _, o := range recent.Items {
			resp.RecentOrders = append(resp.RecentOrders, map[string]any{"id": o.ID, "number": o.Number, "status": o.Status,
				"total": o.Total, "currency": o.Currency, "createdAt": o.CreatedAt,
				"customer": strings.TrimSpace(o.Billing.FirstName + " " + o.Billing.LastName), "email": o.Billing.Email})
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// ------------------------------------------------------------------ products

func (h *ShopAdminHandler) Products(w http.ResponseWriter, r *http.Request) {
	res, err := h.woo.Products(r.Context(), productQuery(r, false))
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *ShopAdminHandler) Product(w http.ResponseWriter, r *http.Request) {
	p, err := h.woo.Product(r.Context(), idParam(r, "id"))
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (h *ShopAdminHandler) CreateProduct(w http.ResponseWriter, r *http.Request) {
	var in woo.ProductInput
	if !decodeJSON(w, r, &in) {
		return
	}
	p, err := h.woo.SaveProduct(r.Context(), 0, in, callerID(r))
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditProductCreated, models.AuditSubjectProduct, sid(p.ID), map[string]any{"name": p.Name, "sku": p.SKU})
	writeJSON(w, http.StatusCreated, p)
}

func (h *ShopAdminHandler) UpdateProduct(w http.ResponseWriter, r *http.Request) {
	var in woo.ProductInput
	if !decodeJSON(w, r, &in) {
		return
	}
	p, err := h.woo.SaveProduct(r.Context(), idParam(r, "id"), in, callerID(r))
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditProductUpdated, models.AuditSubjectProduct, sid(p.ID), map[string]any{"name": p.Name})
	writeJSON(w, http.StatusOK, p)
}

func (h *ShopAdminHandler) DeleteProduct(w http.ResponseWriter, r *http.Request) {
	id := idParam(r, "id")
	force := queryFlag(r, "force")
	if err := h.woo.DeleteProduct(r.Context(), id, force); err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditProductDeleted, models.AuditSubjectProduct, sid(id), map[string]any{"force": force})
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "deleted": force, "trashed": !force})
}

func (h *ShopAdminHandler) RestoreProduct(w http.ResponseWriter, r *http.Request) {
	p, err := h.woo.RestoreProduct(r.Context(), idParam(r, "id"))
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditProductUpdated, models.AuditSubjectProduct, sid(p.ID), map[string]any{"restored": true})
	writeJSON(w, http.StatusOK, p)
}

func (h *ShopAdminHandler) DuplicateProduct(w http.ResponseWriter, r *http.Request) {
	p, err := h.woo.DuplicateProduct(r.Context(), idParam(r, "id"), callerID(r))
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditProductDuplicated, models.AuditSubjectProduct, sid(p.ID), map[string]any{"from": idParam(r, "id")})
	writeJSON(w, http.StatusCreated, p)
}

func (h *ShopAdminHandler) Variations(w http.ResponseWriter, r *http.Request) {
	vars, err := h.woo.Variations(r.Context(), idParam(r, "id"))
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, vars)
}

func (h *ShopAdminHandler) saveVariation(w http.ResponseWriter, r *http.Request, id uint64) {
	var in woo.VariationInput
	if !decodeJSON(w, r, &in) {
		return
	}
	v, err := h.woo.SaveVariation(r.Context(), idParam(r, "id"), id, in, callerID(r))
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditVariationSaved, models.AuditSubjectProduct, sid(v.ID), map[string]any{"parent": v.ParentID})
	status := http.StatusOK
	if id == 0 {
		status = http.StatusCreated
	}
	writeJSON(w, status, v)
}

func (h *ShopAdminHandler) CreateVariation(w http.ResponseWriter, r *http.Request) {
	h.saveVariation(w, r, 0)
}

func (h *ShopAdminHandler) UpdateVariation(w http.ResponseWriter, r *http.Request) {
	h.saveVariation(w, r, idParam(r, "variationId"))
}

func (h *ShopAdminHandler) DeleteVariation(w http.ResponseWriter, r *http.Request) {
	id := idParam(r, "variationId")
	if err := h.woo.DeleteVariation(r.Context(), idParam(r, "id"), id); err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditVariationDeleted, models.AuditSubjectProduct, sid(id), nil)
	writeJSON(w, http.StatusOK, map[string]any{"id": id})
}

func (h *ShopAdminHandler) GenerateVariations(w http.ResponseWriter, r *http.Request) {
	created, err := h.woo.GenerateVariations(r.Context(), idParam(r, "id"), callerID(r))
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditVariationSaved, models.AuditSubjectProduct, sid(idParam(r, "id")), map[string]any{"generated": len(created)})
	writeJSON(w, http.StatusCreated, created)
}

// ------------------------------------------------------------------ terms

// Terms returns the handlers for one taxonomy (categories, tags, shipping classes).
func (h *ShopAdminHandler) Terms(taxonomy string) (list, create, update, del http.HandlerFunc) {
	list = func(w http.ResponseWriter, r *http.Request) {
		terms, err := h.woo.Terms(r.Context(), taxonomy)
		if err != nil {
			writeWooError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, terms)
	}
	create = func(w http.ResponseWriter, r *http.Request) {
		var in woo.TermInput
		if !decodeJSON(w, r, &in) {
			return
		}
		t, err := h.woo.CreateTerm(r.Context(), taxonomy, in)
		if err != nil {
			writeWooError(w, err)
			return
		}
		h.record(r, models.AuditTermSaved, models.AuditSubjectTerm, sid(t.ID), map[string]any{"taxonomy": taxonomy, "name": t.Name})
		writeJSON(w, http.StatusCreated, t)
	}
	update = func(w http.ResponseWriter, r *http.Request) {
		var in woo.TermInput
		if !decodeJSON(w, r, &in) {
			return
		}
		t, err := h.woo.UpdateTerm(r.Context(), taxonomy, idParam(r, "id"), in)
		if err != nil {
			writeWooError(w, err)
			return
		}
		h.record(r, models.AuditTermSaved, models.AuditSubjectTerm, sid(t.ID), map[string]any{"taxonomy": taxonomy, "name": t.Name})
		writeJSON(w, http.StatusOK, t)
	}
	del = func(w http.ResponseWriter, r *http.Request) {
		id := idParam(r, "id")
		if err := h.woo.DeleteTerm(r.Context(), taxonomy, id); err != nil {
			writeWooError(w, err)
			return
		}
		h.record(r, models.AuditTermDeleted, models.AuditSubjectTerm, sid(id), map[string]any{"taxonomy": taxonomy})
		writeJSON(w, http.StatusOK, map[string]any{"id": id})
	}
	return
}

func (h *ShopAdminHandler) Attributes(w http.ResponseWriter, r *http.Request) {
	attrs, err := h.woo.Attributes(r.Context())
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, attrs)
}

func (h *ShopAdminHandler) CreateAttribute(w http.ResponseWriter, r *http.Request) {
	var in woo.AttributeInput
	if !decodeJSON(w, r, &in) {
		return
	}
	a, err := h.woo.CreateAttribute(r.Context(), in)
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditAttributeSaved, models.AuditSubjectAttribute, sid(a.ID), map[string]any{"name": a.Name})
	writeJSON(w, http.StatusCreated, a)
}

func (h *ShopAdminHandler) UpdateAttribute(w http.ResponseWriter, r *http.Request) {
	var in woo.AttributeInput
	if !decodeJSON(w, r, &in) {
		return
	}
	a, err := h.woo.UpdateAttribute(r.Context(), idParam(r, "id"), in)
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditAttributeSaved, models.AuditSubjectAttribute, sid(a.ID), map[string]any{"name": a.Name})
	writeJSON(w, http.StatusOK, a)
}

func (h *ShopAdminHandler) DeleteAttribute(w http.ResponseWriter, r *http.Request) {
	id := idParam(r, "id")
	if err := h.woo.DeleteAttribute(r.Context(), id); err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditAttributeDeleted, models.AuditSubjectAttribute, sid(id), nil)
	writeJSON(w, http.StatusOK, map[string]any{"id": id})
}

func (h *ShopAdminHandler) attributeTaxonomy(w http.ResponseWriter, r *http.Request) (string, bool) {
	a, err := h.woo.Attribute(r.Context(), idParam(r, "id"))
	if err != nil {
		writeWooError(w, err)
		return "", false
	}
	return a.Taxonomy(), true
}

// AttributeTerms routes /v1/admin/attributes/{id}/terms[/{termId}].
func (h *ShopAdminHandler) AttributeTerms(w http.ResponseWriter, r *http.Request) {
	tax, ok := h.attributeTaxonomy(w, r)
	if !ok {
		return
	}
	list, create, update, del := h.Terms(tax)
	termID := chi.URLParam(r, "termId")
	if termID != "" {
		rctx := chi.RouteContext(r.Context())
		// the term id replaces {id} for the generic term handlers
		for i, k := range rctx.URLParams.Keys {
			if k == "id" {
				rctx.URLParams.Values[i] = termID
			}
		}
	}
	switch {
	case r.Method == http.MethodGet:
		list(w, r)
	case r.Method == http.MethodPost:
		create(w, r)
	case r.Method == http.MethodPut:
		update(w, r)
	case r.Method == http.MethodDelete:
		del(w, r)
	}
}

// ------------------------------------------------------------------ media

// Media is GET /v1/admin/media/?search=&month=YYYY-MM&type=jpeg|png|gif|webp|svg|avif|ico&folder=<id>|none|all&sort=newest|oldest|name|name-desc&page=&perPage=:
// the media library (since 1.4.154; each image with its file, type,
// dimensions, weight, date and folders). Without a folder, the images of the
// hidden folders are left out; folder=all has them too (since 1.7.1).
func (h *ShopAdminHandler) Media(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	res, err := h.woo.MediaSearch(r.Context(), woo.MediaQuery{
		Search: q.Get("search"), Month: q.Get("month"), From: q.Get("from"), To: q.Get("to"), Type: q.Get("type"), Folder: q.Get("folder"), Sort: q.Get("sort"),
		Models: q.Get("models") == "1",
		Page:   queryInt(r, "page", 1), Per: queryInt(r, "perPage", 40),
	})
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// MediaFacets is GET /v1/admin/media/facets: the number of images per month,
// type and folder.
func (h *ShopAdminHandler) MediaFacets(w http.ResponseWriter, r *http.Request) {
	res, err := h.woo.MediaLibraryFacets(r.Context(), r.URL.Query().Get("models") == "1")
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// MediaItem is GET /v1/admin/media/{id}: an image and where it is shown.
func (h *ShopAdminHandler) MediaItem(w http.ResponseWriter, r *http.Request) {
	res, err := h.woo.MediaDetails(r.Context(), idParam(r, "id"))
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// UpdateMediaAlt is PUT /v1/admin/media/{id} {"alt":"…","title":"…","folders":[ids]}:
// an image's alternative text ("" removes it), title and folders (each one
// optional: what is left out stays).
func (h *ShopAdminHandler) UpdateMediaAlt(w http.ResponseWriter, r *http.Request) {
	var p woo.MediaUpdate
	if !decodeJSON(w, r, &p) {
		return
	}
	id := idParam(r, "id")
	it, err := h.woo.UpdateMedia(r.Context(), id, p)
	if err != nil {
		writeWooError(w, err)
		return
	}
	if p.Alt != nil {
		h.record(r, models.AuditMediaAltUpdated, models.AuditSubjectMedia, sid(id), map[string]any{"alt": it.Alt})
	}
	if p.Title != nil || p.Folders != nil {
		h.record(r, models.AuditMediaUpdated, models.AuditSubjectMedia, sid(id), map[string]any{"name": it.Name, "folders": it.Folders})
	}
	writeJSON(w, http.StatusOK, it)
}

// FileMedia is PUT /v1/admin/media/folder {"ids":[…],"folder":<id>|0,"add":false}:
// files up to 500 images in a folder (0: in none; add keeps their other folders).
func (h *ShopAdminHandler) FileMedia(w http.ResponseWriter, r *http.Request) {
	var p struct {
		IDs    []uint64 `json:"ids"`
		Folder uint64   `json:"folder"`
		Add    bool     `json:"add"`
	}
	if !decodeJSON(w, r, &p) {
		return
	}
	n, err := h.woo.FileMedia(r.Context(), p.IDs, p.Folder, p.Add)
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditMediaUpdated, models.AuditSubjectMedia, "", map[string]any{"count": n, "folder": p.Folder})
	writeJSON(w, http.StatusOK, map[string]any{"count": n})
}

// DeleteMedia is DELETE /v1/admin/media/{id}: deletes an image nothing shows
// (409 errors.mediaInUse otherwise).
func (h *ShopAdminHandler) DeleteMedia(w http.ResponseWriter, r *http.Request) {
	id := idParam(r, "id")
	it, err := h.woo.MediaByID(r.Context(), id)
	if err != nil {
		writeWooError(w, err)
		return
	}
	if err := h.woo.DeleteMedia(r.Context(), id); err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditMediaDeleted, models.AuditSubjectMedia, sid(id), map[string]any{"name": it.Name, "file": it.File})
	writeJSON(w, http.StatusOK, map[string]any{"id": id})
}

// MediaFolders is GET /v1/admin/media/folders: the folders with their number
// of images (created, renamed, hidden, deleted like the tags: POST, PUT /{id},
// DELETE /{id}; deleting one leaves its images in the library).
func (h *ShopAdminHandler) MediaFolders(w http.ResponseWriter, r *http.Request) {
	res, err := h.woo.MediaFolders(r.Context())
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// UpdateMediaAlts is PUT /v1/admin/media/alts {"images":[{"id":1,"alt":"…"}]}:
// the alternative text of up to 500 images at once.
func (h *ShopAdminHandler) UpdateMediaAlts(w http.ResponseWriter, r *http.Request) {
	var p struct {
		Images []woo.ImageAltUpdate `json:"images"`
	}
	if !decodeJSON(w, r, &p) {
		return
	}
	imgs, err := h.woo.SetImageAlts(r.Context(), p.Images)
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditMediaAltUpdated, models.AuditSubjectMedia, "", map[string]any{"count": len(imgs)})
	writeJSON(w, http.StatusOK, map[string]any{"images": imgs})
}

func (h *ShopAdminHandler) UploadMedia(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, h.maxUploadBytes+(1<<20))
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid upload (multipart field \"file\")", CodeInvalidRequestBody)
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "Missing file", CodeInvalidRequestBody)
		return
	}
	defer file.Close()
	img, err := h.woo.UploadMediaIn(r.Context(), header.Filename, header.Header.Get("Content-Type"), file, callerID(r), h.maxUploadBytes,
		woo.ParseID(r.FormValue("folder")))
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditMediaUploaded, models.AuditSubjectMedia, sid(img.ID), map[string]any{"name": img.Name})
	writeJSON(w, http.StatusCreated, img)
}

// ------------------------------------------------------------------ orders

func (h *ShopAdminHandler) Orders(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	res, err := h.woo.Orders(r.Context(), woo.OrderQuery{Status: q.Get("status"), Search: strings.TrimSpace(q.Get("search")),
		CustomerID: woo.ParseID(q.Get("customer")), From: queryDate(r, "from"), To: queryDate(r, "to"),
		DeliveryFrom: queryDay(r, "deliveryFrom"), DeliveryTo: queryDay(r, "deliveryTo"),
		Page: queryInt(r, "page", 1), PerPage: queryInt(r, "perPage", 20)})
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *ShopAdminHandler) Order(w http.ResponseWriter, r *http.Request) {
	o, err := h.woo.Order(r.Context(), idParam(r, "id"))
	if err != nil {
		writeWooError(w, err)
		return
	}
	if o.CustomerIPAddress != "" && h.geo != nil {
		// One address: looked up now when unknown (bounded), cached after.
		ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
		o.CustomerIPGeo, _ = h.geo.Resolve(ctx, o.CustomerIPAddress)
		cancel()
		if len(o.CustomerIPGeo) == 0 {
			o.CustomerIPGeo = nil
		}
	}
	writeJSON(w, http.StatusOK, o)
}

type adminOrderPayload struct {
	checkoutPayload
	Status     string `json:"status"`
	CustomerID uint64 `json:"customerId"`
}

// CreateOrder is POST /v1/admin/orders: a manual order priced like a checkout.
func (h *ShopAdminHandler) CreateOrder(w http.ResponseWriter, r *http.Request) {
	var p adminOrderPayload
	if !decodeJSON(w, r, &p) {
		return
	}
	if !p.ShipToDifferentAddress && p.Shipping.Address1 == "" {
		p.Shipping = p.Billing
		p.Shipping.Email = ""
	}
	cart, err := h.woo.ComputeCart(r.Context(), woo.CartRequest{Items: p.Items, Coupons: p.Coupons, ShippingMethod: p.ShippingMethod,
		Customer: woo.Location{Country: p.Shipping.Country, State: p.Shipping.State, Postcode: p.Shipping.Postcode, City: p.Shipping.City},
		Email:    p.Billing.Email, UserID: p.CustomerID})
	if err != nil {
		writeWooError(w, err)
		return
	}
	if cart.HasErrors() {
		writeJSON(w, http.StatusConflict, map[string]any{"message": cart.Notices[0].Message, "i18n_code": "errors.cartInvalid", "cart": cart})
		return
	}
	o, err := h.woo.CreateOrder(r.Context(), woo.NewOrderInput{Cart: cart, Billing: p.Billing, Shipping: p.Shipping, PaymentMethod: p.PaymentMethod,
		CustomerID: p.CustomerID, CustomerNote: p.CustomerNote, CreatedVia: "admin", IPAddress: clientIP(r), UserAgent: r.UserAgent()})
	if err != nil {
		writeWooError(w, err)
		return
	}
	if p.Status != "" && p.Status != "pending" {
		if o, err = h.woo.SetStatus(r.Context(), o.ID, p.Status, "", true); err != nil {
			writeWooError(w, err)
			return
		}
	}
	h.record(r, models.AuditOrderCreated, models.AuditSubjectOrder, sid(o.ID), map[string]any{"total": o.Total, "status": o.Status})
	notifyOrder(h.disc, actingEmail(r)+" (back office)", o)
	writeJSON(w, http.StatusCreated, o)
}

// UpdateOrder is PATCH (or PUT) /v1/admin/orders/{id}: the fields sent only.
func (h *ShopAdminHandler) UpdateOrder(w http.ResponseWriter, r *http.Request) {
	var u woo.OrderUpdate
	if !decodeJSON(w, r, &u) {
		return
	}
	id := idParam(r, "id")
	before, err := h.woo.Order(r.Context(), id)
	if err != nil {
		writeWooError(w, err)
		return
	}
	ctx := r.Context()
	// no email to the customer: asked for this change, or paused in the shop
	// (unless this change asks for it)
	muted := u.NotifyCustomer != nil && !*u.NotifyCustomer
	if u.NotifyCustomer == nil && *h.woo.ShopConfig(r.Context()).PauseStatusEmails {
		muted = true
	}
	if muted {
		ctx = woo.WithoutCustomerEmails(ctx)
	}
	o, err := h.woo.UpdateOrder(ctx, id, u)
	if err != nil {
		writeWooError(w, err)
		return
	}
	if before.Status != o.Status {
		details := map[string]any{"from": before.Status, "to": o.Status}
		if muted {
			details["customerEmails"] = false
		}
		h.record(r, models.AuditOrderStatusChanged, models.AuditSubjectOrder, sid(id), details)
	} else {
		h.record(r, models.AuditOrderUpdated, models.AuditSubjectOrder, sid(id), nil)
	}
	writeJSON(w, http.StatusOK, o)
}

func (h *ShopAdminHandler) DeleteOrder(w http.ResponseWriter, r *http.Request) {
	id := idParam(r, "id")
	force := queryFlag(r, "force")
	if err := h.woo.DeleteOrder(r.Context(), id, force); err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditOrderDeleted, models.AuditSubjectOrder, sid(id), map[string]any{"force": force})
	writeJSON(w, http.StatusOK, map[string]any{"id": id})
}

func (h *ShopAdminHandler) Notes(w http.ResponseWriter, r *http.Request) {
	notes, err := h.woo.Notes(r.Context(), idParam(r, "id"), false)
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, notes)
}

type notePayload struct {
	Note         string `json:"note"`
	CustomerNote bool   `json:"customerNote"`
}

func (h *ShopAdminHandler) AddNote(w http.ResponseWriter, r *http.Request) {
	var p notePayload
	if !decodeJSON(w, r, &p) || strings.TrimSpace(p.Note) == "" {
		if strings.TrimSpace(p.Note) == "" {
			writeError(w, http.StatusBadRequest, "A note is required", "errors.noteRequired")
		}
		return
	}
	id := idParam(r, "id")
	o, err := h.woo.Order(r.Context(), id)
	if err != nil {
		writeWooError(w, err)
		return
	}
	author, email := "", ""
	if h.users != nil {
		if u, err := h.users.FindByID(r.Context(), sid(callerID(r))); err == nil {
			author, email = u.DisplayName, u.Email
		}
	}
	note, err := h.woo.AddNote(r.Context(), id, p.Note, p.CustomerNote, author, email, callerID(r))
	if err != nil {
		writeWooError(w, err)
		return
	}
	if p.CustomerNote && h.mailer != nil {
		h.mailer.OrderCustomerNote(r.Context(), o, p.Note)
	}
	h.record(r, models.AuditOrderNoteAdded, models.AuditSubjectOrder, sid(id), map[string]any{"customerNote": p.CustomerNote})
	writeJSON(w, http.StatusCreated, note)
}

func (h *ShopAdminHandler) DeleteNote(w http.ResponseWriter, r *http.Request) {
	if err := h.woo.DeleteNote(r.Context(), idParam(r, "id"), idParam(r, "noteId")); err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditOrderNoteDeleted, models.AuditSubjectOrder, sid(idParam(r, "id")), nil)
	writeJSON(w, http.StatusOK, map[string]any{"id": idParam(r, "noteId")})
}

func (h *ShopAdminHandler) Refund(w http.ResponseWriter, r *http.Request) {
	var in woo.RefundInput
	if !decodeJSON(w, r, &in) {
		return
	}
	o, refund, err := h.woo.CreateRefund(r.Context(), idParam(r, "id"), in, callerID(r))
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditOrderRefunded, models.AuditSubjectOrder, sid(o.ID), map[string]any{"amount": refund.Amount, "reason": refund.Reason})
	writeJSON(w, http.StatusCreated, map[string]any{"order": o, "refund": refund})
}

type orderEmailPayload struct {
	Type string `json:"type"`
}

// SendOrderEmail is POST /v1/admin/orders/{id}/emails: resend an email by hand.
func (h *ShopAdminHandler) SendOrderEmail(w http.ResponseWriter, r *http.Request) {
	var p orderEmailPayload
	if !decodeJSON(w, r, &p) {
		return
	}
	if _, ok := woo.EmailDefByID(p.Type); !ok || p.Type == "customer_new_account" {
		writeError(w, http.StatusBadRequest, "Unknown email", "errors.unknownEmail")
		return
	}
	o, err := h.woo.Order(r.Context(), idParam(r, "id"))
	if err != nil {
		writeWooError(w, err)
		return
	}
	sent := h.mailer != nil && h.mailer.Send(r.Context(), p.Type, o, "")
	if sent {
		_, _ = h.woo.AddNote(r.Context(), o.ID, "Order details manually sent to customer ("+p.Type+").", false, "", "", 0)
	}
	h.record(r, models.AuditOrderEmailSent, models.AuditSubjectOrder, sid(o.ID), map[string]any{"email": p.Type, "sent": sent})
	writeJSON(w, http.StatusOK, map[string]any{"sent": sent})
}

// ------------------------------------------------------------------ coupons

func (h *ShopAdminHandler) Coupons(w http.ResponseWriter, r *http.Request) {
	res, err := h.woo.Coupons(r.Context(), strings.TrimSpace(r.URL.Query().Get("search")), queryInt(r, "page", 1), queryInt(r, "perPage", 20))
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *ShopAdminHandler) Coupon(w http.ResponseWriter, r *http.Request) {
	c, err := h.woo.Coupon(r.Context(), idParam(r, "id"))
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (h *ShopAdminHandler) saveCoupon(w http.ResponseWriter, r *http.Request, id uint64) {
	var c woo.Coupon
	if !decodeJSON(w, r, &c) {
		return
	}
	saved, err := h.woo.SaveCoupon(r.Context(), id, c, callerID(r))
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditCouponSaved, models.AuditSubjectCoupon, sid(saved.ID), map[string]any{"code": saved.Code})
	status := http.StatusOK
	if id == 0 {
		status = http.StatusCreated
	}
	writeJSON(w, status, saved)
}

func (h *ShopAdminHandler) CreateCoupon(w http.ResponseWriter, r *http.Request) {
	h.saveCoupon(w, r, 0)
}
func (h *ShopAdminHandler) UpdateCoupon(w http.ResponseWriter, r *http.Request) {
	h.saveCoupon(w, r, idParam(r, "id"))
}

func (h *ShopAdminHandler) DeleteCoupon(w http.ResponseWriter, r *http.Request) {
	id := idParam(r, "id")
	if err := h.woo.DeleteCoupon(r.Context(), id, queryFlag(r, "force")); err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditCouponDeleted, models.AuditSubjectCoupon, sid(id), nil)
	writeJSON(w, http.StatusOK, map[string]any{"id": id})
}

// ------------------------------------------------------------- announcements

func (h *ShopAdminHandler) Announcements(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	res, err := h.woo.Announcements(r.Context(), strings.TrimSpace(q.Get("search")), strings.TrimSpace(q.Get("status")),
		queryInt(r, "page", 1), queryInt(r, "perPage", 20))
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *ShopAdminHandler) Announcement(w http.ResponseWriter, r *http.Request) {
	a, err := h.woo.Announcement(r.Context(), idParam(r, "id"))
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a)
}

func (h *ShopAdminHandler) saveAnnouncement(w http.ResponseWriter, r *http.Request, id uint64) {
	var in woo.AnnouncementInput
	if !decodeJSON(w, r, &in) {
		return
	}
	saved, err := h.woo.SaveAnnouncement(r.Context(), id, in, callerID(r))
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditAnnouncementSaved, models.AuditSubjectAnnouncement, sid(saved.ID), map[string]any{"title": saved.Title})
	writeJSON(w, utils.If(id == 0, http.StatusCreated, http.StatusOK), saved)
}

func (h *ShopAdminHandler) CreateAnnouncement(w http.ResponseWriter, r *http.Request) {
	h.saveAnnouncement(w, r, 0)
}
func (h *ShopAdminHandler) UpdateAnnouncement(w http.ResponseWriter, r *http.Request) {
	h.saveAnnouncement(w, r, idParam(r, "id"))
}

func (h *ShopAdminHandler) DeleteAnnouncement(w http.ResponseWriter, r *http.Request) {
	id := idParam(r, "id")
	if err := h.woo.DeleteAnnouncement(r.Context(), id); err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditAnnouncementDeleted, models.AuditSubjectAnnouncement, sid(id), nil)
	writeJSON(w, http.StatusOK, map[string]any{"id": id})
}

// ------------------------------------------------------------- testimonials

// Testimonials is GET /v1/admin/testimonials/: all of them (displayed=true or
// false to filter), searched in the text and the author, paginated.
func (h *ShopAdminHandler) Testimonials(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	res, err := h.woo.Testimonials(r.Context(), strings.TrimSpace(q.Get("search")), strings.TrimSpace(q.Get("displayed")),
		queryInt(r, "page", 1), queryInt(r, "perPage", 20))
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *ShopAdminHandler) Testimonial(w http.ResponseWriter, r *http.Request) {
	t, err := h.woo.Testimonial(r.Context(), idParam(r, "id"))
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (h *ShopAdminHandler) saveTestimonial(w http.ResponseWriter, r *http.Request, id uint64) {
	var in woo.TestimonialInput
	if !decodeJSON(w, r, &in) {
		return
	}
	saved, err := h.woo.SaveTestimonial(r.Context(), id, in, callerID(r))
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditTestimonialSaved, models.AuditSubjectTestimonial, sid(saved.ID), map[string]any{"author": saved.Author})
	writeJSON(w, utils.If(id == 0, http.StatusCreated, http.StatusOK), saved)
}

func (h *ShopAdminHandler) CreateTestimonial(w http.ResponseWriter, r *http.Request) {
	h.saveTestimonial(w, r, 0)
}
func (h *ShopAdminHandler) UpdateTestimonial(w http.ResponseWriter, r *http.Request) {
	h.saveTestimonial(w, r, idParam(r, "id"))
}

// TestimonialDisplayed is PUT /v1/admin/testimonials/{id}/displayed
// {"displayed": true|false}: the switch of the list.
func (h *ShopAdminHandler) TestimonialDisplayed(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Displayed bool `json:"displayed"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	saved, err := h.woo.SetTestimonialDisplayed(r.Context(), idParam(r, "id"), in.Displayed, callerID(r))
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditTestimonialSaved, models.AuditSubjectTestimonial, sid(saved.ID), map[string]any{"author": saved.Author, "displayed": saved.Displayed})
	writeJSON(w, http.StatusOK, saved)
}

// MoveTestimonial is POST /v1/admin/testimonials/{id}/move {"direction":
// "up"|"down"}: one place in the order.
func (h *ShopAdminHandler) MoveTestimonial(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Direction string `json:"direction"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	delta := 1
	switch in.Direction {
	case "up":
		delta = -1
	case "down":
	default:
		writeWooError(w, &woo.Error{Status: http.StatusBadRequest, Code: "errors.invalidDirection", Message: "direction must be up or down"})
		return
	}
	id := idParam(r, "id")
	if err := h.woo.MoveTestimonial(r.Context(), id, delta); err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id})
}

func (h *ShopAdminHandler) DeleteTestimonial(w http.ResponseWriter, r *http.Request) {
	id := idParam(r, "id")
	if err := h.woo.DeleteTestimonial(r.Context(), id); err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditTestimonialDeleted, models.AuditSubjectTestimonial, sid(id), nil)
	writeJSON(w, http.StatusOK, map[string]any{"id": id})
}

// ------------------------------------------------------------------ pages

// Pages is GET /v1/admin/pages: the about / terms pages (filled or not).
func (h *ShopAdminHandler) Pages(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.woo.Pages(r.Context()))
}

// SavePages is PUT /v1/admin/pages [{slug, enabled, title, content}].
func (h *ShopAdminHandler) SavePages(w http.ResponseWriter, r *http.Request) {
	var in []woo.ShopPage
	if !decodeJSON(w, r, &in) {
		return
	}
	out, err := h.woo.SavePages(r.Context(), in, callerID(r))
	if err != nil {
		writeWooError(w, err)
		return
	}
	enabled := []string{}
	for _, p := range out {
		if p.Enabled {
			enabled = append(enabled, p.Slug)
		}
	}
	h.record(r, models.AuditPagesSaved, models.AuditSubjectSetting, "pages", map[string]any{"enabled": enabled})
	writeJSON(w, http.StatusOK, out)
}

// ------------------------------------------------------------------ settings

func (h *ShopAdminHandler) Settings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"options": h.woo.AdminSettings(r.Context()), "fields": woo.SettingFields()})
}

type settingsPayload struct {
	Options map[string]any `json:"options"`
}

func (h *ShopAdminHandler) UpdateSettings(w http.ResponseWriter, r *http.Request) {
	var p settingsPayload
	if !decodeJSON(w, r, &p) {
		return
	}
	changed, err := h.woo.SaveAdminSettings(r.Context(), p.Options)
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditSettingsUpdated, models.AuditSubjectSetting, "options", map[string]any{"changed": changed})
	h.Settings(w, r)
}

func (h *ShopAdminHandler) Taxes(w http.ResponseWriter, r *http.Request) {
	class := r.URL.Query().Get("class")
	if class == "" {
		class = "*"
	}
	rates, err := h.woo.TaxRates(r.Context(), class)
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rates)
}

func (h *ShopAdminHandler) saveTax(w http.ResponseWriter, r *http.Request, id uint64) {
	var t woo.TaxRate
	if !decodeJSON(w, r, &t) {
		return
	}
	saved, err := h.woo.SaveTaxRate(r.Context(), id, t)
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditTaxSaved, models.AuditSubjectSetting, "tax:"+sid(saved.ID), map[string]any{"rate": saved.Rate, "country": saved.Country})
	writeJSON(w, http.StatusOK, saved)
}

func (h *ShopAdminHandler) CreateTax(w http.ResponseWriter, r *http.Request) { h.saveTax(w, r, 0) }
func (h *ShopAdminHandler) UpdateTax(w http.ResponseWriter, r *http.Request) {
	h.saveTax(w, r, idParam(r, "id"))
}

func (h *ShopAdminHandler) DeleteTax(w http.ResponseWriter, r *http.Request) {
	id := idParam(r, "id")
	if err := h.woo.DeleteTaxRate(r.Context(), id); err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditTaxDeleted, models.AuditSubjectSetting, "tax:"+sid(id), nil)
	writeJSON(w, http.StatusOK, map[string]any{"id": id})
}

func (h *ShopAdminHandler) TaxClasses(w http.ResponseWriter, r *http.Request) {
	classes, err := h.woo.TaxClasses(r.Context())
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, classes)
}

type namePayload struct {
	Name string `json:"name"`
}

func (h *ShopAdminHandler) CreateTaxClass(w http.ResponseWriter, r *http.Request) {
	var p namePayload
	if !decodeJSON(w, r, &p) {
		return
	}
	c, err := h.woo.CreateTaxClass(r.Context(), p.Name)
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditTaxSaved, models.AuditSubjectSetting, "taxClass:"+c.Slug, nil)
	writeJSON(w, http.StatusCreated, c)
}

func (h *ShopAdminHandler) DeleteTaxClass(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	if err := h.woo.DeleteTaxClass(r.Context(), slug); err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditTaxDeleted, models.AuditSubjectSetting, "taxClass:"+slug, nil)
	writeJSON(w, http.StatusOK, map[string]any{"slug": slug})
}

func (h *ShopAdminHandler) Zones(w http.ResponseWriter, r *http.Request) {
	zones, err := h.woo.ShippingZones(r.Context())
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, zones)
}

func (h *ShopAdminHandler) saveZone(w http.ResponseWriter, r *http.Request, id uint64) {
	var in woo.ZoneInput
	if !decodeJSON(w, r, &in) {
		return
	}
	if id == 0 && chi.URLParam(r, "id") == "0" {
		writeError(w, http.StatusBadRequest, "The \"rest of the world\" zone has no name or locations to edit", "errors.restOfWorldZone")
		return
	}
	z, err := h.woo.SaveShippingZone(r.Context(), id, in)
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditShippingSaved, models.AuditSubjectSetting, "zone:"+sid(z.ID), map[string]any{"name": z.Name})
	writeJSON(w, http.StatusOK, z)
}

func (h *ShopAdminHandler) CreateZone(w http.ResponseWriter, r *http.Request) { h.saveZone(w, r, 0) }
func (h *ShopAdminHandler) UpdateZone(w http.ResponseWriter, r *http.Request) {
	h.saveZone(w, r, idParam(r, "id"))
}

func (h *ShopAdminHandler) DeleteZone(w http.ResponseWriter, r *http.Request) {
	id := idParam(r, "id")
	if err := h.woo.DeleteShippingZone(r.Context(), id); err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditShippingDeleted, models.AuditSubjectSetting, "zone:"+sid(id), nil)
	writeJSON(w, http.StatusOK, map[string]any{"id": id})
}

type methodPayload struct {
	MethodID string `json:"methodId"`
}

func (h *ShopAdminHandler) AddMethod(w http.ResponseWriter, r *http.Request) {
	var p methodPayload
	if !decodeJSON(w, r, &p) {
		return
	}
	m, err := h.woo.AddShippingMethod(r.Context(), idParam(r, "id"), p.MethodID)
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditShippingSaved, models.AuditSubjectSetting, "method:"+sid(m.InstanceID), map[string]any{"method": m.MethodID})
	writeJSON(w, http.StatusCreated, m)
}

func (h *ShopAdminHandler) UpdateMethod(w http.ResponseWriter, r *http.Request) {
	var in woo.MethodInput
	if !decodeJSON(w, r, &in) {
		return
	}
	m, err := h.woo.UpdateShippingMethod(r.Context(), idParam(r, "id"), idParam(r, "instanceId"), in)
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditShippingSaved, models.AuditSubjectSetting, "method:"+sid(m.InstanceID), nil)
	writeJSON(w, http.StatusOK, m)
}

func (h *ShopAdminHandler) DeleteMethod(w http.ResponseWriter, r *http.Request) {
	if err := h.woo.DeleteShippingMethod(r.Context(), idParam(r, "id"), idParam(r, "instanceId")); err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditShippingDeleted, models.AuditSubjectSetting, "method:"+sid(idParam(r, "instanceId")), nil)
	writeJSON(w, http.StatusOK, map[string]any{"instanceId": idParam(r, "instanceId")})
}

func (h *ShopAdminHandler) Gateways(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.woo.Gateways(r.Context()))
}

func (h *ShopAdminHandler) UpdateGateway(w http.ResponseWriter, r *http.Request) {
	var u woo.GatewayUpdate
	if !decodeJSON(w, r, &u) {
		return
	}
	g, err := h.woo.SaveGateway(r.Context(), chi.URLParam(r, "id"), u)
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditGatewayUpdated, models.AuditSubjectSetting, "gateway:"+g.ID, map[string]any{"enabled": g.Enabled})
	writeJSON(w, http.StatusOK, g)
}

func (h *ShopAdminHandler) Emails(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.woo.EmailSettingsList(r.Context()))
}

func (h *ShopAdminHandler) UpdateEmail(w http.ResponseWriter, r *http.Request) {
	var in woo.EmailSettings
	if !decodeJSON(w, r, &in) {
		return
	}
	es, err := h.woo.SaveEmailSetting(r.Context(), chi.URLParam(r, "id"), in)
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditEmailUpdated, models.AuditSubjectSetting, "email:"+es.ID, map[string]any{"enabled": es.Enabled})
	writeJSON(w, http.StatusOK, es)
}

func (h *ShopAdminHandler) Appearance(w http.ResponseWriter, r *http.Request) {
	a, err := h.woo.AdminAppearance(r.Context())
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a)
}

// UpdateAppearance is PUT /v1/admin/appearance: the fields given; the others
// keep their value (social/contact: only the networks given change). A body
// with none of the appearance's fields is refused instead of resetting it.
func (h *ShopAdminHandler) UpdateAppearance(w http.ResponseWriter, r *http.Request) {
	a, err := h.woo.CurrentAppearance(r.Context())
	if err != nil {
		writeWooError(w, err)
		return
	}
	if !decodeOnto(w, r, &a, "") {
		return
	}
	saved, err := h.woo.SaveAppearance(r.Context(), a, callerID(r))
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditAppearanceUpdated, models.AuditSubjectSetting, "appearance", map[string]any{"theme": saved.Theme})
	writeJSON(w, http.StatusOK, saved)
}

// ExternalImages is GET /v1/admin/appearance/external-images: the logo,
// favicon and banner images still served from another site (typically the
// former WordPress) and not yet copied into the database.
func (h *ShopAdminHandler) ExternalImages(w http.ResponseWriter, r *http.Request) {
	list, err := h.woo.ExternalAppearanceImages(r.Context(), h.woo.APIBase)
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

type importImagesPayload struct {
	// Fields to import (logo, favicon, banner.slides.N.image...); empty = all.
	Fields []string `json:"fields"`
}

// ImportImages is POST /v1/admin/appearance/import-images: downloads the
// external images (in memory), stores them in the database and points the
// appearance at the copies (a copy wins over its address everywhere).
func (h *ShopAdminHandler) ImportImages(w http.ResponseWriter, r *http.Request) {
	var p importImagesPayload
	if !decodeJSON(w, r, &p) {
		return
	}
	results, err := h.woo.ImportAppearanceImages(r.Context(), woo.Importer{APIBase: h.woo.APIBase, MaxBytes: h.maxUploadBytes}, p.Fields, callerID(r))
	if err != nil {
		writeWooError(w, err)
		return
	}
	imported := 0
	for _, res := range results {
		if res.Error == "" {
			imported++
		}
	}
	h.record(r, models.AuditAppearanceUpdated, models.AuditSubjectSetting, "appearance", map[string]any{"importedImages": imported, "results": results})
	a, err := h.woo.AdminAppearance(r.Context())
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": results, "appearance": a})
}

// CategoryProductOrder is GET /v1/admin/categories/{id}/product-order: the
// category's products in their order (since 1.6.8).
func (h *ShopAdminHandler) CategoryProductOrder(w http.ResponseWriter, r *http.Request) {
	order, err := h.woo.ProductOrder(r.Context(), idParam(r, "id"))
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, order)
}

// SaveCategoryProductOrder is PUT /v1/admin/categories/{id}/product-order
// {"productIds": [...]}: the whole order; [] = the shop's default order.
func (h *ShopAdminHandler) SaveCategoryProductOrder(w http.ResponseWriter, r *http.Request) {
	var in woo.CategoryProductOrderInput
	if !decodeJSON(w, r, &in) {
		return
	}
	if in.ProductIDs == nil {
		writeError(w, http.StatusBadRequest, "productIds is required ([] = the default order)", "errors.productOrderRequired")
		return
	}
	id := idParam(r, "id")
	order, err := h.woo.SetProductOrder(r.Context(), id, in.ProductIDs)
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditTermSaved, models.AuditSubjectTerm, sid(id), map[string]any{"taxonomy": woo.TaxCategory, "productOrder": len(in.ProductIDs)})
	writeJSON(w, http.StatusOK, order)
}

// CategoryVisibility is GET /v1/admin/category-visibility: the categories
// hidden from the storefront by hand ({hidden: [ids]}).
func (h *ShopAdminHandler) CategoryVisibility(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"hidden": h.woo.HiddenCategories(r.Context())})
}

// SaveCategoryVisibility is PUT /v1/admin/category-visibility {hidden: [ids]}.
func (h *ShopAdminHandler) SaveCategoryVisibility(w http.ResponseWriter, r *http.Request) {
	var p struct {
		Hidden []uint64 `json:"hidden"`
	}
	if !decodeJSON(w, r, &p) {
		return
	}
	hidden, err := h.woo.SetHiddenCategories(r.Context(), p.Hidden, callerID(r))
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditSettingsUpdated, models.AuditSubjectSetting, "categoryVisibility", map[string]any{"hidden": hidden})
	writeJSON(w, http.StatusOK, map[string]any{"hidden": hidden})
}

// ------------------------------------------------------------------ product fields

// ProductFields is GET /v1/admin/product-fields/: the definitions of the
// product pages' extra fields, in order.
func (h *ShopAdminHandler) ProductFields(w http.ResponseWriter, r *http.Request) {
	fields, err := h.woo.ProductFields(r.Context())
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"fields": fields})
}

// SaveProductFields is PUT /v1/admin/product-fields/ {"fields": [...]}: the
// whole list, in order (a field left out is removed; its values stay).
func (h *ShopAdminHandler) SaveProductFields(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Fields []woo.ProductField `json:"fields"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	fields, err := h.woo.SaveProductFields(r.Context(), in.Fields, callerID(r))
	if err != nil {
		writeWooError(w, err)
		return
	}
	keys := []string{}
	for _, f := range fields {
		keys = append(keys, f.Key)
	}
	h.record(r, models.AuditProductFieldsSaved, models.AuditSubjectSetting, "productFields", map[string]any{"keys": keys})
	writeJSON(w, http.StatusOK, map[string]any{"fields": fields})
}

// Swatches is GET /v1/admin/swatches: the shop's colors and the values its
// products offer as options, with their shades (none: no swatch yet).
func (h *ShopAdminHandler) Swatches(w http.ResponseWriter, r *http.Request) {
	list, err := h.woo.SwatchUses(r.Context())
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"swatches": list})
}

// SaveSwatches is PUT /v1/admin/swatches {"swatches": [{"name", "colors"}]}:
// the colors given are added or changed (no shade: taken out), the others kept.
func (h *ShopAdminHandler) SaveSwatches(w http.ResponseWriter, r *http.Request) {
	var in woo.SwatchesInput
	if !decodeJSON(w, r, &in) {
		return
	}
	if err := h.woo.SaveSwatches(r.Context(), in.Swatches); err != nil {
		writeWooError(w, err)
		return
	}
	names := []string{}
	for _, sw := range in.Swatches {
		names = append(names, sw.Name)
	}
	h.record(r, models.AuditSettingsUpdated, models.AuditSubjectSetting, "swatches", map[string]any{"changed": names})
	h.Swatches(w, r)
}

// StateCountries is GET /v1/admin/states/: the countries the states table
// (cwmerch_states) has states for, with their count.
func (h *ShopAdminHandler) StateCountries(w http.ResponseWriter, r *http.Request) {
	out, err := h.woo.StateCountries(r.Context(), h.woo.Lang(r.Context()))
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"countries": out})
}

// CountryStates is GET /v1/admin/states/{country}: a country's states.
func (h *ShopAdminHandler) CountryStates(w http.ResponseWriter, r *http.Request) {
	out, err := h.woo.CountryStates(r.Context(), chi.URLParam(r, "country"))
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"country": strings.ToUpper(chi.URLParam(r, "country")), "states": out})
}

// SaveCountryStates is PUT /v1/admin/states/{country} {"states": [...]}: the
// whole ordered list of a country's states ([] removes them).
func (h *ShopAdminHandler) SaveCountryStates(w http.ResponseWriter, r *http.Request) {
	var in struct {
		States []woo.State `json:"states"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	country := strings.ToUpper(chi.URLParam(r, "country"))
	out, err := h.woo.SaveCountryStates(r.Context(), country, in.States)
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditStatesSaved, models.AuditSubjectSetting, "states", map[string]any{"country": country, "count": len(out)})
	writeJSON(w, http.StatusOK, map[string]any{"country": country, "states": out})
}

// CurrencyLabels is GET /v1/admin/currencies: every currency with its labels
// (cwmerch_currency_labels: "TND", "DT", "د.ت") and the shop's.
func (h *ShopAdminHandler) CurrencyLabels(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	out, err := h.woo.AllCurrencyLabels(ctx)
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"currencies": out, "shopCurrency": h.woo.Currency(ctx)})
}

// CurrencyLabelsOf is GET /v1/admin/currencies/{code}: a currency's labels.
func (h *ShopAdminHandler) CurrencyLabelsOf(w http.ResponseWriter, r *http.Request) {
	code := strings.ToUpper(chi.URLParam(r, "code"))
	labels, err := h.woo.CurrencyLabels(r.Context(), code)
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, woo.CurrencyLabelSet{Currency: code, Symbol: woo.CurrencySymbol(code), Labels: labels})
}

// SaveCurrencyLabels is PUT /v1/admin/currencies/{code} {"labels": [...]}:
// the whole ordered list ([] = back to the code and the symbol).
func (h *ShopAdminHandler) SaveCurrencyLabels(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Labels []string `json:"labels"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	code := strings.ToUpper(chi.URLParam(r, "code"))
	labels, err := h.woo.SaveCurrencyLabels(r.Context(), code, in.Labels)
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditCurrencyLabelsSaved, models.AuditSubjectSetting, "currency:"+code, map[string]any{"labels": labels})
	writeJSON(w, http.StatusOK, woo.CurrencyLabelSet{Currency: code, Symbol: woo.CurrencySymbol(code), Labels: labels})
}

// DeliveryCalendar is GET /v1/admin/delivery-calendar: the delivery date
// picked at checkout (closed weekdays, same day cut-off, exceptions).
func (h *ShopAdminHandler) DeliveryCalendar(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	writeJSON(w, http.StatusOK, map[string]any{"calendar": h.woo.DeliveryCalendarConfig(ctx), "available": h.woo.PublicDeliveryCalendar(ctx).Dates,
		"today": h.woo.ShopNow(ctx).Format("2006-01-02")})
}

// SaveDeliveryCalendar is PUT /v1/admin/delivery-calendar (the whole calendar).
func (h *ShopAdminHandler) SaveDeliveryCalendar(w http.ResponseWriter, r *http.Request) {
	var in woo.DeliveryCalendar
	if !decodeJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	out, err := h.woo.SaveDeliveryCalendar(ctx, in, callerID(r))
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditDeliveryCalendarSaved, models.AuditSubjectSetting, "deliveryCalendar", map[string]any{"enabled": out.Enabled})
	writeJSON(w, http.StatusOK, map[string]any{"calendar": out, "available": h.woo.PublicDeliveryCalendar(ctx).Dates,
		"today": h.woo.ShopNow(ctx).Format("2006-01-02")})
}

// Delivery is GET /v1/admin/delivery: the delivery restriction by state and
// the notice under the checkout's delivery address.
func (h *ShopAdminHandler) Delivery(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.woo.DeliveryConfig(r.Context()))
}

// SaveDelivery is PUT /v1/admin/delivery {"states": ["TN:Tunis"], "notice": "..."}.
func (h *ShopAdminHandler) SaveDelivery(w http.ResponseWriter, r *http.Request) {
	var in woo.Delivery
	if !decodeJSON(w, r, &in) {
		return
	}
	out, err := h.woo.SaveDeliveryConfig(r.Context(), in, callerID(r))
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditDeliverySaved, models.AuditSubjectSetting, "delivery", map[string]any{"states": out.States})
	writeJSON(w, http.StatusOK, out)
}

// CheckoutFields is GET /v1/admin/checkout-fields/: the extra fields of the
// checkout form.
func (h *ShopAdminHandler) CheckoutFields(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	writeJSON(w, http.StatusOK, map[string]any{"fields": h.woo.CheckoutFields(ctx), "address": h.woo.AddressFields(ctx),
		"shippingAddress": h.ownShippingLayout(ctx), "phoneValidation": h.woo.PhoneValidation(ctx)})
}

// ownShippingLayout is the delivery address's own layout, nil when it is the
// billing one.
func (h *ShopAdminHandler) ownShippingLayout(ctx context.Context) []woo.AddressField {
	if ship, own := h.woo.ShippingAddressFields(ctx); own {
		return ship
	}
	return nil
}

// SaveCheckoutFields is PUT /v1/admin/checkout-fields/ {"fields": [...],
// "address": [...], "phoneValidation": "international"}: the extra fields'
// whole list, in order (a field left out is no longer asked; the values
// saved in orders stay); "address" (the standard address fields' layout) and
// "phoneValidation" are optional (left out: kept).
func (h *ShopAdminHandler) SaveCheckoutFields(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Fields          *[]woo.CheckoutField `json:"fields"`
		Address         []woo.AddressField   `json:"address"`
		ShippingAddress *[]woo.AddressField  `json:"shippingAddress"`
		PhoneValidation string               `json:"phoneValidation"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	if in.Address != nil || in.ShippingAddress != nil || in.PhoneValidation != "" {
		if _, _, err := h.woo.SaveCheckoutLayout(ctx, in.Address, in.ShippingAddress, in.PhoneValidation, callerID(r)); err != nil {
			writeWooError(w, err)
			return
		}
	}
	fields := h.woo.CheckoutFields(ctx)
	if in.Fields != nil {
		var err error
		if fields, err = h.woo.SaveCheckoutFields(ctx, *in.Fields, callerID(r)); err != nil {
			writeWooError(w, err)
			return
		}
	}
	keys := []string{}
	for _, f := range fields {
		keys = append(keys, f.Key)
	}
	address, phone := h.woo.AddressFields(ctx), h.woo.PhoneValidation(ctx)
	shipping := h.ownShippingLayout(ctx)
	h.record(r, models.AuditCheckoutFieldsSaved, models.AuditSubjectSetting, "checkoutFields", map[string]any{"keys": keys, "address": address, "shippingAddress": shipping, "phoneValidation": phone})
	writeJSON(w, http.StatusOK, map[string]any{"fields": fields, "address": address, "shippingAddress": shipping, "phoneValidation": phone})
}

// SyncProductFieldsFromDivi is POST /v1/admin/product-fields/sync-divi:
// replaces the definitions by the shop's ACF fields as its Divi product page
// layout shows them (404 when it has neither).
func (h *ShopAdminHandler) SyncProductFieldsFromDivi(w http.ResponseWriter, r *http.Request) {
	rep, err := h.woo.SyncProductFieldsFromDivi(r.Context(), callerID(r))
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditProductFieldsSynced, models.AuditSubjectSetting, "productFields",
		map[string]any{"fields": len(rep.Fields), "acfFields": rep.AcfFields, "diviLayout": rep.DiviLayout})
	writeJSON(w, http.StatusOK, rep)
}

// ProductFieldValues is GET /v1/admin/products/{id}/fields: the definitions
// and the product's values ({"fields": [...], "values": {"key": "value"}}).
func (h *ShopAdminHandler) ProductFieldValues(w http.ResponseWriter, r *http.Request) {
	fields, err := h.woo.ProductFields(r.Context())
	if err != nil {
		writeWooError(w, err)
		return
	}
	values, err := h.woo.ProductFieldValues(r.Context(), idParam(r, "id"))
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"fields": fields, "values": values})
}

// SaveProductFieldValues is PUT /v1/admin/products/{id}/fields {"values":
// {"key": "value"}}: the given fields only ("" empties one).
func (h *ShopAdminHandler) SaveProductFieldValues(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Values map[string]string `json:"values"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	id := idParam(r, "id")
	values, err := h.woo.SaveProductFieldValues(r.Context(), id, in.Values)
	if err != nil {
		writeWooError(w, err)
		return
	}
	keys := []string{}
	for k := range in.Values {
		keys = append(keys, k)
	}
	h.record(r, models.AuditProductUpdated, models.AuditSubjectProduct, sid(id), map[string]any{"fields": keys})
	writeJSON(w, http.StatusOK, map[string]any{"values": values})
}

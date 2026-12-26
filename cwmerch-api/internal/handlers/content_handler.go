package handlers

import (
	"net/http"
	"strings"

	"cwmerch-api/internal/models"
	"cwmerch-api/internal/store"
	"cwmerch-api/internal/woo"
)

// ContentHandler serves WordPress' pages and blog posts: the storefront's
// reading and the back office's editing.
type ContentHandler struct {
	auditor
	woo *woo.Store
}

func NewContentHandler(w *woo.Store, audit *store.AuditStore) *ContentHandler {
	return &ContentHandler{auditor: newAuditor(audit), woo: w}
}

func contentQuery(r *http.Request) woo.ContentQuery {
	q := r.URL.Query()
	return woo.ContentQuery{Type: q.Get("type"), Status: q.Get("status"), Search: q.Get("search"), Category: q.Get("category"), Tag: q.Get("tag"),
		Page: queryInt(r, "page", 1), PerPage: queryInt(r, "perPage", 20)}
}

// Resolve is GET /v1/shop/content?path=: the page, post, blog or blog
// category at a storefront path. A shop page asked for with another
// language's bases (/product/… on a shop at /produit/…) or Shopify's
// (/collections/…, /products/…, /pages/…) answers its own address ("moved"),
// where the storefront goes.
func (h *ContentHandler) Resolve(w http.ResponseWriter, r *http.Request) {
	if to := h.woo.MovedPath(r.Context(), r.URL.Query().Get("path")); to != "" {
		writeJSON(w, http.StatusOK, woo.ContentRoute{Kind: "moved", Path: to})
		return
	}
	out, err := h.woo.ResolveContent(r.Context(), r.URL.Query().Get("path"))
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type blogResponse struct {
	woo.Blog
	Posts woo.Paged[woo.Content] `json:"posts"`
}

// Blog is GET /v1/shop/blog: the published posts, newest first.
func (h *ContentHandler) Blog(w http.ResponseWriter, r *http.Request) {
	blog, err := h.woo.Blog(r.Context())
	if err != nil {
		writeWooError(w, err)
		return
	}
	q := contentQuery(r)
	q.Type, q.Status, q.Public = woo.TypePost, "", true
	posts, err := h.woo.Contents(r.Context(), q)
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, blogResponse{Blog: blog, Posts: posts})
}

// List is GET /v1/admin/content?type=page|post&search=&status=&category=.
func (h *ContentHandler) List(w http.ResponseWriter, r *http.Request) {
	res, err := h.woo.Contents(r.Context(), contentQuery(r))
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// write answers a content, its images shown from their database copies.
func (h *ContentHandler) write(w http.ResponseWriter, r *http.Request, status int, c woo.Content) {
	h.woo.WithHTMLCopies(r.Context(), &c.Content)
	writeJSON(w, status, c)
}

// Get is GET /v1/admin/content/{id}.
func (h *ContentHandler) Get(w http.ResponseWriter, r *http.Request) {
	c, err := h.woo.Content(r.Context(), idParam(r, "id"))
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.write(w, r, http.StatusOK, c)
}

func (h *ContentHandler) save(w http.ResponseWriter, r *http.Request, id uint64, status int) {
	var in woo.ContentInput
	if !decodeJSON(w, r, &in) {
		return
	}
	c, err := h.woo.SaveContent(r.Context(), id, in, callerID(r))
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditContentSaved, models.AuditSubjectContent, sid(c.ID), map[string]any{"type": c.Type, "title": c.Title, "status": c.Status})
	h.write(w, r, status, c)
}

// Create is POST /v1/admin/content.
func (h *ContentHandler) Create(w http.ResponseWriter, r *http.Request) {
	h.save(w, r, 0, http.StatusCreated)
}

// Update is PUT /v1/admin/content/{id} (the fields sent only).
func (h *ContentHandler) Update(w http.ResponseWriter, r *http.Request) {
	id := idParam(r, "id")
	if id == 0 {
		writeWooError(w, woo.ErrNotFound)
		return
	}
	h.save(w, r, id, http.StatusOK)
}

// Reset is POST /v1/admin/content/{id}/reset: back to WordPress' version of a
// page builder's content.
func (h *ContentHandler) Reset(w http.ResponseWriter, r *http.Request) {
	c, err := h.woo.ResetContent(r.Context(), idParam(r, "id"))
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditContentSaved, models.AuditSubjectContent, sid(c.ID), map[string]any{"title": c.Title, "reset": true})
	h.write(w, r, http.StatusOK, c)
}

// Delete is DELETE /v1/admin/content/{id}: to WordPress' trash.
func (h *ContentHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id := idParam(r, "id")
	if err := h.woo.DeleteContent(r.Context(), id); err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditContentDeleted, models.AuditSubjectContent, sid(id), nil)
	writeJSON(w, http.StatusOK, map[string]any{"id": id})
}

type contentSettingsResponse struct {
	woo.ContentSettings
	BlogPath string `json:"blogPath"`
}

// Settings is GET /v1/admin/content-settings.
func (h *ContentHandler) Settings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, contentSettingsResponse{h.woo.ContentSettings(r.Context()), h.woo.BlogPermalinks(r.Context()).BlogPath})
}

// SaveSettings is PUT /v1/admin/content-settings.
func (h *ContentHandler) SaveSettings(w http.ResponseWriter, r *http.Request) {
	in := h.woo.ContentSettings(r.Context()) // the fields sent only
	if !decodeJSON(w, r, &in) {
		return
	}
	if len(in.BlogTitle) > 200 || len(in.PagesTitle) > 200 {
		writeError(w, http.StatusBadRequest, "The title is too long (200 characters at most)", "errors.pageTitleTooLong")
		return
	}
	out, err := h.woo.SaveContentSettings(r.Context(), in, callerID(r))
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditPagesSaved, models.AuditSubjectSetting, "content", map[string]any{"pages": out.PagesEnabled, "blog": out.BlogEnabled})
	writeJSON(w, http.StatusOK, contentSettingsResponse{out, strings.TrimRight(h.woo.BlogPermalinks(r.Context()).BlogPath, "/")})
}

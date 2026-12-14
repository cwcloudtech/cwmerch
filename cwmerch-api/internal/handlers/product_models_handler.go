package handlers

import (
	"io"
	"net/http"
	"strings"

	"cwmerch-api/internal/models"
	"cwmerch-api/internal/woo"
)

// The 3D models of a product (.glb, see woo.ProductModel): the back office's
// product > 3D models, and any client of the admin API (an API key).

func (h *ShopAdminHandler) modelLimit() int64 {
	if h.maxModelBytes > 0 {
		return h.maxModelBytes
	}
	return 50 << 20
}

// ProductModels is GET /v1/admin/products/{id}/models.
func (h *ShopAdminHandler) ProductModels(w http.ResponseWriter, r *http.Request) {
	list, err := h.woo.ProductModels(r.Context(), idParam(r, "id"))
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// modelImport is POST /v1/admin/products/{id}/models' JSON body: a model to
// download from an address (Shopify's CDN, any https address).
type modelImport struct {
	URL       string `json:"url"`
	PosterURL string `json:"posterUrl"`
	Alt       string `json:"alt"`
}

// AddProductModel is POST /v1/admin/products/{id}/models: a .glb file sent
// (multipart: "file", optional "poster" image and "alt"), or downloaded from
// an address (JSON {url, posterUrl, alt}).
func (h *ShopAdminHandler) AddProductModel(w http.ResponseWriter, r *http.Request) {
	id := idParam(r, "id")
	var (
		m   woo.ProductModel
		err error
	)
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
		r.Body = http.MaxBytesReader(w, r.Body, h.modelLimit()+h.maxUploadBytes+(1<<20))
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			writeError(w, http.StatusBadRequest, "Invalid upload (multipart field \"file\")", CodeInvalidRequestBody)
			return
		}
		file, header, ferr := r.FormFile("file")
		if ferr != nil {
			writeError(w, http.StatusBadRequest, "Missing file", CodeInvalidRequestBody)
			return
		}
		defer file.Close()
		data, rerr := io.ReadAll(io.LimitReader(file, h.modelLimit()+1))
		if rerr != nil || int64(len(data)) > h.modelLimit() {
			writeError(w, http.StatusBadRequest, "The 3D model is too large", "errors.modelTooLarge")
			return
		}
		in := woo.ModelInput{Filename: header.Filename, Data: data, Alt: r.FormValue("alt")}
		if pf, ph, perr := r.FormFile("poster"); perr == nil {
			defer pf.Close()
			pdata, rerr := io.ReadAll(io.LimitReader(pf, h.maxUploadBytes+1))
			if rerr != nil || int64(len(pdata)) > h.maxUploadBytes {
				writeError(w, http.StatusBadRequest, "Image is too large", "errors.imageTooLarge")
				return
			}
			in.Poster, in.PosterName, in.PosterType = pdata, ph.Filename, ph.Header.Get("Content-Type")
		}
		m, err = h.woo.AddProductModel(r.Context(), id, in, callerID(r))
	} else {
		var body modelImport
		if !decodeJSON(w, r, &body) {
			return
		}
		im := woo.Importer{APIBase: h.woo.APIBase, MaxBytes: h.maxUploadBytes, MaxModelBytes: h.modelLimit()}
		m, err = h.woo.ImportProductModel(r.Context(), im, id, body.URL, body.PosterURL, body.Alt, callerID(r))
	}
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditProductModelsSaved, models.AuditSubjectProduct, sid(id), map[string]any{"added": m.Name})
	writeJSON(w, http.StatusCreated, m)
}

// SaveProductModels is PUT /v1/admin/products/{id}/models: [{id, alt}] in
// the new order; the models left out are removed (and their files, when
// nothing else shows them).
func (h *ShopAdminHandler) SaveProductModels(w http.ResponseWriter, r *http.Request) {
	id := idParam(r, "id")
	var body []woo.ModelOrder
	if !decodeJSON(w, r, &body) {
		return
	}
	list, err := h.woo.SaveProductModels(r.Context(), id, body)
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditProductModelsSaved, models.AuditSubjectProduct, sid(id), map[string]any{"count": len(list)})
	writeJSON(w, http.StatusOK, list)
}

// DeleteProductModel is DELETE /v1/admin/products/{id}/models/{modelId}.
func (h *ShopAdminHandler) DeleteProductModel(w http.ResponseWriter, r *http.Request) {
	id, modelID := idParam(r, "id"), idParam(r, "modelId")
	if err := h.woo.DeleteProductModel(r.Context(), id, modelID); err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditProductModelsSaved, models.AuditSubjectProduct, sid(id), map[string]any{"removed": modelID})
	w.WriteHeader(http.StatusNoContent)
}

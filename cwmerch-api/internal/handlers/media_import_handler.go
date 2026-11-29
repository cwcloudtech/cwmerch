package handlers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"cwmerch-api/internal/models"
	"cwmerch-api/internal/store"
	"cwmerch-api/internal/woo"
)

// MediaImportHandler copies every image still served from elsewhere (the
// appearance's and the media library's, typically on the former WordPress)
// into the database, so the WordPress site can be switched off: only its
// database, enriched by cwmerch, is needed then.
type MediaImportHandler struct {
	audit    auditor
	woo      *woo.Store
	maxBytes int64

	mu  sync.Mutex
	job *MediaImportJob
}

// MediaImportJob is a run (one at a time).
type MediaImportJob struct {
	ID         string             `json:"id"`
	Status     string             `json:"status"` // running | done | failed
	Total      int64              `json:"total"`
	Done       int64              `json:"done"`
	Imported   int64              `json:"imported"`
	Failed     int64              `json:"failed"`
	Errors     []woo.ImportResult `json:"errors"`
	Appearance []woo.ImportResult `json:"appearance"`
	StartedAt  time.Time          `json:"startedAt"`
	FinishedAt *time.Time         `json:"finishedAt,omitempty"`
	Error      string             `json:"error,omitempty"`
}

const maxImportErrors = 50

func NewMediaImportHandler(w *woo.Store, audit *store.AuditStore, maxBytes int64) *MediaImportHandler {
	if maxBytes <= 0 {
		maxBytes = 20 << 20
	}
	return &MediaImportHandler{audit: newAuditor(audit), woo: w, maxBytes: maxBytes}
}

func (h *MediaImportHandler) current() *MediaImportJob {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.job == nil {
		return nil
	}
	j := *h.job
	j.Errors = append([]woo.ImportResult(nil), h.job.Errors...)
	return &j
}

// Status is GET /v1/admin/media/db-import: how many images are still served
// from elsewhere, and the running/last import.
func (h *MediaImportHandler) Status(w http.ResponseWriter, r *http.Request) {
	total, pending, err := h.woo.CountImageAttachments(r.Context())
	if err != nil {
		writeWooError(w, err)
		return
	}
	appearance, err := h.woo.ExternalAppearanceImages(r.Context(), h.woo.APIBase)
	if err != nil {
		writeWooError(w, err)
		return
	}
	content, err := h.woo.ContentImages(r.Context())
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"total": total, "pending": pending, "appearance": appearance,
		"content": len(content), "contentSamples": content[:min(len(content), 20)], "job": h.current()})
}

// Start is POST /v1/admin/media/db-import (202, then poll Status).
func (h *MediaImportHandler) Start(w http.ResponseWriter, r *http.Request) {
	// Optional body: {items:[{source,where,url}]} re-imports those, {filter:
	// {source,search}} every image the list shows with that filter; nothing
	// (or {}) everything.
	var p startImportPayload
	if r.ContentLength != 0 {
		if !decodeJSON(w, r, &p) {
			return
		}
	}
	h.mu.Lock()
	if h.job != nil && h.job.Status == "running" {
		h.mu.Unlock()
		writeError(w, http.StatusConflict, "An import is already running", "errors.mediaImportRunning")
		return
	}
	job := &MediaImportJob{ID: uuid.NewString(), Status: "running", StartedAt: time.Now().UTC(), Errors: []woo.ImportResult{}, Appearance: []woo.ImportResult{}}
	h.job = job
	h.mu.Unlock()
	by := callerID(r)
	switch {
	case len(p.Items) > 0:
		h.audit.record(r, models.AuditMediaImported, models.AuditSubjectMedia, "database", map[string]any{"job": job.ID, "selected": len(p.Items)})
		go h.runSelection(by, p.Items, nil)
	case p.Filter != nil:
		h.audit.record(r, models.AuditMediaImported, models.AuditSubjectMedia, "database", map[string]any{"job": job.ID, "filter": p.Filter})
		go h.runSelection(by, nil, p.Filter)
	default:
		h.audit.record(r, models.AuditMediaImported, models.AuditSubjectMedia, "database", map[string]any{"job": job.ID})
		go h.run(by)
	}
	writeJSON(w, http.StatusAccepted, h.current())
}

func (h *MediaImportHandler) update(fn func(j *MediaImportJob)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	fn(h.job)
}

func (h *MediaImportHandler) run(by uint64) {
	ctx := context.Background()
	im := woo.Importer{APIBase: h.woo.APIBase, MaxBytes: h.maxBytes}
	var finish func(err error)
	defer func() {
		if p := recover(); p != nil {
			finish(fmt.Errorf("import aborted: %v", p))
		}
	}()
	finish = func(err error) {
		now := time.Now().UTC()
		h.update(func(j *MediaImportJob) {
			j.FinishedAt = &now
			j.Status = "done"
			if err != nil {
				j.Status, j.Error = "failed", err.Error()
			}
		})
		if err != nil {
			slog.Error("media import failed", "error", err)
		}
	}

	// The appearance first (logo, favicon, banner slides).
	appearance, err := h.woo.ImportAppearanceImages(ctx, im, nil, by)
	if err != nil {
		finish(err)
		return
	}
	h.update(func(j *MediaImportJob) { j.Appearance = appearance })

	_, pending, err := h.woo.CountImageAttachments(ctx)
	if err != nil {
		finish(err)
		return
	}
	// Then the images written in the content (descriptions, announcements,
	// social images): listed now so the total is known.
	content, err := h.woo.ContentImages(ctx)
	if err != nil {
		finish(err)
		return
	}
	h.update(func(j *MediaImportJob) { j.Total = pending + int64(len(content)) })

	jobs := make(chan woo.ContentImage)
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for a := range jobs {
				_, err := h.woo.ImportURL(ctx, im, a.URL, by)
				h.update(func(j *MediaImportJob) {
					j.Done++
					if err != nil {
						j.Failed++
						if len(j.Errors) < maxImportErrors {
							j.Errors = append(j.Errors, woo.ImportResult{Field: a.Where, From: a.URL, Error: err.Error()})
						}
					} else {
						j.Imported++
					}
				})
			}
		}()
	}
	var after uint64
	for {
		batch, err := h.woo.AttachmentsToImport(ctx, after, 200)
		if err != nil {
			close(jobs)
			wg.Wait()
			finish(err)
			return
		}
		if len(batch) == 0 {
			break
		}
		urls := make([]string, len(batch))
		for i, a := range batch {
			urls[i] = a.URL
		}
		copies := h.woo.DBCopies(ctx, urls)
		for _, a := range batch {
			if _, ok := copies[a.URL]; ok || !woo.IsExternalURL(a.URL, h.woo.APIBase) {
				continue
			}
			jobs <- woo.ContentImage{Where: "attachment " + sid(a.ID), URL: a.URL}
		}
		after = batch[len(batch)-1].ID
	}
	for _, c := range content {
		jobs <- c
	}
	close(jobs)
	wg.Wait()
	finish(nil)
}

// PendingImage is one image still served from elsewhere.
type PendingImage struct {
	Source string `json:"source"` // appearance | attachment | content
	Where  string `json:"where"`  // logo, banner.slides.0.image, attachment 12, product 34…
	URL    string `json:"url"`
	// Detected: the appearance's logo comes from WordPress (not saved in cwmerch).
	Detected bool `json:"detected,omitempty"`
}

func (h *MediaImportHandler) pending(ctx context.Context) ([]PendingImage, error) {
	out := []PendingImage{}
	seen := map[string]bool{}
	appearance, err := h.woo.ExternalAppearanceImages(ctx, h.woo.APIBase)
	if err != nil {
		return nil, err
	}
	for _, e := range appearance {
		out = append(out, PendingImage{Source: "appearance", Where: e.Field, URL: e.URL, Detected: e.Detected})
	}
	var after uint64
	for {
		batch, err := h.woo.AttachmentsToImport(ctx, after, 500)
		if err != nil {
			return nil, err
		}
		if len(batch) == 0 {
			break
		}
		urls := make([]string, len(batch))
		for i, a := range batch {
			urls[i] = a.URL
		}
		copies := h.woo.DBCopies(ctx, urls)
		for _, a := range batch {
			if _, ok := copies[a.URL]; ok || !woo.IsExternalURL(a.URL, h.woo.APIBase) || seen[a.URL] {
				continue
			}
			seen[a.URL] = true
			out = append(out, PendingImage{Source: "attachment", Where: "attachment " + sid(a.ID), URL: a.URL})
		}
		after = batch[len(batch)-1].ID
	}
	content, err := h.woo.ContentImages(ctx)
	if err != nil {
		return nil, err
	}
	for _, c := range content {
		if !seen[c.URL] {
			seen[c.URL] = true
			out = append(out, PendingImage{Source: "content", Where: c.Where, URL: c.URL})
		}
	}
	return out, nil
}

// Items is GET /v1/admin/media/db-import/items?source=&search=&page=&perPage=:
// every image still served from elsewhere (appearance, media library, content).
func (h *MediaImportHandler) Items(w http.ResponseWriter, r *http.Request) {
	all, err := h.pending(r.Context())
	if err != nil {
		writeWooError(w, err)
		return
	}
	q := r.URL.Query()
	counts := map[string]int{"appearance": 0, "attachment": 0, "content": 0}
	for _, it := range all {
		counts[it.Source]++
	}
	items := filterPending(all, importFilter{Source: q.Get("source"), Search: q.Get("search")})
	page, _ := strconv.Atoi(q.Get("page"))
	perPage, _ := strconv.Atoi(q.Get("perPage"))
	page, perPage, offset := woo.Page(page, perPage)
	end := min(offset+perPage, len(items))
	pageItems := []PendingImage{}
	if offset < len(items) {
		pageItems = items[offset:end]
	}
	writeJSON(w, http.StatusOK, map[string]any{"page": woo.NewPaged(pageItems, int64(len(items)), page, perPage),
		"counts": counts, "total": len(all), "job": h.current()})
}

type importOnePayload struct {
	Source string `json:"source"`
	Where  string `json:"where"`
	URL    string `json:"url"`
}

// ImportOne is POST /v1/admin/media/db-import/one: copies one image into the
// database (an appearance image is also pointed at its copy).
func (h *MediaImportHandler) ImportOne(w http.ResponseWriter, r *http.Request) {
	var p importOnePayload
	if !decodeJSON(w, r, &p) {
		return
	}
	p.URL = strings.TrimSpace(p.URL)
	if p.URL == "" || !woo.IsExternalURL(p.URL, h.woo.APIBase) {
		writeError(w, http.StatusBadRequest, "An external image address is required", "errors.invalidUrl")
		return
	}
	im := woo.Importer{APIBase: h.woo.APIBase, MaxBytes: h.maxBytes}
	res := woo.ImportResult{Field: p.Where, From: p.URL}
	if p.Source == "appearance" {
		results, err := h.woo.ImportAppearanceImages(r.Context(), im, []string{p.Where}, callerID(r))
		if err != nil {
			writeWooError(w, err)
			return
		}
		if len(results) > 0 {
			res = results[0]
		} else {
			res.Error = "already imported"
		}
	} else {
		to, err := h.woo.ImportURL(r.Context(), im, p.URL, callerID(r))
		res.To = to
		if err != nil {
			res.Error = err.Error()
		}
	}
	h.audit.record(r, models.AuditMediaImported, models.AuditSubjectMedia, "database", map[string]any{"result": res})
	// 200 either way: a failed download is the result (its error), not the API's.
	writeJSON(w, http.StatusOK, res)
}

// importFilter is the list's filter (source, search in the address / place).
type importFilter struct {
	Source string `json:"source"`
	Search string `json:"search"`
}

type startImportPayload struct {
	Items  []importOnePayload `json:"items"`
	Filter *importFilter      `json:"filter"`
}

func filterPending(all []PendingImage, f importFilter) []PendingImage {
	search := strings.ToLower(strings.TrimSpace(f.Search))
	out := []PendingImage{}
	for _, it := range all {
		if (f.Source != "" && it.Source != f.Source) || (search != "" && !strings.Contains(strings.ToLower(it.URL+" "+it.Where), search)) {
			continue
		}
		out = append(out, it)
	}
	return out
}

// runSelection re-imports the selected images (or all those a filter lists):
// the appearance's through its own import (it points the appearance at the
// copies), the others by address, 4 at a time.
func (h *MediaImportHandler) runSelection(by uint64, items []importOnePayload, filter *importFilter) {
	ctx := context.Background()
	im := woo.Importer{APIBase: h.woo.APIBase, MaxBytes: h.maxBytes}
	var finish func(err error)
	finish = func(err error) {
		now := time.Now().UTC()
		h.update(func(j *MediaImportJob) {
			j.FinishedAt = &now
			j.Status = "done"
			if err != nil {
				j.Status, j.Error = "failed", err.Error()
			}
		})
		if err != nil {
			slog.Error("media import failed", "error", err)
		}
	}
	defer func() {
		if p := recover(); p != nil {
			finish(fmt.Errorf("import aborted: %v", p))
		}
	}()
	if filter != nil {
		all, err := h.pending(ctx)
		if err != nil {
			finish(err)
			return
		}
		for _, it := range filterPending(all, *filter) {
			items = append(items, importOnePayload{Source: it.Source, Where: it.Where, URL: it.URL})
		}
	}
	fields := []string{}
	others := []importOnePayload{}
	seen := map[string]bool{}
	for _, it := range items {
		it.URL = strings.TrimSpace(it.URL)
		if it.Source == "appearance" && it.Where != "" {
			fields = append(fields, it.Where)
			continue
		}
		if it.URL == "" || seen[it.URL] || !woo.IsExternalURL(it.URL, h.woo.APIBase) {
			continue
		}
		seen[it.URL] = true
		others = append(others, it)
	}
	h.update(func(j *MediaImportJob) { j.Total = int64(len(fields) + len(others)) })
	record := func(field, from string, err error) {
		h.update(func(j *MediaImportJob) {
			j.Done++
			if err != nil {
				j.Failed++
				if len(j.Errors) < maxImportErrors {
					j.Errors = append(j.Errors, woo.ImportResult{Field: field, From: from, Error: err.Error()})
				}
			} else {
				j.Imported++
			}
		})
	}
	if len(fields) > 0 {
		results, err := h.woo.ImportAppearanceImages(ctx, im, fields, by)
		if err != nil {
			finish(err)
			return
		}
		h.update(func(j *MediaImportJob) { j.Appearance = results })
		for _, res := range results {
			var e error
			if res.Error != "" {
				e = errors.New(res.Error)
			}
			record(res.Field, res.From, e)
		}
		// Fields already imported meanwhile count as done.
		for i := len(results); i < len(fields); i++ {
			record(fields[i], "", nil)
		}
	}
	jobs := make(chan importOnePayload)
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for it := range jobs {
				_, err := h.woo.ImportURL(ctx, im, it.URL, by)
				record(it.Where, it.URL, err)
			}
		}()
	}
	for _, it := range others {
		jobs <- it
	}
	close(jobs)
	wg.Wait()
	finish(nil)
}

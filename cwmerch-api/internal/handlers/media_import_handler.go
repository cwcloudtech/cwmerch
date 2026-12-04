package handlers

import (
	"context"
	"cwmerch-api/internal/infra"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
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
	// Infra shares locks and rate limits between instances (Redis), optional.
	Infra    *infra.Service
	audit    auditor
	woo      *woo.Store
	maxBytes int64

	mu  sync.Mutex
	job *MediaImportJob
}

// MediaImportJob is a run (one at a time).
type MediaImportJob struct {
	ID       string `json:"id"`
	Status   string `json:"status"` // running | done | failed
	Total    int64  `json:"total"`
	Done     int64  `json:"done"`
	Imported int64  `json:"imported"`
	Failed   int64  `json:"failed"`
	// A forced run downloads again the images already imported: refreshed
	// (the source serves another image now) or unchanged.
	Force      bool               `json:"force,omitempty"`
	Refreshed  int64              `json:"refreshed"`
	Unchanged  int64              `json:"unchanged"`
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
	sources, err := h.woo.CountMediaSources(r.Context())
	if err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"total": total, "pending": pending, "appearance": appearance,
		"content": len(content), "contentSamples": content[:min(len(content), 20)], "job": h.current(),
		"imported": sources, "wordpressUrl": h.woo.WordPressBase(r.Context())})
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
	im, ok := h.importer(w, r, p.WordPressURL)
	if !ok {
		return
	}
	lease, ok := jobLock(w, r, h.Infra, "media-import", "An import is already running", "errors.mediaImportRunning")
	if !ok {
		return
	}
	// A selection with imported images downloads them again: shown as forced.
	forced := p.Force || (p.Filter != nil && p.Filter.WithImported)
	for _, it := range p.Items {
		forced = forced || it.Force
	}
	h.mu.Lock()
	if h.job != nil && h.job.Status == "running" {
		h.mu.Unlock()
		lease.Release()
		writeError(w, http.StatusConflict, "An import is already running", "errors.mediaImportRunning")
		return
	}
	job := &MediaImportJob{ID: uuid.NewString(), Status: "running", StartedAt: time.Now().UTC(), Errors: []woo.ImportResult{}, Appearance: []woo.ImportResult{},
		Force: forced}
	h.job = job
	h.mu.Unlock()
	lease.ReleaseWhen(func() bool { j := h.current(); return j == nil || j.Status != "running" })
	by := callerID(r)
	switch {
	case len(p.Items) > 0:
		h.audit.record(r, models.AuditMediaImported, models.AuditSubjectMedia, "database", map[string]any{"job": job.ID, "selected": len(p.Items)})
		go h.runSelection(by, im, p.Items, nil, p.Force)
	case p.Filter != nil:
		h.audit.record(r, models.AuditMediaImported, models.AuditSubjectMedia, "database", map[string]any{"job": job.ID, "filter": p.Filter})
		go h.runSelection(by, im, nil, p.Filter, p.Force)
	default:
		h.audit.record(r, models.AuditMediaImported, models.AuditSubjectMedia, "database", map[string]any{"job": job.ID, "force": p.Force})
		go h.run(by, im, p.Force)
	}
	writeJSON(w, http.StatusAccepted, h.current())
}

func (h *MediaImportHandler) update(fn func(j *MediaImportJob)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	fn(h.job)
}

// importer downloads within the size limit, WordPress uploads from the given
// WordPress (else the configured or detected one).
func (h *MediaImportHandler) importer(w http.ResponseWriter, r *http.Request, wordpressURL string) (woo.Importer, bool) {
	im := woo.Importer{APIBase: h.woo.APIBase, MaxBytes: h.maxBytes}
	wordpressURL = strings.TrimRight(strings.TrimSpace(wordpressURL), "/")
	if wordpressURL == "" {
		im.WordPress = h.woo.WordPressBase(r.Context())
		return im, true
	}
	if u, err := url.Parse(wordpressURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		writeError(w, http.StatusBadRequest, "The WordPress address must be an http(s) URL", "errors.invalidUrl")
		return im, false
	}
	im.WordPress = wordpressURL
	return im, true
}

// refreshAll downloads again every image imported so far, from its source.
func (h *MediaImportHandler) refreshAll(ctx context.Context, im woo.Importer, jobs chan<- func()) error {
	after := ""
	for {
		batch, err := h.woo.MediaSources(ctx, after, 200)
		if err != nil {
			return err
		}
		if len(batch) == 0 {
			return nil
		}
		for _, src := range batch {
			jobs <- func() { h.refreshOne(ctx, im, src, "") }
		}
		after = batch[len(batch)-1].Key
	}
}

func (h *MediaImportHandler) refreshOne(ctx context.Context, im woo.Importer, src woo.MediaSource, where string) {
	_, changed, err := h.woo.RefreshSource(ctx, im, src)
	h.update(func(j *MediaImportJob) {
		j.Done++
		switch {
		case err != nil:
			j.Failed++
			if len(j.Errors) < maxImportErrors {
				j.Errors = append(j.Errors, woo.ImportResult{Field: where, From: woo.WordPressSource(src.URL, im.WordPress), Error: err.Error()})
			}
		case changed:
			j.Refreshed++
		default:
			j.Unchanged++
		}
	})
}

func (h *MediaImportHandler) run(by uint64, im woo.Importer, force bool) {
	ctx := context.Background()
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
	if force {
		finish(h.refreshPhase(ctx, im))
		return
	}
	finish(nil)
}

// refreshPhase downloads again, 4 at a time, every image imported so far.
func (h *MediaImportHandler) refreshPhase(ctx context.Context, im woo.Importer) error {
	n, err := h.woo.CountMediaSources(ctx)
	if err != nil {
		return err
	}
	h.update(func(j *MediaImportJob) { j.Total += n })
	work := make(chan func())
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for f := range work {
				f()
			}
		}()
	}
	err = h.refreshAll(ctx, im, work)
	close(work)
	wg.Wait()
	return err
}

// PendingImage is one image still served from elsewhere, or (Imported) one
// already copied that can be downloaded again from its source.
type PendingImage struct {
	Source string `json:"source"` // appearance | attachment | content | other
	Where  string `json:"where"`  // logo, banner.slides.0.image, attachment 12, product 34…
	URL    string `json:"url"`
	// Detected: the appearance's logo comes from WordPress (not saved in cwmerch).
	Detected bool `json:"detected,omitempty"`
	// Imported: copied already (Copy is the copy's address).
	Imported bool   `json:"imported,omitempty"`
	Copy     string `json:"copy,omitempty"`
	// Error: why the last import of this image failed.
	Error string `json:"error,omitempty"`
}

// pending lists the images not imported yet (a failed one included) and, with
// withImported, the imported ones too (re-importable from their source).
func (h *MediaImportHandler) pending(ctx context.Context, withImported bool) ([]PendingImage, error) {
	out := []PendingImage{}
	seen := map[string]bool{} // listed addresses
	keys := map[string]bool{} // their source keys
	add := func(it PendingImage) {
		seen[it.URL] = true
		keys[woo.SourceKey(it.URL)] = true
		if it.Imported && !withImported {
			return
		}
		out = append(out, it)
	}
	appearance, err := h.woo.ExternalAppearanceImages(ctx, h.woo.APIBase)
	if err != nil {
		return nil, err
	}
	for _, e := range appearance {
		add(PendingImage{Source: "appearance", Where: e.Field, URL: e.URL, Detected: e.Detected})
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
			if !woo.IsExternalURL(a.URL, h.woo.APIBase) || seen[a.URL] {
				continue
			}
			copy, ok := copies[a.URL]
			add(PendingImage{Source: "attachment", Where: "attachment " + sid(a.ID), URL: a.URL, Imported: ok, Copy: copy})
		}
		after = batch[len(batch)-1].ID
	}
	content, err := h.woo.ContentImages(ctx)
	if err != nil {
		return nil, err
	}
	urls := make([]string, len(content))
	for i, c := range content {
		urls[i] = c.URL
	}
	copies := h.woo.DBCopies(ctx, urls)
	for _, c := range content {
		if !seen[c.URL] {
			copy, ok := copies[c.URL]
			add(PendingImage{Source: "content", Where: c.Where, URL: c.URL, Imported: ok, Copy: copy})
		}
	}
	if withImported {
		// The other imported addresses (an appearance image, a content now
		// pointing at its copy...): every source can be downloaded again.
		var afterKey string
		for {
			batch, err := h.woo.MediaSources(ctx, afterKey, 500)
			if err != nil {
				return nil, err
			}
			if len(batch) == 0 {
				break
			}
			urls := make([]string, 0, len(batch))
			for _, m := range batch {
				urls = append(urls, m.URL)
			}
			copies := h.woo.DBCopies(ctx, urls)
			for _, m := range batch {
				if !keys[m.Key] && m.URL != "" {
					keys[m.Key] = true
					out = append(out, PendingImage{Source: "other", Where: "file " + sid(m.MediaID), URL: m.URL, Imported: true, Copy: copies[m.URL]})
				}
			}
			afterKey = batch[len(batch)-1].Key
		}
	}
	// The last import's failures.
	if j := h.current(); j != nil && len(j.Errors) > 0 {
		failed := map[string]string{} // by source key: the address may have been rewritten to the WordPress
		for _, e := range j.Errors {
			if e.From != "" {
				failed[woo.SourceKey(e.From)] = e.Error
			}
		}
		for i := range out {
			if !out[i].Imported {
				out[i].Error = failed[woo.SourceKey(out[i].URL)]
			}
		}
	}
	return out, nil
}

// Items is GET /v1/admin/media/db-import/items?source=&search=&withImported=&page=&perPage=:
// every image still served from elsewhere (appearance, media library, content)
// or whose import failed; with withImported=1, the imported ones too.
func (h *MediaImportHandler) Items(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	withImported := q.Get("withImported") == "1" || q.Get("withImported") == "true"
	all, err := h.pending(r.Context(), withImported)
	if err != nil {
		writeWooError(w, err)
		return
	}
	counts := map[string]int{"appearance": 0, "attachment": 0, "content": 0}
	pendingTotal, imported := 0, 0
	for _, it := range all {
		if it.Imported {
			imported++
			continue
		}
		counts[it.Source]++
		pendingTotal++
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
		"counts": counts, "total": pendingTotal, "imported": imported, "job": h.current()})
}

type importOnePayload struct {
	Source string `json:"source"`
	Where  string `json:"where"`
	URL    string `json:"url"`
	// WordPressURL: where WordPress uploads are downloaded from (default: the
	// configured or detected WordPress). Force: download again an image
	// already imported, from its source.
	WordPressURL string `json:"wordpressUrl,omitempty"`
	Force        bool   `json:"force,omitempty"`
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
	im, ok := h.importer(w, r, p.WordPressURL)
	if !ok {
		return
	}
	res := woo.ImportResult{Field: p.Where, From: p.URL}
	src, imported, err := h.woo.MediaSourceFor(r.Context(), p.URL)
	if err != nil {
		writeWooError(w, err)
		return
	}
	if p.Force && imported {
		to, _, err := h.woo.RefreshSource(r.Context(), im, src)
		res.To = to
		if err != nil {
			res.Error = err.Error()
		}
		h.audit.record(r, models.AuditMediaImported, models.AuditSubjectMedia, "database", map[string]any{"result": res, "force": true})
		writeJSON(w, http.StatusOK, res)
		return
	}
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

// importFilter is the list's filter (source, search in the address / place;
// WithImported: the imported images too, downloaded again from their source).
type importFilter struct {
	Source       string `json:"source"`
	Search       string `json:"search"`
	WithImported bool   `json:"withImported,omitempty"`
}

type startImportPayload struct {
	Items  []importOnePayload `json:"items"`
	Filter *importFilter      `json:"filter"`
	// WordPressURL and Force: see importOnePayload. A forced run without a
	// selection downloads again every image imported so far, whatever its
	// source (WordPress, Shopify, any address), after importing the others.
	WordPressURL string `json:"wordpressUrl,omitempty"`
	Force        bool   `json:"force,omitempty"`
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
func (h *MediaImportHandler) runSelection(by uint64, im woo.Importer, items []importOnePayload, filter *importFilter, force bool) {
	ctx := context.Background()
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
		all, err := h.pending(ctx, filter.WithImported)
		if err != nil {
			finish(err)
			return
		}
		for _, it := range filterPending(all, *filter) {
			items = append(items, importOnePayload{Source: it.Source, Where: it.Where, URL: it.URL, Force: it.Imported})
		}
	}
	fields := []string{}
	others := []importOnePayload{}
	seen := map[string]bool{}
	for _, it := range items {
		it.URL = strings.TrimSpace(it.URL)
		if it.Source == "appearance" && it.Where != "" && !it.Force {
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
				if force || it.Force {
					if src, ok, err := h.woo.MediaSourceFor(ctx, it.URL); err == nil && ok {
						h.refreshOne(ctx, im, src, it.Where)
						continue
					}
				}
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

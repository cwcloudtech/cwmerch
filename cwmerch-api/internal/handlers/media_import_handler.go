package handlers

import (
	"context"
	"log/slog"
	"net/http"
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
	writeJSON(w, http.StatusOK, map[string]any{"total": total, "pending": pending, "appearance": appearance, "job": h.current()})
}

// Start is POST /v1/admin/media/db-import (202, then poll Status).
func (h *MediaImportHandler) Start(w http.ResponseWriter, r *http.Request) {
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
	h.audit.record(r, models.AuditMediaImported, models.AuditSubjectMedia, "database", map[string]any{"job": job.ID})
	go h.run(by)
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
	finish := func(err error) {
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
	h.update(func(j *MediaImportJob) { j.Total = pending })

	jobs := make(chan woo.PendingAttachment)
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
							j.Errors = append(j.Errors, woo.ImportResult{Field: "attachment " + sid(a.ID), From: a.URL, Error: err.Error()})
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
			jobs <- a
		}
		after = batch[len(batch)-1].ID
	}
	close(jobs)
	wg.Wait()
	finish(nil)
}

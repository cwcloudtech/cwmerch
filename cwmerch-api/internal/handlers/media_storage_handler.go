package handlers

import (
	"context"
	"cwmerch-api/internal/infra"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"

	"cwmerch-api/internal/models"
	"cwmerch-api/internal/store"
	"cwmerch-api/internal/woo"
)

// MediaStorageHandler shows where the media files' bytes are (database or S3)
// and moves them to the configured storage.
type MediaStorageHandler struct {
	// Infra shares locks and rate limits between instances (Redis), optional.
	Infra *infra.Service
	audit auditor
	woo   *woo.Store

	mu  sync.Mutex
	job *MediaMoveJob
}

// MediaMoveJob is a move, or (To "png") the conversion of the stored WebP
// files (one at a time).
type MediaMoveJob struct {
	ID         string             `json:"id"`
	To         string             `json:"to"`
	Converted  int64              `json:"converted,omitempty"`
	Kept       int64              `json:"kept,omitempty"` // animated WebP
	Status     string             `json:"status"`         // running | done | failed
	Total      int64              `json:"total"`
	Done       int64              `json:"done"`
	Failed     int64              `json:"failed"`
	Errors     []woo.ImportResult `json:"errors"`
	StartedAt  time.Time          `json:"startedAt"`
	FinishedAt *time.Time         `json:"finishedAt,omitempty"`
	Error      string             `json:"error,omitempty"`
}

func NewMediaStorageHandler(w *woo.Store, audit *store.AuditStore) *MediaStorageHandler {
	return &MediaStorageHandler{audit: newAuditor(audit), woo: w}
}

func (h *MediaStorageHandler) current() *MediaMoveJob {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.job == nil {
		return nil
	}
	j := *h.job
	j.Errors = append([]woo.ImportResult(nil), h.job.Errors...)
	return &j
}

// Status is GET /v1/admin/media/storage: the storage new files go to, whether
// S3 is configured, how many files are in each, and the running/last move.
func (h *MediaStorageHandler) Status(w http.ResponseWriter, r *http.Request) {
	inDB, onS3, err := h.woo.MediaStorageCounts(r.Context())
	if err != nil {
		writeWooError(w, err)
		return
	}
	webp, err := h.woo.CountStoredWebP(r.Context())
	if err != nil {
		writeWooError(w, err)
		return
	}
	objects := h.woo.ObjectStore(r.Context())
	s3 := map[string]any{"configured": objects.Configured()}
	if objects.Configured() {
		s3["bucket"], s3["endpoint"], s3["prefix"] = objects.Bucket, objects.Endpoint, objects.Prefix
	}
	writeJSON(w, http.StatusOK, map[string]any{"storage": h.woo.MediaStorage(r.Context()), "s3": s3,
		"counts": map[string]int64{woo.StorageDB: inDB, woo.StorageS3: onS3, "webp": webp}, "job": h.current()})
}

type moveMediaPayload struct {
	To string `json:"to"` // db | s3
}

// Move is POST /v1/admin/media/storage {to}: moves every file to the
// database or to S3 (202, then poll Status).
func (h *MediaStorageHandler) Move(w http.ResponseWriter, r *http.Request) {
	var p moveMediaPayload
	if !decodeJSON(w, r, &p) {
		return
	}
	if p.To != woo.StorageDB && p.To != woo.StorageS3 {
		writeError(w, http.StatusBadRequest, `"to" must be "db" or "s3"`, "errors.invalidStorage")
		return
	}
	if p.To == woo.StorageS3 && !h.woo.ObjectStore(r.Context()).Configured() {
		writeError(w, http.StatusBadRequest, "S3 storage is not configured", "errors.s3NotConfigured")
		return
	}
	job, ok := h.start(w, r, p.To)
	if !ok {
		return
	}
	h.audit.record(r, models.AuditMediaImported, models.AuditSubjectMedia, p.To, map[string]any{"job": job.ID, "move": p.To})
	go h.run(p.To)
	writeJSON(w, http.StatusAccepted, h.current())
}

// start creates the job, unless a move or a conversion is running (409).
func (h *MediaStorageHandler) start(w http.ResponseWriter, r *http.Request, to string) (*MediaMoveJob, bool) {
	lease, ok := jobLock(w, r, h.Infra, "media-storage", "A move is already running", "errors.mediaMoveRunning")
	if !ok {
		return nil, false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.job != nil && h.job.Status == "running" {
		lease.Release()
		writeError(w, http.StatusConflict, "A move is already running", "errors.mediaMoveRunning")
		return nil, false
	}
	h.job = &MediaMoveJob{ID: uuid.NewString(), To: to, Status: "running", StartedAt: time.Now().UTC(), Errors: []woo.ImportResult{}}
	lease.ReleaseWhen(func() bool { j := h.current(); return j == nil || j.Status != "running" })
	return h.job, true
}

// ConvertWebP is POST /v1/admin/media/storage/convert-webp: converts every
// stored WebP file to PNG, in place, without its source (202, then poll
// Status; the job's "to" is "png").
func (h *MediaStorageHandler) ConvertWebP(w http.ResponseWriter, r *http.Request) {
	job, ok := h.start(w, r, "png")
	if !ok {
		return
	}
	h.audit.record(r, models.AuditMediaImported, models.AuditSubjectMedia, "png", map[string]any{"job": job.ID, "convert": "webp"})
	go h.run("png")
	writeJSON(w, http.StatusAccepted, h.current())
}

func (h *MediaStorageHandler) run(to string) {
	update := func(fn func(j *MediaMoveJob)) {
		h.mu.Lock()
		defer h.mu.Unlock()
		fn(h.job)
	}
	var err error
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("move aborted: %v", p)
		}
		now := time.Now().UTC()
		update(func(j *MediaMoveJob) {
			j.FinishedAt, j.Status = &now, "done"
			if err != nil {
				j.Status, j.Error = "failed", err.Error()
			}
		})
		if err != nil {
			slog.Error("media move failed", "to", to, "error", err)
		}
	}()
	if to == "png" {
		err = h.woo.ConvertStoredWebP(context.Background(), func(total int64, id uint64, converted bool, e error) {
			update(func(j *MediaMoveJob) {
				j.Total, j.Done = total, j.Done+1
				switch {
				case e != nil:
					j.Failed++
					if len(j.Errors) < maxImportErrors {
						j.Errors = append(j.Errors, woo.ImportResult{Field: fmt.Sprintf("media %d", id), Error: e.Error()})
					}
				case converted:
					j.Converted++
				default:
					j.Kept++
				}
			})
		})
		return
	}
	err = h.woo.MoveMedia(context.Background(), to, func(total int64, id uint64, e error) {
		update(func(j *MediaMoveJob) {
			j.Total, j.Done = total, j.Done+1
			if e != nil {
				j.Failed++
				if len(j.Errors) < maxImportErrors {
					j.Errors = append(j.Errors, woo.ImportResult{Field: fmt.Sprintf("media %d", id), Error: e.Error()})
				}
			}
		})
	})
}

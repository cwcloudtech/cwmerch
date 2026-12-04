package handlers

import (
	"net/http"
	"time"

	"cwmerch-api/internal/infra"
	"cwmerch-api/internal/models"
	"cwmerch-api/internal/store"
)

// jobLock takes the lock of a background job for every instance (in Redis
// when configured, else in this process): 409 while another one runs it.
func jobLock(w http.ResponseWriter, r *http.Request, svc *infra.Service, name, msg, code string) (*infra.Lease, bool) {
	if svc == nil {
		return nil, true
	}
	l, err := svc.Acquire(r.Context(), "job:"+name, time.Minute)
	if err != nil {
		writeError(w, http.StatusConflict, msg, code)
		return nil, false
	}
	return l, true
}

// InfraHandler is the administration of the infrastructure settings (S3,
// AI downloads storage, Redis): what lets several instances run side by side.
type InfraHandler struct {
	svc   *infra.Service
	audit auditor
}

func NewInfraHandler(svc *infra.Service, audit *store.AuditStore) *InfraHandler {
	return &InfraHandler{svc: svc, audit: newAuditor(audit)}
}

// Get is GET /v1/admin/infrastructure.
func (h *InfraHandler) Get(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.svc.View(r.Context()))
}

// Update is PUT /v1/admin/infrastructure.
func (h *InfraHandler) Update(w http.ResponseWriter, r *http.Request) {
	var p infra.Update
	if !decodeJSON(w, r, &p) {
		return
	}
	v, err := h.svc.Save(r.Context(), p, callerID(r))
	if err != nil {
		writeWooError(w, err)
		return
	}
	h.audit.record(r, models.AuditSettingsUpdated, models.AuditSubjectSetting, "infrastructure", map[string]any{
		"mediaStorage": p.MediaStorage, "aiDownloadStorage": p.AIDownloadStorage, "s3Bucket": p.S3.Bucket,
		"s3SecretChanged": p.S3.SecretKey != "", "redisChanged": p.Redis.URL != "", "clear": p.Clear})
	writeJSON(w, http.StatusOK, v)
}

// TestS3 is POST /v1/admin/infrastructure/test-s3.
func (h *InfraHandler) TestS3(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.TestS3(r.Context()); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// TestRedis is POST /v1/admin/infrastructure/test-redis.
func (h *InfraHandler) TestRedis(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.TestRedis(r.Context()); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

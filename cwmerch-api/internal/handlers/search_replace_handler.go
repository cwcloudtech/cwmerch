package handlers

import (
	"cwmerch-api/internal/infra"
	"errors"
	"net/http"
	"strconv"

	"cwmerch-api/internal/middleware"
	"cwmerch-api/internal/models"
	"cwmerch-api/internal/searchreplace"
	"cwmerch-api/internal/store"
)

// SearchReplaceHandler is the "Search and Replace" tool (administrators):
// replace a string in the tables cwmerch works on, dry run first.
type SearchReplaceHandler struct {
	// Infra shares locks and rate limits between instances (in the database).
	Infra *infra.Service
	svc   *searchreplace.Service
	audit auditor
}

func NewSearchReplaceHandler(svc *searchreplace.Service, audit *store.AuditStore) *SearchReplaceHandler {
	return &SearchReplaceHandler{svc: svc, audit: newAuditor(audit)}
}

// Status is GET /v1/admin/search-replace: the tables and the running/last job.
func (h *SearchReplaceHandler) Status(w http.ResponseWriter, r *http.Request) {
	tables, err := h.svc.Tables(r.Context())
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tables": tables, "job": h.svc.Current()})
}

// Job is GET /v1/admin/search-replace/job (polling).
func (h *SearchReplaceHandler) Job(w http.ResponseWriter, r *http.Request) {
	j := h.svc.Current()
	if j == nil {
		writeError(w, http.StatusNotFound, "No search and replace has been run", "errors.searchReplaceNotFound")
		return
	}
	writeJSON(w, http.StatusOK, j)
}

type searchReplacePayload struct {
	searchreplace.Options
	// Confirm must be true for a real run (not a dry run).
	Confirm bool `json:"confirm"`
}

// Start is POST /v1/admin/search-replace (202, then poll /job).
func (h *SearchReplaceHandler) Start(w http.ResponseWriter, r *http.Request) {
	var p searchReplacePayload
	if !decodeJSON(w, r, &p) {
		return
	}
	if !p.DryRun && !p.Confirm {
		writeError(w, http.StatusBadRequest, "Please confirm: the matching values will be rewritten in the database", "errors.searchReplaceConfirmRequired")
		return
	}
	uid, _ := middleware.UserIDFromContext(r.Context())
	by, _ := strconv.ParseUint(uid, 10, 64)
	lease, ok := jobLock(w, r, h.Infra, "search-replace", searchreplace.ErrRunning.Error(), "errors.searchReplaceRunning")
	if !ok {
		return
	}
	job, err := h.svc.Start(r.Context(), p.Options, by)
	if err == nil {
		lease.ReleaseWhen(func() bool { j := h.svc.Current(); return j == nil || j.Status != "running" })
	} else {
		lease.Release()
	}
	if err != nil {
		switch {
		case errors.Is(err, searchreplace.ErrRunning):
			writeError(w, http.StatusConflict, err.Error(), "errors.searchReplaceRunning")
		case errors.Is(err, searchreplace.ErrNoSearch):
			writeError(w, http.StatusBadRequest, err.Error(), "errors.searchReplaceEmpty")
		case errors.Is(err, searchreplace.ErrSame):
			writeError(w, http.StatusBadRequest, err.Error(), "errors.searchReplaceSame")
		case errors.Is(err, searchreplace.ErrNoTable):
			writeError(w, http.StatusBadRequest, err.Error(), "errors.searchReplaceNoTable")
		default:
			writeStoreError(w, err)
		}
		return
	}
	if !p.DryRun {
		h.audit.record(r, models.AuditSearchReplaced, models.AuditSubjectSetting, "database", map[string]any{
			"search": p.Search, "replace": p.Replace, "tables": p.Tables, "caseInsensitive": p.CaseInsensitive,
			"replaceGuids": p.ReplaceGUIDs, "job": job.ID})
	}
	writeJSON(w, http.StatusAccepted, job)
}

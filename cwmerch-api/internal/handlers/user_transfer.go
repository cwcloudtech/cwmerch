package handlers

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"time"

	"cwmerch-api/internal/models"
	"cwmerch-api/internal/store"
	"cwmerch-api/internal/wppass"
)

// UserExportFormat names the export's shape (for the importing instance).
const UserExportFormat = "cwmerch-user/1"

// userExport is an account with its password hash, to copy it onto another
// instance: the same password works there. Superusers only; never shown.
type userExport struct {
	Format       string            `json:"format"`
	Email        string            `json:"email"`
	Username     string            `json:"username"`
	DisplayName  string            `json:"displayName"`
	Name         string            `json:"name"`
	Surname      string            `json:"surname"`
	Role         models.GlobalRole `json:"role"`
	PasswordHash string            `json:"passwordHash"`
	// MFA is not copied: the account enrols again on the other instance.
	MFAEnabled bool `json:"mfaEnabled"`
}

// ExportUser is GET /v1/admin/users/export?email= (or ?id=): the account with
// its password hash, to import on another instance (POST /v1/admin/users/import).
func (h *AdminHandler) ExportUser(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var (
		u   models.User
		err error
	)
	switch {
	case strings.TrimSpace(q.Get("email")) != "":
		u, err = h.users.FindByEmail(r.Context(), strings.TrimSpace(q.Get("email")))
	case strings.TrimSpace(q.Get("id")) != "":
		u, err = h.users.FindByID(r.Context(), strings.TrimSpace(q.Get("id")))
	default:
		writeError(w, http.StatusBadRequest, "Give the account's email or id", CodeInvalidRequestBody)
		return
	}
	if err != nil {
		writeStoreError(w, err)
		return
	}
	h.record(r, models.AuditUserExported, models.AuditSubjectUser, u.ID, map[string]any{"email": u.Email, "role": string(u.Role)})
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, userExport{Format: UserExportFormat, Email: u.Email, Username: u.Login, DisplayName: u.DisplayName,
		Name: u.Name, Surname: u.Surname, Role: u.Role, PasswordHash: u.PasswordHash, MFAEnabled: u.MFAEnabled})
}

// importUserPayload is an export from another instance, plus Update.
type importUserPayload struct {
	userExport
	// Update: an account with this e-mail already here takes the password
	// hash and the role (otherwise it is refused).
	Update bool `json:"update"`
}

// ImportUser is POST /v1/admin/users/import: creates the exported account
// here with the same password hash (so the same password), its role
// (superuser, manager or customer) and names.
func (h *AdminHandler) ImportUser(w http.ResponseWriter, r *http.Request) {
	var p importUserPayload
	if !decodeJSON(w, r, &p) {
		return
	}
	email := strings.TrimSpace(p.Email)
	if a, err := mail.ParseAddress(email); err != nil || a.Address != email {
		writeError(w, http.StatusBadRequest, "A valid email is required", CodeInvalidRequestBody)
		return
	}
	if !wppass.IsHash(p.PasswordHash) {
		writeError(w, http.StatusBadRequest, "The password hash is not a WordPress / cwmerch one", "errors.invalidPasswordHash")
		return
	}
	role := p.Role
	if role == "" {
		role = models.GlobalRoleConfirmed
	}
	if role != models.GlobalRoleSuperuser && role != models.GlobalRoleManager && role != models.GlobalRoleConfirmed {
		writeError(w, http.StatusBadRequest, "The role must be superuser, manager or customer", CodeInvalidAdminUserEdit)
		return
	}
	u, created, err := h.users.Import(r.Context(), store.ImportedUser{Email: email, Login: p.Username, Name: p.Name, Surname: p.Surname,
		DisplayName: p.DisplayName, Role: role, PasswordHash: p.PasswordHash}, p.Update)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	h.record(r, models.AuditUserImported, models.AuditSubjectUser, u.ID, map[string]any{"email": u.Email, "role": string(u.Role), "created": created})
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, map[string]any{"user": toUserMeResponse(u), "created": created})
}

// userCopyClient pushes an export to the other instance: no proxy, no
// redirect followed (the body holds the password hash).
var userCopyClient = &http.Client{
	Timeout:   30 * time.Second,
	Transport: &http.Transport{Proxy: nil},
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

// targetImportURL is the other instance's import endpoint (https only).
func targetImportURL(api string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(api))
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return "", false
	}
	return "https://" + u.Host + "/v1/admin/users/import", true
}

// CopyUser is POST /v1/admin/users/copy {"email","targetApi","targetKey","update"}:
// exports the account here and imports it on the other instance (with the
// key of one of its administrators) server to server, so the password hash
// is never shown to anyone. The key is used for this call only.
func (h *AdminHandler) CopyUser(w http.ResponseWriter, r *http.Request) {
	var p struct {
		Email     string `json:"email"`
		TargetAPI string `json:"targetApi"`
		TargetKey string `json:"targetKey"`
		Update    bool   `json:"update"`
	}
	if !decodeJSON(w, r, &p) {
		return
	}
	target, ok := targetImportURL(p.TargetAPI)
	if !ok || strings.TrimSpace(p.TargetKey) == "" {
		writeError(w, http.StatusBadRequest, "Give the other instance's https API address and an administrator's API key", CodeInvalidRequestBody)
		return
	}
	u, err := h.users.FindByEmail(r.Context(), strings.TrimSpace(p.Email))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	body, _ := json.Marshal(importUserPayload{userExport: userExport{Format: UserExportFormat, Email: u.Email, Username: u.Login,
		DisplayName: u.DisplayName, Name: u.Name, Surname: u.Surname, Role: u.Role, PasswordHash: u.PasswordHash}, Update: p.Update})
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid target", CodeInvalidRequestBody)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Api-Key", strings.TrimSpace(p.TargetKey))
	resp, err := userCopyClient.Do(req)
	if err != nil {
		writeError(w, http.StatusFailedDependency, "The other instance could not be reached", "errors.targetUnreachable")
		return
	}
	defer resp.Body.Close()
	var out struct {
		User    json.RawMessage `json:"user"`
		Created bool            `json:"created"`
		Message string          `json:"message"`
		Code    string          `json:"i18n_code"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out)
	h.record(r, models.AuditUserExported, models.AuditSubjectUser, u.ID, map[string]any{"email": u.Email, "role": string(u.Role),
		"target": target, "status": resp.StatusCode})
	if resp.StatusCode >= 300 {
		reason := out.Message
		if reason == "" {
			reason = resp.Status
		}
		// the other instance's answer (403: not an administrator's key there;
		// 400 errors.duplicateEmail: the account exists, retry with update)
		writeJSON(w, http.StatusFailedDependency, map[string]any{"message": "The other instance refused the import: " + reason,
			"i18n_code": "errors.targetRefused", "targetStatus": resp.StatusCode, "targetCode": out.Code})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"target": target, "created": out.Created, "user": out.User})
}

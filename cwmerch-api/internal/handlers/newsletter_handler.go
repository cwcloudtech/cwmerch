package handlers

import (
	"context"
	"errors"
	"html/template"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"cwmerch-api/internal/clientip"
	"cwmerch-api/internal/models"
	"cwmerch-api/internal/newsletter"
	"cwmerch-api/internal/store"
	"cwmerch-api/internal/utils"
	"cwmerch-api/internal/woo"
)

// NewsletterHandler is the newsletter (/v1/admin/newsletter: lists,
// subscribers, campaigns, settings), its storefront form
// (/v1/shop/newsletter) and its unsubscribe page (/v1/newsletter/unsubscribe).
type NewsletterHandler struct {
	auditor
	svc *newsletter.Service
	woo *woo.Store
	// Allow counts the form's subscriptions per address for every instance
	// (infra.Service.Allow).
	Allow func(ctx context.Context, key string, max int, window time.Duration) (allowed, handled bool, retry time.Duration)
}

// NewNewsletterHandler builds the handler.
func NewNewsletterHandler(svc *newsletter.Service, w *woo.Store, audit *store.AuditStore) *NewsletterHandler {
	return &NewsletterHandler{auditor: newAuditor(audit), svc: svc, woo: w}
}

// newsletterReply writes v, or the error.
func newsletterReply(w http.ResponseWriter, status int, v any, err error) bool {
	if err != nil {
		writeWooError(w, err)
		return false
	}
	writeJSON(w, status, v)
	return true
}

// Settings is GET /v1/admin/newsletter/settings: the limits and options,
// the transport the emails go through ("" = none) and the sustained rate.
func (h *NewsletterHandler) Settings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.svc.View(r.Context()))
}

// SaveSettings is PUT /v1/admin/newsletter/settings (partial: the fields
// omitted keep their value).
func (h *NewsletterHandler) SaveSettings(w http.ResponseWriter, r *http.Request) {
	st := h.svc.Settings(r.Context())
	if !decodeJSON(w, r, &st) {
		return
	}
	v, err := h.svc.SaveSettings(r.Context(), st, callerID(r))
	if newsletterReply(w, http.StatusOK, v, err) {
		h.record(r, models.AuditNewsletterSettingsSaved, models.AuditSubjectSetting, "newsletter", map[string]any{"perMinute": v.PerMinute, "perHour": v.PerHour, "perDay": v.PerDay})
	}
}

// Lists is GET /v1/admin/newsletter/lists.
func (h *NewsletterHandler) Lists(w http.ResponseWriter, r *http.Request) {
	ls, err := h.svc.Lists(r.Context())
	newsletterReply(w, http.StatusOK, ls, err)
}

func (h *NewsletterHandler) saveList(w http.ResponseWriter, r *http.Request, id uint64) {
	var in newsletter.ListInput
	if !decodeJSON(w, r, &in) {
		return
	}
	l, err := h.svc.SaveList(r.Context(), id, in, callerID(r))
	if newsletterReply(w, utils.If(id == 0, http.StatusCreated, http.StatusOK), l, err) {
		h.record(r, models.AuditNewsletterListSaved, models.AuditSubjectMailList, sid(l.ID), map[string]any{"name": l.Name})
	}
}

func (h *NewsletterHandler) CreateList(w http.ResponseWriter, r *http.Request) { h.saveList(w, r, 0) }
func (h *NewsletterHandler) UpdateList(w http.ResponseWriter, r *http.Request) {
	h.saveList(w, r, idParam(r, "id"))
}

// DeleteList is DELETE /v1/admin/newsletter/lists/{id} (not the built-in ones).
func (h *NewsletterHandler) DeleteList(w http.ResponseWriter, r *http.Request) {
	id := idParam(r, "id")
	if err := h.svc.DeleteList(r.Context(), id); err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditNewsletterListDeleted, models.AuditSubjectMailList, sid(id), nil)
	writeJSON(w, http.StatusOK, map[string]any{"id": id})
}

// SyncCustomers is POST /v1/admin/newsletter/lists/sync-customers: the
// customers list brought up to date now (it is anyway, every hour).
func (h *NewsletterHandler) SyncCustomers(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.SyncCustomers(r.Context())
	newsletterReply(w, http.StatusOK, res, err)
}

// Audience is GET /v1/admin/newsletter/audience?lists=1,2: how many
// subscribed addresses these lists reach (each once), and about how
// many minutes sending to them takes.
func (h *NewsletterHandler) Audience(w http.ResponseWriter, r *http.Request) {
	n, err := h.svc.Audience(r.Context(), parseIDs(r.URL.Query().Get("lists")))
	newsletterReply(w, http.StatusOK, map[string]any{"recipients": n, "minutes": h.svc.Settings(r.Context()).Minutes(int(n))}, err)
}

func parseIDs(v string) []uint64 {
	out := []uint64{}
	for _, p := range strings.Split(v, ",") {
		if id := woo.ParseID(strings.TrimSpace(p)); id != 0 {
			out = append(out, id)
		}
	}
	return out
}

// Subscribers is GET /v1/admin/newsletter/subscribers?list=&status=&search=&page=&perPage=.
func (h *NewsletterHandler) Subscribers(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	res, err := h.svc.Subscribers(r.Context(), woo.ParseID(q.Get("list")), strings.TrimSpace(q.Get("status")), q.Get("search"), queryInt(r, "page", 1), queryInt(r, "perPage", 20))
	newsletterReply(w, http.StatusOK, res, err)
}

func (h *NewsletterHandler) Subscriber(w http.ResponseWriter, r *http.Request) {
	x, err := h.svc.Subscriber(r.Context(), idParam(r, "id"))
	newsletterReply(w, http.StatusOK, x, err)
}

func (h *NewsletterHandler) saveSubscriber(w http.ResponseWriter, r *http.Request, id uint64) {
	var in newsletter.SubscriberInput
	if !decodeJSON(w, r, &in) {
		return
	}
	x, err := h.svc.SaveSubscriber(r.Context(), id, in)
	if newsletterReply(w, utils.If(id == 0, http.StatusCreated, http.StatusOK), x, err) {
		h.record(r, models.AuditNewsletterSubscriberSaved, models.AuditSubjectSubscriber, sid(x.ID), map[string]any{"status": x.Status})
	}
}

func (h *NewsletterHandler) CreateSubscriber(w http.ResponseWriter, r *http.Request) {
	h.saveSubscriber(w, r, 0)
}
func (h *NewsletterHandler) UpdateSubscriber(w http.ResponseWriter, r *http.Request) {
	h.saveSubscriber(w, r, idParam(r, "id"))
}

func (h *NewsletterHandler) DeleteSubscriber(w http.ResponseWriter, r *http.Request) {
	id := idParam(r, "id")
	if err := h.svc.DeleteSubscriber(r.Context(), id); err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditNewsletterSubscriberDeleted, models.AuditSubjectSubscriber, sid(id), nil)
	writeJSON(w, http.StatusOK, map[string]any{"id": id})
}

// Import is POST /v1/admin/newsletter/subscribers/import {"list": 3,
// "text": "email[, first name[, last name]]" lines}.
func (h *NewsletterHandler) Import(w http.ResponseWriter, r *http.Request) {
	var in struct {
		List uint64 `json:"list"`
		Text string `json:"text"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	res, err := h.svc.Import(r.Context(), in.List, in.Text)
	if newsletterReply(w, http.StatusOK, res, err) {
		h.record(r, models.AuditNewsletterSubscribersImported, models.AuditSubjectMailList, sid(in.List), map[string]any{"added": res.Added, "updated": res.Updated, "existing": res.Existing})
	}
}

// ImportFile is POST /v1/admin/newsletter/subscribers/import-file: a CSV or
// XLSX file (multipart field "file") imported into the list of form field
// "list". The first row may be a header (an "email" column), so a CSV exported
// with headers re-imports cleanly.
func (h *NewsletterHandler) ImportFile(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, newsletter.MaxImportBytes+(1<<20))
	if perr := r.ParseMultipartForm(1 << 20); perr != nil {
		var big *http.MaxBytesError
		if errors.As(perr, &big) {
			writeError(w, http.StatusBadRequest, "The file is too large (8 MB at most)", "errors.importTooLarge")
			return
		}
		writeError(w, http.StatusBadRequest, "Invalid upload (multipart field \"file\")", CodeInvalidRequestBody)
		return
	}
	list := woo.ParseID(strings.TrimSpace(r.FormValue("list")))
	file, header, ferr := r.FormFile("file")
	if ferr != nil {
		writeError(w, http.StatusBadRequest, "Missing file", CodeInvalidRequestBody)
		return
	}
	defer file.Close()
	data, rerr := io.ReadAll(io.LimitReader(file, newsletter.MaxImportBytes+1))
	if rerr != nil {
		writeError(w, http.StatusBadRequest, "Could not read the file", CodeInvalidRequestBody)
		return
	}
	rows, perr := newsletter.ParseSheet(header.Filename, data)
	if perr != nil {
		writeWooError(w, perr)
		return
	}
	res, err := h.svc.ImportRows(r.Context(), list, rows)
	if newsletterReply(w, http.StatusOK, res, err) {
		h.record(r, models.AuditNewsletterSubscribersImported, models.AuditSubjectMailList, sid(list), map[string]any{"added": res.Added, "updated": res.Updated, "existing": res.Existing, "file": header.Filename})
	}
}

// Campaigns is GET /v1/admin/newsletter/campaigns?status=&search=&page=&perPage=.
func (h *NewsletterHandler) Campaigns(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	res, err := h.svc.Campaigns(r.Context(), strings.TrimSpace(q.Get("status")), q.Get("search"), queryInt(r, "page", 1), queryInt(r, "perPage", 20))
	newsletterReply(w, http.StatusOK, res, err)
}

func (h *NewsletterHandler) Campaign(w http.ResponseWriter, r *http.Request) {
	c, err := h.svc.Campaign(r.Context(), idParam(r, "id"))
	newsletterReply(w, http.StatusOK, c, err)
}

func (h *NewsletterHandler) saveCampaign(w http.ResponseWriter, r *http.Request, id uint64) {
	var in newsletter.CampaignInput
	if id != 0 {
		// partial update: the fields omitted keep their value
		cur, err := h.svc.Campaign(r.Context(), id)
		if err != nil {
			writeWooError(w, err)
			return
		}
		in = newsletter.CampaignInput{Name: cur.Name, Subject: cur.Subject, Preheader: cur.Preheader, Heading: cur.Heading, Body: cur.Body, Lists: cur.Lists}
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	c, err := h.svc.SaveCampaign(r.Context(), id, in, callerID(r))
	if newsletterReply(w, utils.If(id == 0, http.StatusCreated, http.StatusOK), c, err) {
		h.record(r, models.AuditNewsletterCampaignSaved, models.AuditSubjectCampaign, sid(c.ID), map[string]any{"subject": c.Subject})
	}
}

func (h *NewsletterHandler) CreateCampaign(w http.ResponseWriter, r *http.Request) {
	h.saveCampaign(w, r, 0)
}
func (h *NewsletterHandler) UpdateCampaign(w http.ResponseWriter, r *http.Request) {
	h.saveCampaign(w, r, idParam(r, "id"))
}

func (h *NewsletterHandler) DeleteCampaign(w http.ResponseWriter, r *http.Request) {
	id := idParam(r, "id")
	if err := h.svc.DeleteCampaign(r.Context(), id); err != nil {
		writeWooError(w, err)
		return
	}
	h.record(r, models.AuditNewsletterCampaignDeleted, models.AuditSubjectCampaign, sid(id), nil)
	writeJSON(w, http.StatusOK, map[string]any{"id": id})
}

// AttachFile is POST /v1/admin/newsletter/campaigns/{id}/attachments: a file
// sent (multipart "file"), or as JSON {"url", "filename"} (downloaded) or
// {"filename", "content"} (base64). It answers the campaign.
func (h *NewsletterHandler) AttachFile(w http.ResponseWriter, r *http.Request) {
	id := idParam(r, "id")
	var c newsletter.Campaign
	var err error
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
		r.Body = http.MaxBytesReader(w, r.Body, newsletter.MaxAttachmentBytes+(1<<20))
		if perr := r.ParseMultipartForm(1 << 20); perr != nil {
			var big *http.MaxBytesError
			if errors.As(perr, &big) {
				writeError(w, http.StatusBadRequest, "The attachment is too large", "errors.attachmentTooLarge")
				return
			}
			writeError(w, http.StatusBadRequest, "Invalid upload (multipart field \"file\")", CodeInvalidRequestBody)
			return
		}
		file, header, ferr := r.FormFile("file")
		if ferr != nil {
			writeError(w, http.StatusBadRequest, "Missing file", CodeInvalidRequestBody)
			return
		}
		defer file.Close()
		data, rerr := io.ReadAll(file)
		if rerr != nil {
			writeError(w, http.StatusBadRequest, "Invalid upload", CodeInvalidRequestBody)
			return
		}
		c, err = h.svc.Attach(r.Context(), id, header.Filename, data, callerID(r))
	} else {
		var in newsletter.AttachmentInput
		if !decodeJSON(w, r, &in) {
			return
		}
		c, err = h.svc.AttachInput(r.Context(), id, in, callerID(r))
	}
	if newsletterReply(w, http.StatusCreated, c, err) {
		h.record(r, models.AuditNewsletterCampaignSaved, models.AuditSubjectCampaign, sid(c.ID), map[string]any{"subject": c.Subject, "attached": c.Attachments[len(c.Attachments)-1].Filename})
	}
}

// Attachment is GET /v1/admin/newsletter/campaigns/{id}/attachments/{fileId}:
// the file itself.
func (h *NewsletterHandler) Attachment(w http.ResponseWriter, r *http.Request) {
	a, data, err := h.svc.AttachmentFile(r.Context(), idParam(r, "id"), idParam(r, "fileId"))
	if err != nil {
		writeWooError(w, err)
		return
	}
	w.Header().Set("Content-Type", a.ContentType)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": a.Filename}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	_, _ = w.Write(data)
}

// DetachFile is DELETE /v1/admin/newsletter/campaigns/{id}/attachments/{fileId}.
func (h *NewsletterHandler) DetachFile(w http.ResponseWriter, r *http.Request) {
	c, err := h.svc.Detach(r.Context(), idParam(r, "id"), idParam(r, "fileId"))
	if newsletterReply(w, http.StatusOK, c, err) {
		h.record(r, models.AuditNewsletterCampaignSaved, models.AuditSubjectCampaign, sid(c.ID), map[string]any{"subject": c.Subject, "detached": idParam(r, "fileId")})
	}
}

// campaignAct runs an action on the campaign of the path and audits it.
func (h *NewsletterHandler) campaignAct(w http.ResponseWriter, r *http.Request, action string, fn func(ctx context.Context, id uint64) (newsletter.Campaign, error)) {
	c, err := fn(r.Context(), idParam(r, "id"))
	if newsletterReply(w, http.StatusOK, c, err) {
		h.record(r, models.AuditNewsletterCampaignStatus, models.AuditSubjectCampaign, sid(c.ID), map[string]any{"action": action, "status": c.Status, "subject": c.Subject})
	}
}

// SendCampaign is POST /v1/admin/newsletter/campaigns/{id}/send
// {"at": "2026-12-24T08:00:00Z"} ("at" omitted = now): the job then sends it,
// spaced out.
func (h *NewsletterHandler) SendCampaign(w http.ResponseWriter, r *http.Request) {
	var in struct {
		At *time.Time `json:"at"`
	}
	if r.ContentLength != 0 && !decodeJSON(w, r, &in) {
		return
	}
	h.campaignAct(w, r, "send", func(ctx context.Context, id uint64) (newsletter.Campaign, error) {
		return h.svc.Schedule(ctx, id, in.At, callerID(r))
	})
}

func (h *NewsletterHandler) UnscheduleCampaign(w http.ResponseWriter, r *http.Request) {
	h.campaignAct(w, r, "unschedule", h.svc.Unschedule)
}
func (h *NewsletterHandler) PauseCampaign(w http.ResponseWriter, r *http.Request) {
	h.campaignAct(w, r, "pause", h.svc.Pause)
}
func (h *NewsletterHandler) ResumeCampaign(w http.ResponseWriter, r *http.Request) {
	h.campaignAct(w, r, "resume", h.svc.Resume)
}
func (h *NewsletterHandler) CancelCampaign(w http.ResponseWriter, r *http.Request) {
	h.campaignAct(w, r, "cancel", h.svc.Cancel)
}
func (h *NewsletterHandler) RetryCampaign(w http.ResponseWriter, r *http.Request) {
	h.campaignAct(w, r, "retry", h.svc.RetryFailed)
}

// DuplicateCampaign is POST /v1/admin/newsletter/campaigns/{id}/duplicate:
// a new draft with the same content.
func (h *NewsletterHandler) DuplicateCampaign(w http.ResponseWriter, r *http.Request) {
	c, err := h.svc.DuplicateCampaign(r.Context(), idParam(r, "id"), callerID(r))
	if newsletterReply(w, http.StatusCreated, c, err) {
		h.record(r, models.AuditNewsletterCampaignSaved, models.AuditSubjectCampaign, sid(c.ID), map[string]any{"subject": c.Subject})
	}
}

// TestCampaign is POST /v1/admin/newsletter/campaigns/{id}/test {"email":
// "me@shop.com"}: the email, as a recipient would get it, sent now.
func (h *NewsletterHandler) TestCampaign(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email string `json:"email"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	c, err := h.svc.Campaign(r.Context(), idParam(r, "id"))
	if err != nil {
		writeWooError(w, err)
		return
	}
	transport, err := h.svc.SendTest(r.Context(), c, in.Email)
	newsletterReply(w, http.StatusOK, map[string]any{"sent": true, "transport": transport, "to": in.Email}, err)
}

// PreviewCampaign is GET /v1/admin/newsletter/campaigns/{id}/preview: the
// email's HTML and subject, for a sample recipient.
func (h *NewsletterHandler) PreviewCampaign(w http.ResponseWriter, r *http.Request) {
	c, err := h.svc.Campaign(r.Context(), idParam(r, "id"))
	if err != nil {
		writeWooError(w, err)
		return
	}
	subject, html := h.svc.Render(r.Context(), c, newsletter.Subscriber{Email: "client@example.com", FirstName: "Amira", LastName: "B."}, h.svc.Settings(r.Context()))
	writeJSON(w, http.StatusOK, map[string]any{"subject": subject, "html": html, "attachments": c.Attachments})
}

// Recipients is GET /v1/admin/newsletter/campaigns/{id}/recipients?status=&page=&perPage=.
func (h *NewsletterHandler) Recipients(w http.ResponseWriter, r *http.Request) {
	id := idParam(r, "id")
	if _, err := h.svc.Campaign(r.Context(), id); err != nil {
		writeWooError(w, err)
		return
	}
	res, err := h.svc.Recipients(r.Context(), id, strings.TrimSpace(r.URL.Query().Get("status")), queryInt(r, "page", 1), queryInt(r, "perPage", 20))
	newsletterReply(w, http.StatusOK, res, err)
}

// ShopForm is GET /v1/shop/newsletter: whether the storefront shows the form.
func (h *NewsletterHandler) ShopForm(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"enabled": h.svc.Settings(r.Context()).FormEnabled})
}

// Subscribe is POST /v1/shop/newsletter/subscribe {"email", "firstName"}:
// the storefront form (10 per hour per address). It always answers the
// same, whether the address was known or not.
func (h *NewsletterHandler) Subscribe(w http.ResponseWriter, r *http.Request) {
	if !h.svc.Settings(r.Context()).FormEnabled {
		writeError(w, http.StatusNotFound, "The subscription form is disabled", CodeNotFound)
		return
	}
	var in struct {
		Email     string `json:"email"`
		FirstName string `json:"firstName"`
		// Website is a honeypot (hidden field): bots fill it.
		Website string `json:"website"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	ip := clientip.From(r.Context())
	if h.Allow != nil {
		if ok, handled, _ := h.Allow(r.Context(), "newsletter:"+ip, 10, time.Hour); handled && !ok {
			writeError(w, http.StatusTooManyRequests, "Too many subscriptions, try again later", "errors.tooManyRequests")
			return
		}
	}
	if strings.TrimSpace(in.Website) != "" {
		writeJSON(w, http.StatusOK, map[string]any{"subscribed": true})
		return
	}
	if err := h.svc.Subscribe(r.Context(), in.Email, in.FirstName, ip); err != nil {
		writeWooError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"subscribed": true})
}

var unsubscribePage = template.Must(template.New("unsubscribe").Parse(`<!DOCTYPE html>
<html lang="{{.Lang}}" dir="{{.Dir}}"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex, nofollow"><title>{{.Title}}</title>
<style>body{font-family:system-ui,-apple-system,"Segoe UI",Roboto,Arial,sans-serif;background:#f5f6f8;color:#1f2937;margin:0;display:grid;place-items:center;min-height:100vh}
main{background:#fff;max-width:460px;margin:24px;padding:36px 32px;border-radius:12px;box-shadow:0 2px 14px rgba(0,0,0,.08);text-align:center}
h1{font-size:1.35rem;margin:0 0 12px}p{line-height:1.55;color:#4b5563}button{margin-top:12px;border:0;border-radius:8px;padding:12px 22px;font-size:1rem;font-weight:600;background:#1f2937;color:#fff;cursor:pointer}a{color:#1f2937}</style></head>
<body><main><h1>{{.Title}}</h1><p>{{.Text}}</p>{{if .Token}}<form method="post"><input type="hidden" name="t" value="{{.Token}}"><button type="submit">{{.Button}}</button></form>{{end}}
{{if .ShopURL}}<p><a href="{{.ShopURL}}">{{.Shop}}</a></p>{{end}}</main></body></html>`))

var unsubscribeTexts = map[string]map[string]string{
	"en": {"title": "Newsletter unsubscription", "ask": "Do you want to stop receiving our emails at %s?", "button": "Unsubscribe",
		"done": "%s is unsubscribed: you won't receive our newsletter any more.", "invalid": "This unsubscribe link is invalid or no longer exists."},
	"fr": {"title": "Désinscription de la newsletter", "ask": "Souhaitez-vous ne plus recevoir nos emails à l'adresse %s ?", "button": "Me désinscrire",
		"done": "%s est désinscrite : vous ne recevrez plus notre newsletter.", "invalid": "Ce lien de désinscription est invalide ou n'existe plus."},
	"ar": {"title": "إلغاء الاشتراك في النشرة البريدية", "ask": "هل تريد التوقف عن تلقي رسائلنا على العنوان %s؟", "button": "إلغاء الاشتراك",
		"done": "تم إلغاء اشتراك %s: لن تتلقى نشرتنا البريدية بعد الآن.", "invalid": "رابط إلغاء الاشتراك غير صالح أو لم يعد موجودًا."},
}

// Unsubscribe is GET (a confirmation page: mail scanners open every link)
// and POST /v1/newsletter/unsubscribe?t=<token>: the link of every email.
func (h *NewsletterHandler) Unsubscribe(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	lang := h.woo.Lang(ctx)
	tx, ok := unsubscribeTexts[lang]
	if !ok {
		lang, tx = "en", unsubscribeTexts["en"]
	}
	data := map[string]any{"Lang": lang, "Dir": utils.If(lang == "ar", "rtl", "ltr"), "Title": tx["title"], "Button": tx["button"],
		"Shop": h.woo.Option(ctx, "blogname"), "ShopURL": h.svc.UIBaseURL, "Token": "", "Text": tx["invalid"]}
	token := strings.TrimSpace(r.URL.Query().Get("t"))
	if r.Method == http.MethodPost {
		_ = r.ParseForm()
		if t := strings.TrimSpace(r.PostFormValue("t")); t != "" {
			token = t
		}
	}
	status := http.StatusOK
	x, err := h.svc.ByToken(ctx, token)
	switch {
	case err != nil:
		status = http.StatusNotFound
	case r.Method == http.MethodPost:
		if x, err = h.svc.Unsubscribe(ctx, token); err != nil {
			writeWooError(w, err)
			return
		}
		data["Text"] = strings.Replace(tx["done"], "%s", x.Email, 1)
	case x.Status != newsletter.StatusSubscribed:
		data["Text"] = strings.Replace(tx["done"], "%s", x.Email, 1)
	default:
		data["Text"], data["Token"] = strings.Replace(tx["ask"], "%s", x.Email, 1), token
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.WriteHeader(status)
	_ = unsubscribePage.Execute(w, data)
}

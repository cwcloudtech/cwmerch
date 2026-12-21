package handlers

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"cwmerch-api/internal/ai"
)

// toolNewsletterName drives the newsletter (lists, subscribers, campaigns)
// by name rather than by path: the assistant's, and the MCP clients' (an
// external agent that manages the shop's newsletter).
const toolNewsletterName = "cwmerch_newsletter"

// newsletterReads are the actions that change nothing (no confirmation).
var newsletterReads = map[string]bool{"overview": true, "settings": true, "lists": true, "audience": true, "subscribers": true,
	"campaigns": true, "campaign": true, "preview": true, "recipients": true}

func newsletterTool() ai.Tool {
	str := func(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
	ids := func(desc string) map[string]any {
		return map[string]any{"type": "array", "items": map[string]any{"type": "integer"}, "description": desc}
	}
	return ai.Tool{
		Name: toolNewsletterName,
		Description: "Shop managers. Run the shop's newsletter (email campaigns): mailing lists, subscribers, campaigns. A campaign is " +
			"never sent at once: once started, a background job sends it through the shop's own email transport, spaced out within " +
			"the settings' limits (per minute / hour / day) so the mailboxes don't take it for spam; a failed email is tried 3 times. " +
			"The 'customers' list is filled automatically with the shop's customers (accounts and guest orders). " +
			"Start with action 'overview' (settings, email transport, lists with their subscribed counts, latest campaigns). Typical " +
			"flow: write the campaign with the user (subject, preheader, HTML body), create it as a draft ('create_campaign'), show its " +
			"'preview', 'test' it to the user's own address, tell the 'audience' and the estimated duration, then 'send' (now, or at a " +
			"date). Reading needs nothing; every other action needs the user's explicit agreement on the exact change, then " +
			"confirmed=true. An unsubscribed address is never subscribed again by you: only its owner can.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"action": map[string]any{"type": "string", "enum": []string{"overview", "settings", "update_settings", "lists", "audience", "create_list",
					"update_list", "delete_list", "sync_customers", "subscribers", "add_subscriber", "import_subscribers", "update_subscriber",
					"delete_subscriber", "campaigns", "campaign", "create_campaign", "update_campaign", "delete_campaign", "duplicate_campaign",
					"add_attachment", "remove_attachment", "preview", "test", "send", "unschedule", "pause", "resume", "cancel", "retry_failed", "recipients"},
					"description": "What to do."},
				"id": map[string]any{"type": "integer", "description": "The campaign's id (campaign, update_campaign, preview, test, send, pause, resume, cancel, " +
					"retry_failed, recipients, duplicate_campaign, delete_campaign, unschedule, add_attachment, remove_attachment), the list's (update_list, delete_list) or the subscriber's (update_subscriber, delete_subscriber)."},
				"name":      str("A campaign's or a list's internal name."),
				"subject":   str("The email's subject. {first_name}, {last_name}, {site_title} are filled per recipient."),
				"preheader": str("The line shown after the subject in the inbox (about 40 to 100 characters)."),
				"heading":   str("The title in the email's header (empty: the subject)."),
				"body": str("The email's HTML content (no <html>/<body>: the shop's email layout, a footer and the unsubscribe link are added). " +
					"Simple tags: p, h2, h3, a, img (absolute https src, or /v1/files/... from the media library), ul, li, strong, table; inline " +
					"styles only. Tags {first_name}, {last_name}, {email}, {site_title}, {site_url} are filled per recipient."),
				"lists":     ids("The lists' ids (a campaign's recipients, or a subscriber's lists)."),
				"list":      map[string]any{"type": "integer", "description": "One list's id (subscribers filter, import_subscribers)."},
				"at":        str("When to send, ISO 8601 with its offset (e.g. 2026-12-24T09:00:00+01:00); omit to start now."),
				"email":     str("An address (test, add_subscriber, update_subscriber)."),
				"firstName": str("A subscriber's first name."),
				"lastName":  str("A subscriber's last name."),
				"status":    str("Filter: subscribers (subscribed, unsubscribed, bounced), campaigns (draft, scheduled, sending, paused, sent, cancelled), recipients (pending, sent, failed, skipped)."),
				"text":      str("import_subscribers: one address per line, 'email' or 'email, first name, last name'."),
				"url":       str("add_attachment: the file's address: one of the shop's files (/v1/files/...) or a public https address."),
				"filename": str("add_attachment: the name the recipients see, with its extension (pdf, docx, xlsx, pptx, odt, ods, csv, txt, jpg, png, gif, ics, zip, mp3, mp4); " +
					"optional with url."),
				"content":      str("add_attachment without url: a small file's content in base64 (e.g. a .csv or .ics you wrote)."),
				"attachmentId": map[string]any{"type": "integer", "description": "remove_attachment: the file's id (the campaign's attachments)."},
				"search":       str("Search in the names, subjects or addresses."),
				"page":         map[string]any{"type": "integer", "description": "Page of a list (20 per page)."},
				"settings": map[string]any{"type": "object", "description": "update_settings: only the fields to change among perMinute, perHour, perDay (send limits), " +
					"fromEmail, replyTo, footer, bannerColor (#rrggbb, empty: the shop's main colour), syncCustomers, formEnabled (the storefront footer's subscription form)."},
				"confirmed": map[string]any{"type": "boolean", "description": "true only when the user explicitly approved this exact action in the conversation."},
			},
			"required": []string{"action"},
		},
	}
}

type newsletterArgs struct {
	Action    string          `json:"action"`
	ID        uint64          `json:"id"`
	Name      *string         `json:"name"`
	Subject   *string         `json:"subject"`
	Preheader *string         `json:"preheader"`
	Heading   *string         `json:"heading"`
	Body      *string         `json:"body"`
	Lists     *[]uint64       `json:"lists"`
	List      uint64          `json:"list"`
	At        string          `json:"at"`
	Email     *string         `json:"email"`
	FirstName *string         `json:"firstName"`
	LastName  *string         `json:"lastName"`
	Status    string          `json:"status"`
	Text      string          `json:"text"`
	Search    string          `json:"search"`
	URL       string          `json:"url"`
	Filename  string          `json:"filename"`
	Content   string          `json:"content"`
	FileID    uint64          `json:"attachmentId"`
	Page      int             `json:"page"`
	Settings  json.RawMessage `json:"settings"`
	Confirmed bool            `json:"confirmed"`
}

const newsletterBase = "/v1/admin/newsletter"

func (h *AIHandler) toolNewsletter(r *http.Request, toolKey string, raw json.RawMessage) string {
	var a newsletterArgs
	if err := json.Unmarshal(raw, &a); err != nil {
		return aiToolErrorJSON("invalid arguments: " + err.Error())
	}
	action := strings.TrimSpace(a.Action)
	if action != "" && !newsletterReads[action] && !a.Confirmed {
		return aiToolJSON(map[string]any{"error": "refused: describe the exact action to the user (for a send: the campaign's subject, " +
			"the lists, the number of recipients, when, and the estimated duration), ask for their explicit agreement, and only then call " +
			"again with confirmed=true"})
	}
	call := func(method, path string, body any) string {
		var b json.RawMessage
		if body != nil {
			b, _ = json.Marshal(body)
		}
		return h.toolCwclockAPI(r, toolKey, method, newsletterBase+path, b)
	}
	needID := func() string {
		if a.ID == 0 {
			return aiToolErrorJSON("id is required for " + action)
		}
		return ""
	}
	id := strconv.FormatUint(a.ID, 10)
	q := url.Values{}
	if a.Status != "" {
		q.Set("status", a.Status)
	}
	if a.Search != "" {
		q.Set("search", a.Search)
	}
	if a.Page > 1 {
		q.Set("page", strconv.Itoa(a.Page))
	}
	query := func() string {
		if len(q) == 0 {
			return ""
		}
		return "?" + q.Encode()
	}
	campaign := map[string]any{}
	for k, v := range map[string]*string{"name": a.Name, "subject": a.Subject, "preheader": a.Preheader, "heading": a.Heading, "body": a.Body} {
		if v != nil {
			campaign[k] = *v
		}
	}
	if a.Lists != nil {
		campaign["lists"] = *a.Lists
	}
	subscriber := map[string]any{}
	for k, v := range map[string]*string{"email": a.Email, "firstName": a.FirstName, "lastName": a.LastName} {
		if v != nil {
			subscriber[k] = *v
		}
	}
	if a.Lists != nil {
		subscriber["lists"] = *a.Lists
	}
	switch action {
	case "overview":
		out := map[string]any{}
		for k, p := range map[string]string{"settings": "/settings", "lists": "/lists", "campaigns": "/campaigns?perPage=10"} {
			var v struct {
				Status int    `json:"status"`
				Body   string `json:"body"`
				Error  string `json:"error"`
			}
			res := call(http.MethodGet, p, nil)
			if json.Unmarshal([]byte(res), &v) != nil || v.Error != "" || v.Status >= 400 {
				return res
			}
			if json.Valid([]byte(v.Body)) {
				out[k] = json.RawMessage(v.Body)
			} else {
				out[k] = v.Body
			}
		}
		return aiToolJSON(out)
	case "settings":
		return call(http.MethodGet, "/settings", nil)
	case "update_settings":
		if len(a.Settings) == 0 {
			return aiToolErrorJSON("settings is required")
		}
		return call(http.MethodPut, "/settings", a.Settings)
	case "lists":
		return call(http.MethodGet, "/lists", nil)
	case "audience":
		if a.Lists == nil {
			return aiToolErrorJSON("lists is required")
		}
		parts := []string{}
		for _, l := range *a.Lists {
			parts = append(parts, strconv.FormatUint(l, 10))
		}
		return call(http.MethodGet, "/audience?lists="+strings.Join(parts, ","), nil)
	case "create_list", "update_list":
		body := map[string]any{"name": strPtr(a.Name)}
		if action == "create_list" {
			return call(http.MethodPost, "/lists", body)
		}
		if e := needID(); e != "" {
			return e
		}
		return call(http.MethodPut, "/lists/"+id, body)
	case "delete_list":
		if e := needID(); e != "" {
			return e
		}
		return call(http.MethodDelete, "/lists/"+id, nil)
	case "sync_customers":
		return call(http.MethodPost, "/lists/sync-customers", nil)
	case "subscribers":
		if a.List != 0 {
			q.Set("list", strconv.FormatUint(a.List, 10))
		}
		return call(http.MethodGet, "/subscribers"+query(), nil)
	case "add_subscriber":
		return call(http.MethodPost, "/subscribers", subscriber)
	case "update_subscriber":
		if e := needID(); e != "" {
			return e
		}
		if a.Status == "subscribed" {
			return aiToolErrorJSON("only the address' owner can subscribe again (the storefront's form)")
		}
		if a.Status != "" {
			subscriber["status"] = a.Status
		}
		if a.Email == nil {
			return aiToolErrorJSON("email is required (the subscriber's current or new address)")
		}
		return call(http.MethodPut, "/subscribers/"+id, subscriber)
	case "delete_subscriber":
		if e := needID(); e != "" {
			return e
		}
		return call(http.MethodDelete, "/subscribers/"+id, nil)
	case "import_subscribers":
		return call(http.MethodPost, "/subscribers/import", map[string]any{"list": a.List, "text": a.Text})
	case "campaigns":
		return call(http.MethodGet, "/campaigns"+query(), nil)
	case "create_campaign":
		return call(http.MethodPost, "/campaigns", campaign)
	}
	// the other actions are about one campaign
	if e := needID(); e != "" {
		if action == "" {
			return aiToolErrorJSON("action is required")
		}
		return e
	}
	path := "/campaigns/" + id
	switch action {
	case "campaign":
		return call(http.MethodGet, path, nil)
	case "update_campaign":
		return call(http.MethodPut, path, campaign)
	case "delete_campaign":
		return call(http.MethodDelete, path, nil)
	case "duplicate_campaign":
		return call(http.MethodPost, path+"/duplicate", nil)
	case "add_attachment":
		if a.URL == "" && a.Content == "" {
			return aiToolErrorJSON("url, or filename and content, is required")
		}
		return call(http.MethodPost, path+"/attachments", map[string]any{"url": a.URL, "filename": a.Filename, "content": a.Content})
	case "remove_attachment":
		if a.FileID == 0 {
			return aiToolErrorJSON("attachmentId is required")
		}
		return call(http.MethodDelete, path+"/attachments/"+strconv.FormatUint(a.FileID, 10), nil)
	case "preview":
		return call(http.MethodGet, path+"/preview", nil)
	case "recipients":
		return call(http.MethodGet, path+"/recipients"+query(), nil)
	case "test":
		return call(http.MethodPost, path+"/test", map[string]any{"email": strPtr(a.Email)})
	case "send":
		body := map[string]any{}
		if at := strings.TrimSpace(a.At); at != "" {
			body["at"] = at
		}
		return call(http.MethodPost, path+"/send", body)
	case "unschedule", "pause", "resume", "cancel":
		return call(http.MethodPost, path+"/"+action, nil)
	case "retry_failed":
		return call(http.MethodPost, path+"/retry", nil)
	}
	return aiToolErrorJSON("unknown action: " + action)
}

func strPtr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

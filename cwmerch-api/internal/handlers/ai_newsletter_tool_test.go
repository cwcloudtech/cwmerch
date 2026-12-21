package handlers

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

// Every action but the reads needs the user's agreement; a subscriber
// can't be subscribed again by an agent.
func TestNewsletterToolConfirmation(t *testing.T) {
	h := &AIHandler{}
	r := httptest.NewRequest("POST", "/", nil)
	for _, action := range []string{"send", "create_campaign", "test", "cancel", "import_subscribers", "add_attachment", "remove_attachment", "update_settings", "delete_list", "sync_customers"} {
		out := h.toolNewsletter(r, "", json.RawMessage(`{"action":"`+action+`","id":1}`))
		if !strings.Contains(out, "confirmed=true") {
			t.Errorf("%s ran without a confirmation: %s", action, out)
		}
	}
	out := h.toolNewsletter(r, "", json.RawMessage(`{"action":"update_subscriber","id":1,"email":"a@b.co","status":"subscribed","confirmed":true}`))
	if !strings.Contains(out, "only the address' owner") {
		t.Errorf("an agent subscribed an address again: %s", out)
	}
	for _, action := range newsletterTool().Parameters["properties"].(map[string]any)["action"].(map[string]any)["enum"].([]string) {
		out := h.toolNewsletter(r, "", json.RawMessage(`{"action":"`+action+`","id":1,"lists":[1],"email":"a@b.co","settings":{"perHour":5},"confirmed":true}`))
		if strings.Contains(out, "unknown action") {
			t.Errorf("%s is not implemented", action)
		}
	}
}

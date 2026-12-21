package email

import (
	"context"
	"net/http"
	"testing"
)

// CWCloud's schema names: attachments {mime_type, file_name, b64}, replyto.
func TestBulkCWCloudPayload(t *testing.T) {
	var got captured
	srv := fakeAPI(t, http.StatusOK, "X-Auth-Token", &got)
	s := NewSender(srv.URL, "cw-key", "noreply@example.test", "")
	if err := s.SendBulk(context.Background(), "shop@example.test", "client@example.test", "contact@example.test", "Promo", "<p>x</p>",
		[]Attachment{{MimeType: "application/pdf", FileName: "catalogue.pdf", B64: "JVBERg=="}}); err != nil {
		t.Fatal(err)
	}
	if js(got.body["attachments"]) != `[{"b64":"JVBERg==","file_name":"catalogue.pdf","mime_type":"application/pdf"}]` || got.body["replyto"] != "contact@example.test" {
		t.Fatalf("%v", got.body)
	}
}

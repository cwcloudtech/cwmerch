package wooemail

import (
	"context"
	"testing"

	"cwmerch-api/internal/woo"
)

func TestDocumentLabelAndURL(t *testing.T) {
	if got := documentLabel("fr", true); got != "Voir / télécharger mon bon de commande (PDF)" {
		t.Fatalf("got %q", got)
	}
	if got := documentLabel("de", false); got != "View / download my invoice (PDF)" {
		t.Fatalf("got %q", got)
	}
	m := &Mailer{DocumentURL: func(context.Context, woo.Order) string { return "https://api.test/doc" }}
	cases := map[string]struct {
		def  woo.EmailDef
		want string
	}{
		"customer processing": {woo.EmailDef{ID: "customer_processing_order", Customer: true}, "https://api.test/doc"},
		"customer refunded":   {woo.EmailDef{ID: "customer_refunded_order", Customer: true}, ""},
		"customer note":       {woo.EmailDef{ID: "customer_note", Customer: true}, ""},
		"admin new order":     {woo.EmailDef{ID: "new_order"}, ""},
	}
	for name, c := range cases {
		if got := m.documentURL(context.Background(), c.def, woo.Order{}); got != c.want {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
}

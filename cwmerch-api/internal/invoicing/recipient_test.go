package invoicing

import (
	"strings"
	"testing"

	"cwmerch-api/internal/woo"
)

func TestRecipientVariable(t *testing.T) {
	tpl, err := parseTemplate("{{.Recipient.Name}}|{{range .Recipient.AddressLines}}{{.}};{{end}}|{{.Recipient.Phone}}")
	if err != nil {
		t.Fatal(err)
	}
	m := Model{Recipient: Buyer{Name: "Leila B", AddressLines: addressLines(woo.Address{Address1: "1 rue des Roses", Postcode: "2080", City: "Ariana"}), Phone: "+216 22 123 456"}}
	var b strings.Builder
	if err := tpl.Execute(&b, m); err != nil {
		t.Fatal(err)
	}
	if got := b.String(); got != "Leila B|1 rue des Roses;2080 Ariana;|+216 22 123 456" {
		t.Fatalf("got %q", got)
	}
}

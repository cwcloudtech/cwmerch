package wooemail

import (
	"strings"
	"testing"

	"cwmerch-api/internal/woo"
)

func TestPriceOnRequestNotice(t *testing.T) {
	fr := func(en, fr, ar string) string { return fr }
	o := woo.Order{PriceOnRequest: true, Billing: woo.Address{Phone: "+216 22 000 000"}, LineItems: []woo.LineItem{
		{ProductID: 7, Name: "Mignardise pistache", NoPrice: true},
		{ProductID: 7, Name: "Mignardise pistache", NoPrice: true},
		{ProductID: 8, Name: "Baklawa"},
	}}
	admin := priceOnRequestNotice(o, false, "https://rosa.tn", fr)
	for _, want := range []string{"Produits sans prix", "+216 22 000 000", `href="https://rosa.tn/admin/products/7"`, "fixer le prix"} {
		if !strings.Contains(admin, want) {
			t.Fatalf("admin notice misses %q: %s", want, admin)
		}
	}
	if strings.Count(admin, "<li>") != 1 || strings.Contains(admin, "Baklawa") {
		t.Fatalf("one line per unpriced product: %s", admin)
	}
	customer := priceOnRequestNotice(o, true, "https://rosa.tn", fr)
	if !strings.Contains(customer, "confirmé par téléphone") || strings.Contains(customer, "/admin/") {
		t.Fatalf("customer notice: %s", customer)
	}
}

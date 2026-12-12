package woo

import "testing"

func TestVariationSummaryNoPrice(t *testing.T) {
	p := Product{}
	applyVariationSummary(&p, []Variation{{Status: "publish", NoPrice: true}, {Status: "publish", Price: 12}, {Status: "publish", Price: 9}})
	if p.NoPrice || p.PriceMin != 9 || p.PriceMax != 12 {
		t.Fatalf("priced range ignores unpriced variations: %+v", p)
	}
	p = Product{Price: 5}
	applyVariationSummary(&p, []Variation{{Status: "publish", NoPrice: true}, {Status: "private", Price: 3}})
	if !p.NoPrice || p.Price != 0 {
		t.Fatalf("all published unpriced: %+v", p)
	}
}

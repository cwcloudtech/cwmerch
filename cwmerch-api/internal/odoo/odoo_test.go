package odoo

import (
	"strings"
	"testing"
)

func TestQwebHTML(t *testing.T) {
	arch := `<t t-name="website.x"><t t-call="website.layout"><div id="wrap" class="oe_structure"><section class="s_text" data-oe-model="ir.ui.view" t-att-x="1">` +
		`<h2>Livraison</h2><t t-if="x"><p onclick="x()">Livré en 48h <img src="/web/image/1"/></p></t><script>alert(1)</script></section></div></t></t>`
	got := qwebHTML(arch)
	want := `<section class="s_text"><h2>Livraison</h2><p>Livré en 48h <img src="/web/image/1"/></p></section>`
	if got != want {
		t.Fatalf("qwebHTML:\n got %s\nwant %s", got, want)
	}
	if cleanHTML("<p><br></p>") != "" {
		t.Fatal("an empty Odoo HTML field is empty")
	}
	r := &Reader{conn: Conn{ImagesURL: "https://shop.example"}}
	if h := r.absolute(`<img src="/web/image/1"> <a href="#top">x</a> <a href="https://a.b/c">y</a>`); h != `<img src="https://shop.example/web/image/1"> <a href="#top">x</a> <a href="https://a.b/c">y</a>` {
		t.Fatal("absolute:", h)
	}
}

func TestProduct(t *testing.T) {
	c := &catalog{
		taxes:  map[int64]taxRow{1: {ID: 1, Name: "TVA 19%", Amount: 19, Percent: true, Included: true}},
		attrs:  map[int64]attrRow{10: {ID: 10, Name: "Couleur"}, 11: {ID: 11, Name: "Matière"}, 12: {ID: 12, Name: "Gravure", NoVariant: true}},
		values: map[int64]valueRow{100: {ID: 100, Attr: 10, Name: "Blanc", Seq: 2}, 101: {ID: 101, Attr: 10, Name: "Noir", Seq: 1}, 110: {ID: 110, Attr: 11, Name: "Chêne"}, 120: {ID: 120, Attr: 12, Name: "Oui"}},
		ptavs:  map[int64]ptavRow{1000: {ID: 1000, Attr: 10, Value: 100}, 1001: {ID: 1001, Attr: 10, Value: 101, Extra: 11.9}, 1100: {ID: 1100, Attr: 11, Value: 110}},
		lines: map[int64][]lineRow{5: {{ID: 1, Tmpl: 5, Attr: 10, Values: []int64{100, 101}}, {ID: 2, Tmpl: 5, Attr: 11, Values: []int64{110}, Seq: 1},
			{ID: 3, Tmpl: 5, Attr: 12, Values: []int64{120}, Seq: 2}}},
		variants:  map[int64][]variantRow{5: {{ID: 50, Tmpl: 5, Code: "B-W", PTAVs: []int64{1000, 1100}, Weight: 2}, {ID: 51, Tmpl: 5, Code: "B-W", PTAVs: []int64{1001, 1100}, Weight: 2}}},
		qty:       map[int64]float64{50: 3.7},
		tmplImage: map[int64]bool{5: true},
	}
	r := &Reader{conn: Conn{Database: "shop", ImagesURL: "https://shop.example"}, m: meta{website: true}}
	tm := tmplRow{ID: 5, Name: "Bureau", Price: 119, Compare: 238, Published: true, SaleOK: true, Storable: true, Taxes: []int64{1}, Short: "Ligne 1\nLigne <2>"}
	p := r.product(tm, c, map[int64]string{}, map[string]bool{})
	if p.SourceID != "odoo:shop#5" || p.Handle != "bureau" || p.Status != "active" || p.ShortHTML != "Ligne 1<br>\nLigne &lt;2&gt;" {
		t.Fatalf("product: %+v", p)
	}
	if len(p.Options) != 1 || p.Options[0] != "Couleur" || len(p.Features) != 2 || p.Features[0].Name != "Matière" || p.Features[1].Name != "Gravure" {
		t.Fatalf("options %v features %v", p.Options, p.Features)
	}
	// 119 tax included at 19% → 100 without tax; the extra 11.9 → 10
	v0, v1 := p.Variants[0], p.Variants[1]
	if v0.Price != "100.00" || v0.CompareAt != "200.00" || v1.Price != "110.00" || v0.Options[0] != "Blanc" || v1.Options[0] != "Noir" {
		t.Fatalf("variants %+v %+v", v0, v1)
	}
	if v0.SKU != "" || *v0.Qty != 3 || v0.Grams != 2000 || !v0.Taxable || !v0.Tracked {
		t.Fatalf("variant %+v (a SKU used twice is dropped)", v0)
	}
	r.IncludeTax = true
	if p := r.product(tm, c, map[int64]string{}, map[string]bool{}); p.Variants[0].Price != "119.00" {
		t.Fatal("with tax:", p.Variants[0].Price)
	}
	if len(p.Images) != 1 || !strings.HasPrefix(p.Images[0].Src, "https://shop.example/web/image/product.template/5/image_1920/") {
		t.Fatal("images", p.Images)
	}
}

func TestOrderStatusAndNames(t *testing.T) {
	for _, c := range []struct {
		o    orderRow
		want string
	}{{orderRow{State: "cancel"}, "cancelled"}, {orderRow{State: "sale", InvoiceStatus: "invoiced"}, "completed"}, {orderRow{State: "sale", InvoiceStatus: "to invoice"}, "processing"}} {
		if got := wooStatus(c.o); got != c.want {
			t.Fatalf("%+v: %s", c.o, got)
		}
	}
	if f, l := splitName("Lina Ben Salah"); f != "Lina" || l != "Ben Salah" {
		t.Fatal(f, l)
	}
	if m := codePrefixRe.FindStringSubmatch("[FURN_8888] Office Lamp"); m == nil || m[1] != "Office Lamp" {
		t.Fatal(m)
	}
}

func TestConnClean(t *testing.T) {
	c := Conn{Mode: "api", URL: "https://my.odoo.com/", Login: "a@b.c", Host: "x"}
	if err := c.Clean(); err != nil || c.URL != "https://my.odoo.com" || c.ImagesURL != c.URL || c.Host != "" {
		t.Fatal(err, c)
	}
	if err := (&Conn{Mode: "db", Host: "h", Database: "d"}).Clean(); err == nil {
		t.Fatal("a database user is required")
	}
	if err := (&Conn{Host: "h", Database: "d", User: "u", Language: "fr FR"}).Clean(); err == nil {
		t.Fatal("bad language")
	}
}

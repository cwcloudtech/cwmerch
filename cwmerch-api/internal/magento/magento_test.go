package magento

import (
	"testing"
	"time"
)

func TestContent(t *testing.T) {
	r := &Reader{conn: Conn{ImagesURL: "https://shop.test"}, mediaURL: "https://shop.test/media"}
	in := `<div data-content-type="row" data-appearance="contained"><p>Hi {{widget type="Magento\Cms\Block\Widget\Block" block_id="2"}}</p>` +
		`<img src="{{media url=&quot;wysiwyg/a.jpg&quot;}}"><img src="{{media url="wysiwyg/b.png"}}"><a href="{{store url="contact"}}">c</a>` +
		`<img src="/media/x.jpg"><a href="/about-us">about</a></div>`
	want := `<div><p>Hi </p><img src="https://shop.test/media/wysiwyg/a.jpg"><img src="https://shop.test/media/wysiwyg/b.png"><a href="/contact">c</a>` +
		`<img src="https://shop.test/media/x.jpg"><a href="/about-us">about</a></div>`
	if got := r.content(in); got != want {
		t.Fatalf("content:\n got %s\nwant %s", got, want)
	}
	for v, want := range map[string]string{"gear.jpg": "https://shop.test/media/catalog/category/gear.jpg",
		"/media/catalog/category/t.jpg": "https://shop.test/media/catalog/category/t.jpg", "/pub/media/catalog/category/p.jpg": "https://shop.test/media/catalog/category/p.jpg"} {
		if got := r.categoryImage(v); got != want {
			t.Fatal(v, got)
		}
	}
	if r.productImage("no_selection") != "" || r.productImage("/m/b/a.jpg") != "https://shop.test/media/catalog/product/m/b/a.jpg" {
		t.Fatal("productImage")
	}
}

func TestPricesAndOrders(t *testing.T) {
	now := time.Date(2024, 6, 1, 12, 0, 0, 0, time.UTC)
	if p, ok := specialPrice(eav{"special_price": "9.5", "special_from_date": "2024-05-01 00:00:00", "special_to_date": "2024-06-01 00:00:00"}, now); !ok || p != 9.5 {
		t.Fatal("special price of today")
	}
	if _, ok := specialPrice(eav{"special_price": "9.5", "special_to_date": "2024-05-31 00:00:00"}, now); ok {
		t.Fatal("an expired special price")
	}
	for state, want := range map[string]string{"canceled": "cancelled", "complete": "completed", "closed": "refunded", "processing": "processing",
		"holded": "on-hold", "pending_payment": "pending", "new": "pending"} {
		if got := wooStatus(state); got != want {
			t.Fatal(state, got)
		}
	}
	if got := attributesInfo(`{"attributes_info":[{"label":"Size","value":"S"},{"label":"Color","value":"Blue"}]}`); len(got) != 2 || got[1] != "Blue" {
		t.Fatal(got)
	}
	if gateway("checkmo") != "cheque" || gateway("cashondelivery") != "cod" || gateway("stripe_payments") != "stripe_payments" {
		t.Fatal("gateway")
	}
	if passwordHash("abc:salt:1") != "$magento$abc:salt:1" || passwordHash("") != "" || passwordHash("$2y$10$x") != "" {
		t.Fatal("passwordHash")
	}
}

func TestConnClean(t *testing.T) {
	c := Conn{Host: "db", Database: "m", User: "u", ImagesURL: "https://shop.test/", Store: "FR"}
	if err := c.Clean(); err != nil || c.Port != 3306 || c.ImagesURL != "https://shop.test" || c.Store != "fr" {
		t.Fatal(err, c)
	}
	for _, bad := range []Conn{{Host: "db", Database: "m"}, {Host: "db", Database: "m", User: "u", Prefix: "x-"}, {Host: "db", Database: "m", User: "u", Store: "a b"},
		{Host: "db", Database: "m", User: "u", TLS: "x"}, {Host: "db", Database: "m", User: "u", ImagesURL: "ftp://x"}} {
		if err := bad.Clean(); err == nil {
			t.Fatal("accepted", bad)
		}
	}
}

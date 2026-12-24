package shopify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

const productsCSV = "\ufeffHandle,Title,Body (HTML),Vendor,Product Category,Type,Tags,Published,Option1 Name,Option1 Value,Option2 Name,Option2 Value,Option3 Name,Option3 Value,Variant SKU,Variant Grams,Variant Inventory Tracker,Variant Inventory Qty,Variant Inventory Policy,Variant Fulfillment Service,Variant Price,Variant Compare At Price,Variant Requires Shipping,Variant Taxable,Variant Barcode,Image Src,Image Position,Image Alt Text,Gift Card,SEO Title,SEO Description,Variant Image,Variant Weight Unit,Cost per item,Status\n" +
	`tee,Classic tee,<p>Soft</p>,Acme,Apparel & Accessories > Clothing > Shirts,,"summer, cotton",TRUE,Size,S,Color,Red,,,TEE-S-R,200,shopify,5,deny,manual,20.00,25.00,TRUE,TRUE,,https://cdn.shopify.com/tee1.jpg,1,Front,FALSE,Tee SEO,Tee desc,https://cdn.shopify.com/tee-red.jpg,kg,,active` + "\n" +
	`tee,,,,,,,,,M,,Blue,,,TEE-M-B,210,shopify,0,continue,manual,20.00,,TRUE,TRUE,,https://cdn.shopify.com/tee2.jpg,2,Back,,,,,kg,,` + "\n" +
	`mug,Mug,<p>Mug</p>,Acme,,Kitchen,,FALSE,Title,Default Title,,,,,MUG-1,350,,,deny,manual,9.5,,TRUE,FALSE,123,https://cdn.shopify.com/mug.jpg,1,,FALSE,,,,kg,,draft` + "\n"

const customersCSV = "Customer ID,First Name,Last Name,Email,Accepts Email Marketing,Default Address Company,Default Address Address1,Default Address Address2,Default Address City,Default Address Province Code,Default Address Country Code,Default Address Zip,Default Address Phone,Phone,Accepts SMS Marketing,Total Spent,Total Orders,Note,Tax Exempt,Tags\n" +
	`'123,Ada,Lovelace,ADA@example.com,yes,Engines,1 Main St,,London,,gb,N1,,'+441234,no,10.00,1,,no,vip` + "\n" +
	`'124,No,Mail,,yes,,,,,,,,,,no,0,0,,no,` + "\n" +
	`'125,Ada,Again,ada@example.com,yes,,,,,,,,,,no,0,0,,no,` + "\n"

const legacyCustomersCSV = "First Name,Last Name,Email,Company,Address1,Address2,City,Province,Province Code,Country,Country Code,Zip,Phone,Accepts Marketing,Total Spent,Total Orders,Tags,Note,Tax Exempt\n" +
	"Bob,Smith,bob@example.com,,2 Rue,,Paris,,,France,FR,75001,,no,0,0,,,no\n"

const inventoryCSV = "Handle,Title,Option1 Name,Option1 Value,Option2 Name,Option2 Value,Option3 Name,Option3 Value,SKU,HS Code,COO,Location,Incoming,Unavailable,Committed,Available,On hand\n" +
	"tee,Classic tee,Size,S,Color,Red,,,TEE-S-R,,,Shop,0,0,0,3,3\n" +
	"tee,Classic tee,Size,S,Color,Red,,,TEE-S-R,,,Warehouse,0,0,0,4,4\n" +
	"mug,Mug,Title,Default Title,,,,,,,,Shop,0,0,0,not stocked,\n"

func TestDetect(t *testing.T) {
	cases := map[string]string{
		"Handle,Title,Body (HTML),Variant Price":                    KindProducts,
		"First Name,Last Name,Email,Phone":                          KindCustomers,
		"Handle,Title,SKU,Location,Available":                       KindInventory,
		"Handle,Title,SKU,Location,On hand (current),On hand (new)": KindInventory,
		"Name,Email,Financial Status,Lineitem name":                 KindOrders,
		"foo,bar": KindUnknown,
	}
	for head, want := range cases {
		if got := Detect(strings.Split(head, ",")); got != want {
			t.Errorf("%s: got %s, want %s", head, got, want)
		}
	}
}

func TestParseProducts(t *testing.T) {
	rep, d, err := ParseFile("products_export.csv", strings.NewReader(productsCSV))
	if err != nil {
		t.Fatal(err)
	}
	if rep.Kind != KindProducts || rep.Products != 2 || rep.Variants != 3 || rep.Categories != 2 {
		t.Fatalf("report: %+v", rep)
	}
	tee := d.Products[0]
	if tee.Title != "Classic tee" || tee.Status != "active" || len(tee.Options) != 2 || len(tee.Variants) != 2 {
		t.Fatalf("tee: %+v", tee)
	}
	if strings.Join(tee.Category, "/") != "Apparel & Accessories/Clothing/Shirts" || strings.Join(tee.Tags, "|") != "summer|cotton" {
		t.Fatalf("tee category/tags: %+v %+v", tee.Category, tee.Tags)
	}
	if len(tee.Images) != 3 || tee.Images[0].Alt != "Front" || tee.Variants[0].Image != "https://cdn.shopify.com/tee-red.jpg" {
		t.Fatalf("tee images: %+v", tee.Images)
	}
	v := tee.Variants[1]
	if v.SKU != "TEE-M-B" || !v.Continue || !v.Tracked || v.Qty == nil || *v.Qty != 0 || strings.Join(v.Options, "/") != "M/Blue" {
		t.Fatalf("variant: %+v", v)
	}
	if r, s := prices(tee.Variants[0]); r != "25.00" || s != "20.00" {
		t.Fatalf("prices: %s %s", r, s)
	}
	mug := d.Products[1]
	if mug.Options != nil || len(mug.Variants) != 1 || mug.Variants[0].Options != nil || mug.Status != "draft" || mug.Variants[0].Taxable {
		t.Fatalf("mug: %+v", mug)
	}
	if c := CategoryOf(mug); len(c) != 1 || c[0] != "Kitchen" {
		t.Fatalf("mug category: %v", c)
	}
	if weightIn("kg", 350) != "0.35" || weightIn("g", 350) != "350" || weightIn("kg", 0) != "" {
		t.Fatal("weights")
	}
}

func TestParseCustomers(t *testing.T) {
	rep, d, err := ParseFile("customers_export.csv", strings.NewReader(customersCSV))
	if err != nil {
		t.Fatal(err)
	}
	if rep.Kind != KindCustomers || rep.Customers != 1 || len(rep.Warnings) != 2 {
		t.Fatalf("report: %+v", rep)
	}
	c := d.Customers[0]
	if c.Email != "ada@example.com" || c.Country != "GB" || c.Phone != "+441234" || c.Company != "Engines" {
		t.Fatalf("customer: %+v", c)
	}
	_, d, _ = ParseFile("old.csv", strings.NewReader(legacyCustomersCSV))
	if len(d.Customers) != 1 || d.Customers[0].Country != "FR" || d.Customers[0].City != "Paris" {
		t.Fatalf("legacy: %+v", d.Customers)
	}
}

func TestParseInventory(t *testing.T) {
	rep, d, err := ParseFile("inventory_export.csv", strings.NewReader(inventoryCSV))
	if err != nil {
		t.Fatal(err)
	}
	if rep.Kind != KindInventory || len(d.Stock) != 1 || d.Stock[0].Qty != 7 || d.Stock[0].SKU != "TEE-S-R" {
		t.Fatalf("inventory: %+v %+v", rep, d.Stock)
	}
}

func TestNormalizeShop(t *testing.T) {
	for in, want := range map[string]string{
		"my-shop": "my-shop.myshopify.com", "https://My-Shop.myshopify.com/admin": "my-shop.myshopify.com", "my-shop.myshopify.com": "my-shop.myshopify.com",
		"https://admin.shopify.com/store/my-shop/products": "my-shop.myshopify.com",
	} {
		if got, err := NormalizeShop(in); err != nil || got != want {
			t.Errorf("%s: %s %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "evil.com", "127.0.0.1", "a.myshopify.com.evil.com", "x@y.myshopify.com"} {
		if _, err := NormalizeShop(bad); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}

// roundTrip answers canned GraphQL responses.
type roundTrip func(*http.Request) *http.Response

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }

func jsonResp(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}
}

func TestAPIFallbackAndThrottle(t *testing.T) {
	calls := []string{}
	throttled := false
	c := &Client{Shop: "s.myshopify.com", Auth: StaticToken("t"), Sleep: func(time.Duration) {},
		HTTP: &http.Client{Transport: roundTrip(func(r *http.Request) *http.Response {
			if r.Header.Get("X-Shopify-Access-Token") != "t" || r.URL.Host != "s.myshopify.com" {
				return jsonResp(401, "")
			}
			var body struct {
				Query string `json:"query"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			calls = append(calls, body.Query)
			if !throttled {
				throttled = true
				return jsonResp(200, `{"errors":[{"message":"Throttled","extensions":{"code":"THROTTLED"}}]}`)
			}
			if strings.Contains(body.Query, "defaultEmailAddress") {
				return jsonResp(200, `{"errors":[{"message":"Field 'defaultEmailAddress' doesn't exist on type 'Customer'","extensions":{"code":"undefinedField"}}]}`)
			}
			return jsonResp(200, `{"data":{"customers":{"pageInfo":{"hasNextPage":false},"nodes":[{"email":"A@B.co","firstName":"A","defaultAddress":{"countryCodeV2":"FR","city":"Lyon"}}]}}}`)
		})}}
	got := []Customer{}
	if err := c.Customers(context.Background(), func(cu Customer) error { got = append(got, cu); return nil }); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Email != "a@b.co" || got[0].Country != "FR" || got[0].City != "Lyon" {
		t.Fatalf("customers: %+v", got)
	}
	if len(calls) != 3 {
		t.Fatalf("calls: %d", len(calls))
	}
}

func TestAPIProducts(t *testing.T) {
	page := 0
	c := &Client{Shop: "s.myshopify.com", Auth: StaticToken("t"), Sleep: func(time.Duration) {},
		HTTP: &http.Client{Transport: roundTrip(func(r *http.Request) *http.Response {
			page++
			if page == 1 {
				return jsonResp(200, `{"data":{"products":{"pageInfo":{"hasNextPage":true,"endCursor":"c1"},"nodes":[{
  "handle":"tee","title":"Tee","descriptionHtml":"<p>x</p>","vendor":"Acme","productType":"","tags":["a"],"status":"ACTIVE",
  "category":{"fullName":"Apparel > Shirts"},"seo":{"title":"T","description":"D"},"options":[{"name":"Size"}],
  "media":{"nodes":[{"image":{"url":"https://cdn.shopify.com/1.jpg","altText":"one"}},{}]},
  "collections":{"nodes":[{"handle":"summer","title":"Summer"}]},
  "variants":{"pageInfo":{"hasNextPage":false},"nodes":[
    {"sku":"T-S","price":"10.00","compareAtPrice":"12.00","inventoryQuantity":3,"inventoryPolicy":"DENY","taxable":true,
     "selectedOptions":[{"name":"Size","value":"S"}],"image":{"url":"https://cdn.shopify.com/2.jpg"},
     "inventoryItem":{"tracked":true,"requiresShipping":true,"measurement":{"weight":{"unit":"KILOGRAMS","value":0.25}}}}]}}]}}}`)
			}
			return jsonResp(200, `{"data":{"products":{"pageInfo":{"hasNextPage":false},"nodes":[{"handle":"mug","title":"Mug","status":"DRAFT",
  "options":[{"name":"Title"}],"variants":{"nodes":[{"price":"5","selectedOptions":[{"name":"Title","value":"Default Title"}]}]}}]}}}`)
		})}}
	got := []Product{}
	if err := c.Products(context.Background(), func(p Product) error { got = append(got, p); return nil }); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("products: %d", len(got))
	}
	tee, mug := got[0], got[1]
	if tee.Status != "active" || len(tee.Images) != 2 || tee.Images[0].Alt != "one" || tee.Collections[0].Handle != "summer" ||
		strings.Join(tee.Category, "/") != "Apparel/Shirts" || tee.Variants[0].Grams != 250 || !tee.Variants[0].Tracked ||
		*tee.Variants[0].Qty != 3 || tee.Variants[0].CompareAt != "12.00" || tee.Variants[0].Image != "https://cdn.shopify.com/2.jpg" {
		t.Fatalf("tee: %+v", tee)
	}
	if mug.Status != "draft" || mug.Options != nil || mug.Variants[0].Options != nil {
		t.Fatalf("mug: %+v", mug)
	}
}

func TestDedupe(t *testing.T) {
	_, a, _ := ParseFile("p1.csv", strings.NewReader(productsCSV))
	_, b, _ := ParseFile("p2.csv", strings.NewReader(productsCSV))
	_, c1, _ := ParseFile("c1.csv", strings.NewReader(customersCSV))
	_, c2, _ := ParseFile("c2.csv", strings.NewReader(customersCSV))
	var d Data
	d.Merge(a)
	d.Merge(b)
	d.Merge(c1)
	d.Merge(c2)
	dp, dc, _, _ := d.Dedupe()
	if dp != 2 || dc != 1 || len(d.Products) != 2 || len(d.Customers) != 1 || len(d.Products[0].Variants) != 2 || len(d.Products[0].Images) != 3 {
		t.Fatalf("dedupe: %d %d %+v", dp, dc, d)
	}
	if normNum("20.00") != "20" || normNum("9,5") != "9.5" || normNum("") != "" {
		t.Fatal("normNum")
	}
	q := int64(3)
	if itemOf([]string{"S"}, "A", "20.00", "", true, &q, "no", "0.20", "taxable", false, "") !=
		itemOf([]string{"s"}, "A", "20", "", true, &q, "no", "0.2", "taxable", false, "") {
		t.Fatal("itemOf normalisation")
	}
	p := d.Products[1]
	if coreOfShopify(p) != coreOfShopify(Product{Title: " MUG ", BodyHTML: "<p>Mug</p>", Variants: p.Variants}) {
		t.Fatal("core fingerprint")
	}
}

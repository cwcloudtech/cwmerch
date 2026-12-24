// Package shopify reads a Shopify shop's catalogue and customers, from its
// CSV exports (products, customers, inventory) or from its Admin API, into
// one model the importer writes to WooCommerce. Other sources fill the same
// model and go through the same importer (see Source): PrestaShop's database
// (package prestashop).
package shopify

import (
	"time"

	"cwmerch-api/internal/woo"
)

// Product is a Shopify product with its variants and images.
type Product struct {
	Handle   string `json:"handle"`
	Title    string `json:"title"`
	BodyHTML string `json:"-"`
	// ShortHTML is the short description (PrestaShop; empty: left as is)
	ShortHTML      string       `json:"-"`
	Vendor         string       `json:"vendor,omitempty"`
	Type           string       `json:"type,omitempty"`
	Category       []string     `json:"category,omitempty"` // Shopify's taxonomy path, root first
	Tags           []string     `json:"tags,omitempty"`
	Status         string       `json:"status"` // active, draft, archived
	SEOTitle       string       `json:"-"`
	SEODescription string       `json:"-"`
	Options        []string     `json:"options,omitempty"` // option names (Size, Color...)
	Variants       []Variant    `json:"variants"`
	Images         []ImageRef   `json:"images,omitempty"`
	Models         []ModelRef   `json:"models,omitempty"`      // 3D models, from the API only
	Collections    []Collection `json:"collections,omitempty"` // from the API only
	// Features are the product's characteristics, shown as attributes (not
	// variations): PrestaShop's features ("Composition: Coton")
	Features []Feature `json:"features,omitempty"`
	// Fields are the product's extra sections (Shopify's metafields: "Ce qui
	// est inclus", "Caractéristiques techniques"…), shown as product fields
	// (Settings > Product fields)
	Fields []FieldValue `json:"fields,omitempty"`
	// SourceID marks where the product comes from (PrestaShop: the shop and
	// the product's id, see woo.ImportSourceKey); empty: by slug / SKU only
	SourceID string `json:"-"`
}

// Feature is one characteristic of a product with its values.
type Feature struct {
	Name   string   `json:"name"`
	Values []string `json:"values"`
}

// Variant is one sellable combination of a product's options.
type Variant struct {
	SKU       string   `json:"sku,omitempty"`
	Price     string   `json:"price"`
	CompareAt string   `json:"compareAt,omitempty"`
	Barcode   string   `json:"barcode,omitempty"`
	Tracked   bool     `json:"tracked"`
	Qty       *int64   `json:"qty,omitempty"`
	Continue  bool     `json:"continue"` // sell when out of stock
	Grams     float64  `json:"grams,omitempty"`
	Taxable   bool     `json:"taxable"`
	Shipping  bool     `json:"shipping"`
	Options   []string `json:"options,omitempty"` // values, in the product's option order
	Image     string   `json:"image,omitempty"`
}

// ImageRef is an image address with its alternative text.
type ImageRef struct {
	Src string `json:"src"`
	Alt string `json:"alt,omitempty"`
	// Optional: may not exist (PrestaShop's category images): no warning
	// when it can't be downloaded
	Optional bool `json:"-"`
}

// ModelRef is a 3D model (Shopify's Model3d media): its glTF binary file
// (.glb), its preview image and its alternative text.
type ModelRef struct {
	Src    string `json:"src"`
	Poster string `json:"poster,omitempty"`
	Alt    string `json:"alt,omitempty"`
}

// Collection is a Shopify collection (a category for WooCommerce).
type Collection struct {
	Handle   string    `json:"handle"`
	Title    string    `json:"title"`
	BodyHTML string    `json:"-"`
	Image    *ImageRef `json:"image,omitempty"`
	// Parent is the parent collection's handle (a category tree: PrestaShop;
	// listed after its parent), empty at the top
	Parent string `json:"parent,omitempty"`
}

// Customer is a Shopify customer with its default address.
type Customer struct {
	Email     string   `json:"email"`
	FirstName string   `json:"firstName"`
	LastName  string   `json:"lastName"`
	Company   string   `json:"company,omitempty"`
	Address1  string   `json:"address1,omitempty"`
	Address2  string   `json:"address2,omitempty"`
	City      string   `json:"city,omitempty"`
	Province  string   `json:"province,omitempty"` // code when known
	Country   string   `json:"country,omitempty"`  // ISO code when known
	Zip       string   `json:"zip,omitempty"`
	Phone     string   `json:"phone,omitempty"`
	Note      string   `json:"-"`
	Tags      []string `json:"tags,omitempty"`
	// Password is a plain password when the export has one (Shopify's own
	// exports never do: the importer then generates a random one).
	Password string `json:"-"`
	// PasswordHash is a bcrypt hash cwmerch (and WordPress) can check
	// (PrestaShop 1.7+): the customer keeps their password
	PasswordHash string `json:"-"`
}

// StockLevel is an inventory export's quantity for one variant (summed over
// the locations).
type StockLevel struct {
	SKU     string   `json:"sku,omitempty"`
	Handle  string   `json:"handle,omitempty"`
	Options []string `json:"options,omitempty"`
	Qty     int64    `json:"qty"`
}

// Data is everything read from the files or the API.
type Data struct {
	Products    []Product    `json:"products"`
	Customers   []Customer   `json:"customers"`
	Collections []Collection `json:"collections"`
	Stock       []StockLevel `json:"stock"`
	Orders      []Order      `json:"-"`
}

// Merge adds another file's data.
func (d *Data) Merge(o Data) {
	d.Products = append(d.Products, o.Products...)
	d.Customers = append(d.Customers, o.Customers...)
	d.Collections = append(d.Collections, o.Collections...)
	d.Stock = append(d.Stock, o.Stock...)
	d.Orders = append(d.Orders, o.Orders...)
}

// The kinds of file recognised.
const (
	KindProducts  = "products"
	KindCustomers = "customers"
	KindInventory = "inventory"
	KindOrders    = "orders"
	KindUnknown   = "unknown"
)

// Order is a past order of the source shop, brought as it was:
// amounts, status and dates already in WooCommerce's terms.
type Order struct {
	SourceID    string // its source mark (see woo.ImportSourceKey)
	Reference   string // the source shop's own reference ("XKBKNABJK")
	Status      string // WooCommerce's: pending, on-hold, processing, completed, cancelled, refunded, failed
	StatusLabel string // the source shop's ("Livré")
	Currency    string
	CreatedAt   time.Time
	PaidAt      *time.Time
	CompletedAt *time.Time
	Email       string // the customer's (their account, when imported)
	Billing     woo.Address
	Shipping    woo.Address
	// PaymentMethod is a WooCommerce gateway id when known (bacs, cheque,
	// cod), else the source's module; PaymentTitle what the customer chose
	PaymentMethod, PaymentTitle string
	TransactionID               string
	CustomerNote                string
	Lines                       []OrderLine
	ShippingLabel               string
	ShippingTotal, ShippingTax  float64
	Discounts                   []woo.ImportedDiscount
	DiscountTotal, DiscountTax  float64
	Taxes                       []woo.ImportedTax
	TotalTax, Total             float64
	History                     []woo.ImportedNote
}

// OrderLine is an ordered product: found again by its product's source mark
// and its combination's option values (else its SKU).
type OrderLine struct {
	ProductSource string
	Options       []string
	Name          string
	SKU           string
	// found by name (Shopify's export has no product id), 0: not found
	ProductID, VariationID uint64
	Quantity               int64
	Subtotal               float64 // without tax, before the order's discounts
	SubtotalTax            float64
	Total                  float64 // without tax, after them
	Tax                    float64
}

// Page is a page or blog post of the source shop (PrestaShop's CMS pages,
// a blog module's posts).
type Page struct {
	// Skip: a page the source leaves out (empty, unreadable): only counted
	// (skipped), so the step's progress reaches its total; Err says why
	Skip           bool
	Err            error
	SourceID       string // its source mark (see woo.ImportSourceKey)
	Type           string // page, post
	Title          string
	Slug           string
	HTML           string // images with absolute addresses
	Excerpt        string
	Published      bool
	PublishedAt    *time.Time
	SEOTitle       string
	SEODescription string
	Image          string   // the post's cover, an absolute address
	Categories     []string // blog categories' names
	MenuOrder      int
}

// FieldValue is one extra section of a product: Key is the product field's
// key (postmeta), Type text, textarea or html, Position its rank among the
// shop's fields.
type FieldValue struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Type     string `json:"type"`
	Value    string `json:"value"`
	Position int    `json:"position"`
}

// Package wooimport reads another WooCommerce shop - a WordPress +
// WooCommerce site or another cwmerch shop - from its database (MySQL /
// MariaDB or PostgreSQL, SELECT only) for the shop import: categories,
// products and variations, customers (their WordPress password hash kept),
// orders, pages and blog posts. It reads with cwmerch's own WooCommerce store
// (package woo) opened on that database, so what it sees is what that shop
// shows: Divi pages converted, images copied into a cwmerch database found
// again, extra product sections and 3D models of a cwmerch shop.
//
// Unlike the database clone (package dbclone), which copies tables row by row
// between two databases of the same shop, this brings the content of another
// shop into this one, through the importer of the other shops (package
// shopify): nothing of this shop is overwritten, the same import twice
// changes nothing.
package wooimport

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"cwmerch-api/internal/db"
	"cwmerch-api/internal/shopify"
	"cwmerch-api/internal/woo"
)

var (
	// ErrSettings: host, database or user missing, or an unknown type.
	ErrSettings = errors.New("the database type, host, database name and user are required")
	// ErrNotWoo: no WooCommerce tables with this prefix.
	ErrNotWoo = errors.New("no WooCommerce shop found in this database (check the tables prefix)")
	// ErrSameDB: the database of this very shop.
	ErrSameDB = errors.New("this is the database of this shop")
)

// Conn is the other shop's database.
type Conn struct {
	Type     string `json:"type"` // mysql or postgresql
	Host     string `json:"host"`
	Port     int    `json:"port,omitempty"`
	Database string `json:"database"`
	User     string `json:"user"`
	Password string `json:"password,omitempty"`
	Prefix   string `json:"prefix"`            // wp_ by default
	SSLMode  string `json:"sslMode,omitempty"` // PostgreSQL: disable, require...
	// APIURL is the address of a cwmerch shop's API (its images kept in its
	// database are served there); found in the database when empty.
	APIURL string `json:"apiUrl,omitempty"`
}

// Clean trims the settings and applies the defaults.
func (c *Conn) Clean() error {
	c.Host, c.Database, c.User = strings.TrimSpace(c.Host), strings.TrimSpace(c.Database), strings.TrimSpace(c.User)
	c.Prefix, c.SSLMode = strings.TrimSpace(c.Prefix), strings.TrimSpace(c.SSLMode)
	c.APIURL = strings.TrimRight(strings.TrimSpace(c.APIURL), "/")
	t, err := db.NormalizeType(strings.TrimSpace(c.Type))
	if err != nil || c.Host == "" || c.Database == "" || c.User == "" {
		return ErrSettings
	}
	if t == db.Postgres {
		c.Type = "postgresql"
	} else {
		c.Type = "mysql"
	}
	if c.Prefix == "" {
		c.Prefix = "wp_"
	}
	if c.Port <= 0 {
		c.Port, _ = strconv.Atoi(db.DefaultPort(t))
	}
	return nil
}

func (c Conn) config() db.Config {
	t, _ := db.NormalizeType(c.Type)
	return db.Config{Type: t, Host: c.Host, Port: strconv.Itoa(c.Port), User: c.User, Password: c.Password,
		Name: c.Database, Prefix: c.Prefix, SSLMode: c.SSLMode, PoolSize: 4}
}

// Reader reads the other shop.
type Reader struct {
	conn Conn
	db   *db.DB
	st   *woo.Store
	// cwmerch: the database is a cwmerch shop's (its cwmerch_* tables)
	cwmerch    bool
	defaultCat uint64
	catSlugs   map[uint64]string
	weightUnit string
	// options of the variable products already read (their variations'
	// values for the orders), by product id
	options map[uint64][]string
}

// Open connects to the other shop's database; main is this shop's (an import
// from itself is refused).
func Open(ctx context.Context, c Conn, main db.Config) (*Reader, error) {
	if err := c.Clean(); err != nil {
		return nil, err
	}
	cfg := c.config()
	if cfg.Type == main.Type && strings.EqualFold(cfg.Host, main.Host) && cfg.Port == main.Port && cfg.Name == main.Name && cfg.Prefix == main.Prefix {
		return nil, ErrSameDB
	}
	d, err := db.Connect(ctx, cfg)
	if err != nil {
		return nil, err
	}
	r := &Reader{conn: c, db: d, options: map[uint64][]string{}}
	var n int64
	if err := d.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+d.T("posts")+` WHERE post_type = 'product'`).Scan(&n); err != nil {
		d.Close()
		return nil, ErrNotWoo
	}
	var one int
	r.cwmerch = d.QueryRowContext(ctx, `SELECT 1 FROM `+d.T("cwmerch_settings")+` LIMIT 1`).Scan(&one) == nil ||
		d.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+d.T("cwmerch_media")).Scan(&one) == nil
	st := woo.New(d, "", "", "")
	st.SiteURL = strings.TrimRight(st.Option(ctx, "home"), "/")
	st.APIBase = c.APIURL
	if st.APIBase == "" {
		st.APIBase = r.detectAPI(ctx)
	}
	r.st = st
	r.defaultCat, _ = strconv.ParseUint(st.Option(ctx, "default_product_cat"), 10, 64)
	r.weightUnit = st.OptionOr(ctx, "woocommerce_weight_unit", "kg")
	return r, nil
}

// detectAPI finds a cwmerch shop's API address in the addresses of the
// images it keeps in its database (<api>/v1/files/{id}/{name}).
func (r *Reader) detectAPI(ctx context.Context) string {
	if !r.cwmerch {
		return ""
	}
	var guid sql.NullString
	_ = r.db.QueryRowContext(ctx, `SELECT guid FROM `+r.db.T("posts")+` WHERE post_type = 'attachment' AND guid LIKE '%/v1/files/%' ORDER BY ID DESC LIMIT 1`).Scan(&guid)
	if i := strings.Index(guid.String, "/v1/files/"); i > 0 {
		return guid.String[:i]
	}
	return ""
}

// Close closes the connection.
func (r *Reader) Close() error { return r.db.Close() }

// mark names the database in the source marks.
func (r *Reader) mark() string {
	l := r.conn.Host + "/" + r.conn.Database
	if r.conn.Prefix != "wp_" {
		l += "/" + r.conn.Prefix
	}
	return l
}

// Label names the shop in the job.
func (r *Reader) Label() string { return r.mark() }

// SourceID is an imported product's source mark (see woo.ImportSourceKey).
func (r *Reader) SourceID(id uint64) string { return fmt.Sprintf("woocommerce:%s#%d", r.mark(), id) }

// OrderSourceID is an imported order's source mark.
func (r *Reader) OrderSourceID(id uint64) string {
	return fmt.Sprintf("woocommerce:%s#order%d", r.mark(), id)
}

// PageSourceID is an imported page's or post's source mark.
func (r *Reader) PageSourceID(id uint64) string {
	return fmt.Sprintf("woocommerce:%s#page%d", r.mark(), id)
}

// Info describes the other shop.
type Info struct {
	Type    string `json:"type"`    // mysql or postgresql
	Name    string `json:"name"`    // its title
	URL     string `json:"url"`     // its address
	Version string `json:"version"` // WooCommerce's
	// SchemaVersion: a cwmerch shop's Flyway schema version (its
	// woocommerce_version is a fixed value its migrations set)
	SchemaVersion string `json:"schemaVersion,omitempty"`
	CWMerch       bool   `json:"cwmerch"` // a cwmerch shop
	Currency      string `json:"currency"`
	// PricesIncludeTax: its prices are entered with tax (they are copied as
	// they were entered)
	PricesIncludeTax bool  `json:"pricesIncludeTax"`
	Categories       int64 `json:"categories"`
	Products         int64 `json:"products"`
	Variants         int64 `json:"variants"`
	// Unsupported: grouped and external products (not imported)
	Unsupported int64 `json:"unsupported"`
	Customers   int64 `json:"customers"`
	// Passwords: customers whose password is kept
	Passwords int64  `json:"passwords"`
	Orders    int64  `json:"orders"`
	Pages     int64  `json:"pages"`
	ImagesURL string `json:"imagesUrl"` // where its images are downloaded from
	// Data: a cwmerch shop's own data found (settings, ai, announcements,
	// testimonials → rows), offered as import options; absent otherwise
	Data map[string]int64 `json:"cwmerchData,omitempty"`
}

func (r *Reader) count(ctx context.Context, q string, args ...any) int64 {
	var n int64
	_ = r.db.QueryRowContext(ctx, q, args...).Scan(&n)
	return n
}

// Info reads the shop's name and counts.
func (r *Reader) Info(ctx context.Context) (Info, error) {
	st, T := r.st, r.db.T
	in := Info{Type: r.conn.Type, Name: st.Option(ctx, "blogname"), URL: st.SiteURL, Version: st.Option(ctx, "woocommerce_version"),
		CWMerch: r.cwmerch, Currency: st.OptionOr(ctx, "woocommerce_currency", ""),
		PricesIncludeTax: st.OptionOr(ctx, "woocommerce_prices_include_tax", "no") == "yes"}
	in.ImagesURL = st.APIBase
	if in.ImagesURL == "" {
		in.ImagesURL = st.WordPressBase(ctx)
	}
	if in.ImagesURL == "" {
		in.ImagesURL = st.SiteURL
	}
	cats, err := st.Terms(ctx, "product_cat")
	if err != nil {
		return in, err
	}
	for _, c := range cats {
		if c.ID != r.defaultCat {
			in.Categories++
		}
	}
	alive := `post_status IN ('publish', 'draft', 'pending', 'private', 'future')`
	in.Products = r.count(ctx, `SELECT COUNT(*) FROM `+T("posts")+` WHERE post_type = 'product' AND `+alive)
	in.Variants = r.count(ctx, `SELECT COUNT(*) FROM `+T("posts")+` v JOIN `+T("posts")+` p ON p.ID = v.post_parent
		WHERE v.post_type = 'product_variation' AND v.post_status IN ('publish', 'private') AND p.`+alive)
	in.Unsupported = r.count(ctx, `SELECT COUNT(*) FROM `+T("posts")+` p WHERE p.post_type = 'product' AND p.`+alive+` AND p.ID IN (
		SELECT tr.object_id FROM `+T("term_relationships")+` tr JOIN `+T("term_taxonomy")+` tt ON tt.term_taxonomy_id = tr.term_taxonomy_id
		JOIN `+T("terms")+` t ON t.term_id = tt.term_id WHERE tt.taxonomy = 'product_type' AND t.slug IN ('grouped', 'external'))`)
	in.Products -= in.Unsupported
	if cs, err := st.ListCustomers(ctx, "", 1, 1); err == nil {
		in.Customers = cs.Total
	}
	in.Passwords = in.Customers // every WordPress account has its hash
	if os, err := st.Orders(ctx, woo.OrderQuery{Page: 1, PerPage: 1}); err == nil {
		in.Orders = os.Total
	}
	in.Pages = r.PageCount(ctx)
	in.Data = r.data(ctx)
	if r.cwmerch {
		var v sql.NullString
		if r.db.QueryRowContext(ctx, `SELECT version FROM flyway_schema_history WHERE success = `+r.trueValue()+` AND version IS NOT NULL
			ORDER BY installed_rank DESC LIMIT 1`).Scan(&v) == nil {
			in.SchemaVersion = v.String
		}
	}
	return in, nil
}

// Collections are the product categories, parents first (WooCommerce's
// "Uncategorized" left out).
func (r *Reader) Collections(ctx context.Context) ([]shopify.Collection, error) {
	terms, err := r.st.Terms(ctx, "product_cat")
	if err != nil {
		return nil, err
	}
	r.catSlugs = map[uint64]string{}
	byID := map[uint64]woo.Term{}
	for _, t := range terms {
		byID[t.ID] = t
		r.catSlugs[t.ID] = t.Slug
	}
	out := []shopify.Collection{}
	done := map[uint64]bool{}
	var add func(t woo.Term, depth int)
	add = func(t woo.Term, depth int) {
		if done[t.ID] || t.ID == r.defaultCat || depth > 20 {
			return
		}
		parent := ""
		if p, ok := byID[t.Parent]; ok && t.Parent != r.defaultCat {
			add(p, depth+1)
			parent = p.Slug
		}
		done[t.ID] = true
		c := shopify.Collection{Handle: t.Slug, Title: t.Name, BodyHTML: t.Description, Parent: parent}
		if t.Image != nil && t.Image.Src != "" {
			c.Image = &shopify.ImageRef{Src: t.Image.Src, Alt: t.Image.Alt, Optional: true}
		}
		out = append(out, c)
	}
	sort.SliceStable(terms, func(i, j int) bool { return terms[i].MenuOrder < terms[j].MenuOrder })
	for _, t := range terms {
		add(t, 0)
	}
	return out, nil
}

func money(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// grams converts a weight in the shop's unit.
func (r *Reader) grams(w string) float64 {
	v, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(w), ",", "."), 64)
	if err != nil || v <= 0 {
		return 0
	}
	switch r.weightUnit {
	case "g":
		return v
	case "lbs":
		return v * 453.59237
	case "oz":
		return v * 28.349523125
	default:
		return v * 1000
	}
}

// variant is a price and stock line (the product itself, or a variation).
func (r *Reader) variant(sku string, noPrice bool, regular, sale *float64, manage bool, qty *int64, stock, backorders, weight, tax string, virtual bool) shopify.Variant {
	v := shopify.Variant{SKU: strings.TrimSpace(sku), Continue: backorders != "" && backorders != "no", Grams: r.grams(weight),
		Taxable: tax != "none", Shipping: !virtual}
	if !noPrice && regular != nil {
		v.Price = money(*regular)
		if sale != nil && *sale < *regular {
			v.Price, v.CompareAt = money(*sale), money(*regular)
		}
	} else if !noPrice && sale != nil {
		v.Price = money(*sale)
	}
	switch {
	case manage:
		v.Tracked, v.Qty = true, qty
		if v.Qty == nil {
			zero := int64(0)
			v.Qty = &zero
		}
	case stock == "outofstock":
		zero := int64(0)
		v.Tracked, v.Qty = true, &zero
	}
	return v
}

// Products reads the products (simple and variable), 50 at a time.
func (r *Reader) Products(ctx context.Context, fn func(shopify.Product) error) error {
	if r.catSlugs == nil {
		if _, err := r.Collections(ctx); err != nil {
			return err
		}
	}
	fields, _ := r.st.ProductFields(ctx) // a cwmerch shop's extra sections
	for page := 1; ; page++ {
		list, err := r.st.Products(ctx, woo.ProductQuery{Status: "any", OrderBy: "id", Order: "asc", Page: page, PerPage: 50})
		if err != nil {
			return err
		}
		for _, wp := range list.Items {
			if wp.Type == "grouped" || wp.Type == "external" {
				continue
			}
			p, err := r.product(ctx, wp, fields)
			if err != nil {
				return err
			}
			if err := fn(p); err != nil {
				return err
			}
		}
		if len(list.Items) == 0 || int64(page*50) >= list.Total {
			return nil
		}
	}
}

func (r *Reader) product(ctx context.Context, wp woo.Product, fields []woo.ProductField) (shopify.Product, error) {
	p := shopify.Product{SourceID: r.SourceID(wp.ID), Handle: wp.Slug, Title: wp.Name, BodyHTML: wp.Description,
		ShortHTML: wp.ShortDescription, Status: "draft"}
	if wp.Status == "publish" {
		p.Status = "active"
	}
	if meta, err := r.st.ProductSEO(ctx, wp.ID); err == nil {
		p.SEOTitle, p.SEODescription = meta.Title, meta.Description
	}
	for _, t := range wp.Tags {
		p.Tags = append(p.Tags, t.Name)
	}
	for _, c := range wp.Categories {
		if c.ID == r.defaultCat {
			continue
		}
		slug := r.catSlugs[c.ID]
		if slug == "" {
			slug = c.Slug
		}
		p.Collections = append(p.Collections, shopify.Collection{Handle: slug, Title: c.Name})
	}
	for _, im := range wp.Images {
		if im.Src != "" {
			p.Images = append(p.Images, shopify.ImageRef{Src: im.Src, Alt: im.Alt})
		}
	}
	attrs := append([]woo.ProductAttribute(nil), wp.Attributes...)
	sort.SliceStable(attrs, func(i, j int) bool { return attrs[i].Position < attrs[j].Position })
	variable := wp.Type == "variable"
	for _, a := range attrs {
		if variable && a.Variation {
			p.Options = append(p.Options, a.Name)
		} else if len(a.Options) > 0 {
			p.Features = append(p.Features, shopify.Feature{Name: a.Name, Values: a.Options})
		}
	}
	if variable && len(p.Options) > 0 {
		r.options[wp.ID] = p.Options
		vars, err := r.st.Variations(ctx, wp.ID)
		if err != nil {
			return p, err
		}
		for _, v := range vars {
			if v.Status != "" && v.Status != "publish" && v.Status != "private" {
				continue
			}
			vr := r.variant(v.SKU, v.NoPrice, v.RegularPrice, v.SalePrice, v.ManageStock, v.StockQuantity, v.StockStatus, v.Backorders,
				firstNonEmpty(v.Weight, wp.Weight), v.TaxStatus, v.Virtual)
			if !v.ManageStock && wp.ManageStock && v.StockStatus != "outofstock" {
				vr.Tracked, vr.Qty = true, wp.StockQuantity // the parent's stock
			}
			vr.Options = optionValues(v, p.Options)
			if v.Image != nil && v.Image.Src != "" {
				vr.Image = v.Image.Src
			}
			p.Variants = append(p.Variants, vr)
		}
	}
	if len(p.Variants) == 0 {
		p.Options = nil
		p.Variants = []shopify.Variant{r.variant(wp.SKU, wp.NoPrice, wp.RegularPrice, wp.SalePrice, wp.ManageStock, wp.StockQuantity,
			wp.StockStatus, wp.Backorders, wp.Weight, wp.TaxStatus, wp.Virtual)}
	}
	if len(fields) > 0 {
		if vals, err := r.st.ProductFieldValues(ctx, wp.ID); err == nil {
			for i, f := range fields {
				if v := strings.TrimSpace(vals[f.Key]); v != "" {
					p.Fields = append(p.Fields, shopify.FieldValue{Key: f.Key, Label: f.Label, Type: f.Type, Value: v, Position: i})
				}
			}
		}
	}
	if r.cwmerch {
		if models, err := r.st.ProductModels(ctx, wp.ID); err == nil {
			for _, m := range models {
				p.Models = append(p.Models, shopify.ModelRef{Src: m.Src, Poster: m.Poster, Alt: m.Alt})
			}
		}
	}
	return p, nil
}

// optionValues are a variation's values in the product's option order.
func optionValues(v woo.Variation, options []string) []string {
	vals := make([]string, len(options))
	for i, name := range options {
		for _, a := range v.Attributes {
			if a.Slug == woo.Slugify(name) || strings.EqualFold(a.Name, name) || strings.EqualFold(a.Slug, "pa_"+woo.Slugify(name)) {
				vals[i] = a.Option
			}
		}
	}
	return vals
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// Customers reads the customers with their billing address and their
// WordPress password hash (cwmerch checks it: they keep their password).
func (r *Reader) Customers(ctx context.Context, fn func(shopify.Customer) error) error {
	for page := 1; ; page++ {
		list, err := r.st.ListCustomers(ctx, "", page, 100)
		if err != nil {
			return err
		}
		ids := []any{}
		for _, c := range list.Items {
			ids = append(ids, c.ID)
		}
		hashes := map[uint64]string{}
		if len(ids) > 0 {
			rows, err := r.db.QueryContext(ctx, `SELECT ID, user_pass FROM `+r.db.T("users")+` WHERE ID IN (?`+strings.Repeat(", ?", len(ids)-1)+`)`, ids...)
			if err == nil {
				for rows.Next() {
					var id uint64
					var h sql.NullString
					if rows.Scan(&id, &h) == nil {
						hashes[id] = h.String
					}
				}
				rows.Close()
			}
		}
		for _, c := range list.Items {
			b := c.Billing
			cu := shopify.Customer{Email: c.Email, FirstName: firstNonEmpty(c.FirstName, b.FirstName), LastName: firstNonEmpty(c.LastName, b.LastName),
				Company: b.Company, Address1: b.Address1, Address2: b.Address2, City: b.City, Province: b.State, Country: b.Country,
				Zip: b.Postcode, Phone: b.Phone, PasswordHash: hashes[c.ID]}
			if err := fn(cu); err != nil {
				return err
			}
		}
		if len(list.Items) == 0 || int64(page*100) >= list.Total {
			return nil
		}
	}
}

// OrderCount is the number of orders.
func (r *Reader) OrderCount(ctx context.Context) int64 {
	if os, err := r.st.Orders(ctx, woo.OrderQuery{Page: 1, PerPage: 1}); err == nil {
		return os.Total
	}
	return 0
}

// productOptions are a variable product's option names (read once).
func (r *Reader) productOptions(ctx context.Context, id uint64) []string {
	if o, ok := r.options[id]; ok {
		return o
	}
	var opts []string
	if wp, err := r.st.Product(ctx, id); err == nil && wp.Type == "variable" {
		attrs := append([]woo.ProductAttribute(nil), wp.Attributes...)
		sort.SliceStable(attrs, func(i, j int) bool { return attrs[i].Position < attrs[j].Position })
		for _, a := range attrs {
			if a.Variation {
				opts = append(opts, a.Name)
			}
		}
	}
	r.options[id] = opts
	return opts
}

// Orders reads the orders as they were, oldest first.
func (r *Reader) Orders(ctx context.Context, fn func(shopify.Order) error) error {
	ids := []uint64{}
	for page := 1; ; page++ {
		list, err := r.st.Orders(ctx, woo.OrderQuery{Page: page, PerPage: 100})
		if err != nil {
			return err
		}
		for _, o := range list.Items {
			ids = append(ids, o.ID)
		}
		if len(list.Items) == 0 || int64(page*100) >= list.Total {
			break
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		o, err := r.st.Order(ctx, id)
		if err != nil {
			continue // a broken order: the others are still brought
		}
		if err := fn(r.order(ctx, o)); err != nil {
			return err
		}
	}
	return nil
}

func (r *Reader) order(ctx context.Context, o woo.Order) shopify.Order {
	so := shopify.Order{SourceID: r.OrderSourceID(o.ID), Reference: o.Number, Status: o.Status, StatusLabel: o.StatusLabel,
		Currency: o.Currency, CreatedAt: o.CreatedAt, PaidAt: o.PaidAt, CompletedAt: o.CompletedAt, Email: o.Billing.Email,
		Billing: o.Billing, Shipping: o.Shipping, PaymentMethod: o.PaymentMethod, PaymentTitle: o.PaymentMethodTitle,
		TransactionID: o.TransactionID, CustomerNote: o.CustomerNote, ShippingTotal: o.ShippingTotal, ShippingTax: o.ShippingTax,
		DiscountTotal: o.DiscountTotal, DiscountTax: o.DiscountTax, TotalTax: o.TotalTax, Total: o.Total}
	if so.Reference == "" {
		so.Reference = strconv.FormatUint(o.ID, 10)
	}
	for _, it := range o.LineItems {
		l := shopify.OrderLine{Name: it.Name, SKU: it.SKU, Quantity: it.Quantity, Subtotal: it.Subtotal, SubtotalTax: it.SubtotalTax,
			Total: it.Total, Tax: it.TotalTax}
		if it.ProductID != 0 {
			l.ProductSource = r.SourceID(it.ProductID)
		}
		if it.VariationID != 0 {
			if opts := r.productOptions(ctx, it.ProductID); len(opts) > 0 {
				if v, err := r.st.Variation(ctx, it.VariationID); err == nil {
					l.Options = optionValues(v, opts)
				}
			}
		}
		so.Lines = append(so.Lines, l)
	}
	labels := []string{}
	for _, s := range o.ShippingLines {
		if s.MethodTitle != "" {
			labels = append(labels, s.MethodTitle)
		}
	}
	so.ShippingLabel = strings.Join(labels, ", ")
	for _, c := range o.CouponLines {
		so.Discounts = append(so.Discounts, woo.ImportedDiscount{Code: c.Code, Amount: c.Discount, Tax: c.DiscountTax})
	}
	for _, t := range o.TaxLines {
		so.Taxes = append(so.Taxes, woo.ImportedTax{Label: t.Label, RatePercent: t.RatePercent, Amount: t.TaxTotal, ShippingTax: t.ShippingTaxTotal})
	}
	if notes, err := r.st.Notes(ctx, o.ID, false); err == nil {
		for i := len(notes) - 1; i >= 0; i-- { // oldest first
			so.History = append(so.History, woo.ImportedNote{At: notes[i].CreatedAt, Text: notes[i].Note})
		}
	}
	return so
}

// contents lists the pages and posts to bring (not the pages a shop has its
// own screen for: cart, account..., nor the password-protected ones).
func (r *Reader) contents(ctx context.Context) []woo.Content {
	out := []woo.Content{}
	for _, typ := range []string{woo.TypePage, woo.TypePost} {
		for page := 1; ; page++ {
			list, err := r.st.Contents(ctx, woo.ContentQuery{Type: typ, Page: page, PerPage: 100})
			if err != nil {
				break
			}
			for _, c := range list.Items {
				if !c.Reserved && !c.Locked && c.Status != "trash" && c.Status != "auto-draft" {
					out = append(out, c)
				}
			}
			if len(list.Items) == 0 || int64(page*100) >= list.Total {
				break
			}
		}
	}
	return out
}

// PageCount is the number of pages and blog posts.
func (r *Reader) PageCount(ctx context.Context) int64 { return int64(len(r.contents(ctx))) }

// Pages reads the pages and blog posts, their HTML as that shop shows it.
func (r *Reader) Pages(ctx context.Context, fn func(shopify.Page) error) error {
	for _, c := range r.contents(ctx) {
		full, err := r.st.Content(ctx, c.ID)
		if err != nil {
			if err := fn(shopify.Page{Skip: true, Err: err, Title: c.Title}); err != nil {
				return err
			}
			continue
		}
		if strings.TrimSpace(full.Content) == "" && full.Empty {
			if err := fn(shopify.Page{Skip: true, Title: full.Title}); err != nil {
				return err
			}
			continue
		}
		pg := shopify.Page{SourceID: r.PageSourceID(full.ID), Type: full.Type, Title: full.Title, Slug: full.Slug, HTML: full.Content,
			Excerpt: full.Excerpt, Published: full.Status == "publish" && !full.Hidden, MenuOrder: full.MenuOrder}
		if !full.PublishedAt.IsZero() {
			at := full.PublishedAt.UTC().Truncate(time.Second)
			pg.PublishedAt = &at
		}
		if full.Image != nil {
			pg.Image = full.Image.Src
		}
		for _, cat := range full.Categories {
			pg.Categories = append(pg.Categories, cat.Name)
		}
		if meta, err := r.st.ProductSEO(ctx, full.ID); err == nil {
			pg.SEOTitle, pg.SEODescription = meta.Title, meta.Description
		}
		if err := fn(pg); err != nil {
			return err
		}
	}
	return nil
}

// trueValue is a boolean true literal for the source's database.
func (r *Reader) trueValue() string {
	if r.db.IsPostgres() {
		return "TRUE"
	}
	return "1"
}

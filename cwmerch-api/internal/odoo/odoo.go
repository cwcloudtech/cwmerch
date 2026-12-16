// Package odoo reads an Odoo shop (eCommerce / website_sale; Odoo 16, 17,
// 18 and later) into the import model of package shopify, whose importer
// writes it to WooCommerce (the same rules as a Shopify or PrestaShop
// import: a product found again by its Odoo id, else its slug or SKU, is
// updated, an identical one left as is, an existing customer account never
// modified). Two ways in, which read the same things and mark them the same
// way (one can switch from one to the other without duplicates):
//
//   - its PostgreSQL database (mode "db", only SELECT: a read-only user is
//     enough), for an Odoo installed on a server of one's own;
//   - its external API (mode "api", JSON-RPC with a user's API key), which
//     also works with Odoo Online (odoo.com), where the database can't be
//     reached.
//
// Read: the website's categories, the products (their variants, attributes,
// extra images, tags, stock, "compare to" price), the customers with their
// address, past sales orders, website pages and blog posts. Images are
// downloaded from the website (/web/image/...), so only those its visitors
// can see (published products) come.
package odoo

import (
	"context"
	"errors"
	"fmt"
	"html"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"cwmerch-api/internal/shopify"
	"cwmerch-api/internal/woo"
)

// Modes of a connection.
const (
	ModeDB  = "db"
	ModeAPI = "api"
)

// Conn is how to reach an Odoo shop.
type Conn struct {
	Mode string `json:"mode"` // db (default) or api

	// mode db: the PostgreSQL database
	Host     string `json:"host,omitempty"`
	Port     int    `json:"port,omitempty"` // 5432 by default
	User     string `json:"user,omitempty"`
	Password string `json:"password,omitempty"`
	// TLS: "" (prefer), "disable", "require", "verify-full"
	TLS string `json:"tls,omitempty"`

	// mode api: the Odoo address, a user's login and API key (Settings >
	// Users > the user > Account security > New API key)
	URL    string `json:"url,omitempty"`
	Login  string `json:"login,omitempty"`
	APIKey string `json:"apiKey,omitempty"`

	// Database is the Odoo database's name (mode api: may be left empty
	// when the server has a single one it lists)
	Database string `json:"database"`
	// ImagesURL is the website's address, where the images are downloaded
	// from (mode api: the Odoo address when empty)
	ImagesURL string `json:"imagesUrl,omitempty"`
	// Language is the Odoo code of the language to import (fr_FR...; the
	// website's default one when empty)
	Language string `json:"language,omitempty"`
}

// Errors of a connection's settings (the caller's fault: a 400).
var (
	ErrSettings   = errors.New("invalid Odoo connection")
	ErrNotOdoo    = errors.New("no Odoo tables in this database")
	ErrConnection = errors.New("the Odoo shop could not be reached")
	ErrAuth       = errors.New("Odoo refused the login or API key")
	ErrVersion    = errors.New("this Odoo version can't be read from its database (16 or later): use the API mode")
)

var langRe = regexp.MustCompile(`^[a-z]{2,3}(_[A-Za-z0-9]{2,8})?(@[a-z]+)?$`)

// Clean checks and completes the settings.
func (c *Conn) Clean() error {
	c.Mode = strings.ToLower(strings.TrimSpace(c.Mode))
	if c.Mode == "" {
		c.Mode = ModeDB
	}
	c.Host, c.Database, c.User = strings.TrimSpace(c.Host), strings.TrimSpace(c.Database), strings.TrimSpace(c.User)
	c.URL, c.Login = strings.TrimRight(strings.TrimSpace(c.URL), "/"), strings.TrimSpace(c.Login)
	c.ImagesURL, c.Language = strings.TrimRight(strings.TrimSpace(c.ImagesURL), "/"), strings.TrimSpace(c.Language)
	c.APIKey = strings.TrimSpace(c.APIKey)
	httpURL := func(s string) bool {
		u, err := url.Parse(s)
		return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
	}
	switch c.Mode {
	case ModeDB:
		if c.Port == 0 {
			c.Port = 5432
		}
		c.URL, c.Login, c.APIKey = "", "", ""
		switch {
		case c.Host == "" || strings.ContainsAny(c.Host, "/ "):
			return fmt.Errorf("%w: host", ErrSettings)
		case c.Port < 1 || c.Port > 65535:
			return fmt.Errorf("%w: port", ErrSettings)
		case c.Database == "" || c.User == "":
			return fmt.Errorf("%w: database and user are required", ErrSettings)
		}
		switch c.TLS {
		case "", "disable", "require", "verify-full":
		default:
			return fmt.Errorf("%w: tls", ErrSettings)
		}
	case ModeAPI:
		c.Host, c.Port, c.User, c.Password, c.TLS = "", 0, "", "", ""
		switch {
		case !httpURL(c.URL):
			return fmt.Errorf("%w: Odoo address (http or https)", ErrSettings)
		case c.Login == "":
			return fmt.Errorf("%w: login is required", ErrSettings)
		}
		if c.ImagesURL == "" {
			c.ImagesURL = c.URL
		}
	default:
		return fmt.Errorf("%w: mode (db or api)", ErrSettings)
	}
	if c.ImagesURL != "" && !httpURL(c.ImagesURL) {
		return fmt.Errorf("%w: website address (http or https)", ErrSettings)
	}
	if c.Language != "" && !langRe.MatchString(c.Language) {
		return fmt.Errorf("%w: language (an Odoo code: fr_FR, en_US...)", ErrSettings)
	}
	return nil
}

// Language is one of the shop's languages.
type Language struct {
	Code    string `json:"code"` // fr_FR
	Name    string `json:"name"`
	Default bool   `json:"default"`
}

// Info is what a connection test shows.
type Info struct {
	Mode       string     `json:"mode"`
	Version    string     `json:"version"`
	Database   string     `json:"database"`
	Name       string     `json:"name"`
	Currency   string     `json:"currency"`
	Language   string     `json:"language"` // the one imported
	Languages  []Language `json:"languages"`
	Categories int64      `json:"categories"`
	Products   int64      `json:"products"`
	Variants   int64      `json:"variants"`
	Images     int64      `json:"images"`
	Customers  int64      `json:"customers"`
	Orders     int64      `json:"orders"`
	Pages      int64      `json:"pages"`
	Posts      int64      `json:"posts"`
	// Website: website_sale is installed (else the products' internal
	// categories are used and nothing is "published")
	Website bool `json:"website"`
}

// meta is the shop's settings.
type meta struct {
	version, name, currency, defaultLang string
	languages                            []Language
	website, weightLbs                   bool
}

// The rows a backend answers (in the chosen language).
type (
	catRow struct {
		ID, Parent, Seq int64
		Name, Desc      string
	}
	tmplRow struct {
		ID                                             int64
		Name, Slug, Desc, Short, MetaTitle, MetaDesc   string
		Price, Compare                                 float64
		Published, SaleOK, Storable, Service, AllowOOS bool
		Categs, Tags, Taxes                            []int64
	}
	taxRow struct {
		ID       int64
		Name     string
		Amount   float64
		Percent  bool
		Included bool
	}
	attrRow struct {
		ID, Seq   int64
		Name      string
		NoVariant bool
	}
	valueRow struct {
		ID, Attr, Seq int64
		Name          string
	}
	lineRow struct {
		ID, Tmpl, Attr, Seq int64
		Values              []int64
	}
	ptavRow struct {
		ID, Tmpl, Attr, Value int64
		Extra                 float64
	}
	variantRow struct {
		ID, Tmpl      int64
		Code, Barcode string
		PTAVs         []int64
		Weight        float64
	}
	imageRow struct {
		ID, Tmpl, Seq int64
		Name          string
	}
	partnerRow struct {
		ID                                                     int64
		Name, Email, Phone, Mobile, Street, Street2, City, Zip string
		State, Country, Company, Comment                       string
		Tags                                                   []int64
	}
	orderRow struct {
		ID                                        int64
		Name, State, InvoiceStatus, Currency, Ref string
		Date                                      time.Time
		Partner, Invoice, Shipping                int64
		Untaxed, Tax, Total                       float64
	}
	orderLineRow struct {
		ID, Order, Product                             int64
		Name, Display                                  string
		Qty, PriceUnit, Discount, Subtotal, Tax, Total float64
		Delivery, Reward                               bool
		Taxes                                          []int64
	}
	pageRow struct {
		ID                                   int64
		URL, Name, Arch, MetaTitle, MetaDesc string
		Published                            bool
		Date                                 *time.Time
	}
	postRow struct {
		ID                                                  int64
		Name, Subtitle, Content, MetaTitle, MetaDesc, Cover string
		Blog                                                string
		Published                                           bool
		Date                                                *time.Time
	}
	counts struct {
		categories, products, variants, images, customers, orders, pages, posts int64
	}
)

// backend is one way into the shop (database or API).
type backend interface {
	meta(ctx context.Context) (meta, error)
	setLang(lang string)
	counts(ctx context.Context, website bool) (counts, error)
	categories(ctx context.Context, website bool) ([]catRow, error)
	tags(ctx context.Context) (map[int64]string, error)
	taxes(ctx context.Context) (map[int64]taxRow, error)
	templates(ctx context.Context, website bool) ([]tmplRow, error)
	attributes(ctx context.Context) (map[int64]attrRow, error)
	values(ctx context.Context) (map[int64]valueRow, error)
	lines(ctx context.Context) ([]lineRow, error)
	ptavs(ctx context.Context) (map[int64]ptavRow, error)
	variants(ctx context.Context) ([]variantRow, error)
	quantities(ctx context.Context) (map[int64]float64, error)
	productImages(ctx context.Context) ([]imageRow, error)
	// withImage: the records of a model whose image field is set
	withImage(ctx context.Context, model, field string) (map[int64]bool, error)
	// partners: the customers (ids nil), else these partners
	partners(ctx context.Context, ids []int64) ([]partnerRow, error)
	partnerTags(ctx context.Context) (map[int64]string, error)
	orders(ctx context.Context, afterID int64, limit int) ([]orderRow, error)
	orderLines(ctx context.Context, orderIDs []int64) ([]orderLineRow, error)
	pages(ctx context.Context) ([]pageRow, error)
	posts(ctx context.Context) ([]postRow, error)
	close() error
}

// Reader reads one Odoo shop.
type Reader struct {
	conn Conn
	b    backend
	m    meta
	lang string
	// IncludeTax: the prices are written with their tax (WooCommerce's
	// "prices entered with tax")
	IncludeTax bool

	catHandles map[int64]string
	cats       []shopify.Collection
	// variantInfo: a variant's template and option values (orders)
	variantInfo map[int64]variantRef
}

type variantRef struct {
	tmpl    int64
	sku     string
	options []string
}

// Open connects and reads the shop's settings.
func Open(ctx context.Context, c Conn) (*Reader, error) {
	if err := c.Clean(); err != nil {
		return nil, err
	}
	var b backend
	var err error
	if c.Mode == ModeAPI {
		b, err = openAPI(ctx, &c)
	} else {
		b, err = openDB(ctx, c)
	}
	if err != nil {
		return nil, err
	}
	r := &Reader{conn: c, b: b}
	if r.m, err = b.meta(ctx); err != nil {
		_ = b.close()
		return nil, err
	}
	r.lang = r.m.defaultLang
	if c.Language != "" {
		found := false
		for _, l := range r.m.languages {
			if strings.EqualFold(l.Code, c.Language) {
				r.lang, found = l.Code, true
			}
		}
		if !found {
			_ = b.close()
			return nil, fmt.Errorf("%w: language %q is not active in this Odoo", ErrSettings, c.Language)
		}
	}
	if r.lang == "" {
		r.lang = "en_US"
	}
	b.setLang(r.lang)
	return r, nil
}

// Close closes the connection.
func (r *Reader) Close() error { return r.b.close() }

// Label names the shop (its host and database).
func (r *Reader) Label() string {
	host := r.conn.Host
	if r.conn.Mode == ModeAPI {
		if u, err := url.Parse(r.conn.URL); err == nil {
			host = u.Host
		}
	}
	return host + "/" + r.conn.Database
}

// SourceID is an imported product's source mark (see woo.ImportSourceKey):
// the database and the product's id, the same in both modes.
func (r *Reader) SourceID(id int64) string {
	return fmt.Sprintf("odoo:%s#%d", r.conn.Database, id)
}

// OrderSourceID is an imported order's source mark.
func (r *Reader) OrderSourceID(id int64) string {
	return fmt.Sprintf("odoo:%s#order%d", r.conn.Database, id)
}

// PageSourceID is an imported page's or post's source mark.
func (r *Reader) PageSourceID(kind string, id int64) string {
	return fmt.Sprintf("odoo:%s#%s%d", r.conn.Database, kind, id)
}

// Info reads the shop's name, version and counts.
func (r *Reader) Info(ctx context.Context) (Info, error) {
	in := Info{Mode: r.conn.Mode, Version: r.m.version, Database: r.conn.Database, Name: r.m.name, Currency: r.m.currency,
		Language: r.lang, Languages: r.m.languages, Website: r.m.website}
	if in.Languages == nil {
		in.Languages = []Language{}
	}
	n, err := r.b.counts(ctx, r.m.website)
	if err != nil {
		return in, err
	}
	in.Categories, in.Products, in.Variants, in.Images = n.categories, n.products, n.variants, n.images
	in.Customers, in.Orders, in.Pages, in.Posts = n.customers, n.orders, n.pages, n.posts
	return in, nil
}

// ------------------------------------------------------------- helpers

// money formats a price.
func money(v float64) string {
	return strconv.FormatFloat(math.Round(v*100)/100, 'f', 2, 64)
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// uniqueHandle is a slug not used yet (the id appended on a clash).
func uniqueHandle(seen map[string]bool, slug, name string, id int64) string {
	h := woo.Slugify(slug)
	if h == "" {
		h = woo.Slugify(name)
	}
	if h == "" || seen[h] {
		h = strings.Trim(fmt.Sprintf("%s-%d", h, id), "-")
	}
	seen[h] = true
	return h
}

// image is a record's image address on the website (filename: a readable
// name for the copy).
func (r *Reader) image(model string, id int64, field, filename string) string {
	if r.conn.ImagesURL == "" {
		return ""
	}
	if filename = woo.Slugify(filename); filename == "" {
		filename = "image"
	}
	return fmt.Sprintf("%s/web/image/%s/%d/%s/%s", r.conn.ImagesURL, model, id, field, filename)
}

var srcAttrRe = regexp.MustCompile(`(?i)(\s(?:src|href)\s*=\s*["'])([^"']*)(["'])`)

// absolute makes the links and images of an HTML fragment absolute (the
// website's address).
func (r *Reader) absolute(h string) string {
	base := r.conn.ImagesURL
	if base == "" || h == "" {
		return h
	}
	b, err := url.Parse(base + "/")
	if err != nil {
		return h
	}
	return srcAttrRe.ReplaceAllStringFunc(h, func(m string) string {
		p := srcAttrRe.FindStringSubmatch(m)
		v := strings.TrimSpace(p[2])
		lv := strings.ToLower(v)
		if v == "" || strings.HasPrefix(v, "#") || strings.Contains(v, "://") || strings.HasPrefix(v, "//") ||
			strings.HasPrefix(lv, "mailto:") || strings.HasPrefix(lv, "tel:") || strings.HasPrefix(lv, "data:") {
			return m
		}
		ref, err := url.Parse(v)
		if err != nil {
			return m
		}
		return p[1] + b.ResolveReference(ref).String() + p[3]
	})
}

// textHTML turns plain text (a sale description) into HTML.
func textHTML(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	return strings.ReplaceAll(html.EscapeString(s), "\n", "<br>\n")
}

var tagRe = regexp.MustCompile(`<[^>]*>`)

func stripTags(h string) string {
	return strings.Join(strings.Fields(html.UnescapeString(tagRe.ReplaceAllString(h, " "))), " ")
}

// emptyHTML: an Odoo HTML field left empty ("<p><br></p>").
func emptyHTML(h string) bool {
	return stripTags(h) == "" && !strings.Contains(strings.ToLower(h), "<img")
}

// splitName splits a partner's name: the first word, then the rest.
func splitName(name string) (string, string) {
	f := strings.Fields(name)
	switch len(f) {
	case 0:
		return "", ""
	case 1:
		return f[0], ""
	}
	return f[0], strings.Join(f[1:], " ")
}

// ------------------------------------------------------------- categories

// categories are the website's categories, parents first.
func (r *Reader) categories(ctx context.Context) ([]shopify.Collection, map[int64]string, error) {
	if r.catHandles != nil {
		return r.cats, r.catHandles, nil
	}
	rows, err := r.b.categories(ctx, r.m.website)
	if err != nil {
		return nil, nil, err
	}
	withImage := map[int64]bool{}
	if r.m.website {
		withImage, _ = r.b.withImage(ctx, "product.public.category", "image_1920")
	}
	byParent := map[int64][]catRow{}
	known := map[int64]bool{}
	for _, c := range rows {
		known[c.ID] = true
	}
	for _, c := range rows {
		p := c.Parent
		if !known[p] {
			p = 0
		}
		byParent[p] = append(byParent[p], c)
	}
	seen, handles, out := map[string]bool{}, map[int64]string{}, []shopify.Collection{}
	var walk func(parent int64, parentHandle string, depth int)
	walk = func(parent int64, parentHandle string, depth int) {
		kids := byParent[parent]
		sort.SliceStable(kids, func(i, j int) bool {
			if kids[i].Seq != kids[j].Seq {
				return kids[i].Seq < kids[j].Seq
			}
			return kids[i].ID < kids[j].ID
		})
		for _, c := range kids {
			h := uniqueHandle(seen, c.Name, c.Name, c.ID)
			handles[c.ID] = h
			col := shopify.Collection{Handle: h, Title: c.Name, Parent: parentHandle}
			if !emptyHTML(c.Desc) {
				col.BodyHTML = r.absolute(c.Desc)
			}
			if withImage[c.ID] {
				if src := r.image("product.public.category", c.ID, "image_1920", h); src != "" {
					col.Image = &shopify.ImageRef{Src: src, Alt: c.Name, Optional: true}
				}
			}
			out = append(out, col)
			if depth < 20 {
				walk(c.ID, h, depth+1)
			}
		}
	}
	walk(0, "", 0)
	r.cats, r.catHandles = out, handles
	return out, handles, nil
}

// Collections are the website's categories, parents first.
func (r *Reader) Collections(ctx context.Context) ([]shopify.Collection, error) {
	cols, _, err := r.categories(ctx)
	return cols, err
}

// ------------------------------------------------------------- products

// catalog is everything the products are built from.
type catalog struct {
	tags            map[int64]string
	taxes           map[int64]taxRow
	attrs           map[int64]attrRow
	values          map[int64]valueRow
	ptavs           map[int64]ptavRow
	lines           map[int64][]lineRow    // by template
	variants        map[int64][]variantRow // by template
	qty             map[int64]float64
	images          map[int64][]imageRow // by template
	tmplImage       map[int64]bool
	variantImage    map[int64]bool
	productImageSet map[int64]bool
}

func (r *Reader) catalog(ctx context.Context) (*catalog, error) {
	c := &catalog{lines: map[int64][]lineRow{}, variants: map[int64][]variantRow{}, images: map[int64][]imageRow{}}
	var err error
	if c.tags, err = r.b.tags(ctx); err != nil {
		return nil, fmt.Errorf("tags: %w", err)
	}
	if c.taxes, err = r.b.taxes(ctx); err != nil {
		return nil, fmt.Errorf("taxes: %w", err)
	}
	if c.attrs, err = r.b.attributes(ctx); err != nil {
		return nil, fmt.Errorf("attributes: %w", err)
	}
	if c.values, err = r.b.values(ctx); err != nil {
		return nil, fmt.Errorf("attribute values: %w", err)
	}
	if c.ptavs, err = r.b.ptavs(ctx); err != nil {
		return nil, fmt.Errorf("attribute values: %w", err)
	}
	lines, err := r.b.lines(ctx)
	if err != nil {
		return nil, fmt.Errorf("attribute lines: %w", err)
	}
	for _, l := range lines {
		c.lines[l.Tmpl] = append(c.lines[l.Tmpl], l)
	}
	for t := range c.lines {
		ls := c.lines[t]
		sort.SliceStable(ls, func(i, j int) bool {
			if ls[i].Seq != ls[j].Seq {
				return ls[i].Seq < ls[j].Seq
			}
			return ls[i].ID < ls[j].ID
		})
	}
	vs, err := r.b.variants(ctx)
	if err != nil {
		return nil, fmt.Errorf("variants: %w", err)
	}
	for _, v := range vs {
		c.variants[v.Tmpl] = append(c.variants[v.Tmpl], v)
	}
	if c.qty, err = r.b.quantities(ctx); err != nil {
		return nil, fmt.Errorf("stock: %w", err)
	}
	if r.m.website {
		imgs, err := r.b.productImages(ctx)
		if err != nil {
			return nil, fmt.Errorf("images: %w", err)
		}
		for _, im := range imgs {
			c.images[im.Tmpl] = append(c.images[im.Tmpl], im)
		}
		c.productImageSet, _ = r.b.withImage(ctx, "product.image", "image_1920")
	}
	c.tmplImage, _ = r.b.withImage(ctx, "product.template", "image_1920")
	c.variantImage, _ = r.b.withImage(ctx, "product.product", "image_variant_1920")
	return c, nil
}

// Products streams the products (in the chosen language).
func (r *Reader) Products(ctx context.Context, fn func(shopify.Product) error) error {
	_, catHandles, err := r.categories(ctx)
	if err != nil {
		return err
	}
	c, err := r.catalog(ctx)
	if err != nil {
		return err
	}
	tmpls, err := r.b.templates(ctx, r.m.website)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, t := range tmpls {
		if err := ctx.Err(); err != nil {
			return err
		}
		if len(c.variants[t.ID]) == 0 {
			continue // no active variant: not sellable
		}
		if err := fn(r.product(t, c, catHandles, seen)); err != nil {
			return err
		}
	}
	return nil
}

// option is a product option (an attribute with variants and several
// values on the product).
type option struct {
	attr int64
	name string
}

// options are a template's options in their order, and its features (an
// attribute with one value, or that creates no variant).
func (r *Reader) options(t int64, c *catalog) ([]option, []shopify.Feature) {
	var opts []option
	var feats []shopify.Feature
	for _, l := range c.lines[t] {
		a, ok := c.attrs[l.Attr]
		if !ok {
			continue
		}
		vals := append([]int64(nil), l.Values...)
		sort.SliceStable(vals, func(i, j int) bool {
			vi, vj := c.values[vals[i]], c.values[vals[j]]
			if vi.Seq != vj.Seq {
				return vi.Seq < vj.Seq
			}
			return vals[i] < vals[j]
		})
		if !a.NoVariant && len(vals) > 1 {
			opts = append(opts, option{attr: a.ID, name: a.Name})
			continue
		}
		f := shopify.Feature{Name: a.Name}
		for _, v := range vals {
			if n := strings.TrimSpace(c.values[v].Name); n != "" {
				f.Values = append(f.Values, n)
			}
		}
		if len(f.Values) > 0 {
			feats = append(feats, f)
		}
	}
	return opts, feats
}

// optionValues are a variant's values for the template's options, and its
// price extra.
func optionValues(v variantRow, opts []option, c *catalog) ([]string, float64) {
	byAttr := map[int64]string{}
	extra := 0.0
	for _, id := range v.PTAVs {
		p, ok := c.ptavs[id]
		if !ok {
			continue
		}
		extra += p.Extra
		byAttr[p.Attr] = c.values[p.Value].Name
	}
	out := make([]string, len(opts))
	for i, o := range opts {
		out[i] = byAttr[o.attr]
	}
	return out, extra
}

// tax is a template's sale tax (the first percentage one).
func tax(t tmplRow, c *catalog) (float64, bool, bool) {
	for _, id := range t.Taxes {
		if tx, ok := c.taxes[id]; ok && tx.Percent {
			return tx.Amount, tx.Included, true
		}
	}
	return 0, false, len(t.Taxes) > 0
}

func (r *Reader) product(t tmplRow, c *catalog, catHandles map[int64]string, seen map[string]bool) shopify.Product {
	handle := uniqueHandle(seen, t.Slug, t.Name, t.ID)
	p := shopify.Product{SourceID: r.SourceID(t.ID), Handle: handle, Title: t.Name, SEOTitle: t.MetaTitle, SEODescription: t.MetaDesc,
		Status: "draft"}
	if t.SaleOK && (t.Published || !r.m.website) {
		p.Status = "active"
	}
	if !emptyHTML(t.Desc) {
		p.BodyHTML = r.absolute(t.Desc)
	}
	p.ShortHTML = textHTML(t.Short)
	for _, id := range t.Categs {
		if h, ok := catHandles[id]; ok {
			p.Collections = append(p.Collections, shopify.Collection{Handle: h})
		}
	}
	for _, id := range t.Tags {
		if n := strings.TrimSpace(c.tags[id]); n != "" {
			p.Tags = append(p.Tags, n)
		}
	}
	// images: the main one, then the extra ones (website)
	if c.tmplImage[t.ID] {
		if src := r.image("product.template", t.ID, "image_1920", handle); src != "" {
			p.Images = append(p.Images, shopify.ImageRef{Src: src, Alt: t.Name})
		}
	}
	extra := c.images[t.ID]
	sort.SliceStable(extra, func(i, j int) bool {
		if extra[i].Seq != extra[j].Seq {
			return extra[i].Seq < extra[j].Seq
		}
		return extra[i].ID < extra[j].ID
	})
	for _, im := range extra {
		if !c.productImageSet[im.ID] {
			continue
		}
		if src := r.image("product.image", im.ID, "image_1920", handle+"-"+strconv.FormatInt(im.ID, 10)); src != "" {
			p.Images = append(p.Images, shopify.ImageRef{Src: src, Alt: strings.TrimSpace(im.Name)})
		}
	}
	rate, included, taxable := tax(t, c)
	price := func(x float64) float64 { // the WooCommerce price of an Odoo one
		excl := x
		if included && rate > 0 {
			excl = x / (1 + rate/100)
		}
		if r.IncludeTax {
			return excl * (1 + rate/100)
		}
		return excl
	}
	grams := func(w float64) float64 {
		if r.m.weightLbs {
			return w * 453.59237
		}
		return w * 1000
	}
	variant := func(v variantRow, extra float64) shopify.Variant {
		out := shopify.Variant{SKU: strings.TrimSpace(v.Code), Barcode: strings.TrimSpace(v.Barcode), Taxable: taxable, Shipping: !t.Service,
			Grams: grams(v.Weight), Tracked: t.Storable, Continue: t.AllowOOS}
		base := t.Price + extra
		out.Price = money(price(base))
		if t.Compare > t.Price+0.0049 {
			out.CompareAt = money(price(t.Compare + extra))
		}
		if t.Storable {
			q := int64(math.Floor(c.qty[v.ID] + 1e-9))
			out.Qty = &q
		}
		if c.variantImage[v.ID] {
			out.Image = r.image("product.product", v.ID, "image_variant_1920", handle+"-v"+strconv.FormatInt(v.ID, 10))
		}
		return out
	}
	opts, feats := r.options(t.ID, c)
	p.Features = feats
	vs := c.variants[t.ID]
	if len(opts) == 0 {
		v := variant(vs[0], 0)
		v.Image = ""
		p.Variants = []shopify.Variant{v}
		return p
	}
	for _, o := range opts {
		p.Options = append(p.Options, o.name)
	}
	// a SKU used twice (Odoo allows it, WooCommerce doesn't) is dropped
	skus := map[string]int{}
	for _, v := range vs {
		skus[strings.TrimSpace(v.Code)]++
	}
	for _, v := range vs {
		vals, extra := optionValues(v, opts, c)
		out := variant(v, extra)
		if skus[out.SKU] > 1 {
			out.SKU = ""
		}
		out.Options = vals
		p.Variants = append(p.Variants, out)
	}
	return p
}

// variantRefs maps every variant to its template and option values (the
// order lines).
func (r *Reader) variantRefs(ctx context.Context) (map[int64]variantRef, error) {
	if r.variantInfo != nil {
		return r.variantInfo, nil
	}
	c, err := r.catalog(ctx)
	if err != nil {
		return nil, err
	}
	out := map[int64]variantRef{}
	for t, vs := range c.variants {
		opts, _ := r.options(t, c)
		for _, v := range vs {
			vals, _ := optionValues(v, opts, c)
			if len(opts) == 0 {
				vals = nil
			}
			out[v.ID] = variantRef{tmpl: t, sku: strings.TrimSpace(v.Code), options: vals}
		}
	}
	r.variantInfo = out
	return out, nil
}

// ------------------------------------------------------------- customers

// Customers streams the customers (partners with a sale, an email, not the
// shop's own users), once per email.
func (r *Reader) Customers(ctx context.Context, fn func(shopify.Customer) error) error {
	rows, err := r.b.partners(ctx, nil)
	if err != nil {
		return err
	}
	tags, _ := r.b.partnerTags(ctx)
	seen := map[string]bool{}
	for _, p := range rows {
		if err := ctx.Err(); err != nil {
			return err
		}
		email := strings.ToLower(strings.TrimSpace(p.Email))
		if email == "" || seen[email] || !strings.Contains(email, "@") {
			continue
		}
		seen[email] = true
		first, last := splitName(p.Name)
		cu := shopify.Customer{Email: email, FirstName: first, LastName: last, Company: p.Company, Address1: p.Street, Address2: p.Street2,
			City: p.City, Province: p.State, Country: p.Country, Zip: p.Zip, Phone: p.Phone, Note: stripTags(p.Comment)}
		if cu.Phone == "" {
			cu.Phone = p.Mobile
		}
		for _, id := range p.Tags {
			if n := strings.TrimSpace(tags[id]); n != "" {
				cu.Tags = append(cu.Tags, n)
			}
		}
		if err := fn(cu); err != nil {
			return err
		}
	}
	return nil
}

var odooSlugRe = regexp.MustCompile(`^(.*)-(\d+)$`)

// ResolveOnly turns the Odoo addresses of a product list ("/shop/desk-9",
// "desk-9") into the handles the import gives those products; anything
// else is kept as is.
func (r *Reader) ResolveOnly(ctx context.Context, only []string) []string {
	if len(only) == 0 {
		return only
	}
	tmpls, err := r.b.templates(ctx, r.m.website)
	if err != nil {
		return only
	}
	seen, handles := map[string]bool{}, map[int64]string{}
	for _, t := range tmpls {
		handles[t.ID] = uniqueHandle(seen, t.Slug, t.Name, t.ID)
	}
	out := []string{}
	for _, v := range only {
		for _, h := range strings.FieldsFunc(v, func(c rune) bool { return c == ',' || c == '\n' || c == ' ' || c == '\t' || c == ';' }) {
			seg := h
			if i := strings.IndexAny(seg, "?#"); i >= 0 {
				seg = seg[:i]
			}
			seg = strings.Trim(seg, "/")
			if i := strings.LastIndex(seg, "/"); i >= 0 {
				seg = seg[i+1:]
			}
			if m := odooSlugRe.FindStringSubmatch(seg); m != nil {
				if id, err := strconv.ParseInt(m[2], 10, 64); err == nil && handles[id] != "" && !seen[strings.ToLower(seg)] {
					h = handles[id]
				}
			}
			out = append(out, h)
		}
	}
	return out
}

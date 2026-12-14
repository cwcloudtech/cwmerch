// Package prestashop reads a PrestaShop shop (1.6, 1.7, 8, 9) straight from
// its MySQL / MariaDB database - categories, products with their
// combinations, features, tags, images, stock and current promotions,
// customers with their address, past orders (orders.go), pages and blog
// posts (pages.go) - into the import model of package shopify,
// whose importer writes them to WooCommerce (the same rules as a Shopify
// import: a product found again by its slug or SKU is updated, an identical
// one left as is, an existing customer account never modified). The
// database is only read (SELECT); the images are downloaded from the shop's
// address (img/p/..., img/c/...).
package prestashop

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"net"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"cwmerch-api/internal/shopify"

	"github.com/go-sql-driver/mysql"
)

// Conn is how to reach a PrestaShop database and its images.
type Conn struct {
	Host     string `json:"host"`
	Port     int    `json:"port,omitempty"` // 3306 by default
	Database string `json:"database"`
	User     string `json:"user"`
	Password string `json:"password,omitempty"`
	// Prefix is the tables' prefix (_DB_PREFIX_), "ps_" by default
	Prefix string `json:"prefix,omitempty"`
	// TLS: "" (none), "true" (verified), "skip-verify", "preferred"
	TLS string `json:"tls,omitempty"`
	// ImagesURL is the shop's address, where its images are downloaded
	// from (https://www.my-shop.com: img/p/1/2/12.jpg...)
	ImagesURL string `json:"imagesUrl"`
	// Language is the iso code of the language to import (the shop's
	// default one when empty), Shop the shop's id (multistore; the default
	// one when 0)
	Language string `json:"language,omitempty"`
	Shop     int    `json:"shop,omitempty"`
}

// Errors of a connection's settings (the caller's fault: a 400).
var (
	ErrSettings   = errors.New("invalid PrestaShop connection")
	ErrNotPresta  = errors.New("no PrestaShop tables with this prefix in this database")
	ErrConnection = errors.New("the PrestaShop database could not be reached")
)

var prefixRe = regexp.MustCompile(`^[A-Za-z0-9_]{0,32}$`)

// Clean checks and completes the settings.
func (c *Conn) Clean() error {
	c.Host, c.Database, c.User = strings.TrimSpace(c.Host), strings.TrimSpace(c.Database), strings.TrimSpace(c.User)
	c.Prefix, c.Language, c.ImagesURL = strings.TrimSpace(c.Prefix), strings.ToLower(strings.TrimSpace(c.Language)), strings.TrimRight(strings.TrimSpace(c.ImagesURL), "/")
	if c.Prefix == "" {
		c.Prefix = "ps_"
	}
	if c.Port == 0 {
		c.Port = 3306
	}
	switch {
	case c.Host == "" || strings.ContainsAny(c.Host, "/ "):
		return fmt.Errorf("%w: host", ErrSettings)
	case c.Port < 1 || c.Port > 65535:
		return fmt.Errorf("%w: port", ErrSettings)
	case c.Database == "" || c.User == "":
		return fmt.Errorf("%w: database and user are required", ErrSettings)
	case !prefixRe.MatchString(c.Prefix):
		return fmt.Errorf("%w: table prefix (letters, digits and _)", ErrSettings)
	}
	switch c.TLS {
	case "", "false", "true", "skip-verify", "preferred":
	default:
		return fmt.Errorf("%w: tls", ErrSettings)
	}
	if c.ImagesURL != "" {
		u, err := url.Parse(c.ImagesURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("%w: images address (http or https)", ErrSettings)
		}
	}
	return nil
}

// Reader reads one PrestaShop database.
type Reader struct {
	db   *sql.DB
	conn Conn
	// IncludeTax: the prices are written with their tax (WooCommerce's
	// "prices entered with tax")
	IncludeTax bool

	lang, shop, homeCat, rootCat, country, currency int64
	langISO                                         string
	weightUnit                                      string
	stockManaged, orderOutOfStock                   bool
	taxRates                                        map[int64]float64
}

// Open connects (10 s) and reads the shop's settings.
func Open(ctx context.Context, c Conn) (*Reader, error) {
	if err := c.Clean(); err != nil {
		return nil, err
	}
	mc := mysql.NewConfig()
	mc.User, mc.Passwd, mc.Net, mc.Addr, mc.DBName = c.User, c.Password, "tcp", net.JoinHostPort(c.Host, strconv.Itoa(c.Port)), c.Database
	mc.Timeout, mc.ReadTimeout, mc.WriteTimeout = 10*time.Second, 2*time.Minute, 30*time.Second
	mc.AllowNativePasswords = true
	if err := mc.Apply(mysql.Charset("utf8mb4", "")); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSettings, err)
	}
	if c.TLS != "" && c.TLS != "false" {
		mc.TLSConfig = c.TLS
	}
	connector, err := mysql.NewConnector(mc)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSettings, err)
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(2)
	db.SetConnMaxLifetime(5 * time.Minute)
	pctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := db.PingContext(pctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("%w: %v", ErrConnection, cleanErr(err, c.Password))
	}
	r := &Reader{db: db, conn: c}
	if err := r.settings(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return r, nil
}

// cleanErr keeps the password out of an error message.
func cleanErr(err error, password string) string {
	msg := err.Error()
	if password != "" {
		msg = strings.ReplaceAll(msg, password, "****")
	}
	return msg
}

// Label names the shop: host/database (its prefix when not ps_; its shop
// id in a multistore).
func (r *Reader) Label() string {
	l := r.conn.Host + "/" + r.conn.Database
	if r.conn.Prefix != "ps_" {
		l += "/" + r.conn.Prefix
	}
	if r.shop > 1 {
		l += fmt.Sprintf("@%d", r.shop)
	}
	return l
}

// SourceID is an imported product's source mark (see woo.ImportSourceKey).
func (r *Reader) SourceID(id int64) string {
	return fmt.Sprintf("prestashop:%s#%d", r.Label(), id)
}

// Close closes the connection.
func (r *Reader) Close() error { return r.db.Close() }

// t is a table's name with the prefix.
func (r *Reader) t(name string) string { return "`" + r.conn.Prefix + name + "`" }

// config is a PS_ setting (the shop's own value, else the global one).
func (r *Reader) config(ctx context.Context, name string) string {
	var v sql.NullString
	_ = r.db.QueryRowContext(ctx, `SELECT value FROM `+r.t("configuration")+` WHERE name = ? AND (id_shop IS NULL OR id_shop = 0 OR id_shop = ?)
		ORDER BY COALESCE(id_shop, 0) DESC LIMIT 1`, name, r.shop).Scan(&v)
	return v.String
}

func (r *Reader) configInt(ctx context.Context, name string, def int64) int64 {
	if n, err := strconv.ParseInt(r.config(ctx, name), 10, 64); err == nil && n > 0 {
		return n
	}
	return def
}

func (r *Reader) settings(ctx context.Context) error {
	var n int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+r.t("configuration")+` WHERE name = 'PS_LANG_DEFAULT'`).Scan(&n); err != nil || n == 0 {
		if err != nil && !isMissingTable(err) {
			return fmt.Errorf("%w: %v", ErrConnection, cleanErr(err, r.conn.Password))
		}
		return ErrNotPresta
	}
	r.shop = int64(r.conn.Shop)
	if r.shop == 0 {
		r.shop = r.configInt(ctx, "PS_SHOP_DEFAULT", 1)
	}
	r.lang = r.configInt(ctx, "PS_LANG_DEFAULT", 1)
	if r.conn.Language != "" {
		var id int64
		if err := r.db.QueryRowContext(ctx, `SELECT id_lang FROM `+r.t("lang")+` WHERE LOWER(iso_code) = ?`, r.conn.Language).Scan(&id); err != nil {
			return fmt.Errorf("%w: unknown language %q", ErrSettings, r.conn.Language)
		}
		r.lang = id
	}
	_ = r.db.QueryRowContext(ctx, `SELECT LOWER(iso_code) FROM `+r.t("lang")+` WHERE id_lang = ?`, r.lang).Scan(&r.langISO)
	r.homeCat, r.rootCat = r.configInt(ctx, "PS_HOME_CATEGORY", 2), r.configInt(ctx, "PS_ROOT_CATEGORY", 1)
	r.country, r.currency = r.configInt(ctx, "PS_COUNTRY_DEFAULT", 0), r.configInt(ctx, "PS_CURRENCY_DEFAULT", 0)
	r.weightUnit = strings.ToLower(strings.TrimSpace(r.config(ctx, "PS_WEIGHT_UNIT")))
	r.stockManaged = r.config(ctx, "PS_STOCK_MANAGEMENT") != "0"
	r.orderOutOfStock = r.config(ctx, "PS_ORDER_OUT_OF_STOCK") == "1"
	r.taxRates = map[int64]float64{}
	rows, err := r.db.QueryContext(ctx, `SELECT tr.id_tax_rules_group, t.rate FROM `+r.t("tax_rule")+` tr JOIN `+r.t("tax")+` t ON t.id_tax = tr.id_tax
		WHERE tr.id_country = ? AND tr.id_state = 0 AND t.active = 1 AND t.deleted = 0 ORDER BY tr.id_tax_rule`, r.country)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var g int64
			var rate float64
			if rows.Scan(&g, &rate) == nil {
				if _, ok := r.taxRates[g]; !ok {
					r.taxRates[g] = rate
				}
			}
		}
	}
	return nil
}

// isMissingTable tells MySQL's "table doesn't exist" (1146).
func isMissingTable(err error) bool {
	var me *mysql.MySQLError
	return errors.As(err, &me) && me.Number == 1146
}

// Language is one of the shop's languages.
type Language struct {
	ISO     string `json:"iso"`
	Name    string `json:"name"`
	Active  bool   `json:"active"`
	Default bool   `json:"default"`
}

// Info is what a connection test shows.
type Info struct {
	Version      string     `json:"version"`
	Name         string     `json:"name"`
	Currency     string     `json:"currency"`
	Language     string     `json:"language"` // the one imported
	Languages    []Language `json:"languages"`
	Shop         int64      `json:"shop"`
	Shops        int64      `json:"shops"`
	Categories   int64      `json:"categories"`
	Products     int64      `json:"products"`
	Combinations int64      `json:"combinations"`
	Images       int64      `json:"images"`
	Customers    int64      `json:"customers"`
	// BcryptPasswords: customers whose password cwmerch keeps (1.7+)
	BcryptPasswords int64 `json:"bcryptPasswords"`
	Orders          int64 `json:"orders"`
	// Pages: the CMS pages and blog posts; Blogs the blog modules found
	Pages int64    `json:"pages"`
	Blogs []string `json:"blogs"`
}

// Info reads the shop's name, version and counts.
func (r *Reader) Info(ctx context.Context) (Info, error) {
	in := Info{Version: r.config(ctx, "PS_VERSION_DB"), Name: r.config(ctx, "PS_SHOP_NAME"), Shop: r.shop, Languages: []Language{}}
	_ = r.db.QueryRowContext(ctx, `SELECT iso_code FROM `+r.t("currency")+` WHERE id_currency = ?`, r.currency).Scan(&in.Currency)
	rows, err := r.db.QueryContext(ctx, `SELECT id_lang, LOWER(iso_code), name, active FROM `+r.t("lang")+` ORDER BY id_lang`)
	if err != nil {
		return in, fmt.Errorf("%w: %v", ErrConnection, cleanErr(err, r.conn.Password))
	}
	defaultLang := r.configInt(ctx, "PS_LANG_DEFAULT", 1)
	for rows.Next() {
		var id int64
		var l Language
		if rows.Scan(&id, &l.ISO, &l.Name, &l.Active) == nil {
			l.Default = id == defaultLang
			if id == r.lang {
				in.Language = l.ISO
			}
			in.Languages = append(in.Languages, l)
		}
	}
	rows.Close()
	counts := []struct {
		dst   *int64
		query string
		args  []any
	}{
		{&in.Shops, `SELECT COUNT(*) FROM ` + r.t("shop"), nil},
		{&in.Categories, `SELECT COUNT(*) FROM ` + r.t("category") + ` WHERE id_category NOT IN (?, ?)`, []any{r.rootCat, r.homeCat}},
		{&in.Products, `SELECT COUNT(*) FROM ` + r.t("product_shop") + ` WHERE id_shop = ?`, []any{r.shop}},
		{&in.Combinations, `SELECT COUNT(*) FROM ` + r.t("product_attribute_shop") + ` WHERE id_shop = ?`, []any{r.shop}},
		{&in.Images, `SELECT COUNT(*) FROM ` + r.t("image") + ` i JOIN ` + r.t("product_shop") + ` ps ON ps.id_product = i.id_product AND ps.id_shop = ?`, []any{r.shop}},
		{&in.Customers, `SELECT COUNT(*) FROM ` + r.t("customer") + ` WHERE deleted = 0`, nil},
		{&in.BcryptPasswords, `SELECT COUNT(*) FROM ` + r.t("customer") + ` WHERE deleted = 0 AND passwd LIKE '$2%'`, nil},
		{&in.Orders, `SELECT COUNT(*) FROM ` + r.t("orders") + ` WHERE id_shop = ?`, []any{r.shop}},
	}
	for _, c := range counts {
		if err := r.db.QueryRowContext(ctx, c.query, c.args...).Scan(c.dst); err != nil && !isMissingTable(err) {
			return in, fmt.Errorf("%w: %v", ErrConnection, cleanErr(err, r.conn.Password))
		}
	}
	if in.Shops == 0 {
		in.Shops = 1
	}
	in.Pages, in.Blogs = r.PageCount(ctx), r.Blogs(ctx)
	return in, nil
}

// ------------------------------------------------------------- categories

// imageDirs is PrestaShop's image path: 123 → 1/2/3.
func imageDirs(id int64) string {
	s := strconv.FormatInt(id, 10)
	return strings.Join(strings.Split(s, ""), "/")
}

func (r *Reader) productImage(id int64) string {
	if r.conn.ImagesURL == "" {
		return ""
	}
	return fmt.Sprintf("%s/img/p/%s/%d.jpg", r.conn.ImagesURL, imageDirs(id), id)
}

// uniqueHandle is a slug not used yet (a second one gets "-<id>").
func uniqueHandle(seen map[string]bool, slug, name string, id int64) string {
	h := strings.TrimSpace(slug)
	if h == "" {
		h = name
	}
	if h == "" || seen[strings.ToLower(h)] {
		h = fmt.Sprintf("%s-%d", strings.TrimSuffix(h, "-"), id)
	}
	seen[strings.ToLower(h)] = true
	return strings.TrimPrefix(h, "-")
}

// categoryHandles are the categories' handles by id (the same ones in
// Collections and the products' categories).
func (r *Reader) categories(ctx context.Context) ([]shopify.Collection, map[int64]string, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT c.id_category, c.id_parent, COALESCE(cl.name, ''), COALESCE(cl.link_rewrite, ''), COALESCE(cl.description, '')
		FROM `+r.t("category")+` c LEFT JOIN `+r.t("category_lang")+` cl ON cl.id_category = c.id_category AND cl.id_lang = ? AND cl.id_shop = ?
		WHERE c.id_category NOT IN (?, ?) ORDER BY c.level_depth, c.id_parent, c.position, c.id_category`, r.lang, r.shop, r.rootCat, r.homeCat)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	cols, handles, seen := []shopify.Collection{}, map[int64]string{}, map[string]bool{}
	for rows.Next() {
		var id, parent int64
		var name, slug, desc string
		if err := rows.Scan(&id, &parent, &name, &slug, &desc); err != nil {
			return nil, nil, err
		}
		if strings.TrimSpace(name) == "" {
			continue // not in this language / shop
		}
		col := shopify.Collection{Handle: uniqueHandle(seen, slug, name, id), Title: name, BodyHTML: desc}
		handles[id] = col.Handle
		if p, ok := handles[parent]; ok && parent != r.homeCat && parent != r.rootCat {
			col.Parent = p
		}
		if r.conn.ImagesURL != "" {
			col.Image = &shopify.ImageRef{Src: fmt.Sprintf("%s/img/c/%d.jpg", r.conn.ImagesURL, id), Alt: name, Optional: true}
		}
		cols = append(cols, col)
	}
	return cols, handles, rows.Err()
}

// Collections are the categories, parents first (the root and home
// categories left out: their children are at the top).
func (r *Reader) Collections(ctx context.Context) ([]shopify.Collection, error) {
	cols, _, err := r.categories(ctx)
	return cols, err
}

// --------------------------------------------------------------- products

// grams converts a weight in the shop's unit.
func (r *Reader) grams(w float64) float64 {
	switch r.weightUnit {
	case "g", "gr":
		return w
	case "lb", "lbs":
		return w * 453.59237
	case "oz":
		return w * 28.349523
	default: // kg
		return w * 1000
	}
}

// money formats a price.
func money(v float64) string {
	return strconv.FormatFloat(math.Round(v*100)/100, 'f', 2, 64)
}

// specific is a current promotion (ps_specific_price) of a product or one of
// its combinations.
type specific struct {
	attr      int64
	price     float64 // a new price (tax excluded), -1: the product's
	reduction float64
	percent   bool
	taxIncl   bool
}

// apply is the price (tax excluded) after the promotion.
func (sp specific) apply(base, rate float64) float64 {
	p := base
	if sp.price >= 0 {
		p = sp.price
	}
	switch {
	case sp.percent:
		p *= 1 - sp.reduction
	case sp.taxIncl:
		p -= sp.reduction / (1 + rate/100)
	default:
		p -= sp.reduction
	}
	return math.Max(p, 0)
}

type productRow struct {
	id, manufacturer, taxGroup, defaultCat  int64
	reference, ean, name, slug, desc, short string
	metaTitle, metaDesc, brand              string
	price, weight                           float64
	active, virtual                         bool
}

// Products streams the products (in the chosen language and shop).
func (r *Reader) Products(ctx context.Context, fn func(shopify.Product) error) error {
	_, catHandles, err := r.categories(ctx)
	if err != nil {
		return err
	}
	rows, err := r.db.QueryContext(ctx, `SELECT p.id_product, p.id_manufacturer, ps.id_tax_rules_group, ps.id_category_default,
		COALESCE(p.reference, ''), COALESCE(p.ean13, ''), COALESCE(pl.name, ''), COALESCE(pl.link_rewrite, ''), COALESCE(pl.description, ''),
		COALESCE(pl.description_short, ''), COALESCE(pl.meta_title, ''), COALESCE(pl.meta_description, ''), COALESCE(m.name, ''),
		ps.price, p.weight, ps.active, p.is_virtual
		FROM `+r.t("product")+` p JOIN `+r.t("product_shop")+` ps ON ps.id_product = p.id_product AND ps.id_shop = ?
		LEFT JOIN `+r.t("product_lang")+` pl ON pl.id_product = p.id_product AND pl.id_lang = ? AND pl.id_shop = ?
		LEFT JOIN `+r.t("manufacturer")+` m ON m.id_manufacturer = p.id_manufacturer
		ORDER BY p.id_product`, r.shop, r.lang, r.shop)
	if err != nil {
		return err
	}
	list := []productRow{}
	for rows.Next() {
		var p productRow
		if err := rows.Scan(&p.id, &p.manufacturer, &p.taxGroup, &p.defaultCat, &p.reference, &p.ean, &p.name, &p.slug, &p.desc, &p.short,
			&p.metaTitle, &p.metaDesc, &p.brand, &p.price, &p.weight, &p.active, &p.virtual); err != nil {
			rows.Close()
			return err
		}
		list = append(list, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	// a product that can't be read is reported, the others go on
	seen, failed := map[string]bool{}, []error{}
	for _, row := range list {
		if strings.TrimSpace(row.name) == "" {
			continue
		}
		p, err := r.product(ctx, row, catHandles, seen)
		if err != nil {
			failed = append(failed, fmt.Errorf("product %d (%s): %w", row.id, row.name, err))
			if len(failed) >= 20 || ctx.Err() != nil {
				break
			}
			continue
		}
		if err := fn(p); err != nil {
			return err
		}
	}
	return errors.Join(failed...)
}

// strings0 runs a one-column query.
func (r *Reader) strings0(ctx context.Context, query string, args ...any) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *Reader) product(ctx context.Context, row productRow, catHandles map[int64]string, seen map[string]bool) (shopify.Product, error) {
	rate := r.taxRates[row.taxGroup]
	p := shopify.Product{SourceID: r.SourceID(row.id), Handle: uniqueHandle(seen, row.slug, row.name, row.id), Title: row.name, BodyHTML: row.desc, ShortHTML: row.short,
		Vendor: row.brand, Status: map[bool]string{true: "active", false: "draft"}[row.active], SEOTitle: row.metaTitle, SEODescription: row.metaDesc}
	// categories (the default one first)
	ids, err := r.strings0(ctx, `SELECT CAST(id_category AS CHAR) FROM `+r.t("category_product")+` WHERE id_product = ?
		ORDER BY id_category = ? DESC, position`, row.id, row.defaultCat)
	if err != nil {
		return p, err
	}
	for _, s := range ids {
		id, _ := strconv.ParseInt(s, 10, 64)
		if h, ok := catHandles[id]; ok {
			p.Collections = append(p.Collections, shopify.Collection{Handle: h})
		}
	}
	// tags
	if p.Tags, err = r.strings0(ctx, `SELECT t.name FROM `+r.t("product_tag")+` pt JOIN `+r.t("tag")+` t ON t.id_tag = pt.id_tag
		WHERE pt.id_product = ? AND t.id_lang = ? ORDER BY t.name`, row.id, r.lang); err != nil && !isMissingTable(err) {
		return p, err
	}
	// features
	if err := r.features(ctx, &p, row.id); err != nil {
		return p, err
	}
	// images: the cover first, then by position
	imgRows, err := r.db.QueryContext(ctx, `SELECT i.id_image, COALESCE(il.legend, '') FROM `+r.t("image")+` i
		LEFT JOIN `+r.t("image_lang")+` il ON il.id_image = i.id_image AND il.id_lang = ?
		WHERE i.id_product = ? ORDER BY COALESCE(i.cover, 0) DESC, i.position, i.id_image`, r.lang, row.id)
	if err != nil {
		return p, err
	}
	for imgRows.Next() {
		var id int64
		var legend string
		if err := imgRows.Scan(&id, &legend); err != nil {
			imgRows.Close()
			return p, err
		}
		if src := r.productImage(id); src != "" {
			p.Images = append(p.Images, shopify.ImageRef{Src: src, Alt: legend})
		}
	}
	imgRows.Close()
	// stock (per combination; 0 = the product)
	stock, continues, err := r.stock(ctx, row.id)
	if err != nil {
		return p, err
	}
	specifics, err := r.specifics(ctx, row.id)
	if err != nil {
		return p, err
	}
	variant := func(attr int64, base, grams float64, sku string) shopify.Variant {
		v := shopify.Variant{SKU: sku, Taxable: row.taxGroup != 0, Shipping: !row.virtual, Grams: r.grams(grams), Tracked: r.stockManaged}
		withTax := func(x float64) float64 {
			if r.IncludeTax {
				return x * (1 + rate/100)
			}
			return x
		}
		v.Price = money(withTax(base))
		sp, ok := specifics[attr]
		if !ok {
			sp, ok = specifics[0]
		}
		if ok {
			if sale := sp.apply(base, rate); sale < base-0.0049 {
				v.CompareAt, v.Price = money(withTax(base)), money(withTax(sale))
			}
		}
		if q, found := stock[attr]; found {
			v.Qty = &q
		}
		v.Continue = continues[attr]
		return v
	}
	combos, err := r.combinations(ctx, row.id)
	if err != nil {
		return p, err
	}
	if len(combos.list) == 0 {
		p.Variants = []shopify.Variant{variant(0, row.price, row.weight, row.reference)}
		return p, nil
	}
	p.Options = combos.groups
	// a combination's reference is its SKU unless it is the product's or
	// another combination's (PrestaShop allows it, WooCommerce doesn't)
	refs := map[string]int{}
	for _, c := range combos.list {
		refs[strings.TrimSpace(c.reference)]++
	}
	for _, c := range combos.list {
		sku := strings.TrimSpace(c.reference)
		if sku == strings.TrimSpace(row.reference) || refs[sku] > 1 {
			sku = ""
		}
		v := variant(c.id, row.price+c.price, row.weight+c.weight, sku)
		v.Options = c.values
		if c.image != 0 {
			v.Image = r.productImage(c.image)
		}
		p.Variants = append(p.Variants, v)
	}
	return p, nil
}

func (r *Reader) features(ctx context.Context, p *shopify.Product, id int64) error {
	rows, err := r.db.QueryContext(ctx, `SELECT fl.name, fvl.value FROM `+r.t("feature_product")+` fp
		JOIN `+r.t("feature_lang")+` fl ON fl.id_feature = fp.id_feature AND fl.id_lang = ?
		JOIN `+r.t("feature_value_lang")+` fvl ON fvl.id_feature_value = fp.id_feature_value AND fvl.id_lang = ?
		LEFT JOIN `+r.t("feature")+` f ON f.id_feature = fp.id_feature
		WHERE fp.id_product = ? ORDER BY COALESCE(f.position, 0), fp.id_feature, fp.id_feature_value`, r.lang, r.lang, id)
	if err != nil {
		if isMissingTable(err) {
			return nil
		}
		return err
	}
	defer rows.Close()
	index := map[string]int{}
	for rows.Next() {
		var name, value string
		if err := rows.Scan(&name, &value); err != nil {
			return err
		}
		name, value = strings.TrimSpace(name), strings.TrimSpace(value)
		if name == "" || value == "" {
			continue
		}
		i, ok := index[name]
		if !ok {
			i = len(p.Features)
			index[name] = i
			p.Features = append(p.Features, shopify.Feature{Name: name})
		}
		p.Features[i].Values = append(p.Features[i].Values, value)
	}
	return rows.Err()
}

// stock is the quantity and "sell when out of stock" per combination.
func (r *Reader) stock(ctx context.Context, id int64) (map[int64]int64, map[int64]bool, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id_product_attribute, quantity, out_of_stock FROM `+r.t("stock_available")+`
		WHERE id_product = ? AND id_shop IN (0, ?) ORDER BY id_shop`, id, r.shop)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	qty, cont := map[int64]int64{}, map[int64]bool{}
	for rows.Next() {
		var attr, q, oos int64
		if err := rows.Scan(&attr, &q, &oos); err != nil {
			return nil, nil, err
		}
		// the shop's own row (listed last) wins over the shared one
		qty[attr] = q
		cont[attr] = oos == 1 || (oos == 2 && r.orderOutOfStock)
	}
	return qty, cont, rows.Err()
}

// specifics are the product's current promotions for everybody (no customer,
// group, country or currency of their own, from 1 unit), by combination
// (0: the whole product); the most recent wins.
func (r *Reader) specifics(ctx context.Context, id int64) (map[int64]specific, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id_product_attribute, price, reduction, reduction_type, COALESCE(reduction_tax, 1)
		FROM `+r.t("specific_price")+`
		WHERE id_product = ? AND id_shop IN (0, ?) AND id_customer = 0 AND id_group = 0 AND id_country IN (0, ?) AND id_currency IN (0, ?)
		AND from_quantity <= 1 AND (`+"`from`"+` < '1000-01-01' OR `+"`from`"+` <= NOW())
		AND (`+"`to`"+` < '1000-01-01' OR `+"`to`"+` >= NOW())
		ORDER BY id_specific_price`, id, r.shop, r.country, r.currency)
	if err != nil {
		if isMissingTable(err) {
			return map[int64]specific{}, nil
		}
		return nil, err
	}
	defer rows.Close()
	out := map[int64]specific{}
	for rows.Next() {
		var sp specific
		var kind string
		var taxIncl int64
		if err := rows.Scan(&sp.attr, &sp.price, &sp.reduction, &kind, &taxIncl); err != nil {
			return nil, err
		}
		sp.percent, sp.taxIncl = kind == "percentage", taxIncl == 1
		out[sp.attr] = sp
	}
	return out, rows.Err()
}

type combination struct {
	id, image     int64
	reference     string
	price, weight float64
	values        []string
	isDefault     bool
}

type combinations struct {
	groups []string
	list   []combination
}

// combinations are the product's combinations with their attribute values,
// in the attribute groups' order (the default combination first).
func (r *Reader) combinations(ctx context.Context, id int64) (combinations, error) {
	out := combinations{}
	rows, err := r.db.QueryContext(ctx, `SELECT pa.id_product_attribute, COALESCE(pa.reference, ''), pas.price, pas.weight, COALESCE(pas.default_on, 0),
		COALESCE((SELECT MIN(pai.id_image) FROM `+r.t("product_attribute_image")+` pai WHERE pai.id_product_attribute = pa.id_product_attribute), 0)
		FROM `+r.t("product_attribute")+` pa JOIN `+r.t("product_attribute_shop")+` pas ON pas.id_product_attribute = pa.id_product_attribute AND pas.id_shop = ?
		WHERE pa.id_product = ? ORDER BY COALESCE(pas.default_on, 0) DESC, pa.id_product_attribute`, r.shop, id)
	if err != nil {
		return out, err
	}
	byID := map[int64]int{}
	for rows.Next() {
		var c combination
		if err := rows.Scan(&c.id, &c.reference, &c.price, &c.weight, &c.isDefault, &c.image); err != nil {
			rows.Close()
			return out, err
		}
		byID[c.id] = len(out.list)
		out.list = append(out.list, c)
	}
	rows.Close()
	if len(out.list) == 0 {
		return out, rows.Err()
	}
	vals, err := r.db.QueryContext(ctx, `SELECT pac.id_product_attribute, a.id_attribute_group, COALESCE(NULLIF(agl.public_name, ''), agl.name), al.name,
		COALESCE(ag.position, 0)
		FROM `+r.t("product_attribute_combination")+` pac
		JOIN `+r.t("product_attribute")+` pa ON pa.id_product_attribute = pac.id_product_attribute AND pa.id_product = ?
		JOIN `+r.t("attribute")+` a ON a.id_attribute = pac.id_attribute
		JOIN `+r.t("attribute_lang")+` al ON al.id_attribute = a.id_attribute AND al.id_lang = ?
		JOIN `+r.t("attribute_group_lang")+` agl ON agl.id_attribute_group = a.id_attribute_group AND agl.id_lang = ?
		LEFT JOIN `+r.t("attribute_group")+` ag ON ag.id_attribute_group = a.id_attribute_group`, id, r.lang, r.lang)
	if err != nil {
		return out, err
	}
	defer vals.Close()
	type group struct {
		id, position int64
		name         string
	}
	groups := map[int64]group{}
	values := map[int64]map[int64]string{} // combination → group → value
	for vals.Next() {
		var comb, gid, pos int64
		var gname, value string
		if err := vals.Scan(&comb, &gid, &gname, &value, &pos); err != nil {
			return out, err
		}
		groups[gid] = group{gid, pos, gname}
		if values[comb] == nil {
			values[comb] = map[int64]string{}
		}
		values[comb][gid] = value
	}
	if err := vals.Err(); err != nil {
		return out, err
	}
	order := make([]group, 0, len(groups))
	for _, g := range groups {
		order = append(order, g)
	}
	sort.Slice(order, func(i, j int) bool {
		if order[i].position != order[j].position {
			return order[i].position < order[j].position
		}
		return order[i].id < order[j].id
	})
	for _, g := range order {
		out.groups = append(out.groups, g.name)
	}
	for comb, i := range byID {
		for _, g := range order {
			out.list[i].values = append(out.list[i].values, values[comb][g.id])
		}
	}
	return out, nil
}

// -------------------------------------------------------------- customers

// Customers streams the customers (accounts first, then guests) with their
// last address; a 1.7+ password hash (bcrypt) is kept.
func (r *Reader) Customers(ctx context.Context, fn func(shopify.Customer) error) error {
	rows, err := r.db.QueryContext(ctx, `SELECT c.email, c.firstname, c.lastname, COALESCE(c.company, ''), COALESCE(c.passwd, ''),
		COALESCE(a.company, ''), COALESCE(a.address1, ''), COALESCE(a.address2, ''), COALESCE(a.city, ''), COALESCE(a.postcode, ''),
		COALESCE(NULLIF(a.phone_mobile, ''), a.phone, ''), COALESCE(co.iso_code, ''), COALESCE(st.iso_code, '')
		FROM `+r.t("customer")+` c
		LEFT JOIN `+r.t("address")+` a ON a.id_address = (SELECT a2.id_address FROM `+r.t("address")+` a2
			WHERE a2.id_customer = c.id_customer AND a2.deleted = 0 ORDER BY a2.date_upd DESC, a2.id_address DESC LIMIT 1)
		LEFT JOIN `+r.t("country")+` co ON co.id_country = a.id_country
		LEFT JOIN `+r.t("state")+` st ON st.id_state = a.id_state
		WHERE c.deleted = 0 ORDER BY c.is_guest, c.id_customer`)
	if err != nil {
		return err
	}
	list := []shopify.Customer{}
	for rows.Next() {
		var c shopify.Customer
		var company, addrCompany, hash string
		if err := rows.Scan(&c.Email, &c.FirstName, &c.LastName, &company, &hash, &addrCompany, &c.Address1, &c.Address2, &c.City, &c.Zip,
			&c.Phone, &c.Country, &c.Province); err != nil {
			rows.Close()
			return err
		}
		c.Email = strings.ToLower(strings.TrimSpace(c.Email))
		c.Company = strings.TrimSpace(company)
		if c.Company == "" {
			c.Company = addrCompany
		}
		if strings.HasPrefix(hash, "$2") {
			c.PasswordHash = hash
		}
		list = append(list, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, c := range list {
		if err := fn(c); err != nil {
			return err
		}
	}
	return nil
}

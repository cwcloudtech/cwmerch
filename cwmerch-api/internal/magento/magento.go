// Package magento reads a Magento 2 shop (Magento Open Source, Mage-OS,
// Adobe Commerce 2.x) straight from its MySQL / MariaDB database - the
// categories of a store, the products (simple, virtual, downloadable and
// configurable with their children as variations) with their attributes,
// images, stock and current special price, the customers with their address
// and password hash, past orders (orders.go), CMS pages and blog posts
// (pages.go) - into the import model of package shopify, whose importer
// writes them to WooCommerce (the same rules as a Shopify or PrestaShop
// import). The database is only read (SELECT); the images are downloaded
// from the shop's media address (media/catalog/product/...).
//
// Magento's REST API is not used: it has no plain API key (an integration's
// token works as a bearer only once an admin option is turned on, else every
// call is OAuth 1 signed; an admin token expires after 4 hours).
package magento

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"html"
	"math"
	"net"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"cwmerch-api/internal/shopify"
	"cwmerch-api/internal/woo"

	"github.com/go-sql-driver/mysql"
)

// Conn is how to reach a Magento database and its images.
type Conn struct {
	Host     string `json:"host"`
	Port     int    `json:"port,omitempty"` // 3306 by default
	Database string `json:"database"`
	User     string `json:"user"`
	Password string `json:"password,omitempty"`
	// Prefix is the tables' prefix (app/etc/env.php db.table_prefix),
	// usually empty
	Prefix string `json:"prefix,omitempty"`
	// TLS: "" (none), "true" (verified), "skip-verify", "preferred"
	TLS string `json:"tls,omitempty"`
	// ImagesURL is the shop's address, where its media are downloaded from
	// (https://www.my-shop.com: media/catalog/product/...); the store's
	// base address in Magento's configuration when empty
	ImagesURL string `json:"imagesUrl,omitempty"`
	// Store is the code of the store view to import (its language, its
	// website's products); the default one when empty
	Store string `json:"store,omitempty"`
}

// Errors of a connection's settings (the caller's fault: a 400).
var (
	ErrSettings   = errors.New("invalid Magento connection")
	ErrNotMagento = errors.New("no Magento 2 tables with this prefix in this database")
	ErrVersion    = errors.New("this is a Magento 1 database: only Magento 2 can be imported")
	ErrConnection = errors.New("the Magento database could not be reached")
)

var (
	prefixRe = regexp.MustCompile(`^[A-Za-z0-9_]{0,32}$`)
	codeRe   = regexp.MustCompile(`^[a-z0-9_]{1,32}$`)
)

// Clean checks and completes the settings.
func (c *Conn) Clean() error {
	c.Host, c.Database, c.User = strings.TrimSpace(c.Host), strings.TrimSpace(c.Database), strings.TrimSpace(c.User)
	c.Prefix, c.Store = strings.TrimSpace(c.Prefix), strings.ToLower(strings.TrimSpace(c.Store))
	c.ImagesURL = strings.TrimRight(strings.TrimSpace(c.ImagesURL), "/")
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
	case c.Store != "" && !codeRe.MatchString(c.Store):
		return fmt.Errorf("%w: store view code", ErrSettings)
	}
	switch c.TLS {
	case "", "false", "true", "skip-verify", "preferred":
	default:
		return fmt.Errorf("%w: tls", ErrSettings)
	}
	if c.ImagesURL != "" && !httpURL(c.ImagesURL) {
		return fmt.Errorf("%w: images address (http or https)", ErrSettings)
	}
	return nil
}

func httpURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// attr is an EAV attribute.
type attr struct {
	id                   int64
	code, backend, input string
	label                string
	userDefined, visible bool
}

// Reader reads one Magento database.
type Reader struct {
	db   *sql.DB
	conn Conn
	// IncludeTax: the prices are written with their tax (WooCommerce's
	// "prices entered with tax")
	IncludeTax bool

	store, website, rootCat int64
	storeCode, locale       string
	stores                  []int64 // the website's store views (orders)
	baseURL, mediaURL       string
	weightLbs               bool
	priceInclTax            bool
	manageStock, backorders bool
	shareCustomers          bool // customer accounts shared by every website
	// link is the column the EAV values hang on: entity_id, or row_id in
	// Adobe Commerce (content staging)
	productLink, categoryLink string
	productAttrs              map[string]attr
	categoryAttrs             map[string]attr
	taxRates                  map[int64]float64 // by product tax class
	optionLabels              map[int64]string
	catHandles                map[int64]string
	cats                      []shopify.Collection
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
	mc.ParseTime = true
	mc.Loc = time.UTC // Magento stores its dates in UTC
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

// Close closes the connection.
func (r *Reader) Close() error { return r.db.Close() }

// Label names the shop: host/database (its prefix when set; its store view
// when not the default one).
func (r *Reader) Label() string {
	l := r.conn.Host + "/" + r.conn.Database
	if r.conn.Prefix != "" {
		l += "/" + r.conn.Prefix
	}
	if r.conn.Store != "" {
		l += "@" + r.conn.Store
	}
	return l
}

// mark is the part of the source marks naming the database (the store
// view left out: another language of the same shop finds the same
// products again).
func (r *Reader) mark() string {
	l := r.conn.Host + "/" + r.conn.Database
	if r.conn.Prefix != "" {
		l += "/" + r.conn.Prefix
	}
	return l
}

// SourceID is an imported product's source mark (see woo.ImportSourceKey).
func (r *Reader) SourceID(id int64) string { return fmt.Sprintf("magento:%s#%d", r.mark(), id) }

// OrderSourceID is an imported order's source mark.
func (r *Reader) OrderSourceID(id int64) string {
	return fmt.Sprintf("magento:%s#order%d", r.mark(), id)
}

// PageSourceID is an imported page's or post's source mark.
func (r *Reader) PageSourceID(kind string, id int64) string {
	return fmt.Sprintf("magento:%s#%s%d", r.mark(), kind, id)
}

// t is a table's name with the prefix.
func (r *Reader) t(name string) string { return "`" + r.conn.Prefix + name + "`" }

// isMissing tells MySQL's "table doesn't exist" (1146) and "unknown column"
// (1054).
func isMissing(err error) bool {
	var me *mysql.MySQLError
	return errors.As(err, &me) && (me.Number == 1146 || me.Number == 1054)
}

func (r *Reader) fail(err error) error {
	return fmt.Errorf("%w: %v", ErrConnection, cleanErr(err, r.conn.Password))
}

// config is a core_config_data value for the store view (its own, its
// website's, else the default one).
func (r *Reader) config(ctx context.Context, path string) string {
	var v sql.NullString
	_ = r.db.QueryRowContext(ctx, `SELECT value FROM `+r.t("core_config_data")+` WHERE path = ?
		AND ((scope = 'default' AND scope_id = 0) OR (scope = 'websites' AND scope_id = ?) OR (scope = 'stores' AND scope_id = ?))
		ORDER BY FIELD(scope, 'stores', 'websites', 'default') LIMIT 1`, path, r.website, r.store).Scan(&v)
	return strings.TrimSpace(v.String)
}

// columns are a table's columns.
func (r *Reader) columns(ctx context.Context, table string) map[string]bool {
	out := map[string]bool{}
	rows, err := r.db.QueryContext(ctx, `SELECT COLUMN_NAME FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ?`,
		r.conn.Prefix+table)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var c string
		if rows.Scan(&c) == nil {
			out[strings.ToLower(c)] = true
		}
	}
	return out
}

func (r *Reader) settings(ctx context.Context) error {
	var n int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+r.t("store")).Scan(&n); err != nil {
		if !isMissing(err) {
			return r.fail(err)
		}
		if r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+r.t("core_store")).Scan(&n) == nil {
			return ErrVersion
		}
		return ErrNotMagento
	}
	if len(r.columns(ctx, "catalog_product_entity")) == 0 {
		return ErrNotMagento
	}
	// the store view
	q := `SELECT s.store_id, s.code, s.website_id, g.root_category_id FROM ` + r.t("store") + ` s
		JOIN ` + r.t("store_group") + ` g ON g.group_id = s.group_id WHERE `
	var err error
	if r.conn.Store != "" {
		err = r.db.QueryRowContext(ctx, q+`s.code = ?`, r.conn.Store).Scan(&r.store, &r.storeCode, &r.website, &r.rootCat)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: unknown store view %q", ErrSettings, r.conn.Store)
		}
	} else {
		err = r.db.QueryRowContext(ctx, q+`s.store_id = (SELECT g2.default_store_id FROM `+r.t("store_website")+` w
			JOIN `+r.t("store_group")+` g2 ON g2.group_id = w.default_group_id WHERE w.is_default = 1 LIMIT 1)`).Scan(&r.store, &r.storeCode, &r.website, &r.rootCat)
		if errors.Is(err, sql.ErrNoRows) { // no default website: the first store view
			err = r.db.QueryRowContext(ctx, q+`s.store_id > 0 ORDER BY s.store_id LIMIT 1`).Scan(&r.store, &r.storeCode, &r.website, &r.rootCat)
		}
	}
	if err != nil {
		return r.fail(err)
	}
	rows, err := r.db.QueryContext(ctx, `SELECT store_id FROM `+r.t("store")+` WHERE website_id = ? ORDER BY store_id`, r.website)
	if err != nil {
		return r.fail(err)
	}
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			r.stores = append(r.stores, id)
		}
	}
	rows.Close()
	r.locale = r.config(ctx, "general/locale/code")
	if r.locale == "" {
		r.locale = "en_US"
	}
	r.baseURL = strings.TrimRight(r.config(ctx, "web/secure/base_url"), "/")
	if r.baseURL == "" || strings.Contains(r.baseURL, "{{") {
		r.baseURL = strings.TrimRight(r.config(ctx, "web/unsecure/base_url"), "/")
	}
	if !httpURL(r.baseURL) {
		r.baseURL = ""
	}
	// the media address: the one given, else the configured one, else the
	// base address's media/
	switch media := strings.TrimRight(r.config(ctx, "web/secure/base_media_url"), "/"); {
	case r.conn.ImagesURL != "":
		r.mediaURL = r.conn.ImagesURL + "/media"
	case httpURL(media):
		r.mediaURL = media
	case r.baseURL != "":
		r.mediaURL = r.baseURL + "/media"
	}
	if r.conn.ImagesURL == "" {
		r.conn.ImagesURL = r.baseURL
	}
	r.weightLbs = strings.HasPrefix(strings.ToLower(r.config(ctx, "general/locale/weight_unit")), "lb")
	r.priceInclTax = r.config(ctx, "tax/calculation/price_includes_tax") == "1"
	r.manageStock = r.config(ctx, "cataloginventory/item_options/manage_stock") != "0"
	r.backorders = r.config(ctx, "cataloginventory/item_options/backorders") > "0"
	r.shareCustomers = r.config(ctx, "customer/account_share/scope") == "0"
	r.productLink, r.categoryLink = "entity_id", "entity_id"
	if r.columns(ctx, "catalog_product_entity")["row_id"] {
		r.productLink = "row_id"
	}
	if r.columns(ctx, "catalog_category_entity")["row_id"] {
		r.categoryLink = "row_id"
	}
	if r.productAttrs, err = r.attributes(ctx, "catalog_product"); err != nil {
		return r.fail(err)
	}
	if r.categoryAttrs, err = r.attributes(ctx, "catalog_category"); err != nil {
		return r.fail(err)
	}
	r.taxRates = r.rates(ctx)
	return nil
}

// attributes are an entity type's EAV attributes by code (their label in
// the store view).
func (r *Reader) attributes(ctx context.Context, entityType string) (map[string]attr, error) {
	catalogCols := r.columns(ctx, "catalog_eav_attribute")
	visible := "0"
	if catalogCols["is_visible_on_front"] {
		visible = "COALESCE(ca.is_visible_on_front, 0)"
	}
	rows, err := r.db.QueryContext(ctx, `SELECT a.attribute_id, a.attribute_code, a.backend_type, COALESCE(a.frontend_input, ''),
		COALESCE(NULLIF(l.value, ''), a.frontend_label, a.attribute_code), a.is_user_defined, `+visible+`
		FROM `+r.t("eav_attribute")+` a JOIN `+r.t("eav_entity_type")+` et ON et.entity_type_id = a.entity_type_id AND et.entity_type_code = ?
		LEFT JOIN `+r.t("eav_attribute_label")+` l ON l.attribute_id = a.attribute_id AND l.store_id = ?
		LEFT JOIN `+r.t("catalog_eav_attribute")+` ca ON ca.attribute_id = a.attribute_id`, entityType, r.store)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]attr{}
	for rows.Next() {
		var a attr
		if err := rows.Scan(&a.id, &a.code, &a.backend, &a.input, &a.label, &a.userDefined, &a.visible); err != nil {
			return nil, err
		}
		a.label = plain(a.label)
		out[a.code] = a
	}
	return out, rows.Err()
}

// rates are the tax rates by product tax class, for the default country and
// customer tax class (the highest one when several apply).
func (r *Reader) rates(ctx context.Context) map[int64]float64 {
	out := map[int64]float64{}
	country := r.config(ctx, "tax/defaults/country")
	if country == "" {
		country = r.config(ctx, "general/country/default")
	}
	customerClass := r.config(ctx, "tax/classes/default_customer_tax_class")
	if customerClass == "" {
		customerClass = "3"
	}
	rows, err := r.db.QueryContext(ctx, `SELECT tc.product_tax_class_id, MAX(rate.rate) FROM `+r.t("tax_calculation")+` tc
		JOIN `+r.t("tax_calculation_rate")+` rate ON rate.tax_calculation_rate_id = tc.tax_calculation_rate_id
		WHERE rate.tax_country_id = ? AND tc.customer_tax_class_id = ? AND COALESCE(rate.tax_region_id, 0) = 0
		GROUP BY tc.product_tax_class_id`, country, customerClass)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var class int64
		var rate float64
		if rows.Scan(&class, &rate) == nil {
			out[class] = rate
		}
	}
	return out
}

// ------------------------------------------------------------- info

// Store is one of the shop's store views.
type Store struct {
	Code    string `json:"code"`
	Name    string `json:"name"`
	Website string `json:"website"`
	Locale  string `json:"locale"`
	Default bool   `json:"default"`
}

// Info is what a connection test shows.
type Info struct {
	Version    string  `json:"version"` // "2" (Open Source) or "2 (Adobe Commerce)"
	Name       string  `json:"name"`
	Currency   string  `json:"currency"`
	Store      string  `json:"store"` // the one imported
	Locale     string  `json:"locale"`
	Stores     []Store `json:"stores"`
	Categories int64   `json:"categories"`
	Products   int64   `json:"products"`
	Variants   int64   `json:"variants"`
	// Unsupported: bundle and grouped products (not imported)
	Unsupported int64 `json:"unsupported"`
	Images      int64 `json:"images"`
	Customers   int64 `json:"customers"`
	// Passwords: customers whose password cwmerch keeps
	Passwords int64 `json:"passwords"`
	Orders    int64 `json:"orders"`
	// Pages: the CMS pages and blog posts; Blogs the blog modules found
	Pages     int64    `json:"pages"`
	Blogs     []string `json:"blogs"`
	ImagesURL string   `json:"imagesUrl"`
}

// in is "IN (?, ?...)" with its arguments.
func in[T any](vals []T) (string, []any) {
	if len(vals) == 0 {
		return "IN (NULL)", nil
	}
	args := make([]any, len(vals))
	for i, v := range vals {
		args[i] = v
	}
	return "IN (" + strings.TrimSuffix(strings.Repeat("?, ", len(vals)), ", ") + ")", args
}

// Info reads the shop's name and counts.
func (r *Reader) Info(ctx context.Context) (Info, error) {
	in0 := Info{Version: "2", Store: r.storeCode, Locale: r.locale, Stores: []Store{}, ImagesURL: r.conn.ImagesURL}
	if r.productLink == "row_id" {
		in0.Version = "2 (Adobe Commerce)"
	}
	in0.Name = r.config(ctx, "general/store_information/name")
	if in0.Name == "" {
		_ = r.db.QueryRowContext(ctx, `SELECT name FROM `+r.t("store")+` WHERE store_id = ?`, r.store).Scan(&in0.Name)
	}
	in0.Currency = r.config(ctx, "currency/options/base")
	rows, err := r.db.QueryContext(ctx, `SELECT s.store_id, s.code, s.name, w.name, COALESCE(g.default_store_id, 0) = s.store_id AND COALESCE(w.is_default, 0) = 1
		FROM `+r.t("store")+` s JOIN `+r.t("store_website")+` w ON w.website_id = s.website_id
		LEFT JOIN `+r.t("store_group")+` g ON g.group_id = s.group_id WHERE s.store_id > 0 ORDER BY s.website_id, s.sort_order, s.store_id`)
	if err != nil {
		return in0, r.fail(err)
	}
	type sv struct {
		id int64
		s  Store
	}
	list := []sv{}
	for rows.Next() {
		var x sv
		if rows.Scan(&x.id, &x.s.Code, &x.s.Name, &x.s.Website, &x.s.Default) == nil {
			list = append(list, x)
		}
	}
	rows.Close()
	for _, x := range list {
		var v sql.NullString
		_ = r.db.QueryRowContext(ctx, `SELECT value FROM `+r.t("core_config_data")+` WHERE path = 'general/locale/code'
			AND ((scope = 'default' AND scope_id = 0) OR (scope = 'websites' AND scope_id = (SELECT website_id FROM `+r.t("store")+` WHERE store_id = ?))
			OR (scope = 'stores' AND scope_id = ?)) ORDER BY FIELD(scope, 'stores', 'websites', 'default') LIMIT 1`, x.id, x.id).Scan(&v)
		x.s.Locale = v.String
		if x.s.Locale == "" {
			x.s.Locale = "en_US"
		}
		in0.Stores = append(in0.Stores, x.s)
	}
	inStores, storeArgs := in(r.stores)
	counts := []struct {
		dst   *int64
		query string
		args  []any
	}{
		{&in0.Categories, `SELECT COUNT(*) FROM ` + r.t("catalog_category_entity") + ` WHERE path LIKE ?`, []any{fmt.Sprintf("1/%d/%%", r.rootCat)}},
		{&in0.Products, `SELECT COUNT(DISTINCT e.entity_id) FROM ` + r.t("catalog_product_entity") + ` e JOIN ` + r.t("catalog_product_website") +
			` w ON w.product_id = e.entity_id AND w.website_id = ? WHERE e.type_id IN ('simple', 'virtual', 'downloadable', 'configurable')
			AND NOT EXISTS (SELECT 1 FROM ` + r.t("catalog_product_super_link") + ` l JOIN ` + r.t("catalog_product_entity") + ` pe ON pe.` + r.productLink + ` = l.parent_id
			WHERE l.product_id = e.entity_id AND pe.type_id = 'configurable')`, []any{r.website}},
		{&in0.Variants, `SELECT COUNT(*) FROM ` + r.t("catalog_product_super_link") + ` l JOIN ` + r.t("catalog_product_website") +
			` w ON w.product_id = l.product_id AND w.website_id = ?`, []any{r.website}},
		{&in0.Unsupported, `SELECT COUNT(DISTINCT e.entity_id) FROM ` + r.t("catalog_product_entity") + ` e JOIN ` + r.t("catalog_product_website") +
			` w ON w.product_id = e.entity_id AND w.website_id = ? WHERE e.type_id IN ('bundle', 'grouped')`, []any{r.website}},
		{&in0.Images, `SELECT COUNT(*) FROM ` + r.t("catalog_product_entity_media_gallery") + ` WHERE media_type = 'image' AND COALESCE(disabled, 0) = 0`, nil},
		{&in0.Customers, `SELECT COUNT(*) FROM ` + r.t("customer_entity") + ` WHERE ` + r.customerWhere(), r.customerArgs()},
		{&in0.Passwords, `SELECT COUNT(*) FROM ` + r.t("customer_entity") + ` WHERE COALESCE(password_hash, '') LIKE '%:%' AND ` + r.customerWhere(), r.customerArgs()},
		{&in0.Orders, `SELECT COUNT(*) FROM ` + r.t("sales_order") + ` WHERE store_id ` + inStores, storeArgs},
	}
	for _, c := range counts {
		if err := r.db.QueryRowContext(ctx, c.query, c.args...).Scan(c.dst); err != nil && !isMissing(err) {
			return in0, r.fail(err)
		}
	}
	in0.Pages, in0.Blogs = r.PageCount(ctx), r.Blogs(ctx)
	return in0, nil
}

// ------------------------------------------------------------- helpers

// money formats a price.
func money(v float64) string {
	return strconv.FormatFloat(math.Round(v*100)/100, 'f', 2, 64)
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// uniqueHandle is a slug not used yet (a second one gets "-<id>").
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

var tagRe = regexp.MustCompile(`<[^>]*>`)

// plain is a name as text (Magento keeps entities like "&trade;" in them).
func plain(s string) string { return strings.TrimSpace(html.UnescapeString(s)) }

func stripTags(h string) string {
	return strings.Join(strings.Fields(html.UnescapeString(tagRe.ReplaceAllString(h, " "))), " ")
}

// emptyHTML: an HTML field without text nor image.
func emptyHTML(h string) bool {
	return stripTags(h) == "" && !strings.Contains(strings.ToLower(h), "<img")
}

// productImage is a gallery file's address ("/m/b/mb01.jpg").
func (r *Reader) productImage(file string) string {
	file = strings.TrimSpace(file)
	if r.mediaURL == "" || file == "" || file == "no_selection" {
		return ""
	}
	return r.mediaURL + "/catalog/product/" + strings.TrimLeft(file, "/")
}

// categoryImage is a category image's address: a file name (media/catalog/
// category/) or, since 2.3, a path from the site's root ("/media/...").
func (r *Reader) categoryImage(v string) string {
	v = strings.TrimSpace(v)
	switch {
	case v == "":
		return ""
	case httpURL(v):
		return v
	case strings.HasPrefix(v, "/"):
		if i := strings.Index(v, "/media/"); i >= 0 && r.mediaURL != "" {
			return r.mediaURL + v[i+len("/media"):]
		}
		if r.conn.ImagesURL != "" {
			return r.conn.ImagesURL + v
		}
		return ""
	case r.mediaURL != "":
		return r.mediaURL + "/catalog/category/" + v
	}
	return ""
}

// eav are an entity's attribute values by code (the store view's own over
// the default ones).
type eav map[string]string

// values reads the EAV values of entities (by their link column) for some
// attributes.
func (r *Reader) values(ctx context.Context, entityTable, link string, attrs map[string]attr, codes []string, ids []int64) (map[int64]eav, error) {
	out := map[int64]eav{}
	byType := map[string][]attr{}
	for _, c := range codes {
		if a, ok := attrs[c]; ok && a.backend != "static" && a.backend != "" {
			byType[a.backend] = append(byType[a.backend], a)
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	for typ, list := range byType {
		byID := map[int64]string{}
		attrIDs := []int64{}
		for _, a := range list {
			byID[a.id] = a.code
			attrIDs = append(attrIDs, a.id)
		}
		for start := 0; start < len(ids); start += 500 {
			end := min(start+500, len(ids))
			inIDs, idArgs := in(ids[start:end])
			inAttrs, attrArgs := in(attrIDs)
			args := append(append(idArgs, attrArgs...), r.store)
			rows, err := r.db.QueryContext(ctx, `SELECT `+link+`, attribute_id, store_id, value FROM `+r.t(entityTable+"_"+typ)+`
				WHERE `+link+` `+inIDs+` AND attribute_id `+inAttrs+` AND store_id IN (0, ?) ORDER BY store_id`, args...)
			if err != nil {
				if isMissing(err) {
					continue
				}
				return nil, err
			}
			for rows.Next() {
				var id, attrID, store int64
				var v sql.NullString
				if err := rows.Scan(&id, &attrID, &store, &v); err != nil {
					rows.Close()
					return nil, err
				}
				if out[id] == nil {
					out[id] = eav{}
				}
				// the store view's row comes last and wins (even empty)
				if v.Valid || store > 0 {
					out[id][byID[attrID]] = v.String
				}
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// optionLabel is a select attribute's option label in the store view.
func (r *Reader) optionLabel(ctx context.Context, id int64) string {
	if r.optionLabels == nil {
		r.optionLabels = map[int64]string{}
		rows, err := r.db.QueryContext(ctx, `SELECT option_id, store_id, value FROM `+r.t("eav_attribute_option_value")+`
			WHERE store_id IN (0, ?) ORDER BY store_id`, r.store)
		if err == nil {
			for rows.Next() {
				var opt, store int64
				var v string
				if rows.Scan(&opt, &store, &v) == nil && (strings.TrimSpace(v) != "" || store == 0) {
					r.optionLabels[opt] = plain(v)
				}
			}
			rows.Close()
		}
	}
	return r.optionLabels[id]
}

// display is an attribute value as shown to customers (option labels for
// select and multiselect, Yes/No for booleans).
func (r *Reader) display(ctx context.Context, a attr, v string) []string {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil
	}
	switch a.input {
	case "select", "multiselect", "swatch_visual", "swatch_text":
		out := []string{}
		for _, s := range strings.Split(v, ",") {
			if id, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil {
				if l := r.optionLabel(ctx, id); l != "" {
					out = append(out, l)
				}
			}
		}
		return out
	case "boolean":
		if v == "1" {
			return []string{"Yes"}
		}
		return []string{"No"}
	case "price", "weight":
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return []string{strconv.FormatFloat(f, 'f', -1, 64)}
		}
	case "date", "datetime":
		return []string{strings.SplitN(v, " ", 2)[0]}
	}
	if a.backend == "decimal" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return []string{strconv.FormatFloat(f, 'f', -1, 64)}
		}
	}
	if s := stripTags(v); s != "" {
		return []string{s}
	}
	return nil
}

// ------------------------------------------------------------- categories

var categoryCodes = []string{"name", "url_key", "description", "image", "meta_title", "meta_description", "is_active"}

// categories are the store's categories (under its root category),
// parents first.
func (r *Reader) categories(ctx context.Context) ([]shopify.Collection, map[int64]string, error) {
	if r.catHandles != nil {
		return r.cats, r.catHandles, nil
	}
	where := `path LIKE ?`
	if r.categoryLink == "row_id" {
		where += ` AND created_in <= UNIX_TIMESTAMP() AND updated_in > UNIX_TIMESTAMP()`
	}
	rows, err := r.db.QueryContext(ctx, `SELECT entity_id, `+r.categoryLink+`, parent_id FROM `+r.t("catalog_category_entity")+`
		WHERE `+where+` ORDER BY level, position, entity_id`, fmt.Sprintf("1/%d/%%", r.rootCat))
	if err != nil {
		return nil, nil, err
	}
	type cat struct{ id, link, parent int64 }
	list, links := []cat{}, []int64{}
	for rows.Next() {
		var c cat
		if err := rows.Scan(&c.id, &c.link, &c.parent); err != nil {
			rows.Close()
			return nil, nil, err
		}
		list = append(list, c)
		links = append(links, c.link)
	}
	rows.Close()
	vals, err := r.values(ctx, "catalog_category_entity", r.categoryLink, r.categoryAttrs, categoryCodes, links)
	if err != nil {
		return nil, nil, err
	}
	seen, handles, out := map[string]bool{}, map[int64]string{}, []shopify.Collection{}
	for _, c := range list {
		v := vals[c.link]
		name := plain(v["name"])
		if name == "" {
			continue
		}
		col := shopify.Collection{Handle: uniqueHandle(seen, v["url_key"], name, c.id), Title: name}
		if !emptyHTML(v["description"]) {
			col.BodyHTML = r.content(v["description"])
		}
		if p, ok := handles[c.parent]; ok {
			col.Parent = p
		}
		if src := r.categoryImage(v["image"]); src != "" {
			col.Image = &shopify.ImageRef{Src: src, Alt: name, Optional: true}
		}
		handles[c.id] = col.Handle
		out = append(out, col)
	}
	r.cats, r.catHandles = out, handles
	return out, handles, nil
}

// Collections are the store's categories, parents first (its root category
// left out: its children are at the top).
func (r *Reader) Collections(ctx context.Context) ([]shopify.Collection, error) {
	cols, _, err := r.categories(ctx)
	return cols, err
}

// ------------------------------------------------------------- products

var productCodes = []string{"name", "url_key", "description", "short_description", "meta_title", "meta_description", "price",
	"special_price", "special_from_date", "special_to_date", "weight", "status", "visibility", "tax_class_id", "image", "image_label",
	"manufacturer"}

// productRow is a product of the website.
type productRow struct {
	id, link, set int64
	typ, sku      string
}

// variantInfo is an imported variation (the order lines find it again).
type variantInfo struct {
	parent  int64
	options []string
}

// products are the website's products to import (configurables' children
// left out: they are their variations).
func (r *Reader) products(ctx context.Context) ([]productRow, error) {
	where := ""
	if r.productLink == "row_id" {
		where = ` AND e.created_in <= UNIX_TIMESTAMP() AND e.updated_in > UNIX_TIMESTAMP()`
	}
	rows, err := r.db.QueryContext(ctx, `SELECT e.entity_id, e.`+r.productLink+`, e.attribute_set_id, e.type_id, COALESCE(e.sku, '')
		FROM `+r.t("catalog_product_entity")+` e JOIN `+r.t("catalog_product_website")+` w ON w.product_id = e.entity_id AND w.website_id = ?
		WHERE e.type_id IN ('simple', 'virtual', 'downloadable', 'configurable')`+where+`
		AND NOT EXISTS (SELECT 1 FROM `+r.t("catalog_product_super_link")+` l JOIN `+r.t("catalog_product_entity")+` pe ON pe.`+r.productLink+` = l.parent_id
			WHERE l.product_id = e.entity_id AND pe.type_id = 'configurable')
		ORDER BY e.entity_id`, r.website)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []productRow{}
	for rows.Next() {
		var p productRow
		if err := rows.Scan(&p.id, &p.link, &p.set, &p.typ, &p.sku); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// featureCodes are the attributes shown on the product page (user defined,
// "visible on catalog pages on storefront").
func (r *Reader) featureCodes() []string {
	out := []string{}
	for code, a := range r.productAttrs {
		if a.userDefined && a.visible {
			out = append(out, code)
		}
	}
	sort.Strings(out)
	return out
}

type stockRow struct {
	qty             float64
	inStock, manage bool
	backorders      bool
}

// stock is the products' default stock (cataloginventory_stock_item, which
// Magento keeps for the default source with MSI too).
func (r *Reader) stock(ctx context.Context, ids []int64) (map[int64]stockRow, error) {
	out := map[int64]stockRow{}
	for start := 0; start < len(ids); start += 500 {
		inIDs, args := in(ids[start:min(start+500, len(ids))])
		rows, err := r.db.QueryContext(ctx, `SELECT product_id, COALESCE(qty, 0), is_in_stock, manage_stock, use_config_manage_stock, backorders, use_config_backorders
			FROM `+r.t("cataloginventory_stock_item")+` WHERE stock_id = 1 AND product_id `+inIDs, args...)
		if err != nil {
			if isMissing(err) {
				return out, nil
			}
			return nil, err
		}
		for rows.Next() {
			var id int64
			var s stockRow
			var manage, useManage, back, useBack bool
			if err := rows.Scan(&id, &s.qty, &s.inStock, &manage, &useManage, &back, &useBack); err != nil {
				rows.Close()
				return nil, err
			}
			s.manage = manage
			if useManage {
				s.manage = r.manageStock
			}
			s.backorders = back
			if useBack {
				s.backorders = r.backorders
			}
			out[id] = s
		}
		rows.Close()
	}
	return out, nil
}

type galleryRow struct {
	file, label string
	position    int64
}

// gallery is the products' images (by link), in their order.
func (r *Reader) gallery(ctx context.Context, links []int64) (map[int64][]galleryRow, error) {
	out := map[int64][]galleryRow{}
	for start := 0; start < len(links); start += 500 {
		inIDs, idArgs := in(links[start:min(start+500, len(links))])
		args := append([]any{r.store}, idArgs...) // the store view's join comes first
		rows, err := r.db.QueryContext(ctx, `SELECT ve.`+r.productLink+`, g.value, COALESCE(gv.label, ''), COALESCE(gv.position, 0), COALESCE(gv.disabled, 0), COALESCE(gv.store_id, 0)
			FROM `+r.t("catalog_product_entity_media_gallery")+` g
			JOIN `+r.t("catalog_product_entity_media_gallery_value_to_entity")+` ve ON ve.value_id = g.value_id
			LEFT JOIN `+r.t("catalog_product_entity_media_gallery_value")+` gv ON gv.value_id = g.value_id AND gv.`+r.productLink+` = ve.`+r.productLink+` AND gv.store_id IN (0, ?)
			WHERE ve.`+r.productLink+` `+inIDs+` AND g.media_type = 'image' AND COALESCE(g.disabled, 0) = 0
			ORDER BY ve.`+r.productLink+`, g.value_id, COALESCE(gv.store_id, 0)`, args...)
		if err != nil {
			return nil, err
		}
		type key struct {
			link int64
			file string
		}
		idx := map[key]int{}
		disabled := map[key]bool{}
		for rows.Next() {
			var link, pos, store int64
			var g galleryRow
			var off bool
			if err := rows.Scan(&link, &g.file, &g.label, &pos, &off, &store); err != nil {
				rows.Close()
				return nil, err
			}
			g.position = pos
			k := key{link, g.file}
			disabled[k] = off // the store view's row (last) wins
			if i, ok := idx[k]; ok {
				if g.label != "" {
					out[link][i].label = g.label
				}
				continue
			}
			idx[k] = len(out[link])
			out[link] = append(out[link], g)
		}
		rows.Close()
		for k, off := range disabled {
			if !off {
				continue
			}
			list := out[k.link]
			for i := range list {
				if list[i].file == k.file {
					list[i].file = ""
				}
			}
		}
	}
	for link, list := range out {
		sort.SliceStable(list, func(i, j int) bool { return list[i].position < list[j].position })
		out[link] = list
	}
	return out, nil
}

type superAttr struct {
	attr  attr
	label string
}

// superAttributes are a configurable's options in their order.
func (r *Reader) superAttributes(ctx context.Context, link int64) ([]superAttr, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT sa.attribute_id, COALESCE((SELECT l.value FROM `+r.t("catalog_product_super_attribute_label")+` l
			WHERE l.product_super_attribute_id = sa.product_super_attribute_id AND l.store_id IN (0, ?) AND l.value <> '' ORDER BY l.store_id DESC LIMIT 1), '')
		FROM `+r.t("catalog_product_super_attribute")+` sa WHERE sa.product_id = ? ORDER BY sa.position, sa.product_super_attribute_id`, r.store, link)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []superAttr{}
	for rows.Next() {
		var id int64
		var label string
		if err := rows.Scan(&id, &label); err != nil {
			return nil, err
		}
		for _, a := range r.productAttrs {
			if a.id == id {
				if label == "" {
					label = a.label
				}
				out = append(out, superAttr{attr: a, label: plain(label)})
			}
		}
	}
	return out, rows.Err()
}

// children are a configurable's simple products (entity id and link).
func (r *Reader) children(ctx context.Context, link int64) ([]productRow, error) {
	where := ""
	if r.productLink == "row_id" {
		where = ` AND e.created_in <= UNIX_TIMESTAMP() AND e.updated_in > UNIX_TIMESTAMP()`
	}
	rows, err := r.db.QueryContext(ctx, `SELECT e.entity_id, e.`+r.productLink+`, e.attribute_set_id, e.type_id, COALESCE(e.sku, '')
		FROM `+r.t("catalog_product_super_link")+` l JOIN `+r.t("catalog_product_entity")+` e ON e.entity_id = l.product_id
		JOIN `+r.t("catalog_product_website")+` w ON w.product_id = e.entity_id AND w.website_id = ?
		WHERE l.parent_id = ?`+where+` ORDER BY l.link_id`, r.website, link)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []productRow{}
	for rows.Next() {
		var p productRow
		if err := rows.Scan(&p.id, &p.link, &p.set, &p.typ, &p.sku); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// productCategories are the products' categories (by entity id), in their
// position.
func (r *Reader) productCategories(ctx context.Context, ids []int64) (map[int64][]int64, error) {
	out := map[int64][]int64{}
	for start := 0; start < len(ids); start += 500 {
		inIDs, args := in(ids[start:min(start+500, len(ids))])
		rows, err := r.db.QueryContext(ctx, `SELECT product_id, category_id FROM `+r.t("catalog_category_product")+`
			WHERE product_id `+inIDs+` ORDER BY product_id, position, category_id`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var p, c int64
			if err := rows.Scan(&p, &c); err != nil {
				rows.Close()
				return nil, err
			}
			out[p] = append(out[p], c)
		}
		rows.Close()
	}
	return out, nil
}

// batch is everything one batch of products is built from.
type batch struct {
	vals    map[int64]eav // by link
	stock   map[int64]stockRow
	gallery map[int64][]galleryRow
	cats    map[int64][]int64
}

func (r *Reader) loadBatch(ctx context.Context, rows []productRow, codes []string) (*batch, error) {
	ids, links := []int64{}, []int64{}
	for _, p := range rows {
		ids, links = append(ids, p.id), append(links, p.link)
	}
	b := &batch{}
	var err error
	if b.vals, err = r.values(ctx, "catalog_product_entity", r.productLink, r.productAttrs, codes, links); err != nil {
		return nil, err
	}
	if b.stock, err = r.stock(ctx, ids); err != nil {
		return nil, err
	}
	if b.gallery, err = r.gallery(ctx, links); err != nil {
		return nil, err
	}
	if b.cats, err = r.productCategories(ctx, ids); err != nil {
		return nil, err
	}
	return b, nil
}

// Products streams the products (in the store view's language).
func (r *Reader) Products(ctx context.Context, fn func(shopify.Product) error) error {
	_, catHandles, err := r.categories(ctx)
	if err != nil {
		return err
	}
	list, err := r.products(ctx)
	if err != nil {
		return err
	}
	features := r.featureCodes()
	codes := append(append([]string{}, productCodes...), features...)
	seen, failed := map[string]bool{}, []error{}
	for start := 0; start < len(list); start += 200 {
		part := list[start:min(start+200, len(list))]
		b, err := r.loadBatch(ctx, part, codes)
		if err != nil {
			return err
		}
		for _, row := range part {
			if err := ctx.Err(); err != nil {
				return err
			}
			if strings.TrimSpace(b.vals[row.link]["name"]) == "" {
				continue
			}
			p, err := r.product(ctx, row, b, features, catHandles, seen)
			if err != nil {
				failed = append(failed, fmt.Errorf("product %d (%s): %w", row.id, row.sku, err))
				if len(failed) >= 20 {
					break
				}
				continue
			}
			if err := fn(p); err != nil {
				return err
			}
		}
	}
	return errors.Join(failed...)
}

// specialPrice is a product's special price when it applies today.
func specialPrice(v eav, now time.Time) (float64, bool) {
	sp, err := strconv.ParseFloat(strings.TrimSpace(v["special_price"]), 64)
	if err != nil || v["special_price"] == "" {
		return 0, false
	}
	day := now.Format("2006-01-02")
	if from := strings.SplitN(strings.TrimSpace(v["special_from_date"]), " ", 2)[0]; from != "" && from > day {
		return 0, false
	}
	if to := strings.SplitN(strings.TrimSpace(v["special_to_date"]), " ", 2)[0]; to != "" && to < day {
		return 0, false
	}
	return sp, true
}

func num(s string) float64 {
	f, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return f
}

func (r *Reader) product(ctx context.Context, row productRow, b *batch, features []string, catHandles map[int64]string, seen map[string]bool) (shopify.Product, error) {
	v := b.vals[row.link]
	name := plain(v["name"])
	p := shopify.Product{SourceID: r.SourceID(row.id), Handle: uniqueHandle(seen, v["url_key"], name, row.id), Title: name,
		SEOTitle: strings.TrimSpace(v["meta_title"]), SEODescription: strings.TrimSpace(v["meta_description"]), Status: "draft"}
	if v["status"] == "1" && v["visibility"] != "1" {
		p.Status = "active"
	}
	if !emptyHTML(v["description"]) {
		p.BodyHTML = r.content(v["description"])
	}
	if !emptyHTML(v["short_description"]) {
		p.ShortHTML = r.content(v["short_description"])
	}
	if m, ok := r.productAttrs["manufacturer"]; ok {
		if l := r.display(ctx, m, v["manufacturer"]); len(l) > 0 {
			p.Vendor = l[0]
		}
	}
	for _, id := range b.cats[row.id] {
		if h, ok := catHandles[id]; ok {
			p.Collections = append(p.Collections, shopify.Collection{Handle: h})
		}
	}
	// images: the base image first, then the gallery in its order
	main := strings.TrimSpace(v["image"])
	add := func(file, label string) {
		if src := r.productImage(file); src != "" {
			for _, im := range p.Images {
				if im.Src == src {
					return
				}
			}
			p.Images = append(p.Images, shopify.ImageRef{Src: src, Alt: strings.TrimSpace(label)})
		}
	}
	gal := b.gallery[row.link]
	if main != "" && main != "no_selection" {
		label := v["image_label"]
		for _, g := range gal {
			if g.file == main && g.label != "" {
				label = g.label
			}
		}
		add(main, label)
	}
	for _, g := range gal {
		add(g.file, g.label)
	}
	// prices: Magento's are tax excluded unless "catalog prices include tax"
	taxClass, _ := strconv.ParseInt(strings.TrimSpace(v["tax_class_id"]), 10, 64)
	rate := r.taxRates[taxClass]
	price := func(x float64) float64 {
		excl := x
		if r.priceInclTax && rate > 0 {
			excl = x / (1 + rate/100)
		}
		if r.IncludeTax {
			return excl * (1 + rate/100)
		}
		return excl
	}
	grams := func(w float64) float64 {
		if r.weightLbs {
			return w * 453.59237
		}
		return w * 1000
	}
	now := time.Now()
	variant := func(e productRow, ev eav, st map[int64]stockRow) shopify.Variant {
		out := shopify.Variant{SKU: strings.TrimSpace(e.sku), Taxable: taxClass != 0, Shipping: e.typ != "virtual" && e.typ != "downloadable",
			Grams: grams(num(ev["weight"]))}
		base := num(ev["price"])
		out.Price = money(price(base))
		if sp, ok := specialPrice(ev, now); ok && sp < base-0.0049 {
			out.CompareAt, out.Price = money(price(base)), money(price(sp))
		}
		if s, ok := st[e.id]; ok {
			out.Tracked, out.Continue = s.manage, s.backorders
			if s.manage {
				q := int64(math.Floor(s.qty + 1e-9))
				if !s.inStock && !s.backorders {
					q = min(q, 0)
				}
				out.Qty = &q
			}
		}
		return out
	}
	// features: the attributes shown on the product page
	supers := []superAttr{}
	if row.typ == "configurable" {
		var err error
		if supers, err = r.superAttributes(ctx, row.link); err != nil {
			return p, err
		}
	}
	isSuper := map[string]bool{}
	for _, s := range supers {
		isSuper[s.attr.code] = true
	}
	for _, code := range features {
		a := r.productAttrs[code]
		if isSuper[code] || code == "manufacturer" {
			continue
		}
		if vals := r.display(ctx, a, v[code]); len(vals) > 0 {
			p.Features = append(p.Features, shopify.Feature{Name: a.label, Values: vals})
		}
	}
	if row.typ != "configurable" || len(supers) == 0 {
		p.Variants = []shopify.Variant{variant(row, v, b.stock)}
		return p, nil
	}
	kids, err := r.children(ctx, row.link)
	if err != nil {
		return p, err
	}
	if len(kids) == 0 {
		p.Variants = []shopify.Variant{variant(row, v, b.stock)}
		p.Status = "draft" // a configurable without children can't be bought
		return p, nil
	}
	codes := append([]string{}, productCodes...)
	for _, s := range supers {
		codes = append(codes, s.attr.code)
		p.Options = append(p.Options, s.label)
	}
	kb, err := r.loadBatch(ctx, kids, codes)
	if err != nil {
		return p, err
	}
	skus := map[string]int{}
	for _, k := range kids {
		skus[strings.TrimSpace(k.sku)]++
	}
	for _, k := range kids {
		kv := kb.vals[k.link]
		out := variant(k, kv, kb.stock)
		if skus[out.SKU] > 1 || out.SKU == strings.TrimSpace(row.sku) {
			out.SKU = ""
		}
		if kv["status"] == "2" {
			q := int64(0) // a disabled child can't be bought
			out.Qty, out.Tracked, out.Continue = &q, true, false
		}
		for _, s := range supers {
			vals := r.display(ctx, s.attr, kv[s.attr.code])
			val := ""
			if len(vals) > 0 {
				val = vals[0]
			}
			out.Options = append(out.Options, val)
		}
		if img := strings.TrimSpace(kv["image"]); img != "" && img != "no_selection" {
			out.Image = r.productImage(img)
		} else if g := kb.gallery[k.link]; len(g) > 0 {
			out.Image = r.productImage(g[0].file)
		}
		p.Variants = append(p.Variants, out)
	}
	return p, nil
}

// variants maps every imported product and variation (entity id) to its
// product and option values (the order lines).
func (r *Reader) variants(ctx context.Context) (map[int64]variantInfo, error) {
	out := map[int64]variantInfo{}
	list, err := r.products(ctx)
	if err != nil {
		return nil, err
	}
	for _, p := range list {
		out[p.id] = variantInfo{parent: p.id}
		if p.typ != "configurable" {
			continue
		}
		supers, err := r.superAttributes(ctx, p.link)
		if err != nil || len(supers) == 0 {
			continue
		}
		kids, err := r.children(ctx, p.link)
		if err != nil {
			return nil, err
		}
		codes := []string{}
		for _, s := range supers {
			codes = append(codes, s.attr.code)
		}
		links := []int64{}
		for _, k := range kids {
			links = append(links, k.link)
		}
		vals, err := r.values(ctx, "catalog_product_entity", r.productLink, r.productAttrs, codes, links)
		if err != nil {
			return nil, err
		}
		for _, k := range kids {
			vi := variantInfo{parent: p.id}
			for _, s := range supers {
				l := r.display(ctx, s.attr, vals[k.link][s.attr.code])
				val := ""
				if len(l) > 0 {
					val = l[0]
				}
				vi.options = append(vi.options, val)
			}
			out[k.id] = vi
		}
	}
	return out, nil
}

// ------------------------------------------------------------- customers

func (r *Reader) customerWhere() string {
	if r.shareCustomers {
		return `email <> ''`
	}
	return `email <> '' AND website_id = ?`
}

func (r *Reader) customerArgs() []any {
	if r.shareCustomers {
		return nil
	}
	return []any{r.website}
}

// passwordHash is a Magento password hash cwmerch can check (see package
// wppass), else "".
func passwordHash(h string) string {
	h = strings.TrimSpace(h)
	if strings.Count(h, ":") < 1 || strings.ContainsAny(h, " $") {
		return ""
	}
	return "$magento$" + h
}

// Customers streams the customer accounts (of the website, unless shared)
// with their default billing address, once per email.
func (r *Reader) Customers(ctx context.Context, fn func(shopify.Customer) error) error {
	groups := map[int64]string{}
	if rows, err := r.db.QueryContext(ctx, `SELECT customer_group_id, customer_group_code FROM `+r.t("customer_group")); err == nil {
		for rows.Next() {
			var id int64
			var code string
			if rows.Scan(&id, &code) == nil {
				groups[id] = code
			}
		}
		rows.Close()
	}
	rows, err := r.db.QueryContext(ctx, `SELECT c.entity_id, c.email, COALESCE(c.firstname, ''), COALESCE(c.lastname, ''), COALESCE(c.password_hash, ''),
		COALESCE(c.group_id, 0), COALESCE(a.company, ''), COALESCE(a.street, ''), COALESCE(a.city, ''), COALESCE(a.postcode, ''),
		COALESCE(a.country_id, ''), COALESCE(reg.code, a.region, ''), COALESCE(a.telephone, '')
		FROM `+r.t("customer_entity")+` c
		LEFT JOIN `+r.t("customer_address_entity")+` a ON a.entity_id = COALESCE(c.default_billing, c.default_shipping)
		LEFT JOIN `+r.t("directory_country_region")+` reg ON reg.region_id = a.region_id
		WHERE `+strings.ReplaceAll(strings.ReplaceAll(r.customerWhere(), "email", "c.email"), "website_id", "c.website_id")+`
		ORDER BY c.entity_id`, r.customerArgs()...)
	if err != nil {
		return err
	}
	type row struct {
		cu    shopify.Customer
		group int64
	}
	list := []row{}
	for rows.Next() {
		var id int64
		var x row
		var street, hash string
		if err := rows.Scan(&id, &x.cu.Email, &x.cu.FirstName, &x.cu.LastName, &hash, &x.group, &x.cu.Company, &street, &x.cu.City,
			&x.cu.Zip, &x.cu.Country, &x.cu.Province, &x.cu.Phone); err != nil {
			rows.Close()
			return err
		}
		lines := strings.Split(strings.ReplaceAll(street, "\r", ""), "\n")
		x.cu.Address1 = strings.TrimSpace(lines[0])
		if len(lines) > 1 {
			x.cu.Address2 = strings.TrimSpace(strings.Join(lines[1:], " "))
		}
		x.cu.PasswordHash = passwordHash(hash)
		list = append(list, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, x := range list {
		if err := ctx.Err(); err != nil {
			return err
		}
		cu := x.cu
		cu.Email = strings.ToLower(strings.TrimSpace(cu.Email))
		if cu.Email == "" || seen[cu.Email] || !strings.Contains(cu.Email, "@") {
			continue
		}
		seen[cu.Email] = true
		if g := strings.TrimSpace(groups[x.group]); g != "" && !strings.EqualFold(g, "General") && !strings.EqualFold(g, "NOT LOGGED IN") {
			cu.Tags = []string{g}
		}
		if err := fn(cu); err != nil {
			return err
		}
	}
	return nil
}

// ResolveOnly turns Magento product addresses ("/radiant-tee.html",
// "https://shop/women/radiant-tee.html": a URL key of any store view) into
// the handles the import gives those products; anything else is kept as is.
func (r *Reader) ResolveOnly(ctx context.Context, only []string) []string {
	if len(only) == 0 {
		return only
	}
	// the handles as Products gives them, and every URL key of every
	// store view to its product
	handles, byKey := map[int64]string{}, map[string]int64{}
	if list, err := r.products(ctx); err == nil {
		links, linkID := []int64{}, map[int64]int64{}
		for _, p := range list {
			links = append(links, p.link)
			linkID[p.link] = p.id
		}
		if vals, err := r.values(ctx, "catalog_product_entity", r.productLink, r.productAttrs, []string{"name", "url_key"}, links); err == nil {
			seen := map[string]bool{}
			for _, p := range list {
				if v := vals[p.link]; strings.TrimSpace(v["name"]) != "" {
					handles[p.id] = uniqueHandle(seen, v["url_key"], strings.TrimSpace(v["name"]), p.id)
				}
			}
		}
		if a, ok := r.productAttrs["url_key"]; ok {
			if rows, err := r.db.QueryContext(ctx, `SELECT `+r.productLink+`, value FROM `+r.t("catalog_product_entity_varchar")+`
				WHERE attribute_id = ? AND value <> ''`, a.id); err == nil {
				for rows.Next() {
					var link int64
					var key string
					if rows.Scan(&link, &key) == nil {
						if id, ok := linkID[link]; ok {
							byKey[strings.ToLower(key)] = id
						}
					}
				}
				rows.Close()
			}
		}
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
			seg = strings.TrimSuffix(strings.TrimSuffix(seg, ".html"), ".htm")
			if id, ok := byKey[strings.ToLower(seg)]; ok && handles[id] != "" {
				h = handles[id]
			} else if strings.Contains(h, "/") || strings.HasSuffix(strings.ToLower(h), ".html") {
				if s := woo.Slugify(seg); s != "" {
					h = s
				}
			}
			out = append(out, h)
		}
	}
	return out
}

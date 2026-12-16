package odoo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
)

// dbBackend reads Odoo's PostgreSQL database (only SELECT, in read-only
// transactions).
type dbBackend struct {
	db       *sql.DB
	password string
	lang     string
	// cols: table → column → data type (jsonb: a translated field)
	cols    map[string]map[string]string
	website int64 // the default website
}

func openDB(ctx context.Context, c Conn) (*dbBackend, error) {
	u := url.URL{Scheme: "postgres", User: url.UserPassword(c.User, c.Password), Host: net.JoinHostPort(c.Host, strconv.Itoa(c.Port)), Path: "/" + c.Database}
	q := url.Values{}
	mode := c.TLS
	if mode == "" {
		mode = "prefer"
	}
	q.Set("sslmode", mode)
	q.Set("connect_timeout", "10")
	u.RawQuery = q.Encode()
	cfg, err := pgx.ParseConfig(u.String())
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSettings, cleanErr(err, c.Password))
	}
	cfg.RuntimeParams["default_transaction_read_only"] = "on"
	cfg.RuntimeParams["application_name"] = "cwmerch-import"
	db := stdlib.OpenDB(*cfg)
	db.SetMaxOpenConns(2)
	db.SetConnMaxLifetime(5 * time.Minute)
	pctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := db.PingContext(pctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("%w: %v", ErrConnection, cleanErr(err, c.Password))
	}
	b := &dbBackend{db: db, password: c.Password, lang: "en_US", cols: map[string]map[string]string{}}
	rows, err := db.QueryContext(ctx, `SELECT table_name, column_name, data_type FROM information_schema.columns WHERE table_schema = current_schema()`)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("%w: %v", ErrConnection, cleanErr(err, c.Password))
	}
	defer rows.Close()
	for rows.Next() {
		var t, col, typ string
		if rows.Scan(&t, &col, &typ) == nil {
			if b.cols[t] == nil {
				b.cols[t] = map[string]string{}
			}
			b.cols[t][col] = typ
		}
	}
	if b.cols["ir_module_module"] == nil || b.cols["res_partner"] == nil {
		_ = db.Close()
		return nil, ErrNotOdoo
	}
	return b, nil
}

// cleanErr keeps the password out of an error message.
func cleanErr(err error, secret string) string {
	msg := err.Error()
	if secret != "" {
		msg = strings.ReplaceAll(msg, secret, "****")
		msg = strings.ReplaceAll(msg, url.QueryEscape(secret), "****")
	}
	return msg
}

func (b *dbBackend) close() error           { return b.db.Close() }
func (b *dbBackend) setLang(l string)       { b.lang = l }
func (b *dbBackend) hasTable(t string) bool { return b.cols[t] != nil }
func (b *dbBackend) has(t, col string) bool { _, ok := b.cols[t][col]; return ok }

// tr is a column's value in the chosen language (” when it doesn't exist).
func (b *dbBackend) tr(alias, table, col string) string {
	typ, ok := b.cols[table][col]
	if !ok {
		return "''"
	}
	ref := alias + "." + col
	if typ == "jsonb" {
		lang := strings.ReplaceAll(b.lang, "'", "")
		return fmt.Sprintf("COALESCE(NULLIF(%s->>'%s', ''), %s->>'en_US', (SELECT v FROM jsonb_each_text(%s) AS e(k, v) LIMIT 1), '')", ref, lang, ref, ref)
	}
	return "COALESCE(" + ref + "::text, '')"
}

// colOr is a column, else a default expression.
func (b *dbBackend) colOr(alias, table, col, def string) string {
	if b.has(table, col) {
		return alias + "." + col
	}
	return def
}

func (b *dbBackend) err(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%w: %v", ErrConnection, cleanErr(err, b.password))
}

// ids parses an aggregated list of ids ("1,2,3").
func ids(s sql.NullString) []int64 {
	var out []int64
	for _, p := range strings.Split(s.String, ",") {
		if n, err := strconv.ParseInt(strings.TrimSpace(p), 10, 64); err == nil && n != 0 {
			out = append(out, n)
		}
	}
	return out
}

func isMissing(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && (pe.Code == "42P01" || pe.Code == "42703")
}

func (b *dbBackend) meta(ctx context.Context) (meta, error) {
	var m meta
	var version sql.NullString
	if err := b.db.QueryRowContext(ctx, `SELECT latest_version FROM ir_module_module WHERE name = 'base' AND state = 'installed'`).Scan(&version); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return m, ErrNotOdoo
		}
		return m, b.err(err)
	}
	m.version = version.String
	if major, err := strconv.Atoi(strings.SplitN(m.version, ".", 2)[0]); err != nil || major < 16 {
		return m, ErrVersion
	}
	_ = b.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM ir_module_module WHERE name = 'website_sale' AND state = 'installed')`).Scan(&m.website)
	company := int64(0)
	if b.hasTable("website") {
		var lang sql.NullString
		var name sql.NullString
		if err := b.db.QueryRowContext(ctx, `SELECT w.id, w.name, w.company_id, l.code FROM website w LEFT JOIN res_lang l ON l.id = w.default_lang_id
			ORDER BY w.sequence, w.id LIMIT 1`).Scan(&b.website, &name, &company, &lang); err == nil {
			m.defaultLang, m.name = lang.String, name.String
		}
	}
	var cname, cur, plang sql.NullString
	err := b.db.QueryRowContext(ctx, `SELECT co.name, cu.name, p.lang FROM res_company co LEFT JOIN res_currency cu ON cu.id = co.currency_id
		LEFT JOIN res_partner p ON p.id = co.partner_id WHERE co.id = $1 OR $1 = 0 ORDER BY co.id LIMIT 1`, company).Scan(&cname, &cur, &plang)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return m, b.err(err)
	}
	m.currency = cur.String
	if m.name == "" || m.name == "My Website" {
		m.name = cname.String
	}
	if m.defaultLang == "" {
		m.defaultLang = plang.String
	}
	rows, err := b.db.QueryContext(ctx, `SELECT code, name FROM res_lang WHERE active ORDER BY id`)
	if err != nil {
		return m, b.err(err)
	}
	defer rows.Close()
	for rows.Next() {
		var l Language
		if rows.Scan(&l.Code, &l.Name) == nil {
			l.Default = l.Code == m.defaultLang
			m.languages = append(m.languages, l)
		}
	}
	var lbs sql.NullString
	_ = b.db.QueryRowContext(ctx, `SELECT value FROM ir_config_parameter WHERE key = 'product.weight_in_lbs'`).Scan(&lbs)
	m.weightLbs = lbs.String == "1"
	return m, nil
}

// pageFilter keeps the website's own pages out (home, contact...).
const pageFilter = `wp.url NOT IN ('/', '/contactus', '/contactus-thank-you', '/shop', '/blog', '/website/info', '/event', '/jobs', '/forum')
	AND wp.url NOT LIKE '/website/%'`

func (b *dbBackend) customerWhere() string {
	orders := ""
	if b.hasTable("sale_order") {
		orders = ` OR p.id IN (SELECT partner_id FROM sale_order WHERE state IN ('sale', 'done'))`
	}
	return `p.active AND COALESCE(p.email, '') LIKE '%@%'
		AND (COALESCE(p.customer_rank, 0) > 0 OR EXISTS (SELECT 1 FROM res_users u WHERE u.partner_id = p.id AND u.share AND u.active)` + orders + `)
		AND NOT EXISTS (SELECT 1 FROM res_users u WHERE u.partner_id = p.id AND NOT u.share)
		AND COALESCE(p.commercial_partner_id, p.id) NOT IN (SELECT partner_id FROM res_company WHERE partner_id IS NOT NULL)`
}

func (b *dbBackend) counts(ctx context.Context, website bool) (counts, error) {
	var n counts
	catTable := "product_category"
	if website {
		catTable = "product_public_category"
	}
	q := []struct {
		dst   *int64
		ok    bool
		query string
	}{
		{&n.categories, b.hasTable(catTable), `SELECT COUNT(*) FROM ` + catTable},
		{&n.products, true, `SELECT COUNT(*) FROM product_template WHERE active AND sale_ok`},
		{&n.variants, true, `SELECT COUNT(*) FROM product_product pp JOIN product_template pt ON pt.id = pp.product_tmpl_id WHERE pp.active AND pt.active AND pt.sale_ok`},
		{&n.images, true, `SELECT COUNT(*) FROM ir_attachment a WHERE a.res_field = 'image_1920' AND ((a.res_model = 'product.image')
			OR (a.res_model = 'product.template' AND a.res_id IN (SELECT id FROM product_template WHERE active AND sale_ok)))`},
		{&n.customers, true, `SELECT COUNT(DISTINCT LOWER(p.email)) FROM res_partner p WHERE ` + b.customerWhere()},
		{&n.orders, b.hasTable("sale_order"), `SELECT COUNT(*) FROM sale_order WHERE state IN ('sale', 'done', 'cancel')`},
		{&n.pages, b.hasTable("website_page"), `SELECT COUNT(*) FROM website_page wp WHERE ` + pageFilter},
		{&n.posts, b.hasTable("blog_post"), `SELECT COUNT(*) FROM blog_post WHERE ` + b.colOr("blog_post", "blog_post", "active", "TRUE")},
	}
	for _, c := range q {
		if !c.ok {
			continue
		}
		if err := b.db.QueryRowContext(ctx, c.query).Scan(c.dst); err != nil && !isMissing(err) {
			return n, b.err(err)
		}
	}
	return n, nil
}

func (b *dbBackend) categories(ctx context.Context, website bool) ([]catRow, error) {
	var query string
	if website {
		if !b.hasTable("product_public_category") {
			return nil, nil
		}
		query = `SELECT c.id, COALESCE(c.parent_id, 0), COALESCE(c.sequence, 0), ` + b.tr("c", "product_public_category", "name") + `, ` +
			b.tr("c", "product_public_category", "website_description") + ` FROM product_public_category c ORDER BY c.id`
	} else {
		query = `SELECT c.id, COALESCE(c.parent_id, 0), 0, ` + b.tr("c", "product_category", "name") + `, '' FROM product_category c ORDER BY c.id`
	}
	rows, err := b.db.QueryContext(ctx, query)
	if err != nil {
		return nil, b.err(err)
	}
	defer rows.Close()
	var out []catRow
	for rows.Next() {
		var c catRow
		if err := rows.Scan(&c.ID, &c.Parent, &c.Seq, &c.Name, &c.Desc); err != nil {
			return nil, b.err(err)
		}
		out = append(out, c)
	}
	return out, b.err(rows.Err())
}

// names reads an id → translated name table.
func (b *dbBackend) names(ctx context.Context, table string) (map[int64]string, error) {
	out := map[int64]string{}
	if !b.hasTable(table) {
		return out, nil
	}
	rows, err := b.db.QueryContext(ctx, `SELECT t.id, `+b.tr("t", table, "name")+` FROM `+table+` t`)
	if err != nil {
		return nil, b.err(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var n string
		if rows.Scan(&id, &n) == nil {
			out[id] = n
		}
	}
	return out, b.err(rows.Err())
}

func (b *dbBackend) tags(ctx context.Context) (map[int64]string, error) {
	return b.names(ctx, "product_tag")
}
func (b *dbBackend) partnerTags(ctx context.Context) (map[int64]string, error) {
	return b.names(ctx, "res_partner_category")
}

func (b *dbBackend) taxes(ctx context.Context) (map[int64]taxRow, error) {
	included := "FALSE"
	switch {
	case b.has("account_tax", "price_include"):
		included = "COALESCE(t.price_include, FALSE)"
	case b.has("account_tax", "price_include_override"):
		included = "COALESCE(t.price_include_override, '') = 'tax_included'"
	}
	rows, err := b.db.QueryContext(ctx, `SELECT t.id, `+b.tr("t", "account_tax", "name")+`, COALESCE(t.amount, 0)::float8, t.amount_type = 'percent', `+
		included+` FROM account_tax t`)
	if err != nil {
		if isMissing(err) {
			return map[int64]taxRow{}, nil
		}
		return nil, b.err(err)
	}
	defer rows.Close()
	out := map[int64]taxRow{}
	for rows.Next() {
		var t taxRow
		if err := rows.Scan(&t.ID, &t.Name, &t.Amount, &t.Percent, &t.Included); err != nil {
			return nil, b.err(err)
		}
		out[t.ID] = t
	}
	return out, b.err(rows.Err())
}

func (b *dbBackend) templates(ctx context.Context, website bool) ([]tmplRow, error) {
	const T = "product_template"
	desc := "''"
	switch {
	case b.has(T, "description_ecommerce"):
		desc = b.tr("t", T, "description_ecommerce")
	case b.has(T, "website_description"):
		desc = b.tr("t", T, "website_description")
	}
	storable := "t.type = 'product'"
	if b.has(T, "is_storable") {
		storable = "COALESCE(t.is_storable, FALSE)"
	}
	categs := "t.categ_id::text"
	if website {
		categs = `(SELECT string_agg(r.product_public_category_id::text, ',') FROM product_public_category_product_template_rel r WHERE r.product_template_id = t.id)`
		if !b.hasTable("product_public_category_product_template_rel") {
			categs = "''"
		}
	}
	tags := "''"
	if b.hasTable("product_tag_product_template_rel") {
		tags = `(SELECT string_agg(r.product_tag_id::text, ',') FROM product_tag_product_template_rel r WHERE r.product_template_id = t.id)`
	}
	taxes := "''"
	if b.hasTable("product_taxes_rel") {
		taxes = `(SELECT string_agg(r.tax_id::text, ',' ORDER BY r.tax_id) FROM product_taxes_rel r WHERE r.prod_id = t.id)`
	}
	order := "t.id"
	if b.has(T, "website_sequence") {
		order = "t.website_sequence, t.id"
	}
	rows, err := b.db.QueryContext(ctx, `SELECT t.id, `+b.tr("t", T, "name")+`, `+b.tr("t", T, "seo_name")+`, `+desc+`, `+b.tr("t", T, "description_sale")+`, `+
		b.tr("t", T, "website_meta_title")+`, `+b.tr("t", T, "website_meta_description")+`, COALESCE(t.list_price, 0)::float8, `+
		`COALESCE(`+b.colOr("t", T, "compare_list_price", "0")+`, 0)::float8, COALESCE(`+b.colOr("t", T, "is_published", "FALSE")+`, FALSE), `+
		`COALESCE(t.sale_ok, FALSE), `+storable+`, t.type = 'service', COALESCE(`+b.colOr("t", T, "allow_out_of_stock_order", "FALSE")+`, FALSE), `+
		categs+`, `+tags+`, `+taxes+` FROM product_template t WHERE t.active AND t.sale_ok ORDER BY `+order)
	if err != nil {
		return nil, b.err(err)
	}
	defer rows.Close()
	var out []tmplRow
	for rows.Next() {
		var t tmplRow
		var c, tg, tx sql.NullString
		if err := rows.Scan(&t.ID, &t.Name, &t.Slug, &t.Desc, &t.Short, &t.MetaTitle, &t.MetaDesc, &t.Price, &t.Compare, &t.Published, &t.SaleOK,
			&t.Storable, &t.Service, &t.AllowOOS, &c, &tg, &tx); err != nil {
			return nil, b.err(err)
		}
		t.Categs, t.Tags, t.Taxes = ids(c), ids(tg), ids(tx)
		out = append(out, t)
	}
	return out, b.err(rows.Err())
}

func (b *dbBackend) attributes(ctx context.Context) (map[int64]attrRow, error) {
	rows, err := b.db.QueryContext(ctx, `SELECT a.id, COALESCE(a.sequence, 0), `+b.tr("a", "product_attribute", "name")+`, COALESCE(a.create_variant, '') = 'no_variant'
		FROM product_attribute a`)
	if err != nil {
		return nil, b.err(err)
	}
	defer rows.Close()
	out := map[int64]attrRow{}
	for rows.Next() {
		var a attrRow
		if err := rows.Scan(&a.ID, &a.Seq, &a.Name, &a.NoVariant); err != nil {
			return nil, b.err(err)
		}
		out[a.ID] = a
	}
	return out, b.err(rows.Err())
}

func (b *dbBackend) values(ctx context.Context) (map[int64]valueRow, error) {
	rows, err := b.db.QueryContext(ctx, `SELECT v.id, v.attribute_id, COALESCE(v.sequence, 0), `+b.tr("v", "product_attribute_value", "name")+` FROM product_attribute_value v`)
	if err != nil {
		return nil, b.err(err)
	}
	defer rows.Close()
	out := map[int64]valueRow{}
	for rows.Next() {
		var v valueRow
		if err := rows.Scan(&v.ID, &v.Attr, &v.Seq, &v.Name); err != nil {
			return nil, b.err(err)
		}
		out[v.ID] = v
	}
	return out, b.err(rows.Err())
}

func (b *dbBackend) lines(ctx context.Context) ([]lineRow, error) {
	rows, err := b.db.QueryContext(ctx, `SELECT l.id, l.product_tmpl_id, l.attribute_id, COALESCE(l.sequence, 0),
		(SELECT string_agg(r.product_attribute_value_id::text, ',') FROM product_attribute_value_product_template_attribute_line_rel r
			WHERE r.product_template_attribute_line_id = l.id)
		FROM product_template_attribute_line l WHERE `+b.colOr("l", "product_template_attribute_line", "active", "TRUE"))
	if err != nil {
		return nil, b.err(err)
	}
	defer rows.Close()
	var out []lineRow
	for rows.Next() {
		var l lineRow
		var v sql.NullString
		if err := rows.Scan(&l.ID, &l.Tmpl, &l.Attr, &l.Seq, &v); err != nil {
			return nil, b.err(err)
		}
		l.Values = ids(v)
		out = append(out, l)
	}
	return out, b.err(rows.Err())
}

func (b *dbBackend) ptavs(ctx context.Context) (map[int64]ptavRow, error) {
	rows, err := b.db.QueryContext(ctx, `SELECT p.id, p.product_tmpl_id, p.attribute_id, p.product_attribute_value_id, COALESCE(p.price_extra, 0)::float8
		FROM product_template_attribute_value p`)
	if err != nil {
		return nil, b.err(err)
	}
	defer rows.Close()
	out := map[int64]ptavRow{}
	for rows.Next() {
		var p ptavRow
		if err := rows.Scan(&p.ID, &p.Tmpl, &p.Attr, &p.Value, &p.Extra); err != nil {
			return nil, b.err(err)
		}
		out[p.ID] = p
	}
	return out, b.err(rows.Err())
}

func (b *dbBackend) variants(ctx context.Context) ([]variantRow, error) {
	weight := "COALESCE(t.weight, 0)::float8"
	if b.has("product_product", "weight") {
		weight = "COALESCE(p.weight, t.weight, 0)::float8"
	}
	rows, err := b.db.QueryContext(ctx, `SELECT p.id, p.product_tmpl_id, COALESCE(p.default_code, ''), COALESCE(p.barcode, ''),
		(SELECT string_agg(c.product_template_attribute_value_id::text, ',') FROM product_variant_combination c WHERE c.product_product_id = p.id), `+weight+`
		FROM product_product p JOIN product_template t ON t.id = p.product_tmpl_id WHERE p.active AND t.active AND t.sale_ok ORDER BY p.id`)
	if err != nil {
		return nil, b.err(err)
	}
	defer rows.Close()
	var out []variantRow
	for rows.Next() {
		var v variantRow
		var c sql.NullString
		if err := rows.Scan(&v.ID, &v.Tmpl, &v.Code, &v.Barcode, &c, &v.Weight); err != nil {
			return nil, b.err(err)
		}
		v.PTAVs = ids(c)
		out = append(out, v)
	}
	return out, b.err(rows.Err())
}

func (b *dbBackend) quantities(ctx context.Context) (map[int64]float64, error) {
	out := map[int64]float64{}
	if !b.hasTable("stock_quant") {
		return out, nil
	}
	rows, err := b.db.QueryContext(ctx, `SELECT q.product_id, SUM(q.quantity)::float8 FROM stock_quant q JOIN stock_location l ON l.id = q.location_id
		WHERE l.usage = 'internal' GROUP BY q.product_id`)
	if err != nil {
		return nil, b.err(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var q float64
		if rows.Scan(&id, &q) == nil {
			out[id] = q
		}
	}
	return out, b.err(rows.Err())
}

func (b *dbBackend) productImages(ctx context.Context) ([]imageRow, error) {
	if !b.hasTable("product_image") {
		return nil, nil
	}
	rows, err := b.db.QueryContext(ctx, `SELECT i.id, i.product_tmpl_id, COALESCE(i.sequence, 0), `+b.tr("i", "product_image", "name")+`
		FROM product_image i WHERE i.product_tmpl_id IS NOT NULL`)
	if err != nil {
		return nil, b.err(err)
	}
	defer rows.Close()
	var out []imageRow
	for rows.Next() {
		var im imageRow
		if err := rows.Scan(&im.ID, &im.Tmpl, &im.Seq, &im.Name); err != nil {
			return nil, b.err(err)
		}
		out = append(out, im)
	}
	return out, b.err(rows.Err())
}

func (b *dbBackend) withImage(ctx context.Context, model, field string) (map[int64]bool, error) {
	rows, err := b.db.QueryContext(ctx, `SELECT DISTINCT res_id FROM ir_attachment WHERE res_model = $1 AND res_field = $2 AND res_id IS NOT NULL`, model, field)
	if err != nil {
		return nil, b.err(err)
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			out[id] = true
		}
	}
	return out, b.err(rows.Err())
}

func (b *dbBackend) partners(ctx context.Context, list []int64) ([]partnerRow, error) {
	tags := "''"
	if b.hasTable("res_partner_res_partner_category_rel") {
		tags = `(SELECT string_agg(r.category_id::text, ',') FROM res_partner_res_partner_category_rel r WHERE r.partner_id = p.id)`
	}
	company := "''"
	if b.has("res_partner", "commercial_company_name") {
		company = "CASE WHEN p.is_company THEN COALESCE(p.name, '') ELSE COALESCE(p.commercial_company_name, '') END"
	}
	query := `SELECT p.id, COALESCE(p.name, ''), COALESCE(p.email, ''), COALESCE(p.phone, ''), COALESCE(` + b.colOr("p", "res_partner", "mobile", "''") + `, ''),
		COALESCE(p.street, ''), COALESCE(p.street2, ''), COALESCE(p.city, ''), COALESCE(p.zip, ''), COALESCE(s.code, ''), COALESCE(c.code, ''),
		` + company + `, COALESCE(p.comment::text, ''), ` + tags + `
		FROM res_partner p LEFT JOIN res_country_state s ON s.id = p.state_id LEFT JOIN res_country c ON c.id = p.country_id`
	var rows *sql.Rows
	var err error
	if list == nil {
		rows, err = b.db.QueryContext(ctx, query+` WHERE `+b.customerWhere()+` ORDER BY p.id`)
	} else {
		rows, err = b.db.QueryContext(ctx, query+` WHERE p.id = ANY($1)`, list)
	}
	if err != nil {
		return nil, b.err(err)
	}
	defer rows.Close()
	var out []partnerRow
	for rows.Next() {
		var p partnerRow
		var t sql.NullString
		if err := rows.Scan(&p.ID, &p.Name, &p.Email, &p.Phone, &p.Mobile, &p.Street, &p.Street2, &p.City, &p.Zip, &p.State, &p.Country,
			&p.Company, &p.Comment, &t); err != nil {
			return nil, b.err(err)
		}
		p.Tags = ids(t)
		out = append(out, p)
	}
	return out, b.err(rows.Err())
}

func (b *dbBackend) orders(ctx context.Context, after int64, limit int) ([]orderRow, error) {
	if !b.hasTable("sale_order") {
		return nil, nil
	}
	rows, err := b.db.QueryContext(ctx, `SELECT o.id, COALESCE(o.name, ''), o.state, COALESCE(o.invoice_status, ''), COALESCE(cu.name, ''),
		COALESCE(o.client_order_ref, ''), o.date_order, o.partner_id, COALESCE(o.partner_invoice_id, o.partner_id), COALESCE(o.partner_shipping_id, o.partner_id),
		COALESCE(o.amount_untaxed, 0)::float8, COALESCE(o.amount_tax, 0)::float8, COALESCE(o.amount_total, 0)::float8
		FROM sale_order o LEFT JOIN res_currency cu ON cu.id = o.currency_id
		WHERE o.state IN ('sale', 'done', 'cancel') AND o.id > $1 ORDER BY o.id LIMIT $2`, after, limit)
	if err != nil {
		return nil, b.err(err)
	}
	defer rows.Close()
	var out []orderRow
	for rows.Next() {
		var o orderRow
		var d sql.NullTime
		if err := rows.Scan(&o.ID, &o.Name, &o.State, &o.InvoiceStatus, &o.Currency, &o.Ref, &d, &o.Partner, &o.Invoice, &o.Shipping,
			&o.Untaxed, &o.Tax, &o.Total); err != nil {
			return nil, b.err(err)
		}
		if d.Valid {
			o.Date = d.Time.UTC()
		}
		out = append(out, o)
	}
	return out, b.err(rows.Err())
}

func (b *dbBackend) orderLines(ctx context.Context, orderIDs []int64) ([]orderLineRow, error) {
	const T = "sale_order_line"
	taxes := "''"
	if b.hasTable("account_tax_sale_order_line_rel") {
		taxes = `(SELECT string_agg(r.account_tax_id::text, ',' ORDER BY r.account_tax_id) FROM account_tax_sale_order_line_rel r WHERE r.sale_order_line_id = l.id)`
	}
	rows, err := b.db.QueryContext(ctx, `SELECT l.id, l.order_id, COALESCE(l.product_id, 0), COALESCE(l.name, ''), COALESCE(l.display_type, ''),
		COALESCE(l.product_uom_qty, 0)::float8, COALESCE(l.price_unit, 0)::float8, COALESCE(l.discount, 0)::float8, COALESCE(l.price_subtotal, 0)::float8,
		COALESCE(l.price_tax, 0)::float8, COALESCE(l.price_total, 0)::float8, COALESCE(`+b.colOr("l", T, "is_delivery", "FALSE")+`, FALSE),
		COALESCE(`+b.colOr("l", T, "is_reward_line", "FALSE")+`, FALSE), `+taxes+`
		FROM sale_order_line l WHERE l.order_id = ANY($1) ORDER BY l.order_id, l.sequence, l.id`, orderIDs)
	if err != nil {
		return nil, b.err(err)
	}
	defer rows.Close()
	var out []orderLineRow
	for rows.Next() {
		var l orderLineRow
		var t sql.NullString
		if err := rows.Scan(&l.ID, &l.Order, &l.Product, &l.Name, &l.Display, &l.Qty, &l.PriceUnit, &l.Discount, &l.Subtotal, &l.Tax, &l.Total,
			&l.Delivery, &l.Reward, &t); err != nil {
			return nil, b.err(err)
		}
		l.Taxes = ids(t)
		out = append(out, l)
	}
	return out, b.err(rows.Err())
}

func (b *dbBackend) pages(ctx context.Context) ([]pageRow, error) {
	if !b.hasTable("website_page") {
		return nil, nil
	}
	const T = "website_page"
	rows, err := b.db.QueryContext(ctx, `SELECT wp.id, COALESCE(wp.url, ''), `+b.tr("v", "ir_ui_view", "name")+`, `+b.tr("v", "ir_ui_view", "arch_db")+`, `+
		b.tr("wp", T, "website_meta_title")+`, `+b.tr("wp", T, "website_meta_description")+`, COALESCE(`+b.colOr("wp", T, "is_published", "TRUE")+`, FALSE), `+
		b.colOr("wp", T, "date_publish", "NULL::timestamp")+`
		FROM website_page wp JOIN ir_ui_view v ON v.id = wp.view_id WHERE `+pageFilter+` ORDER BY wp.id`)
	if err != nil {
		return nil, b.err(err)
	}
	defer rows.Close()
	var out []pageRow
	for rows.Next() {
		var p pageRow
		var d sql.NullTime
		if err := rows.Scan(&p.ID, &p.URL, &p.Name, &p.Arch, &p.MetaTitle, &p.MetaDesc, &p.Published, &d); err != nil {
			return nil, b.err(err)
		}
		if d.Valid {
			t := d.Time.UTC()
			p.Date = &t
		}
		out = append(out, p)
	}
	return out, b.err(rows.Err())
}

func (b *dbBackend) posts(ctx context.Context) ([]postRow, error) {
	if !b.hasTable("blog_post") {
		return nil, nil
	}
	const T = "blog_post"
	rows, err := b.db.QueryContext(ctx, `SELECT bp.id, `+b.tr("bp", T, "name")+`, `+b.tr("bp", T, "subtitle")+`, `+b.tr("bp", T, "content")+`, `+
		b.tr("bp", T, "website_meta_title")+`, `+b.tr("bp", T, "website_meta_description")+`, COALESCE(bp.cover_properties, ''), `+b.tr("bb", "blog_blog", "name")+`,
		COALESCE(`+b.colOr("bp", T, "is_published", "TRUE")+`, FALSE), COALESCE(`+b.colOr("bp", T, "published_date", "NULL::timestamp")+`, bp.post_date, bp.create_date)
		FROM blog_post bp LEFT JOIN blog_blog bb ON bb.id = bp.blog_id WHERE `+b.colOr("bp", T, "active", "TRUE")+` ORDER BY bp.id`)
	if err != nil {
		return nil, b.err(err)
	}
	defer rows.Close()
	var out []postRow
	for rows.Next() {
		var p postRow
		var d sql.NullTime
		if err := rows.Scan(&p.ID, &p.Name, &p.Subtitle, &p.Content, &p.MetaTitle, &p.MetaDesc, &p.Cover, &p.Blog, &p.Published, &d); err != nil {
			return nil, b.err(err)
		}
		if d.Valid {
			t := d.Time.UTC()
			p.Date = &t
		}
		out = append(out, p)
	}
	return out, b.err(rows.Err())
}

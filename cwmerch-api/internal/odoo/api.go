package odoo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// apiBackend reads Odoo through its external API (JSON-RPC: /jsonrpc,
// common.authenticate then object.execute_kw), with a user's API key: it
// sees what that user may see (an administrator sees everything needed).
type apiBackend struct {
	url, db, login, key string
	uid                 int64
	lang                string
	client              *http.Client
	seq                 atomic.Int64
	fields              map[string]map[string]bool // model → its fields (nil: the model doesn't exist)
	website             int64
}

// rpcError is Odoo's answer to a failed call.
type rpcError struct {
	Message string `json:"message"`
	Data    struct {
		Name    string `json:"name"`
		Message string `json:"message"`
	} `json:"data"`
}

func (e *rpcError) Error() string {
	if e.Data.Message != "" {
		return e.Data.Message
	}
	return e.Message
}

func openAPI(ctx context.Context, c *Conn) (*apiBackend, error) {
	b := &apiBackend{url: c.URL, db: c.Database, login: c.Login, key: c.APIKey, lang: "en_US",
		client: &http.Client{Timeout: 2 * time.Minute}, fields: map[string]map[string]bool{}}
	var version struct {
		ServerVersion string `json:"server_version"`
	}
	if err := b.call(ctx, "common", "version", []any{}, &version); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrConnection, b.clean(err))
	}
	if b.db == "" {
		var dbs []string
		if err := b.call(ctx, "db", "list", []any{}, &dbs); err != nil || len(dbs) != 1 {
			return nil, fmt.Errorf("%w: the database name is required (it could not be found alone)", ErrSettings)
		}
		b.db, c.Database = dbs[0], dbs[0]
	}
	if b.key == "" {
		return nil, fmt.Errorf("%w: API key is required", ErrSettings)
	}
	var uid any
	if err := b.call(ctx, "common", "authenticate", []any{b.db, b.login, b.key, map[string]any{}}, &uid); err != nil {
		var re *rpcError
		if errors.As(err, &re) && strings.Contains(strings.ToLower(re.Error()), "database") {
			return nil, fmt.Errorf("%w: %v", ErrSettings, b.clean(err))
		}
		return nil, fmt.Errorf("%w: %v", ErrConnection, b.clean(err))
	}
	n, ok := uid.(float64)
	if !ok || n <= 0 {
		return nil, ErrAuth
	}
	b.uid = int64(n)
	return b, nil
}

// clean keeps the API key out of an error message.
func (b *apiBackend) clean(err error) string { return cleanErr(err, b.key) }

// call posts one JSON-RPC call.
func (b *apiBackend) call(ctx context.Context, service, method string, args []any, out any) error {
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": "call", "id": b.seq.Add(1),
		"params": map[string]any{"service": service, "method": method, "args": args}})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.url+"/jsonrpc", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "cwmerch-import")
	resp, err := b.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 256<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d from %s/jsonrpc (is it an Odoo address?)", resp.StatusCode, b.url)
	}
	var r struct {
		Result json.RawMessage `json:"result"`
		Error  *rpcError       `json:"error"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return fmt.Errorf("not an Odoo answer from %s/jsonrpc", b.url)
	}
	if r.Error != nil {
		return r.Error
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(r.Result, out)
}

// exec runs a model's method (execute_kw) in the chosen language.
func (b *apiBackend) exec(ctx context.Context, model, method string, args []any, kw map[string]any, out any) error {
	if kw == nil {
		kw = map[string]any{}
	}
	c := map[string]any{"lang": b.lang}
	if extra, ok := kw["context"].(map[string]any); ok {
		for k, v := range extra {
			c[k] = v
		}
	}
	kw["context"] = c
	return b.call(ctx, "object", "execute_kw", []any{b.db, b.uid, b.key, model, method, args, kw}, out)
}

func (b *apiBackend) err(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%w: %v", ErrConnection, b.clean(err))
}

func (b *apiBackend) close() error     { b.client.CloseIdleConnections(); return nil }
func (b *apiBackend) setLang(l string) { b.lang = l }

// has tells a model's fields (fields_get, cached); a missing model has none.
func (b *apiBackend) modelFields(ctx context.Context, model string) map[string]bool {
	if f, ok := b.fields[model]; ok {
		return f
	}
	var res map[string]json.RawMessage
	if err := b.exec(ctx, model, "fields_get", []any{}, map[string]any{"attributes": []string{"type"}}, &res); err != nil {
		b.fields[model] = nil
		return nil
	}
	f := map[string]bool{}
	for k := range res {
		f[k] = true
	}
	b.fields[model] = f
	return f
}

func (b *apiBackend) hasModel(ctx context.Context, model string) bool {
	return b.modelFields(ctx, model) != nil
}
func (b *apiBackend) has(ctx context.Context, model, field string) bool {
	return b.modelFields(ctx, model)[field]
}

// keep are the fields among these the model has.
func (b *apiBackend) keep(ctx context.Context, model string, fields ...string) []string {
	f := b.modelFields(ctx, model)
	out := []string{}
	for _, x := range fields {
		if f[x] {
			out = append(out, x)
		}
	}
	return out
}

type record map[string]any

// searchRead reads all the matching records, 500 at a time.
func (b *apiBackend) searchRead(ctx context.Context, model string, domain []any, fields []string, order string, ctxExtra map[string]any) ([]record, error) {
	if domain == nil {
		domain = []any{}
	}
	var out []record
	for offset := 0; ; offset += 500 {
		kw := map[string]any{"fields": fields, "limit": 500, "offset": offset}
		if order != "" {
			kw["order"] = order
		}
		if ctxExtra != nil {
			kw["context"] = ctxExtra
		}
		var page []record
		if err := b.exec(ctx, model, "search_read", []any{domain}, kw, &page); err != nil {
			return nil, b.err(err)
		}
		out = append(out, page...)
		if len(page) < 500 {
			return out, nil
		}
	}
}

func (b *apiBackend) count(ctx context.Context, model string, domain []any) int64 {
	if !b.hasModel(ctx, model) {
		return 0
	}
	if domain == nil {
		domain = []any{}
	}
	var n int64
	if err := b.exec(ctx, model, "search_count", []any{domain}, nil, &n); err != nil {
		return 0
	}
	return n
}

// value readers (Odoo answers false for an empty field)
func (r record) str(k string) string {
	switch v := r[k].(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return ""
}
func (r record) num(k string) float64 { v, _ := r[k].(float64); return v }
func (r record) id(k string) int64    { v, _ := r[k].(float64); return int64(v) }
func (r record) boolean(k string) bool {
	v, _ := r[k].(bool)
	return v
}

// m2o is a many2one's id.
func (r record) m2o(k string) int64 {
	if a, ok := r[k].([]any); ok && len(a) > 0 {
		if f, ok := a[0].(float64); ok {
			return int64(f)
		}
	}
	return 0
}

// m2oName is a many2one's display name.
func (r record) m2oName(k string) string {
	if a, ok := r[k].([]any); ok && len(a) > 1 {
		s, _ := a[1].(string)
		return s
	}
	return ""
}

func (r record) m2m(k string) []int64 {
	a, _ := r[k].([]any)
	out := make([]int64, 0, len(a))
	for _, x := range a {
		if f, ok := x.(float64); ok {
			out = append(out, int64(f))
		}
	}
	return out
}

func (r record) time(k string) *time.Time {
	s := r.str(k)
	if s == "" {
		return nil
	}
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, s, time.UTC); err == nil {
			return &t
		}
	}
	return nil
}

func (b *apiBackend) meta(ctx context.Context) (meta, error) {
	var m meta
	var version struct {
		ServerVersion string `json:"server_version"`
	}
	if err := b.call(ctx, "common", "version", []any{}, &version); err != nil {
		return m, b.err(err)
	}
	m.version = strings.TrimPrefix(version.ServerVersion, "saas~")
	m.website = b.hasModel(ctx, "product.public.category")
	company := int64(0)
	if b.hasModel(ctx, "website") {
		ws, err := b.searchRead(ctx, "website", nil, b.keep(ctx, "website", "name", "company_id", "default_lang_id"), "sequence, id", nil)
		if err == nil && len(ws) > 0 {
			b.website, m.name, company = ws[0].id("id"), ws[0].str("name"), ws[0].m2o("company_id")
			if l := ws[0].m2o("default_lang_id"); l != 0 {
				if ls, err := b.searchRead(ctx, "res.lang", []any{[]any{"id", "=", l}}, []string{"code"}, "", map[string]any{"active_test": false}); err == nil && len(ls) > 0 {
					m.defaultLang = ls[0].str("code")
				}
			}
		}
	}
	dom := []any{}
	if company != 0 {
		dom = []any{[]any{"id", "=", company}}
	}
	cs, err := b.searchRead(ctx, "res.company", dom, []string{"name", "currency_id", "partner_id"}, "id", nil)
	if err != nil {
		return m, err
	}
	if len(cs) > 0 {
		m.currency = cs[0].m2oName("currency_id")
		if m.name == "" || m.name == "My Website" {
			m.name = cs[0].str("name")
		}
		if m.defaultLang == "" {
			if ps, err := b.searchRead(ctx, "res.partner", []any{[]any{"id", "=", cs[0].m2o("partner_id")}}, []string{"lang"}, "", nil); err == nil && len(ps) > 0 {
				m.defaultLang = ps[0].str("lang")
			}
		}
	}
	ls, err := b.searchRead(ctx, "res.lang", nil, []string{"code", "name"}, "id", nil)
	if err != nil {
		return m, err
	}
	for _, l := range ls {
		m.languages = append(m.languages, Language{Code: l.str("code"), Name: l.str("name"), Default: l.str("code") == m.defaultLang})
	}
	var lbs any
	if b.exec(ctx, "ir.config_parameter", "get_param", []any{"product.weight_in_lbs"}, nil, &lbs) == nil {
		m.weightLbs = fmt.Sprint(lbs) == "1"
	}
	return m, nil
}

var systemPages = []any{"/", "/contactus", "/contactus-thank-you", "/shop", "/blog", "/website/info", "/event", "/jobs", "/forum"}

func pageDomain() []any {
	return []any{[]any{"url", "not in", systemPages}, "!", []any{"url", "=like", "/website/%"}}
}

// customerDomain: partners with a sale and an email, not the shop's own
// users or companies.
func (b *apiBackend) customerDomain(ctx context.Context) []any {
	excluded := []int64{}
	if us, err := b.searchRead(ctx, "res.users", []any{[]any{"share", "=", false}}, []string{"partner_id"}, "", map[string]any{"active_test": false}); err == nil {
		for _, u := range us {
			excluded = append(excluded, u.m2o("partner_id"))
		}
	}
	if cs, err := b.searchRead(ctx, "res.company", nil, []string{"partner_id"}, "", nil); err == nil {
		for _, c := range cs {
			excluded = append(excluded, c.m2o("partner_id"))
		}
	}
	// with a sale, signed up on the website (portal users) or with an order
	buyers := []int64{}
	if b.hasModel(ctx, "sale.order") {
		var groups []record
		if b.exec(ctx, "sale.order", "read_group", []any{[]any{[]any{"state", "in", []string{"sale", "done"}}}, []string{"partner_id"}, []string{"partner_id"}},
			map[string]any{"lazy": false}, &groups) == nil {
			for _, g := range groups {
				buyers = append(buyers, g.m2o("partner_id"))
			}
		}
	}
	portal := []int64{}
	if us, err := b.searchRead(ctx, "res.users", []any{[]any{"share", "=", true}}, []string{"partner_id"}, "", nil); err == nil {
		for _, u := range us {
			portal = append(portal, u.m2o("partner_id"))
		}
	}
	companies := []int64{}
	if cs, err := b.searchRead(ctx, "res.company", nil, []string{"partner_id"}, "", nil); err == nil {
		for _, c := range cs {
			companies = append(companies, c.m2o("partner_id"))
		}
	}
	return []any{[]any{"email", "ilike", "@"}, []any{"id", "not in", excluded}, []any{"commercial_partner_id", "not in", companies},
		"|", "|", []any{"customer_rank", ">", 0}, []any{"id", "in", portal}, []any{"id", "in", buyers}}
}

func (b *apiBackend) counts(ctx context.Context, website bool) (counts, error) {
	var n counts
	if website {
		n.categories = b.count(ctx, "product.public.category", nil)
	} else {
		n.categories = b.count(ctx, "product.category", nil)
	}
	n.products = b.count(ctx, "product.template", []any{[]any{"sale_ok", "=", true}})
	n.variants = b.count(ctx, "product.product", []any{[]any{"sale_ok", "=", true}})
	n.images = b.count(ctx, "ir.attachment", []any{[]any{"res_field", "=", "image_1920"}, []any{"res_model", "in", []string{"product.template", "product.image"}}})
	n.customers = b.count(ctx, "res.partner", b.customerDomain(ctx))
	n.orders = b.count(ctx, "sale.order", []any{[]any{"state", "in", []string{"sale", "done", "cancel"}}})
	n.pages = b.count(ctx, "website.page", pageDomain())
	n.posts = b.count(ctx, "blog.post", nil)
	return n, nil
}

func (b *apiBackend) categories(ctx context.Context, website bool) ([]catRow, error) {
	model := "product.category"
	if website {
		model = "product.public.category"
	}
	if !b.hasModel(ctx, model) {
		return nil, nil
	}
	rs, err := b.searchRead(ctx, model, nil, b.keep(ctx, model, "name", "parent_id", "sequence", "website_description"), "id", nil)
	if err != nil {
		return nil, err
	}
	out := make([]catRow, 0, len(rs))
	for _, r := range rs {
		out = append(out, catRow{ID: r.id("id"), Parent: r.m2o("parent_id"), Seq: r.id("sequence"), Name: r.str("name"), Desc: r.str("website_description")})
	}
	return out, nil
}

func (b *apiBackend) names(ctx context.Context, model string) (map[int64]string, error) {
	out := map[int64]string{}
	if !b.hasModel(ctx, model) {
		return out, nil
	}
	rs, err := b.searchRead(ctx, model, nil, []string{"name"}, "id", map[string]any{"active_test": false})
	if err != nil {
		return nil, err
	}
	for _, r := range rs {
		out[r.id("id")] = r.str("name")
	}
	return out, nil
}

func (b *apiBackend) tags(ctx context.Context) (map[int64]string, error) {
	return b.names(ctx, "product.tag")
}
func (b *apiBackend) partnerTags(ctx context.Context) (map[int64]string, error) {
	return b.names(ctx, "res.partner.category")
}

func (b *apiBackend) taxes(ctx context.Context) (map[int64]taxRow, error) {
	out := map[int64]taxRow{}
	if !b.hasModel(ctx, "account.tax") {
		return out, nil
	}
	rs, err := b.searchRead(ctx, "account.tax", nil, b.keep(ctx, "account.tax", "name", "amount", "amount_type", "price_include", "price_include_override"), "id",
		map[string]any{"active_test": false})
	if err != nil {
		return nil, err
	}
	for _, r := range rs {
		t := taxRow{ID: r.id("id"), Name: r.str("name"), Amount: r.num("amount"), Percent: r.str("amount_type") == "percent",
			Included: r.boolean("price_include") || r.str("price_include_override") == "tax_included"}
		out[t.ID] = t
	}
	return out, nil
}

func (b *apiBackend) templates(ctx context.Context, website bool) ([]tmplRow, error) {
	const M = "product.template"
	fields := b.keep(ctx, M, "name", "seo_name", "description_ecommerce", "website_description", "description_sale", "website_meta_title",
		"website_meta_description", "list_price", "compare_list_price", "is_published", "sale_ok", "is_storable", "type", "allow_out_of_stock_order",
		"public_categ_ids", "categ_id", "product_tag_ids", "taxes_id")
	order := "id"
	if b.has(ctx, M, "website_sequence") {
		order = "website_sequence, id"
	}
	rs, err := b.searchRead(ctx, M, []any{[]any{"sale_ok", "=", true}}, fields, order, nil)
	if err != nil {
		return nil, err
	}
	descField := "website_description"
	if b.has(ctx, M, "description_ecommerce") {
		descField = "description_ecommerce"
	}
	storable := b.has(ctx, M, "is_storable")
	out := make([]tmplRow, 0, len(rs))
	for _, r := range rs {
		t := tmplRow{ID: r.id("id"), Name: r.str("name"), Slug: r.str("seo_name"), Desc: r.str(descField), Short: r.str("description_sale"),
			MetaTitle: r.str("website_meta_title"), MetaDesc: r.str("website_meta_description"), Price: r.num("list_price"), Compare: r.num("compare_list_price"),
			Published: r.boolean("is_published"), SaleOK: r.boolean("sale_ok"), Service: r.str("type") == "service", AllowOOS: r.boolean("allow_out_of_stock_order"),
			Tags: r.m2m("product_tag_ids"), Taxes: r.m2m("taxes_id")}
		if storable {
			t.Storable = r.boolean("is_storable")
		} else {
			t.Storable = r.str("type") == "product"
		}
		if website {
			t.Categs = r.m2m("public_categ_ids")
		} else if c := r.m2o("categ_id"); c != 0 {
			t.Categs = []int64{c}
		}
		out = append(out, t)
	}
	return out, nil
}

func (b *apiBackend) attributes(ctx context.Context) (map[int64]attrRow, error) {
	rs, err := b.searchRead(ctx, "product.attribute", nil, b.keep(ctx, "product.attribute", "name", "sequence", "create_variant"), "id", map[string]any{"active_test": false})
	if err != nil {
		return nil, err
	}
	out := map[int64]attrRow{}
	for _, r := range rs {
		out[r.id("id")] = attrRow{ID: r.id("id"), Seq: r.id("sequence"), Name: r.str("name"), NoVariant: r.str("create_variant") == "no_variant"}
	}
	return out, nil
}

func (b *apiBackend) values(ctx context.Context) (map[int64]valueRow, error) {
	rs, err := b.searchRead(ctx, "product.attribute.value", nil, b.keep(ctx, "product.attribute.value", "name", "attribute_id", "sequence"), "id",
		map[string]any{"active_test": false})
	if err != nil {
		return nil, err
	}
	out := map[int64]valueRow{}
	for _, r := range rs {
		out[r.id("id")] = valueRow{ID: r.id("id"), Attr: r.m2o("attribute_id"), Seq: r.id("sequence"), Name: r.str("name")}
	}
	return out, nil
}

func (b *apiBackend) lines(ctx context.Context) ([]lineRow, error) {
	rs, err := b.searchRead(ctx, "product.template.attribute.line", nil, b.keep(ctx, "product.template.attribute.line", "product_tmpl_id", "attribute_id",
		"sequence", "value_ids"), "id", nil)
	if err != nil {
		return nil, err
	}
	out := make([]lineRow, 0, len(rs))
	for _, r := range rs {
		out = append(out, lineRow{ID: r.id("id"), Tmpl: r.m2o("product_tmpl_id"), Attr: r.m2o("attribute_id"), Seq: r.id("sequence"), Values: r.m2m("value_ids")})
	}
	return out, nil
}

func (b *apiBackend) ptavs(ctx context.Context) (map[int64]ptavRow, error) {
	rs, err := b.searchRead(ctx, "product.template.attribute.value", nil, []string{"product_tmpl_id", "attribute_id", "product_attribute_value_id", "price_extra"},
		"id", map[string]any{"active_test": false})
	if err != nil {
		return nil, err
	}
	out := map[int64]ptavRow{}
	for _, r := range rs {
		out[r.id("id")] = ptavRow{ID: r.id("id"), Tmpl: r.m2o("product_tmpl_id"), Attr: r.m2o("attribute_id"), Value: r.m2o("product_attribute_value_id"),
			Extra: r.num("price_extra")}
	}
	return out, nil
}

func (b *apiBackend) variants(ctx context.Context) ([]variantRow, error) {
	rs, err := b.searchRead(ctx, "product.product", []any{[]any{"sale_ok", "=", true}}, b.keep(ctx, "product.product", "product_tmpl_id", "default_code", "barcode",
		"product_template_attribute_value_ids", "weight"), "id", nil)
	if err != nil {
		return nil, err
	}
	out := make([]variantRow, 0, len(rs))
	for _, r := range rs {
		out = append(out, variantRow{ID: r.id("id"), Tmpl: r.m2o("product_tmpl_id"), Code: r.str("default_code"), Barcode: r.str("barcode"),
			PTAVs: r.m2m("product_template_attribute_value_ids"), Weight: r.num("weight")})
	}
	return out, nil
}

func (b *apiBackend) quantities(ctx context.Context) (map[int64]float64, error) {
	out := map[int64]float64{}
	if !b.has(ctx, "product.product", "qty_available") {
		return out, nil
	}
	rs, err := b.searchRead(ctx, "product.product", []any{[]any{"sale_ok", "=", true}}, []string{"qty_available"}, "id", nil)
	if err != nil {
		return nil, err
	}
	for _, r := range rs {
		out[r.id("id")] = r.num("qty_available")
	}
	return out, nil
}

func (b *apiBackend) productImages(ctx context.Context) ([]imageRow, error) {
	if !b.hasModel(ctx, "product.image") {
		return nil, nil
	}
	rs, err := b.searchRead(ctx, "product.image", []any{[]any{"product_tmpl_id", "!=", false}}, []string{"product_tmpl_id", "sequence", "name"}, "id", nil)
	if err != nil {
		return nil, err
	}
	out := make([]imageRow, 0, len(rs))
	for _, r := range rs {
		out = append(out, imageRow{ID: r.id("id"), Tmpl: r.m2o("product_tmpl_id"), Seq: r.id("sequence"), Name: r.str("name")})
	}
	return out, nil
}

func (b *apiBackend) withImage(ctx context.Context, model, field string) (map[int64]bool, error) {
	rs, err := b.searchRead(ctx, "ir.attachment", []any{[]any{"res_model", "=", model}, []any{"res_field", "=", field}}, []string{"res_id"}, "id", nil)
	if err != nil {
		return nil, err
	}
	out := map[int64]bool{}
	for _, r := range rs {
		if id := r.id("res_id"); id != 0 {
			out[id] = true
		}
	}
	return out, nil
}

func (b *apiBackend) partners(ctx context.Context, list []int64) ([]partnerRow, error) {
	const M = "res.partner"
	fields := b.keep(ctx, M, "name", "email", "phone", "mobile", "street", "street2", "city", "zip", "state_id", "country_id", "commercial_company_name",
		"is_company", "comment", "category_id")
	var rs []record
	var err error
	if list == nil {
		rs, err = b.searchRead(ctx, M, b.customerDomain(ctx), fields, "id", nil)
	} else {
		rs, err = b.searchRead(ctx, M, []any{[]any{"id", "in", list}}, fields, "id", map[string]any{"active_test": false})
	}
	if err != nil {
		return nil, err
	}
	states, countries := map[int64]string{}, map[int64]string{}
	sids, cids := []int64{}, []int64{}
	for _, r := range rs {
		if s := r.m2o("state_id"); s != 0 {
			sids = append(sids, s)
		}
		if c := r.m2o("country_id"); c != 0 {
			cids = append(cids, c)
		}
	}
	codes := func(model string, ids []int64, into map[int64]string) {
		if len(ids) == 0 {
			return
		}
		if cs, err := b.searchRead(ctx, model, []any{[]any{"id", "in", ids}}, []string{"code"}, "", nil); err == nil {
			for _, c := range cs {
				into[c.id("id")] = c.str("code")
			}
		}
	}
	codes("res.country.state", sids, states)
	codes("res.country", cids, countries)
	out := make([]partnerRow, 0, len(rs))
	for _, r := range rs {
		p := partnerRow{ID: r.id("id"), Name: r.str("name"), Email: r.str("email"), Phone: r.str("phone"), Mobile: r.str("mobile"), Street: r.str("street"),
			Street2: r.str("street2"), City: r.str("city"), Zip: r.str("zip"), State: states[r.m2o("state_id")], Country: countries[r.m2o("country_id")],
			Company: r.str("commercial_company_name"), Comment: r.str("comment"), Tags: r.m2m("category_id")}
		if r.boolean("is_company") {
			p.Company = p.Name
		}
		out = append(out, p)
	}
	return out, nil
}

func (b *apiBackend) orders(ctx context.Context, after int64, limit int) ([]orderRow, error) {
	const M = "sale.order"
	if !b.hasModel(ctx, M) {
		return nil, nil
	}
	var rs []record
	err := b.exec(ctx, M, "search_read", []any{[]any{[]any{"state", "in", []string{"sale", "done", "cancel"}}, []any{"id", ">", after}}},
		map[string]any{"fields": b.keep(ctx, M, "name", "state", "invoice_status", "currency_id", "client_order_ref", "date_order", "partner_id",
			"partner_invoice_id", "partner_shipping_id", "amount_untaxed", "amount_tax", "amount_total"), "order": "id", "limit": limit}, &rs)
	if err != nil {
		return nil, b.err(err)
	}
	out := make([]orderRow, 0, len(rs))
	for _, r := range rs {
		o := orderRow{ID: r.id("id"), Name: r.str("name"), State: r.str("state"), InvoiceStatus: r.str("invoice_status"), Currency: r.m2oName("currency_id"),
			Ref: r.str("client_order_ref"), Partner: r.m2o("partner_id"), Invoice: r.m2o("partner_invoice_id"), Shipping: r.m2o("partner_shipping_id"),
			Untaxed: r.num("amount_untaxed"), Tax: r.num("amount_tax"), Total: r.num("amount_total")}
		if d := r.time("date_order"); d != nil {
			o.Date = *d
		}
		if o.Invoice == 0 {
			o.Invoice = o.Partner
		}
		if o.Shipping == 0 {
			o.Shipping = o.Partner
		}
		out = append(out, o)
	}
	return out, nil
}

func (b *apiBackend) orderLines(ctx context.Context, orderIDs []int64) ([]orderLineRow, error) {
	const M = "sale.order.line"
	taxField := "tax_id"
	if b.has(ctx, M, "tax_ids") {
		taxField = "tax_ids"
	}
	rs, err := b.searchRead(ctx, M, []any{[]any{"order_id", "in", orderIDs}}, b.keep(ctx, M, "order_id", "product_id", "name", "display_type", "product_uom_qty",
		"price_unit", "discount", "price_subtotal", "price_tax", "price_total", "is_delivery", "is_reward_line", taxField), "order_id, sequence, id", nil)
	if err != nil {
		return nil, err
	}
	out := make([]orderLineRow, 0, len(rs))
	for _, r := range rs {
		out = append(out, orderLineRow{ID: r.id("id"), Order: r.m2o("order_id"), Product: r.m2o("product_id"), Name: r.str("name"), Display: r.str("display_type"),
			Qty: r.num("product_uom_qty"), PriceUnit: r.num("price_unit"), Discount: r.num("discount"), Subtotal: r.num("price_subtotal"), Tax: r.num("price_tax"),
			Total: r.num("price_total"), Delivery: r.boolean("is_delivery"), Reward: r.boolean("is_reward_line"), Taxes: r.m2m(taxField)})
	}
	return out, nil
}

func (b *apiBackend) pages(ctx context.Context) ([]pageRow, error) {
	const M = "website.page"
	if !b.hasModel(ctx, M) {
		return nil, nil
	}
	rs, err := b.searchRead(ctx, M, pageDomain(), b.keep(ctx, M, "url", "name", "arch", "website_meta_title", "website_meta_description", "is_published",
		"date_publish"), "id", nil)
	if err != nil {
		return nil, err
	}
	out := make([]pageRow, 0, len(rs))
	for _, r := range rs {
		out = append(out, pageRow{ID: r.id("id"), URL: r.str("url"), Name: r.str("name"), Arch: r.str("arch"), MetaTitle: r.str("website_meta_title"),
			MetaDesc: r.str("website_meta_description"), Published: r.boolean("is_published"), Date: r.time("date_publish")})
	}
	return out, nil
}

func (b *apiBackend) posts(ctx context.Context) ([]postRow, error) {
	const M = "blog.post"
	if !b.hasModel(ctx, M) {
		return nil, nil
	}
	rs, err := b.searchRead(ctx, M, nil, b.keep(ctx, M, "name", "subtitle", "content", "website_meta_title", "website_meta_description", "cover_properties",
		"blog_id", "is_published", "published_date", "post_date"), "id", nil)
	if err != nil {
		return nil, err
	}
	out := make([]postRow, 0, len(rs))
	for _, r := range rs {
		p := postRow{ID: r.id("id"), Name: r.str("name"), Subtitle: r.str("subtitle"), Content: r.str("content"), MetaTitle: r.str("website_meta_title"),
			MetaDesc: r.str("website_meta_description"), Cover: r.str("cover_properties"), Blog: r.m2oName("blog_id"), Published: r.boolean("is_published"),
			Date: r.time("published_date")}
		if p.Date == nil {
			p.Date = r.time("post_date")
		}
		out = append(out, p)
	}
	return out, nil
}

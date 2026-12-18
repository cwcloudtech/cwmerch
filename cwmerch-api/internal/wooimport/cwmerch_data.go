package wooimport

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"cwmerch-api/internal/shopify"
	"cwmerch-api/internal/woo"
)

// A cwmerch shop's own data, besides its catalogue, customers, pages and
// orders: its settings (cwmerch_settings and the small configuration tables),
// its AI providers and subscriptions, its announcements and testimonials.
// Offered only for the tables found in the source (Info.Data), imported at
// the end of the job (the categories and pages are there, to remap the ids
// the settings refer to).
//
// What stays this shop's own: the preprod switch, the CWCloud tracker name,
// the next invoice number, the import credentials and the infrastructure
// setting. Secrets sealed with the source's CWMERCH_SECRET_KEY (payment and
// email keys...) can't be read here: never copied (this shop's own value is
// kept, if any), the job says how many to enter again.

// skippedSettings are never imported (this instance's own).
var skippedSettings = map[string]bool{
	"infrastructure": true, "shopifyImport": true, "prestashopImport": true, "odooImport": true,
	"magentoImport": true, "woocommerceImport": true,
}

// keptKeys are the keys of a setting that stay this shop's own.
var keptKeys = map[string][]string{
	"shop":      {"preprod"},
	"analytics": {"cwcloudSite"},
	"invoicing": {"nextNumber"},
}

// Data parts (Options and Info.Data keys).
const (
	DataSettings      = "settings"
	DataAI            = "ai"
	DataAnnouncements = "announcements"
	DataTestimonials  = "testimonials"
)

// tableRows counts a table's rows; false when the table isn't there.
func (r *Reader) tableRows(ctx context.Context, table string) (int64, bool) {
	var n int64
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+r.db.T(table)).Scan(&n); err != nil {
		return 0, false
	}
	return n, true
}

// data lists the cwmerch parts the source has (their tables found), with
// their row counts.
func (r *Reader) data(ctx context.Context) map[string]int64 {
	out := map[string]int64{}
	r.wooData(ctx, out)
	if !r.cwmerch {
		if len(out) == 0 {
			return nil
		}
		return out
	}
	if n, ok := r.tableRows(ctx, "cwmerch_settings"); ok {
		out[DataSettings] += n
	}
	if n, ok := r.tableRows(ctx, "cwmerch_ai_connections"); ok {
		p, _ := r.tableRows(ctx, "cwmerch_ai_providers")
		out[DataAI] = n + p
	}
	if n, ok := r.tableRows(ctx, "cwmerch_announcements"); ok {
		out[DataAnnouncements] = n
	}
	if n, ok := r.tableRows(ctx, "cwmerch_testimonials"); ok {
		out[DataTestimonials] = n
	}
	r.cwmerchMore(ctx, out)
	if len(out) == 0 {
		return nil
	}
	return out
}

// ImportExtras imports the cwmerch parts asked for (shopify.ExtrasSource).
func (r *Reader) ImportExtras(ctx context.Context, s *shopify.Service, opts shopify.Options, by uint64) {
	if s.Woo == nil {
		return
	}
	have := r.data(ctx)
	on := func(part string, asked bool) bool {
		_, ok := have[part]
		return ok && asked && ctx.Err() == nil
	}
	ids := r.idMaps(ctx, s.Woo)
	if on(DataSettings, opts.Settings) {
		if r.cwmerch {
			r.importSettings(ctx, s, opts, by)
		}
		r.importOptions(ctx, s, opts, ids)
	}
	if on(DataTaxes, opts.Taxes) {
		r.importTaxes(ctx, s)
	}
	if on(DataShipping, opts.Shipping) {
		r.importShipping(ctx, s, opts)
	}
	if on(DataCoupons, opts.Coupons) {
		r.importCoupons(ctx, s, opts, ids, by)
	}
	users := r.userMap(ctx, s.Woo.DB)
	if on(DataAccounts, opts.Accounts) {
		users = r.importAccounts(ctx, s, by)
	}
	if on(DataReviews, opts.Reviews) {
		r.importReviews(ctx, s, users)
	}
	if on(DataAI, opts.AI) {
		r.importAI(ctx, s, opts, by)
		r.importAIHistory(ctx, s, users)
	}
	if on(DataInvoices, opts.Invoices) {
		r.importInvoices(ctx, s)
	}
	if on(DataMedia, opts.Media) {
		r.importMedia(ctx, s, by)
	}
	if on(DataAnnouncements, opts.Announcements) {
		r.importList(ctx, s, "announcements", "cwmerch_announcements", "enabled", "expires_at", by)
	}
	if on(DataTestimonials, opts.Testimonials) {
		r.importList(ctx, s, "testimonials", "cwmerch_testimonials", "displayed", "rating", by)
	}
	if on(DataAudit, opts.Audit) {
		r.importAudit(ctx, s, users)
	}
	// the links still pointing at the other shop's files (pages imported
	// before, without their images): to this shop's copies
	if r.cwmerch && ctx.Err() == nil && (opts.Pages || opts.Media || opts.Products || opts.Settings) {
		r.relinkShop(ctx, s, by)
	}
	s.Woo.ForgetOptions()
}

// ------------------------------------------------------------------ settings

func (r *Reader) importSettings(ctx context.Context, s *shopify.Service, opts shopify.Options, by uint64) {
	dst := s.Woo
	rows, err := r.db.QueryContext(ctx, `SELECT name, data FROM `+r.db.T("cwmerch_settings")+` ORDER BY name`)
	if err != nil {
		s.Warn("settings: " + err.Error())
		return
	}
	type doc struct{ name, raw string }
	var docs []doc
	for rows.Next() {
		var d doc
		if rows.Scan(&d.name, &d.raw) == nil && !skippedSettings[d.name] {
			docs = append(docs, d)
		}
	}
	rows.Close()
	st := s.Step("settings", int64(len(docs)))
	ids := r.idMaps(ctx, dst)
	sealed, appearance := 0, false
	for _, d := range docs {
		var v map[string]any
		if err := json.Unmarshal([]byte(d.raw), &v); err != nil {
			s.Count(st, "failed", err, d.name)
			continue
		}
		var cur map[string]any
		_, existed, _ := dst.Setting(ctx, d.name, &cur)
		if existed && !opts.UpdateExisting {
			s.Count(st, "skipped", nil, d.name)
			continue
		}
		n, _ := scrubSealed(v, cur)
		sealed += n
		for _, k := range keptKeys[d.name] {
			if c, ok := cur[k]; ok {
				v[k] = c
			} else {
				delete(v, k)
			}
		}
		v = r.relink(ctx, s, v, by).(map[string]any) // its files: copied from its database
		switch d.name {
		case "appearance":
			ids.appearance(v)
			appearance = true
		case "content":
			ids.pageList(v, "hiddenPages")
			ids.pageList(v, "footerPages")
		case "categoryVisibility":
			ids.categoryList(v, "hidden")
		}
		if err := dst.SaveSetting(ctx, d.name, v, by); err != nil {
			s.Count(st, "failed", err, d.name)
			continue
		}
		outcome := "created"
		if existed {
			outcome = "updated"
		}
		s.Count(st, outcome, nil, d.name)
	}
	if sealed > 0 {
		s.Warn(fmt.Sprintf("settings: %d secret(s) of the other shop (payment, email or API keys) can't be read here (sealed with its own "+
			"key): enter them again in the settings", sealed))
	}
	r.importConfigTables(ctx, s, opts)
	if appearance {
		// the logo, banner and section images still served by the other shop
		if _, err := dst.ImportAppearanceImages(ctx, s.Images(), nil, by); err != nil {
			s.Warn("appearance images: " + err.Error())
		}
	}
}

// scrubSealed replaces the sealed values of v (sealed with the other shop's
// key) by this shop's value at the same place (cur), or removes them; it
// returns how many could not be kept.
func scrubSealed(v any, cur any) (int, bool) {
	switch x := v.(type) {
	case string:
		return 0, !strings.HasPrefix(x, "sealed:")
	case map[string]any:
		cm, _ := cur.(map[string]any)
		n := 0
		for k, val := range x {
			if s, ok := val.(string); ok && strings.HasPrefix(s, "sealed:") {
				if c, ok := cm[k].(string); ok && c != "" {
					x[k] = c
				} else {
					delete(x, k)
					n++
				}
				continue
			}
			d, _ := scrubSealed(val, cm[k])
			n += d
		}
		return n, true
	case []any:
		n := 0
		for i, val := range x {
			if s, ok := val.(string); ok && strings.HasPrefix(s, "sealed:") {
				x[i] = ""
				n++
				continue
			}
			d, _ := scrubSealed(val, nil)
			n += d
		}
		return n, true
	}
	return 0, true
}

// idMaps turns the other shop's category and page ids into this shop's.
type idMaps struct {
	cats  map[uint64]uint64
	pages func(id uint64) uint64
}

func (r *Reader) idMaps(ctx context.Context, dst *woo.Store) idMaps {
	m := idMaps{cats: map[uint64]uint64{}}
	src, _ := r.st.Terms(ctx, "product_cat")
	here, _ := dst.Terms(ctx, "product_cat")
	bySlug := map[string]uint64{}
	for _, t := range here {
		bySlug[t.Slug] = t.ID
	}
	for _, t := range src {
		if id, ok := bySlug[t.Slug]; ok {
			m.cats[t.ID] = id
		}
	}
	m.pages = func(id uint64) uint64 {
		got, _ := dst.ContentIDByImportSource(ctx, r.PageSourceID(id))
		return got
	}
	return m
}

func asID(v any) uint64 {
	switch x := v.(type) {
	case float64:
		return uint64(x)
	case string:
		n, _ := strconv.ParseUint(x, 10, 64)
		return n
	}
	return 0
}

// categoryList remaps a list of category ids (dropping the unknown ones),
// keeping its type (numbers or strings).
func (m idMaps) categoryList(v map[string]any, key string) {
	list, ok := v[key].([]any)
	if !ok {
		return
	}
	out := []any{}
	for _, x := range list {
		if id := m.cats[asID(x)]; id != 0 {
			if _, str := x.(string); str {
				out = append(out, strconv.FormatUint(id, 10))
			} else {
				out = append(out, id)
			}
		}
	}
	v[key] = out
}

func (m idMaps) pageList(v map[string]any, key string) {
	list, ok := v[key].([]any)
	if !ok {
		return
	}
	out := []any{}
	for _, x := range list {
		if id := m.pages(asID(x)); id != 0 {
			out = append(out, id)
		}
	}
	v[key] = out
}

// appearance remaps the home sections' categories and the main menu.
func (m idMaps) appearance(v map[string]any) {
	if secs, ok := v["homeSections"].([]any); ok {
		for _, x := range secs {
			sec, ok := x.(map[string]any)
			if !ok {
				continue
			}
			if c, ok := sec["category"]; ok && c != "" {
				if id := m.cats[asID(c)]; id != 0 {
					sec["category"] = strconv.FormatUint(id, 10)
				} else {
					delete(sec, "category")
				}
			}
			m.categoryList(sec, "categories")
		}
	}
	if menu, ok := v["menu"].([]any); ok {
		v["menu"] = m.menu(menu)
	}
}

func (m idMaps) menu(items []any) []any {
	out := []any{}
	for _, x := range items {
		it, ok := x.(map[string]any)
		if !ok {
			continue
		}
		if ch, ok := it["children"].([]any); ok {
			it["children"] = m.menu(ch)
		}
		hasChildren := len(asList(it["children"])) > 0
		switch it["type"] {
		case "category":
			if id := m.cats[asID(it["id"])]; id != 0 {
				it["id"] = id
			} else if hasChildren {
				it["type"], it["id"] = "", nil
				delete(it, "id")
			} else {
				continue
			}
		case "page":
			if id := m.pages(asID(it["id"])); id != 0 {
				it["id"] = id
			} else if u, _ := it["url"].(string); u != "" {
				it["type"] = "link"
				delete(it, "id")
			} else if !hasChildren {
				continue
			}
		}
		out = append(out, it)
	}
	return out
}

func asList(v any) []any {
	l, _ := v.([]any)
	return l
}

// importConfigTables brings the product fields, delivery states, currency
// labels and country defaults (missing rows; existing ones updated with
// UpdateExisting).
func (r *Reader) importConfigTables(ctx context.Context, s *shopify.Service, opts shopify.Options) {
	dst := s.Woo.DB
	type table struct {
		name string
		key  []string
		cols []string
	}
	for _, t := range []table{
		{"cwmerch_product_fields", []string{"meta_key"}, []string{"position", "source", "data"}},
		{"cwmerch_states", []string{"country", "code"}, []string{"name", "region", "postcodes", "position"}},
		{"cwmerch_currency_labels", []string{"currency", "label"}, []string{"position"}},
		{"cwmerch_country_defaults", []string{"country"}, []string{"data"}},
	} {
		if _, ok := r.tableRows(ctx, t.name); !ok {
			continue
		}
		all := append(append([]string{}, t.key...), t.cols...)
		rows, err := r.db.QueryContext(ctx, `SELECT `+strings.Join(all, ", ")+` FROM `+r.db.T(t.name))
		if err != nil {
			s.Warn(t.name + ": " + err.Error())
			continue
		}
		var data [][]any
		for rows.Next() {
			vals := make([]any, len(all))
			ptrs := make([]any, len(all))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if rows.Scan(ptrs...) == nil {
				for i, v := range vals {
					if b, ok := v.([]byte); ok {
						vals[i] = string(b)
					}
				}
				data = append(data, vals)
			}
		}
		rows.Close()
		where := make([]string, len(t.key))
		for i, k := range t.key {
			where[i] = k + " = ?"
		}
		sets := make([]string, len(t.cols))
		for i, c := range t.cols {
			sets[i] = c + " = ?"
		}
		marks := strings.TrimSuffix(strings.Repeat("?, ", len(all)), ", ")
		for _, vals := range data {
			var one int
			err := dst.QueryRowContext(ctx, `SELECT 1 FROM `+dst.T(t.name)+` WHERE `+strings.Join(where, " AND "), vals[:len(t.key)]...).Scan(&one)
			switch {
			case err == sql.ErrNoRows:
				if _, err := dst.ExecContext(ctx, `INSERT INTO `+dst.T(t.name)+` (`+strings.Join(all, ", ")+`) VALUES (`+marks+`)`, vals...); err != nil {
					s.Warn(t.name + ": " + err.Error())
				}
			case err == nil && opts.UpdateExisting:
				args := append(append([]any{}, vals[len(t.key):]...), vals[:len(t.key)]...)
				if _, err := dst.ExecContext(ctx, `UPDATE `+dst.T(t.name)+` SET `+strings.Join(sets, ", ")+` WHERE `+strings.Join(where, " AND "), args...); err != nil {
					s.Warn(t.name + ": " + err.Error())
				}
			}
		}
	}
}

// ------------------------------------------------------------------ AI

func (r *Reader) importAI(ctx context.Context, s *shopify.Service, opts shopify.Options, by uint64) {
	dst := s.Woo.DB
	// providers, by name
	if rows, err := r.db.QueryContext(ctx, `SELECT id, name, format, base_url, default_model, data, position FROM `+r.db.T("cwmerch_ai_providers")); err == nil {
		type prov struct {
			id, name, format, base, model, data string
			pos                                 int
		}
		var list []prov
		for rows.Next() {
			var p prov
			if rows.Scan(&p.id, &p.name, &p.format, &p.base, &p.model, &p.data, &p.pos) == nil {
				list = append(list, p)
			}
		}
		rows.Close()
		st := s.Step("aiProviders", int64(len(list)))
		for _, p := range list {
			var curData string
			err := dst.QueryRowContext(ctx, `SELECT data FROM `+dst.T("cwmerch_ai_providers")+` WHERE name = ?`, p.name).Scan(&curData)
			data := scrubJSON(p.data, curData)
			switch {
			case err == sql.ErrNoRows:
				id := p.id
				var one int
				if dst.QueryRowContext(ctx, `SELECT 1 FROM `+dst.T("cwmerch_ai_providers")+` WHERE id = ?`, id).Scan(&one) == nil {
					id = uuid.NewString()
				}
				_, err = dst.ExecContext(ctx, `INSERT INTO `+dst.T("cwmerch_ai_providers")+` (id, name, format, base_url, default_model, data, position)
					VALUES (?, ?, ?, ?, ?, ?, ?)`, id, p.name, p.format, p.base, p.model, data, p.pos)
				s.Count(st, "created", err, p.name)
			case err == nil && opts.UpdateExisting:
				_, err = dst.ExecContext(ctx, `UPDATE `+dst.T("cwmerch_ai_providers")+` SET format = ?, base_url = ?, default_model = ?, data = ?
					WHERE name = ?`, p.format, p.base, p.model, data, p.name)
				s.Count(st, "updated", err, p.name)
			default:
				s.Count(st, "skipped", nil, p.name)
			}
		}
	}

	// subscriptions (connections), their owner found by e-mail (else the
	// administrator running the import), then their shares
	users := r.userMap(ctx, dst)
	rows, err := r.db.QueryContext(ctx, `SELECT id, owner_id, data, position FROM `+r.db.T("cwmerch_ai_connections"))
	if err != nil {
		s.Warn("AI subscriptions: " + err.Error())
		return
	}
	type conn struct {
		id    string
		owner uint64
		data  string
		pos   int
	}
	var list []conn
	for rows.Next() {
		var c conn
		if rows.Scan(&c.id, &c.owner, &c.data, &c.pos) == nil {
			list = append(list, c)
		}
	}
	rows.Close()
	st := s.Step("aiSubscriptions", int64(len(list)))
	here := map[string]bool{}
	for _, c := range list {
		owner := users[c.owner]
		if owner == 0 {
			owner = by
		}
		var curData string
		err := dst.QueryRowContext(ctx, `SELECT data FROM `+dst.T("cwmerch_ai_connections")+` WHERE id = ?`, c.id).Scan(&curData)
		data := scrubJSON(c.data, curData)
		name := aiName(c.data)
		switch {
		case err == sql.ErrNoRows:
			_, err = dst.ExecContext(ctx, `INSERT INTO `+dst.T("cwmerch_ai_connections")+` (id, owner_id, data, position) VALUES (?, ?, ?, ?)`,
				c.id, owner, data, c.pos)
			s.Count(st, "created", err, name)
			here[c.id] = err == nil
		case err == nil && opts.UpdateExisting:
			_, err = dst.ExecContext(ctx, `UPDATE `+dst.T("cwmerch_ai_connections")+` SET data = ? WHERE id = ?`, data, c.id)
			s.Count(st, "updated", err, name)
			here[c.id] = true
		default:
			s.Count(st, "skipped", nil, name)
			here[c.id] = true
		}
	}
	if _, ok := r.tableRows(ctx, "cwmerch_ai_connection_shares"); !ok {
		return
	}
	srows, err := r.db.QueryContext(ctx, `SELECT connection_id, user_id, role FROM `+r.db.T("cwmerch_ai_connection_shares"))
	if err != nil {
		return
	}
	type share struct {
		conn string
		user uint64
		role string
	}
	var shares []share
	for srows.Next() {
		var sh share
		if srows.Scan(&sh.conn, &sh.user, &sh.role) == nil {
			shares = append(shares, sh)
		}
	}
	srows.Close()
	for _, sh := range shares {
		user := users[sh.user]
		if user == 0 || !here[sh.conn] {
			continue
		}
		var one int
		if dst.QueryRowContext(ctx, `SELECT 1 FROM `+dst.T("cwmerch_ai_connection_shares")+` WHERE connection_id = ? AND user_id = ?`, sh.conn, user).Scan(&one) == nil {
			continue
		}
		_, _ = dst.ExecContext(ctx, `INSERT INTO `+dst.T("cwmerch_ai_connection_shares")+` (id, connection_id, user_id, role) VALUES (?, ?, ?, ?)`,
			uuid.NewString(), sh.conn, user, sh.role)
	}
}

// scrubJSON drops the sealed values of a JSON document (kept from cur when
// this shop has them).
func scrubJSON(raw, cur string) string {
	var v, c map[string]any
	if json.Unmarshal([]byte(raw), &v) != nil {
		return raw
	}
	_ = json.Unmarshal([]byte(cur), &c)
	scrubSealed(v, c)
	out, err := json.Marshal(v)
	if err != nil {
		return raw
	}
	return string(out)
}

func aiName(raw string) string {
	var v struct {
		Name     string `json:"name"`
		Provider string `json:"provider"`
	}
	_ = json.Unmarshal([]byte(raw), &v)
	if v.Name != "" {
		return v.Name
	}
	return v.Provider
}

// userMap maps the other shop's user ids to this shop's, by e-mail.
func (r *Reader) userMap(ctx context.Context, dst interface {
	QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row
	T(string) string
}) map[uint64]uint64 {
	out := map[uint64]uint64{}
	rows, err := r.db.QueryContext(ctx, `SELECT ID, user_email FROM `+r.db.T("users"))
	if err != nil {
		return out
	}
	type u struct {
		id    uint64
		email string
	}
	var list []u
	for rows.Next() {
		var x u
		if rows.Scan(&x.id, &x.email) == nil && x.email != "" {
			list = append(list, x)
		}
	}
	rows.Close()
	for _, x := range list {
		var id uint64
		if dst.QueryRowContext(ctx, `SELECT ID FROM `+dst.T("users")+` WHERE LOWER(user_email) = LOWER(?)`, x.email).Scan(&id) == nil {
			out[x.id] = id
		}
	}
	return out
}

// ------------------------------------------------------------------ lists

// importList adds the other shop's announcements or testimonials this shop
// doesn't have yet (same content).
func (r *Reader) importList(ctx context.Context, s *shopify.Service, kind, table, flag, extra string, by uint64) {
	dst := s.Woo.DB
	have := map[string]bool{}
	if rows, err := dst.QueryContext(ctx, `SELECT data FROM `+dst.T(table)); err == nil {
		for rows.Next() {
			var raw string
			if rows.Scan(&raw) == nil {
				have[normJSON(raw)] = true
			}
		}
		rows.Close()
	}
	rows, err := r.db.QueryContext(ctx, `SELECT data, `+flag+`, position, `+extra+` FROM `+r.db.T(table)+` ORDER BY position, id`)
	if err != nil {
		s.Warn(kind + ": " + err.Error())
		return
	}
	type row struct {
		data  string
		flag  bool
		pos   int
		extra any
	}
	var list []row
	for rows.Next() {
		var x row
		if rows.Scan(&x.data, &x.flag, &x.pos, &x.extra) == nil {
			if b, ok := x.extra.([]byte); ok {
				x.extra = string(b)
			}
			list = append(list, x)
		}
	}
	rows.Close()
	st := s.Step(kind, int64(len(list)))
	for _, x := range list {
		if have[normJSON(x.data)] {
			s.Count(st, "skipped", nil, kind)
			continue
		}
		_, err := dst.ExecContext(ctx, `INSERT INTO `+dst.T(table)+` (data, `+flag+`, position, `+extra+`, created_by, updated_by) VALUES (?, ?, ?, ?, ?, ?)`,
			r.relinkJSON(ctx, s, x.data, by), x.flag, x.pos, x.extra, nullUser(by), nullUser(by))
		s.Count(st, "created", err, kind)
	}
}

func normJSON(raw string) string {
	var v any
	if json.Unmarshal([]byte(raw), &v) != nil {
		return raw
	}
	out, _ := json.Marshal(v)
	return string(out)
}

func nullUser(by uint64) any {
	if by == 0 {
		return nil
	}
	return by
}

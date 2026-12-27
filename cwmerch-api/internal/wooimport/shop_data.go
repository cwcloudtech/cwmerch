package wooimport

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"cwmerch-api/internal/shopify"
	"cwmerch-api/internal/woo"
)

// The rest of a shop, besides its catalogue, customers, pages and orders:
// WooCommerce's own data (its options, coupons, taxes, shipping zones and
// classes, product reviews — any WooCommerce shop) and, from a cwmerch shop,
// its staff accounts with their API keys, passkeys and MFA, its AI
// conversations, invoices, media library (folders included) and its audit
// trail and IP data. Each is offered only when found in the source.

const (
	DataCoupons  = "coupons"
	DataTaxes    = "taxes"
	DataShipping = "shipping"
	DataReviews  = "reviews"
	DataAccounts = "accounts"
	DataInvoices = "invoices"
	DataMedia    = "media"
	DataAudit    = "audit"
)

// wooData adds WooCommerce's own parts found (any WooCommerce shop).
func (r *Reader) wooData(ctx context.Context, out map[string]int64) {
	// the media library: its own step, apart from the pages (any shop)
	if n := r.count(ctx, `SELECT COUNT(*) FROM `+r.db.T("posts")+` WHERE post_type = 'attachment'`); n > 0 {
		out[DataMedia] = n
	}
	if n := r.count(ctx, `SELECT COUNT(*) FROM `+r.db.T("options")+` WHERE option_name LIKE 'woocommerce\_%' OR option_name IN ('blogname', 'blogdescription')`); n > 0 {
		out[DataSettings] = n
	}
	if n := r.count(ctx, `SELECT COUNT(*) FROM `+r.db.T("posts")+` WHERE post_type = 'shop_coupon' AND post_status <> 'trash'`); n > 0 {
		out[DataCoupons] = n
	}
	if n, ok := r.tableRows(ctx, "woocommerce_tax_rates"); ok && n > 0 {
		out[DataTaxes] = n
	}
	if n, ok := r.tableRows(ctx, "woocommerce_shipping_zones"); ok {
		n += r.count(ctx, `SELECT COUNT(*) FROM `+r.db.T("term_taxonomy")+` WHERE taxonomy = 'product_shipping_class'`)
		if n > 0 {
			out[DataShipping] = n
		}
	}
	if n := r.count(ctx, `SELECT COUNT(*) FROM `+r.db.T("comments")+` c JOIN `+r.db.T("posts")+` p ON p.ID = c.comment_post_ID
		WHERE p.post_type = 'product' AND c.comment_approved IN ('0', '1')`); n > 0 {
		out[DataReviews] = n
	}
}

// cwmerchMore adds a cwmerch shop's other parts found.
func (r *Reader) cwmerchMore(ctx context.Context, out map[string]int64) {
	sum := func(tables ...string) (int64, bool) {
		var n int64
		found := false
		for _, t := range tables {
			if c, ok := r.tableRows(ctx, t); ok {
				n += c
				found = true
			}
		}
		return n, found
	}
	if n, ok := sum("cwmerch_users", "cwmerch_api_keys", "cwmerch_webauthn_credentials"); ok {
		out[DataAccounts] = n + r.count(ctx, `SELECT COUNT(*) FROM `+r.db.T("usermeta")+` WHERE meta_key = ? AND meta_value NOT LIKE '%"customer"%'`,
			r.db.Prefix+"capabilities")
	}
	if n, ok := sum("cwmerch_invoices"); ok {
		out[DataInvoices] = n
	}
	if n, ok := sum("cwmerch_audit_log", "cwmerch_sessions", "cwmerch_ip_users", "cwmerch_ip_bans", "cwmerch_ip_geo"); ok {
		out[DataAudit] = n
	}
	if n, ok := sum("cwmerch_ai_conversations"); ok {
		out[DataAI] += n
	}
}

// ------------------------------------------------------------------ options

// copiedOptions are the WordPress / WooCommerce options cwmerch uses, copied
// with the settings (besides every woocommerce_*_settings: payment methods,
// e-mails, analytics...). Not: the pages cwmerch has its own screen for, the
// versions, the order storage (HPOS), the theme.
var copiedOptions = []string{"blogname", "blogdescription", "WPLANG", "timezone_string", "gmt_offset", "comment_moderation",
	"require_name_email", "page_for_posts", "default_product_cat", "woocommerce_terms_page_id",
	"woocommerce_allowed_countries", "woocommerce_all_except_countries", "woocommerce_specific_allowed_countries",
	"woocommerce_ship_to_countries", "woocommerce_specific_ship_to_countries", "woocommerce_ship_to_destination",
	"woocommerce_default_country", "woocommerce_default_customer_address", "woocommerce_store_address",
	"woocommerce_store_address_2", "woocommerce_store_city", "woocommerce_store_postcode", "woocommerce_currency",
	"woocommerce_currency_pos", "woocommerce_price_decimal_sep", "woocommerce_price_num_decimals", "woocommerce_price_thousand_sep",
	"woocommerce_weight_unit", "woocommerce_dimension_unit", "woocommerce_calc_taxes", "woocommerce_prices_include_tax",
	"woocommerce_tax_based_on", "woocommerce_shipping_tax_class", "woocommerce_tax_round_at_subtotal", "woocommerce_tax_display_shop",
	"woocommerce_tax_display_cart", "woocommerce_tax_total_display", "woocommerce_calc_discounts_sequentially", "woocommerce_enable_coupons",
	"woocommerce_enable_guest_checkout", "woocommerce_enable_checkout_login_reminder", "woocommerce_enable_signup_and_login_from_checkout",
	"woocommerce_enable_myaccount_registration", "woocommerce_registration_generate_password", "woocommerce_erasure_request_removes_order_data",
	"woocommerce_registration_privacy_policy_text", "woocommerce_checkout_privacy_policy_text",
	"woocommerce_checkout_terms_and_conditions_checkbox_text", "woocommerce_enable_reviews", "woocommerce_review_rating_verification_label",
	"woocommerce_review_rating_verification_required", "woocommerce_enable_review_rating", "woocommerce_review_rating_required",
	"woocommerce_manage_stock", "woocommerce_hold_stock_minutes", "woocommerce_notify_low_stock", "woocommerce_notify_no_stock",
	"woocommerce_stock_email_recipient", "woocommerce_notify_low_stock_amount", "woocommerce_notify_no_stock_amount",
	"woocommerce_hide_out_of_stock_items", "woocommerce_stock_format", "woocommerce_enable_shipping_calc",
	"woocommerce_shipping_cost_requires_address", "woocommerce_default_catalog_orderby", "woocommerce_single_image_width",
	"woocommerce_thumbnail_image_width", "woocommerce_thumbnail_cropping_custom_width", "woocommerce_thumbnail_cropping_custom_height",
	"woocommerce_downloads_require_login", "woocommerce_downloads_grant_access_after_payment", "woocommerce_email_from_name",
	"woocommerce_email_from_address", "woocommerce_email_header_image", "woocommerce_email_footer_text", "woocommerce_email_base_color",
	"woocommerce_email_background_color", "woocommerce_email_body_background_color", "woocommerce_email_text_color",
	"woocommerce_gateway_order", "woocommerce_bacs_accounts", "woocommerce_permalinks", "cwmerch_language", "cwmerch_color", "cwmerch_icon",
	"cwmerch_contact_recipient", "cwmerch_contact_subject", "cwmerch_catalog_sorts", "cwmerch_related_count", "cwmerch_home_heading", "cwmerch_swatches", "cwmerch_accounting_accounts"}

func (r *Reader) importOptions(ctx context.Context, s *shopify.Service, opts shopify.Options, ids idMaps) {
	dst := s.Woo
	marks := strings.TrimSuffix(strings.Repeat("?, ", len(copiedOptions)), ", ")
	args := make([]any, len(copiedOptions))
	for i, n := range copiedOptions {
		args[i] = n
	}
	rows, err := r.db.QueryContext(ctx, `SELECT option_name, option_value FROM `+r.db.T("options")+` WHERE option_name IN (`+marks+`)
		OR option_name LIKE 'woocommerce\_%\_settings'`, args...)
	if err != nil {
		s.Warn("options: " + err.Error())
		return
	}
	type opt struct{ name, value string }
	var list []opt
	for rows.Next() {
		var o opt
		var v sql.NullString
		if rows.Scan(&o.name, &v) == nil {
			o.value = v.String
			list = append(list, o)
		}
	}
	rows.Close()
	st := s.Step("options", int64(len(list)))
	for _, o := range list {
		if shippingInstanceRe.MatchString(o.name) {
			s.Count(st, "skipped", nil, o.name) // a shipping method of a zone: with the zones
			continue
		}
		switch o.name {
		case "page_for_posts", "woocommerce_terms_page_id":
			id := ids.pages(asID(o.value))
			if id == 0 {
				s.Count(st, "skipped", nil, o.name)
				continue
			}
			o.value = strconv.FormatUint(id, 10)
		case "default_product_cat":
			id := ids.cats[asID(o.value)]
			if id == 0 {
				s.Count(st, "skipped", nil, o.name)
				continue
			}
			o.value = strconv.FormatUint(id, 10)
		}
		cur, found := dst.OptionFound(ctx, o.name)
		if found && (!opts.UpdateExisting || cur == o.value) {
			s.Count(st, "skipped", nil, o.name)
			continue
		}
		err := dst.SetOption(ctx, o.name, o.value)
		outcome := "created"
		if found {
			outcome = "updated"
		}
		s.Count(st, outcome, err, o.name)
	}
	dst.ForgetOptions()
}

// ------------------------------------------------------------------ coupons

func (r *Reader) importCoupons(ctx context.Context, s *shopify.Service, opts shopify.Options, ids idMaps, by uint64) {
	dst := s.Woo
	var all []woo.Coupon
	for page := 1; ; page++ {
		list, err := r.st.Coupons(ctx, "", page, 100)
		if err != nil {
			s.Warn("coupons: " + err.Error())
			return
		}
		all = append(all, list.Items...)
		if len(list.Items) == 0 || int64(page*100) >= list.Total {
			break
		}
	}
	st := s.Step("coupons", int64(len(all)))
	for _, c := range all {
		c.ProductIDs = r.products(ctx, dst, c.ProductIDs)
		c.ExcludedProductIDs = r.products(ctx, dst, c.ExcludedProductIDs)
		c.ProductCategories = ids.catIDs(c.ProductCategories)
		c.ExcludedProductCategories = ids.catIDs(c.ExcludedProductCategories)
		cur, err := dst.CouponByCodeAnyStatus(ctx, c.Code)
		if err == nil && cur.ID != 0 {
			if !opts.UpdateExisting {
				s.Count(st, "skipped", nil, c.Code)
				continue
			}
			c.ID = cur.ID
			_, err = dst.SaveCoupon(ctx, cur.ID, c, by)
			s.Count(st, "updated", err, c.Code)
			continue
		}
		c.ID = 0
		_, err = dst.SaveCoupon(ctx, 0, c, by)
		s.Count(st, "created", err, c.Code)
	}
}

// products turns the other shop's product ids into the imported ones.
func (r *Reader) products(ctx context.Context, dst *woo.Store, list []uint64) []uint64 {
	out := []uint64{}
	for _, id := range list {
		if got, _ := dst.ProductIDByImportSource(ctx, r.SourceID(id)); got != 0 {
			out = append(out, got)
		}
	}
	return out
}

func (m idMaps) catIDs(list []uint64) []uint64 {
	out := []uint64{}
	for _, id := range list {
		if got := m.cats[id]; got != 0 {
			out = append(out, got)
		}
	}
	return out
}

// ------------------------------------------------------------------ taxes

func (r *Reader) importTaxes(ctx context.Context, s *shopify.Service) {
	dst := s.Woo
	classes, _ := r.st.TaxClasses(ctx)
	have, _ := dst.TaxClasses(ctx)
	known := map[string]bool{}
	for _, c := range have {
		known[c.Slug] = true
	}
	slugs := []string{""}
	for _, c := range classes {
		slugs = append(slugs, c.Slug)
		if c.Slug != "" && !known[c.Slug] {
			if _, err := dst.CreateTaxClass(ctx, c.Name); err != nil {
				s.Warn("tax class " + c.Name + ": " + err.Error())
			}
		}
	}
	key := func(t woo.TaxRate) string {
		return strings.Join([]string{t.Country, t.State, strconv.FormatFloat(t.Rate, 'f', 4, 64), t.Name, t.Class, strconv.Itoa(t.Priority),
			strings.Join(t.Postcodes, ";"), strings.Join(t.Cities, ";")}, "|")
	}
	var rates []woo.TaxRate
	for _, c := range slugs {
		list, _ := r.st.TaxRates(ctx, c)
		rates = append(rates, list...)
	}
	here := map[string]bool{}
	for _, c := range slugs {
		list, _ := dst.TaxRates(ctx, c)
		for _, t := range list {
			here[key(t)] = true
		}
	}
	st := s.Step("taxes", int64(len(rates)))
	for _, t := range rates {
		if here[key(t)] {
			s.Count(st, "skipped", nil, t.Name)
			continue
		}
		t.ID = 0
		_, err := dst.SaveTaxRate(ctx, 0, t)
		s.Count(st, "created", err, t.Name)
		here[key(t)] = true
	}
}

// ------------------------------------------------------------------ shipping

// shippingInstanceRe: a zone's shipping method settings (woocommerce_flat_rate_3_settings)
var shippingInstanceRe = regexp.MustCompile(`^woocommerce_[a-z_]+_\d+_settings$`)

var classCostRe = regexp.MustCompile(`^class_cost_(\d+)$`)

func (r *Reader) importShipping(ctx context.Context, s *shopify.Service, opts shopify.Options) {
	dst := s.Woo
	// the shipping classes (by slug), then the products' class
	src, _ := r.st.Terms(ctx, woo.TaxShippingClass)
	here, _ := dst.Terms(ctx, woo.TaxShippingClass)
	bySlug := map[string]uint64{}
	for _, t := range here {
		bySlug[t.Slug] = t.ID
	}
	classes := map[uint64]uint64{}
	st := s.Step("shippingClasses", int64(len(src)))
	for _, t := range src {
		if id, ok := bySlug[t.Slug]; ok {
			classes[t.ID] = id
			s.Count(st, "skipped", nil, t.Name)
			continue
		}
		desc := t.Description
		nt, err := dst.CreateTerm(ctx, woo.TaxShippingClass, woo.TermInput{Name: t.Name, Slug: t.Slug, Description: &desc})
		if err == nil {
			classes[t.ID] = nt.ID
		}
		s.Count(st, "created", err, t.Name)
	}
	r.assignShippingClasses(ctx, s, classes)

	zones, err := r.st.ShippingZones(ctx)
	if err != nil {
		s.Warn("shipping zones: " + err.Error())
		return
	}
	mine, _ := dst.ShippingZones(ctx)
	byName := map[string]bool{}
	for _, z := range mine {
		byName[strings.ToLower(z.Name)] = true
	}
	st = s.Step("shippingZones", int64(len(zones)))
	for _, z := range zones {
		if z.ID == 0 { // "rest of the world": its methods only, when it has none here
			outcome := "skipped"
			if r.zoneMethods(ctx, s, 0, z.Methods, classes, true) > 0 {
				outcome = "updated"
			}
			s.Count(st, outcome, nil, z.Name)
			continue
		}
		if byName[strings.ToLower(z.Name)] {
			s.Count(st, "skipped", nil, z.Name)
			continue
		}
		name, order, locs := z.Name, z.Order, z.Locations
		nz, err := dst.SaveShippingZone(ctx, 0, woo.ZoneInput{Name: &name, Order: &order, Locations: &locs})
		if err == nil {
			r.zoneMethods(ctx, s, nz.ID, z.Methods, classes, false)
		}
		s.Count(st, "created", err, z.Name)
	}
}

// zoneMethods adds a zone's methods and answers how many.
func (r *Reader) zoneMethods(ctx context.Context, s *shopify.Service, zoneID uint64, methods []woo.ShippingMethod, classes map[uint64]uint64, onlyIfEmpty bool) int {
	dst := s.Woo
	if onlyIfEmpty {
		if z, err := dst.ShippingZone(ctx, zoneID); err != nil || len(z.Methods) > 0 {
			return 0
		}
	}
	added := 0
	for _, m := range methods {
		nm, err := dst.AddShippingMethod(ctx, zoneID, m.MethodID)
		if err != nil {
			s.Warn("shipping method " + m.MethodID + ": " + err.Error())
			continue
		}
		set := map[string]string{}
		for k, v := range m.Settings {
			if g := classCostRe.FindStringSubmatch(k); g != nil {
				id, _ := strconv.ParseUint(g[1], 10, 64)
				if classes[id] == 0 {
					continue
				}
				k = "class_cost_" + strconv.FormatUint(classes[id], 10)
			}
			set[k] = v
		}
		enabled, order := m.Enabled, m.Order
		if _, err := dst.UpdateShippingMethod(ctx, zoneID, nm.InstanceID, woo.MethodInput{Enabled: &enabled, Order: &order, Settings: set}); err != nil {
			s.Warn("shipping method " + m.MethodID + ": " + err.Error())
		}
		added++
	}
	return added
}

// assignShippingClasses gives the imported products their shipping class.
func (r *Reader) assignShippingClasses(ctx context.Context, s *shopify.Service, classes map[uint64]uint64) {
	if len(classes) == 0 {
		return
	}
	dst := s.Woo
	rows, err := r.db.QueryContext(ctx, `SELECT tr.object_id, tt.term_id FROM `+r.db.T("term_relationships")+` tr JOIN `+r.db.T("term_taxonomy")+
		` tt ON tt.term_taxonomy_id = tr.term_taxonomy_id WHERE tt.taxonomy = 'product_shipping_class'`)
	if err != nil {
		return
	}
	type rel struct{ obj, term uint64 }
	var list []rel
	for rows.Next() {
		var x rel
		if rows.Scan(&x.obj, &x.term) == nil {
			list = append(list, x)
		}
	}
	rows.Close()
	for _, x := range list {
		pid, _ := dst.ProductIDByImportSource(ctx, r.SourceID(x.obj))
		term := classes[x.term]
		if pid == 0 || term == 0 {
			continue
		}
		var ttid uint64
		if dst.DB.QueryRowContext(ctx, `SELECT term_taxonomy_id FROM `+dst.T("term_taxonomy")+` WHERE term_id = ? AND taxonomy = 'product_shipping_class'`, term).Scan(&ttid) != nil {
			continue
		}
		var one int
		if dst.DB.QueryRowContext(ctx, `SELECT 1 FROM `+dst.T("term_relationships")+` tr JOIN `+dst.T("term_taxonomy")+` tt ON tt.term_taxonomy_id = tr.term_taxonomy_id
			WHERE tr.object_id = ? AND tt.taxonomy = 'product_shipping_class'`, pid).Scan(&one) == nil {
			continue // a class already
		}
		if _, err := dst.DB.ExecContext(ctx, `INSERT INTO `+dst.T("term_relationships")+` (object_id, term_taxonomy_id, term_order) VALUES (?, ?, 0)`, pid, ttid); err == nil {
			_, _ = dst.DB.ExecContext(ctx, `UPDATE `+dst.T("term_taxonomy")+` SET count = count + 1 WHERE term_taxonomy_id = ?`, ttid)
		}
	}
}

// ------------------------------------------------------------------ reviews

const reviewMark = "_cwmerch_import_source"

func (r *Reader) importReviews(ctx context.Context, s *shopify.Service, users map[uint64]uint64) {
	dst := s.Woo
	rows, err := r.db.QueryContext(ctx, `SELECT c.comment_ID, c.comment_post_ID, c.comment_author, c.comment_author_email, c.comment_author_url,
		c.comment_author_IP, c.comment_date, c.comment_date_gmt, c.comment_content, c.comment_approved, c.comment_agent, c.comment_type,
		c.comment_parent, c.user_id FROM `+r.db.T("comments")+` c JOIN `+r.db.T("posts")+` p ON p.ID = c.comment_post_ID
		WHERE p.post_type = 'product' AND c.comment_approved IN ('0', '1') ORDER BY c.comment_ID`)
	if err != nil {
		s.Warn("reviews: " + err.Error())
		return
	}
	type review struct {
		id, post, parent, user                                uint64
		author, email, url, ip, content, approved, agent, typ string
		date, gmt                                             any
	}
	var list []review
	for rows.Next() {
		var x review
		if rows.Scan(&x.id, &x.post, &x.author, &x.email, &x.url, &x.ip, &x.date, &x.gmt, &x.content, &x.approved, &x.agent, &x.typ, &x.parent, &x.user) == nil {
			list = append(list, x)
		}
	}
	rows.Close()
	st := s.Step("reviews", int64(len(list)))
	done := map[uint64]uint64{} // their comment id → ours
	touched := map[uint64]bool{}
	for _, x := range list {
		mark := r.mark() + "#review" + strconv.FormatUint(x.id, 10)
		var got uint64
		if dst.DB.QueryRowContext(ctx, `SELECT comment_id FROM `+dst.T("commentmeta")+` WHERE meta_key = ? AND meta_value = ?`, reviewMark, mark).Scan(&got) == nil {
			done[x.id] = got
			s.Count(st, "skipped", nil, x.author)
			continue
		}
		pid, _ := dst.ProductIDByImportSource(ctx, r.SourceID(x.post))
		parent := uint64(0)
		if x.parent != 0 {
			parent = done[x.parent]
		}
		if pid == 0 || (x.parent != 0 && parent == 0) {
			s.Count(st, "skipped", nil, x.author)
			continue
		}
		var meta []struct{ k, v string }
		if mrows, err := r.db.QueryContext(ctx, `SELECT meta_key, meta_value FROM `+r.db.T("commentmeta")+` WHERE comment_id = ? AND meta_key IN ('rating', 'verified')`, x.id); err == nil {
			for mrows.Next() {
				var k string
				var v sql.NullString
				if mrows.Scan(&k, &v) == nil {
					meta = append(meta, struct{ k, v string }{k, v.String})
				}
			}
			mrows.Close()
		}
		res, err := dst.DB.ExecContext(ctx, `INSERT INTO `+dst.T("comments")+` (comment_post_ID, comment_author, comment_author_email, comment_author_url,
			comment_author_IP, comment_date, comment_date_gmt, comment_content, comment_karma, comment_approved, comment_agent, comment_type, comment_parent, user_id)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, ?, ?, ?)`,
			pid, x.author, x.email, x.url, x.ip, x.date, x.gmt, x.content, x.approved, x.agent, x.typ, parent, users[x.user])
		var id int64
		if err == nil {
			id, err = res.LastInsertId()
		}
		if err != nil {
			s.Count(st, "failed", err, x.author)
			continue
		}
		meta = append(meta, struct{ k, v string }{reviewMark, mark})
		for _, m := range meta {
			_, _ = dst.DB.ExecContext(ctx, `INSERT INTO `+dst.T("commentmeta")+` (comment_id, meta_key, meta_value) VALUES (?, ?, ?)`, id, m.k, m.v)
		}
		done[x.id] = uint64(id)
		touched[pid] = true
		s.Count(st, "created", nil, x.author)
	}
	for pid := range touched {
		_ = dst.SyncProductRating(ctx, pid)
	}
}

// ------------------------------------------------------------------ accounts

var roleRe = regexp.MustCompile(`s:\d+:"([a-z_]+)";b:1`)

// importAccounts creates the other shop's accounts that aren't customers
// (administrators, shop managers... with their role and password), then
// brings every matched account's cwmerch extras (status, MFA, picture), API
// keys and passkeys. An account already here is never modified.
func (r *Reader) importAccounts(ctx context.Context, s *shopify.Service, by uint64) map[uint64]uint64 {
	dst := s.Woo
	rows, err := r.db.QueryContext(ctx, `SELECT u.ID, u.user_email, u.user_pass, m.meta_value FROM `+r.db.T("users")+` u JOIN `+r.db.T("usermeta")+
		` m ON m.user_id = u.ID AND m.meta_key = ?`, r.db.Prefix+"capabilities")
	type acc struct {
		id                uint64
		email, hash, caps string
	}
	var list []acc
	if err == nil {
		for rows.Next() {
			var x acc
			var h, c sql.NullString
			if rows.Scan(&x.id, &x.email, &h, &c) == nil && x.email != "" {
				x.hash, x.caps = h.String, c.String
				list = append(list, x)
			}
		}
		rows.Close()
	}
	st := s.Step("accounts", int64(len(list)))
	for _, x := range list {
		g := roleRe.FindStringSubmatch(x.caps)
		role := "customer"
		if g != nil {
			role = g[1]
		}
		if _, err := s.Users.FindByEmail(ctx, x.email); err == nil {
			s.Count(st, "skipped", nil, x.email)
			continue
		}
		if role == "customer" && x.hash == "" {
			s.Count(st, "skipped", nil, x.email)
			continue
		}
		first, last := r.userName(ctx, x.id)
		_, err := s.Users.CreateWP(ctx, x.email, x.hash, first, last, role, "")
		s.Count(st, "created", err, x.email)
	}
	users := r.userMap(ctx, dst.DB)
	// an account's extras: an account this import created (registered since
	// the job started) takes the other shop's; another one is never touched
	since := time.Now().UTC().Add(-time.Hour)
	if j := s.Current(); j != nil {
		since = j.StartedAt.UTC().Add(-time.Minute)
	}
	r.copyRows(ctx, s, "cwmerch_users", []string{"user_id", "data", "created_at"}, []string{"user_id"}, users, "user_id", false, func(m map[string]any) bool {
		if d, ok := m["data"].(string); ok {
			m["data"] = r.relinkJSON(ctx, s, d, by) // the picture
		}
		var cur string
		if dst.DB.QueryRowContext(ctx, `SELECT data FROM `+dst.T("cwmerch_users")+` WHERE user_id = ?`, m["user_id"]).Scan(&cur) != nil {
			return true
		}
		var fresh int
		_ = dst.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+dst.T("users")+` WHERE ID = ? AND user_registered >= ?`, m["user_id"],
			since.Format("2006-01-02 15:04:05")).Scan(&fresh)
		if c := strings.TrimSpace(cur); fresh > 0 && c != strings.TrimSpace(fmt.Sprint(m["data"])) && (c == "" || c == "{}" || c == "null") {
			_, _ = dst.DB.ExecContext(ctx, `UPDATE `+dst.T("cwmerch_users")+` SET data = ? WHERE user_id = ?`, m["data"], m["user_id"])
			m["_updated"] = true
		}
		return true
	})
	r.copyRows(ctx, s, "cwmerch_api_keys", []string{"id", "user_id", "key_hash", "description", "expires_at", "created_at"}, []string{"key_hash"}, users, "user_id", false, nil)
	r.copyRows(ctx, s, "cwmerch_webauthn_credentials", []string{"id", "user_id", "credential_id", "public_key", "sign_count", "transports", "name", "created_at"},
		[]string{"credential_id"}, users, "user_id", false, nil)
	return users
}

func (r *Reader) userName(ctx context.Context, id uint64) (string, string) {
	var first, last sql.NullString
	_ = r.db.QueryRowContext(ctx, `SELECT meta_value FROM `+r.db.T("usermeta")+` WHERE user_id = ? AND meta_key = 'first_name'`, id).Scan(&first)
	_ = r.db.QueryRowContext(ctx, `SELECT meta_value FROM `+r.db.T("usermeta")+` WHERE user_id = ? AND meta_key = 'last_name'`, id).Scan(&last)
	return first.String, last.String
}

// binaryCols keep their bytes (the others are text).
var binaryCols = map[string]bool{"credential_id": true, "public_key": true}

// copyRows adds the other shop's rows of a cwmerch table this shop doesn't
// have (by key), userCol remapped to this shop's account (an unknown one:
// the row skipped, or NULL with nullable). transform may change a row
// (by column) or answer false to skip it.
func (r *Reader) copyRows(ctx context.Context, s *shopify.Service, table string, cols, key []string, users map[uint64]uint64, userCol string,
	nullable bool, transform func(map[string]any) bool) {
	if _, ok := r.tableRows(ctx, table); !ok {
		return
	}
	dst := s.Woo.DB
	rows, err := r.db.QueryContext(ctx, `SELECT `+strings.Join(cols, ", ")+` FROM `+r.db.T(table))
	if err != nil {
		s.Warn(table + ": " + err.Error())
		return
	}
	var data []map[string]any
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if rows.Scan(ptrs...) != nil {
			continue
		}
		m := map[string]any{}
		for i, c := range cols {
			if b, ok := vals[i].([]byte); ok && !binaryCols[c] {
				vals[i] = string(b)
			}
			m[c] = vals[i]
		}
		data = append(data, m)
	}
	rows.Close()
	st := s.Step(strings.TrimPrefix(table, "cwmerch_"), int64(len(data)))
	where := make([]string, len(key))
	for i, k := range key {
		where[i] = k + " = ?"
	}
	marks := strings.TrimSuffix(strings.Repeat("?, ", len(cols)), ", ")
	for _, m := range data {
		if userCol != "" {
			old := asID(fmt.Sprint(m[userCol]))
			switch {
			case old == 0 && !nullable:
				m[userCol] = uint64(0)
			case old == 0:
				m[userCol] = nil
			case users[old] != 0:
				m[userCol] = users[old]
			case nullable:
				m[userCol] = nil
			default:
				s.Count(st, "skipped", nil, table)
				continue
			}
		}
		if transform != nil && !transform(m) {
			s.Count(st, "skipped", nil, table)
			continue
		}
		args := make([]any, len(key))
		for i, k := range key {
			args[i] = m[k]
		}
		if m["_updated"] == true {
			s.Count(st, "updated", nil, table)
			continue
		}
		var one int
		if dst.QueryRowContext(ctx, `SELECT 1 FROM `+dst.T(table)+` WHERE `+strings.Join(where, " AND "), args...).Scan(&one) == nil {
			s.Count(st, "skipped", nil, table)
			continue
		}
		vals := make([]any, len(cols))
		for i, c := range cols {
			vals[i] = m[c]
		}
		_, err := dst.ExecContext(ctx, `INSERT INTO `+dst.T(table)+` (`+strings.Join(cols, ", ")+`) VALUES (`+marks+`)`, vals...)
		s.Count(st, "created", err, table)
	}
}

// ------------------------------------------------------------------ AI history

func (r *Reader) importAIHistory(ctx context.Context, s *shopify.Service, users map[uint64]uint64) {
	dst := s.Woo.DB
	r.copyRows(ctx, s, "cwmerch_ai_conversations", []string{"id", "user_id", "data", "created_at", "updated_at"}, []string{"id"}, users, "user_id", false, nil)
	r.copyRows(ctx, s, "cwmerch_ai_prompts", []string{"id", "conversation_id", "question", "answer", "data", "created_at"}, []string{"id"}, nil, "", false,
		func(m map[string]any) bool {
			var one int
			return dst.QueryRowContext(ctx, `SELECT 1 FROM `+dst.T("cwmerch_ai_conversations")+` WHERE id = ?`, m["conversation_id"]).Scan(&one) == nil
		})
}

// ------------------------------------------------------------------ invoices

func (r *Reader) importInvoices(ctx context.Context, s *shopify.Service) {
	dst := s.Woo.DB
	r.copyRows(ctx, s, "cwmerch_invoices", []string{"order_id", "number", "data", "issued_at", "created_at"}, []string{"number"}, nil, "", false,
		func(m map[string]any) bool {
			id, _ := s.Woo.OrderIDByImportSource(ctx, r.OrderSourceID(asID(fmt.Sprint(m["order_id"]))))
			if id == 0 {
				return false
			}
			var one int
			if dst.QueryRowContext(ctx, `SELECT 1 FROM `+dst.T("cwmerch_invoices")+` WHERE order_id = ?`, id).Scan(&one) == nil {
				return false // the order has its invoice here
			}
			m["order_id"] = id
			var doc map[string]any
			if s, ok := m["data"].(string); ok && json.Unmarshal([]byte(s), &doc) == nil {
				if _, ok := doc["orderId"]; ok {
					doc["orderId"] = id
				}
				if b, err := json.Marshal(doc); err == nil {
					m["data"] = string(b)
				}
			}
			return true
		})
}

// ------------------------------------------------------------------ media library

func (r *Reader) importMedia(ctx context.Context, s *shopify.Service, by uint64) {
	dst := s.Woo
	// folders, by slug
	folders := map[uint64]uint64{}
	src, _ := r.st.MediaFolders(ctx)
	here, _ := dst.MediaFolders(ctx)
	bySlug := map[string]uint64{}
	for _, t := range here {
		bySlug[t.Slug] = t.ID
	}
	for _, t := range src {
		if id, ok := bySlug[t.Slug]; ok {
			folders[t.ID] = id
			continue
		}
		if nt, err := dst.CreateTerm(ctx, woo.TaxMediaFolder, woo.TermInput{Name: t.Name, Slug: t.Slug, Hidden: &t.Hidden}); err == nil {
			folders[t.ID] = nt.ID
		}
	}
	var items []woo.MediaItem
	for page := 1; ; page++ {
		list, err := r.st.MediaSearch(ctx, woo.MediaQuery{Models: true, Folder: "all", Sort: "oldest", Page: page, Per: 100})
		if err != nil {
			s.Warn("media: " + err.Error())
			break
		}
		items = append(items, list.Items...)
		if len(list.Items) == 0 || page >= list.TotalPages {
			break
		}
	}
	before := map[uint64]bool{}
	if rows, err := dst.DB.QueryContext(ctx, `SELECT ID FROM `+dst.T("posts")+` WHERE post_type = 'attachment'`); err == nil {
		for rows.Next() {
			var id uint64
			if rows.Scan(&id) == nil {
				before[id] = true
			}
		}
		rows.Close()
	}
	r.copyMediaSources(ctx, s, by)
	st := s.Step("media", int64(len(items)))
	for _, it := range items {
		if ctx.Err() != nil {
			return
		}
		img, err := dst.ImportImage(ctx, s.Images(), it.Src, it.Alt, by)
		replaced := ""
		if err != nil {
			// gone everywhere (the former WordPress is switched off, no copy):
			// this shop's library file of the same name stands in for it
			if name, ok := r.sameNameHere(ctx, dst, it.Src, by); ok {
				if img, err = dst.ImportImage(ctx, s.Images(), it.Src, it.Alt, by); err == nil {
					replaced = name
				}
			}
		}
		if err != nil {
			s.Count(st, "failed", err, it.Src)
			continue
		}
		for _, f := range it.Folders {
			if id := folders[f]; id != 0 {
				_, _ = dst.FileMedia(ctx, []uint64{img.ID}, id, true)
			}
		}
		outcome := "created"
		if replaced != "" {
			outcome = "updated"
			s.Warn(fmt.Sprintf("%s: not found, replaced by the library's %s", it.Src, replaced))
		} else if before[img.ID] {
			outcome = "unchanged"
		}
		before[img.ID] = true
		s.Count(st, outcome, nil, it.Src)
	}
	r.restoreProductImages(ctx, s, by)
}

// wpSuffixRe is what WordPress adds to an upload's name: a size
// (photo-300x200.jpg) or a dedupe suffix (photo-1.jpg, photo-60e627.jpg).
var wpSuffixRe = regexp.MustCompile(`(?i)(-\d+x\d+|-[0-9a-f]{6}|-\d{1,2})+$`)

// sameNameHere finds, in this shop's library, the file named like an image
// address that can't be read anywhere (its WordPress suffixes left out; the
// latest if several) and records it as that address' copy: the address shows
// it from now on. It answers the file's name.
func (r *Reader) sameNameHere(ctx context.Context, dst *woo.Store, src string, by uint64) (string, bool) {
	u, err := url.Parse(src)
	if err != nil || u.Path == "" || strings.Contains(u.Path, "/v1/files/") {
		return "", false
	}
	base := path.Base(u.Path)
	ext := path.Ext(base)
	stem := wpSuffixRe.ReplaceAllString(strings.TrimSuffix(base, ext), "")
	if stem == "" {
		return "", false
	}
	var id uint64
	if dst.DB.QueryRowContext(ctx, `SELECT id FROM `+dst.T("cwmerch_media")+` WHERE LOWER(filename) = ? ORDER BY id DESC LIMIT 1`,
		strings.ToLower(stem+ext)).Scan(&id) != nil {
		return "", false
	}
	m, err := dst.DBMedia(ctx, id)
	if err != nil {
		return "", false
	}
	if _, err := dst.SaveDBMedia(ctx, m.Filename, m.ContentType, src, m.Data, by); err != nil {
		return "", false
	}
	return m.Filename, true
}

// copyMediaSources brings the other shop's "copied from" table: the
// addresses it had copied (the former WordPress' wp-content images...) keep
// showing the copy here, wherever they are written (pages, products...).
func (r *Reader) copyMediaSources(ctx context.Context, s *shopify.Service, by uint64) {
	if !r.cwmerch {
		return
	}
	rows, err := r.db.QueryContext(ctx, `SELECT source_url, media_id FROM `+r.db.T("cwmerch_media_sources"))
	if err != nil {
		return
	}
	type src struct {
		url string
		id  uint64
	}
	var list []src
	for rows.Next() {
		var x src
		if rows.Scan(&x.url, &x.id) == nil {
			list = append(list, x)
		}
	}
	rows.Close()
	st := s.Step("mediaSources", int64(len(list)))
	dst := s.Woo
	for _, x := range list {
		if c, ok := dst.DBCopies(ctx, []string{x.url})[x.url]; ok && c != "" {
			s.Count(st, "unchanged", nil, x.url)
			continue
		}
		m, err := r.st.DBMedia(ctx, x.id)
		if err != nil {
			s.Count(st, "skipped", nil, x.url)
			continue
		}
		_, err = dst.SaveDBMedia(ctx, m.Filename, m.ContentType, x.url, m.Data, by)
		s.Count(st, "created", err, x.url)
	}
}

// wrongImages tells whether a product here shows a file that is not its
// image: an address of the other shop's database kept as it was (its id is
// another file here, or none) - the file's name differs from the address'.
func (r *Reader) wrongImages(ctx context.Context, dst *woo.Store, imgs []woo.Image) bool {
	for _, im := range imgs {
		g := filesPathRe.FindStringSubmatch(im.Src)
		if g == nil {
			continue
		}
		id, _ := strconv.ParseUint(g[1], 10, 64)
		m, err := dst.DBMedia(ctx, id)
		if err != nil {
			return true
		}
		name, _ := url.PathUnescape(g[2])
		if name != "" && name != m.Filename && woo.Slugify(name) != woo.Slugify(m.Filename) {
			return true
		}
	}
	return false
}

// restoreProductImages gives the imported products that have no image here,
// or show another file than theirs (an address of the other shop's database
// kept as it was), their images from the other shop's database; a product
// whose images are right is never touched.
func (r *Reader) restoreProductImages(ctx context.Context, s *shopify.Service, by uint64) {
	dst := s.Woo
	var todo []shopify.Product
	_ = r.Products(ctx, func(p shopify.Product) error {
		if len(p.Images) > 0 {
			todo = append(todo, p)
		}
		return ctx.Err()
	})
	st := s.Step("productImages", int64(len(todo)))
	im := s.Images()
	for _, p := range todo {
		id, _ := dst.ProductIDByImportSource(ctx, p.SourceID)
		if id == 0 {
			s.Count(st, "skipped", nil, p.Title)
			continue
		}
		cur, err := dst.Product(ctx, id)
		if err != nil || (len(cur.Images) > 0 && !r.wrongImages(ctx, dst, cur.Images)) {
			s.Count(st, "unchanged", err, p.Title)
			continue
		}
		imgs := []woo.Image{}
		for _, ref := range p.Images {
			img, err := dst.ImportImage(ctx, im, ref.Src, ref.Alt, by)
			if err != nil {
				s.Warn(fmt.Sprintf("%s: image %s: %v", p.Title, ref.Src, err))
				continue
			}
			imgs = append(imgs, img)
		}
		if len(imgs) == 0 {
			s.Count(st, "failed", fmt.Errorf("no image could be read"), p.Title)
			continue
		}
		_, err = dst.SaveProduct(ctx, id, woo.ProductInput{Images: &imgs}, by)
		s.Count(st, "updated", err, p.Title)
	}
}

// ------------------------------------------------------------------ audit trail, IPs

func (r *Reader) importAudit(ctx context.Context, s *shopify.Service, users map[uint64]uint64) {
	from := r.mark()
	r.copyRows(ctx, s, "cwmerch_audit_log", []string{"id", "user_id", "action", "subject_type", "subject_id", "data", "created_at"}, []string{"id"},
		users, "user_id", true, func(m map[string]any) bool {
			var doc map[string]any
			if s, ok := m["data"].(string); ok && json.Unmarshal([]byte(s), &doc) == nil && doc != nil {
				doc["importedFrom"] = from
				if b, err := json.Marshal(doc); err == nil {
					m["data"] = string(b)
				}
			}
			return true
		})
	r.copyRows(ctx, s, "cwmerch_sessions", []string{"id", "user_id", "ip", "data", "created_at", "updated_at"}, []string{"ip", "user_id"}, users, "user_id", false, nil)
	r.copyRows(ctx, s, "cwmerch_ip_users", []string{"ip", "user_id", "source", "created_at", "updated_at"}, []string{"ip", "user_id", "source"}, users, "user_id", false, nil)
	r.copyRows(ctx, s, "cwmerch_ip_bans", []string{"id", "ip", "data", "created_at"}, []string{"ip"}, nil, "", false, nil)
	r.copyRows(ctx, s, "cwmerch_ip_geo", []string{"ip", "data", "created_at", "updated_at"}, []string{"ip"}, nil, "", false, nil)
}

// ------------------------------------------------------------------ files in the source's database

var filesPathRe = regexp.MustCompile(`/v1/files/(\d+)(?:/([^/?#"'\s<>()]*))?`)

// LocalMedia reads a file from another cwmerch shop's database instead of
// downloading it (shopify.LocalMediaSource): one of its /v1/files/{id}/{name}
// addresses (whatever host it names: the same shop may be moving to a new
// database, the name must match), or an address it had copied (its
// cwmerch_media_sources). Like the database clone, the files come from the
// database; unlike it, they get this shop's ids (the links are rewritten).
func (r *Reader) LocalMedia(ctx context.Context, src string) (woo.DBMedia, bool) {
	if !r.cwmerch || src == "" {
		return woo.DBMedia{}, false
	}
	if g := filesPathRe.FindStringSubmatch(src); g != nil {
		id, _ := strconv.ParseUint(g[1], 10, 64)
		if m, err := r.st.DBMedia(ctx, id); err == nil {
			name, _ := url.PathUnescape(g[2])
			if name == "" || name == m.Filename || woo.Slugify(name) == woo.Slugify(m.Filename) {
				return m, true
			}
		}
	}
	if ms, ok, err := r.st.MediaSourceFor(ctx, src); err == nil && ok {
		if m, err := r.st.DBMedia(ctx, ms.MediaID); err == nil {
			return m, true
		}
	}
	return woo.DBMedia{}, false
}

var filesURLRe = regexp.MustCompile(`(?:https?://[^\s"'<>()]+)?/v1/files/\d+/[^\s"'<>()?#]*`)

// relink rewrites, in a document read from the other shop, the addresses of
// its database files to this shop's copies (copied from its database).
func (r *Reader) relink(ctx context.Context, s *shopify.Service, v any, by uint64) any {
	switch x := v.(type) {
	case string:
		if !strings.Contains(x, "/v1/files/") {
			return x
		}
		im := s.Images()
		return filesURLRe.ReplaceAllStringFunc(x, func(u string) string {
			if r.isLocalFile(ctx, s.Woo, u) {
				return u // one of this shop's files already
			}
			if _, ok := r.LocalMedia(ctx, u); !ok {
				return u
			}
			if to, err := s.Woo.ImportURL(ctx, im, u, by); err == nil {
				return to
			}
			return u
		})
	case map[string]any:
		for k, val := range x {
			x[k] = r.relink(ctx, s, val, by)
		}
	case []any:
		for i, val := range x {
			x[i] = r.relink(ctx, s, val, by)
		}
	}
	return v
}

// relinkJSON is relink on a JSON document.
func (r *Reader) relinkJSON(ctx context.Context, s *shopify.Service, raw string, by uint64) string {
	if !strings.Contains(raw, "/v1/files/") {
		return raw
	}
	var v any
	if json.Unmarshal([]byte(raw), &v) != nil {
		return raw
	}
	out, err := json.Marshal(r.relink(ctx, s, v, by))
	if err != nil {
		return raw
	}
	return string(out)
}

// isLocalFile: u is a file of this shop's (its address, a file with that id
// and name here) - not the other shop's.
func (r *Reader) isLocalFile(ctx context.Context, dst *woo.Store, u string) bool {
	base := strings.TrimRight(dst.APIBase, "/")
	if base == "" || !strings.HasPrefix(u, base+"/v1/files/") {
		return false
	}
	g := filesPathRe.FindStringSubmatch(u)
	if g == nil {
		return false
	}
	id, _ := strconv.ParseUint(g[1], 10, 64)
	var name string
	if dst.DB.QueryRowContext(ctx, `SELECT filename FROM `+dst.T("cwmerch_media")+` WHERE id = ?`, id).Scan(&name) != nil {
		return false
	}
	theirs, err := r.st.DBMedia(ctx, id)
	if err != nil {
		return true // not the other shop's
	}
	// the same id on both sides (the same shop moved): ours if the same file
	var hash, theirHash string
	_ = dst.DB.QueryRowContext(ctx, `SELECT sha256 FROM `+dst.T("cwmerch_media")+` WHERE id = ?`, id).Scan(&hash)
	_ = r.db.QueryRowContext(ctx, `SELECT sha256 FROM `+r.db.T("cwmerch_media")+` WHERE id = ?`, id).Scan(&theirHash)
	return hash != "" && hash == theirHash && name == theirs.Filename
}

// relinkShop rewrites, everywhere in this shop (pages, posts, products,
// settings, announcements, testimonials), the links still pointing at the
// other shop's files to this shop's copies, so the pages imported before
// work again on their own.
func (r *Reader) relinkShop(ctx context.Context, s *shopify.Service, by uint64) {
	dst := s.Woo
	st := s.Step("links", 0)
	rows, err := dst.DB.QueryContext(ctx, `SELECT ID, post_content, post_excerpt FROM `+dst.T("posts")+`
		WHERE post_type IN ('page', 'post', 'product', 'product_variation') AND (post_content LIKE '%/v1/files/%' OR post_excerpt LIKE '%/v1/files/%')`)
	if err == nil {
		type post struct {
			id               uint64
			content, excerpt string
		}
		var list []post
		for rows.Next() {
			var p post
			if rows.Scan(&p.id, &p.content, &p.excerpt) == nil {
				list = append(list, p)
			}
		}
		rows.Close()
		for _, p := range list {
			c, _ := r.relink(ctx, s, p.content, by).(string)
			e, _ := r.relink(ctx, s, p.excerpt, by).(string)
			if c == p.content && e == p.excerpt {
				s.Count(st, "unchanged", nil, "")
				continue
			}
			_, err := dst.DB.ExecContext(ctx, `UPDATE `+dst.T("posts")+` SET post_content = ?, post_excerpt = ? WHERE ID = ?`, c, e, p.id)
			s.Count(st, "updated", err, strconv.FormatUint(p.id, 10))
		}
	}
	for _, t := range []string{"cwmerch_settings", "cwmerch_announcements", "cwmerch_testimonials"} {
		key := "id"
		if t == "cwmerch_settings" {
			key = "name"
		}
		rows, err := dst.DB.QueryContext(ctx, `SELECT `+key+`, CAST(data AS CHAR) FROM `+dst.T(t)+` WHERE CAST(data AS CHAR) LIKE '%/v1/files/%'`)
		if err != nil {
			s.Warn("links: " + t + ": " + err.Error())
			continue
		}
		type row struct{ key, data string }
		var list []row
		for rows.Next() {
			var x row
			if rows.Scan(&x.key, &x.data) == nil {
				list = append(list, x)
			}
		}
		rows.Close()
		for _, x := range list {
			out := r.relinkJSON(ctx, s, x.data, by)
			if out == x.data || normJSON(out) == normJSON(x.data) {
				s.Count(st, "unchanged", nil, "")
				continue
			}
			_, err := dst.DB.ExecContext(ctx, `UPDATE `+dst.T(t)+` SET data = ? WHERE `+key+` = ?`, out, x.key)
			s.Count(st, "updated", err, t+" "+x.key)
		}
	}
	dst.ForgetOptions()
}

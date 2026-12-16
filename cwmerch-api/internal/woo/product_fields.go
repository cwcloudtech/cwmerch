package woo

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"html"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"cwmerch-api/internal/php"
)

// ProductField is the definition of an extra field of the product pages
// ("Utilisation", "Principaux ingrédients", "Contenance"…), in
// cwmerch_product_fields. Its values stay in WordPress' postmeta under Key,
// where the ACF plugin keeps them, so a WordPress site running on the same
// database (double run) keeps showing and editing the same values.
type ProductField struct {
	ID  uint64 `json:"id"`
	Key string `json:"key"`
	// Label is the title shown above the value on the product page.
	Label string `json:"label"`
	// Type: text (one line), textarea (line breaks kept), html, number or
	// choice (one of Choices).
	Type    string   `json:"type"`
	Choices []string `json:"choices"`
	// Placement: details (a titled block under the description), accordion
	// (a foldable section under the description, its title as header),
	// additional (the same foldable section in the "Additional information"
	// tab, after the attributes) or summary (the bare value next to the
	// price, e.g. "50 ml").
	Placement string `json:"placement"`
	// Open: a foldable section (accordion, additional) shown unfolded when
	// the page opens.
	Open    bool `json:"open,omitempty"`
	Visible bool `json:"visible"`
	// AcfKey is the ACF field key ("field_6392f181be97b") when the field comes
	// from ACF: written in "_<key>" with the value, as ACF does.
	AcfKey string `json:"acfKey,omitempty"`
	// UnitField is the key of another field holding this one's unit
	// (p_contenance_mesure: "ml", "g"): the page shows "Contenance: 230 g" on
	// one line and no longer the unit field on its own. "" = none.
	UnitField string `json:"unitField,omitempty"`
	Source    string `json:"source"`
	Position  int    `json:"position"`
}

// ProductFieldValue is a filled, visible field of a product, for its page.
type ProductFieldValue struct {
	Key       string `json:"key"`
	Label     string `json:"label"`
	Type      string `json:"type"`
	Placement string `json:"placement"`
	Open      bool   `json:"open,omitempty"`
	Value     string `json:"value"`
}

type productFieldData struct {
	Label     string   `json:"label"`
	Type      string   `json:"type"`
	Choices   []string `json:"choices,omitempty"`
	Placement string   `json:"placement"`
	Open      bool     `json:"open,omitempty"`
	Visible   bool     `json:"visible"`
	AcfKey    string   `json:"acfKey,omitempty"`
	UnitField string   `json:"unitField,omitempty"`
}

// Product field limits.
const (
	ProductFieldsMax      = 40
	ProductFieldMaxLabel  = 120
	ProductFieldMaxValue  = 20000
	ProductFieldMaxChoice = 50
)

// Foldable tells a field shown as a foldable section (accordion, additional).
func (f ProductField) Foldable() bool {
	return f.Placement == "accordion" || f.Placement == "additional"
}

var (
	productFieldKeyRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
	productFieldTypes   = []string{"text", "textarea", "html", "number", "choice"}
	productFieldSources = []string{"manual", "acf", "divi", "shopify"}
	// productFieldPlacements: where a field shows on the product page
	productFieldPlacements = []string{"details", "accordion", "additional", "summary"}
	// Keys WooCommerce/WordPress/Divi use for themselves: never a field.
	productFieldReserved = []string{"total_sales", "et_enqueued_post_fonts"}
)

func cleanProductField(f ProductField) (ProductField, error) {
	f.Key = strings.TrimSpace(f.Key)
	if !productFieldKeyRe.MatchString(f.Key) || slices.Contains(productFieldReserved, f.Key) {
		return f, refuse(http.StatusBadRequest, "errors.productFieldKeyInvalid", "A field key is letters, digits, - and _ (64 characters max, not starting with _)")
	}
	f.Label = strings.Join(strings.Fields(f.Label), " ")
	if f.Label == "" {
		f.Label = f.Key
	}
	if len([]rune(f.Label)) > ProductFieldMaxLabel {
		return f, refuse(http.StatusBadRequest, "errors.textTooLong", "A field label is too long")
	}
	if f.Type == "" {
		f.Type = "text"
	}
	if !slices.Contains(productFieldTypes, f.Type) {
		return f, refuse(http.StatusBadRequest, "errors.productFieldTypeInvalid", "Unknown field type")
	}
	choices := []string{}
	for _, c := range f.Choices {
		if c = strings.TrimSpace(c); c != "" && !slices.Contains(choices, c) {
			choices = append(choices, c)
		}
	}
	if len(choices) > ProductFieldMaxChoice {
		return f, refuse(http.StatusBadRequest, "errors.textTooLong", "Too many choices")
	}
	f.Choices = choices
	if f.Type != "choice" {
		f.Choices = []string{}
	}
	if !slices.Contains(productFieldPlacements, f.Placement) {
		f.Placement = "details"
	}
	if !f.Foldable() {
		f.Open = false
	}
	if !slices.Contains(productFieldSources, f.Source) {
		f.Source = "manual"
	}
	f.AcfKey = strings.TrimSpace(f.AcfKey)
	if f.AcfKey != "" && !strings.HasPrefix(f.AcfKey, "field_") {
		f.AcfKey = ""
	}
	f.UnitField = strings.TrimSpace(f.UnitField)
	return f, nil
}

// checkUnitFields: a unit field is another field of the list, itself with no
// unit.
func checkUnitFields(fields []ProductField) error {
	byKey := map[string]ProductField{}
	for _, f := range fields {
		byKey[f.Key] = f
	}
	for _, f := range fields {
		if f.UnitField == "" {
			continue
		}
		u, ok := byKey[f.UnitField]
		if !ok || u.Key == f.Key || u.UnitField != "" {
			return refuse(http.StatusBadRequest, "errors.productFieldUnitInvalid", "The unit of "+f.Key+" must be another field of the list (with no unit itself)")
		}
	}
	return nil
}

// unitSuffixes pair a field with its unit by key: p_contenance + p_contenance_mesure.
var unitSuffixes = []string{"_mesure", "_unite", "_unit", "_uom"}

// pairUnitFields keeps each field's unit of the previous definitions and,
// for a field with none, takes "<key>_mesure" ("_unite", "_unit", "_uom")
// when that field exists (the re-sync from ACF/Divi).
func pairUnitFields(fields, previous []ProductField) {
	keys := map[string]bool{}
	for _, f := range fields {
		keys[f.Key] = true
	}
	prev := map[string]string{}
	for _, f := range previous {
		prev[f.Key] = f.UnitField
	}
	for i, f := range fields {
		if u, ok := prev[f.Key]; ok && u != "" && keys[u] {
			fields[i].UnitField = u
			continue
		}
		for _, suf := range unitSuffixes {
			if keys[f.Key+suf] && !strings.HasSuffix(f.Key, suf) {
				fields[i].UnitField = f.Key + suf
				break
			}
		}
	}
	// a unit field has no unit itself
	units := map[string]bool{}
	for _, f := range fields {
		if f.UnitField != "" {
			units[f.UnitField] = true
		}
	}
	for i, f := range fields {
		if units[f.Key] {
			fields[i].UnitField = ""
		}
	}
}

// withUnits joins each visible field's value with its unit's ("230" + "g" =
// "230 g") and drops the unit fields used so (shown with their value).
func withUnits(fields []ProductField, values map[string]string) []ProductFieldValue {
	used := map[string]bool{}
	for _, f := range fields {
		if f.Visible && f.UnitField != "" && strings.TrimSpace(values[f.Key]) != "" {
			used[f.UnitField] = true
		}
	}
	out := []ProductFieldValue{}
	for _, f := range fields {
		v := strings.TrimSpace(values[f.Key])
		if !f.Visible || v == "" || used[f.Key] {
			continue
		}
		if f.UnitField != "" {
			if u := strings.TrimSpace(values[f.UnitField]); u != "" {
				v += " " + u
			}
		}
		out = append(out, ProductFieldValue{Key: f.Key, Label: f.Label, Type: f.Type, Placement: f.Placement, Open: f.Open, Value: v})
	}
	return out
}

// ProductFields is every field definition, in order.
func (s *Store) ProductFields(ctx context.Context) ([]ProductField, error) {
	return s.productFields(ctx, s.DB)
}

func (s *Store) productFields(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}) ([]ProductField, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, meta_key, position, source, data FROM `+s.T("cwmerch_product_fields")+` ORDER BY position, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ProductField{}
	for rows.Next() {
		var f ProductField
		var raw []byte
		if err := rows.Scan(&f.ID, &f.Key, &f.Position, &f.Source, &raw); err != nil {
			return nil, err
		}
		var d productFieldData
		_ = json.Unmarshal(raw, &d)
		f.Label, f.Type, f.Choices, f.Placement, f.Open, f.Visible, f.AcfKey, f.UnitField = d.Label, d.Type, d.Choices, d.Placement, d.Open, d.Visible, d.AcfKey, d.UnitField
		if f.Choices == nil {
			f.Choices = []string{}
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// SaveProductFields replaces the definitions by the list, in its order. The
// values of a removed field stay in postmeta (adding it back shows them again).
func (s *Store) SaveProductFields(ctx context.Context, in []ProductField, by uint64) ([]ProductField, error) {
	if len(in) > ProductFieldsMax {
		return nil, refuse(http.StatusBadRequest, "errors.productFieldsTooMany", "Too many fields")
	}
	clean := make([]ProductField, 0, len(in))
	seen := map[string]bool{}
	for _, f := range in {
		f, err := cleanProductField(f)
		if err != nil {
			return nil, err
		}
		if seen[strings.ToLower(f.Key)] {
			return nil, refuse(http.StatusBadRequest, "errors.productFieldKeyDuplicate", "Two fields have the key "+f.Key)
		}
		seen[strings.ToLower(f.Key)] = true
		clean = append(clean, f)
	}
	if err := checkUnitFields(clean); err != nil {
		return nil, err
	}
	err := s.DB.InTx(ctx, func(tx *sql.Tx) error { return s.replaceProductFields(ctx, tx, clean, by) })
	if err != nil {
		return nil, err
	}
	return s.ProductFields(ctx)
}

// EnsureProductFields adds the fields of the list whose key the shop has
// not (at the end, in order); the existing ones are kept as they are (their
// title, placement, order). It answers the keys added; past ProductFieldsMax
// the others are left out (skipped).
func (s *Store) EnsureProductFields(ctx context.Context, add []ProductField, by uint64) (added, skipped []string, err error) {
	err = s.DB.InTx(ctx, func(tx *sql.Tx) error {
		added, skipped = nil, nil
		fields, err := s.productFields(ctx, tx)
		if err != nil {
			return err
		}
		have := map[string]bool{}
		for _, f := range fields {
			have[strings.ToLower(f.Key)] = true
		}
		for _, f := range add {
			f, err := cleanProductField(f)
			if err != nil || have[strings.ToLower(f.Key)] {
				continue
			}
			if len(fields) >= ProductFieldsMax {
				skipped = append(skipped, f.Key)
				continue
			}
			have[strings.ToLower(f.Key)] = true
			fields = append(fields, f)
			added = append(added, f.Key)
		}
		if len(added) == 0 {
			return nil
		}
		return s.replaceProductFields(ctx, tx, fields, by)
	})
	return added, skipped, err
}

func (s *Store) replaceProductFields(ctx context.Context, tx *sql.Tx, fields []ProductField, by uint64) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM `+s.T("cwmerch_product_fields")); err != nil {
		return err
	}
	for i, f := range fields {
		raw, _ := json.Marshal(productFieldData{Label: f.Label, Type: f.Type, Choices: f.Choices, Placement: f.Placement, Open: f.Open, Visible: f.Visible, AcfKey: f.AcfKey, UnitField: f.UnitField})
		if _, err := tx.ExecContext(ctx, `INSERT INTO `+s.T("cwmerch_product_fields")+` (meta_key, position, source, data, created_by, updated_by) VALUES (?, ?, ?, ?, ?, ?)`,
			f.Key, i, f.Source, string(raw), nullID(by), nullID(by)); err != nil {
			return err
		}
	}
	return nil
}

func nullID(id uint64) any {
	if id == 0 {
		return nil
	}
	return id
}

// ProductFieldValues is a product's value of every defined field ("" when
// unset), keyed by field key.
func (s *Store) ProductFieldValues(ctx context.Context, productID uint64) (map[string]string, error) {
	fields, err := s.ProductFields(ctx)
	if err != nil {
		return nil, err
	}
	return s.productFieldValues(ctx, productID, fields)
}

func (s *Store) productFieldValues(ctx context.Context, productID uint64, fields []ProductField) (map[string]string, error) {
	out := map[string]string{}
	if len(fields) == 0 {
		return out, nil
	}
	keys := make([]any, 0, len(fields)+1)
	keys = append(keys, productID)
	for _, f := range fields {
		out[f.Key] = ""
		keys = append(keys, f.Key)
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT meta_key, meta_value FROM `+s.T("postmeta")+` WHERE post_id = ? AND meta_key IN (`+
		strings.TrimSuffix(strings.Repeat("?, ", len(fields)), ", ")+`) ORDER BY meta_id`, keys...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var v sql.NullString
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		// Keys compare case-insensitively in MySQL: file under the field's own.
		for _, f := range fields {
			if strings.EqualFold(f.Key, k) && out[f.Key] == "" {
				out[f.Key] = v.String
			}
		}
	}
	return out, rows.Err()
}

// SaveProductFieldValues writes a product's values of the given fields (the
// others are kept), where ACF keeps them: postmeta <key> plus "_<key>" = the
// ACF field key when the field comes from ACF.
func (s *Store) SaveProductFieldValues(ctx context.Context, productID uint64, values map[string]string) (map[string]string, error) {
	fields, err := s.ProductFields(ctx)
	if err != nil {
		return nil, err
	}
	var n int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+s.T("posts")+` WHERE ID = ? AND post_type = 'product'`, productID).Scan(&n); err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, ErrNotFound
	}
	byKey := map[string]ProductField{}
	for _, f := range fields {
		byKey[f.Key] = f
	}
	clean := map[string]string{}
	for k, v := range values {
		f, ok := byKey[k]
		if !ok {
			return nil, refuse(http.StatusBadRequest, "errors.productFieldUnknown", "Unknown product field "+k)
		}
		v = strings.TrimSpace(strings.ReplaceAll(v, "\r\n", "\n"))
		if len([]rune(v)) > ProductFieldMaxValue {
			return nil, refuse(http.StatusBadRequest, "errors.textTooLong", "The value of "+f.Label+" is too long")
		}
		if v != "" && f.Type == "number" {
			if _, err := strconv.ParseFloat(strings.ReplaceAll(v, ",", "."), 64); err != nil {
				return nil, refuse(http.StatusBadRequest, "errors.productFieldNumber", f.Label+" must be a number")
			}
		}
		if v != "" && f.Type == "choice" && len(f.Choices) > 0 && !slices.Contains(f.Choices, v) {
			return nil, refuse(http.StatusBadRequest, "errors.productFieldChoice", f.Label+" must be one of "+strings.Join(f.Choices, ", "))
		}
		clean[k] = v
	}
	err = s.DB.InTx(ctx, func(tx *sql.Tx) error {
		for k, v := range clean {
			if err := s.setPostMeta(ctx, tx, productID, k, v); err != nil {
				return err
			}
			if f := byKey[k]; f.AcfKey != "" {
				if err := s.setPostMeta(ctx, tx, productID, "_"+k, f.AcfKey); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.productFieldValues(ctx, productID, fields)
}

// PublicProductFields is a product's visible, filled fields, in order.
func (s *Store) PublicProductFields(ctx context.Context, productID uint64) ([]ProductFieldValue, error) {
	fields, err := s.ProductFields(ctx)
	if err != nil {
		return nil, err
	}
	// the visible fields and their units (a unit field may be hidden)
	needed := []ProductField{}
	want := map[string]bool{}
	for _, f := range fields {
		if f.Visible {
			want[f.Key] = true
			if f.UnitField != "" {
				want[f.UnitField] = true
			}
		}
	}
	for _, f := range fields {
		if want[f.Key] {
			needed = append(needed, f)
		}
	}
	values, err := s.productFieldValues(ctx, productID, needed)
	if err != nil {
		return nil, err
	}
	return withUnits(fields, values), nil
}

// ------------------------------------------------------------------ ACF / Divi

// ProductFieldsSync is what a re-sync from ACF/Divi found and did.
type ProductFieldsSync struct {
	Fields []ProductField `json:"fields"`
	// AcfFields is how many ACF fields of products were found.
	AcfFields int `json:"acfFields"`
	// DiviLayout is the Divi product page layout read ("" = none).
	DiviLayout   string `json:"diviLayout"`
	DiviLayoutID uint64 `json:"diviLayoutId,omitempty"`
	// Values is, per field, how many products have it filled.
	Values map[string]int `json:"values"`
	// OtherKeys are product meta keys with values that no field shows (former
	// ACF fields…): adding a field with that key shows them.
	OtherKeys map[string]int `json:"otherKeys"`
}

type acfField struct {
	Key, Name, Label, Type string
	Choices                []string
}

// SyncProductFieldsFromDivi REPLACES the field definitions by those of ACF
// (its fields of products) as the Divi product page layout shows them: its
// titles ("Principaux ingrédients"), its order, the fields it shows with no
// title next to the price (summary). ACF fields Divi does not show are kept
// hidden. Values are not touched: they are already the ones WordPress shows
// (same postmeta). Nothing changes when the shop has neither ACF nor Divi.
func (s *Store) SyncProductFieldsFromDivi(ctx context.Context, by uint64) (ProductFieldsSync, error) {
	rep := ProductFieldsSync{Values: map[string]int{}, OtherKeys: map[string]int{}}
	acf, err := s.acfProductFields(ctx)
	if err != nil {
		return rep, err
	}
	rep.AcfFields = len(acf)
	layoutID, layoutTitle, content, err := s.diviProductLayout(ctx)
	if err != nil {
		return rep, err
	}
	refs := diviCustomMetaRefs(content)
	if len(refs) > 0 {
		rep.DiviLayout, rep.DiviLayoutID = layoutTitle, layoutID
	}
	if len(acf) == 0 && len(refs) == 0 {
		return rep, refuse(http.StatusNotFound, "errors.productFieldsNoDivi", "No ACF product field nor Divi product layout was found")
	}
	byName := map[string]acfField{}
	for _, a := range acf {
		byName[a.Name] = a
	}
	fields := []ProductField{}
	seen := map[string]bool{}
	add := func(f ProductField) {
		if c, err := cleanProductField(f); err == nil && !seen[c.Key] {
			seen[c.Key] = true
			fields = append(fields, c)
		}
	}
	for _, r := range refs {
		a, isAcf := byName[r.Key]
		f := ProductField{Key: r.Key, Label: r.Title, Type: "text", Visible: true, Source: "divi", Placement: "details"}
		if r.Title == "" {
			f.Placement = "summary"
			f.Label = r.Key
		}
		if isAcf {
			f.Type, f.Choices, f.AcfKey = a.Type, a.Choices, a.Key
			if r.Title == "" {
				f.Label = a.Label
			}
		}
		add(f)
	}
	for _, a := range acf {
		add(ProductField{Key: a.Name, Label: a.Label, Type: a.Type, Choices: a.Choices, AcfKey: a.Key, Source: "acf",
			Placement: "details", Visible: len(refs) == 0})
	}
	if len(fields) > ProductFieldsMax {
		fields = fields[:ProductFieldsMax]
	}
	previous, _ := s.ProductFields(ctx)
	pairUnitFields(fields, previous)
	if err := s.DB.InTx(ctx, func(tx *sql.Tx) error { return s.replaceProductFields(ctx, tx, fields, by) }); err != nil {
		return rep, err
	}
	if rep.Fields, err = s.ProductFields(ctx); err != nil {
		return rep, err
	}
	counts, err := s.productMetaCounts(ctx)
	if err != nil {
		return rep, err
	}
	for k, n := range counts {
		if seen[k] {
			rep.Values[k] = n
		} else if productFieldKeyRe.MatchString(k) && !slices.Contains(productFieldReserved, k) {
			rep.OtherKeys[k] = n
		}
	}
	for k := range seen {
		if _, ok := rep.Values[k]; !ok {
			rep.Values[k] = 0
		}
	}
	return rep, nil
}

// acfProductFields is the ACF fields of the published field groups shown on
// products, in their order.
func (s *Store) acfProductFields(ctx context.Context) ([]acfField, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT ID, post_content FROM `+s.T("posts")+` WHERE post_type = 'acf-field-group' AND post_status = 'publish' ORDER BY menu_order, ID`)
	if err != nil {
		return nil, err
	}
	groups := []any{}
	for rows.Next() {
		var id uint64
		var content string
		if err := rows.Scan(&id, &content); err != nil {
			rows.Close()
			return nil, err
		}
		if acfGroupOnProducts(php.UnmarshalArray(content)) {
			groups = append(groups, id)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(groups) == 0 {
		return nil, err
	}
	rows, err = s.DB.QueryContext(ctx, `SELECT post_name, post_excerpt, post_title, post_content FROM `+s.T("posts")+
		` WHERE post_type = 'acf-field' AND post_status = 'publish' AND post_parent IN (`+strings.TrimSuffix(strings.Repeat("?, ", len(groups)), ", ")+
		`) ORDER BY post_parent, menu_order, ID`, groups...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []acfField{}
	for rows.Next() {
		var a acfField
		var content string
		if err := rows.Scan(&a.Key, &a.Name, &a.Label, &content); err != nil {
			return nil, err
		}
		settings := php.UnmarshalArray(content)
		switch settings.String("type") {
		case "text", "email", "url", "":
			a.Type = "text"
		case "textarea":
			a.Type = "textarea"
		case "wysiwyg":
			a.Type = "html"
		case "number", "range":
			a.Type = "number"
		case "radio", "select", "button_group":
			a.Type = "choice"
			for _, k := range settings.Arr("choices").Keys {
				a.Choices = append(a.Choices, php.ToString(k))
			}
		default:
			continue // images, repeaters…: not a text a page shows
		}
		if a.Name != "" {
			out = append(out, a)
		}
	}
	return out, rows.Err()
}

func acfGroupOnProducts(group *php.Array) bool {
	if group == nil {
		return false
	}
	for _, or := range group.Arr("location").List() {
		and, _ := or.(*php.Array)
		for _, rule := range and.List() {
			r, _ := rule.(*php.Array)
			if r != nil && r.String("param") == "post_type" && r.String("operator") == "==" && r.String("value") == "product" {
				return true
			}
		}
	}
	return false
}

// diviProductLayout is the body layout the Divi Theme Builder uses for the
// product pages: the published theme builder's template whose use_on is the
// products (all of them first), else the layout of any such template.
func (s *Store) diviProductLayout(ctx context.Context) (id uint64, title, content string, err error) {
	// The templates of the published theme builders. Matched here rather than
	// in SQL: comparing meta_value with a CAST of the ID mixes the tables'
	// collation with the connection's (MySQL 5.7 refuses it, error 1267).
	active := map[uint64]bool{}
	trows, err := s.DB.QueryContext(ctx, `SELECT tbm.meta_value FROM `+s.T("postmeta")+` tbm
		JOIN `+s.T("posts")+` b ON b.ID = tbm.post_id AND b.post_type = 'et_theme_builder' AND b.post_status = 'publish'
		WHERE tbm.meta_key = '_et_template'`)
	if err != nil {
		return 0, "", "", err
	}
	for trows.Next() {
		var v sql.NullString
		if err := trows.Scan(&v); err != nil {
			trows.Close()
			return 0, "", "", err
		}
		if tid := ParseID(v.String); tid != 0 {
			active[tid] = true
		}
	}
	trows.Close()
	if err := trows.Err(); err != nil {
		return 0, "", "", err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT t.ID,
			MAX(CASE WHEN u.meta_value = 'singular:post_type:product:all' THEN 1 ELSE 0 END), MAX(l.meta_value)
		FROM `+s.T("posts")+` t
		JOIN `+s.T("postmeta")+` u ON u.post_id = t.ID AND u.meta_key = '_et_use_on' AND u.meta_value LIKE 'singular:post_type:product:%'
		JOIN `+s.T("postmeta")+` l ON l.post_id = t.ID AND l.meta_key = '_et_body_layout_id'
		WHERE t.post_type = 'et_template' AND t.post_status = 'publish'
		GROUP BY t.ID`)
	if err != nil {
		return 0, "", "", err
	}
	type cand struct {
		layout      uint64
		active, all int
		templateID  uint64
	}
	cands := []cand{}
	for rows.Next() {
		var c cand
		var layout sql.NullString
		if err := rows.Scan(&c.templateID, &c.all, &layout); err != nil {
			rows.Close()
			return 0, "", "", err
		}
		if active[c.templateID] {
			c.active = 1
		}
		if c.layout = ParseID(layout.String); c.layout != 0 {
			cands = append(cands, c)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, "", "", err
	}
	// The active theme builder's template first, for all products first, newest first.
	slices.SortStableFunc(cands, func(a, b cand) int {
		if a.active != b.active {
			return b.active - a.active
		}
		if a.all != b.all {
			return b.all - a.all
		}
		return int(int64(b.templateID) - int64(a.templateID))
	})
	for _, c := range cands {
		err := s.DB.QueryRowContext(ctx, `SELECT ID, post_title, post_content FROM `+s.T("posts")+` WHERE ID = ? AND post_type = 'et_body_layout' AND post_status = 'publish'`,
			c.layout).Scan(&id, &title, &content)
		if err == nil && len(diviCustomMetaRefs(content)) > 0 {
			return id, title, content, nil
		}
		if err != nil && err != sql.ErrNoRows {
			return 0, "", "", err
		}
	}
	return 0, "", "", nil
}

type diviRef struct{ Key, Title string }

var (
	diviDCRe    = regexp.MustCompile(`@ET-DC@([A-Za-z0-9+/=_-]+)@`)
	diviVarRe   = regexp.MustCompile(`\$variable\((\{.*?\})\)\$`)
	htmlTagRe   = regexp.MustCompile(`<[^>]*>`)
	headingTail = regexp.MustCompile(`(?is)<h[1-6][^>]*>([^<]*)</h[1-6]>\s*$`)
)

// diviCustomMetaRefs is the custom fields a Divi layout shows (dynamic content
// "custom_meta_<key>", Divi 4 "@ET-DC@<base64>@" or Divi 5 "$variable(…)$"),
// in order, each with its title: the "before" text of the dynamic content,
// else a heading right before it in the module ("" = none).
func diviCustomMetaRefs(content string) []diviRef {
	type hit struct {
		pos     int
		name    string
		before  string
		matched bool
	}
	hits := []hit{}
	for _, m := range diviDCRe.FindAllStringSubmatchIndex(content, -1) {
		token := content[m[2]:m[3]]
		raw, err := base64.StdEncoding.DecodeString(token)
		if err != nil {
			if raw, err = base64.RawURLEncoding.DecodeString(strings.TrimRight(token, "=")); err != nil {
				continue
			}
		}
		var dc struct {
			Content  string         `json:"content"`
			Settings map[string]any `json:"settings"`
		}
		if json.Unmarshal(raw, &dc) == nil {
			hits = append(hits, hit{pos: m[0], name: dc.Content, before: settingString(dc.Settings, "before"), matched: true})
		}
	}
	for _, m := range diviVarRe.FindAllStringSubmatchIndex(content, -1) {
		raw := strings.NewReplacer(`"`, `"`, `<`, `<`, `>`, `>`, `&`, `&`).Replace(content[m[2]:m[3]])
		var v struct {
			Value struct {
				Name     string         `json:"name"`
				Settings map[string]any `json:"settings"`
			} `json:"value"`
		}
		if json.Unmarshal([]byte(raw), &v) == nil {
			hits = append(hits, hit{pos: m[0], name: v.Value.Name, before: settingString(v.Value.Settings, "before"), matched: true})
		}
	}
	slices.SortFunc(hits, func(a, b hit) int { return a.pos - b.pos })
	out := []diviRef{}
	seen := map[string]bool{}
	for _, h := range hits {
		key, ok := strings.CutPrefix(h.name, "custom_meta_")
		if !ok || key == "" || strings.HasPrefix(key, "_") || seen[key] {
			continue
		}
		seen[key] = true
		title := cleanTitle(h.before)
		if title == "" {
			// A heading typed in the module right before the value.
			start := strings.LastIndex(content[:h.pos], "]")
			if mm := headingTail.FindStringSubmatch(content[max(start+1, 0):h.pos]); mm != nil {
				title = cleanTitle(mm[1])
			}
		}
		out = append(out, diviRef{Key: key, Title: title})
	}
	return out
}

func settingString(m map[string]any, k string) string {
	s, _ := m[k].(string)
	return s
}

func cleanTitle(s string) string {
	s = html.UnescapeString(htmlTagRe.ReplaceAllString(s, " "))
	return strings.TrimRight(strings.Join(strings.Fields(s), " "), " :")
}

// productMetaCounts is, per meta key not starting with "_", how many products
// have it filled.
func (s *Store) productMetaCounts(ctx context.Context) (map[string]int, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT pm.meta_key, COUNT(DISTINCT pm.post_id) FROM `+s.T("postmeta")+` pm
		JOIN `+s.T("posts")+` p ON p.ID = pm.post_id AND p.post_type = 'product'
		WHERE pm.meta_key NOT LIKE '\_%' AND pm.meta_value IS NOT NULL AND pm.meta_value <> '' GROUP BY pm.meta_key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var k string
		var n int
		if err := rows.Scan(&k, &n); err != nil {
			return nil, err
		}
		out[k] = n
	}
	return out, rows.Err()
}

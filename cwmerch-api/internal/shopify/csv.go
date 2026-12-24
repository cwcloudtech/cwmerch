package shopify

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// FileReport describes one uploaded file: what it was recognised as and what
// it holds.
type FileReport struct {
	Name        string   `json:"name"`
	Kind        string   `json:"kind"`
	Rows        int      `json:"rows"`
	Products    int      `json:"products,omitempty"`
	Variants    int      `json:"variants,omitempty"`
	Images      int      `json:"images,omitempty"`
	Categories  int      `json:"categories,omitempty"`
	Customers   int      `json:"customers,omitempty"`
	StockLevels int      `json:"stockLevels,omitempty"`
	Orders      int      `json:"orders,omitempty"`
	Warnings    []string `json:"warnings,omitempty"`
	Error       string   `json:"error,omitempty"`
}

// header maps a CSV's column names (lower case, trimmed) to their index.
type header map[string]int

func (h header) has(names ...string) bool {
	for _, n := range names {
		if _, ok := h[n]; ok {
			return true
		}
	}
	return false
}

func (h header) hasPrefix(prefix string) bool {
	for k := range h {
		if strings.HasPrefix(k, prefix) {
			return true
		}
	}
	return false
}

// get answers the first of the columns present (aliases of one field).
func (h header) get(row []string, names ...string) string {
	for _, n := range names {
		if i, ok := h[n]; ok && i < len(row) {
			if v := strings.TrimSpace(row[i]); v != "" {
				return v
			}
		}
	}
	return ""
}

// Detect tells what a Shopify export is from its columns.
func Detect(cols []string) string {
	h := makeHeader(cols)
	switch {
	case h.has("financial status", "lineitem name"):
		return KindOrders
	case h.has("handle") && h.has("location") && (h.has("available") || h.hasPrefix("on hand")):
		return KindInventory
	case h.has("handle") && h.has("variant price", "body (html)", "variant sku"):
		return KindProducts
	case h.has("email") && h.has("first name", "last name"):
		return KindCustomers
	}
	return KindUnknown
}

func makeHeader(cols []string) header {
	h := header{}
	for i, c := range cols {
		c = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(c, "\ufeff")))
		if _, dup := h[c]; !dup {
			h[c] = i
		}
	}
	return h
}

// ParseFile reads one CSV export, recognising its kind.
func ParseFile(name string, r io.Reader) (FileReport, Data, error) {
	rep := FileReport{Name: name, Kind: KindUnknown}
	raw, err := io.ReadAll(r)
	if err != nil {
		return rep, Data{}, err
	}
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	cr := csv.NewReader(bytes.NewReader(raw))
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true
	// Shopify exports are comma separated; a spreadsheet may have re-saved
	// the file with semicolons
	if first, _, _ := strings.Cut(string(raw[:min(len(raw), 4096)]), "\n"); strings.Count(first, ";") > strings.Count(first, ",") {
		cr.Comma = ';'
	}
	cols, err := cr.Read()
	if err != nil {
		return rep, Data{}, errors.New("not a CSV file, or an empty one")
	}
	rep.Kind = Detect(cols)
	h := makeHeader(cols)
	var rows [][]string
	for {
		row, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return rep, Data{}, fmt.Errorf("line %d: %v", len(rows)+2, err)
		}
		if blank(row) {
			continue
		}
		rows = append(rows, row)
	}
	rep.Rows = len(rows)
	var d Data
	switch rep.Kind {
	case KindProducts:
		d.Products, rep.Warnings = parseProducts(h, rows)
		cats := map[string]bool{}
		for _, p := range d.Products {
			rep.Variants += len(p.Variants)
			rep.Images += len(p.Images)
			if c := categoryOf(p); len(c) > 0 {
				cats[strings.Join(c, " > ")] = true
			}
		}
		rep.Products, rep.Categories = len(d.Products), len(cats)
	case KindCustomers:
		d.Customers, rep.Warnings = parseCustomers(h, rows)
		rep.Customers = len(d.Customers)
	case KindInventory:
		d.Stock = parseInventory(h, rows)
		rep.StockLevels = len(d.Stock)
	case KindOrders:
		d.Orders, rep.Warnings = parseOrders(h, rows)
		rep.Orders = len(d.Orders)
	default:
		rep.Warnings = append(rep.Warnings, "not a Shopify products, customers, inventory or orders export")
	}
	return rep, d, nil
}

func blank(row []string) bool {
	for _, c := range row {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}

func truthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "true", "yes", "1", "y", "oui", "vrai":
		return true
	}
	return false
}

func splitList(v string) []string {
	out := []string{}
	for _, t := range strings.Split(v, ",") {
		if t = strings.TrimSpace(t); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func number(v string) string {
	v = strings.TrimSpace(strings.ReplaceAll(v, ",", "."))
	if _, err := strconv.ParseFloat(v, 64); err != nil {
		return ""
	}
	return v
}

// categoryOf is where a product goes: its type (the shop's own grouping),
// else Shopify's standard category path.
func categoryOf(p Product) []string {
	if strings.TrimSpace(p.Type) != "" {
		return []string{strings.TrimSpace(p.Type)}
	}
	return p.Category
}

// CategoryOf is categoryOf for the importer.
func CategoryOf(p Product) []string { return categoryOf(p) }

func parseCategory(v string) []string {
	out := []string{}
	for _, part := range strings.Split(v, ">") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// isDefaultOnly is Shopify's placeholder option of products without options.
func isDefaultOnly(names []string, variants []Variant) bool {
	if len(names) == 0 {
		return true
	}
	if len(names) == 1 && strings.EqualFold(names[0], "Title") && len(variants) <= 1 {
		return len(variants) == 0 || len(variants[0].Options) == 0 || strings.EqualFold(variants[0].Options[0], "Default Title")
	}
	return false
}

func parseProducts(h header, rows [][]string) ([]Product, []string) {
	order := []string{}
	byHandle := map[string]*Product{}
	images := map[string]map[string]bool{}
	warnings := []string{}
	noHandle := 0
	for _, row := range rows {
		handle := h.get(row, "handle")
		if handle == "" {
			noHandle++
			continue
		}
		p := byHandle[handle]
		if p == nil {
			p = &Product{Handle: handle}
			byHandle[handle] = p
			images[handle] = map[string]bool{}
			order = append(order, handle)
		}
		if title := h.get(row, "title"); title != "" && p.Title == "" {
			p.Title = title
			p.BodyHTML = h.get(row, "body (html)", "body html")
			p.Vendor = h.get(row, "vendor")
			p.Type = h.get(row, "type", "product type")
			p.Category = parseCategory(h.get(row, "product category", "standard product type"))
			p.Tags = splitList(h.get(row, "tags"))
			p.SEOTitle = h.get(row, "seo title")
			p.SEODescription = h.get(row, "seo description")
			switch st := strings.ToLower(h.get(row, "status")); st {
			case "active", "draft", "archived":
				p.Status = st
			default:
				p.Status = map[bool]string{true: "active", false: "draft"}[truthy(h.get(row, "published"))]
			}
			for i := 1; i <= 3; i++ {
				if n := h.get(row, fmt.Sprintf("option%d name", i)); n != "" {
					p.Options = append(p.Options, n)
				}
			}
		}
		if src := h.get(row, "image src"); src != "" && !images[handle][src] {
			images[handle][src] = true
			p.Images = append(p.Images, ImageRef{Src: src, Alt: h.get(row, "image alt text")})
		}
		opt1 := h.get(row, "option1 value")
		if opt1 == "" && h.get(row, "variant price") == "" && h.get(row, "variant sku") == "" {
			continue // an image-only row
		}
		v := Variant{
			SKU:       h.get(row, "variant sku"),
			Price:     number(h.get(row, "variant price")),
			CompareAt: number(h.get(row, "variant compare at price")),
			Barcode:   h.get(row, "variant barcode"),
			Tracked:   strings.EqualFold(h.get(row, "variant inventory tracker"), "shopify"),
			Continue:  strings.EqualFold(h.get(row, "variant inventory policy"), "continue"),
			Taxable:   h.get(row, "variant taxable") == "" || truthy(h.get(row, "variant taxable")),
			Shipping:  h.get(row, "variant requires shipping") == "" || truthy(h.get(row, "variant requires shipping")),
			Image:     h.get(row, "variant image"),
		}
		if g, err := strconv.ParseFloat(number(h.get(row, "variant grams")), 64); err == nil {
			v.Grams = g
		}
		if q, err := strconv.ParseInt(strings.TrimSpace(h.get(row, "variant inventory qty")), 10, 64); err == nil {
			v.Qty = &q
		}
		for i := 1; i <= 3; i++ {
			if val := h.get(row, fmt.Sprintf("option%d value", i)); val != "" {
				v.Options = append(v.Options, val)
			}
		}
		p.Variants = append(p.Variants, v)
		if v.Image != "" && !images[handle][v.Image] {
			images[handle][v.Image] = true
			p.Images = append(p.Images, ImageRef{Src: v.Image})
		}
	}
	out := make([]Product, 0, len(order))
	for _, handle := range order {
		p := *byHandle[handle]
		if p.Title == "" {
			p.Title = handle
			warnings = append(warnings, fmt.Sprintf("%s: no title, the handle is used", handle))
		}
		if isDefaultOnly(p.Options, p.Variants) {
			p.Options = nil
			for i := range p.Variants {
				p.Variants[i].Options = nil
			}
		}
		out = append(out, p)
	}
	if noHandle > 0 {
		warnings = append(warnings, fmt.Sprintf("%d line(s) without a handle skipped", noHandle))
	}
	return out, warnings
}

func parseCustomers(h header, rows [][]string) ([]Customer, []string) {
	out := []Customer{}
	seen := map[string]bool{}
	noEmail, dup := 0, 0
	for _, row := range rows {
		c := Customer{
			Email:     strings.ToLower(h.get(row, "email")),
			FirstName: h.get(row, "first name"),
			LastName:  h.get(row, "last name"),
			Company:   h.get(row, "default address company", "company"),
			Address1:  h.get(row, "default address address1", "address1"),
			Address2:  h.get(row, "default address address2", "address2"),
			City:      h.get(row, "default address city", "city"),
			Province:  h.get(row, "default address province code", "province code", "province"),
			Country:   strings.ToUpper(h.get(row, "default address country code", "country code", "country")),
			Zip:       h.get(row, "default address zip", "zip"),
			Phone:     strings.TrimPrefix(h.get(row, "phone", "default address phone"), "'"),
			Note:      h.get(row, "note"),
			Tags:      splitList(h.get(row, "tags")),
			Password:  h.get(row, "password"),
		}
		if c.Email == "" {
			noEmail++
			continue
		}
		if seen[c.Email] {
			dup++
			continue
		}
		seen[c.Email] = true
		out = append(out, c)
	}
	warnings := []string{}
	if noEmail > 0 {
		warnings = append(warnings, fmt.Sprintf("%d customer(s) without an email address skipped (an account needs one)", noEmail))
	}
	if dup > 0 {
		warnings = append(warnings, fmt.Sprintf("%d duplicate email address(es) skipped", dup))
	}
	return out, warnings
}

func parseInventory(h header, rows [][]string) []StockLevel {
	type key struct{ sku, handle, opts string }
	order := []key{}
	levels := map[key]*StockLevel{}
	for _, row := range rows {
		qtyText := h.get(row, "available", "on hand (current)", "on hand")
		q, err := strconv.ParseInt(strings.TrimSpace(qtyText), 10, 64)
		if err != nil {
			continue // "not stocked" at this location
		}
		l := StockLevel{SKU: h.get(row, "sku", "variant sku"), Handle: h.get(row, "handle")}
		for i := 1; i <= 3; i++ {
			if v := h.get(row, fmt.Sprintf("option%d value", i)); v != "" && !strings.EqualFold(v, "Default Title") {
				l.Options = append(l.Options, v)
			}
		}
		if l.SKU == "" && l.Handle == "" {
			continue
		}
		k := key{l.SKU, l.Handle, strings.Join(l.Options, "\x00")}
		if cur, ok := levels[k]; ok {
			cur.Qty += q
			continue
		}
		l.Qty = q
		levels[k] = &l
		order = append(order, k)
	}
	out := make([]StockLevel, 0, len(order))
	for _, k := range order {
		out = append(out, *levels[k])
	}
	return out
}

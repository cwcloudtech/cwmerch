package shopify

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"cwmerch-api/internal/woo"
)

// Re-imports never duplicate: a product already in the shop is found (by
// handle, by the SKU of any of its variants, else by an identical
// fingerprint: same title, description, options and prices) and, when
// everything the import would write is already identical, left untouched.

func normText(s string) string { return strings.Join(strings.Fields(strings.ToLower(s)), " ") }

// normNum makes "20.00", "20" and 20 the same.
func normNum(v string) string {
	f, err := strconv.ParseFloat(strings.TrimSpace(strings.ReplaceAll(v, ",", ".")), 64)
	if err != nil || strings.TrimSpace(v) == "" {
		return ""
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

func numPtr(f *float64) string {
	if f == nil {
		return ""
	}
	return strconv.FormatFloat(*f, 'f', -1, 64)
}

func sortedJoin(items []string) string {
	sort.Strings(items)
	return strings.Join(items, "\n")
}

// coreOfShopify is the fingerprint of an incoming product: title,
// description, and each variant's options and prices.
func coreOfShopify(p Product) string {
	items := []string{}
	for _, v := range p.Variants {
		reg, sale := prices(v)
		items = append(items, normText(strings.Join(v.Options, "/"))+"="+normNum(reg)+"/"+normNum(sale))
	}
	return normText(p.Title) + "\n" + normText(p.BodyHTML) + "\n" + sortedJoin(items)
}

// coreOfWoo is the same fingerprint of a product of the shop.
func coreOfWoo(p woo.Product, vars []woo.Variation, options []string) string {
	items := []string{}
	if len(options) == 0 {
		items = append(items, "="+numPtr(p.RegularPrice)+"/"+numPtr(p.SalePrice))
	}
	for _, v := range vars {
		items = append(items, normText(strings.Join(variationOptions(v, options), "/"))+"="+numPtr(v.RegularPrice)+"/"+numPtr(v.SalePrice))
	}
	return normText(p.Name) + "\n" + normText(p.Description) + "\n" + sortedJoin(items)
}

// variationOptions are a variation's option values in the product's order.
func variationOptions(v woo.Variation, options []string) []string {
	vals := make([]string, len(options))
	for i, name := range options {
		for _, a := range v.Attributes {
			if a.Slug == woo.Slugify(name) || strings.EqualFold(a.Name, name) {
				vals[i] = a.Option
			}
		}
	}
	return vals
}

// findExisting is the shop's product an incoming one already is (0: none).
func (s *Service) findExisting(ctx context.Context, p Product) (uint64, error) {
	if p.SourceID != "" {
		// a marked source (PrestaShop) only finds what it imported itself:
		// on a shop already filled (by hand, Shopify, another PrestaShop), a
		// product with the same slug or SKU is never taken over - a new one
		// is made (its slug gets a suffix, a SKU already used is left out)
		return s.Woo.ProductIDByImportSource(ctx, p.SourceID)
	}
	id, err := s.findSame(ctx, p)
	if err != nil || id == 0 {
		return id, err
	}
	if s.Woo.ProductImportedFromSource(ctx, id) {
		// a PrestaShop import's product: never taken over by Shopify's
		return 0, nil
	}
	return id, nil
}

// findSame finds the product by its slug, a variant's SKU, else its title and
// content.
func (s *Service) findSame(ctx context.Context, p Product) (uint64, error) {
	id, err := s.Woo.ProductIDBySlug(ctx, p.Handle)
	if err != nil || id != 0 {
		return id, err
	}
	// imported before under another slug: by the SKU of any variant
	for _, v := range p.Variants {
		if t, found, err := s.Woo.PostBySKU(ctx, v.SKU); err == nil && found {
			if t.ParentID != 0 {
				return t.ParentID, nil
			}
			return t.ID, nil
		}
	}
	// no handle nor SKU in common: a product with the same title, description,
	// options and prices is the same product
	ids, err := s.Woo.ProductIDsByTitle(ctx, p.Title)
	if err != nil {
		return 0, err
	}
	want := coreOfShopify(p)
	for _, cand := range ids {
		wp, err := s.Woo.Product(ctx, cand)
		if err != nil {
			continue
		}
		var vars []woo.Variation
		if wp.Type == "variable" {
			vars, _ = s.Woo.Variations(ctx, cand)
		}
		if coreOfWoo(wp, vars, p.Options) == want {
			return cand, nil
		}
	}
	return 0, nil
}

// itemOf is what the import writes for one variant (or the simple
// product), as text: equal texts = nothing to write.
func itemOf(opts []string, sku, reg, sale string, manage bool, qty *int64, backorders, weight, tax string, virtual bool, image string) string {
	stock := "untracked"
	if manage {
		q := ""
		if qty != nil {
			q = strconv.FormatInt(*qty, 10)
		}
		stock = "tracked:" + q + ":" + backorders
	}
	return fmt.Sprintf("%s|sku=%s|%s/%s|%s|w=%s|%s|virtual=%t|img=%s", normText(strings.Join(opts, "/")), sku, normNum(reg), normNum(sale),
		stock, normNum(weight), tax, virtual, image)
}

// identical tells whether everything the import would write for p is
// already what product id holds (then nothing is written).
func (s *Service) identical(ctx context.Context, id uint64, p Product, cats map[string]uint64, opts Options) bool {
	wp, err := s.Woo.Product(ctx, id)
	if err != nil {
		return false
	}
	variable := len(p.Options) > 0 && len(p.Variants) > 0
	status := "publish"
	if p.Status != "" && p.Status != "active" {
		status = "draft"
	}
	if p.ShortHTML != "" && normText(wp.ShortDescription) != normText(p.ShortHTML) {
		return false
	}
	if normText(wp.Name) != normText(p.Title) || wp.Status != status || normText(wp.Description) != normText(p.BodyHTML) ||
		wp.Type != map[bool]string{true: "variable", false: "simple"}[variable] {
		return false
	}
	// tags
	have, want := []string{}, []string{}
	for _, t := range wp.Tags {
		have = append(have, normText(t.Name))
	}
	for _, t := range p.Tags {
		want = append(want, normText(t))
	}
	if sortedJoin(have) != sortedJoin(want) {
		return false
	}
	// categories (the ones the import would set)
	if opts.Categories {
		if refs := s.categoryIDs(ctx, p, cats); len(refs) > 0 {
			have, want = []string{}, []string{}
			for _, c := range wp.Categories {
				have = append(have, strconv.FormatUint(c.ID, 10))
			}
			for _, c := range refs {
				want = append(want, strconv.FormatUint(c.ID, 10))
			}
			if sortedJoin(have) != sortedJoin(want) {
				return false
			}
		}
	}
	// images: their database copies, in order (an image never copied isn't there)
	copies := map[string]string{}
	if opts.Images {
		srcs := []string{}
		for _, im := range p.Images {
			srcs = append(srcs, im.Src)
		}
		for _, v := range p.Variants {
			if v.Image != "" {
				srcs = append(srcs, v.Image)
			}
		}
		copies = s.Woo.DBCopies(ctx, srcs)
		if len(wp.Images) != len(p.Images) {
			return false
		}
		for i, im := range p.Images {
			if c, ok := copies[im.Src]; !ok || c != wp.Images[i].Src {
				return false
			}
		}
	}
	// attributes: the brand and the options with their values
	have, want = []string{}, []string{}
	for _, a := range wp.Attributes {
		have = append(have, normText(a.Name)+"="+normText(strings.Join(a.Options, "|"))+fmt.Sprintf(":%t", a.Variation))
	}
	if p.Vendor != "" {
		want = append(want, normText("Brand")+"="+normText(p.Vendor)+":false")
	}
	for _, f := range p.Features {
		want = append(want, normText(f.Name)+"="+normText(strings.Join(f.Values, "|"))+":false")
	}
	if variable {
		for i, name := range p.Options {
			values, seen := []string{}, map[string]bool{}
			for _, v := range p.Variants {
				if i < len(v.Options) && v.Options[i] != "" && !seen[v.Options[i]] {
					seen[v.Options[i]] = true
					values = append(values, v.Options[i])
				}
			}
			want = append(want, normText(name)+"="+normText(strings.Join(values, "|"))+":true")
		}
	}
	if sortedJoin(have) != sortedJoin(want) {
		return false
	}
	// the variants (or the simple product's price, stock, weight...)
	unit := s.Woo.OptionOr(ctx, "woocommerce_weight_unit", "kg")
	want = []string{}
	skuSeen := map[string]bool{}
	for _, v := range p.Variants {
		reg, sale := prices(v)
		// the SKU the import writes: none when another product has it, or
		// for a second variant with the same one
		sku := ""
		if variable {
			sku = s.skuKept(ctx, v.SKU, 0, id)
		} else {
			sku = s.skuKept(ctx, v.SKU, id, 0)
		}
		if sku != "" && skuSeen[sku] {
			sku = ""
		}
		skuSeen[sku] = sku != ""
		backorders := map[bool]string{true: "notify", false: "no"}[v.Continue]
		img := ""
		if opts.Images && variable {
			img = copies[v.Image]
		}
		want = append(want, itemOf(v.Options, sku, reg, sale, v.Tracked, v.Qty, backorders, weightIn(unit, v.Grams),
			map[bool]string{true: "taxable", false: "none"}[v.Taxable], !v.Shipping, img))
		if !variable {
			break
		}
	}
	have = []string{}
	if variable {
		vars, err := s.Woo.Variations(ctx, id)
		if err != nil {
			return false
		}
		for _, v := range vars {
			img := ""
			if opts.Images && v.Image != nil {
				img = v.Image.Src
			}
			have = append(have, itemOf(variationOptions(v, p.Options), v.SKU, numPtr(v.RegularPrice), numPtr(v.SalePrice), v.ManageStock,
				v.StockQuantity, v.Backorders, v.Weight, v.TaxStatus, v.Virtual, img))
		}
	} else if len(p.Variants) > 0 {
		have = append(have, itemOf(nil, wp.SKU, numPtr(wp.RegularPrice), numPtr(wp.SalePrice), wp.ManageStock, wp.StockQuantity,
			wp.Backorders, wp.Weight, wp.TaxStatus, wp.Virtual, ""))
	}
	if sortedJoin(have) != sortedJoin(want) {
		return false
	}
	// SEO (only written when Shopify has some)
	if p.SEOTitle != "" || p.SEODescription != "" {
		meta, err := s.Woo.ProductSEO(ctx, id)
		if err != nil || (p.SEOTitle != "" && meta.Title != p.SEOTitle) || (p.SEODescription != "" && meta.Description != p.SEODescription) {
			return false
		}
	}
	return true
}

// Dedupe merges what several files hold twice (the same export uploaded
// twice, overlapping exports): products by handle (their variants and
// images merged), customers by email, stock levels by variant (the last
// file wins). It answers how many duplicates were merged.
func (d *Data) Dedupe() (products, customers, stock, orders int) {
	byHandle := map[string]int{}
	merged := []Product{}
	for _, p := range d.Products {
		i, seen := byHandle[p.Handle]
		if !seen {
			byHandle[p.Handle] = len(merged)
			merged = append(merged, p)
			continue
		}
		products++
		cur := &merged[i]
		have := map[string]bool{}
		for _, v := range cur.Variants {
			have[optionKey(v.Options)+"|"+v.SKU] = true
		}
		for _, v := range p.Variants {
			if !have[optionKey(v.Options)+"|"+v.SKU] {
				cur.Variants = append(cur.Variants, v)
			}
		}
		imgs := map[string]bool{}
		for _, im := range cur.Images {
			imgs[im.Src] = true
		}
		for _, im := range p.Images {
			if !imgs[im.Src] {
				cur.Images = append(cur.Images, im)
			}
		}
		models := map[string]bool{}
		for _, m := range cur.Models {
			models[m.Src] = true
		}
		for _, m := range p.Models {
			if !models[m.Src] {
				cur.Models = append(cur.Models, m)
			}
		}
	}
	d.Products = merged
	byEmail := map[string]bool{}
	cs := []Customer{}
	for _, c := range d.Customers {
		if byEmail[c.Email] {
			customers++
			continue
		}
		byEmail[c.Email] = true
		cs = append(cs, c)
	}
	d.Customers = cs
	byKey := map[string]int{}
	ls := []StockLevel{}
	for _, l := range d.Stock {
		k := l.SKU + "\x00" + l.Handle + "\x00" + optionKey(l.Options)
		if i, ok := byKey[k]; ok {
			stock++
			ls[i] = l
			continue
		}
		byKey[k] = len(ls)
		ls = append(ls, l)
	}
	d.Stock = ls
	// an order in two exports: the last file's
	bySource := map[string]int{}
	os := []Order{}
	for _, o := range d.Orders {
		if i, ok := bySource[o.SourceID]; ok {
			orders++
			os[i] = o
			continue
		}
		bySource[o.SourceID] = len(os)
		os = append(os, o)
	}
	d.Orders = os
	return products, customers, stock, orders
}

package woo

import (
	"context"
	"database/sql"
	"sort"
	"strings"

	"cwmerch-api/internal/php"
)

// Permalinks are WooCommerce's URL bases (option woocommerce_permalinks, set
// in WordPress → Settings → Permalinks), so product, category and tag pages
// have the same addresses on cwmerch as on WordPress.
type Permalinks struct {
	// ProductBase is the product URL base, without slashes: "product",
	// "produit", "shop" or "shop/%product_cat%".
	ProductBase string `json:"productBase"`
	// CategoryBase / TagBase / AttributeBase: "product-category", "categorie-produit"...
	CategoryBase  string `json:"categoryBase"`
	TagBase       string `json:"tagBase"`
	AttributeBase string `json:"attributeBase"`
	// ShopBase is the shop page's slug ("shop", "boutique").
	ShopBase string `json:"shopBase"`
	// ProductCategoryInPath: the product base holds %product_cat%.
	ProductCategoryInPath bool `json:"productCategoryInPath"`
}

// defaultBases are WooCommerce's slugs as its installer writes them in each
// language (_x('product', 'slug', 'woocommerce')...). Only French has its
// own: every other language, Arabic included, keeps the English addresses.
var defaultBases = map[string][3]string{
	"en": {"product", "product-category", "product-tag"},
	"fr": {"produit", "categorie-produit", "etiquette-produit"},
}

// defaultShopBases are the shop page's slugs in the same languages.
var defaultShopBases = []string{"shop", "boutique"}

// basesLang is the language of the default bases for WordPress' WPLANG.
func basesLang(wplang string) string {
	if strings.HasPrefix(strings.ToLower(wplang), "fr") {
		return "fr"
	}
	return "en"
}

func trimSlashes(s string) string { return strings.Trim(strings.TrimSpace(s), "/") }

// Permalinks reads the bases (WooCommerce's localized defaults when unset).
func (s *Store) Permalinks(ctx context.Context) Permalinks {
	lang := basesLang(s.Option(ctx, "WPLANG"))
	def := defaultBases[lang]
	arr := s.OptionArray(ctx, "woocommerce_permalinks")
	p := Permalinks{ProductBase: trimSlashes(arr.String("product_base")), CategoryBase: trimSlashes(arr.String("category_base")),
		TagBase: trimSlashes(arr.String("tag_base")), AttributeBase: trimSlashes(arr.String("attribute_base"))}
	if p.ProductBase == "" {
		p.ProductBase = def[0]
	}
	if p.CategoryBase == "" {
		p.CategoryBase = def[1]
	}
	if p.TagBase == "" {
		p.TagBase = def[2]
	}
	p.ProductCategoryInPath = strings.Contains(p.ProductBase, "%product_cat%")
	p.ShopBase = "shop"
	if lang == "fr" {
		p.ShopBase = "boutique"
	}
	if id := ParseID(s.Option(ctx, "woocommerce_shop_page_id")); id != 0 {
		var slug sql.NullString
		if s.DB.QueryRowContext(ctx, `SELECT post_name FROM `+s.T("posts")+` WHERE ID = ? AND post_type = 'page'`, id).Scan(&slug) == nil && slug.String != "" {
			p.ShopBase = slug.String
		}
	}
	return p
}

// PermalinksInput edits the bases.
type PermalinksInput struct {
	ProductBase   string `json:"productBase"`
	CategoryBase  string `json:"categoryBase"`
	TagBase       string `json:"tagBase"`
	AttributeBase string `json:"attributeBase"`
}

// SavePermalinks writes woocommerce_permalinks the way WooCommerce does and
// drops WordPress' cached rewrite rules so WordPress serves the new URLs too.
func (s *Store) SavePermalinks(ctx context.Context, in PermalinksInput) (Permalinks, error) {
	clean := func(v string) string {
		parts := []string{}
		for _, seg := range strings.Split(trimSlashes(v), "/") {
			if seg == "%product_cat%" {
				parts = append(parts, seg)
			} else if sl := Slugify(seg); sl != "" {
				parts = append(parts, sl)
			}
		}
		return strings.Join(parts, "/")
	}
	pb, cb, tb, ab := clean(in.ProductBase), clean(in.CategoryBase), clean(in.TagBase), clean(in.AttributeBase)
	if pb == "" || cb == "" || tb == "" {
		return Permalinks{}, refuse(400, "errors.invalidPermalinks", "Product, category and tag bases are required")
	}
	if pb == cb || pb == tb || cb == tb {
		return Permalinks{}, refuse(400, "errors.invalidPermalinks", "Product, category and tag bases must differ")
	}
	arr := s.OptionArray(ctx, "woocommerce_permalinks")
	arr.Set("product_base", "/"+pb).Set("category_base", cb).Set("tag_base", tb).Set("attribute_base", ab)
	if !arr.Has("use_verbose_page_rules") {
		arr.Set("use_verbose_page_rules", false)
	}
	if err := s.SetOption(ctx, "woocommerce_permalinks", php.Marshal(arr)); err != nil {
		return Permalinks{}, err
	}
	_ = s.DeleteOption(ctx, "rewrite_rules") // WordPress rebuilds them on its next request
	s.ForgetOptions()
	return s.Permalinks(ctx), nil
}

// termPaths answers each term's hierarchical slug path ("parent/child").
func (s *Store) termPaths(ctx context.Context, taxonomy string) (map[uint64]string, map[uint64]uint64, error) {
	terms, err := s.Terms(ctx, taxonomy)
	if err != nil {
		return nil, nil, err
	}
	byID := map[uint64]Term{}
	for _, t := range terms {
		byID[t.ID] = t
	}
	paths := map[uint64]string{}
	parents := map[uint64]uint64{}
	for _, t := range terms {
		segs := []string{t.Slug}
		seen := map[uint64]bool{t.ID: true}
		for p := t.Parent; p != 0 && !seen[p]; {
			pt, ok := byID[p]
			if !ok {
				break
			}
			seen[p] = true
			segs = append([]string{pt.Slug}, segs...)
			p = pt.Parent
		}
		paths[t.ID] = strings.Join(segs, "/")
		parents[t.ID] = t.Parent
	}
	return paths, parents, nil
}

// CategoryPath is a category page's path ("/product-category/clothing/hoodies").
func (pl Permalinks) CategoryPath(termPath string) string {
	return "/" + pl.CategoryBase + "/" + termPath
}

// TagPath is a tag page's path.
func (pl Permalinks) TagPath(slug string) string { return "/" + pl.TagBase + "/" + slug }

// ShopPath is the shop page's path.
func (pl Permalinks) ShopPath() string { return "/" + pl.ShopBase }

// productPath builds a product's path like wc_product_post_type_link: the
// %product_cat% placeholder becomes the full path of the product's category
// with the lowest id (WooCommerce's choice), "uncategorized" when none.
func (pl Permalinks) productPath(slug string, cats []TermRef, catPaths map[uint64]string) string {
	base := pl.ProductBase
	if pl.ProductCategoryInPath {
		catPath := "uncategorized"
		if len(cats) > 0 {
			sorted := append([]TermRef{}, cats...)
			sort.Slice(sorted, func(i, j int) bool { return sorted[i].ID < sorted[j].ID })
			if p, ok := catPaths[sorted[0].ID]; ok {
				catPath = p
			} else {
				catPath = sorted[0].Slug
			}
		}
		base = strings.ReplaceAll(base, "%product_cat%", catPath)
	}
	return "/" + base + "/" + slug
}

// RouteKind tells what a storefront path is: "home", "shop", "product",
// "category", "tag" or "" (anything else), with the slug or term path.
func (pl Permalinks) RouteKind(path string) (kind, ref string) {
	p := trimSlashes(path)
	if p == "" {
		return "home", ""
	}
	if p == trimSlashes(pl.ShopBase) {
		return "shop", ""
	}
	if rest, ok := strings.CutPrefix(p, pl.CategoryBase+"/"); ok && rest != "" {
		return "category", rest
	}
	if rest, ok := strings.CutPrefix(p, pl.TagBase+"/"); ok && rest != "" {
		return "tag", rest
	}
	prefix := pl.ProductBase
	if pl.ProductCategoryInPath {
		prefix = trimSlashes(strings.SplitN(pl.ProductBase, "%product_cat%", 2)[0])
	}
	if prefix == "" || strings.HasPrefix(p, prefix+"/") {
		segs := strings.Split(p, "/")
		if len(segs) >= 2 || prefix == "" {
			return "product", segs[len(segs)-1]
		}
	}
	return "", ""
}

// productPrefix is the product base's literal part (before %product_cat%).
func (pl Permalinks) productPrefix() string {
	return trimSlashes(strings.SplitN(pl.ProductBase, "%product_cat%", 2)[0])
}

// OtherLanguageRoute tells what a path is with WooCommerce's default bases of
// another language than the shop's: "/product/…" on a shop at "/produit/…",
// "/categorie-produit/…" on one at "/product-category/…". Kinds as
// RouteKind's; "" for the shop's own bases and anything else.
func (pl Permalinks) OtherLanguageRoute(path string) (kind, ref string) {
	p := trimSlashes(path)
	for _, b := range defaultShopBases {
		if p == b && b != trimSlashes(pl.ShopBase) {
			return "shop", ""
		}
	}
	base, ref, ok := strings.Cut(p, "/")
	if !ok || ref == "" || base == pl.CategoryBase || base == pl.TagBase || base == pl.productPrefix() {
		return "", ""
	}
	for _, bases := range defaultBases {
		switch base {
		case bases[0]:
			return "product", ref[strings.LastIndex(ref, "/")+1:]
		case bases[1]:
			return "category", ref
		case bases[2]:
			return "tag", ref
		}
	}
	return "", ""
}

// ShopifyRoute tells what a path is on Shopify, for a shop that moved from it:
// "/products/x", "/collections/x" (with or without a tag filter),
// "/collections/x/products/y", "/collections", "/collections/all" and
// "/pages/x" ("page"). The other kinds as RouteKind's; "" for the shop's own
// bases and anything else.
func (pl Permalinks) ShopifyRoute(path string) (kind, ref string) {
	segs := strings.Split(trimSlashes(path), "/")
	if base := segs[0]; base == pl.CategoryBase || base == pl.TagBase || base == pl.productPrefix() {
		return "", ""
	}
	switch {
	case segs[0] == "products" && len(segs) == 1:
		return "shop", ""
	case segs[0] == "products":
		return "product", segs[1]
	case segs[0] == "pages" && len(segs) == 2:
		return "page", segs[1]
	case segs[0] != "collections":
		return "", ""
	case len(segs) >= 4 && segs[2] == "products":
		return "product", segs[3]
	case len(segs) == 1 || segs[1] == "all":
		return "shop", ""
	}
	return "category", segs[1]
}

// pageBySlug is the address of the published page with this slug, a top one
// first, else a sub-page or the page that slug belonged to; "" when none.
func (s *Store) pageBySlug(ctx context.Context, slug string) string {
	if slug == "contact" {
		return "/contact"
	}
	if _, err := s.PublicPage(ctx, slug); err == nil {
		return "/" + slug
	}
	set, slug := s.ContentSettings(ctx), wpSlug(slug)
	list, err := s.contentsWhere(ctx, "p.post_status = 'publish' AND p.post_type = 'page' AND p.post_name = ?", "ORDER BY p.post_parent, p.ID", slug)
	if err != nil {
		return ""
	}
	for _, c := range list {
		if c.Public() && set.serves(c.Type) {
			return c.Path
		}
	}
	if c, err := s.movedContent(ctx, slug, set); err == nil && c.Type == TypePage {
		return c.Path
	}
	return ""
}

// MovedPath is the shop's own address of the product, category, tag, page or
// shop page a path names with another language's bases or with Shopify's ("" when
// it names none): where to redirect it. A page or a post really at that path
// wins.
func (s *Store) MovedPath(ctx context.Context, path string) string {
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path = path[:i]
	}
	pl := s.Permalinks(ctx)
	kind, ref := pl.OtherLanguageRoute(path)
	if kind == "" {
		kind, ref = pl.ShopifyRoute(path)
	}
	if kind == "" {
		return ""
	}
	if own, _ := pl.RouteKind(path); own != "" && own != "product" {
		return ""
	}
	if c, err := s.ResolveContent(ctx, path); err == nil && trimSlashes(c.Path) == trimSlashes(path) {
		return ""
	}
	to := ""
	if kind == "shop" {
		to = pl.ShopPath()
	}
	refs := []string{ref}
	if sl := Slugify(ref[strings.LastIndex(ref, "/")+1:]); sl != "" && sl != ref {
		refs = append(refs, sl) // as an import writes an accented address
	}
	for _, ref := range refs {
		switch {
		case to != "":
		case kind == "product":
			if p, err := s.PublicProduct(ctx, ref); err == nil {
				to = p.Path
			}
		case kind == "page":
			to = s.pageBySlug(ctx, ref)
		default:
			tax := TaxCategory
			if kind == "tag" {
				tax = TaxTag
			}
			if t, err := s.TermBySlug(ctx, tax, ref); err == nil {
				to = t.Path
			}
		}
	}
	if trimSlashes(to) == trimSlashes(path) {
		return ""
	}
	return to
}

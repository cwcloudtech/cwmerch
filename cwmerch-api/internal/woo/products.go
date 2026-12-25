package woo

import (
	"context"
	"database/sql"
	"errors"
	"html"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"cwmerch-api/internal/db"
	"cwmerch-api/internal/php"
)

// ProductAttribute is an attribute on a product: global (id > 0, slug pa_x,
// options are term names) or custom (id 0, options are free values).
type ProductAttribute struct {
	ID        uint64   `json:"id"`
	Name      string   `json:"name"`
	Slug      string   `json:"slug"`
	Position  int      `json:"position"`
	Visible   bool     `json:"visible"`
	Variation bool     `json:"variation"`
	Options   []string `json:"options"`
	// Swatches are the shades (one or two #rrggbb) of the options that have
	// some in the shop's palette (SaveSwatches). Read only.
	Swatches map[string][]string `json:"swatches,omitempty"`
}

// AttributeValue is one attribute choice (variation attributes, defaults).
// An empty Option on a variation means "any".
type AttributeValue struct {
	Slug   string `json:"slug"`
	Name   string `json:"name,omitempty"`
	Option string `json:"option"`
}

// Download is a downloadable file of a product.
type Download struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	File string `json:"file"`
}

// Variation is a variable product's variation.
type Variation struct {
	ID          uint64  `json:"id"`
	ParentID    uint64  `json:"parentId"`
	SKU         string  `json:"sku"`
	Description string  `json:"description"`
	Price       float64 `json:"price"`
	// NoPrice: no price entered (WooCommerce's empty price, not 0): ordered
	// on request, the price agreed on the phone.
	NoPrice        bool             `json:"noPrice,omitempty"`
	RegularPrice   *float64         `json:"regularPrice"`
	SalePrice      *float64         `json:"salePrice"`
	OnSale         bool             `json:"onSale"`
	DateOnSaleFrom *time.Time       `json:"dateOnSaleFrom"`
	DateOnSaleTo   *time.Time       `json:"dateOnSaleTo"`
	Status         string           `json:"status"`
	Virtual        bool             `json:"virtual"`
	Downloadable   bool             `json:"downloadable"`
	Downloads      []Download       `json:"downloads"`
	DownloadLimit  int64            `json:"downloadLimit"`
	DownloadExpiry int64            `json:"downloadExpiry"`
	ManageStock    bool             `json:"manageStock"`
	StockQuantity  *int64           `json:"stockQuantity"`
	LowStockAmount *int64           `json:"lowStockAmount"` // nil = the product's
	StockStatus    string           `json:"stockStatus"`
	Backorders     string           `json:"backorders"`
	Weight         string           `json:"weight"`
	Length         string           `json:"length"`
	Width          string           `json:"width"`
	Height         string           `json:"height"`
	ShippingClass  string           `json:"shippingClass"`
	TaxStatus      string           `json:"taxStatus"`
	TaxClass       string           `json:"taxClass"`
	Image          *Image           `json:"image"`
	Attributes     []AttributeValue `json:"attributes"`
	MenuOrder      int              `json:"menuOrder"`
	// manageStockParent: "parent" in _manage_stock means the parent's stock is used.
	stockFromParent bool
}

// Product is a WooCommerce product.
type Product struct {
	ID        uint64 `json:"id"`
	Name      string `json:"name"`
	Slug      string `json:"slug"`
	Permalink string `json:"permalink"`
	// Path is the product page's path, following WooCommerce's permalinks.
	Path              string  `json:"path"`
	Type              string  `json:"type"`
	Status            string  `json:"status"`
	Featured          bool    `json:"featured"`
	CatalogVisibility string  `json:"catalogVisibility"`
	Description       string  `json:"description"`
	ShortDescription  string  `json:"shortDescription"`
	SKU               string  `json:"sku"`
	Price             float64 `json:"price"`
	// NoPrice: no price entered (every variation's, for a variable product):
	// the storefront shows none and the order is taken by phone.
	NoPrice           bool               `json:"noPrice,omitempty"`
	RegularPrice      *float64           `json:"regularPrice"`
	SalePrice         *float64           `json:"salePrice"`
	DateOnSaleFrom    *time.Time         `json:"dateOnSaleFrom"`
	DateOnSaleTo      *time.Time         `json:"dateOnSaleTo"`
	OnSale            bool               `json:"onSale"`
	PriceMin          float64            `json:"priceMin"`
	PriceMax          float64            `json:"priceMax"`
	TaxStatus         string             `json:"taxStatus"`
	TaxClass          string             `json:"taxClass"`
	ManageStock       bool               `json:"manageStock"`
	StockQuantity     *int64             `json:"stockQuantity"`
	StockStatus       string             `json:"stockStatus"`
	Backorders        string             `json:"backorders"`
	LowStockAmount    *int64             `json:"lowStockAmount"`
	SoldIndividually  bool               `json:"soldIndividually"`
	Weight            string             `json:"weight"`
	Length            string             `json:"length"`
	Width             string             `json:"width"`
	Height            string             `json:"height"`
	ShippingClass     string             `json:"shippingClass"`
	ShippingClassID   uint64             `json:"shippingClassId"`
	Virtual           bool               `json:"virtual"`
	Downloadable      bool               `json:"downloadable"`
	Downloads         []Download         `json:"downloads"`
	DownloadLimit     int64              `json:"downloadLimit"`
	DownloadExpiry    int64              `json:"downloadExpiry"`
	ExternalURL       string             `json:"externalUrl"`
	ButtonText        string             `json:"buttonText"`
	PurchaseNote      string             `json:"purchaseNote"`
	MenuOrder         int                `json:"menuOrder"`
	ReviewsAllowed    bool               `json:"reviewsAllowed"`
	AverageRating     float64            `json:"averageRating"`
	RatingCount       int64              `json:"ratingCount"`
	TotalSales        int64              `json:"totalSales"`
	Categories        []TermRef          `json:"categories"`
	Tags              []TermRef          `json:"tags"`
	Images            []Image            `json:"images"`
	Attributes        []ProductAttribute `json:"attributes"`
	DefaultAttributes []AttributeValue   `json:"defaultAttributes"`
	Variations        []Variation        `json:"variations,omitempty"`
	VariationIDs      []uint64           `json:"variationIds"`
	UpsellIDs         []uint64           `json:"upsellIds"`
	CrossSellIDs      []uint64           `json:"crossSellIds"`
	GroupedProducts   []uint64           `json:"groupedProducts"`
	Related           []uint64           `json:"related,omitempty"`
	// The "Similar products" choices (since 1.4.156): RelatedCategoryID is
	// the collection they come from (0 = the product's most precise
	// category), RelatedIDs products picked by hand, RelatedMode "first"
	// (they come first, the collection completes) or "replace" (only them).
	RelatedCategoryID uint64   `json:"relatedCategoryId"`
	RelatedIDs        []uint64 `json:"relatedIds"`
	RelatedMode       string   `json:"relatedMode"`
	// Fields is the product page's extra fields (see ProductField): only on
	// the storefront's product page, visible and filled ones.
	Fields []ProductFieldValue `json:"fields,omitempty"`
	// Models are the product page's 3D models (see ProductModel): only on
	// the storefront's product page.
	Models    []ProductModel `json:"models,omitempty"`
	CreatedAt time.Time      `json:"createdAt"`
	UpdatedAt time.Time      `json:"updatedAt"`
	// The last SEO analysis scores (0-100) and focus keyphrase, for the
	// back office's product list; nil = never analysed.
	SEOScore         *int   `json:"seoScore,omitempty"`
	ReadabilityScore *int   `json:"readabilityScore,omitempty"`
	FocusKeyphrase   string `json:"focusKeyphrase,omitempty"`
}

type postRow struct {
	ID          uint64
	Title       string
	Slug        string
	Status      string
	Content     string
	Excerpt     string
	MenuOrder   int
	Comment     string
	Parent      uint64
	Type        string
	Created     time.Time
	Modified    time.Time
	CommentsCnt int64
}

const postCols = `p.ID, p.post_title, p.post_name, p.post_status, p.post_content, p.post_excerpt, p.menu_order,
	p.comment_status, p.post_parent, p.post_type, p.post_date_gmt, p.post_modified_gmt, p.comment_count`

func scanPost(rows interface{ Scan(...any) error }) (postRow, error) {
	var r postRow
	var created, modified sql.NullTime
	err := rows.Scan(&r.ID, &r.Title, &r.Slug, &r.Status, &r.Content, &r.Excerpt, &r.MenuOrder,
		&r.Comment, &r.Parent, &r.Type, &created, &modified, &r.CommentsCnt)
	r.Created, r.Modified = created.Time, modified.Time
	// WordPress stores titles HTML-escaped ("Romeo &amp; Juliet") and shows
	// them as HTML: cwmerch shows text, so decode them.
	r.Title = html.UnescapeString(r.Title)
	return r, err
}

func (s *Store) posts(ctx context.Context, q db.Querier, where string, args ...any) ([]postRow, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+postCols+` FROM `+s.T("posts")+` p WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []postRow{}
	for rows.Next() {
		r, err := scanPost(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func unixPtr(v string) *time.Time {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	if err != nil || n == 0 {
		return nil
	}
	t := time.Unix(n, 0).UTC()
	return &t
}

// activePrice is the price a customer pays now, honouring scheduled sales.
func activePrice(regular, sale *float64, from, to *time.Time, at time.Time) (float64, bool) {
	saleActive := sale != nil && (regular == nil || *sale < *regular || *regular == 0) &&
		(from == nil || !at.Before(*from)) && (to == nil || at.Before(*to))
	switch {
	case saleActive:
		return *sale, regular != nil && *sale < *regular
	case regular != nil:
		return *regular, false
	}
	return 0, false
}

func downloadsFrom(serialized string) []Download {
	out := []Download{}
	arr := php.UnmarshalArray(serialized)
	for _, k := range arr.Keys {
		d, ok := arr.Get(k).(*php.Array)
		if !ok {
			continue
		}
		id := d.String("id")
		if id == "" {
			id = php.ToString(k)
		}
		out = append(out, Download{ID: id, Name: d.String("name"), File: d.String("file")})
	}
	return out
}

func downloadsSerialized(downloads []Download) string {
	arr := php.NewArray()
	for _, d := range downloads {
		id := d.ID
		if id == "" {
			id = uuid.NewString()
		}
		arr.Set(id, php.NewArray().Set("id", id).Set("name", d.Name).Set("file", d.File).Set("enabled", true))
	}
	return php.Marshal(arr)
}

// hydrate turns post rows into products (no variations unless withVariations).
func (s *Store) hydrate(ctx context.Context, rows []postRow, withVariations bool) ([]Product, error) {
	if len(rows) == 0 {
		return []Product{}, nil
	}
	ids := make([]uint64, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	metas, err := s.postMetas(ctx, s.DB, ids)
	if err != nil {
		return nil, err
	}
	terms, err := s.objectTerms(ctx, s.DB, ids, TaxCategory, TaxTag, TaxType, TaxVisibility, TaxShippingClass)
	if err != nil {
		return nil, err
	}
	imageIDs := []uint64{}
	for _, m := range metas {
		imageIDs = append(imageIDs, ParseID(m["_thumbnail_id"]))
		for _, g := range strings.Split(m["_product_image_gallery"], ",") {
			imageIDs = append(imageIDs, ParseID(g))
		}
	}
	images, err := s.images(ctx, imageIDs)
	if err != nil {
		return nil, err
	}
	attrs, err := s.Attributes(ctx)
	if err != nil {
		return nil, err
	}
	attrBySlug := map[string]Attribute{}
	for _, a := range attrs {
		attrBySlug[a.Taxonomy()] = a
	}
	// attribute terms per product for global attributes
	attrTax := []string{}
	for t := range attrBySlug {
		attrTax = append(attrTax, t)
	}
	attrTerms := map[uint64]map[string][]TermRef{}
	if len(attrTax) > 0 {
		if attrTerms, err = s.objectTerms(ctx, s.DB, ids, attrTax...); err != nil {
			return nil, err
		}
	}
	palette := swatchPalette(s.Swatches(ctx))
	at := time.Now().UTC()
	pl := s.Permalinks(ctx)
	var catPaths map[uint64]string
	if pl.ProductCategoryInPath {
		if catPaths, _, err = s.termPaths(ctx, TaxCategory); err != nil {
			return nil, err
		}
	}
	out := make([]Product, 0, len(rows))
	children := map[uint64][]uint64{}
	if children, err = s.variationIDs(ctx, ids); err != nil {
		return nil, err
	}
	for _, r := range rows {
		m := metas[r.ID]
		t := terms[r.ID]
		p := Product{
			SEOScore: scorePtr(m[wpseoPrefix+"linkdex"]), ReadabilityScore: scorePtr(m[wpseoPrefix+"content_score"]),
			FocusKeyphrase: m[wpseoPrefix+"focuskw"],
			ID:             r.ID, Name: r.Title, Slug: r.Slug, Status: r.Status, Description: r.Content, ShortDescription: r.Excerpt,
			MenuOrder: r.MenuOrder, ReviewsAllowed: r.Comment == "open", CreatedAt: r.Created, UpdatedAt: r.Modified,
			SKU: m["_sku"], RegularPrice: m.FloatPtr("_regular_price"), SalePrice: m.FloatPtr("_sale_price"),
			DateOnSaleFrom: unixPtr(m["_sale_price_dates_from"]), DateOnSaleTo: unixPtr(m["_sale_price_dates_to"]),
			TaxStatus: orDefault(m["_tax_status"], "taxable"), TaxClass: m["_tax_class"],
			ManageStock: m.Bool("_manage_stock"), StockQuantity: m.IntPtr("_stock"), StockStatus: orDefault(m["_stock_status"], "instock"),
			Backorders: orDefault(m["_backorders"], "no"), LowStockAmount: m.IntPtr("_low_stock_amount"),
			SoldIndividually: m.Bool("_sold_individually"), Weight: m["_weight"], Length: m["_length"], Width: m["_width"], Height: m["_height"],
			Virtual: m.Bool("_virtual"), Downloadable: m.Bool("_downloadable"), Downloads: downloadsFrom(m["_downloadable_files"]),
			DownloadLimit: intOr(m["_download_limit"], -1), DownloadExpiry: intOr(m["_download_expiry"], -1),
			ExternalURL: m["_product_url"], ButtonText: m["_button_text"], PurchaseNote: m["_purchase_note"],
			AverageRating: m.Float("_wc_average_rating"), RatingCount: m.Int("_wc_review_count"), TotalSales: m.Int("total_sales"),
			Categories: orEmpty(t[TaxCategory]), Tags: orEmpty(t[TaxTag]), Images: []Image{},
			UpsellIDs: idsFromSerialized(m["_upsell_ids"]), CrossSellIDs: idsFromSerialized(m["_crosssell_ids"]),
			RelatedCategoryID: uint64(m.Int(metaRelatedCategory)), RelatedIDs: idsFromSerialized(m[metaRelatedIDs]),
			RelatedMode:     orDefault(m[metaRelatedMode], RelatedFirst),
			GroupedProducts: idsFromSerialized(m["_children"]), VariationIDs: orEmptyIDs(children[r.ID]),
			Attributes: []ProductAttribute{}, DefaultAttributes: []AttributeValue{},
		}
		if !p.ManageStock {
			p.StockQuantity = nil
		}
		p.Type = "simple"
		if len(t[TaxType]) > 0 {
			p.Type = t[TaxType][0].Slug
		}
		if sc := t[TaxShippingClass]; len(sc) > 0 {
			p.ShippingClass, p.ShippingClassID = sc[0].Slug, sc[0].ID
		}
		vis := map[string]bool{}
		for _, v := range t[TaxVisibility] {
			vis[v.Slug] = true
		}
		p.Featured = vis["featured"]
		switch {
		case vis["exclude-from-catalog"] && vis["exclude-from-search"]:
			p.CatalogVisibility = "hidden"
		case vis["exclude-from-catalog"]:
			p.CatalogVisibility = "search"
		case vis["exclude-from-search"]:
			p.CatalogVisibility = "catalog"
		default:
			p.CatalogVisibility = "visible"
		}
		if img, ok := images[ParseID(m["_thumbnail_id"])]; ok {
			p.Images = append(p.Images, img)
		}
		for _, g := range strings.Split(m["_product_image_gallery"], ",") {
			if img, ok := images[ParseID(g)]; ok {
				p.Images = append(p.Images, img)
			}
		}
		p.Attributes = s.decodeAttributes(m["_product_attributes"], attrBySlug, attrTerms[r.ID])
		for i, a := range p.Attributes {
			if a.Variation {
				p.Attributes[i].Swatches = optionSwatchesOf(a.Options, palette)
			}
		}
		def := m.Array("_default_attributes")
		for _, k := range def.Keys {
			p.DefaultAttributes = append(p.DefaultAttributes, AttributeValue{Slug: php.ToString(k), Option: def.String(k)})
		}
		p.Price, p.OnSale = activePrice(p.RegularPrice, p.SalePrice, p.DateOnSaleFrom, p.DateOnSaleTo, at)
		if p.RegularPrice == nil && p.SalePrice == nil {
			p.Price = m.Float("_price")
			p.NoPrice = strings.TrimSpace(m["_price"]) == ""
		}
		p.PriceMin, p.PriceMax = p.Price, p.Price
		p.Path = pl.productPath(p.Slug, p.Categories, catPaths)
		p.Permalink = s.SiteURL + p.Path
		out = append(out, p)
	}
	// images written in the descriptions: their database copies win
	html := make([]*string, 0, 2*len(out))
	for i := range out {
		html = append(html, &out[i].Description, &out[i].ShortDescription)
	}
	s.WithHTMLCopies(ctx, html...)
	// variable products: prices/stock come from their variations
	for i := range out {
		if out[i].Type != "variable" || len(out[i].VariationIDs) == 0 {
			continue
		}
		vars, err := s.Variations(ctx, out[i].ID)
		if err != nil {
			return nil, err
		}
		applyVariationSummary(&out[i], vars)
		if withVariations {
			out[i].Variations = vars
		}
	}
	return out, nil
}

func applyVariationSummary(p *Product, vars []Variation) {
	first := true
	onSale := false
	published, unpriced := 0, 0
	for _, v := range vars {
		if v.Status != "publish" {
			continue
		}
		published++
		if v.NoPrice {
			// the range is the priced variations'
			unpriced++
			continue
		}
		if first || v.Price < p.PriceMin {
			p.PriceMin = v.Price
		}
		if first || v.Price > p.PriceMax {
			p.PriceMax = v.Price
		}
		first = false
		onSale = onSale || v.OnSale
	}
	if !first {
		p.Price = p.PriceMin
	}
	p.OnSale = onSale
	p.NoPrice = published > 0 && unpriced == published
	if p.NoPrice {
		p.Price, p.PriceMin, p.PriceMax = 0, 0, 0
	}
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

func intOr(v string, def int64) int64 {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return int64(parseFloat(v))
}

func orEmpty(t []TermRef) []TermRef {
	if t == nil {
		return []TermRef{}
	}
	return t
}

func orEmptyIDs(ids []uint64) []uint64 {
	if ids == nil {
		return []uint64{}
	}
	return ids
}

// decodeAttributes reads _product_attributes (PHP array keyed by sanitized name).
func (s *Store) decodeAttributes(serialized string, attrBySlug map[string]Attribute, terms map[string][]TermRef) []ProductAttribute {
	out := []ProductAttribute{}
	arr := php.UnmarshalArray(serialized)
	for _, k := range arr.Keys {
		a, ok := arr.Get(k).(*php.Array)
		if !ok {
			continue
		}
		pa := ProductAttribute{
			Name: a.String("name"), Slug: a.String("name"), Position: int(parseFloat(a.String("position"))),
			Visible: a.String("is_visible") == "1", Variation: a.String("is_variation") == "1", Options: []string{},
		}
		if a.String("is_taxonomy") == "1" {
			if g, ok := attrBySlug[pa.Slug]; ok {
				pa.ID, pa.Name = g.ID, g.Name
			}
			for _, t := range terms[pa.Slug] {
				pa.Options = append(pa.Options, t.Name)
			}
		} else {
			for _, v := range strings.Split(a.String("value"), "|") {
				if v = strings.TrimSpace(v); v != "" {
					pa.Options = append(pa.Options, v)
				}
			}
		}
		out = append(out, pa)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Position < out[j].Position })
	return out
}

func (s *Store) variationIDs(ctx context.Context, parents []uint64) (map[uint64][]uint64, error) {
	out := map[uint64][]uint64{}
	if len(parents) == 0 {
		return out, nil
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT ID, post_parent FROM `+s.T("posts")+` WHERE post_type = 'product_variation'
		AND post_status IN ('publish', 'private') AND post_parent IN (`+inList(parents)+`) ORDER BY menu_order, ID`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, parent uint64
		if err := rows.Scan(&id, &parent); err != nil {
			return nil, err
		}
		out[parent] = append(out[parent], id)
	}
	return out, rows.Err()
}

// Variations is every variation of a product.
func (s *Store) Variations(ctx context.Context, parentID uint64) ([]Variation, error) {
	rows, err := s.posts(ctx, s.DB, `p.post_type = 'product_variation' AND p.post_parent = ? AND p.post_status IN ('publish', 'private') ORDER BY p.menu_order, p.ID`, parentID)
	if err != nil {
		return nil, err
	}
	return s.hydrateVariations(ctx, rows)
}

// Variation is one variation by id.
func (s *Store) Variation(ctx context.Context, id uint64) (Variation, error) {
	rows, err := s.posts(ctx, s.DB, `p.post_type = 'product_variation' AND p.ID = ?`, id)
	if err != nil {
		return Variation{}, err
	}
	vars, err := s.hydrateVariations(ctx, rows)
	if err != nil {
		return Variation{}, err
	}
	if len(vars) == 0 {
		return Variation{}, ErrNotFound
	}
	return vars[0], nil
}

func (s *Store) hydrateVariations(ctx context.Context, rows []postRow) ([]Variation, error) {
	out := []Variation{}
	if len(rows) == 0 {
		return out, nil
	}
	ids := []uint64{}
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	metas, err := s.postMetas(ctx, s.DB, ids)
	if err != nil {
		return nil, err
	}
	imgIDs := []uint64{}
	for _, m := range metas {
		imgIDs = append(imgIDs, ParseID(m["_thumbnail_id"]))
	}
	images, err := s.images(ctx, imgIDs)
	if err != nil {
		return nil, err
	}
	terms, err := s.objectTerms(ctx, s.DB, ids, TaxShippingClass)
	if err != nil {
		return nil, err
	}
	// attribute term names: variation meta stores the term slug
	termNames := map[string]string{}
	attrs, _ := s.Attributes(ctx)
	attrName := map[string]string{}
	for _, a := range attrs {
		attrName[a.Taxonomy()] = a.Name
		if ts, err := s.Terms(ctx, a.Taxonomy()); err == nil {
			for _, t := range ts {
				termNames[a.Taxonomy()+"|"+t.Slug] = t.Name
			}
		}
	}
	at := time.Now().UTC()
	for _, r := range rows {
		m := metas[r.ID]
		v := Variation{
			ID: r.ID, ParentID: r.Parent, SKU: m["_sku"], Description: m["_variation_description"],
			RegularPrice: m.FloatPtr("_regular_price"), SalePrice: m.FloatPtr("_sale_price"),
			DateOnSaleFrom: unixPtr(m["_sale_price_dates_from"]), DateOnSaleTo: unixPtr(m["_sale_price_dates_to"]),
			Status: r.Status, Virtual: m.Bool("_virtual"), Downloadable: m.Bool("_downloadable"),
			Downloads: downloadsFrom(m["_downloadable_files"]), DownloadLimit: intOr(m["_download_limit"], -1), DownloadExpiry: intOr(m["_download_expiry"], -1),
			ManageStock: m.Bool("_manage_stock"), StockQuantity: m.IntPtr("_stock"), StockStatus: orDefault(m["_stock_status"], "instock"),
			Backorders: orDefault(m["_backorders"], "no"), LowStockAmount: m.IntPtr("_low_stock_amount"), Weight: m["_weight"], Length: m["_length"], Width: m["_width"], Height: m["_height"],
			TaxStatus: orDefault(m["_tax_status"], "taxable"), TaxClass: m["_tax_class"], MenuOrder: r.MenuOrder,
			Attributes: []AttributeValue{}, stockFromParent: m["_manage_stock"] == "parent",
		}
		if v.TaxClass == "parent" {
			v.TaxClass = ""
		}
		if !v.ManageStock {
			v.StockQuantity = nil
		}
		if sc := terms[r.ID][TaxShippingClass]; len(sc) > 0 {
			v.ShippingClass = sc[0].Slug
		}
		if img, ok := images[ParseID(m["_thumbnail_id"])]; ok {
			v.Image = &img
		}
		keys := []string{}
		for k := range m {
			if strings.HasPrefix(k, "attribute_") {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		for _, k := range keys {
			slug := strings.TrimPrefix(k, "attribute_")
			opt := m[k]
			name := slug
			if n, ok := attrName[slug]; ok {
				name = n
				if tn, ok := termNames[slug+"|"+opt]; ok {
					opt = tn
				}
			}
			v.Attributes = append(v.Attributes, AttributeValue{Slug: slug, Name: name, Option: opt})
		}
		v.Price, v.OnSale = activePrice(v.RegularPrice, v.SalePrice, v.DateOnSaleFrom, v.DateOnSaleTo, at)
		v.NoPrice = v.RegularPrice == nil && v.SalePrice == nil && strings.TrimSpace(m["_price"]) == ""
		out = append(out, v)
	}
	vd := make([]*string, len(out))
	for i := range out {
		vd[i] = &out[i].Description
	}
	s.WithHTMLCopies(ctx, vd...)
	return out, nil
}

// ------------------------------------------------------------------ queries

// ProductQuery filters a product list.
type ProductQuery struct {
	Search      string
	Category    string
	Tag         string
	MinPrice    *float64
	MaxPrice    *float64
	OnSale      bool
	Featured    bool
	Status      string
	Type        string
	StockStatus string
	OrderBy     string
	Order       string
	Include     []uint64
	Exclude     []uint64
	Page        int
	PerPage     int
	// Public restricts to what a visitor may see (published, visible in the catalog).
	Public bool
}

func (s *Store) termAndChildren(ctx context.Context, taxonomy, ref string) ([]uint64, error) {
	var root Term
	var err error
	err = ErrNotFound
	if id := ParseID(ref); id != 0 {
		root, err = s.Term(ctx, taxonomy, id)
	}
	// Not a number, or no term with that id: a slug (it may be all digits).
	if errors.Is(err, ErrNotFound) {
		root, err = s.TermBySlug(ctx, taxonomy, ref)
	}
	if err != nil {
		return nil, err
	}
	all, err := s.Terms(ctx, taxonomy)
	if err != nil {
		return nil, err
	}
	ids := []uint64{root.ID}
	for changed := true; changed; {
		changed = false
		for _, t := range all {
			if containsID(ids, t.Parent) && !containsID(ids, t.ID) {
				ids = append(ids, t.ID)
				changed = true
			}
		}
	}
	return ids, nil
}

func containsID(ids []uint64, id uint64) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

// Products lists products.
func (s *Store) Products(ctx context.Context, q ProductQuery) (Paged[Product], error) {
	page, perPage, offset := Page(q.Page, q.PerPage)
	where := []string{"p.post_type = 'product'"}
	args := []any{}
	visTerms := func(slugs ...string) string {
		return `p.ID IN (SELECT tr.object_id FROM ` + s.T("term_relationships") + ` tr JOIN ` + s.T("term_taxonomy") +
			` tt ON tt.term_taxonomy_id = tr.term_taxonomy_id JOIN ` + s.T("terms") + ` t ON t.term_id = tt.term_id
			WHERE tt.taxonomy = 'product_visibility' AND t.slug IN ('` + strings.Join(slugs, "','") + `'))`
	}
	if q.Public {
		where = append(where, "p.post_status = 'publish'")
		if q.Search != "" {
			where = append(where, "NOT "+visTerms("exclude-from-search"))
		} else {
			where = append(where, "NOT "+visTerms("exclude-from-catalog"))
		}
		if s.OptionBool(ctx, "woocommerce_hide_out_of_stock_items", false) {
			where = append(where, "NOT "+visTerms("outofstock"))
		}
	} else if q.Status != "" && q.Status != "any" {
		where = append(where, "p.post_status = ?")
		args = append(args, q.Status)
	} else {
		where = append(where, "p.post_status IN ('publish', 'draft', 'pending', 'private', 'future')")
	}
	search := strings.Join(strings.Fields(q.Search), " ")
	terms := searchTerms(search)
	// Like WordPress: every word must appear in the title, excerpt, content
	// or SKU (of the product or one of its variations).
	for _, term := range terms {
		like := "%" + likeEscape(term) + "%"
		where = append(where, `(p.post_title LIKE ? OR p.post_excerpt LIKE ? OR p.post_content LIKE ? OR EXISTS (SELECT 1 FROM `+s.T("postmeta")+
			` sm WHERE sm.post_id = p.ID AND sm.meta_key = '_sku' AND sm.meta_value LIKE ?) OR EXISTS (SELECT 1 FROM `+s.T("posts")+
			` v JOIN `+s.T("postmeta")+` vm ON vm.post_id = v.ID AND vm.meta_key = '_sku' WHERE v.post_parent = p.ID AND vm.meta_value LIKE ?))`)
		args = append(args, like, like, like, like, like)
	}
	// taxFilter keeps the products of a term (and its children); it returns the
	// term's id, 0 when there is none.
	taxFilter := func(taxonomy, ref string) (uint64, error) {
		ids, err := s.termAndChildren(ctx, taxonomy, ref)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				where = append(where, "1=0")
				return 0, nil
			}
			return 0, err
		}
		where = append(where, `p.ID IN (SELECT tr.object_id FROM `+s.T("term_relationships")+` tr JOIN `+s.T("term_taxonomy")+
			` tt ON tt.term_taxonomy_id = tr.term_taxonomy_id WHERE tt.taxonomy = ? AND tt.term_id IN (`+inList(ids)+`))`)
		args = append(args, taxonomy)
		return ids[0], nil
	}
	var categoryID uint64
	if q.Category != "" {
		var err error
		if categoryID, err = taxFilter(TaxCategory, q.Category); err != nil {
			return Paged[Product]{}, err
		}
	}
	if q.Tag != "" {
		if _, err := taxFilter(TaxTag, q.Tag); err != nil {
			return Paged[Product]{}, err
		}
	}
	if q.Type != "" {
		if _, err := taxFilter(TaxType, q.Type); err != nil {
			return Paged[Product]{}, err
		}
	}
	if q.Featured {
		where = append(where, visTerms("featured"))
	}
	if q.StockStatus != "" {
		where = append(where, "COALESCE(l.stock_status, 'instock') = ?")
		args = append(args, q.StockStatus)
	}
	if q.OnSale {
		where = append(where, "l.onsale = 1")
	}
	if q.MinPrice != nil {
		where = append(where, "COALESCE(l.max_price, 0) >= ?")
		args = append(args, *q.MinPrice)
	}
	if q.MaxPrice != nil {
		where = append(where, "COALESCE(l.min_price, 0) <= ?")
		args = append(args, *q.MaxPrice)
	}
	if len(q.Include) > 0 {
		where = append(where, "p.ID IN ("+inList(q.Include)+")")
	}
	if len(q.Exclude) > 0 {
		where = append(where, "p.ID NOT IN ("+inList(q.Exclude)+")")
	}
	desc := strings.EqualFold(q.Order, "desc")
	dir := func(def bool) string {
		if q.Order == "" {
			desc = def
		}
		if desc {
			return "DESC"
		}
		return "ASC"
	}
	var order string
	var orderArgs []any
	orderBy := q.OrderBy
	if len(terms) > 0 && (orderBy == "" || orderBy == "menu_order" || orderBy == "relevance") {
		orderBy = "relevance"
	}
	switch orderBy {
	case "relevance":
		order, orderArgs = searchRelevance(search, terms)
		order += ", p.post_title ASC, p.ID"
	case "date":
		order = "p.post_date_gmt " + dir(true) + ", p.ID " + dir(true)
	case "price":
		order = "COALESCE(l.min_price, 0) " + dir(false) + ", p.ID"
	case "price-desc":
		order = "COALESCE(l.max_price, 0) DESC, p.ID"
	case "popularity":
		order = "COALESCE(l.total_sales, 0) DESC, p.ID DESC"
	case "rating":
		order = "COALESCE(l.average_rating, 0) DESC, COALESCE(l.rating_count, 0) DESC, p.ID DESC"
	case "title":
		order = "p.post_title " + dir(false)
	case "id":
		order = "p.ID " + dir(true)
	case "include":
		if len(q.Include) > 0 {
			order = "FIELD(p.ID, " + inList(q.Include) + ")"
			break
		}
		fallthrough
	default:
		if q.Public {
			// the category's own order, when it has one
			var ranked []uint64
			if categoryID != 0 {
				var err error
				if ranked, err = s.savedProductOrder(ctx, categoryID); err != nil {
					return Paged[Product]{}, err
				}
			}
			order = rankedOrder(ranked)
		} else {
			order = "p.post_date_gmt DESC, p.ID DESC"
		}
	}
	// On the storefront, out-of-stock products always come last (whatever the
	// order asked), unless an explicit list of ids sets the order.
	if q.Public && orderBy != "include" {
		order = "CASE WHEN COALESCE(l.stock_status, 'instock') = 'outofstock' THEN 1 ELSE 0 END, " + order
	}
	from := ` FROM ` + s.T("posts") + ` p LEFT JOIN ` + s.T("wc_product_meta_lookup") + ` l ON l.product_id = p.ID WHERE ` + strings.Join(where, " AND ")
	var total int64
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*)`+from, args...).Scan(&total); err != nil {
		return Paged[Product]{}, err
	}
	listed, err := s.DB.QueryContext(ctx, `SELECT `+postCols+from+` ORDER BY `+order+` LIMIT ? OFFSET ?`, append(append(append([]any{}, args...), orderArgs...), perPage, offset)...)
	if err != nil {
		return Paged[Product]{}, err
	}
	rows := []postRow{}
	for listed.Next() {
		r, err := scanPost(listed)
		if err != nil {
			listed.Close()
			return Paged[Product]{}, err
		}
		rows = append(rows, r)
	}
	listed.Close()
	products, err := s.hydrate(ctx, rows, false)
	if err != nil {
		return Paged[Product]{}, err
	}
	if q.Public {
		for i := range products {
			products[i].hideSEO()
		}
	}
	return NewPaged(products, total, page, perPage), nil
}

// hideSEO drops the back office's SEO fields from a visitor's view.
func (p *Product) hideSEO() { p.SEOScore, p.ReadabilityScore, p.FocusKeyphrase = nil, nil, "" }

// Product is one product by id (any status), with variations.
func (s *Store) Product(ctx context.Context, id uint64) (Product, error) {
	rows, err := s.posts(ctx, s.DB, `p.post_type = 'product' AND p.ID = ?`, id)
	if err != nil {
		return Product{}, err
	}
	ps, err := s.hydrate(ctx, rows, true)
	if err != nil {
		return Product{}, err
	}
	if len(ps) == 0 {
		return Product{}, ErrNotFound
	}
	return ps[0], nil
}

// PublicProduct is a published product by id or slug, with variations and related ids.
func (s *Store) PublicProduct(ctx context.Context, ref string) (Product, error) {
	var rows []postRow
	var err error
	if id := ParseID(ref); id != 0 {
		rows, err = s.posts(ctx, s.DB, `p.post_type = 'product' AND p.post_status = 'publish' AND p.ID = ?`, id)
	}
	// Not a number, or no product with that id: a slug (it may be all digits,
	// like a product named after its reference).
	if err == nil && len(rows) == 0 {
		rows, err = s.posts(ctx, s.DB, `p.post_type = 'product' AND p.post_status = 'publish' AND p.post_name = ?`, ref)
	}
	// A former slug (WordPress keeps them in _wp_old_slug): the caller sends
	// the visitor to the product's current address.
	if err == nil && len(rows) == 0 && ref != "" {
		rows, err = s.posts(ctx, s.DB, `p.post_type = 'product' AND p.post_status = 'publish' AND p.ID IN (SELECT post_id FROM `+
			s.T("postmeta")+` WHERE meta_key = '_wp_old_slug' AND meta_value = ?)`, ref)
	}
	if err != nil {
		return Product{}, err
	}
	ps, err := s.hydrate(ctx, rows, true)
	if err != nil {
		return Product{}, err
	}
	if len(ps) == 0 {
		return Product{}, ErrNotFound
	}
	p := ps[0]
	p.hideSEO()
	if p.CatalogVisibility == "hidden" {
		// Hidden products stay reachable by direct link in WooCommerce.
		p.Related = []uint64{}
		if p.Models, err = s.ProductModels(ctx, p.ID); err != nil {
			return Product{}, err
		}
		p.Fields, err = s.PublicProductFields(ctx, p.ID)
		return p, err
	}
	if p.Fields, err = s.PublicProductFields(ctx, p.ID); err != nil {
		return Product{}, err
	}
	if p.Models, err = s.ProductModels(ctx, p.ID); err != nil {
		return Product{}, err
	}
	p.Related, err = s.relatedIDs(ctx, p, s.RelatedCount(ctx))
	return p, err
}

// relatedIDs are the product page's "Similar products": the products picked
// by hand (alone with RelatedReplace), then its collection's best sellers
// (the chosen category, else its most precise one, see preciseCategory);
// only when neither gives any, the products sharing the most
// categories and tags with it.
// Published products shown in the catalog only, never the product itself.
func (s *Store) relatedIDs(ctx context.Context, p Product, limit int) ([]uint64, error) {
	out := []uint64{}
	seen := map[uint64]bool{p.ID: true}
	add := func(ids []uint64) {
		for _, id := range ids {
			if len(out) < limit && !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
	}
	shown := func(alias string) string {
		return alias + `.post_type = 'product' AND ` + alias + `.post_status = 'publish' AND ` + alias + `.ID NOT IN (SELECT tr2.object_id FROM ` +
			s.T("term_relationships") + ` tr2 JOIN ` + s.T("term_taxonomy") + ` tt2 ON tt2.term_taxonomy_id = tr2.term_taxonomy_id JOIN ` +
			s.T("terms") + ` t2 ON t2.term_id = tt2.term_id WHERE tt2.taxonomy = 'product_visibility' AND t2.slug = 'exclude-from-catalog')`
	}
	if manual := uniqueIDs(p.RelatedIDs); len(manual) > 0 {
		ids, err := s.queryIDs(ctx, `SELECT p.ID FROM `+s.T("posts")+` p WHERE `+shown("p")+` AND p.ID IN (`+inList(manual)+`)`)
		if err != nil {
			return nil, err
		}
		ok := map[uint64]bool{}
		for _, id := range ids {
			ok[id] = true
		}
		for _, id := range manual {
			if ok[id] {
				add([]uint64{id})
			}
		}
		if p.RelatedMode == RelatedReplace && len(out) > 0 {
			return out, nil
		}
	}
	if len(out) >= limit {
		return out, nil
	}
	collection := p.RelatedCategoryID
	if collection == 0 {
		var err error
		if collection, err = s.preciseCategory(ctx, p, shown("p")); err != nil {
			return nil, err
		}
	}
	if collection != 0 {
		ids, err := s.queryIDs(ctx, `SELECT p.ID FROM `+s.T("posts")+` p
			JOIN `+s.T("term_relationships")+` tr ON tr.object_id = p.ID
			JOIN `+s.T("term_taxonomy")+` tt ON tt.term_taxonomy_id = tr.term_taxonomy_id
			LEFT JOIN `+s.T("wc_product_meta_lookup")+` l ON l.product_id = p.ID
			WHERE `+shown("p")+` AND tt.taxonomy = 'product_cat' AND tt.term_id = ?
			GROUP BY p.ID ORDER BY MAX(COALESCE(l.total_sales, 0)) DESC, p.ID DESC LIMIT ?`, collection, limit+len(seen))
		if err != nil {
			return nil, err
		}
		before := len(out)
		add(ids)
		if len(out) > before {
			// the collection decides: no unrelated product to fill up
			return out, nil
		}
	}
	if len(out) > 0 {
		return out, nil
	}
	termIDs := []uint64{}
	for _, c := range p.Categories {
		termIDs = append(termIDs, c.ID)
	}
	for _, t := range p.Tags {
		termIDs = append(termIDs, t.ID)
	}
	if len(termIDs) == 0 {
		return out, nil
	}
	ids, err := s.queryIDs(ctx, `SELECT p.ID FROM `+s.T("posts")+` p
		JOIN `+s.T("term_relationships")+` tr ON tr.object_id = p.ID
		JOIN `+s.T("term_taxonomy")+` tt ON tt.term_taxonomy_id = tr.term_taxonomy_id
		LEFT JOIN `+s.T("wc_product_meta_lookup")+` l ON l.product_id = p.ID
		WHERE `+shown("p")+` AND tt.taxonomy IN ('product_cat', 'product_tag') AND tt.term_id IN (`+inList(termIDs)+`)
		GROUP BY p.ID ORDER BY COUNT(DISTINCT tt.term_id) DESC, MAX(COALESCE(l.total_sales, 0)) DESC, p.ID DESC LIMIT ?`, limit+len(seen))
	if err != nil {
		return nil, err
	}
	add(ids)
	return out, nil
}

// preciseCategory is the category the product's similar products come from
// by default: among its categories holding other products shown in the
// catalog, the one whose name shares the most words with the product's name
// and tags ("Compact stroller M9" → "Compact strollers", not "New in" or
// "Under 350 TND"), then the one with the fewest products. 0 = none.
func (s *Store) preciseCategory(ctx context.Context, p Product, shown string) (uint64, error) {
	catIDs := []uint64{}
	names := map[uint64]string{}
	for _, c := range p.Categories {
		catIDs = append(catIDs, c.ID)
		names[c.ID] = c.Name
	}
	if len(catIDs) == 0 {
		return 0, nil
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT tt.term_id, COUNT(DISTINCT p.ID) FROM `+s.T("term_taxonomy")+` tt
		JOIN `+s.T("term_relationships")+` tr ON tr.term_taxonomy_id = tt.term_taxonomy_id
		JOIN `+s.T("posts")+` p ON p.ID = tr.object_id
		WHERE tt.taxonomy = 'product_cat' AND tt.term_id IN (`+inList(catIDs)+`) AND `+shown+` AND p.ID <> ?
		GROUP BY tt.term_id`, p.ID)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	cands := []categoryCandidate{}
	for rows.Next() {
		var c categoryCandidate
		if err := rows.Scan(&c.ID, &c.Count); err != nil {
			return 0, err
		}
		c.Name = names[c.ID]
		cands = append(cands, c)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	text := p.Name
	for _, t := range p.Tags {
		text += " " + t.Name
	}
	return bestCategory(text, cands), nil
}

type categoryCandidate struct {
	ID    uint64
	Name  string
	Count int
}

// bestCategory picks the candidate sharing the most words with text, then
// the smallest, then the lowest id (0 = no candidate).
func bestCategory(text string, cands []categoryCandidate) uint64 {
	words := nameWords(text)
	best, bestScore := categoryCandidate{}, -1
	for _, c := range cands {
		score := 0
		for w := range nameWords(c.Name) {
			if words[w] {
				score++
			}
		}
		if score > bestScore || (score == bestScore && (c.Count < best.Count || (c.Count == best.Count && c.ID < best.ID))) {
			best, bestScore = c, score
		}
	}
	return best.ID
}

// nameWords are a name's words for comparison: lowercase, accents folded,
// 3 letters or more, a final s or x dropped (plural).
func nameWords(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Split(Slugify(s), "-") {
		if len(w) < 3 {
			continue
		}
		if n := len(w); n > 3 && (w[n-1] == 's' || w[n-1] == 'x') {
			w = w[:n-1]
		}
		out[w] = true
	}
	return out
}

// queryIDs runs a query returning one id column.
func (s *Store) queryIDs(ctx context.Context, query string, args ...any) ([]uint64, error) {
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []uint64{}
	for rows.Next() {
		var id uint64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// "Similar products" settings.
const (
	metaRelatedCategory = "_cwmerch_related_category"
	metaRelatedIDs      = "_cwmerch_related_ids"
	metaRelatedMode     = "_cwmerch_related_mode"
	RelatedFirst        = "first"
	RelatedReplace      = "replace"
	optionRelatedCount  = "cwmerch_related_count"
)

// RelatedCount is how many similar products a product page shows (2-8, 4 by default).
func (s *Store) RelatedCount(ctx context.Context) int {
	n := s.OptionInt(ctx, optionRelatedCount, 4)
	return min(max(n, 2), 8)
}

// ProductsByIDs hydrates products in the given order (missing ids skipped).
func (s *Store) ProductsByIDs(ctx context.Context, ids []uint64, withVariations bool) ([]Product, error) {
	ids = uniqueIDs(ids)
	if len(ids) == 0 {
		return []Product{}, nil
	}
	rows, err := s.posts(ctx, s.DB, `p.post_type = 'product' AND p.ID IN (`+inList(ids)+`)`)
	if err != nil {
		return nil, err
	}
	ps, err := s.hydrate(ctx, rows, withVariations)
	if err != nil {
		return nil, err
	}
	byID := map[uint64]Product{}
	for _, p := range ps {
		byID[p.ID] = p
	}
	out := []Product{}
	for _, id := range ids {
		if p, ok := byID[id]; ok {
			out = append(out, p)
		}
	}
	return out, nil
}

// searchTerms splits a search into its words (at most 8, like WordPress keeps
// a bounded number); empty for no search.
func searchTerms(search string) []string {
	terms := strings.Fields(search)
	if len(terms) > 8 {
		terms = terms[:8]
	}
	return terms
}

// likeEscape escapes LIKE wildcards so "%" or "_" in a search are literal
// (backslash is the default LIKE escape on MySQL/MariaDB and PostgreSQL).
func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// searchRelevance orders search results like WooCommerce's relevance sort:
// the whole search as the title, then at the start of the title, then in the
// title, then every word in the title, then the whole search in the excerpt,
// then in the content, then the rest (a word found anywhere).
func searchRelevance(search string, terms []string) (string, []any) {
	e := likeEscape(search)
	expr := `CASE WHEN p.post_title LIKE ? THEN 1 WHEN p.post_title LIKE ? THEN 2 WHEN p.post_title LIKE ? THEN 3`
	args := []any{e, e + "%", "%" + e + "%"}
	if len(terms) > 1 {
		all := make([]string, len(terms))
		for i, t := range terms {
			all[i] = "p.post_title LIKE ?"
			args = append(args, "%"+likeEscape(t)+"%")
		}
		expr += ` WHEN ` + strings.Join(all, " AND ") + ` THEN 4`
	}
	expr += ` WHEN p.post_excerpt LIKE ? THEN 5 WHEN p.post_content LIKE ? THEN 6 ELSE 7 END`
	args = append(args, "%"+e+"%", "%"+e+"%")
	return expr, args
}

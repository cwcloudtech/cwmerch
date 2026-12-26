// Package seo renders the storefront's <head> on the server for crawlers and
// link previews: the UI is a single-page app, so without this every product
// would share one title. GET /v1/seo/html?path=... (public) answers the UI's
// own index.html, fetched from its public URL (CWMERCH_UI_URL), with the region
// between <!--cwmerch-seo-start--> and <!--cwmerch-seo-end--> replaced. The
// UI's nginx loads it under the UI's address through the public API URL
// (CWMERCH_API_URL).
package seo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"cwmerch-api/internal/woo"
)

// Renderer builds pages' head tags from the shop data.
type Renderer struct {
	woo        *woo.Store
	uiURL      string // the UI's public URL, where the API fetches index.html
	publicUI   string // the shop's public URL (canonical links)
	client     *http.Client
	mu         sync.Mutex
	template   string
	templateAt time.Time
	failedAt   time.Time // the last refresh that failed (retried after templateRetry)
	fetches    singleflight.Group
	// sitemap: the last one built (served while a newer one is built)
	sitemap   []byte
	sitemapAt time.Time
	sitemapMu sync.Mutex
}

// How long the template is fresh, and how long a failed refresh waits before
// the next try.
const (
	templateFresh = time.Minute
	templateRetry = 10 * time.Second
	// sitemapFresh: how long a built sitemap is served before a new one is
	// built in the background (building it reads the whole catalogue: ~10 s
	// on a large shop, more than the UI's nginx waits for its proxy)
	sitemapFresh = 15 * time.Minute
)

func New(w *woo.Store, uiURL, publicUIURL string) *Renderer {
	return &Renderer{woo: w, uiURL: strings.TrimRight(uiURL, "/"), publicUI: strings.TrimRight(publicUIURL, "/"),
		client: &http.Client{Timeout: 10 * time.Second}}
}

// Head is what a page declares.
type Head struct {
	Title       string
	Description string
	Canonical   string
	Image       string
	Type        string
	NoIndex     bool
	JSONLD      []any
	Lang        string
	// SiteName is the shop's name (og:site_name), Locales the shop's other
	// languages (og:locale:alternate), TwitterSite its X account (without @).
	SiteName    string
	Locales     []string
	TwitterSite string
	// Favicon and ThemeColor replace the template's icon links and
	// theme-color (the storefront sets them in the browser; crawlers and
	// link previews - Discord's embed colour - only read the HTML).
	Favicon string
	// IconBase is the address of the shop's square icons ({IconBase}48,
	// 96, 192, 180): they replace the template's icon links (search engines
	// want a square multiple of 48 px in the HTML itself).
	IconBase    string
	IconVersion string // ?v=… : a new image, a new address (the icons are cached)
	ThemeColor  string
	Extra       map[string]string // og:price:amount...
	// Redirect is where the page moved (a former address of a WordPress page
	// or post).
	Redirect string
	// SEO is the page's resolved SEO head (robots, social...), when it has one.
	SEO *woo.SEOHead
	// Body is the page's content as plain HTML, put in the storefront's
	// mount point (product pages), "" for none.
	Body string `json:"-"`
}

func (h *Head) apply(s woo.SEOHead) {
	h.SEO = &s
	h.Title, h.Description, h.Canonical, h.NoIndex = s.Title, s.Description, s.Canonical, s.NoIndex
	if s.OGImage != "" {
		h.Image = s.OGImage
	}
}

var tags = regexp.MustCompile(`<[^>]+>`)
var spaces = regexp.MustCompile(`\s+`)

// PlainText strips HTML and cuts at max runes on a word boundary.
func PlainText(s string, max int) string {
	t := strings.TrimSpace(spaces.ReplaceAllString(html.UnescapeString(tags.ReplaceAllString(s, " ")), " "))
	r := []rune(t)
	if len(r) <= max {
		return t
	}
	cut := string(r[:max])
	if i := strings.LastIndex(cut, " "); i > max/2 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,.;:") + "…"
}

// PreprodHead is the head of every page of a shop in preprod: its name and
// language, nothing of its content, never indexed.
func PreprodHead(shop, lang string) Head {
	return Head{Title: shop, Lang: lang, NoIndex: true}
}

// Page computes the head of a storefront path.
func (r *Renderer) Page(ctx context.Context, rawPath string) Head {
	u, _ := url.Parse(rawPath)
	path := "/"
	if u != nil && u.Path != "" {
		path = u.Path
	}
	shop := r.woo.Option(ctx, "blogname")
	tagline := r.woo.Option(ctx, "blogdescription")
	app, _ := r.woo.Appearance(ctx, false)
	logo := ""
	if app.Logo != nil {
		logo = app.Logo.Src
	}
	lang := r.woo.PageLang(ctx)
	set := r.woo.SEOSettings(ctx)
	if set.WebsiteName != "" {
		shop = set.WebsiteName
	}
	// pages without an SEO head of their own (contact, cart, account...) are
	// shared with the default sharing image, else the shop's logo
	h := Head{Title: shop, Description: tagline, Canonical: r.publicUI + path, Image: r.woo.SharingImageCopy(ctx, firstOf(set.OGDefaultImage, r.woo.ShareFallbackImage(ctx))), Type: "website", Lang: lang,
		SiteName: shop, TwitterSite: strings.TrimPrefix(set.TwitterSite, "@"), Favicon: strings.TrimSpace(app.Favicon), ThemeColor: strings.TrimSpace(app.Colors.Primary)}
	if src := r.woo.ShopIconSource(ctx); r.woo.APIBase != "" && src != "" {
		sum := sha256.Sum256([]byte(src))
		h.IconBase = strings.TrimRight(r.woo.APIBase, "/") + "/v1/shop/icon/"
		h.IconVersion = "?v=" + hex.EncodeToString(sum[:4])
	}
	for _, l := range r.woo.ShopConfig(ctx).Languages {
		if l != lang && ogLocales[l] != "" {
			h.Locales = append(h.Locales, ogLocales[l])
		}
	}
	org := map[string]any{"@context": "https://schema.org", "@type": "Organization", "name": firstOf(set.CompanyName, shop), "url": r.publicUI + "/"}
	if l := firstOf(set.CompanyLogo, logo); l != "" {
		org["logo"] = l
	}
	if set.CompanyOrPerson == "person" && set.PersonName != "" {
		org = map[string]any{"@context": "https://schema.org", "@type": "Person", "name": set.PersonName, "url": r.publicUI + "/"}
	}
	sameAs := []string{}
	if set.FacebookSite != "" {
		sameAs = append(sameAs, set.FacebookSite)
	}
	if set.TwitterSite != "" {
		sameAs = append(sameAs, "https://x.com/"+set.TwitterSite)
	}
	sameAs = append(sameAs, set.OtherSocialURLs...)
	if len(sameAs) > 0 {
		org["sameAs"] = sameAs
	}
	crumbs := func(items ...[2]string) map[string]any {
		list := []any{}
		for i, it := range items {
			list = append(list, map[string]any{"@type": "ListItem", "position": i + 1, "name": it[0], "item": r.publicUI + it[1]})
		}
		return map[string]any{"@context": "https://schema.org", "@type": "BreadcrumbList", "itemListElement": list}
	}
	pl := r.woo.Permalinks(ctx)
	// another language's bases (/product/… on a shop at /produit/…), or
	// Shopify's (/collections/…, /products/…, /pages/…)
	if to := r.woo.MovedPath(ctx, path); to != "" {
		h.Canonical, h.Redirect = r.publicUI+to, r.publicUI+to
		if u != nil && u.RawQuery != "" {
			h.Redirect += "?" + u.RawQuery
		}
		return h
	}
	kind, ref := pl.RouteKind(path)
	// The WordPress pages and the blog: what no shop page is at (with
	// %product_cat% permalinks, any path may be a product's).
	if slug := strings.Trim(path, "/"); kind == "" || kind == "product" {
		shopPage := false
		if kind == "product" {
			_, err := r.woo.PublicProduct(ctx, ref)
			shopPage = err == nil
		} else if slug == "about" || slug == "terms" {
			_, err := r.woo.PublicPage(ctx, slug)
			shopPage = err == nil
		}
		if !shopPage {
			if c, err := r.woo.ResolveContent(ctx, path); err == nil {
				r.contentPage(ctx, &h, set, c, shop, crumbs)
				if !samePath(c.Path, path) {
					h.Redirect = r.publicUI + c.Path
					if u.RawQuery != "" {
						h.Redirect += "?" + u.RawQuery
					}
				}
				return h
			}
		}
	}
	switch {
	case kind == "home":
		h.apply(r.woo.HomeHead(ctx, set))
		h.JSONLD = []any{org, map[string]any{"@context": "https://schema.org", "@type": "WebSite", "name": shop, "url": r.publicUI + "/",
			"potentialAction": map[string]any{"@type": "SearchAction", "target": r.publicUI + pl.ShopPath() + "?search={search_term_string}", "query-input": "required name=search_term_string"}}}
		h.Body = r.homeBody(ctx, app, firstOf(set.HomeHeading, shop), lang)
	case kind == "shop":
		h.apply(r.woo.ShopHead(ctx, set, pl.ShopPath()))
		if h.Description == "" {
			h.Description = tagline
		}
		r.listing(ctx, &h, path, pageOf(u), firstOf(bodyLabels[lang]["shop"], "Shop"), "", woo.ProductQuery{})
		h.JSONLD = []any{crumbs([2]string{shop, "/"}, [2]string{h.Title, pl.ShopPath()})}
	case kind == "category" || kind == "tag":
		tax := woo.TaxCategory
		if kind == "tag" {
			tax = woo.TaxTag
		}
		t, err := r.woo.TermBySlug(ctx, tax, ref)
		if err != nil {
			h.NoIndex = true
			break
		}
		meta, _ := r.woo.TermSEO(ctx, tax, t.ID)
		h.apply(r.woo.TermHead(ctx, set, tax, t, meta))
		if h.Description == "" {
			h.Description = tagline
		}
		h.JSONLD = []any{crumbs([2]string{shop, "/"}, [2]string{firstOf(meta.BreadcrumbTitle, t.Name), t.Path})}
		q := woo.ProductQuery{Category: t.Slug}
		if kind == "tag" {
			q = woo.ProductQuery{Tag: t.Slug}
		}
		r.listing(ctx, &h, path, pageOf(u), t.Name, t.Description, q)
	case kind == "product":
		p, err := r.woo.PublicProduct(ctx, ref)
		if err != nil {
			h.NoIndex, h.Title = true, titleOf("Not found", shop)
			break
		}
		if p.Slug != ref && p.Path != "" && !samePath(p.Path, path) {
			// reached by a former slug or by its id: its current address
			h.Redirect = r.publicUI + p.Path
			if u.RawQuery != "" {
				h.Redirect += "?" + u.RawQuery
			}
		}
		meta, _ := r.woo.ProductSEO(ctx, p.ID)
		h.apply(r.woo.ProductHead(ctx, set, p, meta))
		h.Type = "product"
		h.JSONLD = []any{r.productLD(ctx, p), r.crumbsFor(ctx, p, shop, meta)}
		h.Body = r.productBody(ctx, p, lang)
		cur := r.woo.Currency(ctx)
		h.Extra = map[string]string{"product:price:amount": fmt.Sprintf("%.2f", p.Price), "product:price:currency": cur,
			"og:price:amount": fmt.Sprintf("%.2f", p.Price), "og:price:currency": cur,
			"product:availability": map[bool]string{true: "in stock", false: "out of stock"}[p.StockStatus != "outofstock"]}
	case strings.Trim(path, "/") == "contact":
		h.Title = titleOf("Contact", shop)
	case strings.Trim(path, "/") == "about" || strings.Trim(path, "/") == "terms":
		slug := strings.Trim(path, "/")
		p, err := r.woo.PublicPage(ctx, slug)
		if err != nil {
			h.NoIndex, h.Title = true, titleOf("Not found", shop)
			break
		}
		title := p.Title
		if title == "" {
			title = map[string]map[string]string{"about": {"fr": "À propos", "ar": "من نحن"}, "terms": {"fr": "Conditions d'utilisation", "ar": "شروط الاستخدام"}}[slug][lang]
		}
		if title == "" {
			title = map[string]string{"about": "About us", "terms": "Terms of service"}[slug]
		}
		h.Title = titleOf(title, shop)
		h.Description = PlainText(p.Content, 160)
		h.Body = contentBody(title, p.Content, "page-content")
	default:
		// account, cart, checkout, admin, assistant...: not for search engines
		h.NoIndex = true
		h.Title = shop
	}
	if h.Description == "" {
		h.Description = h.Title
	}
	return h
}

// samePath compares two paths whatever their trailing slash and encoding.
func samePath(a, b string) bool {
	clean := func(p string) string {
		if d, err := url.PathUnescape(p); err == nil {
			p = d
		}
		return strings.ToLower(strings.Trim(p, "/"))
	}
	return clean(a) == clean(b)
}

// contentPage is the head of a WordPress page, a post, the blog or one of its
// categories.
func (r *Renderer) contentPage(ctx context.Context, h *Head, set woo.SEOSettings, c woo.ContentRoute, shop string, crumbs func(...[2]string) map[string]any) {
	trail := [][2]string{{shop, "/"}}
	if c.Kind != woo.TypePage {
		if nav := r.woo.ContentNav(ctx); nav.Blog != nil {
			trail = append(trail, [2]string{nav.Blog.Title, nav.Blog.Path})
		}
	}
	switch {
	case c.Content != nil:
		meta := c.Content.SEO()
		h.apply(r.woo.ContentHead(ctx, set, *c.Content, meta))
		trail = append(trail, [2]string{firstOf(meta.BreadcrumbTitle, c.Content.Title), c.Path})
		h.Body = contentBody(c.Content.Title, c.Content.Content, "content-page")
		// a page holding a FAQ block: its questions for search engines
		if ld := woo.FAQStructuredData(c.Content.Content); ld != nil {
			h.JSONLD = append(h.JSONLD, ld)
		}
		if c.Kind == woo.TypePost {
			h.Type = "article"
			ld := map[string]any{"@context": "https://schema.org", "@type": "BlogPosting", "headline": c.Content.Title, "description": h.Description,
				"datePublished": c.Content.PublishedAt.Format(time.RFC3339), "dateModified": c.Content.UpdatedAt.Format(time.RFC3339),
				"mainEntityOfPage": h.Canonical, "publisher": map[string]any{"@type": "Organization", "name": firstOf(set.CompanyName, shop)}}
			if h.Image != "" {
				ld["image"] = h.Image
			}
			if c.Content.Author != "" {
				ld["author"] = map[string]any{"@type": "Person", "name": c.Content.Author}
			}
			h.JSONLD = append(h.JSONLD, ld)
			h.Extra = map[string]string{"article:published_time": c.Content.PublishedAt.Format(time.RFC3339), "article:modified_time": c.Content.UpdatedAt.Format(time.RFC3339)}
		}
	case c.Term != nil:
		tax := woo.TaxPostCategory
		if c.Kind == woo.KindOfPostTax(woo.TaxPostTag) {
			tax = woo.TaxPostTag
		}
		meta, _ := r.woo.TermSEO(ctx, tax, c.Term.ID)
		h.apply(r.woo.TermHead(ctx, set, tax, *c.Term, meta))
		trail = append(trail, [2]string{firstOf(meta.BreadcrumbTitle, c.Term.Name), c.Path})
	default:
		h.apply(r.woo.BlogHead(ctx, set))
	}
	if h.Description == "" {
		h.Description = h.Title
	}
	h.JSONLD = append(h.JSONLD, crumbs(trail...))
}

func titleOf(page, shop string) string {
	if shop == "" {
		return page
	}
	return page + " – " + shop
}

func firstOf(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func (r *Renderer) crumbsFor(ctx context.Context, p woo.Product, shop string, meta woo.SEOMeta) map[string]any {
	base := r.publicUI
	list := []any{map[string]any{"@type": "ListItem", "position": 1, "name": shop, "item": base + "/"}}
	if len(p.Categories) > 0 {
		catID := p.Categories[0].ID
		for _, c := range p.Categories {
			if c.ID == meta.PrimaryCategory {
				catID = c.ID
			}
		}
		if t, err := r.woo.Term(ctx, woo.TaxCategory, catID); err == nil {
			name := t.Name
			if tm, err := r.woo.TermSEO(ctx, woo.TaxCategory, t.ID); err == nil && tm.BreadcrumbTitle != "" {
				name = tm.BreadcrumbTitle
			}
			list = append(list, map[string]any{"@type": "ListItem", "position": 2, "name": name, "item": base + t.Path})
		}
	}
	list = append(list, map[string]any{"@type": "ListItem", "position": len(list) + 1, "name": firstOf(meta.BreadcrumbTitle, p.Name), "item": base + p.Path})
	return map[string]any{"@context": "https://schema.org", "@type": "BreadcrumbList", "itemListElement": list}
}

func (r *Renderer) productLD(ctx context.Context, p woo.Product) map[string]any {
	images := []string{}
	for _, img := range p.Images {
		images = append(images, img.Src)
	}
	availability := "https://schema.org/InStock"
	switch p.StockStatus {
	case "outofstock":
		availability = "https://schema.org/OutOfStock"
	case "onbackorder":
		availability = "https://schema.org/BackOrder"
	}
	cur := r.woo.Currency(ctx)
	url := r.publicUI + p.Path
	var offers any = map[string]any{"@type": "Offer", "price": fmt.Sprintf("%.2f", p.Price), "priceCurrency": cur, "availability": availability, "url": url}
	if p.Type == "variable" && p.PriceMin != p.PriceMax {
		offers = map[string]any{"@type": "AggregateOffer", "lowPrice": fmt.Sprintf("%.2f", p.PriceMin), "highPrice": fmt.Sprintf("%.2f", p.PriceMax),
			"priceCurrency": cur, "offerCount": len(p.Variations), "availability": availability}
	}
	ld := map[string]any{"@context": "https://schema.org", "@type": "Product", "name": p.Name, "url": url,
		"description": PlainText(p.ShortDescription+" "+p.Description, 500), "image": images, "offers": offers}
	if p.NoPrice {
		// no price entered: no offer (a 0 price would be wrong in search results)
		delete(ld, "offers")
	}
	if p.SKU != "" {
		ld["sku"] = p.SKU
	}
	if len(p.Categories) > 0 {
		ld["category"] = p.Categories[0].Name
	}
	if p.RatingCount > 0 {
		ld["aggregateRating"] = map[string]any{"@type": "AggregateRating", "ratingValue": fmt.Sprintf("%.2f", p.AverageRating), "reviewCount": p.RatingCount}
	}
	return ld
}

// Social is a network's card.
type Social struct {
	Enabled                   bool
	Title, Description, Image string
}

// SocialOf is the Open Graph and X cards of a head.
func SocialOf(h Head) (Social, Social) {
	og := Social{true, h.Title, h.Description, h.Image}
	tw := og
	if s := h.SEO; s != nil {
		og = Social{s.OpenGraph, s.OGTitle, s.OGDescription, s.OGImage}
		tw = Social{s.Twitter, s.TwitterTitle, s.TwitterDescription, s.TwitterImage}
	}
	return og, tw
}

// ogLocales are Open Graph's locales of the shop's languages.
var ogLocales = map[string]string{"fr": "fr_FR", "en": "en_US", "ar": "ar_AR"}

// imageTypes are the MIME types of the shared images, by extension.
var imageTypes = map[string]string{".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".gif": "image/gif", ".webp": "image/webp"}

func imageType(src string) string {
	u := strings.ToLower(src)
	if i := strings.IndexAny(u, "?#"); i >= 0 {
		u = u[:i]
	}
	if i := strings.LastIndex(u, "."); i >= 0 && !strings.Contains(u[i:], "/") {
		return imageTypes[u[i:]]
	}
	return ""
}

// RenderHead is the HTML of a head.
func RenderHead(h Head) string {
	e := html.EscapeString
	var b strings.Builder
	b.WriteString("<title>" + e(h.Title) + "</title>\n")
	b.WriteString(`<meta name="description" content="` + e(h.Description) + `">` + "\n")
	if !h.NoIndex {
		b.WriteString(`<link rel="canonical" href="` + e(h.Canonical) + `">` + "\n")
	}
	switch {
	case h.SEO != nil:
		b.WriteString(`<meta name="robots" content="` + e(h.SEO.Robots) + `">` + "\n")
	case h.NoIndex:
		b.WriteString(`<meta name="robots" content="noindex,follow">` + "\n")
	default:
		b.WriteString(`<meta name="robots" content="index,follow,max-image-preview:large">` + "\n")
	}
	meta := func(attr, k, v string) {
		if v != "" {
			b.WriteString(`<meta ` + attr + `="` + e(k) + `" content="` + e(v) + `">` + "\n")
		}
	}
	og, tw := SocialOf(h)
	if og.Enabled {
		meta("property", "og:type", h.Type)
		meta("property", "og:title", og.Title)
		meta("property", "og:description", og.Description)
		meta("property", "og:url", h.Canonical)
		meta("property", "og:site_name", h.SiteName)
		if og.Image != "" {
			meta("property", "og:image", og.Image)
			if strings.HasPrefix(og.Image, "https://") {
				meta("property", "og:image:secure_url", og.Image)
			}
			meta("property", "og:image:type", imageType(og.Image))
			meta("property", "og:image:alt", og.Title)
		}
		meta("property", "og:locale", ogLocales[h.Lang])
		for _, l := range h.Locales {
			meta("property", "og:locale:alternate", l)
		}
	}
	if tw.Enabled {
		card := "summary"
		// a large card, but not for the favicon (small, square): its own card
		if tw.Image != "" && tw.Image != h.Favicon {
			card = "summary_large_image"
		}
		meta("name", "twitter:card", card)
		meta("name", "twitter:title", tw.Title)
		meta("name", "twitter:description", tw.Description)
		meta("name", "twitter:image", tw.Image)
		if tw.Image != "" {
			meta("name", "twitter:image:alt", tw.Title)
		}
		site := h.TwitterSite
		if h.SEO != nil && h.SEO.TwitterSite != "" {
			site = h.SEO.TwitterSite
		}
		if site = strings.TrimPrefix(site, "@"); site != "" {
			meta("name", "twitter:site", "@"+site)
		}
	}
	keys := make([]string, 0, len(h.Extra))
	for k := range h.Extra {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		meta("property", k, h.Extra[k])
	}
	for _, ld := range h.JSONLD {
		raw, err := json.Marshal(ld)
		if err != nil {
			continue
		}
		// keep "</script>" out of the JSON
		b.WriteString(`<script type="application/ld+json">` + strings.ReplaceAll(string(raw), "</", `<\/`) + "</script>\n")
	}
	return b.String()
}

const startMarker, endMarker = "<!--cwmerch-seo-start-->", "<!--cwmerch-seo-end-->"

var htmlLang = regexp.MustCompile(`<html([^>]*)\slang="[^"]*"`)

// iconLink and themeColor are the template's favicon / touch icon links and
// theme colour (their value between the two groups).
var (
	iconTag      = regexp.MustCompile(`<link rel="icon"[^>]*>`)
	appleIconTag = regexp.MustCompile(`<link rel="apple-touch-icon"[^>]*>`)
)

var iconLink = regexp.MustCompile(`(<link rel="(?:icon|apple-touch-icon)" href=")[^"]*(")`)
var themeColor = regexp.MustCompile(`(<meta name="theme-color" content=")[^"]*(")`)

// Inject puts the head into the index.html template.
func Inject(template string, h Head) string {
	head := startMarker + "\n" + RenderHead(h) + endMarker
	if i, j := strings.Index(template, startMarker), strings.Index(template, endMarker); i >= 0 && j > i {
		template = template[:i] + head + template[j+len(endMarker):]
	} else {
		template = strings.Replace(template, "</head>", head+"\n</head>", 1)
	}
	e := html.EscapeString
	switch {
	case h.IconBase != "":
		b, v := e(h.IconBase), e(h.IconVersion)
		done := false
		template = iconTag.ReplaceAllStringFunc(template, func(string) string {
			if done {
				return ""
			}
			done = true
			return `<link rel="icon" type="image/png" sizes="48x48" href="` + b + `48` + v + `">` +
				`<link rel="icon" type="image/png" sizes="96x96" href="` + b + `96` + v + `">` +
				`<link rel="icon" type="image/png" sizes="192x192" href="` + b + `192` + v + `">`
		})
		template = appleIconTag.ReplaceAllString(template, `<link rel="apple-touch-icon" sizes="180x180" href="`+b+`180`+v+`">`)
	case h.Favicon != "":
		template = iconLink.ReplaceAllString(template, `${1}`+e(h.Favicon)+`${2}`)
	}
	if h.ThemeColor != "" {
		template = themeColor.ReplaceAllString(template, `${1}`+e(h.ThemeColor)+`${2}`)
	}
	if h.Lang != "" {
		if htmlLang.MatchString(template) {
			template = htmlLang.ReplaceAllString(template, `<html$1 lang="`+h.Lang+`"`)
		} else {
			template = strings.Replace(template, "<html", `<html lang="`+h.Lang+`"`, 1)
		}
		if h.Lang == "ar" && !strings.Contains(template, `dir="rtl"`) {
			template = strings.Replace(template, "<html", `<html dir="rtl"`, 1)
		}
	}
	return injectBody(template, h.Body)
}

// Template is the UI's index.html, fetched from its public URL. It is fetched
// once (concurrent requests share the fetch), then served from memory: when
// it is over a minute old the stale copy is served at once and refreshed in
// the background, and a failed refresh keeps the stale copy. The fetch never
// depends on the request: a visitor or a crawler hanging up doesn't cancel it
// (its result is cached for the next ones). nginx serves /index.html as is
// (never proxied back here), so no loop.
func (r *Renderer) Template(ctx context.Context) (string, error) {
	r.mu.Lock()
	tpl, at, failed := r.template, r.templateAt, r.failedAt
	r.mu.Unlock()
	if tpl != "" {
		if time.Since(at) >= templateFresh && time.Since(failed) >= templateRetry {
			go func() { _, _, _ = r.fetches.Do("index", r.fetchTemplate) }()
		}
		return tpl, nil
	}
	// nothing cached yet: wait for the (shared) fetch, unless the caller goes
	ch := r.fetches.DoChan("index", r.fetchTemplate)
	select {
	case res := <-ch:
		if res.Err != nil {
			return "", res.Err
		}
		return res.Val.(string), nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// fetchTemplate downloads index.html and caches it (or records the failure).
func (r *Renderer) fetchTemplate() (any, error) {
	tpl, err := r.download()
	r.mu.Lock()
	defer r.mu.Unlock()
	if err != nil {
		r.failedAt = time.Now()
		if r.template != "" {
			slog.Warn("seo: index.html refresh failed, serving the cached copy", "error", err)
		}
		return "", err
	}
	r.template, r.templateAt = tpl, time.Now()
	return tpl, nil
}

func (r *Renderer) download() (string, error) {
	if r.uiURL == "" {
		return "", fmt.Errorf("CWMERCH_UI_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.uiURL+"/index.html", nil)
	if err != nil {
		return "", err
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("index.html answered %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

type urlset struct {
	XMLName xml.Name `xml:"urlset"`
	NS      string   `xml:"xmlns,attr"`
	URLs    []sURL   `xml:"url"`
}

type sURL struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod,omitempty"`
}

// Sitemap lists the home, shop, categories, tags, every visible product, the
// WordPress pages and the blog.
func (r *Renderer) Sitemap(ctx context.Context) ([]byte, error) {
	set := urlset{NS: "http://www.sitemaps.org/schemas/sitemap/0.9"}
	seo := r.woo.SEOSettings(ctx)
	pl := r.woo.Permalinks(ctx)
	set.URLs = append(set.URLs, sURL{Loc: r.publicUI + "/"}, sURL{Loc: r.publicUI + pl.ShopPath()})
	for _, p := range r.woo.PageLinks(ctx) {
		set.URLs = append(set.URLs, sURL{Loc: r.publicUI + "/" + p.Slug})
	}
	for _, tax := range []string{woo.TaxCategory, woo.TaxTag} {
		terms, err := r.woo.Terms(ctx, tax)
		if err == nil && tax == woo.TaxCategory {
			terms, err = r.woo.PublicCategories(ctx)
		}
		if err != nil {
			return nil, err
		}
		for _, t := range terms {
			meta, _ := r.woo.TermSEO(ctx, tax, t.ID)
			if t.Count > 0 && t.Path != "" && woo.TermIndexable(seo, tax, meta) {
				set.URLs = append(set.URLs, sURL{Loc: r.publicUI + t.Path})
			}
		}
	}
	for page := 1; page <= 500; page++ {
		res, err := r.woo.Products(ctx, woo.ProductQuery{Public: true, Page: page, PerPage: 100, OrderBy: "id"})
		if err != nil {
			return nil, err
		}
		ids := make([]uint64, len(res.Items))
		for i, p := range res.Items {
			ids[i] = p.ID
		}
		metas, err := r.woo.ProductsSEO(ctx, ids)
		if err != nil {
			return nil, err
		}
		for _, p := range res.Items {
			if !woo.ProductIndexable(seo, p, metas[p.ID]) {
				continue
			}
			set.URLs = append(set.URLs, sURL{Loc: r.publicUI + p.Path, LastMod: p.UpdatedAt.Format("2006-01-02")})
		}
		if page >= res.TotalPages {
			break
		}
	}
	contents, err := r.woo.PublicContents(ctx)
	if err != nil {
		return nil, err
	}
	if nav := r.woo.ContentNav(ctx); nav.Blog != nil {
		set.URLs = append(set.URLs, sURL{Loc: r.publicUI + nav.Blog.Path})
		for _, tax := range []string{woo.TaxPostCategory, woo.TaxPostTag} {
			terms, err := r.woo.BlogTerms(ctx, tax)
			if err != nil {
				return nil, err
			}
			for _, t := range terms {
				meta, _ := r.woo.TermSEO(ctx, tax, t.ID)
				if r.woo.ContentIndexable(ctx, "tax-"+tax, meta) {
					set.URLs = append(set.URLs, sURL{Loc: r.publicUI + t.Path})
				}
			}
		}
	}
	for _, c := range contents {
		if r.woo.ContentIndexable(ctx, c.Type, c.SEO()) {
			set.URLs = append(set.URLs, sURL{Loc: r.publicUI + c.Path, LastMod: c.UpdatedAt.Format("2006-01-02")})
		}
	}
	out, err := xml.MarshalIndent(set, "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), out...), nil
}

// CachedSitemap is the sitemap, built at most every sitemapFresh: an older
// one is answered at once while a newer one is built in the background; only
// the very first request (none built yet: see WarmSitemap) waits for it.
func (r *Renderer) CachedSitemap(ctx context.Context) ([]byte, error) {
	r.sitemapMu.Lock()
	out, at := r.sitemap, r.sitemapAt
	r.sitemapMu.Unlock()
	if out != nil {
		if time.Since(at) > sitemapFresh {
			go func() { _, _ = r.buildSitemap() }()
		}
		return out, nil
	}
	return r.buildSitemap()
}

// WarmSitemap builds the sitemap in the background (at startup), so that a
// crawler's first request doesn't wait for it.
func (r *Renderer) WarmSitemap() {
	go func() {
		if _, err := r.buildSitemap(); err != nil {
			slog.Warn("sitemap not built at startup", "error", err)
		}
	}()
}

// buildSitemap builds and keeps the sitemap, once at a time.
func (r *Renderer) buildSitemap() ([]byte, error) {
	v, err, _ := r.fetches.Do("sitemap", func() (any, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		out, err := r.Sitemap(ctx)
		if err != nil {
			return nil, err
		}
		r.sitemapMu.Lock()
		r.sitemap, r.sitemapAt = out, time.Now()
		r.sitemapMu.Unlock()
		return out, nil
	})
	if err != nil {
		return nil, err
	}
	return v.([]byte), nil
}

// Robots is robots.txt.
func (r *Renderer) Robots() string {
	return strings.Join([]string{"User-agent: *", "Disallow: /admin", "Disallow: /my-account", "Disallow: /cart", "Disallow: /checkout",
		"Disallow: /assistant", "Allow: /", "", "Sitemap: " + r.publicUI + "/sitemap.xml", ""}, "\n")
}

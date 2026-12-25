package seo

import (
	"bytes"
	"context"
	"html"
	"strconv"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"

	"cwmerch-api/internal/woo"
)

// md renders the home sections' Markdown like the storefront (react-markdown
// with remark-gfm): GFM, raw HTML left out.
var md = goldmark.New(goldmark.WithExtensions(extension.GFM))

// markdownHTML is a Markdown text as balanced HTML ("" when empty).
func markdownHTML(s string) string {
	if strings.TrimSpace(s) == "" {
		return ""
	}
	var b bytes.Buffer
	if err := md.Convert([]byte(s), &b); err != nil {
		return html.EscapeString(s)
	}
	return balancedHTML(b.String())
}

// homeTitles are the default titles of the home sections that show one
// (the storefront's home.section.*), per language.
var homeTitles = map[string]map[string]string{
	"en": {"categories": "Shop by category", "featured": "Featured products", "latest": "New arrivals", "onSale": "On sale", "bestSellers": "Best sellers"},
	"fr": {"categories": "Nos catégories", "featured": "Produits vedettes", "latest": "Nouveautés", "onSale": "Promotions", "bestSellers": "Meilleures ventes"},
	"ar": {"categories": "تسوّق حسب التصنيف", "featured": "منتجات مميّزة", "latest": "وصل حديثًا", "onSale": "تخفيضات", "bestSellers": "الأكثر مبيعًا"},
}

// homeProductQueries are the product sections' queries (Home.jsx QUERY).
var homeProductQueries = map[string]woo.ProductQuery{
	"featured":    {Featured: true},
	"latest":      {OrderBy: "date"},
	"onSale":      {OnSale: true},
	"bestSellers": {OrderBy: "popularity"},
}

// homeBody is the home page's content as plain HTML - the banner's texts,
// then each home section in order (texts, features, categories and products
// as links, testimonials, FAQ) - put in index.html's mount point so that
// search engines read it without running the storefront, which replaces it
// when it starts.
func (r *Renderer) homeBody(ctx context.Context, app woo.Appearance, heading, lang string) string {
	titles := homeTitles[lang]
	if titles == nil {
		titles = homeTitles["en"]
	}
	e := html.EscapeString
	var b strings.Builder
	b.WriteString(`<main class="home cwmerch-prerender"><h1 class="sr-only">` + e(heading) + `</h1>`)
	slide := func(s woo.Slide) {
		if strings.TrimSpace(s.Title) == "" && strings.TrimSpace(s.Subtitle) == "" {
			return
		}
		b.WriteString(`<section class="hero-slide">`)
		if s.Title != "" {
			b.WriteString(`<h2>` + e(s.Title) + `</h2>`)
		}
		if s.Subtitle != "" {
			b.WriteString(`<p>` + e(s.Subtitle) + `</p>`)
		}
		if s.ButtonText != "" && s.ButtonLink != "" {
			b.WriteString(`<a class="btn btn-primary" href="` + e(s.ButtonLink) + `">` + e(s.ButtonText) + `</a>`)
		}
		b.WriteString(`</section>`)
	}
	if app.Banner.Enabled {
		for _, s := range app.Banner.Slides {
			slide(s)
		}
	}
	r.woo.WithHomeFAQ(ctx, &app)
	var cats []woo.Term
	catsLoaded := false
	for _, sec := range app.HomeSections {
		var s strings.Builder
		title := strings.TrimSpace(sec.Title)
		if title == "" {
			title = titles[sec.Type]
		}
		heading := func(t string) {
			if t != "" && !sec.HideTitle {
				s.WriteString(`<h2 class="section-title">` + e(t) + `</h2>`)
			}
		}
		switch sec.Type {
		case "text":
			heading(title)
			if c := markdownHTML(sec.Content); c != "" {
				s.WriteString(`<div class="markdown">` + c + `</div>`)
			}
		case "imageText":
			if sec.Image != "" {
				s.WriteString(`<img src="` + e(sec.Image) + `" alt="` + e(title) + `">`)
			}
			heading(title)
			if c := markdownHTML(sec.Content); c != "" {
				s.WriteString(`<div class="markdown">` + c + `</div>`)
			}
			if sec.ButtonText != "" && sec.ButtonLink != "" {
				s.WriteString(`<a class="btn btn-primary" href="` + e(sec.ButtonLink) + `">` + e(sec.ButtonText) + `</a>`)
			}
		case "features":
			heading(title)
			if len(sec.Items) > 0 {
				s.WriteString(`<ul class="features-grid">`)
				for _, it := range sec.Items {
					s.WriteString(`<li class="feature">`)
					if it.Link != "" {
						s.WriteString(`<a href="` + e(it.Link) + `">`)
					}
					if it.Title != "" {
						s.WriteString(`<strong class="feature-title">` + e(it.Title) + `</strong> `)
					}
					if it.Text != "" {
						s.WriteString(`<span class="feature-text">` + e(it.Text) + `</span>`)
					}
					if it.Link != "" {
						s.WriteString(`</a>`)
					}
					s.WriteString(`</li>`)
				}
				s.WriteString(`</ul>`)
			}
		case "banner":
			if sec.Slide != nil {
				slide(*sec.Slide)
			}
		case "categories":
			if !catsLoaded {
				cats, _ = r.woo.PublicCategories(ctx)
				catsLoaded = true
			}
			list := chosenCategories(cats, sec.Categories, sec.Limit)
			if len(list) == 0 {
				continue
			}
			heading(title)
			s.WriteString(`<ul class="category-grid">`)
			for _, c := range list {
				s.WriteString(`<li class="category-card"><a href="` + e(c.Path) + `">` + e(c.Name) + `</a></li>`)
			}
			s.WriteString(`</ul>`)
		case "featured", "latest", "onSale", "bestSellers", "category":
			q, limit := homeProductQueries[sec.Type], min(100, sec.Limit)
			if limit <= 0 {
				limit = 8
			}
			if sec.Type == "category" {
				if sec.Category == "" {
					continue
				}
				q = woo.ProductQuery{Category: sec.Category, OrderBy: sec.OrderBy}
				if sec.InStock {
					q.StockStatus = "instock"
				}
				if limit = min(48, sec.Limit); limit <= 0 {
					limit = 4
				}
				if strings.TrimSpace(sec.Title) == "" {
					if id, _ := strconv.ParseUint(sec.Category, 10, 64); id != 0 {
						if t, err := r.woo.Term(ctx, woo.TaxCategory, id); err == nil {
							title = t.Name
						}
					}
				}
			}
			q.Page, q.PerPage, q.Public = 1, limit, true
			res, err := r.woo.Products(ctx, q)
			if err != nil || len(res.Items) == 0 {
				continue
			}
			heading(title)
			s.WriteString(`<ul class="product-grid">`)
			for _, p := range res.Items {
				if p.Path != "" {
					s.WriteString(`<li class="product-card"><a href="` + e(p.Path) + `">` + e(p.Name) + `</a></li>`)
				}
			}
			s.WriteString(`</ul>`)
		case "testimonials":
			limit := min(48, sec.Limit)
			if limit <= 0 {
				limit = 5
			}
			res, err := r.woo.DisplayedTestimonials(ctx, 1, limit)
			if err != nil || len(res.Items) == 0 {
				continue
			}
			heading(title)
			for _, t := range res.Items {
				s.WriteString(`<blockquote class="testimonial"><p>` + strings.ReplaceAll(e(t.Text), "\n", "<br>") + `</p>`)
				if t.Author != "" {
					s.WriteString(`<footer class="testimonial-author">` + e(t.Author) + `</footer>`)
				}
				s.WriteString(`</blockquote>`)
			}
		case "faq":
			if sec.FAQ == nil || len(sec.FAQ.Items) == 0 {
				continue
			}
			heading(firstOf(sec.Title, sec.FAQ.Title))
			if c := markdownHTML(sec.Content); c != "" {
				s.WriteString(`<div class="markdown">` + c + `</div>`)
			}
			s.WriteString(`<div class="cwmerch-faq">`)
			for _, it := range sec.FAQ.Items {
				s.WriteString(`<details class="cwmerch-faq-item"><summary class="cwmerch-faq-question">` + e(it.Question) +
					`</summary><div class="cwmerch-faq-answer">` + balancedHTML(it.Answer) + `</div></details>`)
			}
			s.WriteString(`</div>`)
		}
		if s.Len() > 0 {
			b.WriteString(`<section class="home-section section-` + e(sec.Type) + `">` + s.String() + `</section>`)
		}
	}
	b.WriteString(`</main>`)
	return b.String()
}

// chosenCategories are a "categories" section's categories: the chosen ones
// in their order, else the first limit top-level ones (Home.jsx).
func chosenCategories(cats []woo.Term, chosen []string, limit int) []woo.Term {
	out := []woo.Term{}
	for _, id := range chosen {
		for _, c := range cats {
			if strconv.FormatUint(c.ID, 10) == strings.TrimSpace(id) {
				out = append(out, c)
				break
			}
		}
	}
	if len(out) > 0 {
		return out
	}
	if limit <= 0 {
		limit = 8
	}
	for _, c := range cats {
		if c.Parent == 0 && c.Slug != "uncategorized" && len(out) < limit {
			out = append(out, c)
		}
	}
	return out
}

// contentBody is a WordPress page's or post's content as plain HTML (title,
// then its text).
func contentBody(title, content, class string) string {
	c := balancedHTML(content)
	if strings.TrimSpace(title) == "" && c == "" {
		return ""
	}
	return `<main class="container ` + class + ` cwmerch-prerender"><h1>` + html.EscapeString(title) + `</h1><div class="content">` + c + `</div></main>`
}

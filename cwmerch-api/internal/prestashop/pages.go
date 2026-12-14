package prestashop

import (
	"context"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strings"
	"time"

	"cwmerch-api/internal/shopify"
)

// The pages (ps_cms: "Livraison", "Mentions légales"...) and the blog posts.
// PrestaShop has no blog of its own: the posts come from the blog module
// installed, found by its tables (smartblog, ph_simpleblog, prestablog,
// ybc_blog, everpsblog); the columns each version has are looked up, so a
// column missing in a version is left empty instead of failing.

// blogModule is how a blog module stores its posts.
type blogModule struct {
	name, post, lang, id string
	// candidates for each field, the first existing column wins
	title, content, excerpt, slug, metaTitle, metaDesc, active, date []string
	// image: the cover's address from the post's id and its image column
	// ("" = none)
	imageCol string
	image    func(base string, id int64, col string) string
	// category: the post's category column and its names' table
	catCol, catLang, catID, catName string
}

var blogModules = []blogModule{
	{name: "smartblog", post: "smart_blog_post", lang: "smart_blog_post_lang", id: "id_smart_blog_post",
		title: []string{"meta_title", "title"}, content: []string{"content"}, excerpt: []string{"short_description"},
		slug: []string{"link_rewrite"}, metaTitle: []string{"meta_title"}, metaDesc: []string{"meta_description"},
		active: []string{"active"}, date: []string{"created", "date_add"},
		image: func(base string, id int64, _ string) string {
			return fmt.Sprintf("%s/modules/smartblog/images/%d.jpg", base, id)
		},
		catCol: "id_category", catLang: "smart_blog_category_lang", catID: "id_smart_blog_category", catName: "meta_title"},
	{name: "ph_simpleblog", post: "simpleblog_post", lang: "simpleblog_post_lang", id: "id_simpleblog_post",
		title: []string{"title", "meta_title"}, content: []string{"content"}, excerpt: []string{"short_content"},
		slug: []string{"link_rewrite"}, metaTitle: []string{"meta_title"}, metaDesc: []string{"meta_description"},
		active: []string{"active"}, date: []string{"date_add"}, imageCol: "cover",
		image: func(base string, id int64, ext string) string {
			if ext == "" {
				return ""
			}
			return fmt.Sprintf("%s/modules/ph_simpleblog/covers/%d.%s", base, id, ext)
		},
		catCol: "id_simpleblog_category", catLang: "simpleblog_category_lang", catID: "id_simpleblog_category", catName: "name"},
	{name: "prestablog", post: "prestablog_news", lang: "prestablog_news_lang", id: "id_prestablog_news",
		title: []string{"title"}, content: []string{"content"}, excerpt: []string{"paragraph"},
		slug: []string{"link_rewrite"}, metaTitle: []string{"meta_title"}, metaDesc: []string{"meta_description"},
		active: []string{"actif"}, date: []string{"date"}},
	{name: "ybc_blog", post: "ybc_blog_post", lang: "ybc_blog_post_lang", id: "id_post",
		title: []string{"title"}, content: []string{"description", "content"}, excerpt: []string{"short_description"},
		slug: []string{"url_alias", "link_rewrite"}, metaTitle: []string{"meta_title"}, metaDesc: []string{"meta_description"},
		active: []string{"enabled", "active"}, date: []string{"datetime_added", "datetime_active", "date_add"}, imageCol: "image",
		image: func(base string, _ int64, file string) string {
			if file == "" {
				return ""
			}
			return base + "/img/ybc_blog/post/" + file
		}},
	{name: "everpsblog", post: "ever_blog_post", lang: "ever_blog_post_lang", id: "id_ever_post",
		title: []string{"title"}, content: []string{"content"}, excerpt: []string{"excerpt"},
		slug: []string{"link_rewrite"}, metaTitle: []string{"meta_title"}, metaDesc: []string{"meta_description"},
		active: []string{"active"}, date: []string{"date_add"}},
}

// PageSourceID is an imported page's or post's source mark.
func (r *Reader) PageSourceID(kind string, id int64) string {
	return fmt.Sprintf("prestashop:%s#%s%d", r.Label(), kind, id)
}

// columns are a table's columns (lower case), nil when it doesn't exist.
func (r *Reader) columns(ctx context.Context, table string) map[string]bool {
	rows, err := r.db.QueryContext(ctx, `SELECT LOWER(COLUMN_NAME) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ?`,
		r.conn.Prefix+table)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out map[string]bool
	for rows.Next() {
		var c string
		if rows.Scan(&c) == nil {
			if out == nil {
				out = map[string]bool{}
			}
			out[c] = true
		}
	}
	return out
}

// pick is the first existing column as an expression (” when none).
func pick(alias string, cols map[string]bool, candidates []string) string {
	for _, c := range candidates {
		if cols[c] {
			return "COALESCE(CAST(" + alias + ".`" + c + "` AS CHAR), '')"
		}
	}
	return "''"
}

// blogTables is a blog module installed, with its tables' columns.
type blogTables struct {
	m          blogModule
	post, lang map[string]bool
}

// blogs are the blog modules installed, with their tables' columns.
func (r *Reader) blogs(ctx context.Context) []blogTables {
	out := []blogTables{}
	for _, m := range blogModules {
		post, lang := r.columns(ctx, m.post), r.columns(ctx, m.lang)
		if post != nil && lang != nil && post[m.id] && lang[m.id] {
			out = append(out, blogTables{m, post, lang})
		}
	}
	return out
}

// Blogs names the blog modules found (for the connection test).
func (r *Reader) Blogs(ctx context.Context) []string {
	names := []string{}
	for _, b := range r.blogs(ctx) {
		names = append(names, b.m.name)
	}
	return names
}

// PageCount is the number of pages and blog posts.
func (r *Reader) PageCount(ctx context.Context) int64 {
	var n int64
	_ = r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+r.t("cms_shop")+` WHERE id_shop = ?`, r.shop).Scan(&n)
	for _, b := range r.blogs(ctx) {
		var c int64
		if r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+r.t(b.m.post)).Scan(&c) == nil {
			n += c
		}
	}
	return n
}

// srcAttrRe finds the relative addresses of the HTML's images and links.
var srcAttrRe = regexp.MustCompile(`(?i)(\b(?:src|href)\s*=\s*["'])([^"':#?][^"']*)(["'])`)

// absolute makes the HTML's relative image and link addresses absolute (on
// the shop's address), so the images can be downloaded.
func (r *Reader) absolute(h string) string {
	base := strings.TrimRight(r.conn.ImagesURL, "/")
	if base == "" {
		return h
	}
	b, err := url.Parse(base + "/")
	if err != nil {
		return h
	}
	return srcAttrRe.ReplaceAllStringFunc(h, func(m string) string {
		p := srcAttrRe.FindStringSubmatch(m)
		v := strings.TrimSpace(p[2])
		if strings.Contains(v, "://") || strings.HasPrefix(v, "//") || strings.HasPrefix(strings.ToLower(v), "mailto:") ||
			strings.HasPrefix(strings.ToLower(v), "tel:") || strings.HasPrefix(strings.ToLower(v), "data:") {
			return m
		}
		ref, err := url.Parse(v)
		if err != nil {
			return m
		}
		return p[1] + b.ResolveReference(ref).String() + p[3]
	})
}

// Pages streams the CMS pages, then each blog module's posts.
func (r *Reader) Pages(ctx context.Context, fn func(shopify.Page) error) error {
	if err := r.cmsPages(ctx, fn); err != nil {
		return err
	}
	for _, b := range r.blogs(ctx) {
		if err := r.blogPosts(ctx, b.m, b.post, b.lang, fn); err != nil {
			return fmt.Errorf("%s: %w", b.m.name, err)
		}
	}
	return nil
}

func (r *Reader) cmsPages(ctx context.Context, fn func(shopify.Page) error) error {
	lang := r.columns(ctx, "cms_lang")
	if lang == nil {
		return nil
	}
	shopFilter := ""
	args := []any{r.shop, r.lang}
	if lang["id_shop"] {
		shopFilter = " AND cl.id_shop = ?"
		args = append(args, r.shop)
	}
	rows, err := r.db.QueryContext(ctx, `SELECT c.id_cms, COALESCE(c.active, 0), COALESCE(c.position, 0), `+pick("cl", lang, []string{"meta_title"})+`,
		`+pick("cl", lang, []string{"head_seo_title"})+`, `+pick("cl", lang, []string{"meta_description"})+`, `+pick("cl", lang, []string{"content"})+`,
		`+pick("cl", lang, []string{"link_rewrite"})+`
		FROM `+r.t("cms")+` c JOIN `+r.t("cms_shop")+` cs ON cs.id_cms = c.id_cms AND cs.id_shop = ?
		JOIN `+r.t("cms_lang")+` cl ON cl.id_cms = c.id_cms AND cl.id_lang = ?`+shopFilter+`
		ORDER BY c.position, c.id_cms`, args...)
	if err != nil {
		return err
	}
	list := []shopify.Page{}
	for rows.Next() {
		var id int64
		var active bool
		var position int
		var title, seoTitle, desc, content, slug string
		if err := rows.Scan(&id, &active, &position, &title, &seoTitle, &desc, &content, &slug); err != nil {
			rows.Close()
			return err
		}
		list = append(list, shopify.Page{SourceID: r.PageSourceID("cms", id), Type: "page", Title: strings.TrimSpace(title), Slug: slug,
			HTML: r.absolute(content), Published: active, SEOTitle: seoTitle, SEODescription: desc, MenuOrder: position})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, p := range list {
		if p.Title == "" {
			continue
		}
		if err := fn(p); err != nil {
			return err
		}
	}
	return nil
}

func (r *Reader) blogPosts(ctx context.Context, m blogModule, post, lang map[string]bool, fn func(shopify.Page) error) error {
	args := []any{r.lang}
	shopFilter := ""
	if lang["id_shop"] {
		shopFilter = " AND l.id_shop = ?"
		args = append(args, r.shop)
	}
	active := pick("p", post, m.active)
	if active == "''" {
		active = pick("l", lang, m.active)
	}
	date := pick("p", post, m.date)
	if date == "''" {
		date = pick("l", lang, m.date)
	}
	image := "''"
	if m.imageCol != "" {
		image = pick("p", post, []string{m.imageCol})
	}
	category := "''"
	if m.catCol != "" && post[m.catCol] {
		if cl := r.columns(ctx, m.catLang); cl != nil && cl[m.catID] && cl[m.catName] {
			category = `COALESCE((SELECT cl.` + "`" + m.catName + "`" + ` FROM ` + r.t(m.catLang) + ` cl WHERE cl.` + "`" + m.catID + "`" + ` = p.` + "`" + m.catCol + "`" +
				` AND cl.id_lang = ? LIMIT 1), '')`
			args = append([]any{r.lang}, args...)
		}
	}
	q := `SELECT p.` + "`" + m.id + "`" + `, ` + active + `, ` + date + `, ` + image + `, ` + category + `, ` + pick("l", lang, m.title) + `, ` +
		pick("l", lang, m.content) + `, ` + pick("l", lang, m.excerpt) + `, ` + pick("l", lang, m.slug) + `, ` + pick("l", lang, m.metaTitle) + `, ` +
		pick("l", lang, m.metaDesc) + `
		FROM ` + r.t(m.post) + ` p JOIN ` + r.t(m.lang) + ` l ON l.` + "`" + m.id + "`" + ` = p.` + "`" + m.id + "`" + ` AND l.id_lang = ?` + shopFilter + `
		ORDER BY p.` + "`" + m.id + "`"
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return err
	}
	loc := r.location(ctx)
	base := strings.TrimRight(r.conn.ImagesURL, "/")
	list := []shopify.Page{}
	for rows.Next() {
		var id int64
		var act, date, img, cat, title, content, excerpt, slug, metaTitle, metaDesc string
		if err := rows.Scan(&id, &act, &date, &img, &cat, &title, &content, &excerpt, &slug, &metaTitle, &metaDesc); err != nil {
			rows.Close()
			return err
		}
		p := shopify.Page{SourceID: r.PageSourceID(m.name, id), Type: "post", Title: strings.TrimSpace(title), Slug: slug,
			HTML: r.absolute(content), Excerpt: stripTags(excerpt), Published: act == "1" || act == "", SEODescription: metaDesc}
		if metaTitle != "" && metaTitle != p.Title {
			p.SEOTitle = metaTitle
		}
		if t, ok := localDate(date, loc); ok {
			p.PublishedAt = &t
		} else if t, err := time.ParseInLocation("2006-01-02", date, loc); err == nil {
			t = t.UTC()
			p.PublishedAt = &t
		}
		if m.image != nil && base != "" {
			p.Image = m.image(base, id, img)
		}
		if cat = strings.TrimSpace(cat); cat != "" {
			p.Categories = []string{cat}
		}
		list = append(list, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, p := range list {
		if p.Title == "" {
			continue
		}
		if err := fn(p); err != nil {
			return err
		}
	}
	return nil
}

var tagRe = regexp.MustCompile(`<[^>]*>`)

// stripTags is an excerpt's text (WordPress' excerpts are plain text).
func stripTags(h string) string {
	return strings.Join(strings.Fields(html.UnescapeString(tagRe.ReplaceAllString(h, " "))), " ")
}

package prestashop

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"cwmerch-api/internal/shopify"
	"cwmerch-api/internal/woo"
)

// Theme is what cwmerch's appearance can take from a PrestaShop shop, read
// from its database only (only the files are downloaded).
type Theme struct {
	Name    string `json:"name"`
	Theme   string `json:"theme,omitempty"` // PrestaShop's theme name
	Logo    string `json:"logo,omitempty"`
	Favicon string `json:"favicon,omitempty"`
	// Primary and Secondary are colours a theme or module keeps in the
	// configuration (PrestaShop's Classic theme keeps none: its colours are
	// in its CSS files, left alone)
	Primary         string       `json:"primary,omitempty"`
	Secondary       string       `json:"secondary,omitempty"`
	Slides          []ThemeSlide `json:"slides"`
	HomeTitle       string       `json:"homeTitle,omitempty"`
	HomeDescription string       `json:"homeDescription,omitempty"`
}

// ThemeSlide is a slide of the home slider (ps_imageslider / homeslider).
type ThemeSlide struct {
	Image string `json:"image"`
	Title string `json:"title,omitempty"`
	Text  string `json:"text,omitempty"`
	Link  string `json:"link,omitempty"`
}

// factoryColors are PrestaShop's own defaults, not a shop's choice: the
// mails' colour, the reassurance module's icons, the back office's
// notifications.
var factoryColors = map[string]string{"PS_MAIL_COLOR": "#db3484", "PSR_ICON_COLOR": "#f19d76", "PSR_TEXT_COLOR": "#000000"}

var hexColorRe = regexp.MustCompile(`^#?([0-9a-fA-F]{6}|[0-9a-fA-F]{3})$`)

// asColor is "#rrggbb", "" when v isn't a colour.
func asColor(v string) string {
	v = strings.TrimSpace(v)
	m := hexColorRe.FindStringSubmatch(v)
	if m == nil {
		return ""
	}
	h := strings.ToLower(m[1])
	if len(h) == 3 {
		h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
	}
	return "#" + h
}

// colorful tells a colour that may be a brand's (not white, black or grey).
func colorful(c string) bool {
	var r, g, b int
	if _, err := fmt.Sscanf(c, "#%02x%02x%02x", &r, &g, &b); err != nil {
		return false
	}
	hi, lo := max(r, g, b), min(r, g, b)
	return hi-lo >= 40 && hi >= 50
}

var textTags = regexp.MustCompile(`<[^>]+>`)

func plain(s string) string {
	return strings.TrimSpace(strings.Join(strings.Fields(textTags.ReplaceAllString(s, " ")), " "))
}

// Theme reads the shop's look.
func (r *Reader) Theme(ctx context.Context) Theme {
	th := Theme{Name: r.config(ctx, "PS_SHOP_NAME"), Slides: []ThemeSlide{}}
	_ = r.db.QueryRowContext(ctx, `SELECT COALESCE(theme_name, '') FROM `+r.t("shop")+` WHERE id_shop = ?`, r.shop).Scan(&th.Theme)
	if r.conn.ImagesURL != "" {
		if v := strings.TrimSpace(r.config(ctx, "PS_LOGO")); v != "" {
			th.Logo = r.conn.ImagesURL + "/img/" + v
		}
		if v := strings.TrimSpace(r.config(ctx, "PS_FAVICON")); v != "" {
			th.Favicon = r.conn.ImagesURL + "/img/" + v
		}
	}
	th.Primary, th.Secondary = r.configColors(ctx)
	th.Slides = r.slides(ctx)
	_ = r.db.QueryRowContext(ctx, `SELECT COALESCE(ml.title, ''), COALESCE(ml.description, '') FROM `+r.t("meta")+` m
		JOIN `+r.t("meta_lang")+` ml ON ml.id_meta = m.id_meta AND ml.id_lang = ? AND ml.id_shop = ?
		WHERE m.page = 'index' LIMIT 1`, r.lang, r.shop).Scan(&th.HomeTitle, &th.HomeDescription)
	return th
}

// configColors are the colours a theme or module keeps in the configuration
// (keys naming a colour), the primary / main / theme ones first.
func (r *Reader) configColors(ctx context.Context) (string, string) {
	rows, err := r.db.QueryContext(ctx, `SELECT UPPER(name), COALESCE(value, '') FROM `+r.t("configuration")+`
		WHERE (UPPER(name) LIKE '%COLOR%' OR UPPER(name) LIKE '%COLOUR%') AND (id_shop IS NULL OR id_shop = 0 OR id_shop = ?)`, r.shop)
	if err != nil {
		return "", ""
	}
	defer rows.Close()
	type cand struct {
		name, color string
		rank        int
	}
	list := []cand{}
	for rows.Next() {
		var name, value string
		if rows.Scan(&name, &value) != nil {
			continue
		}
		c := asColor(value)
		if c == "" || !colorful(c) || factoryColors[name] == c || strings.HasSuffix(name, "FAVICONBO") ||
			strings.Contains(name, "BACKGROUND") || strings.Contains(name, "BG") || strings.Contains(name, "TEXT") {
			continue
		}
		rank := 2
		switch {
		case strings.Contains(name, "PRIMARY") || strings.Contains(name, "MAIN") || strings.Contains(name, "THEME"):
			rank = 0
		case name == "PS_MAIL_COLOR": // the shop's colour, chosen for its mails
			rank = 0
		case strings.Contains(name, "SECOND") || strings.Contains(name, "ACCENT") || strings.Contains(name, "LINK") || strings.Contains(name, "BUTTON"):
			rank = 1
		}
		list = append(list, cand{name, c, rank})
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].rank != list[j].rank {
			return list[i].rank < list[j].rank
		}
		return list[i].name < list[j].name
	})
	primary, secondary := "", ""
	for _, c := range list {
		switch {
		case primary == "":
			primary = c.color
		case secondary == "" && c.color != primary:
			secondary = c.color
		}
	}
	return primary, secondary
}

// slides are the active slides of the home slider (PrestaShop 1.7+'s
// ps_imageslider, 1.6's homeslider: the same tables, another folder).
func (r *Reader) slides(ctx context.Context) []ThemeSlide {
	out := []ThemeSlide{}
	if r.conn.ImagesURL == "" {
		return out
	}
	module := "ps_imageslider"
	var n int
	if r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+r.t("module")+` WHERE name = 'ps_imageslider'`).Scan(&n) == nil && n == 0 {
		module = "homeslider"
	}
	rows, err := r.db.QueryContext(ctx, `SELECT COALESCE(l.image, ''), COALESCE(l.title, ''), COALESCE(NULLIF(l.description, ''), l.legend, ''), COALESCE(l.url, '')
		FROM `+r.t("homeslider")+` h JOIN `+r.t("homeslider_slides")+` s ON s.id_homeslider_slides = h.id_homeslider_slides
		JOIN `+r.t("homeslider_slides_lang")+` l ON l.id_homeslider_slides = s.id_homeslider_slides AND l.id_lang = ?
		WHERE h.id_shop = ? AND s.active = 1 ORDER BY s.position, s.id_homeslider_slides`, r.lang, r.shop)
	if err != nil {
		return out // no slider module
	}
	defer rows.Close()
	for rows.Next() {
		var sl ThemeSlide
		if rows.Scan(&sl.Image, &sl.Title, &sl.Text, &sl.Link) != nil || strings.TrimSpace(sl.Image) == "" {
			continue
		}
		if !strings.HasPrefix(sl.Image, "http://") && !strings.HasPrefix(sl.Image, "https://") {
			sl.Image = r.conn.ImagesURL + "/modules/" + module + "/images/" + strings.TrimLeft(sl.Image, "/")
		}
		sl.Text = plain(sl.Text)
		out = append(out, sl)
	}
	return out
}

// ImportTheme brings the look into cwmerch's appearance (and the home's SEO
// title and description): each part only where cwmerch has none of its own,
// or everywhere with "update existing". The images are copied into the
// database.
func (r *Reader) ImportTheme(ctx context.Context, s *shopify.Service, opts shopify.Options, by uint64) {
	th := r.Theme(ctx)
	st := s.Step("theme", 6)
	a, err := s.Woo.CurrentAppearance(ctx)
	if err != nil {
		s.Count(st, "failed", err, "appearance")
		return
	}
	over := opts.UpdateExisting
	img := func(src, alt string) (woo.Image, bool) {
		im, err := s.Woo.ImportImage(ctx, s.Importer, src, alt, by)
		if err != nil {
			s.Warn(fmt.Sprintf("theme: %s: %v", src, err))
			return woo.Image{}, false
		}
		return im, true
	}
	changed := false
	part := func(what string, done bool) {
		if done {
			changed = true
			s.Count(st, "updated", nil, what)
		} else {
			s.Count(st, "skipped", nil, what)
		}
	}
	// the name
	part("name", th.Name != "" && (over || strings.TrimSpace(a.Name) == "") && func() bool { a.Name = th.Name; return true }())
	// the logo
	part("logo", th.Logo != "" && (over || a.Logo == nil || strings.TrimSpace(a.Logo.Src) == "") && func() bool {
		im, ok := img(th.Logo, th.Name)
		if ok {
			a.Logo = &im
		}
		return ok
	}())
	// the favicon
	part("favicon", th.Favicon != "" && (over || strings.TrimSpace(a.Favicon) == "") && func() bool {
		im, ok := img(th.Favicon, th.Name)
		if ok {
			a.Favicon = im.Src
		}
		return ok
	}())
	// the colours
	part("colors", th.Primary != "" && (over || a.Colors.Primary == "") && func() bool {
		a.Colors.Primary = th.Primary
		if th.Secondary != "" && (over || a.Colors.Secondary == "") {
			a.Colors.Secondary = th.Secondary
		}
		return true
	}())
	// the home slider
	part("slides", len(th.Slides) > 0 && (over || len(a.Banner.Slides) == 0) && func() bool {
		slides := []woo.Slide{}
		for _, sl := range th.Slides {
			im, ok := img(sl.Image, sl.Title)
			if !ok {
				continue
			}
			slide := woo.Slide{Image: im.Src, Title: sl.Title, Subtitle: sl.Text, Align: "center", TextColor: "#ffffff"}
			if sl.Link != "" {
				slide.ButtonLink = sl.Link
				slide.ButtonText = map[string]string{"fr": "Découvrir", "ar": "اكتشف"}[r.langISO]
				if slide.ButtonText == "" {
					slide.ButtonText = "Discover"
				}
			}
			if sl.Title != "" || sl.Text != "" {
				slide.Overlay = 30
			}
			slides = append(slides, slide)
		}
		if len(slides) == 0 {
			return false
		}
		a.Banner.Slides, a.Banner.Enabled = slides, true
		return true
	}())
	if changed {
		if _, err := s.Woo.SaveAppearance(ctx, a, by); err != nil {
			s.Warn("theme: appearance: " + err.Error())
		}
	}
	// the home page's SEO title and description
	set := s.Woo.SEOSettings(ctx)
	home := (th.HomeTitle != "" || th.HomeDescription != "") && (over || set.HomeDescription == "")
	if home {
		if th.HomeTitle != "" {
			set.HomeTitle = th.HomeTitle
		}
		if th.HomeDescription != "" {
			set.HomeDescription = th.HomeDescription
		}
		if _, err := s.Woo.SaveSEOSettings(ctx, set); err != nil {
			s.Warn("theme: home SEO: " + err.Error())
			home = false
		}
	}
	part("home SEO", home)
}

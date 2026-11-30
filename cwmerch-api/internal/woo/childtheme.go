package woo

import (
	"context"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"cwmerch-api/internal/php"
)

// The child theme layer of the detected look (right after Divi): when a child
// theme is active (WordPress' "stylesheet" option differs from "template"),
// its own customizer settings (theme_mods_<child>: logo, background color and
// image, colors), its Additional CSS (the custom_css post) and its style.css.
//
// style.css is a file of the WordPress install, not in the database: it is
// fetched from the WordPress site in the background and kept in cwmerch's own
// settings (childThemeStyle), so the look survives switching WordPress off.

// SourceChildTheme is the child theme source.
const SourceChildTheme = "child"

// BackgroundImage is the storefront's page background image.
type BackgroundImage struct {
	Src        string `json:"src"`
	Size       string `json:"size,omitempty"`       // auto | cover | contain
	Repeat     string `json:"repeat,omitempty"`     // repeat | no-repeat | repeat-x | repeat-y
	Position   string `json:"position,omitempty"`   // e.g. "center top"
	Attachment string `json:"attachment,omitempty"` // scroll | fixed
}

type childLook struct {
	tc         themeColors
	logo       *Image
	background *BackgroundImage
}

// activeChildTheme answers the child theme's and its parent's names.
func (s *Store) activeChildTheme(ctx context.Context) (child, parent string, ok bool) {
	child = strings.TrimSpace(s.Option(ctx, "stylesheet"))
	parent = strings.TrimSpace(s.Option(ctx, "template"))
	return child, parent, child != "" && parent != "" && !strings.EqualFold(child, parent)
}

// childThemeLook reads the child theme: its Additional CSS first, then its
// customizer, then its style.css (the first value found wins).
func (s *Store) childThemeLook(ctx context.Context) childLook {
	child, _, ok := s.activeChildTheme(ctx)
	if !ok {
		return childLook{}
	}
	out := childLook{tc: themeColors{name: child}}
	merge := func(tc themeColors) {
		dst, src := colorRefs(&out.tc.colors), colorRefs(&tc.colors)
		for i := range dst {
			if *dst[i].p == "" {
				*dst[i].p = *src[i].p
			}
		}
		if out.tc.fonts.Heading == "" {
			out.tc.fonts.Heading = tc.fonts.Heading
		}
		if out.tc.fonts.Body == "" {
			out.tc.fonts.Body = tc.fonts.Body
		}
	}
	setBackground := func(bg *BackgroundImage) {
		if out.background == nil && bg != nil && secureURL(bg.Src) != "" {
			out.background = bg
		}
	}

	// 1. Additional CSS (Customizer > Additional CSS), stored per theme.
	var custom string
	_ = s.DB.QueryRowContext(ctx, `SELECT post_content FROM `+s.T("posts")+
		` WHERE post_type = 'custom_css' AND post_name = ? AND post_status = 'publish' ORDER BY ID DESC LIMIT 1`, child).Scan(&custom)
	if custom != "" {
		tc, bg := parseCSSLook(custom)
		merge(tc)
		setBackground(bg)
	}

	// 2. The customizer (theme_mods_<child>).
	if mods := php.UnmarshalArray(s.Option(ctx, "theme_mods_"+child)); mods != nil {
		merge(themeModColors(mods))
		if u := strings.TrimSpace(mods.String("background_image")); u != "" {
			pos := strings.TrimSpace(mods.String("background_position_x") + " " + mods.String("background_position_y"))
			setBackground(&BackgroundImage{Src: u, Size: cssKeyword(mods.String("background_size"), "auto", "cover", "contain"),
				Repeat:     cssKeyword(mods.String("background_repeat"), "repeat", "no-repeat", "repeat-x", "repeat-y"),
				Position:   cssPosition(pos),
				Attachment: cssKeyword(mods.String("background_attachment"), "scroll", "fixed")})
		}
		if id := ParseID(mods.String("custom_logo")); id != 0 {
			if imgs, err := s.images(ctx, []uint64{id}); err == nil {
				if img, ok := imgs[id]; ok && secureURL(img.Src) != "" {
					out.logo = &img
				}
			}
		}
	}

	// 3. Its style.css (the cwmerch snapshot, refreshed in the background).
	if css := s.childThemeStyle(ctx, child); css != "" {
		tc, bg := parseCSSLook(css)
		merge(tc)
		setBackground(bg)
	}
	return out
}

// themeModColors reads a classic theme's customizer colors.
func themeModColors(mods *php.Array) themeColors {
	out := themeColors{}
	hex := func(k string) string {
		v := strings.TrimSpace(mods.String(k))
		if v != "" && !strings.HasPrefix(v, "#") {
			v = "#" + v
		}
		return normColor(v)
	}
	out.colors.Background = hex("background_color")
	out.colors.Primary = firstNonEmpty(hex("primary_color"), hex("accent_color"), hex("link_color"))
	out.colors.HeaderText = hex("header_textcolor")
	return out
}

// --- style.css snapshot -------------------------------------------------------

const childThemeStyleSetting = "childThemeStyle"
const childThemeStyleMaxBytes = 512 << 10

type childThemeStyleSnapshot struct {
	Theme     string    `json:"theme"`
	CSS       string    `json:"css"`
	FetchedAt time.Time `json:"fetchedAt"`
}

var childStyleFetch = struct {
	sync.Mutex
	tried map[string]time.Time
}{tried: map[string]time.Time{}}

var childStyleClient = &http.Client{Timeout: 8 * time.Second}

// childThemeStyle answers the child theme's style.css as last fetched, and
// refreshes it in the background once a day while WordPress answers.
func (s *Store) childThemeStyle(ctx context.Context, child string) string {
	var snap childThemeStyleSnapshot
	_, _, _ = s.Setting(ctx, childThemeStyleSetting, &snap)
	if !strings.EqualFold(snap.Theme, child) {
		snap = childThemeStyleSnapshot{}
	}
	if time.Since(snap.FetchedAt) > 24*time.Hour {
		base := strings.TrimRight(firstNonEmpty(strings.TrimSpace(s.Option(ctx, "siteurl")), strings.TrimSpace(s.Option(ctx, "home"))), "/")
		if strings.HasPrefix(base, "http://") || strings.HasPrefix(base, "https://") {
			childStyleFetch.Lock()
			last := childStyleFetch.tried[child]
			due := time.Since(last) > time.Hour
			if due {
				childStyleFetch.tried[child] = time.Now()
			}
			childStyleFetch.Unlock()
			if due {
				go s.fetchChildThemeStyle(base, child)
			}
		}
	}
	return snap.CSS
}

func (s *Store) fetchChildThemeStyle(base, child string) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/wp-content/themes/"+child+"/style.css", nil)
	if err != nil {
		return
	}
	req.Header.Set("User-Agent", "cwmerch-theme-detection")
	resp, err := childStyleClient.Do(req)
	if err != nil {
		return // WordPress gone or unreachable: keep the snapshot
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "css") {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, childThemeStyleMaxBytes))
	if err != nil {
		return
	}
	_ = s.SaveSetting(ctx, childThemeStyleSetting, childThemeStyleSnapshot{Theme: child, CSS: string(raw), FetchedAt: time.Now().UTC()}, 0)
}

// --- CSS parsing ------------------------------------------------------------

var (
	cssComment  = regexp.MustCompile(`(?s)/\*.*?\*/`)
	cssVarDecl  = regexp.MustCompile(`--([A-Za-z0-9_-]+)\s*:\s*([^;}]+)`)
	cssURLValue = regexp.MustCompile(`url\(\s*['"]?([^'")]+)['"]?\s*\)`)
	cssColorTok = regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b|rgba?\([^)]*\)`)
)

// topLevelRules splits CSS into its top-level rules (selector, declarations),
// skipping at-rules (@media, @font-face, @keyframes...): only the base look.
func topLevelRules(css string) [][2]string {
	css = cssComment.ReplaceAllString(css, "")
	out := [][2]string{}
	depth, start, selector := 0, 0, ""
	skipDepth := -1
	for i := 0; i < len(css); i++ {
		switch css[i] {
		case '{':
			if depth == 0 {
				selector = strings.TrimSpace(css[start:i])
				if strings.HasPrefix(selector, "@") {
					skipDepth = 0
				}
			}
			depth++
			start = i + 1
		case '}':
			depth--
			if depth < 0 {
				depth = 0
			}
			if depth == 0 {
				if skipDepth < 0 {
					out = append(out, [2]string{selector, css[start:i]})
				}
				skipDepth = -1
			}
			start = i + 1
		}
	}
	return out
}

func cssDecls(block string) map[string]string {
	out := map[string]string{}
	for _, d := range strings.Split(block, ";") {
		k, v, ok := strings.Cut(d, ":")
		if !ok {
			continue
		}
		k = strings.ToLower(strings.TrimSpace(k))
		v = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(v), "!important"))
		if k != "" && v != "" {
			out[k] = strings.TrimSpace(v)
		}
	}
	return out
}

// cssColorOf is the first color of a value (background: #fff url(...) ...).
func cssColorOf(v string) string {
	if c := normColor(v); c != "" {
		return c
	}
	return normColor(cssColorTok.FindString(v))
}

// neutral: white, black or a gray, which says nothing about a brand color.
func neutral(hex string) bool {
	r, g, b, ok := parseColor(hex)
	if !ok {
		return true
	}
	mx, mn := max(r, max(g, b)), min(r, min(g, b))
	return mx-mn < 24
}

func matchesAny(selector string, names ...string) bool {
	for _, part := range strings.Split(selector, ",") {
		part = strings.ToLower(strings.TrimSpace(part))
		for _, n := range names {
			if part == n || strings.HasSuffix(part, " "+n) {
				return true
			}
		}
	}
	return false
}

// parseCSSLook guesses a look from a stylesheet: brand variables first, then
// the usual selectors (body, links, header, footer, buttons).
func parseCSSLook(css string) (themeColors, *BackgroundImage) {
	out := themeColors{}
	set := func(p *string, v string) {
		if *p == "" && v != "" {
			*p = v
		}
	}
	brand := func(v string) string { // a brand color must not be a neutral
		if c := cssColorOf(v); c != "" && !neutral(c) {
			return c
		}
		return ""
	}
	var bg *BackgroundImage
	rules := topLevelRules(css)
	// CSS variables (:root { --primary: ... }).
	for _, r := range rules {
		for _, m := range cssVarDecl.FindAllStringSubmatch(r[1], -1) {
			name, val := strings.ToLower(m[1]), strings.TrimSpace(m[2])
			c := cssColorOf(val)
			if c == "" {
				continue
			}
			switch {
			case strings.Contains(name, "secondary"):
				set(&out.colors.Secondary, c)
			case strings.Contains(name, "accent"):
				set(&out.colors.Accent, c)
			case strings.Contains(name, "primary") || strings.Contains(name, "brand") || strings.Contains(name, "main-color") || strings.Contains(name, "theme-color"):
				set(&out.colors.Primary, c)
			case strings.Contains(name, "background") || name == "bg" || strings.HasSuffix(name, "-bg"):
				set(&out.colors.Background, c)
			case strings.Contains(name, "text") || strings.Contains(name, "foreground"):
				set(&out.colors.Text, c)
			}
		}
	}
	for _, r := range rules {
		sel, d := r[0], cssDecls(r[1])
		bgColor := firstNonEmpty(cssColorOf(d["background-color"]), cssColorOf(d["background"]))
		switch {
		case matchesAny(sel, "body", "html"):
			set(&out.colors.Background, bgColor)
			set(&out.colors.Text, cssColorOf(d["color"]))
			set(&out.fonts.Body, fontOrEmpty(firstFont(d["font-family"])))
			img := ""
			for _, v := range []string{d["background-image"], d["background"]} {
				if m := cssURLValue.FindStringSubmatch(v); m != nil {
					img = m[1]
					break
				}
			}
			if bg == nil && secureURL(img) != "" {
				bg = &BackgroundImage{Src: img, Size: cssKeyword(d["background-size"], "auto", "cover", "contain"),
					Repeat: cssKeyword(d["background-repeat"], "repeat", "no-repeat", "repeat-x", "repeat-y"), Position: cssPosition(d["background-position"]),
					Attachment: cssKeyword(d["background-attachment"], "scroll", "fixed")}
			}
		case matchesAny(sel, "h1", "h2", "h1, h2", ".entry-title"):
			set(&out.fonts.Heading, fontOrEmpty(firstFont(d["font-family"])))
		case matchesAny(sel, "header", "#main-header", ".site-header", "#masthead", "#top-header"):
			set(&out.colors.Header, bgColor)
			set(&out.colors.HeaderText, cssColorOf(d["color"]))
		case matchesAny(sel, "footer", "#main-footer", ".site-footer", "#colophon", "#footer-bottom"):
			set(&out.colors.Footer, bgColor)
			set(&out.colors.FooterText, cssColorOf(d["color"]))
		case matchesAny(sel, "button", ".button", ".btn", ".et_pb_button", ".woocommerce a.button", ".woocommerce button.button", "input[type=submit]"):
			set(&out.colors.Primary, brand(bgColor))
		case matchesAny(sel, "a"):
			set(&out.colors.Accent, brand(d["color"]))
		}
	}
	return out, bg
}

func firstFont(v string) string {
	f, _, _ := strings.Cut(v, ",")
	return strings.Trim(strings.TrimSpace(f), `'"`)
}

func cssKeyword(v string, allowed ...string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	for _, a := range allowed {
		if v == a {
			return v
		}
	}
	return ""
}

var cssPositionRe = regexp.MustCompile(`^[a-z0-9.% -]{1,40}$`)

func cssPosition(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	if cssPositionRe.MatchString(v) {
		return v
	}
	return ""
}

// secureURL keeps an https:// URL with no characters that could break out of
// a CSS url() or an attribute; "" otherwise (http would be mixed content).
func secureURL(u string) string {
	u = strings.TrimSpace(u)
	if strings.HasPrefix(strings.ToLower(u), "https://") && !strings.ContainsAny(u, " \t\n\"'<>()\\") {
		return u
	}
	return ""
}

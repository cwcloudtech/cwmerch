package woo

import "testing"

func TestParseCSSLook(t *testing.T) {
	css := `/* Theme Name: My Child */
:root { --brand-primary: #e384aa; --secondary-color: rgb(200, 147, 169); }
body { background: #fdf8f5 url("https://shop.test/wp-content/uploads/bg.jpg") no-repeat; color: #333333; font-family: 'Jost', sans-serif; background-size: cover; background-position: center top; }
h1, h2 { font-family: "Playfair Display", serif; }
#main-header { background-color: #ffffff; color: #1a1a1a; }
#main-footer { background-color: #2b2b2b; color: #eeeeee; }
.et_pb_button { background-color: #ffffff; color: #000; }
a { color: #519f53; }
@media (max-width: 600px) { body { background-color: #000000; } }`
	tc, bg := parseCSSLook(css)
	want := map[string]string{"primary": "#e384aa", "secondary": "#c893a9", "accent": "#519f53", "background": "#fdf8f5",
		"text": "#333333", "header": "#ffffff", "headerText": "#1a1a1a", "footer": "#2b2b2b", "footerText": "#eeeeee"}
	for _, r := range colorRefs(&tc.colors) {
		if w, ok := want[r.key]; ok && *r.p != w {
			t.Errorf("%s = %q, want %q", r.key, *r.p, w)
		}
	}
	if tc.fonts.Body != "Jost" || tc.fonts.Heading != "Playfair Display" {
		t.Errorf("fonts %+v", tc.fonts)
	}
	if bg == nil || bg.Src != "https://shop.test/wp-content/uploads/bg.jpg" || bg.Size != "cover" || bg.Position != "center top" {
		t.Errorf("background %+v", bg)
	}
	// a white button isn't a brand color; neutral-only CSS gives no primary
	tc2, bg2 := parseCSSLook(`.button { background-color: #ffffff } body { background-image: url(http://insecure.test/x.png) }`)
	if tc2.colors.Primary != "" || bg2 != nil {
		t.Errorf("neutral button / http image must be ignored: %q %+v", tc2.colors.Primary, bg2)
	}
	// an address that would break out of url() is refused
	if _, bg3 := parseCSSLook(`body { background-image: url("https://x.test/a.png);color:red") }`); bg3 != nil && secureURL(bg3.Src) == "" {
		t.Errorf("unsafe url kept: %+v", bg3)
	}
}

func TestTopLevelRulesSkipsAtRules(t *testing.T) {
	rules := topLevelRules(`@font-face { font-family: X; src: url(a.woff) } a { color: red } @media print { a { color: blue } } b { x: y }`)
	if len(rules) != 2 || rules[0][0] != "a" || rules[1][0] != "b" {
		t.Fatalf("%q", rules)
	}
}

package woo

import (
	"strings"
	"testing"
)

func TestConvertWPContent(t *testing.T) {
	src := ContentSource{
		Image: func(id uint64) (string, string) { return "https://wp.test/" + idStr(id) + ".jpg", "alt" },
		Post: func(id uint64) string {
			if id == 7 {
				return `[et_pb_text]<p>Global</p>[/et_pb_text]`
			}
			return ""
		},
	}
	cases := []struct {
		name, raw, builder string
		want, not          []string
	}{
		{"classic", "Bonjour [1]\nligne 2\n\n<h2>Titre</h2>\nSuite <strong>grasse</strong> l'eau & \"co\"\n\nFin", "",
			[]string{"<p>Bonjour [1]<br>\nligne 2</p>", "<h2>Titre</h2>", "<p>Suite <strong>grasse</strong> l'eau &amp; \"co\"</p>", "<p>Fin</p>"}, nil},
		{"gutenberg", "<!-- wp:paragraph -->\n<p>Un</p>\n<!-- /wp:paragraph --><!-- wp:image {\"id\":3} --><figure class=\"wp-block-image\"><img src=\"a.jpg\"/></figure><!-- /wp:image -->", "",
			[]string{"<p>Un</p>", `<figure class="wp-block-image"><img src="a.jpg"/></figure>`}, []string{"<!--", "<br"}},
		{"divi", `[et_pb_section fb_built="1" background_image="https://wp.test/bg.jpg"][et_pb_row column_structure="1_2,1_2"][et_pb_column type="1_2"][et_pb_text _builder_version="4.9" text_font="||||"]<h1>Eau de rose</h1><p>Douce [sic]</p>[/et_pb_text][/et_pb_column][et_pb_column type="1_2"][et_pb_image src="https://wp.test/rose.jpg" alt="Rose %22bio%22" url="https://wp.test/produit/eau/" _builder_version="4"][/et_pb_image][et_pb_button button_url="/boutique" button_text="Voir" /][/et_pb_column][/et_pb_row][et_pb_row][et_pb_column type="4_4"][et_pb_accordion][et_pb_accordion_item title="Pourquoi ?" open="on"]<p>Car</p>[/et_pb_accordion_item][/et_pb_accordion][et_pb_contact_form email="a@b.c"][et_pb_contact_field field_id="Name"][/et_pb_contact_field][/et_pb_contact_form][et_pb_gallery gallery_ids="4,5"][/et_pb_gallery][et_pb_text global_module="7"][/et_pb_text][/et_pb_column][/et_pb_row][/et_pb_section]`,
			BuilderDivi, []string{`url('https://wp.test/bg.jpg')`, "wp-cols-2", "<p>Douce [sic]</p>", `alt="Rose &#34;bio&#34;"`, `href="https://wp.test/produit/eau/"`,
				`<a class="btn btn-primary" href="/boutique">Voir</a>`, "<details open><summary>Pourquoi ?</summary><p>Car</p></details>", "https://wp.test/5.jpg", "Global"}, []string{"et_pb", "a@b.c"}},
		{"divi5", `<!-- wp:divi/section --><!-- wp:divi/text {"content":{"innerContent":{"desktop":{"value":"<p>Bonjour</p>"}}}} /--><!-- wp:divi/button {"button":{"innerContent":{"desktop":{"value":{"text":"Go","linkUrl":"/x"}}}}} /--><!-- /wp:divi/section -->`,
			BuilderDivi, []string{"<p>Bonjour</p>", `href="/x">Go</a>`}, []string{"wp:"}},
		{"caption", "Avant\n\n[caption id=\"a\" align=\"left\" width=\"30\"]<img src=\"a.jpg\"> Une légende[/caption]\n\n[contact-form-7 id=\"3\"]\n\nAprès", BuilderShortcodes,
			[]string{"<p>Avant</p>", `<figure><img src="a.jpg"/><figcaption>Une légende</figcaption></figure>`, "<p>Après</p>"}, []string{"[", "<p><figure"}},
		{"unclosed", `[et_pb_text]a [et_pb_divider] b[/et_pb_text] c`, BuilderDivi, []string{"<p>a</p>", "<hr>", "<p>b</p>", "<p>c</p>"}, nil},
		{"javascript", `[et_pb_button button_url="javascript:alert(1)" button_text="x"][/et_pb_button]<script>x()</script>`, BuilderDivi, nil, []string{"javascript", "script"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, b := ConvertWPContent(c.raw, src)
			if b != c.builder {
				t.Errorf("builder %q, want %q", b, c.builder)
			}
			for _, w := range c.want {
				if !strings.Contains(got, w) {
					t.Errorf("missing %q in\n%s", w, got)
				}
			}
			for _, w := range c.not {
				if strings.Contains(got, w) {
					t.Errorf("unexpected %q in\n%s", w, got)
				}
			}
			if again, _ := ConvertWPContent(got, src); again != got {
				t.Errorf("not stable:\n%s\n---\n%s", got, again)
			}
		})
	}
}

func TestNoContent(t *testing.T) {
	for h, want := range map[string]bool{
		"": true, "<p>&nbsp;</p>": true, "<h1 class=\"a\">Titre</h1>": true, "<div><h1>Titre</h1>\n<h2>Sous-titre</h2><p></p></div>": true,
		"<h1>Titre</h1><p>Texte</p>": false, "<h1>Titre</h1><img src=\"a.jpg\">": false, "<iframe src=\"x\"></iframe>": false, "Texte": false,
	} {
		if got := noContent(h); got != want {
			t.Errorf("%q: got %v", h, got)
		}
	}
}

func TestLocalLinks(t *testing.T) {
	hosts := map[string]bool{"shop.test": true}
	got := localLinks(`<a class="b" href="https://www.shop.test/produit/eau/?a=1&amp;b=2#x">a</a><a href='https://other.test/'>b</a><a href="https://shop.test/wp-content/uploads/a.pdf">c</a><a href="https://shop.test">d</a>`, hosts)
	want := `<a class="b" href="/produit/eau/?a=1&amp;b=2#x">a</a><a href='https://other.test/'>b</a><a href="https://shop.test/wp-content/uploads/a.pdf">c</a><a href="/">d</a>`
	if got != want {
		t.Fatalf("got %s", got)
	}
}

func TestContentSlug(t *testing.T) {
	for in, want := range map[string]string{"Eau de géranium : usages": "eau-de-geranium-usages", "ماء الورد": "%d9%85%d8%a7%d8%a1-%d8%a7%d9%84%d9%88%d8%b1%d8%af"} {
		if got := contentSlug(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
	if got := wpSlug("ماء"); got != wpSlug("%D9%85%D8%A7%D8%A1") {
		t.Errorf("encoded and decoded differ: %q", got)
	}
}

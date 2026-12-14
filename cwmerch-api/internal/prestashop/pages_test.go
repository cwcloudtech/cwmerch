package prestashop

import "testing"

func TestAbsolute(t *testing.T) {
	r := &Reader{conn: Conn{ImagesURL: "https://shop.example/"}}
	in := `<img src="/img/cms/a.jpg"><img src='img/b.png'><a href="content/4-about">x</a><a href="#top">t</a>` +
		`<a href="mailto:a@b.c">m</a><img src="https://cdn.example/c.jpg"><img src="//cdn.example/d.jpg">`
	want := `<img src="https://shop.example/img/cms/a.jpg"><img src='https://shop.example/img/b.png'><a href="https://shop.example/content/4-about">x</a>` +
		`<a href="#top">t</a><a href="mailto:a@b.c">m</a><img src="https://cdn.example/c.jpg"><img src="//cdn.example/d.jpg">`
	if got := r.absolute(in); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestStripTags(t *testing.T) {
	if got := stripTags("<p>Un  <b>été</b>&nbsp;&eacute;clatant</p>\n"); got != "Un été éclatant" {
		t.Fatalf("got %q", got)
	}
}

package woo

import (
	"reflect"
	"strings"
	"testing"
)

const api = "https://api.shop.test"

func TestHTMLImageURLs(t *testing.T) {
	h := `<p><img class="x" src="https://wp.test/wp-content/uploads/2023/01/a-300x200.jpg" srcset="https://wp.test/wp-content/uploads/2023/01/a-300x200.jpg 300w, https://wp.test/wp-content/uploads/2023/01/a.jpg 1024w" alt=""></p>
<a href="https://wp.test/wp-content/uploads/2023/01/a.jpg"><img src='https://wp.test/b.png?x=1&amp;y=2'></a>
<a href="https://wp.test/page/">link</a><img src="/relative.jpg"><img src="` + api + `/v1/files/3/c.png">
<div style="background-image:url(&quot;https://wp.test/bg.webp&quot;)"></div>`
	got := HTMLImageURLs(h, api)
	want := []string{
		"https://wp.test/wp-content/uploads/2023/01/a-300x200.jpg",
		"https://wp.test/wp-content/uploads/2023/01/a.jpg",
		"https://wp.test/b.png?x=1&y=2",
		"https://wp.test/bg.webp",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestRewriteHTMLImages(t *testing.T) {
	copies := map[string]string{
		"https://wp.test/wp-content/uploads/2023/01/a.jpg": api + "/v1/files/1/a.jpg",
		"https://wp.test/b.png?x=1&y=2":                    api + "/v1/files/2/b.png",
		"https://wp.test/bg.webp":                          api + "/v1/files/4/bg.webp",
	}
	h := `<img src="https://wp.test/wp-content/uploads/2023/01/a-300x200.jpg" srcset="https://wp.test/wp-content/uploads/2023/01/a-300x200.jpg 300w, https://wp.test/other.jpg 600w">` +
		`<img src='https://wp.test/b.png?x=1&amp;y=2'><a href="https://wp.test/page/">p</a>` +
		`<div style="background:url('https://wp.test/bg.webp')"></div>`
	got := rewriteHTMLImages(h, copies)
	for _, w := range []string{
		`src="` + api + `/v1/files/1/a.jpg"`,
		`srcset="` + api + `/v1/files/1/a.jpg 300w, https://wp.test/other.jpg 600w"`,
		`src='` + api + `/v1/files/2/b.png'`,
		`href="https://wp.test/page/"`,
		`url('` + api + `/v1/files/4/bg.webp')`,
	} {
		if !strings.Contains(got, w) {
			t.Errorf("missing %s in\n%s", w, got)
		}
	}
	if rewriteHTMLImages(h, nil) != h {
		t.Error("no copies: unchanged")
	}
}

func TestCopyCandidates(t *testing.T) {
	got := copyCandidates("https://wp.test/wp-content/uploads/a-1024x768.jpeg?v=2")
	want := []string{"https://wp.test/wp-content/uploads/a-1024x768.jpeg?v=2", "https://wp.test/wp-content/uploads/a.jpeg?v=2"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
	if len(copyCandidates("https://cdn.test/a-10x10.jpg")) != 1 {
		t.Error("only WordPress uploads fall back to the original")
	}
}

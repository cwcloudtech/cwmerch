package searchreplace

import (
	"os/exec"
	"strconv"
	"testing"
)

func TestPlainAndCase(t *testing.T) {
	r := NewReplacer("http://old.example", "https://new.example", false)
	if got := r.Value("see http://old.example/a and http://old.example"); got != "see https://new.example/a and https://new.example" || r.Count != 2 {
		t.Fatalf("%q %d", got, r.Count)
	}
	ci := NewReplacer("OLD", "new", true)
	if got := ci.Value("Old old OLD"); got != "new new new" || ci.Count != 3 {
		t.Fatalf("%q", got)
	}
	cs := NewReplacer("OLD", "new", false)
	if got := cs.Value("Old old"); got != "Old old" || cs.Count != 0 {
		t.Fatalf("%q", got)
	}
}

func TestSerialized(t *testing.T) {
	in := `a:3:{s:4:"home";s:22:"http://old.example/abc";s:3:"obj";O:8:"stdClass":1:{s:3:"url";s:18:"http://old.example";}i:5;d:0.1;}`
	r := NewReplacer("http://old.example", "https://www.new-site.example", false)
	got := r.Value(in)
	want := `a:3:{s:4:"home";s:32:"https://www.new-site.example/abc";s:3:"obj";O:8:"stdClass":1:{s:3:"url";s:28:"https://www.new-site.example";}i:5;d:0.1;}`
	if got != want || r.Count != 2 {
		t.Fatalf("\n got %s\nwant %s (%d)", got, want, r.Count)
	}
	// Multibyte: lengths are bytes.
	r = NewReplacer("e", "é", false)
	if got := r.Value(`s:3:"eee";`); got != `s:6:"ééé";` {
		t.Fatalf("%q", got)
	}
	// Doubly serialized (a serialized string holding serialized data).
	inner := `a:1:{i:0;s:10:"old string";}`
	outer := `s:` + itoa(len(inner)) + `:"` + inner + `";`
	r = NewReplacer("old", "brand new", false)
	got = r.Value(outer)
	wantInner := `a:1:{i:0;s:16:"brand new string";}`
	if got != `s:`+itoa(len(wantInner))+`:"`+wantInner+`";` {
		t.Fatalf("%q", got)
	}
	// Broken serialized data is never touched.
	r = NewReplacer("old", "new", false)
	if got := r.Value(`a:1:{s:3:"old";s:99:"old";}`); got != `a:1:{s:3:"old";s:99:"old";}` || r.Unsafe != 1 {
		t.Fatalf("%q unsafe=%d", got, r.Unsafe)
	}
	// Keys are left alone.
	r = NewReplacer("old", "new", false)
	if got := r.Value(`a:1:{s:3:"old";s:3:"old";}`); got != `a:1:{s:3:"old";s:3:"new";}` {
		t.Fatalf("%q", got)
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

func TestJSON(t *testing.T) {
	r := NewReplacer("http://old.example", "https://new.example", false)
	in := `{"logo":"http:\/\/old.example\/logo.png","n":1.50,"list":["http://old.example"],"html":"<p>x</p>"}`
	got := r.Value(in)
	want := `{"logo":"https://new.example/logo.png","n":1.50,"list":["https://new.example"],"html":"<p>x</p>"}`
	if got != want || r.Count != 2 {
		t.Fatalf("\n got %s\nwant %s", got, want)
	}
}

// PHP itself must read what was rewritten.
func TestSerializedReadableByPHP(t *testing.T) {
	php, err := exec.LookPath("php")
	if err != nil {
		t.Skip("php not installed")
	}
	in := `a:2:{s:4:"site";s:18:"http://old.example";s:4:"objs";a:1:{i:0;O:8:"stdClass":1:{s:1:"u";s:24:"http://old.example/été";}}}`
	r := NewReplacer("http://old.example", "https://nouveau.example", false)
	got := r.Value(in)
	out, err := exec.Command(php, "-r", `$v = unserialize($argv[1]); echo $v === false ? "FAIL" : $v["site"]."|".get_class($v["objs"][0])."|".$v["objs"][0]->u;`, got).CombinedOutput()
	if err != nil || string(out) != "https://nouveau.example|stdClass|https://nouveau.example/été" {
		t.Fatalf("php: %s %v (%s)", out, err, got)
	}
}

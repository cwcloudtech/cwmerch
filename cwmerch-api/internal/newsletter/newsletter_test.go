package newsletter

import (
	"strings"
	"testing"
)

func TestNormEmail(t *testing.T) {
	for in, want := range map[string]string{
		" Amira@Example.com ": "amira@example.com", "Amira B. <amira@example.com>": "amira@example.com",
		"no-at": "", "a@b": "", "a b@c.fr": "", "": "", "x@y.fr, z@y.fr": "",
	} {
		if got := normEmail(in); got != want {
			t.Errorf("normEmail(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAbsolute(t *testing.T) {
	s := &Service{APIBaseURL: "https://api.shop.fr", UIBaseURL: "https://shop.fr"}
	got := s.absolute(`<img src="/v1/files/3/a.png"><a href='/product/x'>x</a><a href="//cdn.fr/a">y</a><a href="https://b.fr/">z</a><a href="/">home</a>`)
	for _, want := range []string{`src="https://api.shop.fr/v1/files/3/a.png"`, `href='https://shop.fr/product/x'`, `href="//cdn.fr/a"`, `href="https://b.fr/"`, `href="https://shop.fr/"`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
}

func TestSettingsRate(t *testing.T) {
	st := Settings{}
	st.normalize()
	// 10 a minute, 300 an hour, 2000 a day
	for n, want := range map[int]int64{0: 0, 1: 1, 25: 3, 300: 30, 301: 61, 1000: 190, 2000: 380, 4000: 1820} {
		if got := st.Minutes(n); got != want {
			t.Errorf("Minutes(%d) = %d, want %d", n, got, want)
		}
	}
	if st.PerMinute != 10 || st.PerHour != 300 || st.PerDay != 2000 {
		t.Errorf("defaults = %+v", st)
	}
}

func TestFirstEmail(t *testing.T) {
	const def = "noreply@example.org"
	for _, c := range []struct{ shop, admin, want string }{
		{"shop@example.org", "admin@example.org", "shop@example.org"},
		{" ", "admin@example.org", "admin@example.org"},
		{"not an address", "admin@example.org", "admin@example.org"},
		{"", "", def},
	} {
		if got := firstEmail(def, c.shop, c.admin); got != c.want {
			t.Errorf("firstEmail(%q, %q) = %q, want %q", c.shop, c.admin, got, c.want)
		}
	}
}

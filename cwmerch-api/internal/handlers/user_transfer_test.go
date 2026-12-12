package handlers

import (
	"strings"
	"testing"

	"cwmerch-api/internal/wppass"
)

func TestTargetImportURL(t *testing.T) {
	if u, ok := targetImportURL("https://api.rosa-traiteur.tn/whatever?x=1"); !ok || u != "https://api.rosa-traiteur.tn/v1/admin/users/import" {
		t.Fatalf("got %q %v", u, ok)
	}
	for _, bad := range []string{"http://api.rosa-traiteur.tn", "api.rosa-traiteur.tn", "https://user:pw@host", "ftp://x", ""} {
		if _, ok := targetImportURL(bad); ok {
			t.Fatalf("%q accepted", bad)
		}
	}
}

func TestRedactPasswordHashes(t *testing.T) {
	in := `{"email":"a@b.c","passwordHash":"$wp$2y$10$abc\"def","role":"superuser"}`
	out := string(redactPasswordHashes([]byte(in)))
	if strings.Contains(out, "$wp$") || !strings.Contains(out, `"passwordHash":"*******"`) || !strings.Contains(out, `"role":"superuser"`) {
		t.Fatal(out)
	}
}

func TestIsHash(t *testing.T) {
	h, _ := wppass.Hash("Secret#123", wppass.AlgoWordPressBcrypt)
	p, _ := wppass.Hash("Secret#123", wppass.AlgoPHPass)
	for _, ok := range []string{h, p, "5f4dcc3b5aa765d61d8327deb882cf99"} {
		if !wppass.IsHash(ok) {
			t.Fatalf("%q refused", ok)
		}
	}
	for _, bad := range []string{"", "Secret#123", "$wp$short", "$P$tooShort", "zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz"} {
		if wppass.IsHash(bad) {
			t.Fatalf("%q accepted", bad)
		}
	}
}

package woo

import (
	"strings"
	"testing"
)

func TestCleanAlt(t *testing.T) {
	if got, err := cleanAlt("  Papier peint\n Reality 4   réf. 51221217 "); err != nil || got != "Papier peint Reality 4 réf. 51221217" {
		t.Fatalf("got %q, %v", got, err)
	}
	if got, _ := cleanAlt("   "); got != "" {
		t.Fatalf("blank: %q", got)
	}
	if _, err := cleanAlt(strings.Repeat("é", ImageAltMax+1)); err == nil {
		t.Fatal("too long accepted")
	}
}

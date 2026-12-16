package woo

import "testing"

func TestBestCategory(t *testing.T) {
	cands := []categoryCandidate{
		{ID: 31, Name: "Nouveautés poussettes bébé", Count: 12},
		{ID: 24, Name: "Poussettes bébé en Tunisie", Count: 55},
		{ID: 32, Name: "Poussettes bébé Tunisie moins de 350 TND", Count: 18},
		{ID: 16, Name: "Poussettes compactes", Count: 32},
	}
	if got := bestCategory("Poussette compacte réversible KIDILO M9 compacte", cands); got != 16 {
		t.Fatalf("got %d, want 16 (Poussettes compactes)", got)
	}
	// no word in common: the smallest
	if got := bestCategory("KIDILO M9", cands); got != 31 {
		t.Fatalf("got %d, want 31", got)
	}
	if got := bestCategory("x", nil); got != 0 {
		t.Fatalf("got %d, want 0", got)
	}
}

func TestNameWords(t *testing.T) {
	w := nameWords("Poussettes Combinées 2 en 1, jeux")
	for _, k := range []string{"poussette", "combinee", "jeu"} {
		if !w[k] {
			t.Errorf("missing %q in %v", k, w)
		}
	}
	if w["en"] || w["2"] {
		t.Errorf("short words kept: %v", w)
	}
}

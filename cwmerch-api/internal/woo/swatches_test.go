package woo

import (
	"reflect"
	"testing"
)

func TestMergeSwatches(t *testing.T) {
	cur := []Swatch{{Name: "Gris", Colors: []string{"#888888"}}, {Name: "Vert sauge", Colors: []string{"#9caf88"}}}
	got, err := mergeSwatches(cur, []Swatch{{Name: " GRIS ", Colors: []string{"#777777", " "}}, {Name: "vert-sauge"}, {Name: "Noir / Beige", Colors: []string{"#000000", "#F5F5DC"}}})
	want := []Swatch{{Name: "GRIS", Colors: []string{"#777777"}}, {Name: "Noir / Beige", Colors: []string{"#000000", "#f5f5dc"}}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, %v", got, err)
	}
	if got, _ := mergeSwatches(cur, nil); len(got) != 2 {
		t.Errorf("the colors not given are kept: %v", got)
	}
	for _, bad := range []Swatch{{Name: "Rouge", Colors: []string{"red"}}, {Name: " - ", Colors: []string{"#ff0000"}}, {Name: "Arc", Colors: []string{"#000000", "#111111", "#222222"}}} {
		if _, err := mergeSwatches(cur, []Swatch{bad}); err == nil {
			t.Errorf("%v should be refused", bad)
		}
	}
}

func TestOptionSwatches(t *testing.T) {
	p := swatchPalette([]Swatch{{Name: "Bleu foncé", Colors: []string{"#00008b"}}, {Name: "أحمر", Colors: []string{"#ff0000"}}})
	got := optionSwatchesOf([]string{"BLEU FONCE", "Bleu", "أحمر", "أزرق"}, p)
	if len(got) != 2 || got["BLEU FONCE"][0] != "#00008b" || got["أحمر"][0] != "#ff0000" {
		t.Errorf("got %v", got)
	}
	if optionSwatchesOf([]string{"S", "M"}, p) != nil {
		t.Error("no shade: no swatches, the dropdown stays")
	}
}

func TestSwatchUses(t *testing.T) {
	products := [][]ProductAttribute{
		{{Name: "Couleur", Variation: true, Options: []string{"Gris", "Bleu"}}, {Name: "Brand", Options: []string{"Kidilo"}}},
		{{Name: "Coloris", Variation: true, Options: []string{"gris"}}},
	}
	got := swatchUses([]Swatch{{Name: "GRIS", Colors: []string{"#888888"}}, {Name: "Ocre", Colors: []string{"#cc7722"}}}, products)
	if len(got) != 3 || got[0].Name != "Bleu" || len(got[0].Colors) != 0 || got[1].Name != "Gris" || got[1].Products != 2 || !reflect.DeepEqual(got[1].Attributes, []string{"Couleur", "Coloris"}) || got[2].Products != 0 {
		t.Errorf("got %+v", got)
	}
}

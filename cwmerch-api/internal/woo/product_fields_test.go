package woo

import (
	"encoding/base64"
	"testing"

	"cwmerch-api/internal/php"
)

func dc(json string) string { return "@ET-DC@" + base64.StdEncoding.EncodeToString([]byte(json)) + "@" }

func TestDiviCustomMetaRefs(t *testing.T) {
	layout := `[et_pb_image src="` + dc(`{"dynamic":true,"content":"post_featured_image","settings":{}}`) + `"][/et_pb_image]` +
		`[et_pb_text _dynamic_attributes="content"]` + dc(`{"dynamic":true,"content":"custom_meta_p_contenance","settings":{"before":"","after":""}}`) +
		` ` + dc(`{"dynamic":true,"content":"custom_meta_p_contenance_mesure","settings":{"before":"","after":""}}`) + `[/et_pb_text]` +
		`[et_pb_text _dynamic_attributes="content"]` + dc(`{"dynamic":true,"content":"custom_meta_p_utilisation","settings":{"before":"<h4>Utilisation<\/h4>","after":""}}`) + `[/et_pb_text]` +
		`[et_pb_text]<h4>Principaux ingr&eacute;dients</h4>` + dc(`{"dynamic":true,"content":"custom_meta_p_ingredients","settings":{}}`) + `[/et_pb_text]` +
		`[et_pb_text]` + dc(`{"dynamic":true,"content":"custom_meta__p_ingredients","settings":{}}`) + `[/et_pb_text]` +
		`[et_pb_text]$variable({"type":"content","value":{"name":"custom_meta_p_bienfaits","settings":{"before":"<h4>Bienfaits :</h4>"}}})$[/et_pb_text]`
	got := diviCustomMetaRefs(layout)
	want := []diviRef{{"p_contenance", ""}, {"p_contenance_mesure", ""}, {"p_utilisation", "Utilisation"}, {"p_ingredients", "Principaux ingrédients"}, {"p_bienfaits", "Bienfaits"}}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: got %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestAcfGroupOnProducts(t *testing.T) {
	onProducts := `a:2:{s:8:"location";a:1:{i:0;a:1:{i:0;a:3:{s:5:"param";s:9:"post_type";s:8:"operator";s:2:"==";s:5:"value";s:7:"product";}}}s:8:"position";s:6:"normal";}`
	onPosts := `a:1:{s:8:"location";a:1:{i:0;a:1:{i:0;a:3:{s:5:"param";s:9:"post_type";s:8:"operator";s:2:"==";s:5:"value";s:4:"post";}}}}`
	if !acfGroupOnProducts(php.UnmarshalArray(onProducts)) || acfGroupOnProducts(php.UnmarshalArray(onPosts)) || acfGroupOnProducts(nil) {
		t.Fatal("wrong location match")
	}
}

func TestCleanProductField(t *testing.T) {
	for _, bad := range []string{"", "_p_x", "total_sales", "a b", "é"} {
		if _, err := cleanProductField(ProductField{Key: bad}); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	f, err := cleanProductField(ProductField{Key: "p_x", Type: "text", Choices: []string{"a"}, Placement: "weird", Source: "x"})
	if err != nil || f.Label != "p_x" || len(f.Choices) != 0 || f.Placement != "details" || f.Source != "manual" {
		t.Fatalf("%+v %v", f, err)
	}
}

func TestProductFieldAccordion(t *testing.T) {
	f, err := cleanProductField(ProductField{Key: "mf_custom_inclus", Placement: "accordion", Open: true, Source: "shopify"})
	if err != nil || f.Placement != "accordion" || !f.Open || f.Source != "shopify" {
		t.Fatalf("%+v %v", f, err)
	}
	f, _ = cleanProductField(ProductField{Key: "p_x", Placement: "details", Open: true})
	if f.Open {
		t.Fatal("open only for an accordion")
	}
}

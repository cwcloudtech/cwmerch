package shopify

import (
	"encoding/json"
	"testing"
)

func TestRichTextHTML(t *testing.T) {
	in := `{"type":"root","children":[
	 {"type":"heading","level":3,"children":[{"type":"text","value":"Dans la boîte"}]},
	 {"type":"list","listType":"unordered","children":[
	   {"type":"list-item","children":[{"type":"text","value":"Habillage pluie","bold":true}]},
	   {"type":"list-item","children":[{"type":"text","value":"Sac <de> transport","italic":true}]}]},
	 {"type":"paragraph","children":[{"type":"text","value":"Voir "},{"type":"link","url":"https://kidilo.example/notice","target":"_blank","children":[{"type":"text","value":"la notice"}]},
	   {"type":"link","url":"javascript:alert(1)","children":[{"type":"text","value":" ici"}]}]}]}`
	want := `<h3>Dans la boîte</h3><ul><li><strong>Habillage pluie</strong></li><li><em>Sac &lt;de&gt; transport</em></li></ul>` +
		`<p>Voir <a href="https://kidilo.example/notice" target="_blank" rel="noopener noreferrer">la notice</a> ici</p>`
	if got := richTextHTML(in); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	if got := richTextHTML("pas du json"); got != "<p>pas du json</p>" {
		t.Fatal(got)
	}
}

func TestMetafieldValues(t *testing.T) {
	var nodes []gqlMetafield
	raw := `[
	 {"namespace":"custom","key":"pourquoi_choisir","type":"multi_line_text_field","value":"Léger\nCompact","definition":{"name":"Pourquoi choisir ce modèle ?"}},
	 {"namespace":"custom","key":"inclus","type":"rich_text_field","value":"{\"type\":\"root\",\"children\":[{\"type\":\"paragraph\",\"children\":[{\"type\":\"text\",\"value\":\"Habillage pluie\"}]}]}","definition":{"name":"Ce qui est inclus","pinnedPosition":1}},
	 {"namespace":"custom","key":"poids_max","type":"weight","value":"{\"value\":22,\"unit\":\"KILOGRAMS\"}","definition":{"name":"Poids max","pinnedPosition":2}},
	 {"namespace":"custom","key":"couleurs","type":"list.single_line_text_field","value":"[\"Noir\",\"Gris\"]"},
	 {"namespace":"mm-google-shopping","key":"custom_label_0","type":"single_line_text_field","value":"promo"},
	 {"namespace":"shopify","key":"color-pattern","type":"list.metaobject_reference","value":"[\"gid://shopify/Metaobject/1\"]","definition":{"name":"Couleur"}},
	 {"namespace":"custom","key":"vide","type":"single_line_text_field","value":"  ","definition":{"name":"Vide"}}
	]`
	if err := json.Unmarshal([]byte(raw), &nodes); err != nil {
		t.Fatal(err)
	}
	got := metafieldValues(nodes)
	want := []FieldValue{
		{Key: "mf_custom_inclus", Label: "Ce qui est inclus", Type: "html", Value: "<p>Habillage pluie</p>", Position: 0},
		{Key: "mf_custom_poids_max", Label: "Poids max", Type: "text", Value: "22 kg", Position: 1},
		{Key: "mf_custom_pourquoi_choisir", Label: "Pourquoi choisir ce modèle ?", Type: "textarea", Value: "Léger\nCompact", Position: 2},
		{Key: "mf_custom_couleurs", Label: "Couleurs", Type: "textarea", Value: "Noir\nGris", Position: 3},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: got %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestMetafieldFieldKey(t *testing.T) {
	if k := metafieldFieldKey("my.app", "Caractéristiques techniques"); k != "mf_my_app_Caract_ristiques_techniques" {
		t.Fatal(k)
	}
	long := metafieldFieldKey("custom", "a_very_long_key_that_goes_on_and_on_and_on_and_on_and_on_and_on_forever")
	if len(long) > 64 {
		t.Fatal(len(long))
	}
}

package shopify

import (
	"encoding/json"
	"testing"
)

// A product's Model3d media becomes a model (its .glb, preview and alt); its
// usdz source and its photos stay apart.
func TestFromGQLProductModels(t *testing.T) {
	var n gqlProduct
	raw := `{"handle":"poussette","title":"Poussette","media":{"nodes":[
		{"image":{"url":"https://cdn.shopify.com/a.jpg","altText":"A"}},
		{"alt":"Poussette 3D","sources":[
			{"url":"https://cdn.shopify.com/m.usdz","format":"usdz","mimeType":"model/vnd.usdz+zip"},
			{"url":"https://cdn.shopify.com/m.glb","format":"glb","mimeType":"model/gltf-binary"}],
		 "preview":{"image":{"url":"https://cdn.shopify.com/m.jpg"}}},
		{"alt":"","sources":[{"url":"https://cdn.shopify.com/n.bin","format":"GLB","mimeType":""}]}
	]},"variants":{"nodes":[]}}`
	if err := json.Unmarshal([]byte(raw), &n); err != nil {
		t.Fatal(err)
	}
	p := fromGQLProduct(n)
	if len(p.Images) != 1 || p.Images[0].Src != "https://cdn.shopify.com/a.jpg" {
		t.Fatalf("images: %+v", p.Images)
	}
	want := []ModelRef{{Src: "https://cdn.shopify.com/m.glb", Poster: "https://cdn.shopify.com/m.jpg", Alt: "Poussette 3D"}, {Src: "https://cdn.shopify.com/n.bin"}}
	if len(p.Models) != len(want) || p.Models[0] != want[0] || p.Models[1] != want[1] {
		t.Fatalf("models: %+v", p.Models)
	}
	d := Data{Products: []Product{p, {Handle: "poussette", Models: []ModelRef{want[0], {Src: "https://cdn.shopify.com/o.glb"}}}}}
	if n, _, _, _ := d.Dedupe(); n != 1 || len(d.Products[0].Models) != 3 {
		t.Fatalf("dedupe: %d %+v", n, d.Products[0].Models)
	}
}

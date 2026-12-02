package mdpdf

import (
	"bytes"
	"image"
	"image/jpeg"
	"testing"
)

func TestRenderSubset(t *testing.T) {
	md := "# Facture FAC-2026-00001\n\n**Vendeur SARL**\n12 rue de la Paix\n75002 Paris\n\n---\n\n" +
		"| Désignation | Qté | Total HT |\n|---|---:|---:|\n| Bouquet de roses rouges, très longue désignation qui doit passer à la ligne proprement | 2 | 60,00 € |\n| **Total** | | **60,00 €** |\n\n- TVA non applicable\n"
	pdf, err := Render(md, Options{Footer: "Mentions légales", Title: "Facture"})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF")) || len(pdf) < 1000 {
		t.Fatalf("not a PDF (%d bytes)", len(pdf))
	}
}

func TestRenderImages(t *testing.T) {
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 40, 20)), nil); err != nil {
		t.Fatal(err)
	}
	asked := []string{}
	load := func(src string) []byte {
		asked = append(asked, src)
		if src == "https://a.test/ok.jpg" {
			return jpg.Bytes()
		}
		return []byte("not an image")
	}
	md := "![logo](https://a.test/ok.jpg)\n\n![]()\n![](https://a.test/broken.png)\n\n" +
		"| | Produit | Qté |\n|---|---|---:|\n| ![](https://a.test/ok.jpg) | Savon | 2 |\n| ![]() | Crème | 1 |\n| ![](https://a.test/ok.jpg) | | |\n"
	pdf, err := Render(md, Options{Image: load})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(pdf, []byte("/Subtype /Image")) {
		t.Error("no image in the PDF")
	}
	if len(asked) != 2 { // each address once, the empty one never
		t.Errorf("asked %q", asked)
	}
	if _, err := Render(md, Options{}); err != nil {
		t.Errorf("without a loader: %v", err)
	}
}

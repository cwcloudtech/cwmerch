package woo

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestSquareIcon(t *testing.T) {
	// A wide red logo: fitted, centred, transparent above and below.
	src := image.NewRGBA(image.Rect(0, 0, 300, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 300; x++ {
			src.Set(x, y, color.RGBA{255, 0, 0, 255})
		}
	}
	var in bytes.Buffer
	_ = png.Encode(&in, src)
	for _, opaque := range []bool{false, true} {
		out, err := png.Decode(bytes.NewReader(squareIcon(in.Bytes(), 96, opaque)))
		if err != nil {
			t.Fatal(err)
		}
		if b := out.Bounds(); b.Dx() != 96 || b.Dy() != 96 {
			t.Fatalf("size %v", b)
		}
		if r, _, _, a := out.At(48, 48).RGBA(); r < 0xf000 || a < 0xf000 {
			t.Fatal("the logo must be in the middle")
		}
		_, _, _, a := out.At(48, 2).RGBA()
		if opaque != (a == 0xffff) {
			t.Fatalf("opaque=%v: corner alpha %d", opaque, a)
		}
	}
	if squareIcon([]byte("<svg/>"), 48, false) != nil {
		t.Fatal("an SVG can't be drawn")
	}
}

func TestStorefrontIcon(t *testing.T) {
	for src, want := range map[string]bool{
		"/favicon.ico": true, "https://shop.tn/favicon.ico?v=2": true, "https://www.shop.tn/apple-touch-icon.png": true,
		"https://old-shop.tn/favicon.ico": false, "https://www.shop.tn/wp-content/uploads/favicon.ico": false, "/v1/files/3/icon.png": false,
	} {
		if got := storefrontIcon(src, "https://www.shop.tn"); got != want {
			t.Errorf("storefrontIcon(%s) = %v, want %v", src, got, want)
		}
	}
}

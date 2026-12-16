package woo

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestMediaAddressLike(t *testing.T) {
	cases := map[string]string{
		"https://api.shop.tn/v1/files/42/photo.jpg":                 "%/v1/files/42/%",
		"2024/05/photo.jpg":                                         "%2024/05/photo%",
		"https://old.shop.tn/wp-content/uploads/2024/05/robe_1.png": `%2024/05/robe\_1%`,
		"a.png": "",
	}
	for in, want := range cases {
		if got := mediaAddressLike(in); got != want {
			t.Errorf("mediaAddressLike(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestStoredFileID(t *testing.T) {
	if got := storedFileID("https://api.shop.tn/v1/files/1234/a%20b.png"); got != 1234 {
		t.Fatalf("got %d", got)
	}
	if got := storedFileID("2024/05/photo.jpg"); got != 0 {
		t.Fatalf("got %d", got)
	}
	if got := mediaFileName("https://api.shop.tn/v1/files/12/robe%20rouge.png"); got != "robe rouge.png" {
		t.Fatalf("got %q", got)
	}
}

func TestMediaTypeNameAndSize(t *testing.T) {
	if mediaTypeName("image/jpeg") != "jpeg" || mediaTypeName("image/svg+xml") != "svg" || mediaTypeName("image/heic") != "heic" {
		t.Fatal("type names")
	}
	img := image.NewRGBA(image.Rect(0, 0, 31, 17))
	img.Set(1, 1, color.Black)
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if w, h := imageSize(buf.Bytes()); w != 31 || h != 17 {
		t.Fatalf("size %dx%d", w, h)
	}
	if w, h := imageSize([]byte("<svg/>")); w != 0 || h != 0 {
		t.Fatal("svg has no decoded size")
	}
}

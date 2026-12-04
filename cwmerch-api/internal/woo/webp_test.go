package woo

import (
	"bytes"
	"encoding/base64"
	"image/png"
	"testing"
)

// 4×4 red images whose top-left pixel is transparent, made with cwebp.
const (
	webpLossless = "UklGRh4AAABXRUJQVlA4TBIAAAAvA8AAEA8Q8x/zH4w7PET0Pxw="
	webpLossy    = "UklGRmQAAABXRUJQVlA4WAoAAAAQAAAAAwAAAwAAQUxQSA0AAAABDzD/ERHiDg8R/Q8HAFZQOCAwAAAA0AEAnQEqBAAEAAFAJiWgAnS6AfgAA7AA/vLrf/zYFc1z7/f/0uD9Lg/S4P/SkAAA"
)

func TestWebPAsPNG(t *testing.T) {
	for name, b64 := range map[string]string{"lossless": webpLossless, "lossy": webpLossy} {
		in, _ := base64.StdEncoding.DecodeString(b64)
		// The declared type may lie: the bytes say it is a WebP.
		fn, ct, out := webpAsPNG("photo.webp", "application/octet-stream", in)
		if fn != "photo.png" || ct != "image/png" {
			t.Fatalf("%s: got %s %s", name, fn, ct)
		}
		img, err := png.Decode(bytes.NewReader(out))
		if err != nil {
			t.Fatalf("%s: not a PNG: %v", name, err)
		}
		if b := img.Bounds(); b.Dx() != 4 || b.Dy() != 4 {
			t.Fatalf("%s: size %v", name, b)
		}
		if _, _, _, a := img.At(0, 0).RGBA(); a != 0 {
			t.Fatalf("%s: transparency lost (alpha %d)", name, a)
		}
		if r, _, _, a := img.At(2, 2).RGBA(); a == 0 || r < 0xe000 {
			t.Fatalf("%s: colour lost", name)
		}
	}
	// Not a WebP, or an unreadable one: unchanged.
	jpeg := []byte("\xff\xd8\xff\xe0 not really")
	if fn, ct, out := webpAsPNG("a.jpg", "image/jpeg", jpeg); fn != "a.jpg" || ct != "image/jpeg" || !bytes.Equal(out, jpeg) {
		t.Fatal("a JPEG must be left as is")
	}
	broken := []byte("RIFF\x10\x00\x00\x00WEBPVP8 broken")
	if fn, ct, _ := webpAsPNG("b.webp", "image/webp", broken); fn != "b.webp" || ct != "image/webp" {
		t.Fatal("an unreadable WebP must be left as is")
	}
}

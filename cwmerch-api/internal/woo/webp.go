package woo

import (
	"bytes"
	"image/png"
	"net/http"
	"path"
	"strings"

	"golang.org/x/image/webp"
)

// webpAsPNG converts a WebP image to PNG (lossless, transparency kept), so
// every image cwmerch stores opens everywhere (e-mails, PDFs, social
// previews, old browsers). Anything else, or a WebP the decoder can't read
// (an animated one), is answered unchanged.
func webpAsPNG(filename, contentType string, data []byte) (string, string, []byte) {
	if contentType != "image/webp" && http.DetectContentType(data) != "image/webp" {
		return filename, contentType, data
	}
	img, err := webp.Decode(bytes.NewReader(data))
	if err != nil {
		return filename, contentType, data
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return filename, contentType, data
	}
	return withExt(filename, ".png"), "image/png", buf.Bytes()
}

// withExt replaces a file name's extension.
func withExt(filename, ext string) string {
	base := strings.TrimSuffix(filename, path.Ext(filename))
	if base == "" {
		base = "image"
	}
	return base + ext
}

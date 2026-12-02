package woo

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"strings"
	"time"

	_ "image/gif" // decoders of the shop's images
	_ "image/png"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// printImageSide bounds an image in a document: sharp at a few centimetres,
// without making a heavy PDF.
const printImageSide = 500

// PrintImage reads an image of the shop (its database copy, else its address)
// as a small JPEG on white, for the documents. Nil when it can't be read.
func (s *Store) PrintImage(ctx context.Context, src string) []byte {
	src = strings.TrimSpace(src)
	var data []byte
	if id := s.dbMediaID(src); id != 0 {
		m, err := s.DBMedia(ctx, id)
		if err != nil {
			return nil
		}
		data = m.Data
	} else {
		if !strings.HasPrefix(src, "http://") && !strings.HasPrefix(src, "https://") {
			return nil
		}
		var err error
		im := Importer{MaxBytes: 15 << 20, Client: &http.Client{Timeout: 8 * time.Second}}
		if _, _, data, err = im.fetch(ctx, src); err != nil {
			return nil
		}
	}
	return printable(data)
}

func printable(data []byte) []byte {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width*cfg.Height > 60_000_000 {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	w, h := cfg.Width, cfg.Height
	if longest := max(w, h); longest > printImageSide {
		w, h = max(1, w*printImageSide/longest), max(1, h*printImageSide/longest)
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(out, out.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.CatmullRom.Scale(out, out.Bounds(), img, img.Bounds(), draw.Over, nil)
	var buf bytes.Buffer
	if jpeg.Encode(&buf, out, &jpeg.Options{Quality: 88}) != nil {
		return nil
	}
	return buf.Bytes()
}

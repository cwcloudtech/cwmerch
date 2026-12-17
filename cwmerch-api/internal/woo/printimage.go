package woo

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"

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
	data := s.imageBytes(ctx, src)
	if data == nil {
		return nil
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

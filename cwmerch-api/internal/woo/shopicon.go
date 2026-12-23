package woo

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/image/draw"
)

// The shop's icon as search engines and phones want it: a square PNG whose
// side is a multiple of 48 px (Google's favicon rules), made from the
// appearance's favicon, else its logo. 180 is Apple's touch icon (on white:
// iOS shows transparency in black).
var ShopIconSizes = map[int]bool{48: true, 96: true, 144: true, 180: true, 192: true, 512: true}

// ShopIconSource is the image the shop's icon is made from ("" = none: the
// storefront keeps cwmerch's icon).
func (s *Store) ShopIconSource(ctx context.Context) string {
	app, _ := s.Appearance(ctx, false)
	if f := strings.TrimSpace(app.Favicon); f != "" && !storefrontIcon(f, s.SiteURL) {
		return f
	}
	if app.Logo != nil {
		return strings.TrimSpace(app.Logo.Src)
	}
	return ""
}

// storefrontIcon tells whether src is the storefront's own /favicon.ico or
// /apple-touch-icon.png: these serve the shop's icon (nginx asks the API for
// it), so making the icon from them would go round in circles.
func storefrontIcon(src, siteURL string) bool {
	u, err := url.Parse(src)
	if err != nil || (u.Path != "/favicon.ico" && u.Path != "/apple-touch-icon.png") {
		return false
	}
	if u.Host == "" {
		return true
	}
	site, err := url.Parse(siteURL)
	bare := func(h string) string { return strings.TrimPrefix(strings.ToLower(h), "www.") }
	return err == nil && bare(u.Host) == bare(site.Host)
}

type iconCache struct {
	mu    sync.Mutex
	items map[string]iconEntry
}

type iconEntry struct {
	data []byte
	at   time.Time
}

var shopIcons = iconCache{items: map[string]iconEntry{}}

// ShopIcon is the shop's icon at size px (nil when its image can't be read
// or drawn, e.g. an SVG), and the image it is made from.
func (s *Store) ShopIcon(ctx context.Context, size int) ([]byte, string) {
	src := s.ShopIconSource(ctx)
	if src == "" || !ShopIconSizes[size] {
		return nil, src
	}
	key := src + "|" + strconv.Itoa(size)
	shopIcons.mu.Lock()
	if e, ok := shopIcons.items[key]; ok && time.Since(e.at) < time.Hour {
		shopIcons.mu.Unlock()
		return e.data, src
	}
	shopIcons.mu.Unlock()
	data := squareIcon(s.imageBytes(ctx, src), size, size == 180)
	if data != nil {
		shopIcons.mu.Lock()
		if len(shopIcons.items) > 256 {
			shopIcons.items = map[string]iconEntry{}
		}
		shopIcons.items[key] = iconEntry{data: data, at: time.Now()}
		shopIcons.mu.Unlock()
	}
	return data, src
}

// imageBytes reads an image of the shop: its database copy, else its address.
func (s *Store) imageBytes(ctx context.Context, src string) []byte {
	src = strings.TrimSpace(src)
	if id := s.dbMediaID(src); id != 0 {
		m, err := s.DBMedia(ctx, id)
		if err != nil {
			return nil
		}
		return m.Data
	}
	if !strings.HasPrefix(src, "http://") && !strings.HasPrefix(src, "https://") {
		return nil
	}
	im := Importer{MaxBytes: 15 << 20, Client: &http.Client{Timeout: 8 * time.Second}}
	_, _, data, err := im.fetch(ctx, src)
	if err != nil {
		return nil
	}
	return data
}

// squareIcon fits an image in a size×size square (centred, its proportions
// kept) as a PNG: transparent around it, or white (opaque).
func squareIcon(data []byte, size int, opaque bool) []byte {
	if len(data) == 0 {
		return nil
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width*cfg.Height > 60_000_000 {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	w, h := cfg.Width, cfg.Height
	tw, th := size, size
	if w > h {
		th = max(1, h*size/w)
	} else {
		tw = max(1, w*size/h)
	}
	out := image.NewRGBA(image.Rect(0, 0, size, size))
	if opaque {
		draw.Draw(out, out.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	}
	x, y := (size-tw)/2, (size-th)/2
	draw.CatmullRom.Scale(out, image.Rect(x, y, x+tw, y+th), img, img.Bounds(), draw.Over, nil)
	var buf bytes.Buffer
	if (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&buf, out) != nil {
		return nil
	}
	return buf.Bytes()
}

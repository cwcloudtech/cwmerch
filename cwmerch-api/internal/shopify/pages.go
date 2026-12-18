package shopify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"

	"cwmerch-api/internal/woo"
)

// imgSrcRe finds the images of a page's HTML (their address).
var imgSrcRe = regexp.MustCompile(`(?i)(<img\b[^>]*?\bsrc\s*=\s*["'])(https?://[^"']+)(["'])`)

// localImages copies the HTML's images into cwmerch (once each) and points
// the HTML at the copies; an image that can't be downloaded keeps its
// address.
func (s *Service) localImages(ctx context.Context, h, what string, by uint64) string {
	return imgSrcRe.ReplaceAllStringFunc(h, func(m string) string {
		p := imgSrcRe.FindStringSubmatch(m)
		c, err := s.Woo.ImportURL(ctx, s.Importer, p[2], by)
		if err != nil {
			s.warn(what + ": image " + p[2] + ": " + err.Error())
			return m
		}
		return p[1] + c + p[3]
	})
}

// importPage writes a page or blog post: found again by its source mark
// only (a page with the same address that this import didn't make is never
// taken over: the new one's address gets a suffix).
func (s *Service) importPage(ctx context.Context, st *Step, p Page, blogCats map[string]uint64, opts Options, by uint64) {
	what := p.Title
	if p.Skip {
		if p.Err != nil {
			s.count(st, "failed", p.Err, what)
		} else {
			s.count(st, "skipped", nil, what)
		}
		return
	}
	id, err := s.Woo.ContentIDByImportSource(ctx, p.SourceID)
	if err != nil {
		s.count(st, "failed", err, what)
		return
	}
	if id != 0 && !opts.UpdateExisting {
		s.count(st, "skipped", nil, what)
		return
	}
	hash := p.fingerprint(opts.Images)
	html, image := p.HTML, uint64(0)
	if opts.Images {
		html = s.localImages(ctx, html, what, by)
		if p.Image != "" {
			if img, err := s.Woo.ImportImage(ctx, s.Importer, p.Image, p.Title, by); err == nil {
				image = img.ID
			} else {
				s.warn(what + ": image: " + err.Error())
			}
		}
	}
	typ := woo.TypePage
	if p.Type == woo.TypePost {
		typ = woo.TypePost
	}
	status := "draft"
	if p.Published {
		status = "publish"
	}
	if id != 0 && s.Woo.ContentImportHash(ctx, id) == hash {
		s.count(st, "unchanged", nil, what)
		return
	}
	in := woo.ContentInput{Type: &typ, Title: &p.Title, Status: &status, Content: &html, Excerpt: &p.Excerpt, PublishedAt: p.PublishedAt}
	if id == 0 {
		slug := p.Slug
		in.Slug = &slug
		in.MenuOrder = &p.MenuOrder
	}
	if image != 0 {
		in.ImageID = &image
	}
	if typ == woo.TypePost && len(p.Categories) > 0 {
		ids := []uint64{}
		for _, name := range p.Categories {
			cid, ok := blogCats[name]
			if !ok {
				cid, _ = s.Woo.EnsureBlogCategory(ctx, name)
				blogCats[name] = cid
			}
			if cid != 0 {
				ids = append(ids, cid)
			}
		}
		in.Categories = &ids
	}
	saved, err := s.Woo.SaveContent(ctx, id, in, by)
	if err != nil {
		s.count(st, "failed", err, what)
		return
	}
	if id == 0 {
		if err := s.Woo.SetContentImportSource(ctx, saved.ID, p.SourceID); err != nil {
			s.warn(what + ": " + err.Error())
		}
	}
	if err := s.Woo.SetContentSEO(ctx, saved.ID, p.SEOTitle, p.SEODescription); err != nil {
		s.warn(what + ": SEO: " + err.Error())
	}
	if err := s.Woo.SetContentImportHash(ctx, saved.ID, hash); err != nil {
		s.warn(what + ": " + err.Error())
	}
	if id == 0 {
		s.count(st, "created", nil, what)
	} else {
		s.count(st, "updated", nil, what)
	}
}

// fingerprint sums the page's source data (and whether its images were
// copied): the same one on the next import means nothing to write.
func (p Page) fingerprint(images bool) string {
	b, _ := json.Marshal(struct {
		P      Page
		Images bool
	}{p, images})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

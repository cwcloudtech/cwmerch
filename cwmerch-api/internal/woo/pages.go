package woo

import (
	"context"
	"strings"
	"time"
)

// The shop's own pages, each turned on or off from the back office and
// written with the rich text / HTML editor: "about" (about us) and "terms"
// (terms of service). An enabled page is served at /<slug> and linked from
// the footer. Kept in cwmerch_settings ("pages"), WordPress isn't modified.

// PageSlugs are the pages a shop can fill, in their footer order.
var PageSlugs = []string{"about", "terms"}

// ShopPage is one of these pages.
type ShopPage struct {
	Slug    string `json:"slug"`
	Enabled bool   `json:"enabled"`
	// HideFooter: not linked from the footer (it is by default).
	HideFooter bool `json:"hideFooter"`
	// Title is the page's title (empty: the UI's default, "About us"...)
	Title string `json:"title"`
	// Content is the HTML written with the editor.
	Content   string    `json:"content"`
	UpdatedAt time.Time `json:"updatedAt,omitempty"`
}

// PageLink is an enabled page, for the footer.
type PageLink struct {
	Slug  string `json:"slug"`
	Title string `json:"title"`
	// Footer: linked from the footer.
	Footer bool `json:"footer"`
}

func validPage(slug string) bool {
	for _, s := range PageSlugs {
		if s == slug {
			return true
		}
	}
	return false
}

func (s *Store) loadPages(ctx context.Context) map[string]ShopPage {
	stored := map[string]ShopPage{}
	_, _, _ = s.Setting(ctx, "pages", &stored)
	return stored
}

// Pages are every page, for the back office (filled or not).
func (s *Store) Pages(ctx context.Context) []ShopPage {
	stored := s.loadPages(ctx)
	out := make([]ShopPage, 0, len(PageSlugs))
	for _, slug := range PageSlugs {
		p := stored[slug]
		p.Slug = slug
		out = append(out, p)
	}
	return out
}

// SavePages writes the pages (unknown slugs are ignored). An enabled page
// needs some content.
func (s *Store) SavePages(ctx context.Context, in []ShopPage, by uint64) ([]ShopPage, error) {
	stored := s.loadPages(ctx)
	now := time.Now().UTC()
	for _, p := range in {
		if !validPage(p.Slug) {
			continue
		}
		p.Title = strings.TrimSpace(p.Title)
		p.Content = strings.TrimSpace(p.Content)
		if len(p.Title) > 200 {
			return nil, refuse(400, "errors.pageTitleTooLong", "The title is too long (200 characters at most)")
		}
		if p.Enabled && noContent(p.Content) {
			return nil, refuse(400, "errors.pageContentRequired", "An enabled page needs some content")
		}
		if old, ok := stored[p.Slug]; !ok || old.Title != p.Title || old.Content != p.Content || old.Enabled != p.Enabled || old.HideFooter != p.HideFooter {
			p.UpdatedAt = now
		} else {
			p.UpdatedAt = old.UpdatedAt
		}
		stored[p.Slug] = p
	}
	if err := s.SaveSetting(ctx, "pages", stored, by); err != nil {
		return nil, err
	}
	return s.Pages(ctx), nil
}

// PublicPage is an enabled page, its images served from their database
// copies (ErrNotFound when it's off).
func (s *Store) PublicPage(ctx context.Context, slug string) (ShopPage, error) {
	if !validPage(slug) {
		return ShopPage{}, ErrNotFound
	}
	p, ok := s.loadPages(ctx)[slug]
	if !ok || !p.Enabled || noContent(p.Content) {
		return ShopPage{}, ErrNotFound
	}
	p.Slug = slug
	s.WithHTMLCopies(ctx, &p.Content)
	return p, nil
}

// PageLinks are the enabled pages, for the header's menu and the footer.
func (s *Store) PageLinks(ctx context.Context) []PageLink {
	stored := s.loadPages(ctx)
	out := []PageLink{}
	for _, slug := range PageSlugs {
		if p, ok := stored[slug]; ok && p.Enabled && !noContent(p.Content) {
			out = append(out, PageLink{Slug: slug, Title: p.Title, Footer: !p.HideFooter})
		}
	}
	return out
}

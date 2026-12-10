package woo

import (
	"strings"
)

// The section library of the home page: each type keeps the fields it uses,
// checked here; the others are cleared (nothing else is stored).

// safeLink: a path of the shop ("/...") or an http(s) address.
func safeLink(u string) bool {
	u = strings.TrimSpace(u)
	if u == "" {
		return true
	}
	if strings.ContainsAny(u, " \t\n\"'<>\\") {
		return false
	}
	l := strings.ToLower(u)
	return (strings.HasPrefix(u, "/") && !strings.HasPrefix(u, "//")) || strings.HasPrefix(l, "https://") || strings.HasPrefix(l, "http://") ||
		strings.HasPrefix(l, "mailto:") || strings.HasPrefix(l, "tel:")
}

// sectionImage: an http(s) address or a path of the shop (uploaded media).
func sectionImage(u string) bool {
	return u == "" || safeImageURL(u) || (strings.HasPrefix(u, "/") && !strings.HasPrefix(u, "//") && !strings.ContainsAny(u, " \t\n\"'<>()\\"))
}

func badLink() error {
	return refuse(400, "errors.invalidLink", "A link must be a path of the shop (/...) or an http(s) address")
}

func badImage() error {
	return refuse(400, "errors.invalidImageUrl", "An image must be an http(s) address")
}

// hexOrEmpty keeps a #hex color, else nothing.
func hexOrEmpty(v string) string {
	v = strings.TrimSpace(v)
	if hexColor.MatchString(v) {
		return v
	}
	return ""
}

// cleanSectionLayout checks the library's fields of a section.
func cleanSectionLayout(sec *HomeSection) error {
	sec.Background, sec.TextColor = hexOrEmpty(sec.Background), hexOrEmpty(sec.TextColor)
	if sec.Type == "testimonials" {
		sec.StarColor = hexOrEmpty(sec.StarColor)
	} else {
		sec.StarColor = ""
	}
	sec.Spacing = cssKeyword(sec.Spacing, "compact", "large")
	sec.HideTitle = sec.HideTitle && titleSections[sec.Type]
	if sec.Type == "banner" {
		sec.TitleSize = "" // the banner's slide has its own look
	} else {
		sec.TitleSize = cssKeyword(sec.TitleSize, "small", "large", "xlarge")
	}
	if textSections[sec.Type] {
		sec.TextSize = cssKeyword(sec.TextSize, "small", "large")
	} else {
		sec.TextSize = ""
	}
	if !columnSections[sec.Type] || sec.Columns < 2 || sec.Columns > 6 {
		sec.Columns = 0
	}
	switch sec.Type {
	case "text", "features", "imageText":
		sec.Align = cssKeyword(sec.Align, "left", "center", "right")
	default:
		sec.Align = ""
	}
	if sec.Type == "text" {
		sec.Width = cssKeyword(sec.Width, "narrow", "full")
	} else {
		sec.Width = ""
	}

	// features: the reassurance blocks
	if sec.Type == "features" {
		items := []HomeItem{}
		for _, it := range sec.Items {
			it.Icon, it.Title, it.Text, it.Link = strings.TrimSpace(it.Icon), strings.TrimSpace(it.Title), strings.TrimSpace(it.Text), strings.TrimSpace(it.Link)
			if it.Icon == "" && it.Title == "" && it.Text == "" {
				continue
			}
			if it.Icon != "" && !tagIconName.MatchString(it.Icon) {
				return refuse(400, "errors.invalidIcon", "Unknown icon")
			}
			if !safeLink(it.Link) {
				return badLink()
			}
			if len(it.Title) > 200 || len(it.Text) > 1000 {
				return refuse(400, "errors.textTooLong", "A block's text is too long")
			}
			items = append(items, it)
		}
		if len(items) > 12 {
			items = items[:12]
		}
		sec.Items = items
		if len(items) == 0 {
			sec.Items = nil
		}
	} else {
		sec.Items = nil
	}

	// imageText: a text beside (or under) an image
	if sec.Type == "imageText" {
		sec.Image, sec.ButtonText, sec.ButtonLink = strings.TrimSpace(sec.Image), strings.TrimSpace(sec.ButtonText), strings.TrimSpace(sec.ButtonLink)
		if !sectionImage(sec.Image) {
			return badImage()
		}
		if !safeLink(sec.ButtonLink) {
			return badLink()
		}
		sec.Layout = cssKeyword(sec.Layout, "left", "right", "top")
	} else {
		sec.Image, sec.Layout, sec.ButtonText, sec.ButtonLink = "", "", "", ""
	}

	// banner: an editorial banner (one slide)
	if sec.Type == "banner" {
		if sec.Slide == nil {
			sec.Slide = &Slide{}
		}
		sl := sec.Slide
		sl.Image, sl.MobileImage, sl.ButtonLink = strings.TrimSpace(sl.Image), strings.TrimSpace(sl.MobileImage), strings.TrimSpace(sl.ButtonLink)
		if !sectionImage(sl.Image) || !sectionImage(sl.MobileImage) {
			return badImage()
		}
		if !safeLink(sl.ButtonLink) {
			return badLink()
		}
		if sl.Overlay < 0 || sl.Overlay > 90 {
			sl.Overlay = 30
		}
		sl.Align = cssKeyword(sl.Align, "left", "center", "right")
		sl.TextColor = hexOrEmpty(sl.TextColor)
		sec.Height = cssKeyword(sec.Height, "small", "medium", "large", "full")
	} else {
		sec.Slide, sec.Height = nil, ""
	}
	return nil
}

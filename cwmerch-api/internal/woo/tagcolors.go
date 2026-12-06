package woo

import (
	"crypto/rand"
	"hash/fnv"
	"math/big"
	"regexp"
	"strings"
)

// metaTagColor is the term meta holding a tag's badge color (#rrggbb).
const metaTagColor = "cwmerch_color"

// metaTagIcon is the term meta holding a tag's badge icon: a Font Awesome 6
// icon's name as the UI knows it (react-icons, "FaTruckFast"); "" = none.
const metaTagIcon = "cwmerch_icon"

var tagIconName = regexp.MustCompile(`^Fa[A-Za-z0-9]{1,60}$`)

// cleanTagIcon validates an edited icon ("" = no icon).
func cleanTagIcon(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v != "" && !tagIconName.MatchString(v) {
		return "", refuse(400, "errors.invalidIcon", "Unknown icon")
	}
	return v, nil
}

// tagPalette is where a new tag's color is picked at random: saturated
// enough for a badge, dark enough for white text.
var tagPalette = []string{
	"#e11d48", "#db2777", "#c026d3", "#9333ea", "#7c3aed", "#4f46e5",
	"#2563eb", "#0284c7", "#0891b2", "#0d9488", "#059669", "#16a34a",
	"#65a30d", "#ca8a04", "#d97706", "#ea580c", "#dc2626", "#57534e",
}

var tagHexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// RandomTagColor is a color of the palette, at random.
func RandomTagColor() string {
	n, err := rand.Int(rand.Reader, big.NewInt(int64(len(tagPalette))))
	if err != nil {
		return tagPalette[0]
	}
	return tagPalette[n.Int64()]
}

// tagColor is a tag's color: the stored one, else (a tag made before colors,
// or in WordPress) one of the palette picked from its slug, so that it stays
// the same until an administrator chooses one.
func tagColor(stored, slug string) string {
	if tagHexColor.MatchString(stored) {
		return strings.ToLower(stored)
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(slug))
	return tagPalette[h.Sum32()%uint32(len(tagPalette))]
}

// cleanTagColor validates an edited color ("" = pick one at random).
func cleanTagColor(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return RandomTagColor(), nil
	}
	if !tagHexColor.MatchString(v) {
		return "", refuse(400, "errors.invalidColor", "A color is written #rrggbb")
	}
	return strings.ToLower(v), nil
}

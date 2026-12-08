package woo

import "testing"

func TestCleanSectionTitleAndTextSizes(t *testing.T) {
	cases := []struct {
		in                  HomeSection
		hide                bool
		titleSize, textSize string
	}{
		// the product, category and categories sections can hide their title
		{HomeSection{Type: "onSale", HideTitle: true, TitleSize: "LARGE", TextSize: "small"}, true, "large", ""},
		{HomeSection{Type: "categories", HideTitle: true, TitleSize: "huge"}, true, "", ""},
		{HomeSection{Type: "category", HideTitle: true, TitleSize: "small"}, true, "small", ""},
		// an empty title already hides it: the flag is not kept
		{HomeSection{Type: "text", HideTitle: true, TitleSize: "xlarge", TextSize: "small"}, false, "xlarge", "small"},
		{HomeSection{Type: "features", TextSize: "large"}, false, "", "large"},
		{HomeSection{Type: "imageText", TextSize: "tiny"}, false, "", ""},
		// the banner's slide has its own look
		{HomeSection{Type: "banner", HideTitle: true, TitleSize: "large", TextSize: "large"}, false, "", ""},
	}
	for _, c := range cases {
		sec := c.in
		if err := cleanSectionLayout(&sec); err != nil {
			t.Fatalf("%s: %v", c.in.Type, err)
		}
		if sec.HideTitle != c.hide || sec.TitleSize != c.titleSize || sec.TextSize != c.textSize {
			t.Errorf("%s: got hide=%v title=%q text=%q, want %v %q %q", c.in.Type, sec.HideTitle, sec.TitleSize, sec.TextSize, c.hide, c.titleSize, c.textSize)
		}
	}
}

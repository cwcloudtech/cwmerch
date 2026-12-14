package prestashop

import "testing"

func TestColors(t *testing.T) {
	if asColor("F19D76") != "#f19d76" || asColor("#abc") != "#aabbcc" || asColor("red") != "" {
		t.Error("asColor")
	}
	if colorful("#ffffff") || colorful("#000000") || colorful("#777777") || !colorful("#db3484") {
		t.Error("colorful")
	}
}

func TestImageDirs(t *testing.T) {
	if imageDirs(123) != "1/2/3" || imageDirs(7) != "7" {
		t.Error(imageDirs(123))
	}
}

func TestSpecificApply(t *testing.T) {
	if p := (specific{price: -1, reduction: 0.2, percent: true}).apply(100, 20); p != 80 {
		t.Error("percent", p)
	}
	// 12 € tax included off a 100 € (tax excluded) product taxed 20 %: 10 € excluded
	if p := (specific{price: -1, reduction: 12, taxIncl: true}).apply(100, 20); p < 89.99 || p > 90.01 {
		t.Error("amount tax incl", p)
	}
	if p := (specific{price: 50, reduction: 0}).apply(100, 20); p != 50 {
		t.Error("new price", p)
	}
}

func TestUniqueHandle(t *testing.T) {
	seen := map[string]bool{}
	if uniqueHandle(seen, "robe", "Robe", 1) != "robe" || uniqueHandle(seen, "robe", "Robe", 2) != "robe-2" {
		t.Error("uniqueHandle")
	}
}

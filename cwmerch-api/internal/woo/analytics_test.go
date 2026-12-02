package woo

import "testing"

func TestMatomoBase(t *testing.T) {
	for in, want := range map[string]string{"https://stats.test/": "https://stats.test", "//stats.test/matomo/": "https://stats.test/matomo",
		"https://stats.test/matomo/matomo.php": "https://stats.test/matomo", "javascript:alert(1)": "", "stats.test": "", "https://u:p@stats.test": "", "": ""} {
		if got := matomoBase(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func TestTrackerSite(t *testing.T) {
	a := trackerSite("Jardins Sidi Amor & Cie", "https://a.test")
	if len(a) != len("jardins-sidi-amor-cie-")+8 || a[:22] != "jardins-sidi-amor-cie-" {
		t.Error(a)
	}
	if a == trackerSite("Jardins Sidi Amor & Cie", "https://b.test") || a != trackerSite("Jardins Sidi Amor & Cie", "https://A.test/") {
		t.Error("one name per instance")
	}
	if b := trackerSite("متجر", "https://a.test"); b[:8] != "cwmerch-" {
		t.Error(b)
	}
}

func TestGaID(t *testing.T) {
	for in, want := range map[string]bool{"G-ABC123DEF4": true, "GT-ABCD12": true, "UA-12345-1": false, "G-x');alert(1)//": false, "": false} {
		if gaID.MatchString(in) != want {
			t.Error(in)
		}
	}
}

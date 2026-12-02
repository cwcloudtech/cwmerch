package woo

import (
	"bytes"
	"image"
	"image/png"
	"testing"
)

func TestDeliveryDay(t *testing.T) {
	for in, want := range map[string]string{"2026-12-24": "2026-12-24", " 2026-12-24 10:00:00": "2026-12-24", "24/12/2026": "", "": "", "2026-13-01": ""} {
		if got := deliveryDay(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func TestValidWhatsApp(t *testing.T) {
	for in, want := range map[string]bool{"+216 12 345 678": true, "0021612345678": true, "+33 (0)6.12-34 56 78": true, "12345678": false, "+216": false, "+216 abc 345 678": false} {
		if got := validWhatsApp(in); got != want {
			t.Errorf("%q: %v", in, got)
		}
	}
}

func TestPrintable(t *testing.T) {
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2000, 1000)))
	cfg, format, err := image.DecodeConfig(bytes.NewReader(printable(b.Bytes())))
	if err != nil || format != "jpeg" || cfg.Width != 500 || cfg.Height != 250 {
		t.Errorf("%v %s %v", cfg, format, err)
	}
	if printable([]byte("<svg/>")) != nil {
		t.Error("an unreadable image")
	}
}

func TestWhatsAppNumber(t *testing.T) {
	for in, want := range map[string]string{"+216 12 345 678": "+216 12 345 678", "https://wa.me/21612345678": "+21612345678", "wa.me/21612345678?text=x": "+21612345678",
		"https://api.whatsapp.com/send?phone=21612345678&text=a": "+21612345678", "12345678": "", "https://evil.test/wa.me/21612345678": "", "": ""} {
		if got := WhatsAppNumber(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

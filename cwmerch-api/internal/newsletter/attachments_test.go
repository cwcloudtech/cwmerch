package newsletter

import (
	"net"
	"strings"
	"testing"
)

func TestAttachmentName(t *testing.T) {
	for in, want := range map[string]string{
		"catalogue.pdf":                   "catalogue.pdf",
		"Catalogue été.PDF":               "Catalogue été.pdf",
		`C:\\docs\\tarifs.xlsx`:           "tarifs.xlsx",
		"../../etc/liste.csv":             "liste.csv",
		"a\r\nBcc: x@y.z\".pdf":           "aBcc: x@y.z.pdf",
		"virus.exe":                       "",
		"facture.pdf.js":                  "",
		"page.html":                       "",
		"photo.webp":                      "",
		".pdf":                            "",
		"sansextension":                   "",
		"":                                "",
		strings.Repeat("é", 300) + ".pdf": strings.Repeat("é", 180) + ".pdf",
	} {
		got, ctype, ok := attachmentName(in)
		if got != want || ok != (want != "") || (ok && ctype == "") {
			t.Errorf("attachmentName(%q) = %q %q %v, want %q", in, got, ctype, ok, want)
		}
	}
}

func TestPublicIP(t *testing.T) {
	for ip, want := range map[string]bool{"93.184.216.34": true, "2606:4700::1111": true, "127.0.0.1": false, "::1": false, "10.0.0.4": false,
		"192.168.1.2": false, "169.254.169.254": false, "100.64.0.1": false, "0.0.0.0": false, "fd00::1": false, "::ffff:127.0.0.1": false, "x": false} {
		if got := publicIP(net.ParseIP(ip)); got != want {
			t.Errorf("publicIP(%s) = %v, want %v", ip, got, want)
		}
	}
}

func TestOwnFile(t *testing.T) {
	s := &Service{APIBaseURL: "https://api.shop.test"}
	for src, want := range map[string]uint64{"https://api.shop.test/v1/files/12/a.pdf": 12, "/v1/files/7/b.png": 7,
		"https://evil.test/v1/files/12/a.pdf": 0, "https://api.shop.test/v1/media/a.pdf": 0} {
		if got := s.ownFile(src); got != want {
			t.Errorf("ownFile(%s) = %d, want %d", src, got, want)
		}
	}
}

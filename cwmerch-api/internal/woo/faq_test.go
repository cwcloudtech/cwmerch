package woo

import (
	"strings"
	"testing"
)

func TestFAQRoundTrip(t *testing.T) {
	items := []FAQItem{
		{Question: "Quels moyens de paiement ?", Answer: "<p>Carte, <strong>paiement à la livraison</strong>.</p>", Open: true},
		{Question: "Livrez-vous en Tunisie <partout> ?", Answer: "<ul><li>Oui, 24-48 h</li></ul>"},
		{Question: "  ", Answer: "<p>ignorée</p>"},
	}
	page := "<p>Intro</p>\n" + FAQHTML(items) + "\n<p>Fin</p>"
	got, marked := ParseFAQ(page, false)
	if !marked || len(got) != 2 {
		t.Fatalf("%v %+v", marked, got)
	}
	if got[0] != items[0] {
		t.Errorf("got %+v", got[0])
	}
	if got[1].Question != "Livrez-vous en Tunisie <partout> ?" || got[1].Answer != items[1].Answer || got[1].Open {
		t.Errorf("got %+v", got[1])
	}
	if !strings.Contains(FAQHTML(items), "&lt;partout&gt;") {
		t.Error("the question must be escaped")
	}
}

func TestParseFAQAccordions(t *testing.T) {
	// a page without a FAQ block: its accordions (a Divi toggle converted)
	page := `<h2>Aide</h2><details open><summary>Délais ?</summary><p>3 jours</p><details><summary>Détail</summary><p>x</p></details></details>`
	if items, marked := ParseFAQ(page, false); marked || items != nil {
		t.Fatal("not a FAQ page")
	}
	items, _ := ParseFAQ(page, true)
	if len(items) != 1 || items[0].Question != "Délais ?" || !items[0].Open || !strings.Contains(items[0].Answer, "<summary>Détail</summary>") {
		t.Fatalf("%+v", items)
	}
}

func TestFAQStructuredData(t *testing.T) {
	ld := FAQStructuredData(FAQHTML([]FAQItem{{Question: "Q1", Answer: "<p>A1</p>"}}))
	if ld == nil || ld["@type"] != "FAQPage" {
		t.Fatalf("%v", ld)
	}
	q := ld["mainEntity"].([]any)[0].(map[string]any)
	if q["name"] != "Q1" || q["acceptedAnswer"].(map[string]any)["text"] != "<p>A1</p>" {
		t.Fatalf("%v", q)
	}
	if FAQStructuredData("<details><summary>x</summary>y</details>") != nil {
		t.Fatal("only a FAQ block")
	}
}

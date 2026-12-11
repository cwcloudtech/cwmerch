package woo

import "testing"

func TestCheckoutFieldValues(t *testing.T) {
	defs := []CheckoutField{
		{Key: "message_bouquet", Label: "Message", Type: "textarea", MaxLength: 20},
		{Key: "ref", Label: "Ref", Type: "text", Required: true, MaxLength: 2000},
	}
	got, err := CheckoutFieldValues(defs, map[string]string{"message_bouquet": " Bon\r\nanniversaire ", "ref": "  a   b ", "other": "x"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if got["message_bouquet"] != "Bon\nanniversaire" || got["ref"] != "a b" || len(got) != 2 {
		t.Fatalf("got %#v", got)
	}
	if _, err := CheckoutFieldValues(defs, map[string]string{"message_bouquet": "hi"}, false); err == nil {
		t.Fatal("a required field left empty is accepted")
	}
	if _, err := CheckoutFieldValues(defs, map[string]string{"ref": "x", "message_bouquet": "123456789012345678901"}, false); err == nil {
		t.Fatal("a too long value is accepted")
	}
	// admin edit: only the sent keys, "" clears
	got, err = CheckoutFieldValues(defs, map[string]string{"message_bouquet": ""}, true)
	if err != nil || len(got) != 1 || got["message_bouquet"] != "" {
		t.Fatalf("partial: %#v %v", got, err)
	}
	if f := orderFields(defs, map[string]string{"ref": "R1", "gone": "x"}); len(f) != 1 || f[0].Label != "Ref" {
		t.Fatalf("orderFields: %#v", f)
	}
}

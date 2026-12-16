package woo

import "testing"

func TestValidPhone(t *testing.T) {
	cases := []struct {
		phone, country, mode string
		want                 bool
	}{
		{"20 123 456", "TN", PhoneBasic, true},
		{"1234567", "TN", PhoneBasic, false},
		{"12345678", "TN", PhoneBasic, true},
		{"abc12345678", "TN", PhoneBasic, false},
		// international: Tunisian mobile and landline, with or without +216
		{"20 123 456", "TN", PhoneInternational, true},
		{"71 123 456", "TN", PhoneInternational, true},
		{"+216 98 123 456", "TN", PhoneInternational, true},
		{"00216 98 123 456", "", PhoneInternational, true},
		// a foreign number from a Tunisian address, with its +code
		{"+33 6 12 34 56 78", "TN", PhoneInternational, true},
		{"0612345678", "FR", PhoneInternational, true},
		{"+1 415 555 2671", "TN", PhoneInternational, true},
		// 8 digits but no such Tunisian number, too short, wrong country
		{"12345678", "TN", PhoneInternational, false},
		{"20 123 45", "TN", PhoneInternational, false},
		{"0612345678", "TN", PhoneInternational, false},
		{"+33 1", "TN", PhoneInternational, false},
	}
	for _, c := range cases {
		if got := ValidPhone(c.phone, c.country, c.mode); got != c.want {
			t.Errorf("ValidPhone(%q, %q, %s) = %v, want %v", c.phone, c.country, c.mode, got, c.want)
		}
	}
}

func TestNormalizeAddressFields(t *testing.T) {
	got := normalizeAddressFields([]AddressField{{Key: "phone", Required: true}, {Key: "email", Hidden: true}, {Key: "company", Hidden: true, Required: true}, {Key: "nope"}, {Key: "phone"}})
	if len(got) != len(AddressFieldKeys) || got[0].Key != "phone" || !got[0].Required || got[1].Key != "email" || got[1].Hidden || !got[1].Required || got[2].Required || !got[2].Hidden || got[3].Key != "firstName" || !got[3].Required {
		t.Fatalf("got %+v", got)
	}
}

func TestValidPhoneIn(t *testing.T) {
	// billed in Tunisia, delivered in France: a French number without +33 is fine
	if !ValidPhoneIn("06 12 34 56 78", []string{"TN", "FR"}, PhoneInternational) || !ValidPhoneIn("20 123 456", []string{"TN", "FR"}, PhoneInternational) {
		t.Fatal("a number of either country is valid")
	}
	if ValidPhoneIn("06 12 34 56 78", []string{"TN"}, PhoneInternational) {
		t.Fatal("a French number without +33 is not Tunisian")
	}
	if !ValidPhoneIn("12345678", nil, PhoneBasic) || ValidPhoneIn("1234", []string{"TN"}, PhoneBasic) {
		t.Fatal("basic: digits only")
	}
}

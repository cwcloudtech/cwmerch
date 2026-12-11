package woo

import (
	"testing"
	"time"
)

func TestStatesDecisionTable(t *testing.T) {
	prev := statesCache.Load()
	defer statesCache.Store(prev)
	statesCache.Store(&statesSnapshot{at: time.Now(), byCountry: map[string][]State{
		"FR": {{Code: "75", Name: "Paris", Region: "Île-de-France", Postcodes: []string{"75"}},
			{Code: "2A", Name: "Corse-du-Sud", Region: "Corse", Postcodes: []string{"200", "201"}},
			{Code: "2B", Name: "Haute-Corse", Region: "Corse", Postcodes: []string{"202", "206"}},
			{Code: "971", Name: "Guadeloupe", Postcodes: []string{"971"}}, {Code: "97", Name: "decoy", Postcodes: []string{"97"}}},
		"TN": {{Code: "Tunis", Name: "Tunis"}, {Code: "Ariana", Name: "Ariana"}, {Code: "Sfax", Name: "Sfax"}},
	}})
	for pc, want := range map[string]string{"75011": "75", "20000": "2A", "20200": "2B", "97110": "971", "97400": "97", "13001": "", "": ""} {
		if got := StateFromPostcode("fr", pc); got != want {
			t.Errorf("StateFromPostcode(%q) = %q, want %q", pc, got, want)
		}
	}
	if c, _ := CountryByCode("FR"); len(c.States) != 5 || c.HideState {
		t.Fatalf("FR states: %#v", c)
	}
	if c, _ := CountryByCode("NL"); len(c.States) != 0 || !c.HideState {
		t.Fatalf("NL: %#v", c)
	}
	d := Delivery{States: []string{"TN:Tunis", "TN:Ariana", "FR:75"}}
	cases := []struct {
		a    Address
		want bool
	}{
		{Address{Country: "TN", State: "Ariana"}, true},
		{Address{Country: "TN", State: "Sfax"}, false},
		{Address{Country: "TN"}, false},
		{Address{Country: "FR", Postcode: "75002"}, true},
		{Address{Country: "FR", Postcode: "13001"}, false},
		{Address{Country: "DE", State: "DE-BY"}, true}, // not restricted
	}
	for _, c := range cases {
		if got := d.DeliveryAllowed(c.a); got != c.want {
			t.Errorf("DeliveryAllowed(%+v) = %v", c.a, got)
		}
	}
	if n := d.DeliveryStateNames("TN"); len(n) != 2 || n[0] != "Tunis" {
		t.Errorf("names %v", n)
	}
}

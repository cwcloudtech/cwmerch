package woo

import "testing"

func TestDefaultShippingRate(t *testing.T) {
	flat := ShippingRate{ID: "flat_rate:6", Cost: 9}
	free := ShippingRate{ID: "free_shipping:7"}
	pickup := ShippingRate{ID: "local_pickup:8"}
	cases := []struct {
		rates []ShippingRate
		want  string
	}{
		{[]ShippingRate{flat}, "flat_rate:6"},
		{[]ShippingRate{flat, free}, "free_shipping:7"},
		{[]ShippingRate{free, pickup}, "free_shipping:7"}, // tie: the zone's order
		{[]ShippingRate{{ID: "a", Cost: 5, Tax: 2}, {ID: "b", Cost: 6}}, "b"},
	}
	for _, c := range cases {
		if got := c.rates[defaultShippingRate(c.rates)].ID; got != c.want {
			t.Errorf("%v: got %s, want %s", c.rates, got, c.want)
		}
	}
}

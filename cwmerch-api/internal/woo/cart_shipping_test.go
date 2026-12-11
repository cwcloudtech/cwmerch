package woo

import "testing"

func TestFreeDeliveryWins(t *testing.T) {
	rates := []ShippingRate{{MethodID: "flat_rate", Cost: 10}, {MethodID: "free_shipping"}, {MethodID: "local_pickup"}}
	if got := freeDeliveryWins(rates, 0); got != 1 {
		t.Errorf("flat rate picked: got %d, want the free shipping", got)
	}
	if got := freeDeliveryWins(rates, 2); got != 2 {
		t.Errorf("pickup picked: got %d", got)
	}
	if got := freeDeliveryWins(rates[:1], 0); got != 0 {
		t.Errorf("no free shipping: got %d", got)
	}
}

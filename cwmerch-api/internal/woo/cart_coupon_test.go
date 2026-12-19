package woo

import "testing"

// A percent coupon gives the cart's whole percent even at 0 decimals: the
// lines are rounded down, then the missing units are spread (WooCommerce's
// coupon remainder), not rounded line by line (1 + 1 + 2 = 4 instead of 5).
func TestPercentCouponRemainder(t *testing.T) {
	cases := []struct {
		name    string
		prices  []float64
		qty     []int64
		dec     int
		percent float64
		want    float64
	}{
		{"0 decimals 14+14+23", []float64{14, 14, 23}, []int64{1, 1, 1}, 0, 10, 5},
		{"0 decimals 3 x 15", []float64{15}, []int64{3}, 0, 10, 5},
		{"0 decimals 1.5 each", []float64{15, 15, 15}, []int64{1, 1, 1}, 0, 10, 5},
		{"2 decimals exact", []float64{14, 14, 23}, []int64{1, 1, 1}, 2, 10, 5.1},
		{"3 decimals", []float64{12.345, 7.891}, []int64{1, 2}, 3, 15, 4.219},
	}
	for _, c := range cases {
		cart := &Cart{}
		eligible := []int{}
		for i, p := range c.prices {
			cart.Items = append(cart.Items, CartItem{Quantity: c.qty[i], entered: p * float64(c.qty[i])})
			eligible = append(eligible, i)
		}
		got := discountLines(cart, Coupon{DiscountType: "percent", Amount: c.percent}, eligible, c.dec)
		sum := 0.0
		for _, it := range cart.Items {
			sum += it.discount
		}
		if round(got, c.dec) != c.want || round(sum, c.dec) != c.want {
			t.Errorf("%s: discount %v (lines %v), want %v", c.name, got, sum, c.want)
		}
	}
}

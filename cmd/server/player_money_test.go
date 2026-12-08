package main

import "testing"

func TestMoney(t *testing.T) {
	for _, c := range []struct {
		cent int64
		want string
	}{{10902000, "109.020,00 €"}, {5, "0,05 €"}, {123456789, "1.234.567,89 €"}, {-250050, "-2.500,50 €"}, {99900, "999,00 €"}} {
		if got := money(c.cent); got != c.want {
			t.Errorf("money(%d) = %q, erwartet %q", c.cent, got, c.want)
		}
	}
}

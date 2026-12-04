package payest

import "testing"

func TestAnnual(t *testing.T) {
	f := func(x float64) *float64 { return &x }
	for _, c := range []struct {
		p    Stated
		want float64
		ok   bool
	}{
		{Stated{Min: f(30000), Max: f(40000), Currency: "gbp"}, 35000, true},
		{Stated{Min: f(17), Currency: "GBP", Period: "hour"}, 17 * 1950, true},
		{Stated{Max: f(500), Currency: "GBP", Period: "day"}, 130000, true},
		{Stated{Min: f(25), Currency: "USD"}, 25, false},   // a rate with no period
		{Stated{Min: f(3e6), Currency: "USD"}, 3e6, false}, // not a salary
		{Stated{Min: f(30000), Currency: "GBP", Period: "fortnight"}, 0, false},
	} {
		got, _, ok := Annual(&c.p)
		if got != c.want || ok != c.ok {
			t.Errorf("%+v: %v %v", c.p, got, ok)
		}
	}
}

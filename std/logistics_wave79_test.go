package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func w79TestA(v ...any) []any {
	if v == nil {
		return []any{}
	}
	return v
}
func w79TestI(v ...int64) []any           { return w79Values(v) }
func w79TierTest(m, p int64) al.Inputs    { return al.Inputs{"minimum": m, "price": p} }
func w79LaneTest(c, u, f int64) al.Inputs { return al.Inputs{"capacity": c, "unit": u, "fixed": f} }
func w79WindowTest(a, b, s int64) al.Inputs {
	return al.Inputs{"earliest": a, "latest": b, "service": s}
}
func w79DemandTest(d, w int64) al.Inputs { return al.Inputs{"demand": d, "weight": w} }
func TestLogisticsWave79(t *testing.T) {
	a, i := w79TestA, w79TestI
	for _, r := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		key  string
		want any
	}{
		{w79Cut, al.Inputs{"stock_length": int64(10), "kerf": int64(1), "pieces": i(4, 5, 6)}, "bar_count", int64(2)},
		{w79Strip, al.Inputs{"width": int64(3), "height_limit": int64(4), "rectangles": a(al.Inputs{"width": int64(2), "height": int64(2), "rotate": false}, al.Inputs{"width": int64(1), "height": int64(2), "rotate": true})}, "height", int64(2)},
		{w79Supplier, al.Inputs{"quantity": int64(4), "suppliers": a(al.Inputs{"minimum": int64(1), "maximum": int64(4), "fixed": int64(2), "tiers": a(w79TierTest(1, 4), w79TierTest(4, 1))})}, "cost", "6"},
		{w79Transport, al.Inputs{"supply": i(2, 1), "demand": i(1, 2), "lanes": a(a(w79LaneTest(2, 1, 1), w79LaneTest(2, 1, 1)), a(w79LaneTest(2, 1, 1), w79LaneTest(2, 1, 1)))}, "cost", "5"},
		{w79Tour, al.Inputs{"travel": a(i(0, 1, 1), i(1, 0, 1), i(1, 1, 0)), "requests": a(al.Inputs{"quantity": int64(1), "pickup": w79WindowTest(2, 5, 0), "delivery": w79WindowTest(3, 7, 0)}), "capacity": int64(1), "start": int64(0), "deadline": int64(8)}, "finish", int64(4)},
		{w79Center, al.Inputs{"distances": a(i(1, 4), i(5, 1)), "count": int64(1)}, "sites", i(1)},
		{w79Coverage, al.Inputs{"distances": a(i(1, 4), i(5, 1)), "weights": i(9, 1), "radius": int64(1), "count": int64(1)}, "sites", i(0)},
		{w79News, al.Inputs{"scenarios": a(w79DemandTest(1, 1), w79DemandTest(3, 1)), "underage": int64(1), "overage": int64(1), "maximum_order": int64(5)}, "quantity", int64(1)},
		{w79FEFO, al.Inputs{"lots": a(al.Inputs{"id": "a", "arrival": int64(0), "expiry": int64(2), "quantity": int64(4)}), "demands": a(al.Inputs{"time": int64(2), "quantity": int64(1)}), "horizon": int64(3)}, "lots", a(al.Inputs{"lot": "a", "consumed": int64(0), "expired": int64(4), "remaining": int64(0)})},
		{w79Reorder, al.Inputs{"periods": a(a(w79DemandTest(0, 1), w79DemandTest(1, 1)), a(w79DemandTest(0, 1), w79DemandTest(1, 1))), "service_numerator": int64(3), "service_denominator": int64(4)}, "reorder_point", int64(1)},
		{w79Joint, al.Inputs{"capacity": i(2, 2), "initial": i(0, 0), "terminal": i(0, 0), "periods": a(al.Inputs{"demand": i(1, 1), "unit": i(2, 3), "holding": i(0, 0), "fixed": int64(4)})}, "cost", "9"},
	} {
		got, e := r.fn(t.Context(), r.in)
		if e != nil || !reflect.DeepEqual(got.(al.Inputs)[r.key], r.want) {
			t.Fatal(r.key, got, e, r.want)
		}
	}
	// All 81 length combinations of four pieces in [1,3] with stock 5/kerf1.
	for m := 0; m < 81; m++ {
		z := m
		ps := make([]int64, 4)
		for j := range ps {
			ps[j] = int64(z%3 + 1)
			z /= 3
		}
		best := 5
		for k := 1; k <= 4; k++ {
			for code := 0; code < k*k*k*k; code++ {
				u := code
				load := make([]int64, k)
				count := make([]int, k)
				ok := true
				for _, p := range ps {
					b := u % k
					u /= k
					load[b] += p
					if count[b] > 0 {
						load[b]++
					}
					count[b]++
					if load[b] > 5 {
						ok = false
					}
				}
				if ok {
					best = min(best, k)
				}
			}
		}
		got, e := w79Cut(t.Context(), al.Inputs{"stock_length": int64(5), "kerf": int64(1), "pieces": w79Values(ps)})
		if e != nil || got.(al.Inputs)["bar_count"] != int64(best) {
			t.Fatal(ps, got, e, best)
		}
	}
	// Wide exact expected cost and fixed charge; no int64 multiplication overflow.
	got, e := w79Supplier(t.Context(), al.Inputs{"quantity": int64(2), "suppliers": a(al.Inputs{"minimum": int64(1), "maximum": int64(2), "fixed": int64(math.MaxInt64), "tiers": a(w79TierTest(1, math.MaxInt64))})})
	if e != nil || got.(al.Inputs)["cost"] != "27670116110564327421" {
		t.Fatal(got, e)
	}
	for _, r := range []struct {
		fn func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{w79Cut, al.Inputs{"stock_length": int64(1), "kerf": int64(0), "pieces": i(2)}},
		{w79Transport, al.Inputs{"supply": i(1), "demand": i(2), "lanes": a(a(w79LaneTest(2, 1, 1)))}},
		{w79Reorder, al.Inputs{"periods": a(a(w79DemandTest(1, 0))), "service_numerator": int64(1), "service_denominator": int64(1)}},
	} {
		if _, e := r.fn(t.Context(), r.in); e == nil {
			t.Fatal("invalid admitted", r.in)
		}
	}
}

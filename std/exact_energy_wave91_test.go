package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"strconv"
	"testing"
)

func TestEnergyWave91Fixture(t *testing.T) {
	load := func(name string) al.Inputs {
		b, e := os.ReadFile("../examples/energy-wave91/" + name)
		if e != nil {
			t.Fatal(e)
		}
		v, e := al.Decode(b)
		if e != nil {
			t.Fatal(e)
		}
		return v.(al.Inputs)
	}
	in, want := load("input.json"), load("expected.json")
	fns := []struct {
		k      string
		fields []string
		f      func(context.Context, al.Inputs) (any, error)
	}{
		{"register", []string{"readings", "modulus"}, e91Register},
		{"bill", []string{"usage", "rates"}, e91Bill},
		{"compare", []string{"left", "right", "maximum_usage"}, e91Compare},
		{"peak", []string{"rates", "window"}, e91Peak},
		{"coincident", []string{"intervals"}, e91Coincident},
		{"duration", []string{"intervals"}, e91Duration},
		{"storage", []string{"initial", "capacity", "steps", "charge_efficiency", "discharge_efficiency", "retention"}, e91Storage},
		{"degree", []string{"knots", "threshold"}, e91Degree},
		{"curtail", []string{"intervals", "remaining_energy"}, e91Curtail},
		{"net", []string{"imports", "exports"}, e91Net},
	}
	result := map[string]any{}
	eq := func(k string, v any) {
		a, e := json.Marshal(v)
		if e != nil {
			t.Fatal(e)
		}
		b, e := json.Marshal(want[k])
		if e != nil || !bytes.Equal(a, b) {
			t.Fatalf("%s got=%s want=%s err=%v", k, a, b, e)
		}
	}
	for _, f := range fns {
		x := al.Inputs{}
		for _, p := range f.fields {
			x[p] = in[f.k+"_"+p]
		}
		v, e := f.f(t.Context(), x)
		if e != nil {
			t.Fatal(f.k, e)
		}
		eq(f.k, v)
		result[f.k] = v
	}
	total, e := strconv.ParseInt(result["register"].(al.Inputs)["known_total"].(string), 10, 64)
	if e != nil {
		t.Fatal(e)
	}
	v, e := e91Tier(t.Context(), al.Inputs{"usage": total, "fixed": in["tier_fixed"], "tiers": in["tier_tiers"]})
	if e != nil {
		t.Fatal(e)
	}
	eq("tier", v)
}
func TestEnergyWave91Boundaries(t *testing.T) {
	row := func(a, b, c int64, key string) al.Inputs { return al.Inputs{"start": a, "end": b, key: c} }
	ratio := func(n, d int64) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	tariff := al.Inputs{"fixed": int64(0), "tiers": []any{al.Inputs{"limit": nil, "price": int64(1)}}}
	cases := []struct {
		f  func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{e91Register, al.Inputs{"modulus": int64(10), "readings": []any{al.Inputs{"tick": int64(0), "reading": int64(9), "wraps": int64(0), "break_before": false}, al.Inputs{"tick": int64(1), "reading": int64(1), "wraps": int64(0), "break_before": false}}}},
		{e91Bill, al.Inputs{"usage": []any{row(0, 4, 1, "amount")}, "rates": []any{row(0, 2, 1, "price")}}},
		{e91Tier, al.Inputs{"usage": int64(2), "fixed": int64(0), "tiers": []any{al.Inputs{"limit": int64(2), "price": int64(1)}}}},
		{e91Compare, al.Inputs{"left": tariff, "right": tariff, "maximum_usage": int64(-1)}},
		{e91Peak, al.Inputs{"rates": []any{row(0, 1, 2, "rate")}, "window": int64(2)}},
		{e91Coincident, al.Inputs{"intervals": []any{al.Inputs{"duration": int64(1), "loads": []any{int64(1)}}, al.Inputs{"duration": int64(1), "loads": []any{int64(1), int64(2)}}}}},
		{e91Duration, al.Inputs{"intervals": []any{al.Inputs{"duration": int64(0), "rate": int64(1)}}}},
		{e91Storage, al.Inputs{"initial": int64(0), "capacity": int64(1), "steps": []any{al.Inputs{"charge": int64(0), "discharge": int64(1)}}, "charge_efficiency": ratio(1, 1), "discharge_efficiency": ratio(1, 1), "retention": ratio(1, 1)}},
		{e91Degree, al.Inputs{"knots": []any{al.Inputs{"tick": int64(1), "temperature": int64(1)}, al.Inputs{"tick": int64(1), "temperature": int64(2)}}, "threshold": int64(0)}},
		{e91Curtail, al.Inputs{"intervals": []any{al.Inputs{"duration": int64(1), "rate": int64(1)}}, "remaining_energy": int64(2)}},
		{e91Net, al.Inputs{"imports": []any{row(0, 1, 1, "rate")}, "exports": []any{row(0, 2, 1, "rate")}}},
	}
	for i, c := range cases {
		v, e := c.f(t.Context(), c.in)
		if e == nil || v != nil {
			t.Fatalf("case%d did not wholly refuse: %v %v", i, v, e)
		}
	}
	v, e := e91Peak(t.Context(), al.Inputs{"rates": []any{row(-9223372036854775808, 9223372036854775807, 9223372036854775807, "rate")}, "window": int64(9223372036854775807)})
	if e != nil || v.(al.Inputs)["start"] != int64(-9223372036854775808) || v.(al.Inputs)["average_rate"] != "9223372036854775807" {
		t.Fatal("widened peak", v, e)
	}
	v, e = e91Curtail(t.Context(), al.Inputs{"intervals": []any{al.Inputs{"duration": int64(2), "rate": int64(2)}, al.Inputs{"duration": int64(1), "rate": int64(4)}}, "remaining_energy": int64(7)})
	if e != nil || v.(al.Inputs)["minimum_peak"] != "3" {
		t.Fatal("cap inverse", v, e)
	}
}

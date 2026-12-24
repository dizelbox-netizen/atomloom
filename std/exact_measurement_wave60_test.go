package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"os"
	"testing"
)

func TestMeasurementWave60ExactExample(t *testing.T) {
	read := func(p string) al.Inputs {
		b, e := os.ReadFile(p)
		if e != nil {
			t.Fatal(e)
		}
		v, e := al.Decode(b)
		if e != nil {
			t.Fatal(e)
		}
		return v.(al.Inputs)
	}
	d := read("../examples/measurement-wave60/input.json")
	want := read("../examples/measurement-wave60/expected.json")
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"cross", m60Cross, []string{"measurements"}}, {"nested", m60Nested, []string{"measurements"}}, {"uncertainty", m60Uncertainty, []string{"coefficients", "covariance"}}, {"guard", m60Guard, []string{"rows", "lower", "upper"}}, {"capability", m60Capability, []string{"samples", "lower", "upper"}}, {"mandel", m60Mandel, []string{"groups"}}, {"cochran", m60Cochran, []string{"groups"}}, {"deming", m60Deming, []string{"pairs", "lambda_numerator", "lambda_denominator"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := al.Inputs{}
			for _, k := range c.keys {
				in[k] = d[k]
			}
			got, e := c.fn(t.Context(), in)
			a, _ := json.Marshal(got)
			b, _ := json.Marshal(want[c.name])
			if e != nil || !bytes.Equal(a, b) {
				t.Fatal(e, string(a), string(b))
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if v, e := c.fn(ctx, in); v != nil || !al.Is(e, al.Canceled) {
				t.Fatal("cancellation", v, e)
			}
		})
	}
}
func TestMeasurementWave60Boundaries(t *testing.T) {
	ints := func(x ...int64) []any {
		a := []any{}
		for _, v := range x {
			a = append(a, v)
		}
		return a
	}
	assert := func(fn func(context.Context, al.Inputs) (any, error), in al.Inputs, key string, want any) {
		t.Helper()
		v, e := fn(t.Context(), in)
		if e != nil {
			t.Fatal(e)
		}
		if got := v.(al.Inputs)[key]; got != want {
			t.Fatalf("%s got %v want %v", key, got, want)
		}
	}
	invalid := func(fn func(context.Context, al.Inputs) (any, error), in al.Inputs) {
		t.Helper()
		if v, e := fn(t.Context(), in); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal("invalid", v, e)
		}
	}
	invalid(m60Uncertainty, al.Inputs{"coefficients": ints(1, 1), "covariance": []any{ints(0, 1), ints(1, 2)}})
	invalid(m60Uncertainty, al.Inputs{"coefficients": ints(1, 1), "covariance": []any{ints(1, 2), ints(2, 1)}})
	assert(m60Uncertainty, al.Inputs{"coefficients": ints(9, 2), "covariance": []any{ints(0, 0), ints(0, 1)}}, "variance", "4")
	invalid(m60Capability, al.Inputs{"samples": []any{true, int64(0)}, "lower": int64(0), "upper": int64(1)})
	assert(m60Capability, al.Inputs{"samples": ints(2, 3), "lower": int64(0), "upper": int64(1)}, "cpk_sign", int64(-1))
	assert(m60Capability, al.Inputs{"samples": ints(2, 2), "lower": int64(0), "upper": int64(1)}, "cp_squared", nil)
	z := []any{[]any{ints(-1, 1), ints(-1, 1)}, []any{ints(-1, 1), ints(-1, 1)}}
	assert(m60Cross, al.Inputs{"measurements": z}, "interaction_variance", "-1")
	assert(m60Nested, al.Inputs{"measurements": z}, "nested_part_variance", "-1")
	assert(m60Cochran, al.Inputs{"groups": []any{ints(0, 0), ints(1, 1)}}, "ratio", nil)
	invalid(m60Mandel, al.Inputs{"groups": []any{ints(0, 1), ints(0, 1, 2)}})
	invalid(m60Deming, al.Inputs{"pairs": []any{al.Inputs{"x": int64(0), "y": int64(1)}, al.Inputs{"x": int64(1), "y": int64(1)}}, "lambda_numerator": int64(1), "lambda_denominator": int64(1)})
	rows := []any{al.Inputs{"value": int64(math.MinInt64), "uncertainty": int64(math.MaxInt64)}}
	v, e := m60Guard(t.Context(), al.Inputs{"rows": rows, "lower": int64(math.MinInt64), "upper": int64(math.MaxInt64)})
	if e != nil {
		t.Fatal(e)
	}
	if got := v.([]any)[0].(al.Inputs)["interval_lower"]; got != "-18446744073709551615" {
		t.Fatal(got)
	}
}

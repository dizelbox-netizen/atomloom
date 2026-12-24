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

func TestTimeSeriesWave68ExactExample(t *testing.T) {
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
	d := read("../examples/timeseries-wave68/input.json")
	want := read("../examples/timeseries-wave68/expected.json")
	cases := []struct {
		name  string
		fn    func(context.Context, al.Inputs) (any, error)
		keys  []string
		alias string
	}{
		{"dtw", t68DTW, []string{"left", "right", "radius"}, ""}, {"frechet", t68Frechet, []string{"left", "right", "radius"}, ""}, {"recurrence", t68RQA, []string{"samples", "tolerance", "theiler", "minimum_run"}, ""}, {"variance_ratio", t68VR, []string{"increments", "lags"}, ""}, {"seasonal", t68Season, []string{"samples", "period"}, "seasonal_samples"}, {"segments", t68Segments, []string{"samples", "segments", "minimum_size"}, ""}, {"ar", t68AR, []string{"samples", "order"}, "ar_samples"}, {"stability", t68Schur, []string{"coefficients", "denominator"}, ""}, {"kalman", t68Kalman, []string{"samples", "transition", "process_variance", "observation_variance", "initial_mean", "initial_variance"}, "kalman_samples"}, {"hp", t68HP, []string{"samples", "lambda"}, "hp_samples"}, {"dfa", t68DFA, []string{"samples", "scales"}, "dfa_samples"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := al.Inputs{}
			for _, k := range c.keys {
				v := k
				if k == "samples" && c.alias != "" {
					v = c.alias
				}
				in[k] = d[v]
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
				t.Fatal("cancel", v, e)
			}
		})
	}
}
func TestTimeSeriesWave68Boundaries(t *testing.T) {
	ints := func(x ...int64) []any {
		a := []any{}
		for _, v := range x {
			a = append(a, v)
		}
		return a
	}
	rat := func(n, d int64) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	reject := func(f func(context.Context, al.Inputs) (any, error), in al.Inputs, code al.Code) {
		t.Helper()
		if v, e := f(t.Context(), in); v != nil || !al.Is(e, code) {
			t.Fatal(v, e)
		}
	}
	check := func(f func(context.Context, al.Inputs) (any, error), in al.Inputs, w any) {
		t.Helper()
		v, e := f(t.Context(), in)
		a, _ := json.Marshal(v)
		b, _ := json.Marshal(w)
		if e != nil || !bytes.Equal(a, b) {
			t.Fatal(e, string(a), string(b))
		}
	}
	for _, f := range []func(context.Context, al.Inputs) (any, error){t68DTW, t68Frechet} {
		reject(f, al.Inputs{"left": ints(0), "right": ints(0, 1), "radius": int64(0)}, al.Invalid)
		check(f, al.Inputs{"left": ints(math.MinInt64), "right": ints(math.MaxInt64), "radius": int64(0)}, al.Inputs{"cost_squared": "340282366920938463426481119284349108225", "path": []any{al.Inputs{"left_ordinal": int64(0), "right_ordinal": int64(0)}}})
	}
	check(t68RQA, al.Inputs{"samples": ints(0, 1), "tolerance": int64(0), "theiler": int64(0), "minimum_run": int64(2)}, al.Inputs{"eligible_cells": int64(2), "recurrence_cells": int64(0), "diagonal_run_cells": int64(0), "vertical_run_cells": int64(0), "recurrence_rate": "0", "determinism": nil, "laminarity": nil})
	reject(t68VR, al.Inputs{"increments": ints(1, 1, 1), "lags": ints(2)}, al.Invalid)
	reject(t68Season, al.Inputs{"samples": ints(1, 2, 3, 4, 5, 6, 7), "period": int64(2)}, al.Invalid)
	check(t68Segments, al.Inputs{"samples": ints(5, 5, 5), "segments": int64(2), "minimum_size": int64(1)}, al.Inputs{"total_sse": "0", "segments": []any{al.Inputs{"start": int64(0), "end": int64(1), "mean": "5", "sse": "0"}, al.Inputs{"start": int64(1), "end": int64(3), "mean": "5", "sse": "0"}}})
	reject(t68AR, al.Inputs{"samples": ints(1, 1, 1, 1), "order": int64(1)}, al.Invalid)
	check(t68Schur, al.Inputs{"coefficients": ints(0, -1), "denominator": int64(1)}, al.Inputs{"strictly_stable": false, "failing_degree": int64(2)})
	check(t68Schur, al.Inputs{"coefficients": ints(4, 3, -1), "denominator": int64(12)}, al.Inputs{"strictly_stable": true, "failing_degree": nil})
	reject(t68Kalman, al.Inputs{"samples": ints(1), "transition": rat(0, 1), "process_variance": rat(0, 1), "observation_variance": rat(1, 1), "initial_mean": int64(0), "initial_variance": rat(1, 1)}, al.Invalid)
	check(t68HP, al.Inputs{"samples": ints(math.MinInt64, 0, math.MaxInt64), "lambda": rat(0, 1)}, []any{al.Inputs{"ordinal": int64(0), "trend": "-9223372036854775808", "cycle": "0"}, al.Inputs{"ordinal": int64(1), "trend": "0", "cycle": "0"}, al.Inputs{"ordinal": int64(2), "trend": "9223372036854775807", "cycle": "0"}})
	check(t68DFA, al.Inputs{"samples": ints(4, 4, 4, 4, 4, 4), "scales": ints(3)}, []any{al.Inputs{"scale": int64(3), "blocks": int64(2), "covered": int64(6), "fluctuation_squared": "0"}})
}

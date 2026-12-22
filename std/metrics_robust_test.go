package std

import (
	"context"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestRobustMetricAtoms(t *testing.T) {
	var r al.Registry
	if e := registerRobustMetrics(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(op string, in al.Inputs) (any, error) {
		return c.Invoke(context.Background(), "metrics."+op+"@1.0.0", in, al.Limits{Bytes: 4 << 20})
	}
	const lo = int64(math.MinInt64)
	const hi = int64(math.MaxInt64)
	xs := func(values ...int64) []any {
		out := make([]any, len(values))
		for i, v := range values {
			out[i] = v
		}
		return out
	}
	spread := func(values ...int64) al.Inputs { return al.Inputs{"samples": xs(values...)} }
	result := func(n, q1, median, q3, iqr, mad int64) al.Inputs {
		return al.Inputs{"count": n, "q1": q1, "median": median, "q3": q3, "iqr": iqr, "mad": mad}
	}
	weighted := func(p int64, rows ...any) al.Inputs {
		return al.Inputs{"samples": append([]any{}, rows...), "percentile": p}
	}
	w := func(v, w int64) al.Inputs { return al.Inputs{"value": v, "weight": w} }
	tooMany := make([]any, metricMaxSamples+1)
	for i := range tooMany {
		tooMany[i] = w(0, 1)
	}
	data := xs(100, 0, 1, 2)
	for _, tc := range []struct {
		op   string
		in   al.Inputs
		want any
		code al.Code
	}{
		{"robust_spread_int", al.Inputs{"samples": data}, result(4, 0, 1, 2, 2, 1), ""},
		{"robust_spread_int", spread(2, 8), result(2, 2, 2, 8, 6, 0), ""},
		{"robust_spread_int", spread(lo, lo, lo, lo, hi), result(5, lo, lo, lo, 0, 0), ""},
		{"robust_spread_int", spread(hi), result(1, hi, hi, hi, 0, 0), ""},
		{"robust_spread_int", spread(lo, -1, hi), nil, al.Invalid},
		{"robust_spread_int", spread(), nil, al.Invalid},
		{"robust_spread_int", al.Inputs{"samples": []any{"5"}}, nil, al.Invalid},
		{"robust_spread_int", al.Inputs{"samples": make([]any, metricMaxSamples+1)}, nil, al.Limit},
		{"weighted_quantile_int", weighted(50, w(hi, hi), w(lo, hi)), lo, ""},
		{"weighted_quantile_int", weighted(51, w(hi, hi), w(lo, hi)), hi, ""},
		{"weighted_quantile_int", weighted(50, w(hi, 1), w(0, hi), w(lo, 2)), int64(0), ""},
		{"weighted_quantile_int", weighted(90, w(2, 2), w(1, 1), w(2, 6), w(3, 1)), int64(2), ""},
		{"weighted_quantile_int", weighted(91, w(2, 2), w(1, 1), w(2, 6), w(3, 1)), int64(3), ""},
		{"weighted_quantile_int", weighted(100, w(-5, 3), w(-10, 7)), int64(-5), ""},
		{"weighted_quantile_int", weighted(1, w(-5, 3), w(-10, 7)), int64(-10), ""},
		{"weighted_quantile_int", weighted(50), nil, al.Invalid},
		{"weighted_quantile_int", weighted(0, w(1, 1)), nil, al.Invalid},
		{"weighted_quantile_int", weighted(101, w(1, 1)), nil, al.Invalid},
		{"weighted_quantile_int", weighted(50, w(2, 0)), nil, al.Invalid},
		{"weighted_quantile_int", weighted(50, w(2, -1)), nil, al.Invalid},
		{"weighted_quantile_int", weighted(50, al.Inputs{"value": int64(1), "weight": "2"}), nil, al.Invalid},
		{"weighted_quantile_int", weighted(50, al.Inputs{"value": int64(1), "weight": int64(2), "extra": true}), nil, al.Invalid},
		{"weighted_quantile_int", weighted(50, tooMany...), nil, al.Limit},
	} {
		got, e := call(tc.op, tc.in)
		if tc.code != "" {
			if got != nil || !al.Is(e, tc.code) {
				t.Fatalf("%s want %s got %v (%v)", tc.op, tc.code, got, e)
			}
		} else if e != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%s want %v got %v (%v)", tc.op, tc.want, got, e)
		}
	}
	if !reflect.DeepEqual(data, xs(100, 0, 1, 2)) {
		t.Fatal("input mutated")
	}
}

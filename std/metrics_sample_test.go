package std

import (
	"context"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestMetricSamples(t *testing.T) {
	var r al.Registry
	if err := metricSamples(&r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	ints := func(values ...int64) []any {
		out := make([]any, len(values))
		for n, x := range values {
			out[n] = x
		}
		return out
	}
	row := func(id string, samples []any) al.Inputs { return al.Inputs{"window": id, "samples": samples} }
	a := make([]any, 100)
	for n := range a {
		a[n] = int64(100)
	}
	a[0] = int64(250)
	b := ints(1000, 1000)
	many := make([]any, metricMaxSamples)
	for n := range many {
		many[n] = int64(0)
	}
	w := []any{row("A", a), row("B", b), row("C", ints())}
	pooled := append(append([]any{}, a...), b...)
	for _, tc := range []struct {
		name string
		in   al.Inputs
		want any
		code al.Code
	}{
		{"percentile_nearest_rank", al.Inputs{"samples": pooled, "percentile": int64(95)}, int64(100), ""},
		{"percentile_nearest_rank", al.Inputs{"samples": ints(math.MaxInt64, math.MinInt64), "percentile": int64(100)}, int64(math.MaxInt64), ""},
		{"percentile_nearest_rank", al.Inputs{"samples": ints(3, 2, 1), "percentile": int64(34)}, int64(2), ""},
		{"percentile_nearest_rank", al.Inputs{"samples": ints(), "percentile": int64(95)}, nil, al.Invalid},
		{"percentile_nearest_rank", al.Inputs{"samples": ints(1), "percentile": int64(101)}, nil, al.Invalid},
		{"threshold_count", al.Inputs{"samples": pooled, "threshold": int64(250)}, al.Inputs{"good": int64(100), "total": int64(102)}, ""},
		{"threshold_count", al.Inputs{"samples": ints(), "threshold": int64(250)}, al.Inputs{"good": int64(0), "total": int64(0)}, ""},
		{"threshold_count", al.Inputs{"samples": []any{"100"}, "threshold": int64(250)}, nil, al.Invalid},
		{"threshold_count", al.Inputs{"samples": append(append([]any{}, many...), int64(0)), "threshold": int64(0)}, nil, al.Limit},
		{"histogram", al.Inputs{"samples": pooled, "bounds": ints(100, 250)}, al.Inputs{"bounds": ints(100, 250), "counts": ints(99, 1, 2)}, ""},
		{"histogram", al.Inputs{"samples": ints(), "bounds": ints(0)}, al.Inputs{"bounds": ints(0), "counts": ints(0, 0)}, ""},
		{"histogram", al.Inputs{"samples": ints(1), "bounds": ints(2, 2)}, nil, al.Invalid},
		{"pool_windows", al.Inputs{"windows": w}, pooled, ""},
		{"pool_windows", al.Inputs{"windows": []any{row("C", ints())}}, ints(), ""},
		{"pool_windows", al.Inputs{"windows": []any{row("A", many), row("B", ints(0))}}, nil, al.Limit},
		{"window_percentiles", al.Inputs{"windows": w, "percentile": int64(95)}, []any{al.Inputs{"window": "A", "p": int64(100)}, al.Inputs{"window": "B", "p": int64(1000)}}, ""},
		{"window_percentiles", al.Inputs{"windows": []any{row("A", ints()), row("A", ints())}, "percentile": int64(95)}, nil, al.Invalid},
		{"window_percentiles", al.Inputs{"windows": []any{row("A", many), row("B", ints(0))}, "percentile": int64(95)}, nil, al.Limit},
	} {
		got, err := c.Invoke(context.Background(), "metrics."+tc.name+"@1.0.0", tc.in, al.Limits{Bytes: 2 << 20})
		if tc.code != "" {
			if !al.Is(err, tc.code) {
				t.Fatalf("%s: got (%v, %v), want code %s", tc.name, got, err, tc.code)
			}
		} else if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%s: got (%v, %v), want %v", tc.name, got, err, tc.want)
		}
	}
	if a[0] != int64(250) || pooled[0] != int64(250) {
		t.Fatal("operation mutated sample input")
	}
}

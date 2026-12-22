package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"slices"
	"testing"
)

func TestMetricSeriesInvoke(t *testing.T) {
	r := new(al.Registry)
	if e := metricSeries(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	a := func(v ...int64) []any {
		out := make([]any, len(v))
		for i, n := range v {
			out[i] = n
		}
		return out
	}
	huge := make([]any, metricsSeriesMaxSamples+1)
	for i := range huge {
		huge[i] = int64(0)
	}
	for _, tc := range []struct {
		name, op string
		samples  []any
		params   al.Inputs
		want     any
		err      al.Code
	}{
		{"ordered differences", "deltas", a(7, 3, 3, 10), nil, a(-4, 0, 7), ""},
		{"empty differences", "deltas", a(), nil, a(), ""},
		{"delta exceeds positive range", "deltas", a(-1, math.MaxInt64), nil, nil, al.Invalid},
		{"delta exceeds negative range", "deltas", a(1, math.MinInt64), nil, nil, al.Invalid},
		{"strict sample type", "deltas", []any{"42"}, nil, nil, al.Invalid},
		{"sample limit", "deltas", huge, nil, nil, al.Limit},
		{"rolling exact intermediate", "rolling_sum", a(-1, math.MaxInt64, 1, -1), al.Inputs{"size": int64(3)}, a(math.MaxInt64, math.MaxInt64), ""},
		{"rolling full only", "rolling_sum", a(2, -1, 5, 8), al.Inputs{"size": int64(2)}, a(1, 4, 13), ""},
		{"rolling empty", "rolling_sum", a(1), al.Inputs{"size": int64(2)}, a(), ""},
		{"rolling size zero", "rolling_sum", a(), al.Inputs{"size": int64(0)}, nil, al.Invalid},
		{"rolling size limit", "rolling_sum", a(), al.Inputs{"size": int64(16385)}, nil, al.Limit},
		{"rolling unrepresentable output", "rolling_sum", a(math.MaxInt64, 1, -1), al.Inputs{"size": int64(2)}, nil, al.Invalid},
		{"violation equality splits and trailing closes", "violation_runs", a(3, 4, 2, 6, 0, 9, 8), al.Inputs{"threshold": int64(2)}, []any{al.Inputs{"start": int64(0), "end": int64(2), "count": int64(2)}, al.Inputs{"start": int64(3), "end": int64(4), "count": int64(1)}, al.Inputs{"start": int64(5), "end": int64(7), "count": int64(2)}}, ""},
		{"no violation", "violation_runs", a(0, 2), al.Inputs{"threshold": int64(2)}, a(), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := al.Inputs{"samples": tc.samples}
			for k, v := range tc.params {
				in[k] = v
			}
			original := append(make([]any, 0, len(tc.samples)), tc.samples...)
			got, e := c.Invoke(context.Background(), "metrics."+tc.op+"@1.0.0", in, al.Limits{})
			if tc.err != "" {
				if !al.Is(e, tc.err) || got != nil {
					t.Fatalf("got %v %v; want %s", got, e, tc.err)
				}
			} else if e != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v %v; want %v", got, e, tc.want)
			}
			if !reflect.DeepEqual(tc.samples, original) {
				t.Fatal("sample input mutated")
			}
		})
	}
}

func TestMetricSeriesExtrema(t *testing.T) {
	r := new(al.Registry)
	if err := metricSeries(r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(raw []any, n int64) (any, error) {
		return c.Invoke(context.Background(), "metrics.rolling_extrema_int@1.0.0",
			al.Inputs{"samples": raw, "size": n}, al.Limits{Bytes: 4 << 20})
	}
	for _, series := range [][]int64{
		{}, {1}, {3, 2, 1}, {-1, -1, 1, -1}, {math.MinInt64, 0, math.MaxInt64, math.MaxInt64, math.MinInt64},
	} {
		raw := make([]any, len(series))
		for i, value := range series {
			raw[i] = value
		}
		for n := 1; n <= len(series)+1; n++ {
			want := []any{}
			for start := 0; start+n <= len(series); start++ {
				window := series[start : start+n]
				want = append(want, al.Inputs{"start": int64(start), "end": int64(start + n), "min": slices.Min(window), "max": slices.Max(window)})
			}
			if got, err := call(raw, int64(n)); err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("%v size %d: got %v (%v), want %v", series, n, got, err, want)
			}
		}
	}
	for _, tc := range []struct {
		raw  []any
		size int64
		code al.Code
	}{
		{[]any{}, 0, al.Invalid}, {[]any{}, metricsSeriesMaxSamples + 1, al.Limit},
		{[]any{"bad"}, 2, al.Invalid}, {make([]any, metricsSeriesMaxSamples+1), 1, al.Limit},
	} {
		if got, err := call(tc.raw, tc.size); got != nil || !al.Is(err, tc.code) {
			t.Fatalf("expected rejection %v: got %v (%v)", tc.code, got, err)
		}
	}
}

func TestMetricMaxDropOrderedOracle(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	invoke := func(samples []any) (any, error) {
		return c.Invoke(context.Background(), "metrics.max_drop_int@1.0.0", al.Inputs{"samples": samples}, al.Limits{})
	}
	// Enumerate every sequence of length 1..6 over four small levels and compare
	// against the all-pairs definition, with the same documented ordering.
	for n := 1; n <= 6; n++ {
		for mask := 0; mask < (1 << (2 * n)); mask++ {
			xs := make([]any, n)
			want := al.Inputs{"drop": int64(0), "peak_index": nil, "trough_index": nil}
			for j := 0; j < n; j++ {
				xs[j] = int64((mask>>(2*j))&3) - 2
				for i := 0; i < j; i++ {
					if d := xs[i].(int64) - xs[j].(int64); d > want["drop"].(int64) {
						want["drop"], want["peak_index"], want["trough_index"] = d, int64(i), int64(j)
					}
				}
			}
			got, err := invoke(xs)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatal(xs, got, want, err)
			}
		}
	}
	got, err := invoke([]any{int64(-1), int64(math.MinInt64)})
	if err != nil || got.(al.Inputs)["drop"] != int64(math.MaxInt64) {
		t.Fatal(got, err)
	}
	for _, tc := range []struct {
		xs   []any
		code al.Code
	}{
		{[]any{}, al.Invalid},
		{[]any{int64(0), int64(math.MinInt64)}, al.Invalid},
		{[]any{int64(7), "4"}, al.Invalid},
		{make([]any, metricsSeriesMaxSamples+1), al.Limit},
	} {
		if _, err := invoke(tc.xs); al.CodeOf(err) != tc.code {
			t.Fatal(tc.code, err)
		}
	}
}

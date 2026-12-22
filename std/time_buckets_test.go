package std

import (
	"context"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestTimeBucketAtoms(t *testing.T) {
	var r al.Registry
	if e := registerTimeBuckets(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	invoke := func(op string, in al.Inputs) (any, error) {
		return c.Invoke(context.Background(), op+"@1.0.0", in, al.Limits{Bytes: 4 << 20})
	}
	bounds := func(t, o, w int64) al.Inputs { return al.Inputs{"time": t, "origin": o, "width": w} }
	bucket := func(start, end int64) al.Inputs { return al.Inputs{"start": start, "end": end} }
	sample := func(t, v int64) al.Inputs { return al.Inputs{"time": t, "value": v} }
	series := func(samples []any, o, w, through int64) al.Inputs {
		return al.Inputs{"samples": samples, "origin": o, "width": w, "through": through}
	}
	stats := func(a, b, n, sum, min, max int64) al.Inputs {
		return al.Inputs{"start": a, "end": b, "count": n, "sum": sum, "min": min, "max": max}
	}
	last := func(a, b, time, value int64) al.Inputs {
		return al.Inputs{"start": a, "end": b, "time": time, "value": value}
	}
	const max = int64(math.MaxInt64)
	const min = int64(math.MinInt64)
	data := []any{sample(10, 99), sample(-1, 5), sample(-3, 4), sample(-8, 1), sample(0, 8), sample(-1, 7), sample(9, 60)}
	many := make([]any, timeBucketSampleLimit+1)
	for i := range many {
		many[i] = sample(0, 1)
	}
	groups := make([]any, timeBucketCountLimit+1)
	for i := range groups {
		groups[i] = sample(int64(i), 1)
	}
	for _, tc := range []struct {
		op   string
		in   al.Inputs
		want any
		code al.Code
	}{
		{"time.bucket_bounds", bounds(-1, 0, 5), bucket(-5, 0), ""},
		{"time.bucket_bounds", bounds(-3, 2, 5), bucket(-3, 2), ""},
		{"time.bucket_bounds", bounds(-4, 2, 5), bucket(-8, -3), ""},
		{"time.bucket_bounds", bounds(min, max, 1), bucket(min, min+1), ""},
		{"time.bucket_bounds", bounds(max-1, min, 1), bucket(max-1, max), ""},
		{"time.bucket_bounds", bounds(max, 0, 1), nil, al.Limit},
		{"time.bucket_bounds", bounds(min, 0, 5), nil, al.Limit},
		{"time.bucket_bounds", bounds(0, 0, 0), nil, al.Invalid},
		{"metrics.bucket_stats_int", series(data, 2, 5, 10), []any{stats(-8, -3, 1, 1, 1, 1), stats(-3, 2, 4, 24, 4, 8)}, ""},
		{"metrics.bucket_last_int", series(data, 2, 5, 10), []any{last(-8, -3, -8, 1), last(-3, 2, 0, 8)}, ""},
		{"metrics.bucket_last_int", series(data, 0, 5, 0), []any{last(-10, -5, -8, 1), last(-5, 0, -1, 7)}, ""},
		{"metrics.bucket_stats_int", series([]any{sample(0, max), sample(0, 1), sample(0, -1)}, 0, 1, 1), []any{stats(0, 1, 3, max, -1, max)}, ""},
		{"metrics.bucket_stats_int", series([]any{sample(0, max), sample(0, 1)}, 0, 1, 1), nil, al.Invalid},
		{"metrics.bucket_stats_int", series([]any{sample(-1, 90), sample(2, max), sample(2, max)}, 0, 5, 4), []any{stats(-5, 0, 1, 90, 90, 90)}, ""},
		{"metrics.bucket_stats_int", series([]any{sample(max-1, 9)}, 0, 5, max), []any{}, ""},
		{"metrics.bucket_stats_int", series([]any{sample(min, 9)}, 0, 5, max), nil, al.Limit},
		{"metrics.bucket_stats_int", series([]any{sample(max-1, 9)}, min, 1, max), []any{stats(max-1, max, 1, 9, 9, 9)}, ""},
		{"metrics.bucket_stats_int", series([]any{al.Inputs{"time": int64(100), "value": "future"}}, 0, 1, 0), nil, al.Invalid},
		{"metrics.bucket_stats_int", series(many, 0, 1, 1), nil, al.Limit},
		{"metrics.bucket_stats_int", series(groups, 0, 1, timeBucketCountLimit+1), nil, al.Limit},
	} {
		got, e := invoke(tc.op, tc.in)
		if tc.code != "" {
			if !al.Is(e, tc.code) || got != nil {
				t.Fatalf("%s want %s got %T (%v)", tc.op, tc.code, got, e)
			}
		} else if e != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%s want %v got %v (%v)", tc.op, tc.want, got, e)
		}
	}
	if !reflect.DeepEqual(data[0], sample(10, 99)) || !reflect.DeepEqual(data[5], sample(-1, 7)) {
		t.Fatal("sample data mutated")
	}
}

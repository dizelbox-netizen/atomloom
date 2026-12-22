package std

import (
	"context"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestMetricReconciliationAtoms(t *testing.T) {
	var r al.Registry
	if e := registerMetricReconciliation(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(op string, in al.Inputs) (any, error) {
		return c.Invoke(context.Background(), op+"@1.0.0", in, al.Limits{Bytes: 4 << 20})
	}
	const lo = int64(math.MinInt64)
	const hi = int64(math.MaxInt64)
	asof := func(left, right []any, t int64) al.Inputs {
		return al.Inputs{"left": left, "right": right, "left_time": "l", "right_time": "r", "tolerance": t}
	}
	l := func(t int64) al.Inputs { return al.Inputs{"l": t, "nested": []any{nil, int64(math.MaxInt64)}} }
	right := func(t int64, tag string) al.Inputs { return al.Inputs{"r": t, "tag": tag} }
	pair := func(a, b, age any) al.Inputs { return al.Inputs{"left": a, "right": b, "age": age} }
	metrics := func(rows []any, t int64) al.Inputs {
		return al.Inputs{"rows": rows, "actual": "measurement", "expected": "reference", "tolerance": t}
	}
	sample := func(actual, expected int64) al.Inputs { return al.Inputs{"measurement": actual, "reference": expected} }
	report := func(n, within, sum, abs, peak int64) al.Inputs {
		return al.Inputs{"count": n, "within": within, "sum_error": sum, "sum_abs_error": abs, "max_abs_error": peak}
	}
	prev, now, future := right(-10, "prior"), right(0, "present"), right(10, "next")
	source := []any{prev, now, future}
	many := make([]any, metricReconcileMaxRows+1)
	for i := range many {
		many[i] = sample(0, 0)
	}
	for _, tc := range []struct {
		op   string
		in   al.Inputs
		want any
		code al.Code
	}{
		{"records.join_asof", asof([]any{l(4), l(-11), l(0), l(-6), l(9), l(8), l(10)}, source, 4),
			[]any{pair(l(4), now, int64(4)), pair(l(-11), nil, nil), pair(l(0), now, int64(0)), pair(l(-6), prev, int64(4)), pair(l(9), nil, nil), pair(l(8), nil, nil), pair(l(10), future, int64(0))}, ""},
		{"records.join_asof", asof([]any{l(-1), l(hi)}, []any{right(lo, "edge")}, hi),
			[]any{pair(l(-1), right(lo, "edge"), hi), pair(l(hi), nil, nil)}, ""},
		{"records.join_asof", asof([]any{l(0)}, []any{}, 0), []any{pair(l(0), nil, nil)}, ""},
		{"records.join_asof", asof([]any{}, []any{now}, 0), []any{}, ""},
		{"records.join_asof", asof([]any{}, []any{now, now}, 0), nil, al.Invalid},
		{"records.join_asof", asof([]any{}, []any{now, prev}, 0), nil, al.Invalid},
		{"records.join_asof", asof([]any{al.Inputs{"l": "1"}}, []any{}, 0), nil, al.Invalid},
		{"records.join_asof", asof([]any{}, []any{}, -1), nil, al.Invalid},
		{"records.join_asof", asof([]any{l(0), l(1), l(2), l(3)}, []any{right(0, strings.Repeat("x", metricReconcileMaxOutput/3))}, 3), nil, al.Limit},
		{"metrics.paired_error_int", metrics([]any{sample(10, 9), sample(4, 9), sample(-3, -5), sample(3, 3)}, 2), report(4, 3, -2, 8, 5), ""},
		{"metrics.paired_error_int", metrics([]any{sample(hi, 0)}, hi), report(1, 1, hi, hi, hi), ""},
		{"metrics.paired_error_int", metrics([]any{sample(lo, lo), sample(hi, hi)}, 0), report(2, 2, 0, 0, 0), ""},
		{"metrics.paired_error_int", metrics([]any{}, 0), report(0, 0, 0, 0, 0), ""},
		{"metrics.paired_error_int", metrics([]any{sample(hi, lo)}, hi), nil, al.Invalid},
		{"metrics.paired_error_int", metrics([]any{sample(hi, 0), sample(0, hi)}, hi), nil, al.Invalid},
		{"metrics.paired_error_int", metrics([]any{al.Inputs{"measurement": int64(0), "reference": nil}}, 0), nil, al.Invalid},
		{"metrics.paired_error_int", metrics(many, 0), nil, al.Limit},
	} {
		got, e := call(tc.op, tc.in)
		if tc.code != "" {
			if got != nil || !al.Is(e, tc.code) {
				t.Fatalf("%s want %s; got %T (%v)", tc.op, tc.code, got, e)
			}
		} else if e != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%s want %v; got %v (%v)", tc.op, tc.want, got, e)
		}
	}
	if !reflect.DeepEqual(source, []any{prev, now, future}) {
		t.Fatal("input order changed")
	}
}

package std

import (
	"context"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestMetricStepAtoms(t *testing.T) {
	var r al.Registry
	if e := registerStepSeries(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(op string, in al.Inputs) (any, error) {
		return c.Invoke(context.Background(), "metrics."+op+"@1.0.0", in, al.Limits{Bytes: 4 << 20})
	}
	s := func(t, v int64) al.Inputs { return al.Inputs{"time": t, "value": v} }
	res := func(samples []any, times ...int64) al.Inputs {
		v := make([]any, len(times))
		for i, t := range times {
			v[i] = t
		}
		return al.Inputs{"samples": samples, "times": v}
	}
	sum := func(samples []any, start, end int64) al.Inputs {
		return al.Inputs{"samples": samples, "start": start, "end": end}
	}
	const lo = int64(math.MinInt64)
	const hi = int64(math.MaxInt64)
	data := []any{s(-5, 2), s(0, 7), s(4, -3), s(10, 99)}
	tooMany := make([]any, metricStepLimit+1)
	for i := range tooMany {
		tooMany[i] = s(int64(i), 0)
	}
	for _, p := range []struct {
		op   string
		in   al.Inputs
		want any
		code al.Code
	}{
		{"step_resample_int", res(data, 9, -1, 0, 4, 10, hi, 4), []any{s(9, -3), s(-1, 2), s(0, 7), s(4, -3), s(10, 99), s(hi, 99), s(4, -3)}, ""},
		{"step_resample_int", res(data, -6), nil, al.Invalid},
		{"step_resample_int", res([]any{}), []any{}, ""},
		{"step_resample_int", res([]any{}, 0), nil, al.Invalid},
		{"step_resample_int", res([]any{s(1, 2), s(1, 3)}, 1), nil, al.Invalid},
		{"step_resample_int", res([]any{s(2, 2), s(1, 3)}, 2), nil, al.Invalid},
		{"step_resample_int", res(tooMany, 0), nil, al.Limit},
		{"step_resample_int", res(data, make([]int64, metricStepLimit+1)...), nil, al.Limit},
		{"step_resample_int", al.Inputs{"samples": data, "times": []any{"0"}}, nil, al.Invalid},
		{"step_integral_int", sum(data, -2, 10), int64(14), ""},
		{"step_integral_int", sum(data, 4, 10), int64(-18), ""},
		{"step_integral_int", sum(data, 10, 11), int64(99), ""},
		{"step_integral_int", sum(data, 11, 10), nil, al.Invalid},
		{"step_integral_int", sum(data, -6, 0), nil, al.Invalid},
		{"step_integral_int", sum([]any{}, lo, lo), int64(0), ""},
		{"step_integral_int", sum([]any{s(lo, 0)}, lo, hi), int64(0), ""},
		{"step_integral_int", sum([]any{s(lo, 1), s(0, -1)}, lo, hi), int64(1), ""},
		{"step_integral_int", sum([]any{s(0, hi), s(2, -hi)}, 0, 4), int64(0), ""},
		{"step_integral_int", sum([]any{s(lo, 1)}, lo, hi), nil, al.Invalid},
		{"step_integral_int", sum([]any{s(lo, -1)}, lo, hi), nil, al.Invalid},
		{"step_integral_int", sum([]any{s(0, 1), al.Inputs{"time": int64(10), "value": "bad"}}, 0, 2), nil, al.Invalid},
	} {
		got, e := call(p.op, p.in)
		if p.code != "" {
			if got != nil || !al.Is(e, p.code) {
				t.Fatalf("%s want %s got %T (%v)", p.op, p.code, got, e)
			}
		} else if e != nil || !reflect.DeepEqual(got, p.want) {
			t.Fatalf("%s want %v got %v (%v)", p.op, p.want, got, e)
		}
	}
	if !reflect.DeepEqual(data, []any{s(-5, 2), s(0, 7), s(4, -3), s(10, 99)}) {
		t.Fatal("samples mutated")
	}
}

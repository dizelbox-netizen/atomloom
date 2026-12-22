package std

import (
	"context"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestTimeAvailabilityAtoms(t *testing.T) {
	var r al.Registry
	if e := registerTimeAvailability(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	i := func(a, b int64) al.Inputs { return al.Inputs{"start": a, "end": b} }
	s := func(a, b, n int64) al.Inputs { return al.Inputs{"start": a, "end": b, "active": n} }
	count := func(span, cov, gap, peak int64) al.Inputs {
		return al.Inputs{"span": span, "covered": cov, "uncovered": gap, "peak_active": peak}
	}
	call := func(op string, p al.Inputs, rows []any) (any, error) {
		return c.Invoke(context.Background(), "time."+op+"@1.0.0", al.Inputs{"period": p, "intervals": rows}, al.Limits{Bytes: 4 << 20})
	}
	input := []any{i(5, 10), i(-10, 0), i(-2, 2), i(-2, 2), i(6, 10), i(9, 12), i(20, 25)}
	period := i(-4, 8)
	empty := []any{}
	tooMany := make([]any, availabilityIntervalLimit+1)
	for j := range tooMany {
		tooMany[j] = i(0, 1)
	}
	for _, tc := range []struct {
		op     string
		period al.Inputs
		rows   []any
		want   any
		code   al.Code
	}{
		{"overlap_profile", period, input, []any{s(-4, -2, 1), s(-2, 0, 3), s(0, 2, 2), s(2, 5, 0), s(5, 6, 1), s(6, 8, 2)}, ""},
		{"interval_coverage", period, input, count(12, 9, 3, 3), ""},
		{"overlap_profile", i(0, 5), []any{i(0, 2), i(2, 4), i(4, 5)}, []any{s(0, 5, 1)}, ""},
		{"overlap_profile", i(0, 4), []any{i(1, 2), i(2, 3)}, []any{s(0, 1, 0), s(1, 3, 1), s(3, 4, 0)}, ""},
		{"overlap_profile", i(-1, 1), empty, []any{s(-1, 1, 0)}, ""},
		{"interval_coverage", i(-1, 1), []any{i(-2, -1), i(1, 2)}, count(2, 0, 2, 0), ""},
		{"overlap_profile", i(math.MinInt64, math.MaxInt64), []any{i(0, 1)}, []any{s(math.MinInt64, 0, 0), s(0, 1, 1), s(1, math.MaxInt64, 0)}, ""},
		{"interval_coverage", i(math.MinInt64, math.MaxInt64), empty, nil, al.Invalid},
		{"interval_coverage", i(math.MinInt64, -1), []any{i(math.MinInt64, -1)}, count(math.MaxInt64, math.MaxInt64, 0, 1), ""},
		{"interval_coverage", i(-1, math.MaxInt64-1), empty, count(math.MaxInt64, 0, math.MaxInt64, 0), ""},
		{"overlap_profile", i(1, 1), empty, nil, al.Invalid},
		{"overlap_profile", i(2, 1), empty, nil, al.Invalid},
		{"interval_coverage", i(0, 1), []any{i(2, 2)}, nil, al.Invalid},
		{"overlap_profile", al.Inputs{"start": int64(0), "end": int64(1), "extra": nil}, empty, nil, al.Invalid},
		{"overlap_profile", i(0, 1), []any{al.Inputs{"start": int64(0), "end": "1"}}, nil, al.Invalid},
		{"overlap_profile", i(0, 1), tooMany, nil, al.Limit},
		{"overlap_profile", i(0, 1), tooMany[:availabilityIntervalLimit], []any{s(0, 1, 4096)}, ""},
	} {
		actual, e := call(tc.op, tc.period, tc.rows)
		if tc.code != "" {
			if actual != nil || !al.Is(e, tc.code) {
				t.Fatalf("%s want %s; got %v (%v)", tc.op, tc.code, actual, e)
			}
		} else if e != nil || !reflect.DeepEqual(actual, tc.want) {
			t.Fatalf("%s want %v; got %v (%v)", tc.op, tc.want, actual, e)
		}
	}
	alternating := make([]any, availabilityIntervalLimit)
	for j := range alternating {
		alternating[j] = i(int64(j*2+1), int64(j*2+2))
	}
	out, e := call("overlap_profile", i(0, 8193), alternating)
	if e != nil || len(out.([]any)) != 8193 {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(input[0], i(5, 10)) || !reflect.DeepEqual(input[2], i(-2, 2)) {
		t.Fatal("input mutated")
	}
}

func TestEarliestFreeSlot(t *testing.T) {
	var r al.Registry
	if err := registerTimeAvailability(&r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	pair := func(start, end int64) al.Inputs { return al.Inputs{"start": start, "end": end} }
	yes := func(start, end int64) al.Inputs { return al.Inputs{"found": true, "slot": pair(start, end)} }
	no := al.Inputs{"found": false, "slot": nil}
	for _, tc := range []struct {
		name     string
		period   al.Inputs
		busy     []any
		duration int64
		want     al.Inputs
		code     al.Code
	}{
		{"skip shorter gap", pair(0, 20), []any{pair(10, 12), pair(-1, 4), pair(6, 10)}, 4, yes(12, 16), ""},
		{"earliest adjacent boundary", pair(0, 20), []any{pair(5, 7), pair(12, 18)}, 5, yes(0, 5), ""},
		{"separate short gaps", pair(0, 20), []any{pair(3, 5), pair(8, 12), pair(16, 20)}, 5, no, ""},
		{"entire period busy", pair(0, 20), []any{pair(-100, 100)}, 1, no, ""},
		{"full signed range", pair(math.MinInt64, math.MaxInt64), []any{}, math.MaxInt64, yes(math.MinInt64, -1), ""},
		{"near upper limit", pair(math.MaxInt64-4, math.MaxInt64), []any{pair(math.MaxInt64-4, math.MaxInt64-2)}, 2, yes(math.MaxInt64-2, math.MaxInt64), ""},
		{"duration must be positive", pair(0, 20), []any{}, 0, nil, al.Invalid},
		{"later malformed busy interval", pair(0, 20), []any{pair(10, 11), pair(21, 21)}, 4, nil, al.Invalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			actual, err := c.Invoke(context.Background(), "time.earliest_free_slot@1.0.0",
				al.Inputs{"period": tc.period, "intervals": tc.busy, "duration": tc.duration}, al.Limits{Bytes: 4 << 20})
			if tc.code != "" {
				if actual != nil || !al.Is(err, tc.code) {
					t.Fatalf("got %v, %v; want %s", actual, err, tc.code)
				}
			} else if err != nil || !reflect.DeepEqual(actual, tc.want) {
				t.Fatalf("got %v, %v; want %v", actual, err, tc.want)
			}
		})
	}
}

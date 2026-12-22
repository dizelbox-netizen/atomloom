package std

import (
	"context"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestIntervalTimeAtoms(t *testing.T) {
	var reg al.Registry
	if e := registerIntervalTime(&reg); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: reg.Snapshot()}
	record := func(start, end int64) al.Inputs { return al.Inputs{"start": start, "end": end} }
	many := make([]any, intervalTimeInputRows+1)
	for i := range many {
		many[i] = record(int64(i), int64(i+1))
	}
	empty := []any{}
	union := []any{record(8, 14), record(-5, 0), record(0, 4), record(9, 10), record(3, 6), record(8, 14)}
	edges := []any{record(math.MinInt64, math.MaxInt64)}
	for _, tc := range []struct {
		name string
		in   al.Inputs
		want []any
		code al.Code
	}{
		{"interval_union", al.Inputs{"intervals": union}, []any{record(-5, 6), record(8, 14)}, ""},
		{"interval_union", al.Inputs{"intervals": empty}, empty, ""},
		{"interval_union", al.Inputs{"intervals": many}, nil, al.Limit},
		{"interval_union", al.Inputs{"intervals": many[:intervalTimeInputRows]}, []any{record(0, 4096)}, ""},
		{"interval_union", al.Inputs{"intervals": []any{record(1, 1)}}, nil, al.Invalid},
		{"interval_union", al.Inputs{"intervals": []any{record(2, 1)}}, nil, al.Invalid},
		{"interval_union", al.Inputs{"intervals": []any{al.Inputs{"start": "0", "end": int64(1)}}}, nil, al.Invalid},
		{"interval_union", al.Inputs{"intervals": []any{al.Inputs{"end": int64(1)}}}, nil, al.Invalid},
		{"interval_union", al.Inputs{"intervals": []any{al.Inputs{"start": int64(0), "end": int64(1), "extra": true}}}, nil, al.Invalid},
		{"interval_intersection", al.Inputs{"left": union, "right": []any{record(12, 15), record(2, 10)}}, []any{record(2, 6), record(8, 10), record(12, 14)}, ""},
		{"interval_intersection", al.Inputs{"left": []any{record(-1, 1)}, "right": []any{record(1, 2)}}, empty, ""},
		{"interval_intersection", al.Inputs{"left": edges, "right": edges}, edges, ""},
		{"interval_intersection", al.Inputs{"left": empty, "right": []any{record(1, 1)}}, nil, al.Invalid},
		{"interval_subtract", al.Inputs{"base": edges, "remove": []any{record(-1, 1)}}, []any{record(math.MinInt64, -1), record(1, math.MaxInt64)}, ""},
		{"interval_subtract", al.Inputs{"base": []any{record(10, 12), record(0, 4), record(6, 8)}, "remove": []any{record(2, 11)}}, []any{record(0, 2), record(11, 12)}, ""},
		{"interval_subtract", al.Inputs{"base": []any{record(-5, 8)}, "remove": []any{record(5, 7), record(-3, 0), record(0, 3), record(-6, -5)}}, []any{record(-5, -3), record(3, 5), record(7, 8)}, ""},
		{"interval_subtract", al.Inputs{"base": edges, "remove": edges}, empty, ""},
		{"interval_subtract", al.Inputs{"base": edges, "remove": empty}, edges, ""},
	} {
		got, e := c.Invoke(context.Background(), "time."+tc.name+"@1.0.0", tc.in, al.Limits{Bytes: 4 << 20})
		if tc.code != "" {
			if !al.Is(e, tc.code) || got != nil {
				t.Fatalf("%s: want %s; got %v (%v)", tc.name, tc.code, got, e)
			}
		} else if e != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%s: want %v; got %v (%v)", tc.name, tc.want, got, e)
		}
	}
	if !reflect.DeepEqual(union[0], record(8, 14)) || !reflect.DeepEqual(union[1], record(-5, 0)) {
		t.Fatal("input changed")
	}
}

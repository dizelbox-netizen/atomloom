package std

import (
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestGroupRollingSum(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	call := func(rows []any, n int64) (any, error) {
		return c.Invoke(t.Context(), "records.group_rolling_sum_int@1.0.0", al.Inputs{"rows": rows, "key": "g", "value": "v", "output": "sum", "window": n}, al.Limits{})
	}
	hi, lo := int64(math.MaxInt64), int64(math.MinInt64)
	makeRow := func(g any, v int64) al.Inputs { return al.Inputs{"g": g, "v": v, "keep": "untouched"} }
	data := []any{makeRow("1", hi), makeRow(int64(1), lo), makeRow("1", 1), makeRow(int64(1), -1),
		makeRow("1", -1), makeRow(int64(1), 1), makeRow("1", 0), makeRow(int64(1), 0), makeRow("1", -2)}
	result, e := call(data, 3)
	if e != nil {
		t.Fatal(e)
	}
	want := []any{nil, nil, nil, nil, hi, lo, int64(0), int64(0), int64(-3)}
	for i, row := range result.([]any) {
		got := row.(al.Inputs)
		original := data[i].(al.Inputs)
		cell, ok := got["sum"]
		if !ok || !reflect.DeepEqual(cell, want[i]) || len(original) != 3 || len(got) != 4 || got["keep"] != original["keep"] || got["g"] != original["g"] || got["v"] != original["v"] {
			t.Fatalf("row %d received %#v", i, got)
		}
	}
	for _, tc := range []struct {
		data []any
		size int64
		code al.Code
	}{
		{[]any{makeRow("x", hi), makeRow("x", 1)}, 2, al.Invalid},
		{[]any{makeRow("x", lo), makeRow("x", -1)}, 2, al.Invalid},
		{[]any{makeRow("x", 1), al.Inputs{"g": "x", "v": int64(2), "sum": nil}}, 1, al.Conflict},
		{[]any{makeRow("x", 1), al.Inputs{"g": "x", "v": "2"}}, 1, al.Invalid},
		{[]any{makeRow("x", 1), al.Inputs{"v": int64(2)}}, 1, al.Invalid},
		{[]any{makeRow("", 1)}, 1, al.Invalid}, {data, 0, al.Invalid}, {data, 4097, al.Limit},
	} {
		if got, e := call(tc.data, tc.size); got != nil || !al.Is(e, tc.code) {
			t.Fatalf("expected %s, got %v %v", tc.code, got, e)
		}
	}
	if got, e := call([]any{}, 4096); e != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatal(got, e)
	}
}

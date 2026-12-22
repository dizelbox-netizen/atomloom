package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestGroupRunningSum(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	call := func(rows []any) (any, error) {
		return c.Invoke(context.Background(), "records.group_running_sum_int@1.0.0", al.Inputs{"rows": rows, "key": "g", "value": "v", "output": "sum"}, al.Limits{})
	}
	row := func(g any, v int64) al.Inputs { return al.Inputs{"g": g, "v": v} }
	out := func(g any, v, s int64) al.Inputs { return al.Inputs{"g": g, "v": v, "sum": s} }
	hi, lo := int64(math.MaxInt64), int64(math.MinInt64)
	first := row("1", hi)
	rows := []any{first, row(int64(1), lo), row("1", -1), row(int64(1), 1), row("1", -hi)}
	want := []any{out("1", hi, hi), out(int64(1), lo, lo), out("1", -1, hi-1), out(int64(1), 1, lo+1), out("1", -hi, -1)}
	if v, e := call(rows); e != nil || !reflect.DeepEqual(v, want) || len(first) != 2 {
		t.Fatal(v, e, first)
	}
	for _, badRows := range [][]any{{first, row("1", 1)}, {row("a", lo), row("a", -1)}, {row(false, 1)}, {al.Inputs{"g": "a"}}} {
		if v, e := call(badRows); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal(v, e)
		}
	}
	if v, e := call([]any{out("x", 1, 0)}); v != nil || !al.Is(e, al.Conflict) {
		t.Fatal(v, e)
	}
	if v, e := call([]any{}); e != nil || !reflect.DeepEqual(v, []any{}) {
		t.Fatal(v, e)
	}
}

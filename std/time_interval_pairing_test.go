package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestPairIntervalOverlaps(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	row := func(id string, s, e int64) al.Inputs { return al.Inputs{"id": id, "start": s, "end": e} }
	result := func(l, r string, s, e int64) al.Inputs {
		return al.Inputs{"left_id": l, "right_id": r, "start": s, "end": e}
	}
	call := func(l, r []any) (any, error) {
		return c.Invoke(context.Background(), "time.pair_interval_overlaps@1.0.0", al.Inputs{"left": l, "right": r}, al.Limits{})
	}
	lo, hi := int64(math.MinInt64), int64(math.MaxInt64)
	l := []any{row("a", lo, -2), row("b", -2, hi)}
	r := []any{row("x", lo, 0), row("y", 0, 1), row("z", hi-2, hi)}
	want := []any{result("a", "x", lo, -2), result("b", "x", -2, 0), result("b", "y", 0, 1), result("b", "z", hi-2, hi)}
	if v, e := call(l, r); e != nil || !reflect.DeepEqual(v, want) {
		t.Fatal(v, e)
	}
	if v, e := call([]any{row("x", 0, 1)}, []any{row("x", 1, 2)}); e != nil || !reflect.DeepEqual(v, []any{}) {
		t.Fatal(v, e)
	}
	for _, bad := range [][]any{{row("a", 0, 4), row("b", 2, 5)}, {row("a", 1, 2), row("a", 2, 3)}, {row("b", 2, 3), row("a", 0, 1)}, {row("a", 0, 0)}} {
		if v, e := call([]any{}, bad); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal(v, e)
		}
	}
	many := make([]any, intervalPairLimit+1)
	for i := range many {
		many[i] = row("same", 0, 1)
	}
	if v, e := call(many, r); v != nil || !al.Is(e, al.Limit) {
		t.Fatal(v, e)
	}
}

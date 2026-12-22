package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestTimeSessionsBoundaries(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	invoke := func(op string, ticks []any, threshold int64) (any, error) {
		return c.Invoke(context.Background(), "time."+op+"@1.0.0", al.Inputs{"ticks": ticks, "max_gap": threshold}, al.Limits{})
	}
	lo, hi := int64(math.MinInt64), int64(math.MaxInt64)
	ticks := []any{lo, lo + 2, hi}
	got, err := invoke("session_windows", ticks, 2)
	want := []any{al.Inputs{"first": lo, "last": lo + 2, "count": int64(2)}, al.Inputs{"first": hi, "last": hi, "count": int64(1)}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, err)
	}
	if out, e := invoke("event_gaps", ticks, 2); out != nil || !al.Is(e, al.Invalid) {
		t.Fatal(out, e)
	}
	got, err = invoke("event_gaps", []any{int64(0), hi}, 0)
	if err != nil || !reflect.DeepEqual(got, []any{al.Inputs{"after": int64(0), "before": hi, "gap": hi}}) {
		t.Fatal(got, err)
	}
	for _, op := range []string{"session_windows", "event_gaps"} {
		if out, e := invoke(op, []any{}, 0); e != nil || !reflect.DeepEqual(out, []any{}) {
			t.Fatal(op, out, e)
		}
		for _, badTicks := range [][]any{{hi, hi}, {hi, lo}, {"7"}} {
			if out, e := invoke(op, badTicks, 0); out != nil || !al.Is(e, al.Invalid) {
				t.Fatal(op, out, e)
			}
		}
		if out, e := invoke(op, []any{}, -1); out != nil || !al.Is(e, al.Invalid) {
			t.Fatal(op, out, e)
		}
		if out, e := invoke(op, make([]any, timeSessionLimit+1), 0); out != nil || !al.Is(e, al.Limit) {
			t.Fatal(op, out, e)
		}
	}
}

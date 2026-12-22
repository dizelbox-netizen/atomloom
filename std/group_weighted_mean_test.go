package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestGroupedWeightedMean(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	row := func(g any, v, w int64) al.Inputs { return al.Inputs{"g": g, "v": v, "w": w} }
	call := func(rows []any) (any, error) {
		return c.Invoke(context.Background(), "records.group_weighted_mean_int@1.0.0", al.Inputs{"rows": rows, "key": "g", "value": "v", "weight": "w"}, al.Limits{})
	}
	hi, lo := int64(math.MaxInt64), int64(math.MinInt64)
	in := []any{row("a", hi, hi), row(int64(1), hi, hi), row("a", lo, hi), row("1", 3, 2), row(int64(1), hi, hi), row("1", 8, 1)}
	want := []any{
		al.Inputs{"key": "a", "numerator": "-1", "denominator": "2", "toward_zero": int64(0)},
		al.Inputs{"key": int64(1), "numerator": "9223372036854775807", "denominator": "1", "toward_zero": hi},
		al.Inputs{"key": "1", "numerator": "14", "denominator": "3", "toward_zero": int64(4)},
	}
	if got, e := call(in); e != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, e)
	}
	if got, e := call([]any{}); e != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatal(got, e)
	}
	for _, badRows := range [][]any{{row("ok", 1, 1), row("bad", 2, 0)}, {row(true, 1, 1)}, {row("bad", 1, -1)}, {al.Inputs{"g": "a", "v": "notint", "w": int64(2)}}} {
		if out, e := call(badRows); out != nil || !al.Is(e, al.Invalid) {
			t.Fatal(out, e)
		}
	}
}

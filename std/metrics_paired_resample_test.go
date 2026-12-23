package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func pairedResampleRow(l, r int64) al.Inputs { return al.Inputs{"left": l, "right": r} }
func pairedResampleDraw(indices ...int64) []any {
	out := make([]any, len(indices))
	for i, v := range indices {
		out[i] = v
	}
	return out
}
func TestPairedResampleExact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	rows := []any{pairedResampleRow(math.MinInt64, math.MaxInt64), pairedResampleRow(math.MaxInt64, math.MinInt64), pairedResampleRow(0, 0), pairedResampleRow(0, 1)}
	draws := []any{pairedResampleDraw(0, 0, 0, 0), pairedResampleDraw(1, 1, 2, 3), pairedResampleDraw(0, 1, 2, 3), pairedResampleDraw(0, 0, 0, 0)}
	ratio := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	summary := func(g, eq, l int64, m, md al.Inputs) al.Inputs {
		return al.Inputs{"count": int64(4), "right_greater": g, "equal": eq, "right_less": l, "mean_delta": m, "median_delta": md}
	}
	orig := summary(2, 1, 1, ratio("1", "4"), ratio("1", "2"))
	all := summary(4, 0, 0, ratio("18446744073709551615", "1"), ratio("18446744073709551615", "1"))
	neg := summary(1, 1, 2, ratio("-36893488147419103229", "4"), ratio("-18446744073709551615", "2"))
	want := al.Inputs{"original": orig, "replicates": []any{al.Inputs{"ordinal": int64(0), "summary": all}, al.Inputs{"ordinal": int64(1), "summary": neg}, al.Inputs{"ordinal": int64(2), "summary": orig}, al.Inputs{"ordinal": int64(3), "summary": all}}}
	got, e := c.Invoke(t.Context(), "metrics.paired_resample_effect_int@1.0.0", al.Inputs{"rows": rows, "draws": draws}, al.Limits{})
	if e != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v %v want %#v", got, e, want)
	}
}
func TestPairedResampleBounds(t *testing.T) {
	direct := func(rows, draws []any) (any, error) {
		return pairedResampleEffect(t.Context(), al.Inputs{"rows": rows, "draws": draws})
	}
	good := []any{pairedResampleRow(0, 1)}
	goodPlan := []any{pairedResampleDraw(0)}
	for _, r := range []any{nil, true, al.Inputs{"left": int64(1)}, al.Inputs{"left": int64(1), "right": int64(2), "extra": true}, al.Inputs{"left": "1", "right": int64(2)}} {
		if v, e := direct([]any{r}, goodPlan); e == nil || v != nil {
			t.Fatalf("bad row accepted: %#v", r)
		}
	}
	for _, d := range []any{nil, true, []any{}, pairedResampleDraw(0, 0), pairedResampleDraw(-1), pairedResampleDraw(1), []any{"0"}, []any{true}} {
		if v, e := direct(good, []any{goodPlan[0], d}); e == nil || v != nil {
			t.Fatalf("bad later draw accepted: %#v", d)
		}
	}
	if v, e := direct(nil, goodPlan); e == nil || v != nil {
		t.Fatal("empty rows accepted")
	}
	if v, e := direct(good, nil); e == nil || v != nil {
		t.Fatal("empty draws accepted")
	}
	rows := make([]any, pairedResampleRowCap+1)
	idx := make([]any, pairedResampleRowCap)
	for i := range rows {
		rows[i] = pairedResampleRow(0, 1)
	}
	for i := range idx {
		idx[i] = int64(i)
	}
	plan := make([]any, pairedResampleDrawCap+1)
	for i := range plan {
		plan[i] = idx
	}
	if v, e := direct(rows[:1024], plan[:64]); e != nil || v == nil {
		t.Fatalf("exact index/row cap refused: %v", e)
	}
	if v, e := direct(rows[:1024], plan[:65]); e == nil || v != nil {
		t.Fatal("index cap exceeded")
	}
	if v, e := direct(rows, plan[:1]); e == nil || v != nil {
		t.Fatal("row cap exceeded")
	}
	for i := range plan {
		plan[i] = pairedResampleDraw(0)
	}
	if v, e := direct(good, plan[:256]); e != nil || v == nil {
		t.Fatalf("draw cap refused: %v", e)
	}
	if v, e := direct(good, plan); e == nil || v != nil {
		t.Fatal("draw cap exceeded")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if v, e := pairedResampleEffect(ctx, al.Inputs{"rows": good, "draws": goodPlan}); e == nil || v != nil {
		t.Fatal("canceled accepted")
	}
}

// Exact cancellation of opposite wide deltas must not depend on narrowing.
func TestPairedResampleOppositeAndTies(t *testing.T) {
	opposite := []any{pairedResampleRow(math.MinInt64, math.MaxInt64), pairedResampleRow(math.MaxInt64, math.MinInt64)}
	for _, rows := range [][]any{opposite, append(append([]any{}, opposite...), pairedResampleRow(7, 7)), []any{pairedResampleRow(math.MinInt64, math.MinInt64), pairedResampleRow(math.MaxInt64, math.MaxInt64)}} {
		draw := make([]any, len(rows))
		for i := range rows {
			draw[i] = int64(i)
		}
		got, e := pairedResampleEffect(t.Context(), al.Inputs{"rows": rows, "draws": []any{draw}})
		if e != nil {
			t.Fatal(e)
		}
		out := got.(al.Inputs)
		orig := out["original"].(al.Inputs)
		zero := al.Inputs{"numerator": "0", "denominator": "1"}
		if !reflect.DeepEqual(orig["mean_delta"], zero) || !reflect.DeepEqual(orig["median_delta"], zero) {
			t.Fatalf("wide cancellation failed: %v", orig)
		}
		r := out["replicates"].([]any)[0].(al.Inputs)
		if !reflect.DeepEqual(r["summary"], orig) {
			t.Fatal("identity draw changed result")
		}
	}
}

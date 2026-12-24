package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func w83TestA(v ...any) []any {
	if v == nil {
		return []any{}
	}
	return v
}
func w83TestI(v ...int64) []any { return w83Int64s(v) }
func w83TestM(s int64, t, o []any) al.Inputs {
	return al.Inputs{"start": s, "transitions": t, "outputs": o}
}
func TestTestEngineeringWave83(t *testing.T) {
	a, i := w83TestA, w83TestI
	rows := a(i(0, 0), i(0, 1), i(1, 0), i(1, 1))
	m := w83TestM(0, a(i(0, 1), i(0, 1)), a(i(0, 0), i(1, 1)))
	other := w83TestM(0, a(i(0, 0)), a(i(0, 0)))
	for _, r := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		key  string
		want any
	}{
		{w83Coverage, al.Inputs{"level_counts": i(2, 2), "feasible_rows": rows, "strength": int64(2), "selected": i(0, 3)}, "covered_interactions", int64(2)},
		{w83MinCover, al.Inputs{"level_counts": i(2, 2), "feasible_rows": rows, "strength": int64(1)}, "selected", i(0, 3)},
		{w83MCDC, al.Inputs{"variable_count": int64(2), "outputs": a(false, false, false, true), "selected": i(1, 2, 3)}, "complete", true},
		{w83MinMCDC, al.Inputs{"variable_count": int64(2), "outputs": a(false, false, false, true)}, "selected", i(1, 2, 3)},
		{w83Trace, al.Inputs{"machine": m, "word": i(1, 0), "observed": i(0, 0)}, "mismatches", a(al.Inputs{"position": int64(1), "expected": int64(1), "observed": int64(0)})},
		{w83Distinguish, al.Inputs{"machine": m, "left": int64(0), "right": int64(1)}, "word", i(0)},
		{w83Characterize, al.Inputs{"machine": m}, "words", a(i(0))},
		{w83Compare, al.Inputs{"left": m, "right": other}, "word", i(1, 0)},
		{w83TransitionCover, al.Inputs{"machine": m}, "word", i(0, 1, 1, 0)},
		{w83PairSuite, al.Inputs{"machine": m, "words": a(i(1, 0), i(1, 0), i(0, 1))}, "selected", i(0, 2)},
		{w83Shrink, al.Inputs{"left": m, "right": other, "word": i(0, 1, 0)}, "selected", i(1, 2)},
	} {
		got, e := r.fn(t.Context(), r.in)
		if e != nil || !reflect.DeepEqual(got.(al.Inputs)[r.key], r.want) {
			t.Fatal(r.key, got, e, r.want)
		}
	}
	// Exhaustive all16 two-variable decision tables and16 candidate subsets.
	for truth := 0; truth < 16; truth++ {
		table := []any{}
		for j := 0; j < 4; j++ {
			table = append(table, truth>>j&1 != 0)
		}
		for mask := 0; mask < 16; mask++ {
			ids := []int{}
			for j := 0; j < 4; j++ {
				if mask>>j&1 != 0 {
					ids = append(ids, j)
				}
			}
			want := true
			for k := 0; k < 2; k++ {
				found := false
				for x := 0; x < 4; x++ {
					for y := x + 1; y < 4; y++ {
						if x^y == 1<<k && mask>>x&1 != 0 && mask>>y&1 != 0 && table[x] != table[y] {
							found = true
						}
					}
				}
				want = want && found
			}
			got, e := w83MCDC(t.Context(), al.Inputs{"variable_count": int64(2), "outputs": table, "selected": w83IDs(ids)})
			if e != nil || got.(al.Inputs)["complete"] != want {
				t.Fatal(truth, mask, got, e, want)
			}
		}
	}
	// Mealy terminal sink: both outgoing edges of state0 impossible to cover after leaving.
	sink := w83TestM(0, a(i(1, 1), i(1, 1)), a(i(0, 0), i(0, 0)))
	got, e := w83TransitionCover(t.Context(), al.Inputs{"machine": sink})
	if e != nil || got.(al.Inputs)["feasible"] != false {
		t.Fatal(got, e)
	}
	for _, r := range []struct {
		fn func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{w83Coverage, al.Inputs{"level_counts": i(2), "feasible_rows": a(i(0), i(0)), "strength": int64(1), "selected": i(0)}},
		{w83Trace, al.Inputs{"machine": m, "word": i(2), "observed": i(0)}},
		{w83Trace, al.Inputs{"machine": m, "word": i(-1), "observed": i(0)}},
		{w83Shrink, al.Inputs{"left": m, "right": other, "word": i(2)}},
		{w83Shrink, al.Inputs{"left": m, "right": other, "word": i(-1)}},
		{w83Shrink, al.Inputs{"left": m, "right": other, "word": i(0)}},
	} {
		if _, e := r.fn(t.Context(), r.in); e == nil {
			t.Fatal("invalid admitted", r.in)
		}
	}
}

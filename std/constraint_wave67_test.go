package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func w67A(v ...any) []any {
	if v == nil {
		return []any{}
	}
	return v
}
func w67I(v ...int64) []any {
	o := []any{}
	for _, x := range v {
		o = append(o, x)
	}
	return o
}
func TestConstraintWave67(t *testing.T) {
	a, i := w67A, w67I
	cs := a(i(1, 2), i(-1, 2), i(1, -2))
	for _, x := range []struct {
		fn    func(context.Context, al.Inputs) (any, error)
		in    al.Inputs
		field string
		want  any
	}{
		{w67TwoSAT, al.Inputs{"variable_count": int64(2), "clauses": cs}, "assignment", a(true, true)},
		{w67Horn, al.Inputs{"variable_count": int64(2), "clauses": a(i(1), i(-1, 2))}, "least_model", a(true, true)},
		{w67XOR, al.Inputs{"variable_count": int64(3), "equations": a(al.Inputs{"variables": i(1, 2), "rhs": true}, al.Inputs{"variables": i(2, 3), "rhs": false})}, "basis", a(a(true, true, true))},
		{w67MaxSAT, al.Inputs{"variable_count": int64(1), "clauses": a(al.Inputs{"literals": i(1), "weight": int64(9223372036854775807)}, al.Inputs{"literals": i(1), "weight": int64(9223372036854775807)})}, "satisfied_weight", "18446744073709551614"},
		{w67Backbone, al.Inputs{"variable_count": int64(2), "clauses": cs}, "forced", a(al.Inputs{"variable": int64(1), "value": true}, al.Inputs{"variable": int64(2), "value": true})},
		{w67Core, al.Inputs{"variable_count": int64(2), "clauses": a(i(1), i(-1), i(2))}, "clause_indices", i(0, 1)},
		{w67BDD, al.Inputs{"variable_count": int64(2), "clauses": cs}, "root", int64(3)},
		{w67AC, al.Inputs{"domains": a(i(1, 2), i(1), i(1, 2)), "constraints": a(al.Inputs{"left": int64(0), "right": int64(1), "pairs": a(i(2, 1))}, al.Inputs{"left": int64(0), "right": int64(2), "pairs": a(i(1, 1), i(2, 2))})}, "domains", a(i(2), i(1), i(2))},
		{w67AllDiff, al.Inputs{"domains": a(i(1, 2), i(1, 2), i(1, 2, 3))}, "domains", a(i(1, 2), i(1, 2), i(3))},
		{w67Table, al.Inputs{"domains": a(i(1, 2), i(2, 3)), "tuples": a(i(1, 2), i(2, 4), i(2, 3))}, "compatible_tuple_count", int64(2)},
	} {
		got, e := x.fn(t.Context(), x.in)
		if e != nil || !reflect.DeepEqual(got.(al.Inputs)[x.field], x.want) {
			t.Fatal(x.field, got, e, x.want)
		}
	}
	// All 256 subsets of 8 clauses independently evaluated on four assignments.
	candidates := [][]int64{{1}, {-1}, {2}, {-2}, {1, 2}, {1, -2}, {-1, 2}, {-1, -2}}
	for subset := 0; subset < 256; subset++ {
		clauses := []any{}
		for j, c := range candidates {
			if subset&(1<<j) != 0 {
				clauses = append(clauses, i(c...))
			}
		}
		want := a()
		sat := false
		for _, x := range []bool{false, true} {
			for _, y := range []bool{false, true} {
				ok := true
				for j, c := range candidates {
					if subset&(1<<j) == 0 {
						continue
					}
					truth := false
					for _, l := range c {
						z := x
						if l == 2 || l == -2 {
							z = y
						}
						if l < 0 {
							z = !z
						}
						truth = truth || z
					}
					ok = ok && truth
				}
				if ok && !sat {
					sat = true
					want = a(x, y)
				}
			}
		}
		got, e := w67TwoSAT(t.Context(), al.Inputs{"variable_count": int64(2), "clauses": clauses})
		if e != nil || !reflect.DeepEqual(got, al.Inputs{"satisfiable": sat, "assignment": want}) {
			t.Fatal(subset, got, e, want)
		}
	}
	// Exact all-different support via direct Cartesian enumeration over every 3-domain subset.
	for m := 0; m < 512; m++ {
		ds := []any{}
		for j := 0; j < 3; j++ {
			d := []any{}
			for k := 0; k < 3; k++ {
				if m&(1<<(3*j+k)) != 0 {
					d = append(d, int64(k))
				}
			}
			ds = append(ds, d)
		}
		want := [][]int64{{}, {}, {}}
		feasible := false
		sup := [3][3]bool{}
		for x := 0; x < 3; x++ {
			for y := 0; y < 3; y++ {
				for z := 0; z < 3; z++ {
					if x != y && x != z && y != z && m&(1<<x) != 0 && m&(1<<(3+y)) != 0 && m&(1<<(6+z)) != 0 {
						feasible = true
						sup[0][x] = true
						sup[1][y] = true
						sup[2][z] = true
					}
				}
			}
		}
		for j := range sup {
			for k, v := range sup[j] {
				if v {
					want[j] = append(want[j], int64(k))
				}
			}
		}
		got, e := w67AllDiff(t.Context(), al.Inputs{"domains": ds})
		if e != nil || !reflect.DeepEqual(got, al.Inputs{"feasible": feasible, "domains": w67DS(want)}) {
			t.Fatal(m, got, e)
		}
	}
}

func TestConstraintWave67WideAndRefusals(t *testing.T) {
	a, i := w67A, w67I
	got, e := w67TwoSAT(t.Context(), al.Inputs{"variable_count": int64(32), "clauses": a(i(32), i(-1))})
	if e != nil || got.(al.Inputs)["assignment"].([]any)[31] != true || got.(al.Inputs)["assignment"].([]any)[0] != false {
		t.Fatal(got, e)
	}
	got, e = w67Horn(t.Context(), al.Inputs{"variable_count": int64(64), "clauses": a(i(64), i(-64, 1))})
	if e != nil || got.(al.Inputs)["least_model"].([]any)[63] != true || got.(al.Inputs)["least_model"].([]any)[0] != true {
		t.Fatal(got, e)
	}
	got, e = w67XOR(t.Context(), al.Inputs{"variable_count": int64(64), "equations": a(al.Inputs{"variables": i(1, 64), "rhs": true})})
	if e != nil || got.(al.Inputs)["rank"] != int64(1) || len(got.(al.Inputs)["basis"].([]any)) != 63 {
		t.Fatal(got, e)
	}
	// Odd inequality triangle remains arc-consistent, yet globally unsatisfiable.
	pair := a(i(0, 1), i(1, 0))
	ds := a(i(0, 1), i(0, 1), i(0, 1))
	got, e = w67AC(t.Context(), al.Inputs{"domains": ds, "constraints": a(al.Inputs{"left": int64(0), "right": int64(1), "pairs": pair}, al.Inputs{"left": int64(1), "right": int64(2), "pairs": pair}, al.Inputs{"left": int64(0), "right": int64(2), "pairs": pair})})
	if e != nil || !reflect.DeepEqual(got, al.Inputs{"domains": ds, "empty_domain": false}) {
		t.Fatal(got, e)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, e := w67Backbone(ctx, al.Inputs{"variable_count": int64(3), "clauses": a()}); e == nil {
		t.Fatal("canceled enumeration succeeded")
	}
	for _, x := range []struct {
		fn func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{w67TwoSAT, al.Inputs{"variable_count": int64(2), "clauses": a(i(1, 2, 1))}},
		{w67Horn, al.Inputs{"variable_count": int64(2), "clauses": a(i(1, 2))}},
		{w67XOR, al.Inputs{"variable_count": int64(2), "equations": a(al.Inputs{"variables": i(1, 1), "rhs": false})}},
		{w67Table, al.Inputs{"domains": a(i(1)), "tuples": a(i(1), i(1))}},
	} {
		if _, e := x.fn(t.Context(), x.in); e == nil {
			t.Fatal("invalid model admitted", x.in)
		}
	}
}

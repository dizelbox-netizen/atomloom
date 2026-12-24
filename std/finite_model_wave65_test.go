package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func w65A(xs ...any) []any {
	if xs == nil {
		return []any{}
	}
	return xs
}
func w65I(xs ...int64) []any {
	out := []any{}
	for _, x := range xs {
		out = append(out, x)
	}
	return out
}
func w65Arc(a, b int64) al.Inputs               { return al.Inputs{"from": a, "to": b} }
func w65Atom(s string) al.Inputs                { return al.Inputs{"op": "atom", "label": s} }
func w65Unary(op string, x al.Inputs) al.Inputs { return al.Inputs{"op": op, "arg": x} }
func w65Block(u, d []any) al.Inputs             { return al.Inputs{"uses": u, "defines": d} }
func TestFiniteModelWave65(t *testing.T) {
	a := w65A
	i := w65I
	edge := w65Arc
	labels := a(a("start"), a("good"), a("bad"))
	arcs := a(edge(0, 1), edge(0, 2))
	got, e := w65CTL(t.Context(), al.Inputs{"labels": labels, "arcs": arcs, "initial": i(0), "formula": w65Unary("AF", w65Atom("good"))})
	if e != nil || !reflect.DeepEqual(got, al.Inputs{"satisfying": i(1), "initial_satisfying": i(), "all_initial_satisfy": false, "stutter_deadlocks": i(1, 2)}) {
		t.Fatal(got, e)
	}
	got, e = w65LTL(t.Context(), al.Inputs{"labels": a(a("start"), a("good")), "formula": w65Unary("X", w65Atom("good"))})
	if e != nil || !reflect.DeepEqual(got, al.Inputs{"at_start": true, "satisfying_positions": i(0)}) {
		t.Fatal(got, e)
	}
	got, e = w65Buchi(t.Context(), al.Inputs{"node_count": int64(4), "arcs": a(edge(0, 1), edge(1, 2), edge(2, 1), edge(2, 3)), "initial": i(0), "acceptance_sets": a(i(1), i(2))})
	if e != nil || !reflect.DeepEqual(got, al.Inputs{"accepted": true, "prefix": i(0, 1), "loop": i(1, 2, 1), "component": i(1, 2)}) {
		t.Fatal(got, e)
	}
	got, e = w65Fairness(t.Context(), al.Inputs{"loop": a(al.Inputs{"enabled": a("a", "b"), "taken": "a"}, al.Inputs{"enabled": a("a", "b"), "taken": "a"}), "rules": a(al.Inputs{"action": "b", "kind": "weak"}, al.Inputs{"action": "b", "kind": "strong"})})
	if e != nil || got.(al.Inputs)["fair"] != false {
		t.Fatal(got, e)
	}
	got, e = w65Game(t.Context(), al.Inputs{"owners": i(0, 1, 1, 0), "arcs": a(edge(0, 1), edge(0, 2), edge(1, 3), edge(2, 2), edge(2, 3)), "targets": i(3)})
	if e != nil || !reflect.DeepEqual(got.(al.Inputs)["winning"], i(0, 1, 3)) {
		t.Fatal(got, e)
	}
	tr := func(a, b int64, s string) al.Inputs { return al.Inputs{"from": a, "to": b, "action": s} }
	got, e = w65Bisim(t.Context(), al.Inputs{"labels": a(a("s"), a("s"), a("t")), "transitions": a(tr(0, 2, "go"), tr(1, 2, "go"), tr(2, 2, "wait"))})
	if e != nil || !reflect.DeepEqual(got, al.Inputs{"class_of": i(0, 0, 1), "classes": a(i(0, 1), i(2)), "refinement_rounds": int64(0)}) {
		t.Fatal(got, e)
	}
	t1 := al.Inputs{"consume": i(1, 0), "produce": i(0, 1)}
	got, e = w65Petri(t.Context(), al.Inputs{"initial": i(1, 0), "capacity": i(1, 1), "transitions": a(t1)})
	if e != nil || !reflect.DeepEqual(got.(al.Inputs)["deadlocks"], i(1)) || got.(al.Inputs)["state_count"] != int64(2) {
		t.Fatal(got, e)
	}
	cfg := al.Inputs{"blocks": a(w65Block(a(), a("x")), w65Block(a("x"), a("y")), w65Block(a(), a()), w65Block(a("y"), a())), "arcs": a(edge(0, 1), edge(0, 2), edge(1, 3), edge(2, 3)), "entry": int64(0)}
	got, e = w65Live(t.Context(), cfg)
	if e != nil || !reflect.DeepEqual(got.(al.Inputs)["blocks"].([]any)[0].(al.Inputs)["live_in"], a("y")) {
		t.Fatal(got, e)
	}
	got, e = w65Reaching(t.Context(), cfg)
	if e != nil || !reflect.DeepEqual(got.(al.Inputs)["blocks"].([]any)[3].(al.Inputs)["reaching_in"], a(al.Inputs{"block": int64(0), "variable": "x"}, al.Inputs{"block": int64(1), "variable": "y"})) {
		t.Fatal(got, e)
	}
	cfg["entry_defined"] = a()
	got, e = w65Definite(t.Context(), cfg)
	if e != nil || got.(al.Inputs)["all_reachable_uses_definitely_assigned"] != false || !reflect.DeepEqual(got.(al.Inputs)["blocks"].([]any)[3].(al.Inputs)["possibly_unassigned_uses"], a("y")) {
		t.Fatal(got, e)
	}
}

// Independent exhaustive path-based EF oracle over all 3-node directed
// graphs (512), includes deadlock (stutter does not change reachability).
func TestFiniteModelWave65EFExhaustive(t *testing.T) {
	for code := 0; code < 512; code++ {
		arcs := []any{}
		g := [3][3]bool{}
		for i := 0; i < 3; i++ {
			for j := 0; j < 3; j++ {
				if code&(1<<(i*3+j)) != 0 {
					g[i][j] = true
					arcs = append(arcs, w65Arc(int64(i), int64(j)))
				}
			}
		}
		want := []any{}
		for i := 0; i < 3; i++ {
			yes := i == 2 || g[i][2]
			for k := 0; k < 3; k++ {
				yes = yes || g[i][k] && g[k][2]
			}
			if yes {
				want = append(want, int64(i))
			}
		}
		got, e := w65CTL(t.Context(), al.Inputs{"labels": w65A(w65A(), w65A(), w65A("p")), "arcs": arcs, "initial": w65I(0), "formula": w65Unary("EF", w65Atom("p"))})
		if e != nil || !reflect.DeepEqual(got.(al.Inputs)["satisfying"], want) {
			t.Fatal(code, got, want, e)
		}
	}
}
func TestFiniteModelWave65Refusals(t *testing.T) {
	a := w65A
	i := w65I
	edge := w65Arc
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{w65CTL, al.Inputs{"labels": a(a()), "arcs": a(), "initial": i(0), "formula": w65Unary("X", w65Atom("p"))}, al.Invalid},
		{w65LTL, al.Inputs{"labels": a(a()), "formula": w65Unary("AX", w65Atom("p"))}, al.Invalid},
		{w65Buchi, al.Inputs{"node_count": int64(1), "arcs": a(edge(0, 0), edge(0, 0)), "initial": i(0), "acceptance_sets": a()}, al.Invalid},
		{w65Fairness, al.Inputs{"loop": a(al.Inputs{"enabled": a("a"), "taken": "b"}), "rules": a()}, al.Invalid},
		{w65Game, al.Inputs{"owners": i(2), "arcs": a(), "targets": i()}, al.Invalid},
		{w65Bisim, al.Inputs{"labels": a(a()), "transitions": a(al.Inputs{"from": int64(0), "to": int64(1), "action": "a"})}, al.Invalid},
		{w65Petri, al.Inputs{"initial": i(0), "capacity": i(1), "transitions": a(al.Inputs{"consume": i(0), "produce": i(1)})}, al.Limit},
		{w65Live, al.Inputs{"blocks": a(w65Block(a("x", "x"), a())), "arcs": a(), "entry": int64(0)}, al.Invalid},
		{w65Reaching, al.Inputs{"blocks": a(w65Block(a(), a())), "arcs": a(edge(0, 1)), "entry": int64(0)}, al.Invalid},
		{w65Definite, al.Inputs{"blocks": a(w65Block(a(), a())), "arcs": a(), "entry": int64(0), "entry_defined": a("x", "x")}, al.Invalid},
	} {
		got, e := c.fn(t.Context(), c.in)
		if got != nil || !al.Is(e, c.code) {
			t.Fatal(c.in, got, e)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, e := w65CTL(ctx, al.Inputs{"labels": a(a()), "arcs": a(), "initial": i(0), "formula": al.Inputs{"op": "true"}}); got != nil || !al.Is(e, al.Canceled) {
		t.Fatal(got, e)
	}
}

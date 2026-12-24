package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"os"
	"testing"
)

func TestScienceWave76ExactExample(t *testing.T) {
	read := func(p string) al.Inputs {
		b, e := os.ReadFile(p)
		if e != nil {
			t.Fatal(e)
		}
		v, e := al.Decode(b)
		if e != nil {
			t.Fatal(e)
		}
		return v.(al.Inputs)
	}
	d := read("../examples/science-wave76/input.json")
	want := read("../examples/science-wave76/expected.json")
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"branch", s76Branch, []string{"initial", "offspring_weights", "generations"}}, {"wright_fisher", s76WF, []string{"population", "initial_count", "mutation_forward", "mutation_backward", "scale", "generations"}}, {"leslie", s76Leslie, []string{"initial", "fecundity", "survival", "scale", "terminal_retains", "steps"}}, {"consumer", s76Consumer, []string{"resource", "consumer", "capacity", "growth", "encounter", "conversion", "mortality", "steps"}}, {"sir", s76SIR, []string{"susceptible", "infectious", "removed", "contact", "removal", "steps"}}, {"diffusion", s76Diffusion, []string{"initial", "capacities", "edges", "scale", "steps"}}, {"heat", s76Heat, []string{"initial", "ratio", "steps"}}, {"transport", s76Transport, []string{"initial", "courant", "steps"}}, {"extent", s76Extent, []string{"initial", "changes", "conservation_vectors", "events"}}, {"automaton", s76CA, []string{"initial", "rule", "steps"}}, {"verlet", s76Verlet, []string{"position", "momentum", "stiffness", "step_size", "steps"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := al.Inputs{}
			for _, k := range c.keys {
				v := k
				if k == "initial" || k == "steps" || k == "scale" || k == "generations" {
					v = c.name + "_" + k
				}
				in[k] = d[v]
			}
			got, e := c.fn(t.Context(), in)
			a, _ := json.Marshal(got)
			b, _ := json.Marshal(want[c.name])
			if e != nil || !bytes.Equal(a, b) {
				t.Fatal(e, string(a), string(b))
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if v, e := c.fn(ctx, in); v != nil || !al.Is(e, al.Canceled) {
				t.Fatal("cancel", v, e)
			}
		})
	}
}
func TestScienceWave76Boundaries(t *testing.T) {
	ints := func(x ...int64) []any {
		a := []any{}
		for _, v := range x {
			a = append(a, v)
		}
		return a
	}
	ratio := func(n, d int64) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	reject := func(f func(context.Context, al.Inputs) (any, error), in al.Inputs, code al.Code) {
		t.Helper()
		if v, e := f(t.Context(), in); v != nil || !al.Is(e, code) {
			t.Fatal(v, e)
		}
	}
	check := func(f func(context.Context, al.Inputs) (any, error), in al.Inputs, w any) {
		t.Helper()
		v, e := f(t.Context(), in)
		a, _ := json.Marshal(v)
		b, _ := json.Marshal(w)
		if e != nil || !bytes.Equal(a, b) {
			t.Fatal(e, string(a), string(b))
		}
	}
	reject(s76Branch, al.Inputs{"initial": int64(64), "offspring_weights": ints(0, 0, 1), "generations": int64(1)}, al.Limit)
	check(s76Branch, al.Inputs{"initial": int64(0), "offspring_weights": ints(0, 0, 1), "generations": int64(1)}, []any{al.Inputs{"generation": int64(0), "probabilities_by_count": []any{"1"}, "extinction_probability": "1"}, al.Inputs{"generation": int64(1), "probabilities_by_count": []any{"1"}, "extinction_probability": "1"}})
	reject(s76WF, al.Inputs{"population": int64(2), "initial_count": int64(3), "mutation_forward": int64(0), "mutation_backward": int64(0), "scale": int64(1), "generations": int64(1)}, al.Invalid)
	reject(s76Leslie, al.Inputs{"initial": ints(1, 1), "fecundity": ints(1, 1), "survival": ints(1, 1), "scale": int64(1), "terminal_retains": false, "steps": int64(1)}, al.Invalid)
	reject(s76Consumer, al.Inputs{"resource": int64(1), "consumer": int64(2), "capacity": int64(1), "growth": ratio(0, 1), "encounter": ratio(1, 1), "conversion": ratio(1, 1), "mortality": ratio(0, 1), "steps": int64(1)}, al.Invalid)
	reject(s76SIR, al.Inputs{"susceptible": int64(0), "infectious": int64(0), "removed": int64(0), "contact": ratio(1, 1), "removal": ratio(1, 1), "steps": int64(1)}, al.Invalid)
	reject(s76Diffusion, al.Inputs{"initial": ints(1, 0), "capacities": ints(1, 1), "edges": []any{al.Inputs{"from": int64(0), "to": int64(1), "conductance": int64(2)}}, "scale": int64(1), "steps": int64(1)}, al.Invalid)
	check(s76Heat, al.Inputs{"initial": ints(0, 1, 0), "ratio": ratio(1, 2), "steps": int64(1)}, []any{al.Inputs{"step": int64(0), "values": []any{"0", "1", "0"}}, al.Inputs{"step": int64(1), "values": []any{"0", "1/3", "0"}}})
	check(s76Transport, al.Inputs{"initial": ints(math.MaxInt64, 0), "courant": ratio(-1, 1), "steps": int64(1)}, []any{al.Inputs{"step": int64(0), "values": []any{"9223372036854775807", "0"}, "total": "9223372036854775807"}, al.Inputs{"step": int64(1), "values": []any{"0", "9223372036854775807"}, "total": "9223372036854775807"}})
	reject(s76Extent, al.Inputs{"initial": ints(1, 0), "changes": []any{ints(-1, 1)}, "conservation_vectors": []any{ints(1, 1)}, "events": []any{al.Inputs{"reaction": int64(0), "extent": int64(2)}}}, al.Invalid)
	check(s76CA, al.Inputs{"initial": ints(0, 0), "rule": int64(255), "steps": int64(2)}, al.Inputs{"states": []any{"00", "11", "11"}, "first_repeat": al.Inputs{"first_step": int64(1), "repeat_step": int64(2), "period": int64(1)}})
	reject(s76Verlet, al.Inputs{"position": int64(1), "momentum": int64(0), "stiffness": ratio(4, 1), "step_size": ratio(1, 1), "steps": int64(1)}, al.Invalid)
}

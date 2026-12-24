package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestCausalWave62ExactExample(t *testing.T) {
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
	d := read("../examples/causal-wave62/input.json")
	want := read("../examples/causal-wave62/expected.json")
	cases := []struct {
		name  string
		fn    func(context.Context, al.Inputs) (any, error)
		keys  []string
		graph bool
	}{
		{"separation", c62Dsep, []string{"left", "right", "conditioned"}, true},
		{"backdoor", c62Backdoor, []string{"exposure", "outcome", "candidates"}, true},
		{"frontdoor", c62Frontdoor, []string{"exposure", "outcome", "mediators"}, true},
		{"equivalence", c62Equivalence, []string{"other_arcs"}, true},
		{"instrument_check", c62Instrument, []string{"instrument", "exposure", "outcome", "conditioned"}, true},
		{"bayes", c62Bayes, []string{"tables", "scale", "evidence", "query", "intervention"}, true},
		{"counterfactual", c62SCM, []string{"mechanisms", "noise_weights", "scale", "evidence", "query", "intervention"}, true},
		{"empirical", c62Empirical, []string{"cells"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := al.Inputs{}
			if c.graph {
				in["node_count"] = d["node_count"]
				in["arcs"] = d["arcs"]
			}
			for _, k := range c.keys {
				in[k] = d[k]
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
				t.Fatal("cancellation", v, e)
			}
		})
	}
}
func TestCausalWave62Boundaries(t *testing.T) {
	a := func(x, y int64) al.Inputs { return al.Inputs{"from": x, "to": y} }
	ints := func(x ...int64) []any {
		out := []any{}
		for _, v := range x {
			out = append(out, v)
		}
		return out
	}
	check := func(fn func(context.Context, al.Inputs) (any, error), in al.Inputs, key string, w any) {
		t.Helper()
		v, e := fn(t.Context(), in)
		if e != nil {
			t.Fatal(e)
		}
		a, _ := json.Marshal(v.(al.Inputs)[key])
		b, _ := json.Marshal(w)
		if !bytes.Equal(a, b) {
			t.Fatal(key, string(a), string(b))
		}
	}
	reject := func(fn func(context.Context, al.Inputs) (any, error), in al.Inputs, code al.Code) {
		t.Helper()
		if v, e := fn(t.Context(), in); v != nil || !al.Is(e, code) {
			t.Fatal(v, e)
		}
	}
	in := al.Inputs{"node_count": int64(4), "arcs": []any{a(0, 2), a(1, 2), a(2, 3)}, "left": ints(0), "right": ints(1), "conditioned": ints()}
	check(c62Dsep, in, "separated", true)
	in["conditioned"] = ints(3)
	check(c62Dsep, in, "separated", false)
	in["conditioned"] = ints(0)
	reject(c62Dsep, in, al.Invalid)
	in = al.Inputs{"node_count": int64(4), "arcs": []any{a(0, 1), a(0, 2), a(1, 3), a(2, 3)}, "exposure": int64(0), "outcome": int64(3), "mediators": ints(1, 2)}
	check(c62Frontdoor, in, "criterion_met", true)
	in["mediators"] = ints(1)
	check(c62Frontdoor, in, "criterion_met", false)
	in = al.Inputs{"node_count": int64(2), "arcs": []any{a(0, 1)}, "tables": []any{ints(1), ints(0, 2)}, "scale": int64(2), "evidence": []any{}, "query": []any{al.Inputs{"node": int64(1), "value": int64(1)}}, "intervention": []any{}}
	check(c62Bayes, in, "conditional_probability", "1/2")
	in["intervention"] = []any{al.Inputs{"node": int64(0), "value": int64(1)}}
	check(c62Bayes, in, "conditional_probability", "1")
	in["evidence"] = []any{al.Inputs{"node": int64(0), "value": int64(0)}}
	reject(c62Bayes, in, al.Invalid)
	in = al.Inputs{"node_count": int64(2), "arcs": []any{a(0, 1)}, "mechanisms": []any{ints(0, 1), ints(0, 1, 1, 0)}, "noise_weights": ints(1, 1), "scale": int64(2), "evidence": []any{al.Inputs{"node": int64(0), "value": int64(0)}, al.Inputs{"node": int64(1), "value": int64(1)}}, "query": []any{al.Inputs{"node": int64(1), "value": int64(0)}}, "intervention": []any{al.Inputs{"node": int64(0), "value": int64(1)}}}
	check(c62SCM, in, "conditional_probability", "1")
	check(c62SCM, in, "evidence_probability", "1/4")
	rows := []any{}
	for i := int64(0); i < 257; i++ {
		rows = append(rows, al.Inputs{"stratum": int64(0), "x": i, "y": i, "count": int64(1)})
	}
	reject(c62Empirical, al.Inputs{"cells": rows}, al.Limit)
}

package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestCFGWave139Example(t *testing.T) {
	read := func(p string) al.Inputs {
		t.Helper()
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
	data := read("../examples/cfg-wave139/input.json")
	want := read("../examples/cfg-wave139/expected.json")
	for _, q := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"frontier", c139Frontier, []string{"graph", "definitions"}},
		{"loops", c139Loops, []string{"graph"}},
		{"control", c139Control, []string{"graph", "exit"}},
		{"ssa", c139SSA, []string{"graph", "variables", "definitions", "uses"}},
		{"sccp", c139SCCP, []string{"graph", "domain", "definitions", "branches"}},
		{"available", c139Available, []string{"graph", "expressions", "gen", "kill"}},
		{"copies", c139CopyMust, []string{"graph", "variables", "assignments"}},
		{"matched", c139Matched, []string{"nodes", "start", "goal", "max_stack", "edges"}},
		{"andersen", c139Andersen, []string{"variables", "objects", "constraints"}},
		{"allocation", c139RegisterCost, []string{"registers", "variables", "interference", "copies"}},
		{"interval", c139IntervalFlow, []string{"graph", "domain", "initial", "saturate", "transfers", "guards"}},
	} {
		t.Run(q.name, func(t *testing.T) {
			in := al.Inputs{}
			for _, k := range q.keys {
				in[k] = data[q.name+"_"+k]
			}
			before, _ := json.Marshal(in)
			got, e := q.fn(t.Context(), in)
			if e != nil {
				t.Fatal(e)
			}
			a, _ := json.Marshal(got)
			b, _ := json.Marshal(want[q.name])
			if !bytes.Equal(a, b) {
				t.Fatalf("got %s want %s", a, b)
			}
			after, _ := json.Marshal(in)
			if !bytes.Equal(before, after) {
				t.Fatal("input mutated")
			}
			cancel, stop := context.WithCancel(t.Context())
			stop()
			if _, e := q.fn(cancel, in); e == nil {
				t.Fatal("canceled input accepted")
			}
			if _, e := q.fn(t.Context(), al.Inputs{}); e == nil {
				t.Fatal("missing inputs accepted")
			}
		})
	}
}

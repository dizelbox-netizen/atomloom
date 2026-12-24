package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestSynthesisWave130Example(t *testing.T) {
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
	d := read("../examples/synthesis-wave130/input.json")
	want := read("../examples/synthesis-wave130/expected.json")
	for _, c := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"synthesize", s130Synthesize, []string{"model", "examples", "target_type", "max_nodes"}},
		{"sketch", s130Sketch, []string{"model", "nodes", "holes", "examples"}},
		{"repair", s130Repair, []string{"model", "nodes", "examples"}},
		{"query", s130Query, []string{"scenarios", "costs"}},
		{"precondition", s130Precondition, []string{"model", "nodes", "allowed"}},
		{"nondet", s130Nondet, []string{"model", "nodes", "assignments"}},
		{"memory", s130Memory, []string{"nodes", "outputs"}},
		{"recompute", s130Recompute, []string{"nodes", "outputs", "memory"}},
		{"macro", s130Macro, []string{"sequences", "macros"}},
		{"critical", s130Critical, []string{"rules"}},
		{"rewrite", s130Rewrite, []string{"rules", "start", "state_limit", "node_limit"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := al.Inputs{}
			for _, k := range c.keys {
				in[k] = d[c.name+"_"+k]
			}
			before, _ := json.Marshal(in)
			got, e := c.fn(t.Context(), in)
			if e != nil {
				t.Fatal(e)
			}
			a, e := json.Marshal(got)
			if e != nil {
				t.Fatal(e)
			}
			b, e := json.Marshal(want[c.name])
			if e != nil {
				t.Fatal(e)
			}
			if !bytes.Equal(a, b) {
				t.Fatal(string(a), string(b))
			}
			after, _ := json.Marshal(in)
			if !bytes.Equal(before, after) {
				t.Fatal("mutation")
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if _, e = c.fn(ctx, in); al.CodeOf(e) != al.Canceled {
				t.Fatal("cancellation", e)
			}
		})
	}
}
func TestSynthesisWave130Refusals(t *testing.T) {
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		raw  string
		code al.Code
	}{
		{s130Synthesize, `{"model":false,"examples":[{"values":[0,1],"output":1},{"values":[1,2],"output":0},{"values":[2,0],"output":2}],"target_type":0,"max_nodes":4}`, al.Invalid},
		{s130Sketch, `{"model":false,"nodes":[{"input":0},{"hole":0},{"op":0,"args":[0,1]},{"op":0,"args":[2,1]}],"holes":[{"type":0,"values":[0,1,2],"costs":[0,4,2]}],"examples":[{"values":[0,1],"output":1},{"values":[1,0],"output":2}]}`, al.Invalid},
		{s130Repair, `{"model":false,"nodes":[{"input":0},{"input":1},{"ops":[1,0],"costs":[0,3],"args":[0,1]}],"examples":[{"values":[0,1],"output":1},{"values":[1,2],"output":0},{"values":[2,0],"output":2}]}`, al.Invalid},
		{s130Query, `{"scenarios":false,"costs":[1,2]}`, al.Invalid},
		{s130Precondition, `{"model":false,"nodes":[{"input":0},{"op":3,"args":[0]}],"allowed":[0]}`, al.Invalid},
		{s130Nondet, `{"model":false,"nodes":[{"op":0,"args":[]},{"op":1,"args":[0,0]}],"assignments":[[]]}`, al.Invalid},
		{s130Memory, `{"nodes":false,"outputs":[4]}`, al.Invalid},
		{s130Recompute, `{"nodes":false,"outputs":[4],"memory":7}`, al.Invalid},
		{s130Macro, `{"sequences":false,"macros":[{"tokens":[1,2],"dictionary_cost":1,"use_cost":1},{"tokens":[1,2,3],"dictionary_cost":2,"use_cost":1}]}`, al.Invalid},
		{s130Critical, `{"rules":false}`, al.Invalid},
		{s130Rewrite, `{"rules":false,"start":{"f":1,"args":[{"f":1,"args":[{"f":0,"args":[]}]}]},"state_limit":16,"node_limit":16}`, al.Invalid},
		{s130Synthesize, `{"model":{"sizes":[3],"inputs":[0,0],"operators":[{"args":[0,0],"result":0,"cost":2,"table":[]},{"args":[0,0],"result":0,"cost":1,"table":[0,0,0,0,1,2,0,2,1]},{"args":[0],"result":0,"cost":1,"table":[1,2,0]},{"args":[0],"result":0,"cost":1,"table":[null,0,1]}]},"examples":[{"values":[0,1],"output":1},{"values":[1,2],"output":0},{"values":[2,0],"output":2}],"target_type":0,"max_nodes":4}`, al.Invalid},
		{s130Sketch, `{"model":{"sizes":[3],"inputs":[0,0],"operators":[{"args":[0,0],"result":0,"cost":2,"table":[0,1,2,1,2,0,2,0,1]},{"args":[0,0],"result":0,"cost":1,"table":[0,0,0,0,1,2,0,2,1]},{"args":[0],"result":0,"cost":1,"table":[1,2,0]},{"args":[0],"result":0,"cost":1,"table":[null,0,1]}]},"nodes":[{"input":0},{"hole":-1},{"op":0,"args":[0,1]},{"op":0,"args":[2,1]}],"holes":[{"type":0,"values":[0,1,2],"costs":[0,4,2]}],"examples":[{"values":[0,1],"output":1},{"values":[1,0],"output":2}]}`, al.Invalid},
		{s130Repair, `{"model":{"sizes":[3],"inputs":[0,0],"operators":[{"args":[0,0],"result":0,"cost":2,"table":[0,1,2,1,2,0,2,0,1]},{"args":[0,0],"result":0,"cost":1,"table":[0,0,0,0,1,2,0,2,1]},{"args":[0],"result":0,"cost":1,"table":[1,2,0]},{"args":[0],"result":0,"cost":1,"table":[null,0,1]}]},"nodes":[{"input":0},{"input":1},{"ops":[1,2],"costs":[0,3],"args":[0,1]}],"examples":[{"values":[0,1],"output":1},{"values":[1,2],"output":0},{"values":[2,0],"output":2}]}`, al.Invalid},
		{s130Query, `{"scenarios":[{"label":0,"weight":0,"answers":[0,1]},{"label":1,"weight":1,"answers":[1,1]},{"label":2,"weight":2,"answers":[1,2]}],"costs":[1,2]}`, al.Invalid},
		{s130Memory, `{"nodes":[{"deps":[],"size":2,"cost":3},{"deps":[0,0],"size":3,"cost":1},{"deps":[0,1],"size":2,"cost":2},{"deps":[0],"size":1,"cost":1},{"deps":[2,3],"size":2,"cost":1}],"outputs":[4]}`, al.Limit},
		{s130Macro, `{"sequences":[[1,2,1,2,3],[1,2,1,2]],"macros":[{"tokens":[1],"dictionary_cost":1,"use_cost":1},{"tokens":[1,2,3],"dictionary_cost":2,"use_cost":1}]}`, al.Invalid},
		{s130Critical, `{"rules":[{"lhs":{"f":1,"args":[{"v":0}]},"rhs":{"v":63}},{"lhs":{"f":1,"args":[{"f":0,"args":[]}]},"rhs":{"f":2,"args":[]}}]}`, al.Invalid},
		{s130Rewrite, `{"rules":[{"lhs":{"f":1,"args":[{"v":0}]},"rhs":{"v":0}},{"lhs":{"f":1,"args":[{"f":0,"args":[]}]},"rhs":{"f":2,"args":[]}}],"start":{"v":0},"state_limit":16,"node_limit":16}`, al.Invalid},
		{s130Synthesize, `{"model":{"sizes":[3],"inputs":[0,0],"operators":[{"args":[0,0],"result":0,"cost":2,"table":[0,1,2,1,2,0,2,0,1]},{"args":[0,0],"result":0,"cost":1,"table":[0,0,0,0,1,2,0,2,1]},{"args":[0],"result":0,"cost":1,"table":[1,2,0]},{"args":[0],"result":0,"cost":1,"table":[null,0,1]}]},"examples":[{"values":[0,1],"output":1},{"values":[1,2],"output":0},{"values":[2,0],"output":2}],"target_type":0,"max_nodes":9}`, al.Limit},
		{s130Recompute, `{"nodes":[{"deps":[],"size":2,"cost":3},{"deps":[],"size":3,"cost":1},{"deps":[0,1],"size":2,"cost":2},{"deps":[0],"size":1,"cost":1},{"deps":[2,3],"size":2,"cost":1}],"outputs":[4],"memory":16000001}`, al.Limit},
	} {
		v, e := al.Decode([]byte(c.raw))
		if e != nil {
			t.Fatal(e)
		}
		got, e := c.fn(t.Context(), v.(al.Inputs))
		if got != nil || al.CodeOf(e) != c.code {
			t.Fatalf("%s: result=%v got %v want %v", c.raw, got, e, c.code)
		}
	}
}

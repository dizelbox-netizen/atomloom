package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestRelationalTestingWave136Example(t *testing.T) {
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
	d := read("../examples/relationaltesting-wave136/input.json")
	want := read("../examples/relationaltesting-wave136/expected.json")
	for _, c := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"core", q136Core, []string{"model", "query"}},
		{"counter", q136Counter, []string{"model", "left", "right", "multiplicity_cap", "constraints"}},
		{"determinacy", q136Determinacy, []string{"model", "views", "target", "constraints"}},
		{"repair", q136Repair, []string{"model", "present", "costs", "constraints"}},
		{"implication", q136Implication, []string{"model", "premises", "conclusion"}},
		{"chase", q136Chase, []string{"arities", "facts", "constraints", "max_steps"}},
		{"viewupdate", q136ViewUpdate, []string{"model", "present", "costs", "query", "desired", "constraints"}},
		{"responsibility", q136Responsibility, []string{"model", "present", "query", "answer", "target_tuple"}},
		{"whynot", q136WhyNot, []string{"model", "present", "query", "answer"}},
		{"mutation", q136Mutation, []string{"model", "reference", "mutants", "constraints"}},
		{"certain", q136Certain, []string{"model", "present", "query", "constraints"}},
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
func TestRelationalTestingWave136Refusals(t *testing.T) {
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		raw  string
		code al.Code
	}{
		{q136Core, `{"model":false,"query":{"variables":3,"atoms":[{"relation":0,"args":[0,1]},{"relation":0,"args":[0,2]}],"head":[0]}}`, al.Invalid},
		{q136Counter, `{"model":false,"left":{"variables":2,"atoms":[{"relation":0,"args":[0,1]}],"head":[0]},"right":{"variables":2,"atoms":[{"relation":0,"args":[0,1]},{"relation":1,"args":[1]}],"head":[0]},"multiplicity_cap":2,"constraints":[]}`, al.Invalid},
		{q136Determinacy, `{"model":false,"views":[{"variables":1,"atoms":[{"relation":1,"args":[0]}],"head":[0]}],"target":{"variables":2,"atoms":[{"relation":0,"args":[0,1]}],"head":[0]},"constraints":[]}`, al.Invalid},
		{q136Repair, `{"model":false,"present":[0,1,2,4],"costs":[2,1,3,4,1,2],"constraints":[{"kind":"fd","relation":0,"lhs":[0],"rhs":[1]},{"kind":"ind","from":0,"to":1,"lhs":[1],"rhs":[0]}]}`, al.Invalid},
		{q136Implication, `{"model":false,"premises":[{"kind":"fd","relation":0,"lhs":[0],"rhs":[1]}],"conclusion":{"kind":"ind","from":0,"to":1,"lhs":[1],"rhs":[0]}}`, al.Invalid},
		{q136Chase, `{"arities":false,"facts":[{"relation":0,"values":[0,1]},{"relation":1,"values":[0,2]}],"constraints":[{"kind":"ind","from":0,"to":1,"lhs":[0,1],"rhs":[0,1]},{"kind":"fd","relation":1,"lhs":[0],"rhs":[1]}],"max_steps":8}`, al.Invalid},
		{q136ViewUpdate, `{"model":false,"present":[0,4],"costs":[1,2,2,2,1,1],"query":{"variables":2,"atoms":[{"relation":0,"args":[0,1]},{"relation":1,"args":[1]}],"head":[0]},"desired":[[1]],"constraints":[{"kind":"ind","from":0,"to":1,"lhs":[1],"rhs":[0]}]}`, al.Invalid},
		{q136Responsibility, `{"model":false,"present":[0,1,4,5],"query":{"variables":2,"atoms":[{"relation":0,"args":[0,1]},{"relation":1,"args":[1]}],"head":[0]},"answer":[0],"target_tuple":0}`, al.Invalid},
		{q136WhyNot, `{"model":false,"present":[0],"query":{"variables":2,"atoms":[{"relation":0,"args":[0,1]},{"relation":1,"args":[1]}],"head":[0]},"answer":[1]}`, al.Invalid},
		{q136Mutation, `{"model":false,"reference":{"variables":2,"atoms":[{"relation":0,"args":[0,1]}],"head":[0]},"mutants":[{"variables":2,"atoms":[{"relation":0,"args":[0,1]},{"relation":1,"args":[1]}],"head":[0]},{"variables":1,"atoms":[{"relation":1,"args":[0]}],"head":[0]},{"variables":2,"atoms":[{"relation":0,"args":[0,1]},{"relation":0,"args":[0,1]}],"head":[0]}],"constraints":[]}`, al.Invalid},
		{q136Certain, `{"model":false,"present":[0,1,2,4],"query":{"variables":2,"atoms":[{"relation":0,"args":[0,1]}],"head":[0]},"constraints":[{"kind":"fd","relation":0,"lhs":[0],"rhs":[1]}]}`, al.Invalid},
		{q136Core, `{"model":{"domain":2,"arities":[2,1],"tuples":[{"relation":0,"values":[0,0]},{"relation":0,"values":[0,1]},{"relation":0,"values":[1,0]},{"relation":0,"values":[1,1]},{"relation":1,"values":[0]},{"relation":1,"values":[1]}]},"query":{"variables":4,"atoms":[{"relation":0,"args":[0,1]},{"relation":0,"args":[0,2]}],"head":[0]}}`, al.Invalid},
		{q136Repair, `{"model":{"domain":2,"arities":[2,1],"tuples":[{"relation":0,"values":[0,0]},{"relation":0,"values":[0,1]},{"relation":0,"values":[1,0]},{"relation":0,"values":[1,1]},{"relation":1,"values":[0]},{"relation":1,"values":[1]}]},"present":[0,0],"costs":[2,1,3,4,1,2],"constraints":[{"kind":"fd","relation":0,"lhs":[0],"rhs":[1]},{"kind":"ind","from":0,"to":1,"lhs":[1],"rhs":[0]}]}`, al.Invalid},
		{q136Chase, `{"arities":[2,2],"facts":[{"relation":0,"values":[0,-1]},{"relation":1,"values":[0,2]}],"constraints":[{"kind":"ind","from":0,"to":1,"lhs":[0,1],"rhs":[0,1]},{"kind":"fd","relation":1,"lhs":[0],"rhs":[1]}],"max_steps":8}`, al.Invalid},
		{q136ViewUpdate, `{"model":{"domain":2,"arities":[2,1],"tuples":[{"relation":0,"values":[0,0]},{"relation":0,"values":[0,1]},{"relation":0,"values":[1,0]},{"relation":0,"values":[1,1]},{"relation":1,"values":[0]},{"relation":1,"values":[1]}]},"present":[0,4],"costs":[1,2,2,2,1,1],"query":{"variables":2,"atoms":[{"relation":0,"args":[0,1]},{"relation":1,"args":[1]}],"head":[0]},"desired":[[1],[1]],"constraints":[{"kind":"ind","from":0,"to":1,"lhs":[1],"rhs":[0]}]}`, al.Invalid},
		{q136Responsibility, `{"model":{"domain":2,"arities":[2,1],"tuples":[{"relation":0,"values":[0,0]},{"relation":0,"values":[0,1]},{"relation":0,"values":[1,0]},{"relation":0,"values":[1,1]},{"relation":1,"values":[0]},{"relation":1,"values":[1]}]},"present":[0,1,4,5],"query":{"variables":2,"atoms":[{"relation":0,"args":[0,1]},{"relation":1,"args":[1]}],"head":[0]},"answer":[0],"target_tuple":3}`, al.Invalid},
		{q136Certain, `{"model":{"domain":2,"arities":[2,1],"tuples":[{"relation":0,"values":[0,0]},{"relation":0,"values":[0,1]},{"relation":0,"values":[1,0]},{"relation":0,"values":[1,1]},{"relation":1,"values":[0]},{"relation":1,"values":[1]}]},"present":[0,1,2,4],"query":{"variables":2,"atoms":[{"relation":0,"args":[0,1]}],"head":[0]},"constraints":[{"kind":"ind","from":0,"to":1,"lhs":[1],"rhs":[0]}]}`, al.Invalid},
		{q136Counter, `{"model":{"domain":2,"arities":[2,1],"tuples":[{"relation":0,"values":[0,0]},{"relation":0,"values":[0,1]},{"relation":0,"values":[1,0]},{"relation":0,"values":[1,1]},{"relation":1,"values":[0]},{"relation":1,"values":[1]}]},"left":{"variables":2,"atoms":[{"relation":0,"args":[0,1]}],"head":[0]},"right":{"variables":2,"atoms":[{"relation":0,"args":[0,1]},{"relation":1,"args":[1]}],"head":[0]},"multiplicity_cap":3,"constraints":[]}`, al.Limit},
		{q136Chase, `{"arities":[2,2],"facts":[{"relation":0,"values":[0,1]},{"relation":1,"values":[0,2]}],"constraints":[{"kind":"ind","from":0,"to":1,"lhs":[0,1],"rhs":[0,1]},{"kind":"fd","relation":1,"lhs":[0],"rhs":[1]}],"max_steps":129}`, al.Limit},
	} {
		v, e := al.Decode([]byte(c.raw))
		if e != nil {
			t.Fatal(e)
		}
		got, e := c.fn(t.Context(), v.(al.Inputs))
		if got != nil || al.CodeOf(e) != c.code {
			t.Fatalf("%s result=%v got=%v want=%v", c.raw, got, e, c.code)
		}
	}
}

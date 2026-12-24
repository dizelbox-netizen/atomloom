package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestWorkflowWave118Example(t *testing.T) {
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
	d := read("../examples/workflow-wave118/input.json")
	want := read("../examples/workflow-wave118/expected.json")
	for _, c := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"align", w118Align, []string{"labels", "arcs", "observed", "extra_cost", "missing_cost", "substitute_cost"}},
		{"branches", w118Branches, []string{"costs", "requirements", "choices", "required"}},
		{"comp", w118Comp, []string{"node_count", "arcs", "completed", "compensatable"}},
		{"retry", w118Retry, []string{"attempts", "backoff", "earliest", "deadline"}},
		{"idem", w118Idem, []string{"attempts"}},
		{"checkpoint", w118Checkpoint, []string{"costs", "arcs", "nonrepeatable", "checkpoints", "targets"}},
		{"join", w118Join, []string{"branches", "quorum", "events"}},
		{"bounds", w118Bounds, []string{"expression"}},
		{"acquire", w118Acquire, []string{"capacity", "requests"}},
		{"trace", w118Trace, []string{"alphabet", "dependent", "left", "right"}},
		{"distribution", w118Distribution, []string{"expression", "scale"}},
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
			b, _ := json.Marshal(want[c.name])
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
func TestWorkflowWave118Boundaries(t *testing.T) {
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		raw  string
		code al.Code
	}{
		{w118Align, `{"labels":["a","b","c"],"arcs":[{"from":0,"to":1},{"from":1,"to":0}],"observed":["b","x","c"],"extra_cost":2,"missing_cost":2,"substitute_cost":1}`, al.Invalid},
		{w118Branches, `{"costs":[2,3,5],"requirements":[{"node":0,"alternatives":[0]}],"choices":[{"members":[0,1],"minimum":1,"maximum":1}],"required":[2]}`, al.Invalid},
		{w118Comp, `{"node_count":4,"arcs":[{"from":0,"to":1},{"from":0,"to":2},{"from":2,"to":3}],"completed":[2],"compensatable":[0,1,3]}`, al.Invalid},
		{w118Retry, `{"attempts":[{"start":2,"end":1,"outcome":"fail"}],"backoff":[{"minimum":1,"maximum":3}],"earliest":0,"deadline":8}`, al.Invalid},
		{w118Idem, `{"attempts":[{"key":"K","attempt":"a","request":"r","result":"ok","effect":"e1"},{"key":"K","attempt":"a","request":"r","result":"ok","effect":"e1"}]}`, al.Invalid},
		{w118Checkpoint, `{"costs":[2,3,5],"arcs":[{"from":0,"to":2},{"from":1,"to":2}],"nonrepeatable":[0],"checkpoints":[{"id":"a","available":[]},{"id":"a","available":[]}],"targets":[2]}`, al.Invalid},
		{w118Join, `{"branches":["a","b","c"],"quorum":0,"events":[{"kind":"join","branch":null},{"kind":"complete","branch":"a"},{"kind":"fail","branch":"b"},{"kind":"complete","branch":"c"},{"kind":"join","branch":null}]}`, al.Invalid},
		{w118Bounds, `{"expression":{"kind":"repeat","minimum":2,"maximum":1,"body":{"kind":"task","work":1,"duration":1}}}`, al.Invalid},
		{w118Acquire, `{"capacity":[1,1],"requests":[[2]]}`, al.Limit},
		{w118Trace, `{"alphabet":["a","b","c"],"dependent":[{"left":"a","right":"c"}],"left":["a","b","c"],"right":["x"]}`, al.Invalid},
		{w118Distribution, `{"expression":{"kind":"sequence","children":[{"kind":"task","success":2,"work":1},{"kind":"retry","attempts":2,"body":{"kind":"task","success":1,"work":3}}]},"scale":0}`, al.Invalid},
		{w118Distribution, `{"expression":{"kind":"retry","attempts":9,"body":{"kind":"task","success":1,"work":1}},"scale":2}`, al.Limit},
	} {
		v, e := al.Decode([]byte(c.raw))
		if e != nil {
			t.Fatal(e)
		}
		if _, e = c.fn(t.Context(), v.(al.Inputs)); al.CodeOf(e) != c.code {
			t.Fatalf("%s: got %v expected %v", c.raw, e, c.code)
		}
	}
}

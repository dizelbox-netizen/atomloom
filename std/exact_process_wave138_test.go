package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestProcessWave138Example(t *testing.T) {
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
	d := read("../examples/process-wave138/input.json")
	want := read("../examples/process-wave138/expected.json")
	for _, c := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"direct", p138Direct, []string{"alphabet", "traces"}},
		{"alpha", p138Alpha, []string{"alphabet", "traces"}},
		{"replay", p138Replay, []string{"model", "transitions"}},
		{"alignment", p138Align, []string{"model", "observed", "log_cost", "model_costs", "state_limit"}},
		{"sound", p138Sound, []string{"model", "state_limit"}},
		{"escaping", p138Escape, []string{"model", "traces"}},
		{"shuffle", p138Shuffle, []string{"alphabet", "traces"}},
		{"hide", p138Hide, []string{"dfa", "traces", "costs"}},
		{"orders", p138Orders, []string{"dfa", "events"}},
		{"diamonds", p138Diamond, []string{"model", "state_limit"}},
		{"mass", p138Mass, []string{"model", "observed", "state_limit"}},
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
func TestProcessWave138Refusals(t *testing.T) {
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		raw  string
		code al.Code
	}{
		{p138Direct, `{"alphabet":false,"traces":[{"activities":[0,1,2,3],"count":2},{"activities":[0,2,1,3],"count":1},{"activities":[],"count":3}]}`, al.Invalid},
		{p138Alpha, `{"alphabet":false,"traces":[{"activities":[0,1,2,3],"count":2},{"activities":[0,2,1,3],"count":1}]}`, al.Invalid},
		{p138Replay, `{"model":false,"transitions":[0,2,1,3]}`, al.Invalid},
		{p138Align, `{"model":false,"observed":[0,1,3],"log_cost":3,"model_costs":[1,1,1,1],"state_limit":32}`, al.Invalid},
		{p138Sound, `{"model":false,"state_limit":32}`, al.Invalid},
		{p138Escape, `{"model":false,"traces":[{"activities":[0,1,2,3],"count":2},{"activities":[0,2,1,3],"count":1}]}`, al.Invalid},
		{p138Shuffle, `{"alphabet":false,"traces":[[0,1],[1,0],[0,2,1],[1,0,2],[0,1,2]]}`, al.Invalid},
		{p138Hide, `{"dfa":false,"traces":[[0,2,1],[2,0,1],[0,1,2]],"costs":[4,4,1]}`, al.Invalid},
		{p138Orders, `{"dfa":false,"events":[{"label":0,"predecessors":[]},{"label":1,"predecessors":[]},{"label":0,"predecessors":[0]}]}`, al.Invalid},
		{p138Diamond, `{"model":false,"state_limit":32}`, al.Invalid},
		{p138Mass, `{"model":false,"observed":[0,1,2,3],"state_limit":32}`, al.Invalid},
		{p138Alpha, `{"alphabet":4,"traces":[{"activities":[0,0,1,2,3],"count":2},{"activities":[0,2,1,3],"count":1}]}`, al.Invalid},
		{p138Replay, `{"model":{"capacity":[1,1,1,1,1,1],"initial":[2,0,0,0,0,0],"final":[0,0,0,0,0,1],"transitions":[{"label":0,"consume":[1,0,0,0,0,0],"produce":[0,1,1,0,0,0],"weight":1},{"label":1,"consume":[0,1,0,0,0,0],"produce":[0,0,0,1,0,0],"weight":2},{"label":2,"consume":[0,0,1,0,0,0],"produce":[0,0,0,0,1,0],"weight":1},{"label":3,"consume":[0,0,0,1,1,0],"produce":[0,0,0,0,0,1],"weight":1}]},"transitions":[0,2,1,3]}`, al.Invalid},
		{p138Escape, `{"model":{"capacity":[1,1,1,1,1,1],"initial":[1,0,0,0,0,0],"final":[0,0,0,0,0,1],"transitions":[{"label":0,"consume":[1,0,0,0,0,0],"produce":[0,1,1,0,0,0],"weight":1},{"label":1,"consume":[0,1,0,0,0,0],"produce":[0,0,0,1,0,0],"weight":2},{"label":2,"consume":[0,0,1,0,0,0],"produce":[0,0,0,0,1,0],"weight":1},{"label":3,"consume":[0,0,0,1,1,0],"produce":[0,0,0,0,0,1],"weight":1}]},"traces":[{"activities":[1],"count":2},{"activities":[0,2,1,3],"count":1}]}`, al.Invalid},
		{p138Shuffle, `{"alphabet":3,"traces":[[0,1]]}`, al.Invalid},
		{p138Orders, `{"dfa":{"transitions":[[1,0],[1,2],[2,2]],"start":0,"accepting":[false,false,true]},"events":[{"label":0,"predecessors":[2]},{"label":1,"predecessors":[]},{"label":0,"predecessors":[0]}]}`, al.Invalid},
		{p138Mass, `{"model":{"capacity":[1,1,1,1,1,1],"initial":[1,0,0,0,0,0],"final":[0,0,0,0,0,1],"transitions":[{"label":null,"consume":[1,0,0,0,0,0],"produce":[0,1,1,0,0,0],"weight":1},{"label":1,"consume":[0,1,0,0,0,0],"produce":[0,0,0,1,0,0],"weight":2},{"label":2,"consume":[0,0,1,0,0,0],"produce":[0,0,0,0,1,0],"weight":1},{"label":3,"consume":[0,0,0,1,1,0],"produce":[0,0,0,0,0,1],"weight":1}]},"observed":[0,1,2,3],"state_limit":32}`, al.Invalid},
		{p138Align, `{"model":{"capacity":[1,1,1,1,1,1],"initial":[1,0,0,0,0,0],"final":[0,0,0,0,0,1],"transitions":[{"label":0,"consume":[1,0,0,0,0,0],"produce":[0,1,1,0,0,0],"weight":1},{"label":1,"consume":[0,1,0,0,0,0],"produce":[0,0,0,1,0,0],"weight":2},{"label":2,"consume":[0,0,1,0,0,0],"produce":[0,0,0,0,1,0],"weight":1},{"label":3,"consume":[0,0,0,1,1,0],"produce":[0,0,0,0,0,1],"weight":1}]},"observed":[0,1,3],"log_cost":3,"model_costs":[1,1,1,1],"state_limit":257}`, al.Limit},
		{p138Direct, `{"alphabet":13,"traces":[{"activities":[0,1,2,3],"count":2},{"activities":[0,2,1,3],"count":1},{"activities":[],"count":3}]}`, al.Limit},
		{p138Orders, `{"dfa":{"transitions":[[1,0],[1,2],[2,2]],"start":0,"accepting":[false,false,true]},"events":[{"label":0,"predecessors":[]},{"label":0,"predecessors":[]},{"label":0,"predecessors":[]},{"label":0,"predecessors":[]},{"label":0,"predecessors":[]},{"label":0,"predecessors":[]},{"label":0,"predecessors":[]},{"label":0,"predecessors":[]},{"label":0,"predecessors":[]},{"label":0,"predecessors":[]},{"label":0,"predecessors":[]},{"label":0,"predecessors":[]},{"label":0,"predecessors":[]},{"label":0,"predecessors":[]},{"label":0,"predecessors":[]},{"label":0,"predecessors":[]},{"label":0,"predecessors":[]}]}`, al.Limit},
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

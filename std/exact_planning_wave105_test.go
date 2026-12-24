package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestPlanningWave105Example(t *testing.T) {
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
	d := read("../examples/planning-wave105/input.json")
	want := read("../examples/planning-wave105/expected.json")
	for _, c := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"support", p105Support, []string{"tasks", "capacity"}},
		{"overtime", p105Overtime, []string{"tasks", "base", "extra", "rates"}},
		{"early", p105EarlyLate, []string{"jobs", "horizon"}},
		{"open", p105Open, []string{"durations"}},
		{"blocking", p105Blocking, []string{"durations"}},
		{"regret", p105Regret, []string{"durations", "weights"}},
		{"batch", p105Batch, []string{"jobs", "capacity", "initial_setup", "setup"}},
		{"periodic", p105Periodic, []string{"tasks"}},
		{"replan", p105Replan, []string{"tasks", "capacity", "baseline", "weights", "frozen"}},
		{"conflict", p105Conflict, []string{"tasks", "capacity"}},
		{"restart", p105Restart, []string{"jobs", "slot_costs"}},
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
func TestPlanningWave105Boundaries(t *testing.T) {
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		raw  string
		code al.Code
	}{
		{p105Support, `{"tasks":[{"duration":1,"earliest":0,"latest":1,"demands":[1],"predecessors":[1]},{"duration":1,"earliest":0,"latest":1,"demands":[1],"predecessors":[0]}],"capacity":[[1,1]]}`, al.Invalid},
		{p105Overtime, `{"tasks":[{"duration":2,"earliest":0,"latest":2,"demands":[1,1],"predecessors":[]},{"duration":1,"earliest":0,"latest":3,"demands":[1,0],"predecessors":[]},{"duration":1,"earliest":1,"latest":3,"demands":[0,1],"predecessors":[0]}],"base":[[1,1,1,1],[1,0,1,1]],"extra":[[1]],"rates":[[1,1,1,1],[1,0,1,1]]}`, al.Invalid},
		{p105EarlyLate, `{"jobs":[{"duration":1,"release":0,"due":1,"early_cost":-1,"late_cost":1}],"horizon":2}`, al.Invalid},
		{p105Open, `{"durations":[[1,0]]}`, al.Invalid},
		{p105Blocking, `{"durations":[[1]]}`, al.Invalid},
		{p105Regret, `{"durations":[[1,2]],"weights":[1]}`, al.Invalid},
		{p105Batch, `{"jobs":[{"family":0,"duration":1}],"capacity":1,"initial_setup":[1],"setup":[[0,1]]}`, al.Limit},
		{p105Periodic, `{"tasks":[{"period":4,"duration":1,"phases":[0,0]}]}`, al.Invalid},
		{p105Replan, `{"tasks":[{"duration":1,"earliest":0,"latest":1,"demands":[1],"predecessors":[]}],"capacity":[[1,1]],"baseline":[0],"weights":[1],"frozen":[1]}`, al.Invalid},
		{p105Conflict, `{"tasks":[{"duration":1,"earliest":0,"latest":1,"demands":[1],"predecessors":[0]},{"duration":1,"earliest":0,"latest":1,"demands":[1],"predecessors":[]}],"capacity":[[1,1]]}`, al.Invalid},
		{p105Restart, `{"jobs":[{"work":1,"release":0,"deadline":1,"activation_cost":-1}],"slot_costs":[0]}`, al.Invalid},
		{p105Periodic, `{"tasks":[{"period":23,"duration":1,"phases":[0]},{"period":19,"duration":1,"phases":[0]}]}`, al.Limit},
		{p105EarlyLate, `{"jobs":[{"duration":1,"release":0,"due":0,"early_cost":1,"late_cost":1}],"horizon":25}`, al.Limit},
	} {
		v, e := al.Decode([]byte(c.raw))
		if e != nil {
			t.Fatal(e)
		}
		got, e := c.fn(t.Context(), v.(al.Inputs))
		if got != nil || al.CodeOf(e) != c.code {
			t.Fatal(c.raw, got, e)
		}
	}
}

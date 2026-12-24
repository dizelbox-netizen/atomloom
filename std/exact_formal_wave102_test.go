package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestFormalWave102Example(t *testing.T) {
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
	d := read("../examples/formal-wave102/input.json")
	want := read("../examples/formal-wave102/expected.json")
	for _, c := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"invariant", f102Invariant, []string{"model", "invariant"}},
		{"milestones", f102Milestones, []string{"model", "milestones", "forbidden"}},
		{"inclusion", f102Inclusion, []string{"left", "right"}},
		{"opacity", f102Opacity, []string{"model", "secret"}},
		{"simulation", f102Simulation, []string{"left", "right"}},
		{"weak", f102Weak, []string{"model"}},
		{"diamonds", f102Diamonds, []string{"model", "action_pairs"}},
		{"monitor", f102Monitor, []string{"model", "prefix"}},
		{"fault", f102Fault, []string{"model", "fault_states", "delay"}},
		{"homing", f102Homing, []string{"next", "outputs"}},
		{"nonblocking", f102Nonblocking, []string{"model"}},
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
func TestFormalWave102Boundaries(t *testing.T) {
	const model = `{"state_count":2,"alphabet_size":1,"initial":[0],"accepting":[1],"edges":[{"from":0,"symbol":0,"to":1}]}`
	const dup = `{"state_count":2,"alphabet_size":1,"initial":[0],"accepting":[1],"edges":[{"from":0,"symbol":0,"to":1},{"from":0,"symbol":0,"to":1}]}`
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		raw  string
		code al.Code
	}{
		{f102Invariant, `{"model":` + model + `,"invariant":[0,0]}`, al.Invalid},
		{f102Invariant, `{"model":` + dup + `,"invariant":[]}`, al.Invalid},
		{f102Milestones, `{"model":` + model + `,"milestones":[],"forbidden":[]}`, al.Invalid},
		{f102Inclusion, `{"left":` + model + `,"right":{"state_count":1,"alphabet_size":2,"initial":[0],"accepting":[],"edges":[]}}`, al.Invalid},
		{f102Opacity, `{"model":` + model + `,"secret":[2]}`, al.Invalid},
		{f102Simulation, `{"left":` + model + `,"right":` + dup + `}`, al.Invalid},
		{f102Weak, `{"model":{"state_count":2,"alphabet_size":1,"initial":[0],"accepting":[],"edges":[{"from":0,"symbol":-2,"to":1}]}}`, al.Invalid},
		{f102Diamonds, `{"model":` + model + `,"action_pairs":[{"first":0,"second":0}]}`, al.Invalid},
		{f102Monitor, `{"model":` + model + `,"prefix":[]}`, al.Invalid},
		{f102Fault, `{"model":` + model + `,"fault_states":[1],"delay":9}`, al.Limit},
		{f102Homing, `{"next":[[0,1],[0]],"outputs":[[1,1],[0,0]]}`, al.Invalid},
		{f102Nonblocking, `{"model":{"state_count":13,"alphabet_size":1,"initial":[0],"accepting":[],"edges":[]}}`, al.Limit},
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

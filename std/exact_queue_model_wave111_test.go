package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestQueueModelWave111Example(t *testing.T) {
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
	d := read("../examples/queue-model-wave111/input.json")
	want := read("../examples/queue-model-wave111/expected.json")
	for _, c := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"mlf", q111MLF, []string{"jobs", "quanta", "horizon"}},
		{"srpt", q111SRPT, []string{"jobs", "horizon"}},
		{"fork", q111Fork, []string{"jobs", "branches"}},
		{"poll", q111Poll, []string{"jobs", "queues", "switch_ticks", "horizon"}},
		{"bulk", q111Bulk, []string{"arrivals", "capacity", "timeout", "service", "horizon"}},
		{"hedge", q111Hedge, []string{"jobs", "horizon"}},
		{"age", q111Age, []string{"deliveries", "initial_generation", "horizon"}},
		{"buffer", q111Buffer, []string{"arrivals", "capacity", "service", "initial", "steps"}},
		{"renew", q111Renew, []string{"uptime", "downtime", "horizon"}},
		{"repair", q111Repair, []string{"components", "repairers", "initial_failed", "failure_weight", "repair_weight", "scale", "steps"}},
		{"spare", q111Spare, []string{"lifetimes", "switch_weights", "scale", "horizon"}},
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
func TestQueueModelWave111Boundaries(t *testing.T) {
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		raw  string
		code al.Code
	}{
		{q111MLF, `{"jobs":[{"arrival":0,"service":5},{"arrival":2,"service":1},{"arrival":1,"service":3}],"quanta":[1],"horizon":9}`, al.Invalid},
		{q111SRPT, `{"jobs":[{"arrival":0,"service":0}],"horizon":9}`, al.Invalid},
		{q111Fork, `{"jobs":[{"arrival":0,"services":[3,1]},{"arrival":1,"services":[1,3]}],"branches":3}`, al.Invalid},
		{q111Poll, `{"jobs":[{"arrival":0,"service":2,"queue":0},{"arrival":1,"service":1,"queue":0},{"arrival":1,"service":1,"queue":1}],"queues":2,"switch_ticks":0,"horizon":7}`, al.Invalid},
		{q111Bulk, `{"arrivals":[0,1,2,3],"capacity":0,"timeout":1,"service":3,"horizon":7}`, al.Invalid},
		{q111Hedge, `{"jobs":[{"arrival":0,"primary":0,"secondary":1,"delay":0}],"horizon":6}`, al.Invalid},
		{q111Age, `{"deliveries":[{"generation":2,"delivery":1}],"initial_generation":0,"horizon":5}`, al.Invalid},
		{q111Buffer, `{"arrivals":[0,0],"capacity":2,"service":1,"initial":1,"steps":3}`, al.Invalid},
		{q111Renew, `{"uptime":[1,1],"downtime":[0],"horizon":5}`, al.Invalid},
		{q111Repair, `{"components":2,"repairers":1,"initial_failed":1,"failure_weight":1,"repair_weight":1,"scale":0,"steps":3}`, al.Invalid},
		{q111Spare, `{"lifetimes":[[1,1],[0,1]],"switch_weights":[],"scale":2,"horizon":5}`, al.Invalid},
		{q111SRPT, `{"jobs":[],"horizon":257}`, al.Limit},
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

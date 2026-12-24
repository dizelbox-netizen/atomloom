package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestQueueingWave87Fixture(t *testing.T) {
	load := func(name string) al.Inputs {
		p, e := os.ReadFile("../examples/queueing-wave87/" + name)
		if e != nil {
			t.Fatal(e)
		}
		v, e := al.Decode(p)
		if e != nil {
			t.Fatal(e)
		}
		return v.(al.Inputs)
	}
	x, want := load("input.json"), load("expected.json")
	fns := []struct {
		k      string
		fields []string
		fn     func(context.Context, al.Inputs) (any, error)
	}{
		{"stationary", []string{"birth_rates", "death_rates"}, q87Stationary},
		{"absorb", []string{"birth_rates", "death_rates"}, q87Absorb},
		{"engset", []string{"sources", "servers", "arrival_rate", "service_rate"}, q87Engset},
		{"mg1", []string{"service", "arrival_numerator", "arrival_denominator"}, q87MG1},
		{"fcfs", []string{"jobs", "servers", "waiting_capacity"}, q87FCFS},
		{"ps", []string{"jobs"}, q87PS},
		{"envelope", []string{"cumulative"}, q87Envelope},
		{"conv", []string{"left", "right"}, q87Conv},
		{"deconv", []string{"left", "right"}, q87Deconv},
		{"drr", []string{"queues", "quanta"}, q87DRR},
	}
	result := map[string]any{}
	eq := func(k string, got any) {
		a, e := json.Marshal(got)
		if e != nil {
			t.Fatal(e)
		}
		b, e := json.Marshal(want[k])
		if e != nil || !bytes.Equal(a, b) {
			t.Fatalf("%s got=%s want=%s err=%v", k, a, b, e)
		}
	}
	for _, f := range fns {
		in := al.Inputs{}
		for _, key := range f.fields {
			in[key] = x[f.k+"_"+key]
		}
		v, e := f.fn(t.Context(), in)
		if e != nil {
			t.Fatal(f.k, e)
		}
		eq(f.k, v)
		result[f.k] = v
	}
	v, e := q87Deviation(t.Context(), al.Inputs{"arrival": result["envelope"].(map[string]any)["envelope"], "service": result["conv"].(map[string]any)["values"]})
	if e != nil {
		t.Fatal(e)
	}
	eq("deviation", v)
}
func TestQueueingWave87Boundaries(t *testing.T) {
	ints := func(a ...int64) []any { return r80IntWire(a) }
	job := func(a, w, p int64) al.Inputs { return al.Inputs{"arrival": a, "work": w, "patience": p} }
	cases := []struct {
		fn func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{q87Stationary, al.Inputs{"birth_rates": ints(0), "death_rates": ints(1)}},
		{q87Absorb, al.Inputs{"birth_rates": ints(1), "death_rates": ints(1)}},
		{q87Engset, al.Inputs{"sources": int64(3), "servers": int64(4), "arrival_rate": int64(1), "service_rate": int64(1)}},
		{q87MG1, al.Inputs{"service": []any{al.Inputs{"duration": int64(1), "weight": int64(1)}}, "arrival_numerator": int64(1), "arrival_denominator": int64(1)}},
		{q87FCFS, al.Inputs{"jobs": []any{job(0, 0, 0)}, "servers": int64(1), "waiting_capacity": int64(1)}},
		{q87PS, al.Inputs{"jobs": []any{al.Inputs{"arrival": int64(-1), "work": int64(1)}}}},
		{q87Envelope, al.Inputs{"cumulative": ints(1, 2)}},
		{q87Conv, al.Inputs{"left": ints(0, 1), "right": ints(0)}},
		{q87Deconv, al.Inputs{"left": ints(0, 2, 1), "right": ints(0, 1, 2)}},
		{q87Deviation, al.Inputs{"arrival": ints(0), "service": ints(0, 1)}},
		{q87DRR, al.Inputs{"queues": []any{ints(1000000)}, "quanta": ints(1)}},
	}
	for i, c := range cases {
		if v, e := c.fn(t.Context(), c.in); e == nil || v != nil {
			t.Fatalf("case%d did not wholly refuse: %v %v", i, v, e)
		}
	}
	v, e := q87FCFS(t.Context(), al.Inputs{"jobs": []any{job(0, 2, 0), job(0, 1, 2), job(2, 1, 2)}, "servers": int64(1), "waiting_capacity": int64(1)})
	if e != nil {
		t.Fatal(e)
	}
	rows := v.(map[string]any)["jobs"].([]any)
	if rows[1].(map[string]any)["start"] != int64(2) || rows[2].(map[string]any)["start"] != int64(3) {
		t.Fatal("inclusive deadline/start tie", v)
	}
	v, e = q87Conv(t.Context(), al.Inputs{"left": ints(0, 9223372036854775807, 9223372036854775807), "right": ints(0, 9223372036854775807, 9223372036854775807)})
	if e != nil {
		t.Fatal(e)
	}
	if v.(map[string]any)["values"].([]any)[2] != int64(9223372036854775807) {
		t.Fatal("widened min sum", v)
	}
}

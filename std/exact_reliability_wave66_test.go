package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"os"
	"testing"
)

func TestReliabilityWave66ExactExample(t *testing.T) {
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
	d := read("../examples/reliability-wave66/input.json")
	want := read("../examples/reliability-wave66/expected.json")
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"truncated", r66Truncated, []string{"observations"}}, {"mcf", r66MCF, []string{"subjects"}}, {"multistate", r66AJ, []string{"histories", "state_count"}}, {"actuarial", r66Life, []string{"initial", "intervals"}}, {"trend", r66Laplace, []string{"ticks", "horizon"}}, {"renewal", r66Renewal, []string{"lifetimes", "horizon"}}, {"replacement", r66Replace, []string{"lifetimes", "ages", "preventive_cost", "failure_cost"}}, {"network", r66Network, []string{"node_count", "source", "target", "edges", "common_causes", "scale"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := al.Inputs{}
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
				t.Fatal("cancel", v, e)
			}
		})
	}
}
func TestReliabilityWave66Boundaries(t *testing.T) {
	ints := func(x ...int64) []any {
		a := []any{}
		for _, v := range x {
			a = append(a, v)
		}
		return a
	}
	life := func(t, w int64) al.Inputs { return al.Inputs{"duration": t, "weight": w} }
	reject := func(f func(context.Context, al.Inputs) (any, error), in al.Inputs, code al.Code) {
		t.Helper()
		if v, e := f(t.Context(), in); v != nil || !al.Is(e, code) {
			t.Fatal(v, e)
		}
	}
	check := func(f func(context.Context, al.Inputs) (any, error), in al.Inputs, w any) {
		t.Helper()
		v, e := f(t.Context(), in)
		a, _ := json.Marshal(v)
		b, _ := json.Marshal(w)
		if e != nil || !bytes.Equal(a, b) {
			t.Fatal(e, string(a), string(b))
		}
	}
	reject(r66Truncated, al.Inputs{"observations": []any{al.Inputs{"entry": int64(1), "exit": int64(1), "event": true}}}, al.Invalid)
	check(r66MCF, al.Inputs{"subjects": []any{al.Inputs{"end": int64(0), "events": ints(0, 0)}}}, []any{al.Inputs{"tick": int64(0), "at_risk": int64(1), "events": int64(2), "censored": int64(1), "mean_cumulative": "2"}})
	reject(r66AJ, al.Inputs{"state_count": int64(2), "histories": []any{al.Inputs{"start_state": int64(0), "end": int64(1), "transitions": []any{al.Inputs{"tick": int64(1), "to": int64(0)}}}}}, al.Invalid)
	reject(r66Life, al.Inputs{"initial": int64(2), "intervals": []any{al.Inputs{"end": int64(1), "events": int64(1), "censored": int64(2)}}}, al.Invalid)
	check(r66Laplace, al.Inputs{"horizon": int64(math.MaxInt64), "ticks": ints(0, math.MaxInt64)}, al.Inputs{"sign": int64(0), "statistic_squared": "0", "mean_tick": "9223372036854775807/2"})
	check(r66Renewal, al.Inputs{"horizon": int64(0), "lifetimes": []any{life(math.MaxInt64, math.MaxInt64)}}, al.Inputs{"pmf": []any{al.Inputs{"count": int64(0), "probability": "1"}}, "expected_count": "0"})
	reject(r66Renewal, al.Inputs{"horizon": int64(1), "lifetimes": []any{life(0, 1)}}, al.Invalid)
	in := al.Inputs{"lifetimes": []any{life(2, 1)}, "ages": ints(5, 2), "preventive_cost": int64(0), "failure_cost": int64(0)}
	got, e := r66Replace(t.Context(), in)
	if e != nil || got.(al.Inputs)["best_age"] != int64(2) {
		t.Fatal(got, e)
	}
	check(r66Network, al.Inputs{"node_count": int64(2), "source": int64(0), "target": int64(1), "scale": int64(1), "edges": []any{}, "common_causes": []any{}}, al.Inputs{"reliability": "0", "enumerated_states": int64(1)})
	reject(r66Network, al.Inputs{"node_count": int64(2), "source": int64(0), "target": int64(1), "scale": int64(1), "edges": []any{al.Inputs{"from": int64(0), "to": int64(1), "up_weight": int64(1)}}, "common_causes": []any{al.Inputs{"failure_weight": int64(1), "edges": ints(1)}}}, al.Invalid)
}

package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestObservabilityWave108Example(t *testing.T) {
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
	d := read("../examples/observability-wave108/input.json")
	want := read("../examples/observability-wave108/expected.json")
	for _, c := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"clocks", o108Clocks, []string{"clocks", "messages"}},
		{"events", o108Events, []string{"events", "constraints", "queries"}},
		{"critical", o108Critical, []string{"durations", "arcs", "reductions"}},
		{"children", o108Children, []string{"spans", "rules"}},
		{"exclusive", o108Exclusive, []string{"start", "end", "children"}},
		{"wrap", o108Wrap, []string{"modulus", "pairs"}},
		{"reset", o108Reset, []string{"samples", "resets", "max_rate"}},
		{"latency", o108Latency, []string{"pairs", "threshold"}},
		{"jaccard", o108Jaccard, []string{"windows"}},
		{"onset", o108Onset, []string{"incidents"}},
		{"outage", o108Outage, []string{"status", "max_transitions"}},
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
func TestObservabilityWave108Boundaries(t *testing.T) {
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		raw  string
		code al.Code
	}{
		{o108Clocks, `{"clocks":[{"id":"a","lower":0,"upper":1}],"messages":[{"from":"a","to":"b","send":0,"receive":0,"min_delay":0,"max_delay":1}]}`, al.Invalid},
		{o108Events, `{"events":[{"id":"a","lower":0,"upper":1}],"constraints":[],"queries":[{"from":"a","to":"b"}]}`, al.Invalid},
		{o108Critical, `{"durations":[1,1],"arcs":[{"from":0,"to":1},{"from":1,"to":0}],"reductions":[0,0]}`, al.Invalid},
		{o108Children, `{"spans":[{"id":"a","parent":"b","operation":"x"},{"id":"b","parent":"a","operation":"x"}],"rules":[]}`, al.Invalid},
		{o108Exclusive, `{"start":0,"end":4,"children":[{"start_lower":3,"start_upper":4,"end_lower":0,"end_upper":2}]}`, al.Invalid},
		{o108Wrap, `{"modulus":5,"pairs":[{"start":0,"end":1,"before":5,"after":0,"max_increment":1}]}`, al.Invalid},
		{o108Reset, `{"samples":[{"tick":0,"value":3},{"tick":2,"value":2}],"resets":[],"max_rate":2}`, al.Conflict},
		{o108Latency, `{"pairs":[{"id":"x","before_lower":2,"before_upper":1,"after_lower":0,"after_upper":1}],"threshold":0}`, al.Invalid},
		{o108Jaccard, `{"windows":[{"left":2,"right":0}]}`, al.Invalid},
		{o108Onset, `{"incidents":[{"id":"x","left_lower":0,"left_upper":1,"right_lower":2,"right_upper":1}]}`, al.Invalid},
		{o108Outage, `{"status":[0,1],"max_transitions":2}`, al.Limit},
		{o108Critical, `{"durations":[1000000000001],"arcs":[],"reductions":[0]}`, al.Limit},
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
func TestObservabilityWave108SignedExtrema(t *testing.T) {
	for _, c := range []struct {
		fn        func(context.Context, al.Inputs) (any, error)
		raw, want string
	}{
		{o108Events, `{"events":[{"id":"a","lower":-9223372036854775808,"upper":-9223372036854775808},{"id":"b","lower":9223372036854775807,"upper":9223372036854775807}],"constraints":[],"queries":[{"from":"a","to":"b"}]}`, `{"bounds":[{"id":"a","lower":"-9223372036854775808","upper":"-9223372036854775808"},{"id":"b","lower":"9223372036854775807","upper":"9223372036854775807"}],"feasible":true,"lags":[{"from":"a","lower":"18446744073709551615","to":"b","upper":"18446744073709551615"}]}`},
		{o108Exclusive, `{"start":-9223372036854775808,"end":9223372036854775807,"children":[]}`, `{"covered_lower":"0","covered_upper":"0","exclusive_lower":"18446744073709551615","exclusive_upper":"18446744073709551615","parent_ticks":"18446744073709551615"}`},
	} {
		v, e := al.Decode([]byte(c.raw))
		if e != nil {
			t.Fatal(e)
		}
		got, e := c.fn(t.Context(), v.(al.Inputs))
		if e != nil {
			t.Fatal(e)
		}
		b, e := json.Marshal(got)
		if e != nil || string(b) != c.want {
			t.Fatal(string(b), e)
		}
	}
}

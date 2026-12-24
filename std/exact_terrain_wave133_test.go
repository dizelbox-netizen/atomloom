package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestTerrainWave133Example(t *testing.T) {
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
	d := read("../examples/terrain-wave133/input.json")
	want := read("../examples/terrain-wave133/expected.json")
	for _, c := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"d8", t133D8, []string{"grid"}},
		{"accumulate", t133Accumulate, []string{"nodes", "source_mass"}},
		{"orders", t133Orders, []string{"receivers"}},
		{"segments", t133Segments, []string{"receivers"}},
		{"contour", t133Contour, []string{"vertices", "faces", "level"}},
		{"stage", t133Stage, []string{"vertices", "faces", "levels"}},
		{"arrival", t133Arrival, []string{"nodes", "events", "horizon"}},
		{"runoff", t133Runoff, []string{"rainfall", "retention", "initial_abstraction"}},
		{"horizon", t133Horizon, []string{"profile", "observer_height"}},
		{"routes", t133Routes, []string{"grid", "source", "target"}},
		{"interval", t133Interval, []string{"grid"}},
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
func TestTerrainWave133Refusals(t *testing.T) {
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		raw  string
		code al.Code
	}{
		{t133D8, `{"grid":false}`, al.Invalid},
		{t133Accumulate, `{"nodes":false,"source_mass":[6,1,0,2,1]}`, al.Invalid},
		{t133Orders, `{"receivers":false}`, al.Invalid},
		{t133Segments, `{"receivers":false}`, al.Invalid},
		{t133Contour, `{"vertices":false,"faces":[[0,1,2],[1,3,2]],"level":2}`, al.Invalid},
		{t133Stage, `{"vertices":false,"faces":[[0,1,2],[1,3,2]],"levels":[-1,0,1,2,3,4,5]}`, al.Invalid},
		{t133Arrival, `{"nodes":false,"events":[{"node":0,"time":0,"amount":6},{"node":2,"time":1,"amount":3}],"horizon":10}`, al.Invalid},
		{t133Runoff, `{"rainfall":false,"retention":5,"initial_abstraction":3}`, al.Invalid},
		{t133Horizon, `{"profile":false,"observer_height":1}`, al.Invalid},
		{t133Routes, `{"grid":false,"source":0,"target":2}`, al.Invalid},
		{t133Interval, `{"grid":false}`, al.Invalid},
		{t133Accumulate, `{"nodes":[{"edges":[{"to":1,"weight":1},{"to":2,"weight":2}]},{"edges":[{"to":3,"weight":1}]},{"edges":[{"to":3,"weight":1},{"to":4,"weight":1}]},{"edges":[{"to":0,"weight":1}]},{"edges":[]}],"source_mass":[6,1,0,2,1]}`, al.Invalid},
		{t133Orders, `{"receivers":[1,0]}`, al.Invalid},
		{t133Contour, `{"vertices":[[0,0,0],[4,0,4],[0,4,2],[4,4,4]],"faces":[[0,0,1]],"level":2}`, al.Invalid},
		{t133Horizon, `{"profile":[{"distance":0,"elevation":2},{"distance":1,"elevation":4},{"distance":1,"elevation":6},{"distance":3,"elevation":9},{"distance":4,"elevation":7}],"observer_height":1}`, al.Invalid},
		{t133Routes, `{"grid":[[null,6,2],[0,0,2]],"source":0,"target":2}`, al.Invalid},
		{t133Interval, `{"grid":[[[2,1],[0,1]],[[1,2],null]]}`, al.Invalid},
		{t133Arrival, `{"nodes":[{"edges":[{"to":1,"weight":1,"travel":1},{"to":2,"weight":2,"travel":2}]},{"edges":[{"to":3,"weight":1,"travel":1}]},{"edges":[{"to":3,"weight":1,"travel":1},{"to":4,"weight":1,"travel":2}]},{"edges":[]},{"edges":[]}],"events":[{"node":0,"time":0,"amount":6},{"node":2,"time":1,"amount":3}],"horizon":0}`, al.Limit},
		{t133Runoff, `{"rainfall":[0,2,1,2,4,0],"retention":1000001,"initial_abstraction":3}`, al.Limit},
		{t133Interval, `{"grid":[[[0,5],[0,1]],[[1,2],null]]}`, al.Limit},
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

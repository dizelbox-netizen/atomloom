package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestSynthesisWave107Example(t *testing.T) {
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
	d := read("../examples/synthesis-wave107/input.json")
	want := read("../examples/synthesis-wave107/expected.json")
	for _, c := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"unify", s107Unify, []string{"left", "right"}},
		{"anti", s107Anti, []string{"left", "right"}},
		{"closure", s107Closure, []string{"signatures", "sources"}},
		{"tree", s107Tree, []string{"signatures", "sources", "target", "max_nodes"}},
		{"shared", s107Shared, []string{"signatures", "sources", "targets"}},
		{"sources", s107Sources, []string{"signatures", "sources", "targets", "candidates"}},
		{"count", s107Count, []string{"signatures", "sources", "target", "max_nodes"}},
		{"mutation", s107Mutation, []string{"signatures", "plan", "step"}},
		{"cut", s107Cut, []string{"signatures", "plan", "selected"}},
		{"share", s107Share, []string{"signatures", "plan"}},
		{"portfolio", s107Portfolio, []string{"candidates", "count", "minimum_distance"}},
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
func TestSynthesisWave107Boundaries(t *testing.T) {
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		raw  string
		code al.Code
	}{
		{s107Unify, `{"left":{"var":"X","bad":true},"right":{"type":"A","args":[]}}`, al.Invalid},
		{s107Anti, `{"left":{"var":"X"},"right":{"type":"A","args":[]}}`, al.Invalid},
		{s107Closure, `{"signatures":[{"id":"a","inputs":[],"output":"A","cost":1},{"id":"a","inputs":[],"output":"B","cost":1}],"sources":[]}`, al.Invalid},
		{s107Tree, `{"signatures":[{"id":"a","inputs":["Raw"],"output":"A","cost":3},{"id":"b","inputs":["Raw"],"output":"B","cost":4},{"id":"combine","inputs":["A","A"],"output":"C","cost":1},{"id":"alt","inputs":["A","B"],"output":"C","cost":0},{"id":"fromC","inputs":["C"],"output":"D","cost":2},{"id":"const","inputs":[],"output":"Z","cost":5},{"id":"cycle","inputs":["E"],"output":"E","cost":0}],"sources":["Raw"],"target":"C","max_nodes":17}`, al.Limit},
		{s107Shared, `{"signatures":[{"id":"a","inputs":["Raw"],"output":"A","cost":3},{"id":"b","inputs":["Raw"],"output":"B","cost":4},{"id":"combine","inputs":["A","A"],"output":"C","cost":1},{"id":"alt","inputs":["A","B"],"output":"C","cost":0},{"id":"fromC","inputs":["C"],"output":"D","cost":2},{"id":"const","inputs":[],"output":"Z","cost":5},{"id":"cycle","inputs":["E"],"output":"E","cost":0}],"sources":["Raw"],"targets":[]}`, al.Invalid},
		{s107Sources, `{"signatures":[{"id":"a","inputs":["Raw"],"output":"A","cost":3},{"id":"b","inputs":["Raw"],"output":"B","cost":4},{"id":"combine","inputs":["A","A"],"output":"C","cost":1},{"id":"alt","inputs":["A","B"],"output":"C","cost":0},{"id":"fromC","inputs":["C"],"output":"D","cost":2},{"id":"const","inputs":[],"output":"Z","cost":5},{"id":"cycle","inputs":["E"],"output":"E","cost":0}],"sources":["Raw"],"targets":["C"],"candidates":[{"type":"Raw","cost":1}]}`, al.Invalid},
		{s107Count, `{"signatures":[{"id":"a","inputs":["Raw"],"output":"A","cost":3},{"id":"b","inputs":["Raw"],"output":"B","cost":4},{"id":"combine","inputs":["A","A"],"output":"C","cost":1},{"id":"alt","inputs":["A","B"],"output":"C","cost":0},{"id":"fromC","inputs":["C"],"output":"D","cost":2},{"id":"const","inputs":[],"output":"Z","cost":5},{"id":"cycle","inputs":["E"],"output":"E","cost":0}],"sources":["Raw"],"target":"C","max_nodes":21}`, al.Limit},
		{s107Mutation, `{"signatures":[{"id":"a","inputs":["Raw"],"output":"A","cost":3},{"id":"b","inputs":["Raw"],"output":"B","cost":4},{"id":"combine","inputs":["A","A"],"output":"C","cost":1},{"id":"alt","inputs":["A","B"],"output":"C","cost":0},{"id":"fromC","inputs":["C"],"output":"D","cost":2},{"id":"const","inputs":[],"output":"Z","cost":5},{"id":"cycle","inputs":["E"],"output":"E","cost":0}],"plan":{"inputs":["Raw","Raw"],"steps":[{"operation":"a","args":[0]},{"operation":"a","args":[0]},{"operation":"b","args":[1]},{"operation":"combine","args":[2,3]},{"operation":"fromC","args":[5]}],"outputs":[2,3,6]},"step":9}`, al.Limit},
		{s107Cut, `{"signatures":[{"id":"a","inputs":["Raw"],"output":"A","cost":3},{"id":"b","inputs":["Raw"],"output":"B","cost":4},{"id":"combine","inputs":["A","A"],"output":"C","cost":1},{"id":"alt","inputs":["A","B"],"output":"C","cost":0},{"id":"fromC","inputs":["C"],"output":"D","cost":2},{"id":"const","inputs":[],"output":"Z","cost":5},{"id":"cycle","inputs":["E"],"output":"E","cost":0}],"plan":{"inputs":["Raw","Raw"],"steps":[{"operation":"a","args":[0]},{"operation":"a","args":[0]},{"operation":"b","args":[1]},{"operation":"combine","args":[2,3]},{"operation":"fromC","args":[5]}],"outputs":[2,3,6]},"selected":[0,0]}`, al.Invalid},
		{s107Share, `{"signatures":[{"id":"a","inputs":["Raw"],"output":"A","cost":3},{"id":"b","inputs":["Raw"],"output":"B","cost":4},{"id":"combine","inputs":["A","A"],"output":"C","cost":1},{"id":"alt","inputs":["A","B"],"output":"C","cost":0},{"id":"fromC","inputs":["C"],"output":"D","cost":2},{"id":"const","inputs":[],"output":"Z","cost":5},{"id":"cycle","inputs":["E"],"output":"E","cost":0}],"plan":{"inputs":["Raw","Raw"],"steps":[{"operation":"a","args":[2]}],"outputs":[2,3,6]}}`, al.Invalid},
		{s107Portfolio, `{"candidates":[{"id":"a","operations":["x"],"scores":[1]},{"id":"a","operations":["y"],"scores":[2]}],"count":1,"minimum_distance":0}`, al.Invalid},
		{s107Mutation, `{"signatures":[{"id":"a","inputs":["I"],"output":"X","cost":1},{"id":"b","inputs":["I","I","I"],"output":"X","cost":1}],"plan":{"inputs":["I","I","I","I","I","I","I"],"steps":[{"operation":"a","args":[0]}],"outputs":[7]},"step":0}`, al.Limit},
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

package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestIdentityWave125Example(t *testing.T) {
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
	d := read("../examples/identity-wave125/input.json")
	want := read("../examples/identity-wave125/expected.json")
	for _, c := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"matching", i125Matching, []string{"left_count", "right_count", "edges"}},
		{"partition", i125Partition, []string{"sources", "pairs", "cannot_link"}},
		{"repair", i125Repair, []string{"node_count", "evidence"}},
		{"track", i125Track, []string{"nodes", "links"}},
		{"blocking", i125Blocking, []string{"truth", "passes", "left_count", "right_count"}},
		{"transitions", i125Transitions, []string{"states"}},
		{"duration", i125Duration, []string{"ticks", "states", "end", "budget"}},
		{"price", i125Price, []string{"before", "after", "before_tick", "after_tick"}},
		{"rand", i125Rand, []string{"predicted", "known"}},
		{"coverage", i125Coverage, []string{"candidates", "requirements", "budget"}},
		{"capture", i125Capture, []string{"first", "second", "overlap", "maximum_population", "alpha_numerator", "alpha_denominator"}},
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
func TestIdentityWave125Refusals(t *testing.T) {
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		raw  string
		code al.Code
	}{
		{i125Matching, `{"left_count":false,"right_count":2,"edges":[{"left":0,"right":0,"weight":4},{"left":0,"right":1,"weight":4},{"left":1,"right":0,"weight":4},{"left":1,"right":1,"weight":4},{"left":2,"right":1,"weight":0}]}`, al.Invalid},
		{i125Partition, `{"sources":false,"pairs":[{"left":0,"right":1,"weight":4},{"left":1,"right":2,"weight":3},{"left":0,"right":2,"weight":-2},{"left":1,"right":3,"weight":4}],"cannot_link":[{"left":2,"right":3}]}`, al.Invalid},
		{i125Repair, `{"node_count":false,"evidence":[{"left":0,"right":1,"same":true,"cost":3},{"left":1,"right":2,"same":true,"cost":2},{"left":0,"right":2,"same":false,"cost":4}]}`, al.Invalid},
		{i125Track, `{"nodes":false,"links":[{"left":0,"right":1,"weight":1},{"left":0,"right":2,"weight":1},{"left":1,"right":3,"weight":2},{"left":2,"right":3,"weight":1}]}`, al.Invalid},
		{i125Blocking, `{"left_count":false,"right_count":3,"truth":[{"left":0,"right":0},{"left":1,"right":2}],"passes":[[{"left":0,"right":0},{"left":0,"right":1}],[{"left":0,"right":0},{"left":1,"right":2}]]}`, al.Invalid},
		{i125Transitions, `{"states":false}`, al.Invalid},
		{i125Duration, `{"ticks":false,"states":[0,null,1,null],"end":10,"budget":2}`, al.Invalid},
		{i125Price, `{"before_tick":false,"after_tick":2,"before":[{"id":"a","tick":1,"currency":"RUB","unit":"m","price":10,"quantity":2},{"id":"b","tick":1,"currency":"RUB","unit":"unit","price":5,"quantity":4},{"id":"c","tick":1,"currency":"RUB","unit":"m","price":7,"quantity":1},{"id":"d","tick":1,"currency":"USD","unit":"m","price":3,"quantity":1}],"after":[{"id":"a","tick":2,"currency":"RUB","unit":"m","price":12,"quantity":3},{"id":"b","tick":2,"currency":"RUB","unit":"unit","price":7,"quantity":2},{"id":"d","tick":2,"currency":"USD","unit":"kg","price":4,"quantity":1},{"id":"e","tick":2,"currency":"RUB","unit":"m","price":9,"quantity":1}]}`, al.Invalid},
		{i125Rand, `{"predicted":false,"known":["x",null,"y",null]}`, al.Invalid},
		{i125Coverage, `{"candidates":false,"requirements":[{"field":"x","weight":5,"min_families":2},{"field":"y","weight":2,"min_families":1}],"budget":4}`, al.Invalid},
		{i125Capture, `{"first":false,"second":6,"overlap":3,"maximum_population":30,"alpha_numerator":1,"alpha_denominator":10}`, al.Invalid},
		{i125Matching, `{"left_count":9,"right_count":1,"edges":[]}`, al.Limit},
		{i125Track, `{"nodes":[{"tick":1,"start_cost":1,"end_cost":1},{"tick":1,"start_cost":1,"end_cost":1}],"links":[{"left":0,"right":1,"weight":1}]}`, al.Invalid},
		{i125Duration, `{"ticks":[1,1],"states":[0,1],"end":2,"budget":1}`, al.Invalid},
		{i125Price, `{"before":[],"after":[],"before_tick":2,"after_tick":1}`, al.Invalid},
		{i125Capture, `{"first":5,"second":5,"overlap":2,"maximum_population":7,"alpha_numerator":1,"alpha_denominator":10}`, al.Invalid},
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

package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestExperimentWave134Example(t *testing.T) {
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
	d := read("../examples/experiment-wave134/input.json")
	want := read("../examples/experiment-wave134/expected.json")
	for _, c := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"crossover", x134Crossover, []string{"treatments", "sequences"}},
		{"allocation", x134Allocate, []string{"treatments", "candidates", "subjects", "period_target", "carryover_target"}},
		{"split", x134Split, []string{"observations"}},
		{"blocks", x134Block, []string{"treatments", "blocks", "contrasts"}},
		{"rerandom", x134Rerandom, []string{"covariates", "assignments", "threshold"}},
		{"maxt", x134MaxT, []string{"statistics", "observed"}},
		{"closed", x134Closed, []string{"hypotheses", "intersections"}},
		{"recycle", x134Recycle, []string{"masses", "alpha", "transitions"}},
		{"urn", x134Urn, []string{"initial", "success_probabilities", "steps"}},
		{"multi", x134Multi, []string{"probabilities", "stages"}},
		{"augment", x134Augment, []string{"existing", "candidates", "contrasts"}},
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
func TestExperimentWave134Refusals(t *testing.T) {
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		raw  string
		code al.Code
	}{
		{x134Crossover, `{"treatments":false,"sequences":[{"sequence":[0,1],"count":2},{"sequence":[1,0],"count":2}]}`, al.Invalid},
		{x134Allocate, `{"treatments":false,"candidates":[{"sequence":[0,1],"maximum":4,"cost":2},{"sequence":[1,0],"maximum":4,"cost":1},{"sequence":[0,1],"maximum":4,"cost":2}],"subjects":4,"period_target":[[2,2],[2,2]],"carryover_target":[[0,2],[2,0]]}`, al.Invalid},
		{x134Split, `{"observations":false}`, al.Invalid},
		{x134Block, `{"treatments":false,"blocks":[[0,1],[1,2],[0,2]],"contrasts":[[1,-1,0,0],[1,0,0,-1],[0,0,0,0]]}`, al.Invalid},
		{x134Rerandom, `{"covariates":false,"assignments":[[0,0,1,1],[0,1,0,1],[0,1,1,0],[1,0,0,1],[1,0,1,0],[1,1,0,0]],"threshold":{"numerator":1,"denominator":1}}`, al.Invalid},
		{x134MaxT, `{"statistics":false,"observed":0}`, al.Invalid},
		{x134Closed, `{"hypotheses":false,"intersections":[{"mask":1,"mass":{"numerator":3,"denominator":7}},{"mask":2,"mass":{"numerator":6,"denominator":7}},{"mask":3,"mass":{"numerator":2,"denominator":7}},{"mask":4,"mass":{"numerator":5,"denominator":7}},{"mask":5,"mass":{"numerator":1,"denominator":7}},{"mask":6,"mass":{"numerator":4,"denominator":7}},{"mask":7,"mass":{"numerator":0,"denominator":7}}]}`, al.Invalid},
		{x134Recycle, `{"masses":false,"alpha":[{"numerator":1,"denominator":10},{"numerator":1,"denominator":20},{"numerator":0,"denominator":1}],"transitions":[[{"numerator":0,"denominator":1},{"numerator":1,"denominator":2},{"numerator":1,"denominator":2}],[{"numerator":1,"denominator":2},{"numerator":0,"denominator":1},{"numerator":1,"denominator":2}],[{"numerator":1,"denominator":1},{"numerator":0,"denominator":1},{"numerator":0,"denominator":1}]]}`, al.Invalid},
		{x134Urn, `{"initial":false,"success_probabilities":[{"numerator":1,"denominator":3},{"numerator":2,"denominator":3}],"steps":3}`, al.Invalid},
		{x134Multi, `{"probabilities":false,"stages":[{"draws":[1,1],"thresholds":[1,0]},{"draws":[2,1],"thresholds":[2,1]}]}`, al.Invalid},
		{x134Augment, `{"existing":false,"candidates":[{"row":[0,1,0],"cost":2},{"row":[0,0,1],"cost":2},{"row":[0,1,-1],"cost":3}],"contrasts":[[0,1,-1]]}`, al.Invalid},
		{x134Rerandom, `{"covariates":[[0],[1],[4],[5]],"assignments":[[0,0,1,1],[0,0,1,1],[0,1,1,0],[1,0,0,1],[1,0,1,0],[1,1,0,0]],"threshold":{"numerator":1,"denominator":1}}`, al.Invalid},
		{x134Rerandom, `{"covariates":[[1],[1],[1],[1]],"assignments":[[0,0,1,1],[0,1,0,1],[0,1,1,0],[1,0,0,1],[1,0,1,0],[1,1,0,0]],"threshold":{"numerator":1,"denominator":1}}`, al.Invalid},
		{x134Closed, `{"hypotheses":3,"intersections":[{"mask":1,"mass":{"numerator":3,"denominator":7}},{"mask":1,"mass":{"numerator":3,"denominator":7}},{"mask":3,"mass":{"numerator":2,"denominator":7}},{"mask":4,"mass":{"numerator":5,"denominator":7}},{"mask":5,"mass":{"numerator":1,"denominator":7}},{"mask":6,"mass":{"numerator":4,"denominator":7}},{"mask":7,"mass":{"numerator":0,"denominator":7}}]}`, al.Invalid},
		{x134Recycle, `{"masses":[{"numerator":1,"denominator":20},{"numerator":1,"denominator":10},{"numerator":1,"denominator":5}],"alpha":[{"numerator":1,"denominator":10},{"numerator":1,"denominator":20},{"numerator":0,"denominator":1}],"transitions":[[{"numerator":1,"denominator":1},{"numerator":1,"denominator":2},{"numerator":1,"denominator":2}],[{"numerator":1,"denominator":2},{"numerator":0,"denominator":1},{"numerator":1,"denominator":2}],[{"numerator":1,"denominator":1},{"numerator":0,"denominator":1},{"numerator":0,"denominator":1}]]}`, al.Invalid},
		{x134Urn, `{"initial":[1,2],"success_probabilities":[{"numerator":2,"denominator":1},{"numerator":2,"denominator":3}],"steps":3}`, al.Invalid},
		{x134Crossover, `{"treatments":9,"sequences":[{"sequence":[0,1],"count":2},{"sequence":[1,0],"count":2}]}`, al.Limit},
		{x134Urn, `{"initial":[1,2],"success_probabilities":[{"numerator":1,"denominator":3},{"numerator":2,"denominator":3}],"steps":17}`, al.Limit},
		{x134Augment, `{"existing":[[1,0,0]],"candidates":[{"row":[0,1,0],"cost":2},{"row":[0,0,1],"cost":2},{"row":[0,1,-1],"cost":3},{"row":[0,1,0],"cost":2},{"row":[0,0,1],"cost":2},{"row":[0,1,-1],"cost":3},{"row":[0,1,0],"cost":2},{"row":[0,0,1],"cost":2},{"row":[0,1,-1],"cost":3},{"row":[0,1,0],"cost":2},{"row":[0,0,1],"cost":2},{"row":[0,1,-1],"cost":3},{"row":[0,1,0],"cost":2},{"row":[0,0,1],"cost":2},{"row":[0,1,-1],"cost":3}],"contrasts":[[0,1,-1]]}`, al.Limit},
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

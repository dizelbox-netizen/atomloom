package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestCorpusWave109Example(t *testing.T) {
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
	d := read("../examples/corpus-wave109/input.json")
	want := read("../examples/corpus-wave109/expected.json")
	for _, c := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"slop", c109Slop, []string{"documents", "query", "max_slop"}},
		{"align", c109Align, []string{"documents", "units", "max_span"}},
		{"boolean", c109Boolean, []string{"documents", "query"}},
		{"bm25f", c109BM25F, []string{"documents", "fields", "weights", "k1_num", "k1_den"}},
		{"dirichlet", c109Dirichlet, []string{"documents", "query", "mu"}},
		{"mmr", c109MMR, []string{"documents", "relevance", "lambda_num", "lambda_den", "count"}},
		{"cluster", c109Cluster, []string{"documents", "shingle_size", "threshold_num", "threshold_den"}},
		{"lcs", c109LCS, []string{"left", "right"}},
		{"anchors", c109Anchors, []string{"documents", "max_length"}},
		{"citations", c109Citations, []string{"documents", "citations"}},
		{"evidence", c109Evidence, []string{"claims", "evidence"}},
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
func TestCorpusWave109Boundaries(t *testing.T) {
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		raw  string
		code al.Code
	}{
		{c109Slop, `{"documents":[{"id":"A","tokens":["alpha","x","beta","beta","gamma"]},{"id":"B","tokens":["alpha","beta","gamma"]},{"id":"C","tokens":["beta","gamma","delta"]},{"id":"D","tokens":[]}],"query":[],"max_slop":1}`, al.Invalid},
		{c109Align, `{"documents":[{"id":"A","tokens":["alpha","x","beta","beta","gamma"]},{"id":"B","tokens":["alpha","beta","gamma"]},{"id":"C","tokens":["beta","gamma","delta"]},{"id":"D","tokens":[]}],"units":[{"alternatives":["a","a"],"required":true,"weight":1}],"max_span":3}`, al.Invalid},
		{c109Boolean, `{"documents":[{"id":"a","present":["x"],"absent":["x"]}],"query":{"term":"x"}}`, al.Invalid},
		{c109BM25F, `{"documents":[{"id":"A","fields":{"title":["alpha"],"body":["alpha","beta","beta"]}},{"id":"B","fields":{"title":["beta"],"body":["alpha"]}},{"id":"C","fields":{"title":[],"body":[]}}],"fields":[{"field":"title","weight_num":2,"weight_den":1,"b_num":1,"b_den":2},{"field":"body","weight_num":1,"weight_den":1,"b_num":1,"b_den":2}],"weights":[{"term":"alpha","numerator":1,"denominator":1},{"term":"beta","numerator":2,"denominator":1}],"k1_num":0,"k1_den":1}`, al.Invalid},
		{c109Dirichlet, `{"documents":[{"id":"a","tokens":[]}],"query":["a"],"mu":1}`, al.Invalid},
		{c109MMR, `{"documents":[{"id":"A","tokens":["alpha","x","beta","beta","gamma"]},{"id":"B","tokens":["alpha","beta","gamma"]},{"id":"C","tokens":["beta","gamma","delta"]},{"id":"D","tokens":[]}],"relevance":[{"id":"A","numerator":9,"denominator":10},{"id":"B","numerator":8,"denominator":10},{"id":"C","numerator":7,"denominator":10},{"id":"D","numerator":1,"denominator":10}],"lambda_num":2,"lambda_den":1,"count":3}`, al.Invalid},
		{c109Cluster, `{"documents":[{"id":"A","tokens":["alpha","x","beta","beta","gamma"]},{"id":"B","tokens":["alpha","beta","gamma"]},{"id":"C","tokens":["beta","gamma","delta"]},{"id":"D","tokens":[]}],"shingle_size":0,"threshold_num":1,"threshold_den":2}`, al.Invalid},
		{c109LCS, `{"left":["a","a","a","a","a","a","a","a","a","a","a","a","a","a","a","a","a","a","a","a","a","a","a","a","a","a","a","a","a","a","a","a","a"],"right":["a"]}`, al.Limit},
		{c109Anchors, `{"documents":[{"id":"A","tokens":["alpha","x","beta","beta","gamma"]},{"id":"B","tokens":["alpha","beta","gamma"]},{"id":"C","tokens":["beta","gamma","delta"]},{"id":"D","tokens":[]}],"max_length":17}`, al.Limit},
		{c109Citations, `{"documents":[{"id":"A","tokens":["alpha","x","beta","beta","gamma"]},{"id":"B","tokens":["alpha","beta","gamma"]},{"id":"C","tokens":["beta","gamma","delta"]},{"id":"D","tokens":[]}],"citations":[{"id":"a","document":"A","start":2,"end":1,"tokens":["a"]}]}`, al.Invalid},
		{c109Evidence, `{"claims":[{"id":"x","requirements":["a"]}],"evidence":[{"claim":"x","requirement":"b","document":"d","family":"f","status":"support"}]}`, al.Invalid},
		{c109Evidence, `{"claims":[{"id":"x","requirements":["a"]}],"evidence":[{"claim":"x","requirement":"a","document":"d","family":"f1","status":"support"},{"claim":"x","requirement":"a","document":"d","family":"f2","status":"support"}]}`, al.Conflict},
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

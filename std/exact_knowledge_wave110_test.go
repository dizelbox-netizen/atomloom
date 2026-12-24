package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestKnowledgeWave110Example(t *testing.T) {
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
	d := read("../examples/knowledge-wave110/input.json")
	want := read("../examples/knowledge-wave110/expected.json")
	for _, c := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"schema", k110Schema, []string{"entities", "triples", "schema"}},
		{"path", k110Path, []string{"triples", "starts", "path"}},
		{"closure", k110Closure, []string{"triples", "rules"}},
		{"equal", k110Equal, []string{"triples", "equal", "different"}},
		{"types", k110Types, []string{"types", "subclasses", "disjoint"}},
		{"temporal", k110Temporal, []string{"facts", "exclusive_predicates"}},
		{"supports", k110Supports, []string{"triples", "rules", "target"}},
		{"core", k110Core, []string{"triples", "rules", "forbidden"}},
		{"repair", k110Repair, []string{"triples", "rules", "forbidden"}},
		{"join", k110Join, []string{"triples", "patterns"}},
		{"homo", k110Homomorphism, []string{"source", "target"}},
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
func TestKnowledgeWave110Boundaries(t *testing.T) {
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		raw  string
		code al.Code
	}{
		{k110Schema, `{"entities":[{"id":"a","types":["A"]},{"id":"a","types":["B"]}],"triples":[],"schema":[{"predicate":"p","domain":"A","range":"B","min_out":1,"max_out":1}]}`, al.Invalid},
		{k110Path, `{"triples":[{"subject":"a","predicate":"p","object":"b"},{"subject":"b","predicate":"p","object":"c"},{"subject":"a","predicate":"p","object":"c"},{"subject":"c","predicate":"q","object":"d"}],"starts":["a"],"path":[]}`, al.Invalid},
		{k110Closure, `{"triples":[{"subject":"a","predicate":"p","object":"b"},{"subject":"b","predicate":"p","object":"c"},{"subject":"a","predicate":"p","object":"c"},{"subject":"c","predicate":"q","object":"d"}],"rules":[{"id":"x","kind":"inverse","left":"p","right":"q","output":"r"}]}`, al.Invalid},
		{k110Equal, `{"triples":[{"subject":"a","predicate":"p","object":"b"},{"subject":"b","predicate":"p","object":"c"},{"subject":"a","predicate":"p","object":"c"},{"subject":"c","predicate":"q","object":"d"}],"equal":[{"left":"a","right":"b"},{"left":"b","right":"a"}],"different":[]}`, al.Invalid},
		{k110Types, `{"types":[],"subclasses":[],"disjoint":[{"left":"A","right":"A"}]}`, al.Invalid},
		{k110Temporal, `{"facts":[{"subject":"a","predicate":"p","object":"b","start":2,"end":1,"source":"s"}],"exclusive_predicates":["p"]}`, al.Invalid},
		{k110Supports, `{"triples":[{"subject":"a","predicate":"p","object":"b"},{"subject":"b","predicate":"p","object":"c"},{"subject":"a","predicate":"p","object":"c"},{"subject":"c","predicate":"q","object":"d"},{"subject":"a","predicate":"p","object":"b"},{"subject":"b","predicate":"p","object":"c"},{"subject":"a","predicate":"p","object":"c"},{"subject":"c","predicate":"q","object":"d"}],"rules":[{"id":"trans","kind":"compose","left":"p","right":"p","output":"p"},{"id":"inv","kind":"inverse","left":"p","right":"","output":"back"},{"id":"link","kind":"compose","left":"p","right":"q","output":"r"}],"target":{"subject":"a","predicate":"r","object":"d"}}`, al.Invalid},
		{k110Core, `{"triples":[{"subject":"a","predicate":"p","object":"b"},{"subject":"b","predicate":"p","object":"c"},{"subject":"a","predicate":"p","object":"c"},{"subject":"c","predicate":"q","object":"d"}],"rules":[{"id":"trans","kind":"compose","left":"p","right":"p","output":"p"},{"id":"inv","kind":"inverse","left":"p","right":"","output":"back"},{"id":"link","kind":"compose","left":"p","right":"q","output":"r"}],"forbidden":[]}`, al.Invalid},
		{k110Repair, `{"triples":[{"subject":"0","predicate":"p","object":"a"},{"subject":"1","predicate":"p","object":"a"},{"subject":"2","predicate":"p","object":"a"},{"subject":"3","predicate":"p","object":"a"},{"subject":"4","predicate":"p","object":"a"},{"subject":"5","predicate":"p","object":"a"},{"subject":"6","predicate":"p","object":"a"},{"subject":"7","predicate":"p","object":"a"},{"subject":"8","predicate":"p","object":"a"},{"subject":"9","predicate":"p","object":"a"},{"subject":"10","predicate":"p","object":"a"},{"subject":"11","predicate":"p","object":"a"},{"subject":"12","predicate":"p","object":"a"}],"rules":[{"id":"trans","kind":"compose","left":"p","right":"p","output":"p"},{"id":"inv","kind":"inverse","left":"p","right":"","output":"back"},{"id":"link","kind":"compose","left":"p","right":"q","output":"r"}],"forbidden":[{"subject":"a","predicate":"p","object":"b"}]}`, al.Limit},
		{k110Join, `{"triples":[{"subject":"a","predicate":"p","object":"b"},{"subject":"b","predicate":"p","object":"c"},{"subject":"a","predicate":"p","object":"c"},{"subject":"c","predicate":"q","object":"d"}],"patterns":[{"subject":{"var":"x","const":"a"},"predicate":"p","object":{"var":"y"}}]}`, al.Invalid},
		{k110Homomorphism, `{"source":[],"target":[{"subject":{"const":"a"},"predicate":"p","object":{"var":"u"}},{"subject":{"var":"u"},"predicate":"q","object":{"const":"d"}},{"subject":{"var":"z"},"predicate":"p","object":{"var":"z"}}]}`, al.Invalid},
		{k110Closure, `{"triples":[{"subject":"0","predicate":"p","object":"1"},{"subject":"1","predicate":"p","object":"2"},{"subject":"2","predicate":"p","object":"3"},{"subject":"3","predicate":"p","object":"4"},{"subject":"4","predicate":"p","object":"5"},{"subject":"5","predicate":"p","object":"6"},{"subject":"6","predicate":"p","object":"7"},{"subject":"7","predicate":"p","object":"8"},{"subject":"8","predicate":"p","object":"9"},{"subject":"9","predicate":"p","object":"10"},{"subject":"10","predicate":"p","object":"11"},{"subject":"11","predicate":"p","object":"12"},{"subject":"12","predicate":"p","object":"13"},{"subject":"13","predicate":"p","object":"14"},{"subject":"14","predicate":"p","object":"15"},{"subject":"15","predicate":"p","object":"16"},{"subject":"16","predicate":"p","object":"0"}],"rules":[{"id":"t","kind":"compose","left":"p","right":"p","output":"p"}]}`, al.Limit},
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

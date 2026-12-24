package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestRelationalWave124Example(t *testing.T) {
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
	d := read("../examples/relational-wave124/input.json")
	want := read("../examples/relational-wave124/expected.json")
	for _, c := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"gyo", d124GYO, []string{"edges"}},
		{"semi", d124Semijoin, []string{"relations", "parents"}},
		{"cover", d124Cover, []string{"edges", "costs"}},
		{"hist", d124Hist, []string{"left", "right"}},
		{"merge", d124Merge, []string{"left", "right", "memory_rows"}},
		{"hash", d124Hash, []string{"partitions", "memory_rows"}},
		{"index", d124Index, []string{"index_fields", "predicates", "projected"}},
		{"portfolio", d124Portfolio, []string{"sizes", "baseline", "costs", "budget"}},
		{"predicate", d124Predicate, []string{"rows", "predicate"}},
		{"anti", d124Anti, []string{"left", "right"}},
		{"provenance", d124Provenance, []string{"relations", "projected"}},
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
func TestRelationalWave124Refusals(t *testing.T) {
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		raw  string
		code al.Code
	}{
		{d124GYO, `{"edges":false}`, al.Invalid},
		{d124Semijoin, `{"relations":false,"parents":[-1,0,1]}`, al.Invalid},
		{d124Cover, `{"edges":false,"costs":[1,1,1]}`, al.Invalid},
		{d124Hist, `{"left":false,"right":[{"key":1,"count":5},{"key":3,"count":2},{"key":null,"count":1}]}`, al.Invalid},
		{d124Merge, `{"left":false,"right":[{"key":1,"count":5},{"key":3,"count":2},{"key":null,"count":1}],"memory_rows":2}`, al.Invalid},
		{d124Hash, `{"partitions":false,"memory_rows":3}`, al.Invalid},
		{d124Index, `{"index_fields":false,"predicates":[{"field":"c","op":"eq"},{"field":"a","op":"eq"},{"field":"b","op":"range"}],"projected":["c"]}`, al.Invalid},
		{d124Portfolio, `{"sizes":false,"baseline":[10,9],"costs":[[2,5,0],[7,2,4]],"budget":5}`, al.Invalid},
		{d124Predicate, `{"rows":false,"predicate":{"op":"and","args":[{"op":"ge","left":{"field":"a"},"right":{"value":2}},{"op":"not","arg":{"op":"eq","left":{"field":"b"},"right":{"value":1}}}]}}`, al.Invalid},
		{d124Anti, `{"left":false,"right":[null,1,3]}`, al.Invalid},
		{d124Provenance, `{"relations":false,"projected":["a"]}`, al.Invalid},
		{d124Semijoin, `{"relations":[{"fields":["a"],"rows":[[1]]},{"fields":["b"],"rows":[[1]]},{"fields":["a"],"rows":[[1]]}],"parents":[-1,0,1]}`, al.Invalid},
		{d124Cover, `{"edges":[["a"],["a"],["a"],["a"],["a"],["a"]],"costs":[1,1,1,1,1,1]}`, al.Limit},
		{d124Hist, `{"left":[{"key":null,"count":1},{"key":null,"count":1}],"right":[]}`, al.Invalid},
		{d124Predicate, `{"rows":[{"a":null}],"predicate":{"op":"eq","left":{"field":"a"},"right":{"field":"b"}}}`, al.Invalid},
		{d124Provenance, `{"relations":[{"fields":["x"],"rows":[{"values":[0],"token":"a"}]}],"projected":["y"]}`, al.Invalid},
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

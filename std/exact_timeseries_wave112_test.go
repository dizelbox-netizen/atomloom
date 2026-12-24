package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestTimeseriesWave112Example(t *testing.T) {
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
	d := read("../examples/timeseries-wave112/input.json")
	want := read("../examples/timeseries-wave112/expected.json")
	for _, c := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"quad", t112Quadratic, []string{"samples", "centers", "radius"}},
		{"season", t112Season, []string{"samples", "period", "split"}},
		{"holt", t112Holt, []string{"samples", "initial_level", "initial_trend", "alpha", "beta", "scale"}},
		{"ar", t112AR, []string{"samples", "split", "intercept", "coefficients", "scale"}},
		{"nested", t112Nested, []string{"target", "predictor", "order", "split"}},
		{"hinge", t112Hinge, []string{"samples", "breakpoints", "split"}},
		{"analog", t112Analog, []string{"samples", "pattern", "split", "neighbors"}},
		{"tv", t112TV, []string{"samples", "levels", "penalty"}},
		{"held", t112Held, []string{"left", "right"}},
		{"clip", t112Clip, []string{"samples", "initial", "clip", "gain", "scale"}},
		{"bridge", t112Bridge, []string{"samples", "increment"}},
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
func TestTimeseriesWave112Boundaries(t *testing.T) {
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		raw  string
		code al.Code
	}{
		{t112Quadratic, `{"samples":[1,4,null,16,25],"centers":[5],"radius":2}`, al.Invalid},
		{t112Season, `{"samples":[1,10,3,null,5,20,null,30],"period":2,"split":0}`, al.Invalid},
		{t112Holt, `{"samples":[3,null,7,1],"initial_level":0,"initial_trend":1,"alpha":1,"beta":1,"scale":0}`, al.Invalid},
		{t112AR, `{"samples":[2,null,null],"split":2,"intercept":0,"coefficients":[2],"scale":1}`, al.Invalid},
		{t112Nested, `{"target":[1,1,1,1,1,1,1,1,1],"predictor":[1,0,2,1,3,0,2,1,2],"order":1,"split":6}`, al.Invalid},
		{t112Hinge, `{"samples":[0,1,2,5,8,null,14,17],"breakpoints":[2,2],"split":5}`, al.Invalid},
		{t112Analog, `{"samples":[1,2,4,1,2,8,null,99,100],"pattern":[null],"split":7,"neighbors":2}`, al.Invalid},
		{t112TV, `{"samples":[0,null,3,3],"levels":[0,0],"penalty":1}`, al.Invalid},
		{t112Held, `{"left":[{"start":0,"end":3,"value":1},{"start":2,"end":4,"value":2}],"right":[{"start":1,"end":2,"value":2},{"start":2,"end":5,"value":4}]}`, al.Invalid},
		{t112Clip, `{"samples":[8,null,-7,2],"initial":0,"clip":-1,"gain":1,"scale":2}`, al.Invalid},
		{t112Bridge, `{"samples":[0,null,7],"increment":2}`, al.Conflict},
		{t112Quadratic, `{"samples":[1],"centers":[0],"radius":33}`, al.Limit},
	} {
		v, e := al.Decode([]byte(c.raw))
		if e != nil {
			t.Fatal(e)
		}
		if _, e = c.fn(t.Context(), v.(al.Inputs)); al.CodeOf(e) != c.code {
			t.Fatalf("%s: got %v expected %v", c.raw, e, c.code)
		}
	}
}

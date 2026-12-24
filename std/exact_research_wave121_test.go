package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestResearchWave121Example(t *testing.T) {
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
	d := read("../examples/research-wave121/input.json")
	want := read("../examples/research-wave121/expected.json")
	for _, c := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"ohlc", r121OHLC, []string{"rows", "start", "end", "step", "width"}},
		{"drawdown", r121Drawdown, []string{"bars"}},
		{"uniqueness", r121Uniqueness, []string{"intervals"}},
		{"folds", r121Folds, []string{"rows", "groups", "test_groups", "embargo"}},
		{"block", r121Block, []string{"samples", "width", "blocks"}},
		{"hac", r121HAC, []string{"samples", "lag"}},
		{"sign", r121Sign, []string{"blocks"}},
		{"lr", r121LR, []string{"outcomes", "null_probability", "alternative_probability", "scale"}},
		{"mix", r121Mix, []string{"rows"}},
		{"threshold", r121Threshold, []string{"rows", "scale"}},
		{"rps", r121RPS, []string{"rows", "classes", "scale"}},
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
func TestResearchWave121Refusals(t *testing.T) {
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		raw  string
		code al.Code
	}{
		{r121OHLC, `{"rows":false,"start":0,"end":4,"step":1,"width":2}`, al.Invalid},
		{r121Drawdown, `{"bars":false}`, al.Invalid},
		{r121Uniqueness, `{"intervals":false}`, al.Invalid},
		{r121Folds, `{"rows":false,"groups":3,"test_groups":1,"embargo":1}`, al.Invalid},
		{r121Block, `{"samples":false,"width":2,"blocks":2}`, al.Invalid},
		{r121HAC, `{"samples":false,"lag":2}`, al.Invalid},
		{r121Sign, `{"blocks":false}`, al.Invalid},
		{r121LR, `{"outcomes":false,"null_probability":2,"alternative_probability":3,"scale":4}`, al.Invalid},
		{r121Mix, `{"rows":false}`, al.Invalid},
		{r121Threshold, `{"rows":false,"scale":4}`, al.Invalid},
		{r121RPS, `{"rows":false,"classes":3,"scale":4}`, al.Invalid},
		{r121OHLC, `{"rows":[],"start":0,"end":5,"step":1,"width":2}`, al.Invalid},
		{r121Block, `{"samples":[0,1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19],"width":1,"blocks":16}`, al.Limit},
		{r121RPS, `{"rows":[{"actual":0,"probabilities":[1,1]}],"classes":2,"scale":3}`, al.Invalid},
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

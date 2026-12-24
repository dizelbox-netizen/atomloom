package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestMeasurementWave128Example(t *testing.T) {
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
	d := read("../examples/measurement-wave128/input.json")
	want := read("../examples/measurement-wave128/expected.json")
	for _, c := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"wilks", v128Wilks, []string{"samples", "lower_rank", "upper_rank", "content_numerator", "content_denominator"}},
		{"envelope", v128Lipschitz, []string{"knots", "queries", "slope_numerator", "slope_denominator"}},
		{"corner", v128Corner, []string{"series"}},
		{"noise", v128Noise, []string{"instruments", "pairs"}},
		{"box", v128Box, []string{"groups"}},
		{"delete", v128Delete, []string{"matrix", "response", "queries", "delete_count"}},
		{"affine", v128Affine, []string{"observations", "slope_bounds", "intercept_bounds"}},
		{"latent", v128Latent, []string{"counts", "prevalence_numerator", "prevalence_denominator"}},
		{"simulation", v128Sim, []string{"rows"}},
		{"cdf", v128CDF, []string{"strata"}},
		{"weights", v128Weight, []string{"rows"}},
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
func TestMeasurementWave128Refusals(t *testing.T) {
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		raw  string
		code al.Code
	}{
		{v128Wilks, `{"samples":false,"lower_rank":1,"upper_rank":5,"content_numerator":2,"content_denominator":3}`, al.Invalid},
		{v128Lipschitz, `{"knots":false,"queries":[0,1,2,3],"slope_numerator":1,"slope_denominator":1}`, al.Invalid},
		{v128Corner, `{"series":false}`, al.Invalid},
		{v128Noise, `{"instruments":false,"pairs":[{"left":0,"right":1,"variance":2},{"left":0,"right":2,"variance":3},{"left":1,"right":2,"variance":8}]}`, al.Invalid},
		{v128Box, `{"groups":false}`, al.Invalid},
		{v128Delete, `{"matrix":false,"response":[0,3,3,6,7],"queries":[[1,2],[1,5]],"delete_count":2}`, al.Invalid},
		{v128Affine, `{"observations":false,"slope_bounds":[0,4],"intercept_bounds":[-1,3]}`, al.Invalid},
		{v128Latent, `{"counts":false,"prevalence_numerator":1,"prevalence_denominator":3}`, al.Invalid},
		{v128Sim, `{"rows":false}`, al.Invalid},
		{v128CDF, `{"strata":false}`, al.Invalid},
		{v128Weight, `{"rows":false}`, al.Invalid},
		{v128Wilks, `{"samples":[1,1],"lower_rank":1,"upper_rank":2,"content_numerator":2,"content_denominator":3}`, al.Invalid},
		{v128Lipschitz, `{"knots":[{"x":0,"lower":2,"upper":1},{"x":2,"lower":2,"upper":3}],"queries":[0,1,2,3],"slope_numerator":1,"slope_denominator":1}`, al.Invalid},
		{v128Box, `{"groups":[[[0,0],[1,1],[2,2]],[[0,0],[3,0],[0,3],[2,2]]]}`, al.Invalid},
		{v128Delete, `{"matrix":[[1,1],[1,1],[1,1],[1,1],[1,1]],"response":[0,3,3,6,7],"queries":[[1,2],[1,5]],"delete_count":2}`, al.Invalid},
		{v128Affine, `{"observations":[{"reference":0,"lower":0,"upper":2},{"reference":2,"lower":3,"upper":5}],"slope_bounds":[3,1],"intercept_bounds":[-1,3]}`, al.Invalid},
		{v128Latent, `{"counts":[0,0,0,0,0,0,0,0],"prevalence_numerator":1,"prevalence_denominator":3}`, al.Invalid},
		{v128Sim, `{"rows":[{"left":1,"right":3,"weight":0},{"left":3,"right":2,"weight":1},{"left":5,"right":7,"weight":3}]}`, al.Invalid},
		{v128Wilks, `{"samples":[0,1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20,21,22,23,24,25,26,27,28,29,30,31,32,33,34,35,36,37,38,39,40,41,42,43,44,45,46,47,48,49,50,51,52,53,54,55,56,57,58,59,60,61,62,63,64,65,66,67,68,69,70,71,72,73,74,75,76,77,78,79,80,81,82,83,84,85,86,87,88,89,90,91,92,93,94,95,96,97,98,99,100,101,102,103,104,105,106,107,108,109,110,111,112,113,114,115,116,117,118,119,120,121,122,123,124,125,126,127,128],"lower_rank":1,"upper_rank":5,"content_numerator":2,"content_denominator":3}`, al.Limit},
		{v128Noise, `{"instruments":9,"pairs":[{"left":0,"right":1,"variance":2},{"left":0,"right":2,"variance":3},{"left":1,"right":2,"variance":8}]}`, al.Limit},
		{v128Sim, `{"rows":[{"left":1,"right":3,"weight":1000001},{"left":3,"right":2,"weight":1},{"left":5,"right":7,"weight":3}]}`, al.Limit},
		{v128Weight, `{"rows":[{"value":0,"lower_weight":0,"upper_weight":1000001},{"value":3,"lower_weight":1,"upper_weight":2},{"value":5,"lower_weight":0,"upper_weight":1}]}`, al.Limit},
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

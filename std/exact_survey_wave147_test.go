package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestSurveyWave147Example(t *testing.T) {
	read := func(path string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		v, e := al.Decode(b)
		if e != nil {
			t.Fatal(e)
		}
		return v.(al.Inputs)
	}
	in := read("../examples/survey-wave147/input.json")
	want := read("../examples/survey-wave147/expected.json")
	for _, v := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"pps", w147PPS, []string{"weights", "count"}}, {"pivotal", w147Pivotal, []string{"denominator", "inclusion_numerators"}}, {"quota", w147Quota, []string{"unit_count", "count", "quotas"}}, {"union", w147DualFrame, []string{"unit_count", "frame_a", "frame_b", "count_a", "count_b"}}, {"ratio", w147Ratio, []string{"unit_count", "mask_weights", "auxiliary", "values"}}, {"worst", w147Worst, []string{"unit_count", "mask_weights", "bounds"}}, {"exchange", w147Exchange, []string{"unit_count", "mask_weights", "groups"}}, {"response", w147Response, []string{"unit_count", "mask_weights", "denominator", "response_numerators"}},
	} {
		t.Run(v.name, func(t *testing.T) {
			args := al.Inputs{}
			for _, k := range v.keys {
				args[k] = in[v.name+"_"+k]
			}
			got, e := v.fn(context.Background(), args)
			if e != nil {
				t.Fatal(e)
			}
			a, e := json.Marshal(got)
			if e != nil {
				t.Fatal(e)
			}
			b, e := json.Marshal(want[v.name])
			if e != nil {
				t.Fatal(e)
			}
			if !bytes.Equal(a, b) {
				t.Fatalf("got %s want %s", a, b)
			}
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			if _, e = v.fn(ctx, args); e == nil {
				t.Fatal("canceled run accepted")
			}
		})
	}
}
func TestSurveyWave147Registration(t *testing.T) {
	r := new(al.Registry)
	if e := registerSurveyWave147(r); e != nil {
		t.Fatal(e)
	}
}

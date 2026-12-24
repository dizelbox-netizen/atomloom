package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestExperimentWave103Fixture(t *testing.T) {
	load := func(name string) al.Inputs {
		b, e := os.ReadFile("../examples/experiment-wave103/" + name)
		if e != nil {
			t.Fatal(e)
		}
		v, e := al.Decode(b)
		if e != nil {
			t.Fatal(e)
		}
		return v.(al.Inputs)
	}
	in, want, doc := load("input.json"), load("expected.json"), load("formula.json")
	reg := new(al.Registry)
	if e := registerExperimentWave103(reg); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: reg.Snapshot()}
	steps := map[string]any{}
	for _, v := range doc["steps"].([]any) {
		s := v.(al.Inputs)
		id := s["id"].(string)
		x := al.Inputs{}
		if id == "fractional_runs" {
			steps[id] = steps["fractional"].(al.Inputs)["runs"]
			continue
		}
		for k, r := range s["with"].(al.Inputs) {
			ref := r.(al.Inputs)["ref"].(string)
			if len(ref) >= 7 && ref[:7] == "inputs." {
				x[k] = in[ref[7:]]
			} else {
				x[k] = steps[ref[6:]]
			}
		}
		got, e := c.Invoke(t.Context(), s["use"].(string), x, al.Limits{})
		if e != nil {
			t.Fatal(id, e)
		}
		a, e := json.Marshal(got)
		if e != nil {
			t.Fatal(e)
		}
		b, e := json.Marshal(want[id])
		if e != nil || !bytes.Equal(a, b) {
			t.Fatalf("%s got %s want %s", id, a, b)
		}
		steps[id] = got
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, e = c.Invoke(ctx, s["use"].(string), x, al.Limits{}); !al.Is(e, al.Canceled) {
			t.Fatal(id, "cancel", e)
		}
	}
}
func TestExperimentWave103Boundaries(t *testing.T) {
	ctx := t.Context()
	row := func(a ...int64) []any {
		v := []any{}
		for _, x := range a {
			v = append(v, x)
		}
		return v
	}
	gen := func(m, s int64) al.Inputs { return al.Inputs{"mask": m, "sign": s} }
	if _, e := x103Fractional(ctx, al.Inputs{"factors": int64(3), "generators": []any{gen(1, 1), gen(2, 1), gen(3, -1)}}); !al.Is(e, al.Invalid) {
		t.Fatal(e)
	}
	x, e := x103Fractional(ctx, al.Inputs{"factors": int64(10), "generators": []any{}})
	if e != nil || len(x.(al.Inputs)["runs"].([]any)) != 1024 {
		t.Fatal(e)
	}
	pairs := []any{al.Inputs{"left_mask": int64(0), "right_mask": int64(1)}, al.Inputs{"left_mask": int64(0), "right_mask": int64(2)}, al.Inputs{"left_mask": int64(0), "right_mask": int64(3)}}
	x, e = x103Fold(ctx, al.Inputs{"runs": []any{row(1, 1)}, "effect_pairs": pairs})
	if e != nil || x.(al.Inputs)["feasible"] != false {
		t.Fatal(x, e)
	}
	x, e = x103PRESS(ctx, al.Inputs{"matrix": []any{row(1, 0), row(1, 1), row(1, 2)}, "response": row(1, 2, 3), "groups": row(0, 0, 1)})
	if e != nil || x.(al.Inputs)["all_defined"] != false || x.(al.Inputs)["press"] != nil {
		t.Fatal(x, e)
	}
	if _, e = x103GLS(ctx, al.Inputs{"matrix": []any{row(1), row(1)}, "response": row(0, 1), "covariance": []any{row(1, 2), row(2, 1)}}); !al.Is(e, al.Invalid) {
		t.Fatal(e)
	}
	f := al.Inputs{"numerator_estimate": int64(0), "denominator_estimate": int64(1), "variance_numerator": int64(0), "variance_denominator": int64(0), "covariance": int64(0), "multiplier": al.Inputs{"numerator": int64(1), "denominator": int64(1)}}
	x, e = x103Fieller(ctx, f)
	if e != nil || x.(al.Inputs)["set"] != "singleton" {
		t.Fatal(x, e)
	}
	f["variance_denominator"] = int64(1)
	x, e = x103Fieller(ctx, f)
	if e != nil || x.(al.Inputs)["set"] != "all" {
		t.Fatal(x, e)
	}
	x, e = x103Satter(ctx, al.Inputs{"components": []any{al.Inputs{"variance": int64(0), "df": int64(1)}}})
	if e != nil || x.(al.Inputs)["effective_df"] != nil {
		t.Fatal(x, e)
	}
}

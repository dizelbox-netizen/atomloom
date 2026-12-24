package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestPrivacyWave101Fixture(t *testing.T) {
	load := func(name string) al.Inputs {
		b, e := os.ReadFile("../examples/privacy-wave101/" + name)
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
	if e := registerPrivacyWave101(reg); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: reg.Snapshot()}
	steps := map[string]any{}
	for _, v := range doc["steps"].([]any) {
		s := v.(al.Inputs)
		id := s["id"].(string)
		x := al.Inputs{}
		if id == "general_plan" {
			steps[id] = steps["general"].(al.Inputs)["plan"]
			continue
		}
		if id == "general_sizes" {
			steps[id] = steps["general_plan"].(al.Inputs)["class_sizes"]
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
func TestPrivacyWave101Boundaries(t *testing.T) {
	ctx := t.Context()
	row := func(a ...int64) []any {
		out := []any{}
		for _, v := range a {
			out = append(out, v)
		}
		return out
	}
	edge := []any{al.Inputs{"left": int64(0), "right": int64(1)}}
	v, e := p101Sensitivity(ctx, al.Inputs{"outputs": []any{row(-1 << 63), row(1<<63 - 1)}, "adjacency": edge})
	if e != nil || v.(al.Inputs)["l1"] != "18446744073709551615" {
		t.Fatal(v, e)
	}
	w := []any{row(1, 0), row(0, 1)}
	v, e = p101Pure(ctx, al.Inputs{"weights": w, "adjacency": edge})
	if e != nil || v.(al.Inputs)["unbounded"] != true || v.(al.Inputs)["maximum_ratio"] != nil {
		t.Fatal(v, e)
	}
	v, e = p101Delta(ctx, al.Inputs{"weights": w, "adjacency": edge, "multiplier": al.Inputs{"numerator": int64(9), "denominator": int64(1)}})
	if e != nil || v.(al.Inputs)["delta"] != "1" {
		t.Fatal(v, e)
	}
	v, e = p101Pure(ctx, al.Inputs{"weights": w, "adjacency": []any{}})
	if e != nil || v.(al.Inputs)["maximum_ratio"] != "1" || v.(al.Inputs)["witness"] != nil {
		t.Fatal(v, e)
	}
	if _, e = p101Edges([]any{edge[0], al.Inputs{"left": int64(1), "right": int64(0)}}, 2); !al.Is(e, al.Invalid) {
		t.Fatal(e)
	}
	if _, e = p101Channel([]any{row(0, 0)}, 16); !al.Is(e, al.Invalid) {
		t.Fatal(e)
	}
	if _, e = p101Hist(make([]any, 129)); !al.Is(e, al.Limit) {
		t.Fatal(e)
	}
	// Maximum 3x8 product alphabet; deterministic disjoint support yields delta 1.
	c := []any{row(1, 0, 0, 0, 0, 0, 0, 0), row(0, 1, 0, 0, 0, 0, 0, 0)}
	v, e = p101Product(ctx, al.Inputs{"channels": []any{c, c, c}, "adjacency": edge, "multiplier": al.Inputs{"numerator": int64(2), "denominator": int64(1)}})
	if e != nil || v.(al.Inputs)["delta"] != "1" {
		t.Fatal(v, e)
	}
}

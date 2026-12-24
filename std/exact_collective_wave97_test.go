package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestCollectiveWave97Fixture(t *testing.T) {
	load := func(name string) al.Inputs {
		b, e := os.ReadFile("../examples/collective-wave97/" + name)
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
	if e := registerCollectiveWave97(reg); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: reg.Snapshot()}
	steps := map[string]any{}
	for _, v := range doc["steps"].([]any) {
		s := v.(al.Inputs)
		id := s["id"].(string)
		x := al.Inputs{}
		if id == "match_assignment" {
			steps[id] = steps["match"].(al.Inputs)["assignment"]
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
func TestCollectiveWave97Boundaries(t *testing.T) {
	ctx := t.Context()
	row := func(a ...int64) []any {
		v := []any{}
		for _, x := range a {
			v = append(v, x)
		}
		return v
	}
	zero := al.Inputs{"valuations": []any{row(0, 0), row(0, 0)}}
	v, e := v97Nash(ctx, zero)
	if e != nil || v.(al.Inputs)["positive_product"] != "1" || v.(al.Inputs)["owners"].([]any)[0] != int64(0) {
		t.Fatal(v, e)
	}
	v, e = v97Delete(ctx, al.Inputs{"candidate_count": int64(2), "candidate": int64(0), "ballots": []any{al.Inputs{"ranking": row(1, 0), "weight": int64(1)}}})
	if e != nil || v.(al.Inputs)["feasible"] != false {
		t.Fatal(v, e)
	}
	w := al.Inputs{"weights": row(1<<63-1, 1<<63-1, 1), "seats": int64(7)}
	for _, f := range []func(context.Context, al.Inputs) (any, error){v97Hamilton, v97Divisor} {
		v, e = f(ctx, w)
		if e != nil {
			t.Fatal(e)
		}
		a := v.(al.Inputs)["allocation"].([]any)
		if a[0] != int64(4) || a[1] != int64(3) || a[2] != int64(0) {
			t.Fatal(a)
		}
	}
	if _, e = v97Nash(ctx, al.Inputs{"valuations": []any{row(0, 0, 0, 0, 0, 0, 0, 0, 0)}}); !al.Is(e, al.Limit) {
		t.Fatal(e)
	}
	if _, e = v97Pairs(ctx, al.Inputs{"preferences": []any{row(1)}}); !al.Is(e, al.Invalid) {
		t.Fatal(e)
	}
	if _, e = v97Order(row(0, 0), 2, true); !al.Is(e, al.Invalid) {
		t.Fatal(e)
	}
	if _, e = v97Grade(ctx, al.Inputs{"grades": []any{row(1), row(1, 2)}}); !al.Is(e, al.Invalid) {
		t.Fatal(e)
	}
	if _, e = v97Envy(ctx, al.Inputs{"valuations": []any{row(1)}, "owners": []any{true}}); !al.Is(e, al.Invalid) {
		t.Fatal(e)
	}
	market := al.Inputs{"applicant_preferences": []any{row(0), row(0)}, "recipient_preferences": []any{row(1, 0)}, "capacities": row(1), "assignment": row(0, 0)}
	if _, e = v97Audit(ctx, market); !al.Is(e, al.Invalid) {
		t.Fatal(e)
	}
	market["assignment"] = row(0, -1)
	v, e = v97Audit(ctx, market)
	if e != nil || v.(al.Inputs)["stable"] != false {
		t.Fatal(v, e)
	}
}

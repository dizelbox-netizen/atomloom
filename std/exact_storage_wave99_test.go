package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestStorageWave99Fixture(t *testing.T) {
	load := func(name string) al.Inputs {
		b, e := os.ReadFile("../examples/storage-wave99/" + name)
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
	if e := registerStorageWave99(reg); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: reg.Snapshot()}
	steps := map[string]any{}
	for _, v := range doc["steps"].([]any) {
		s := v.(al.Inputs)
		id := s["id"].(string)
		x := al.Inputs{}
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
func TestStorageWave99Boundaries(t *testing.T) {
	ctx := t.Context()
	keys := []any{}
	for i := int64(0); i < 1024; i++ {
		keys = append(keys, i)
	}
	tr, e := s99Tree(ctx, al.Inputs{"keys": keys, "leaf_capacity": int64(2), "fanout": int64(2)})
	if e != nil {
		t.Fatal(e)
	}
	v, e := s99Seek(ctx, al.Inputs{"tree": tr, "lower": int64(0), "upper": int64(1023)})
	if e != nil || len(v.(al.Inputs)["keys"].([]any)) != 1024 {
		t.Fatal(e)
	}
	tr.(al.Inputs)["root"] = int64(0)
	if _, e = s99Seek(ctx, al.Inputs{"tree": tr, "lower": int64(0), "upper": int64(1)}); !al.Is(e, al.Invalid) {
		t.Fatal(e)
	}
	row := func(seq int64, t bool, val any) al.Inputs {
		return al.Inputs{"key": int64(1), "sequence": seq, "tombstone": t, "value": val}
	}
	runs := []any{[]any{row(3, true, nil), row(2, false, "x"), row(1, true, nil)}}
	v, e = s99Compact(ctx, al.Inputs{"runs": runs, "snapshots": []any{}})
	if e != nil || len(v.(al.Inputs)["retained"].([]any)) != 2 {
		t.Fatal(v, e)
	}
	if _, e = s99Visible(ctx, al.Inputs{"runs": []any{[]any{row(3, true, nil)}, []any{row(3, true, nil)}}, "cutoff": int64(3)}); !al.Is(e, al.Invalid) {
		t.Fatal(e)
	}
	bloom, e := s99BloomBuild(ctx, al.Inputs{"keys": []any{int64(-1 << 63), int64(1<<63 - 1)}, "width": int64(1), "hash_count": int64(8), "salt": int64(-1)})
	if e != nil {
		t.Fatal(e)
	}
	v, e = s99BloomQuery(ctx, al.Inputs{"filter": bloom, "keys": []any{int64(-1 << 63), int64(1<<63 - 1)}})
	if e != nil {
		t.Fatal(e)
	}
	for _, r := range v.(al.Inputs)["results"].([]any) {
		if r.(al.Inputs)["maybe_member"] != true {
			t.Fatal(r)
		}
	}
	bloom.(al.Inputs)["bits_base64"] = "gQ=="
	if _, e = s99BloomQuery(ctx, al.Inputs{"filter": bloom, "keys": []any{}}); !al.Is(e, al.Invalid) {
		t.Fatal(e)
	}
	v, e = s99Join(ctx, al.Inputs{"relation_count": int64(2), "subset_cardinalities": []any{int64(1<<63 - 1), int64(1<<63 - 1), int64(1<<63 - 1)}})
	if e != nil || v.(al.Inputs)["total_work"] != "85070591730234615856620279821087277056" {
		t.Fatal(v, e)
	}
}

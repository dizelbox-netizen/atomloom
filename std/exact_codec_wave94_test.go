package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestCodecWave94Fixture(t *testing.T) {
	load := func(name string) al.Inputs {
		b, e := os.ReadFile("../examples/codec-wave94/" + name)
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
	if e := registerCodecWave94(reg); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: reg.Snapshot()}
	steps := map[string]any{}
	for _, v := range doc["steps"].([]any) {
		s := v.(al.Inputs)
		id := s["id"].(string)
		x := al.Inputs{}
		if id == "lz_tokens" {
			steps[id] = steps["lz_encode"].(al.Inputs)["tokens"]
			continue
		}
		if id == "lz_size" {
			steps[id] = steps["lz_encode"].(al.Inputs)["size"]
			continue
		}
		if id == "mtf_indices" {
			steps[id] = steps["mtf_encode"].(al.Inputs)["indices_base64"]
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
func TestCodecWave94Boundaries(t *testing.T) {
	ctx := t.Context()
	stream := func(v string, b, n int64) al.Inputs {
		return al.Inputs{"payload_base64": v, "bit_count": b, "count": n}
	}
	invalid := []struct {
		f  func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{c94Book, al.Inputs{"lengths": []any{int64(1), int64(1), int64(1)}}},
		{c94PrefixEncode, al.Inputs{"lengths": []any{int64(1)}, "data_base64": "AQ=="}},
		{c94PrefixDecode, al.Inputs{"lengths": []any{int64(1)}, "stream": stream("AQ==", 1, 1)}},
		{c94PrefixDecode, al.Inputs{"lengths": []any{int64(1)}, "stream": stream("AA==", 2, 1)}},
		{c94RiceDecode, al.Inputs{"remainder_bits": int64(63), "stream": stream("IA==", 3, 1)}},
		{c94LZEncode, al.Inputs{"window": int64(0), "maximum_match": int64(3), "data_base64": ""}},
		{c94LZDecode, al.Inputs{"expected_size": int64(3), "tokens": []any{al.Inputs{"distance": int64(1), "length": int64(3)}}}},
		{c94DeltaEncode, al.Inputs{"values": []any{true}}},
		{c94DeltaDecode, al.Inputs{"stream": stream("IAA=", 11, 1)}}, // nonminimal tag1, zero value
		{c94DeltaDecode, al.Inputs{"stream": stream("4A==", 3, 1)}},  // reserved tag7
		{c94MTFEncode, al.Inputs{"data_base64": "AA"}},
		{c94MTFDecode, al.Inputs{"indices_base64": "AA==\n"}},
	}
	for i, c := range invalid {
		if _, e := c.f(ctx, c.in); !al.Is(e, al.Invalid) {
			t.Fatal(i, e)
		}
	}
	if _, e := c94RiceEncode(ctx, al.Inputs{"values": []any{int64(262144)}, "remainder_bits": int64(0)}); !al.Is(e, al.Limit) {
		t.Fatal(e)
	}
	b := bytes.Repeat([]byte{255}, c94MaxBytes)
	x, e := c94LZEncode(ctx, al.Inputs{"data_base64": c94B64(b), "window": int64(256), "maximum_match": int64(128)})
	if e != nil {
		t.Fatal(e)
	}
	got, e := c94LZDecode(ctx, al.Inputs{"tokens": x.(al.Inputs)["tokens"], "expected_size": int64(len(b))})
	if e != nil || got.(al.Inputs)["data_base64"] != c94B64(b) {
		t.Fatal(e)
	}
	// A minimal first MaxInt64 and next delta +1 overflow reconstructed value.
	w := &c94Bits{}
	w.put(4, 3)
	w.put(^uint64(0)-1, 64)
	w.put(1, 3)
	w.put(2, 8)
	if _, e := c94DeltaDecode(ctx, al.Inputs{"stream": w.stream(2)}); !al.Is(e, al.Invalid) {
		t.Fatal(e)
	}
	// Exact maximum bit count accepted, then one more refused. ZigZag(-262144)=524287.
	a, e := c94RiceEncode(ctx, al.Inputs{"values": []any{int64(-262144)}, "remainder_bits": int64(0)})
	if e != nil || a.(al.Inputs)["bit_count"] != int64(c94MaxBits) {
		t.Fatal(e)
	}
	y, e := c94RiceDecode(ctx, al.Inputs{"stream": a, "remainder_bits": int64(0)})
	if e != nil || y.(al.Inputs)["values"].([]any)[0] != int64(-262144) {
		t.Fatal(y, e)
	}
}

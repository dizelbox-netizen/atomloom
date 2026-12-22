package lab

import (
	"bytes"
	"context"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestPairArtifactFreezeAndOpen(t *testing.T) {
	ctx := context.Background()
	registry := func(leftName string) al.Snapshot {
		var r al.Registry
		err := r.Register(al.Func{
			Descriptor: al.Spec{Name: "fixture.delta", Version: "1.0.0", Inputs: al.Ports{leftName: al.Int, "right": al.Int}, Output: al.Int, Effect: al.Pure},
			Apply: func(_ context.Context, in al.Inputs) (any, error) {
				return in[leftName].(int64) - in["right"].(int64), nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		return r.Snapshot()
	}
	s := registry("left")
	goal := PairGoal{Left: al.Int, Right: al.Int, Output: al.Int, Allow: []string{"fixture.delta@1.0.0"}, MaxDepth: 1, MaxCandidates: 16}
	ex := func(id, family string, a, b int64) []Scenario {
		return []Scenario{{Schema: 1, ID: id, Family: family, Input: al.Inputs{"left": a, "right": b}, Expected: al.Inputs{"result": a - b}}}
	}
	train := ex("private-train", "hidden-train-family", 3, 9)
	valid := ex("private-valid", "hidden-valid-family", 7, 2)
	hold := ex("private-hold", "hidden-hold-family", 6, 11)
	d, e := SynthesizePair(ctx, s, goal, train, valid)
	if e != nil {
		t.Fatal(e)
	}
	raw, pin, e := FreezePair(s, goal, d)
	if e != nil || !validDigest(pin) || bytes.Contains(raw, []byte("private-")) || bytes.Contains(raw, []byte("hidden-")) {
		t.Fatal(string(raw), pin, e)
	}
	f, e := OpenPair(s, raw, pin)
	if e != nil {
		t.Fatal(e)
	}
	got, e := f.Verify(ctx, hold)
	if e != nil || got.Correct != 1 || got.Cases != 1 {
		t.Fatal(got, e)
	}
	if _, e = f.Verify(ctx, train); !al.Is(e, al.Conflict) {
		t.Fatal(e)
	}
	wrong := append([]byte(nil), raw...)
	wrong[len(wrong)-1] = ' '
	for _, tc := range []struct {
		name     string
		raw      []byte
		pin      string
		snapshot al.Snapshot
		code     al.Code
	}{
		{"pin mismatch", wrong, pin, s, al.Conflict},
		{"short pin", raw, pin[:16], s, al.Conflict},
		{"uppercase pin", raw, strings.ToUpper(pin), s, al.Conflict},
		{"catalog changed", raw, pin, registry("changed"), al.Conflict},
		{"size", make([]byte, MaxPairArtifactBytes+1), pin, s, al.Limit},
	} {
		if _, e := OpenPair(tc.snapshot, tc.raw, tc.pin); !al.Is(e, tc.code) {
			t.Fatalf("%s: want %s, got %v", tc.name, tc.code, e)
		}
	}
	for _, tc := range []struct {
		name, old, next string
		code            al.Code
	}{
		{"type", `"type":"pair"`, `"type":"chain"`, al.Invalid},
		{"schema", `"schema":1`, `"schema":2`, al.Invalid},
		{"extra", `"type":"pair"`, `"type":"pair","extra":1`, al.Invalid},
		{"duplicate", `"type":"pair"`, `"type":"pair","type":"pair"`, al.Invalid},
		{"null sequence", `"left_operations":[]`, `"left_operations":null`, al.Invalid},
		{"orientation", `"merge_left_port":"left","merge_right_port":"right"`, `"merge_left_port":"right","merge_right_port":"left"`, al.Conflict},
	} {
		ch := bytes.Replace(raw, []byte(tc.old), []byte(tc.next), 1)
		if bytes.Equal(ch, raw) {
			t.Fatal("unchanged test input", tc.name, string(raw))
		}
		if _, e := OpenPair(s, ch, chainDigest(ch)); !al.Is(e, tc.code) {
			t.Fatalf("%s: want %s, got %v", tc.name, tc.code, e)
		}
	}
}

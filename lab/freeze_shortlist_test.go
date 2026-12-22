package lab

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestFrozenShortlistBeforeCaseRead(t *testing.T) {
	var registry al.Registry
	calls := 0
	e := registry.Register(al.Func{Descriptor: al.Spec{Name: "test.calc", Version: "1.0.0", Inputs: al.Ports{"n": al.Int, "shift": al.Int}, Output: al.Int, Effect: al.Pure},
		Apply: func(_ context.Context, in al.Inputs) (any, error) {
			calls++
			return in["n"].(int64) + in["shift"].(int64), nil
		}})
	if e != nil {
		t.Fatal(e)
	}
	atoms := registry.Snapshot()
	doc := func(name string, n int) ShortlistDocument {
		t.Helper()
		raw := []byte(fmt.Sprintf("loom 1; formula %s; input n:int64; let value=test.calc@1.0.0(n=$inputs.n,shift=%d);output a=$steps.value;", name, n))
		p, e := textdsl.CompileWorkflowDocument(raw, al.Compiler{Atoms: atoms})
		if e != nil {
			t.Fatal(e)
		}
		return ShortlistDocument{raw, chainDigest(raw), p.Hash()}
	}
	orig, a, b, extra := doc("incumbent", 1), doc("a", 0), doc("b", 2), doc("extra", 3)
	contract := []byte(`{"description":"case fixture","inputs":{"n":"int64"},"outputs":{"a":"int64"},"allow":["test.calc@1.0.0"]}`)
	contractPin := chainDigest(contract)
	roster := []ShortlistDocument{a, b}
	frozen, e := FreezeDraftShortlist(t.Context(), atoms, contract, contractPin, orig, roster)
	if e != nil || calls != 0 {
		t.Fatal(e, calls)
	}
	raw, e := json.Marshal(frozen)
	if e != nil {
		t.Fatal(e)
	}
	raw = append(raw, '\n')
	cases := make([]al.Inputs, 5)
	for i := range cases {
		cases[i] = al.Inputs{"case_id": fmt.Sprint(i), "input": al.Inputs{"n": i}, "expected": al.Inputs{"a": i}}
	}
	data, e := json.Marshal(cases)
	if e != nil {
		t.Fatal(e)
	}
	loads := 0
	load := func() ([]byte, error) { loads++; return data, nil }
	detached := a
	detached.Document = append(append([]byte(nil), a.Document...), '\n')
	detached.SourceSHA256 = chainDigest(detached.Document)
	for _, x := range []struct {
		base   ShortlistDocument
		roster []ShortlistDocument
		raw    []byte
	}{
		{orig, []ShortlistDocument{b, a}, raw}, {orig, []ShortlistDocument{a}, raw},
		{orig, []ShortlistDocument{a, b, extra}, raw}, {a, []ShortlistDocument{orig, b}, raw},
		{orig, []ShortlistDocument{detached, b}, raw}, {orig, roster, append(append([]byte(nil), raw...), '\n')},
	} {
		got, e := ConfirmFrozenDraftShortlist(t.Context(), atoms, x.raw, chainDigest(x.raw), contract, contractPin, x.base, x.roster, chainDigest(data), load)
		if !al.Is(e, al.Conflict) || !reflect.DeepEqual(got, FrozenShortlistConfirmation{}) || loads != 0 || calls != 0 {
			t.Fatal(got, e, loads, calls)
		}
	}
	out, e := ConfirmFrozenDraftShortlist(t.Context(), atoms, raw, chainDigest(raw), contract, contractPin, orig, roster, chainDigest(data), load)
	if e != nil || loads != 1 || calls != 15 || out.FrozenSHA256 != chainDigest(raw) {
		t.Fatal(out, e, loads, calls)
	}
	legacy, e := ConfirmDraftShortlist(t.Context(), atoms, contract, contractPin, data, chainDigest(data), orig, roster)
	if e != nil || !reflect.DeepEqual(legacy, out.ShortlistReport) {
		t.Fatal(legacy, out, e)
	}
}

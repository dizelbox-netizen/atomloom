package atomloom

import (
	"context"
	"fmt"
	"testing"
)

func TestSearchAtomPagesUseStableVersionedKeysAndDetachedDescriptors(t *testing.T) {
	var r Registry
	never := func(context.Context, Inputs) (any, error) { t.Fatal("search executed an atom"); return nil, nil }
	for i := 0; i < 5000; i++ {
		sp := Spec{Name: fmt.Sprintf("fixture.value_%04d", i), Version: "1.0.0", Inputs: Ports{"n": Int}, Output: Int, Effect: Pure}
		if e := r.Register(Func{Descriptor: sp, Apply: never}); e != nil {
			t.Fatal(e)
		}
	}
	for _, spec := range []Spec{
		{Name: "fixture.value_0000", Version: "2.0.0", Inputs: Ports{"n": Int}, Output: Int, Effect: Pure},
		{Name: "fixture.value_read", Version: "1.0.0", Inputs: Ports{"n": Int}, Output: Int, Effect: Read, Capabilities: []string{"net.read"}},
		{Name: "fixture.value_text", Version: "1.0.0", Inputs: Ports{"n": String}, Output: Int, Effect: Pure},
	} {
		if e := r.Register(Func{Descriptor: spec, Apply: never}); e != nil {
			t.Fatal(e)
		}
	}
	s := r.Snapshot()
	q := AtomQuery{Text: "FIXTURE.VALUE_", Inputs: Ports{"n": Int}, Output: Int, PureOnly: true, Limit: 128}
	count := 0
	prev := ""
	for {
		page, e := s.Search(q)
		if e != nil || page.Total != 5001 || len(page.Atoms) == 0 || len(page.Atoms) > 128 {
			t.Fatalf("page size/total mismatch: %d %d %v", len(page.Atoms), page.Total, e)
		}
		for _, a := range page.Atoms {
			if a.Key() <= prev {
				t.Fatal("page duplicated or reordered key", a.Key())
			}
			prev = a.Key()
			a.Inputs["n"] = String
			unchanged, _ := s.Lookup(prev)
			if unchanged.Inputs["n"] != Int {
				t.Fatal("search descriptor mutated parent snapshot")
			}
			count++
		}
		if page.Next == "" {
			break
		}
		if page.Next != prev {
			t.Fatal("wrong next cursor", page.Next, prev)
		}
		q.After = page.Next
	}
	if count != 5001 {
		t.Fatal(count)
	}
	for _, bad := range []AtomQuery{{Limit: 129}, {Limit: -1}, {After: "not-versioned"}, {Output: "float64"}, {Inputs: Ports{"n": "bad"}}, {Text: "hide\nentry"}} {
		if _, e := s.Search(bad); !Is(e, Invalid) {
			t.Fatalf("accepted invalid filter %#v %v", bad, e)
		}
	}
}

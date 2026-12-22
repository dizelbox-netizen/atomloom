package textdsl

import (
	"context"
	"crypto/sha256"
	"fmt"
	"math"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

const fixtureDefinitionDraft = `loom bundle 1;
def local.low@1.0.0 {
  loom 1; formula lower;
  let pick = fixture.keep@1.0.0(n=-9223372036854775808);
  output value=$steps.pick;
}
def local.high@1.0.0 {
  loom 1; formula upper;
  let pick = fixture.keep@1.0.0(n=9223372036854775807);
  output value=$steps.pick;
}
def local.pick@1.0.0 {
  loom 1; formula choose_extreme; input high:bool;
  if selection when $inputs.high then local.high@1.0.0 else local.low@1.0.0();
  output chosen=$steps.selection;
}
def local.sibling@1.0.0 {
  loom 1; formula unrelated; output text="DROP_PRIVATE_MARKER";
}
entry {
  loom 1; formula large_project; input high:bool;
  let result=local.pick@1.0.0(high=$inputs.high);
  output main=$steps.result;
}`

func TestDeriveDefinitionDraft(t *testing.T) {
	var reg al.Registry
	var calls atomic.Int64
	apply := func(_ context.Context, in al.Inputs) (any, error) {
		calls.Add(1)
		return in["n"], nil
	}
	spec := al.Spec{Name: "fixture.keep", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure}
	if err := reg.Register(al.Func{Descriptor: spec, Apply: apply}); err != nil {
		t.Fatal(err)
	}
	spec.Name, spec.Effect, spec.Capabilities = "fixture.read", al.Read, []string{"fixture.read"}
	if err := reg.Register(al.Func{Descriptor: spec, Apply: apply}); err != nil {
		t.Fatal(err)
	}
	const chosen = "local.pick@1.0.0"
	raw := []byte(fixtureDefinitionDraft)
	pin := func(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
	atoms := reg.Snapshot()
	base := al.Compiler{Atoms: atoms}
	b, err := ParseBundle(raw)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := b.Compile(base)
	if err != nil {
		t.Fatal(err)
	}
	local, err := b.Compiler(base)
	if err != nil {
		t.Fatal(err)
	}
	child, err := local.Compile(b.Definitions[chosen])
	if err != nil {
		t.Fatal(err)
	}
	req := DefinitionDraftRequest{ExpectedSource: pin(raw), ExpectedEntry: entry.Hash(),
		Operation: chosen, ExpectedDefinition: child.Hash()}
	got, err := DeriveDefinitionDraft(t.Context(), atoms, raw, req)
	if err != nil || got.DefinitionPlan != child.Hash() || got.EntryPlan != entry.Hash() ||
		got.SourceSHA256 != pin(raw) || got.Operation != chosen {
		t.Fatalf("unexpected definition detach: %v", err)
	}
	detached, err := ParseBundle([]byte(got.Formula))
	if err != nil || len(detached.Definitions) != 2 ||
		!strings.Contains(got.Formula, "def local.low@1.0.0") || !strings.Contains(got.Formula, "def local.high@1.0.0") ||
		strings.Contains(got.Formula, "DROP_PRIVATE_MARKER") || strings.Contains(got.Formula, "large_project") {
		t.Fatalf("wrong helper closure: %v", err)
	}
	p, err := detached.Compile(base)
	if err != nil || p.Hash() != child.Hash() || !p.MatchesInterface(al.Ports{"high": al.Bool}, al.Ports{"chosen": al.Object}) {
		t.Fatalf("independent closure compile: %v", err)
	}
	staleEntry, staleChild, absent := req, req, req
	staleEntry.ExpectedEntry, staleChild.ExpectedDefinition, absent.Operation = strings.Repeat("0", 64), strings.Repeat("0", 64), "local.missing@1.0.0"
	impure := []byte(strings.Replace(fixtureDefinitionDraft, `output text="DROP_PRIVATE_MARKER";`,
		`let side=fixture.read@1.0.0(n=1); output text=$steps.side;`, 1))
	impureReq := req
	impureReq.ExpectedSource = pin(impure)
	for _, tc := range []struct {
		raw  []byte
		req  DefinitionDraftRequest
		code al.Code
	}{
		{append([]byte("# formatting drift\n"), raw...), req, al.Conflict},
		{raw, staleEntry, al.Conflict}, {raw, staleChild, al.Conflict},
		{raw, absent, al.Invalid}, {impure, impureReq, al.Denied},
	} {
		draft, err := DeriveDefinitionDraft(t.Context(), atoms, tc.raw, tc.req)
		if draft != (DefinitionDraft{}) || !al.Is(err, tc.code) {
			t.Fatalf("want no draft and %s, got %v", tc.code, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if draft, err := DeriveDefinitionDraft(ctx, atoms, raw, req); draft != (DefinitionDraft{}) || !al.Is(err, al.Canceled) {
		t.Fatal("canceled detach must fail closed")
	}
	if calls.Load() != 0 {
		t.Fatal("compile or detach invoked a callback")
	}
	for _, tc := range []struct {
		high bool
		want int64
	}{{false, math.MinInt64}, {true, math.MaxInt64}} {
		in := al.Inputs{"high": tc.high}
		want := al.Inputs{"chosen": al.Inputs{"value": tc.want}}
		values, err := p.Execute(t.Context(), in, al.Limits{})
		if err != nil || !reflect.DeepEqual(values, want) {
			t.Fatalf("manual standalone run got %v (%v), want %v", values, err, want)
		}
	}
	if calls.Load() != 2 {
		t.Fatal("expected just the two explicit test invocations")
	}
}

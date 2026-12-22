package textdsl

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"math"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestImportDefinitionBundleExact(t *testing.T) {
	var registry al.Registry
	var calls atomic.Int64
	apply := func(_ context.Context, input al.Inputs) (any, error) {
		calls.Add(1)
		return input["n"], nil
	}
	spec := al.Spec{Name: "fixture.keep", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure}
	if err := registry.Register(al.Func{Descriptor: spec, Apply: apply}); err != nil {
		t.Fatal(err)
	}
	spec.Name, spec.Effect, spec.Capabilities = "fixture.read", al.Read, []string{"fixture.read"}
	if err := registry.Register(al.Func{Descriptor: spec, Apply: apply}); err != nil {
		t.Fatal(err)
	}
	const low = "def local.low@1.0.0 { loom 1; formula low; let x=fixture.keep@1.0.0(n=-9223372036854775808); output n=$steps.x; }"
	const high = "def local.high@1.0.0 { loom 1; formula high; let x=fixture.keep@1.0.0(n=9223372036854775807); output n=$steps.x; }"
	const source = "loom bundle 1;\n"+low+"\n"+high+"\n"+`entry {
  loom 1; formula bounds; input high:bool;
  if chosen when $inputs.high then local.high@1.0.0 else local.low@1.0.0(); output result=$steps.chosen;
}`
	const target = "loom bundle 1;\r\ndef local.bounds@1.0.0 { loom 1; formula old; output n=4; }\r\n" +
		"entry { loom 1; formula receiving; let r=local.bounds@1.0.0(); output result=$steps.r; }\r\n# original comment without LF"
	pin := func(raw string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(raw))) }
	base := al.Compiler{Atoms: registry.Snapshot()}
	compile := func(s string) *al.Plan {
		t.Helper()
		p, err := CompileWorkflowDocument([]byte(s), base)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	entry, def := compile(target), compile(source)
	req := DefinitionImportRequest{ExpectedBundle: pin(target), ExpectedEntry: entry.Hash(),
		ExpectedSource: pin(source), ExpectedDefinition: def.Hash(), Operation: "local.bounds@2.0.0"}
	got, err := ImportDefinitionBundle(t.Context(), base.Atoms, []byte(target), []byte(source), req)
	if err != nil || got.EntryPlan != entry.Hash() || got.DefinitionPlan != def.Hash() ||
		got.Operation != req.Operation || got.BundleSHA256 != pin(target) || got.SourceSHA256 != pin(source) ||
		!strings.HasPrefix(got.Formula, target+"\ndef local.low@1.0.0") {
		t.Fatalf("unexpected nested import: %v", err)
	}
	b, err := ParseBundle([]byte(got.Formula))
	if err != nil || len(b.Definitions) != 4 || compile(got.Formula).Hash() != entry.Hash() {
		t.Fatalf("wrong destination closure: %v", err)
	}
	c, err := b.Compiler(base)
	if err != nil {
		t.Fatal(err)
	}
	p, err := c.Compile(b.Definitions[req.Operation])
	if err != nil || !p.MatchesInterface(al.Ports{"high": al.Bool}, al.Ports{"result": al.Object}) {
		t.Fatalf("wrong v2 contract: %v", err)
	}
	a, err := p.PortableJSON()
	if err != nil {
		t.Fatal(err)
	}
	z, err := def.PortableJSON()
	if err != nil || !bytes.Equal(a, z) {
		t.Fatal("nested closure drift")
	}

	srcReq := func(s string) DefinitionImportRequest {
		r := req
		r.ExpectedSource = pin(s)
		return r
	}
	dstReq := func(s string) DefinitionImportRequest {
		r := req
		r.ExpectedBundle = pin(s)
		return r
	}
	collides := target + "\n" + low
	ambient := strings.Replace(source, low+"\n", "", 1)
	// Destination has the missing helper under the same key, but cannot be
	// used to satisfy an invalid detached source.
	ambientReq := dstReq(collides)
	ambientReq.ExpectedSource = pin(ambient)
	unused := source + "\ndef local.unused@1.0.0 { loom 1; formula unused; output n=0; }"
	impure := source + "\ndef local.side@1.0.0 { loom 1; formula side; let x=fixture.read@1.0.0(n=0); output n=$steps.x; }"
	native := strings.ReplaceAll(source, "local.low@1.0.0", "fixture.keep@1.0.0")
	exactName, rootIsHelper := req, req
	exactName.Operation, rootIsHelper.Operation = "local.bounds@1.0.0", "local.high@1.0.0"
	rawTarget, rawSource, staleEntry, staleDef := req, req, req, req
	zero := strings.Repeat("0", 64)
	rawTarget.ExpectedBundle, rawSource.ExpectedSource, staleEntry.ExpectedEntry, staleDef.ExpectedDefinition = zero, zero, zero, zero
	for _, tc := range []struct {
		dst, src string
		req      DefinitionImportRequest
		code     al.Code
	}{
		{collides, source, dstReq(collides), al.Conflict},
		{collides, ambient, ambientReq, al.Version},
		{target, source, exactName, al.Conflict},
		{target, source, rootIsHelper, al.Conflict},
		{target, native, srcReq(native), al.Conflict},
		{target, unused, srcReq(unused), al.Denied},
		{target, impure, srcReq(impure), al.Denied},
		{target, source, rawTarget, al.Conflict}, {target, source, rawSource, al.Conflict},
		{target, source, staleEntry, al.Conflict}, {target, source, staleDef, al.Conflict},
		{target, "loom 1; formula flat; output n=0;", srcReq("loom 1; formula flat; output n=0;"), al.Denied},
		{target, strings.Repeat(" ", MaxDefinitionImportBytes+1), req, al.Limit},
	} {
		got, err := ImportDefinitionBundle(t.Context(), base.Atoms, []byte(tc.dst), []byte(tc.src), tc.req)
		if got != (DefinitionImport{}) || !al.Is(err, tc.code) {
			t.Fatalf("want no output and %s, got %v", tc.code, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := ImportDefinitionBundle(ctx, base.Atoms, []byte(target), []byte(source), req); got != (DefinitionImport{}) || !al.Is(err, al.Canceled) {
		t.Fatal("canceled import returned data")
	}
	if calls.Load() != 0 {
		t.Fatal("import or compile invoked a handler")
	}
	// Separate test-only caller chooses the imported exact version.
	manual := strings.Replace(got.Formula, "let r=local.bounds@1.0.0();",
		"input high:bool; let r=local.bounds@2.0.0(high=$inputs.high);", 1)
	run := compile(manual)
	for _, tc := range []struct {
		high bool
		want int64
	}{{false, math.MinInt64}, {true, math.MaxInt64}} {
		out, err := run.Execute(t.Context(), al.Inputs{"high": tc.high}, al.Limits{})
		if err != nil {
			t.Fatal(err)
		}
		if out["result"].(al.Inputs)["result"].(al.Inputs)["n"] != tc.want {
			t.Fatal("wrong explicitly evaluated signed boundary")
		}
	}
	if calls.Load() != 2 {
		t.Fatal("expected one handler per explicit test execution")
	}
}

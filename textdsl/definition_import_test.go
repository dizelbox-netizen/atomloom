package textdsl

import (
	"context"
	"crypto/sha256"
	"fmt"
	"math"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestImportDefinitionDraftExact(t *testing.T) {
	var atoms al.Registry
	var hits atomic.Int64
	apply := func(_ context.Context, in al.Inputs) (any, error) {
		hits.Add(1)
		return in["value"], nil
	}
	spec := al.Spec{Name: "fixture.keep", Version: "1.0.0", Inputs: al.Ports{"value": al.Int}, Output: al.Int, Effect: al.Pure}
	if err := atoms.Register(al.Func{Descriptor: spec, Apply: apply}); err != nil {
		t.Fatal(err)
	}
	spec.Name, spec.Effect, spec.Capabilities = "fixture.read", al.Read, []string{"fixture.read"}
	if err := atoms.Register(al.Func{Descriptor: spec, Apply: apply}); err != nil {
		t.Fatal(err)
	}
	snapshot := atoms.Snapshot()
	base := al.Compiler{Atoms: snapshot}
	const target = "loom bundle 1;\r\n" +
		"def local.limit@1.0.0 { loom 1; formula old; output n=4; }\r\n" +
		"entry { loom 1; formula root; let p=local.limit@1.0.0(); output result=$steps.p; }\r\n" +
		"# original final comment without LF"
	const source = "loom 1; formula candidate; input n:int64; let p=fixture.keep@1.0.0(value=$inputs.n); output result=$steps.p;\n# final comment without LF"
	hash := func(raw []byte) string { return fmt.Sprintf("%x", sha256.Sum256(raw)) }
	entry, err := CompileWorkflowDocument([]byte(target), base)
	if err != nil {
		t.Fatal(err)
	}
	standalone, err := CompileWorkflowDocument([]byte(source), base)
	if err != nil {
		t.Fatal(err)
	}
	req := DefinitionImportRequest{ExpectedBundle: hash([]byte(target)), ExpectedEntry: entry.Hash(),
		ExpectedSource: hash([]byte(source)), ExpectedDefinition: standalone.Hash(), Operation: "local.limit@2.0.0"}
	got, err := ImportDefinitionDraft(t.Context(), snapshot, []byte(target), []byte(source), req)
	want := target + "\ndef local.limit@2.0.0 {\n" + source + "\n}\n"
	if err != nil || got.Formula != want || got.EntryPlan != entry.Hash() || got.DefinitionPlan != standalone.Hash() ||
		got.Operation != req.Operation || got.BundleSHA256 != req.ExpectedBundle || got.SourceSHA256 != req.ExpectedSource {
		t.Fatalf("unexpected import: %v", err)
	}
	recheck, err := CompileWorkflowDocument([]byte(got.Formula), base)
	if err != nil || recheck.Hash() != entry.Hash() {
		t.Fatalf("original entry plan drifted: %v", err)
	}
	zero := strings.Repeat("0", 64)
	oldClaim, nativeClaim, opBad := req, req, req
	oldClaim.Operation, nativeClaim.Operation, opBad.Operation = "local.limit@1.0.0", "fixture.keep@1.0.0", "local.limit"
	rawBundle, entryPlan, rawSource, defPlan := req, req, req, req
	rawBundle.ExpectedBundle, entryPlan.ExpectedEntry, rawSource.ExpectedSource, defPlan.ExpectedDefinition = zero, zero, zero, zero
	sourceCase := func(s string) DefinitionImportRequest {
		mod := req
		mod.ExpectedSource = hash([]byte(s))
		return mod
	}
	read := strings.Replace(source, "fixture.keep", "fixture.read", 1)
	ambient := "loom 1; formula candidate; let p=local.limit@1.0.0(); output n=$steps.p;"
	unsafeTarget := target + "\ndef local.side@1.0.0 { loom 1; formula side; let p=fixture.read@1.0.0(value=0); output n=$steps.p; }"
	unsafe := req
	unsafe.ExpectedBundle = hash([]byte(unsafeTarget))
	for _, tc := range []struct {
		dst, src string
		req      DefinitionImportRequest
		code     al.Code
	}{
		{target, source, oldClaim, al.Conflict}, {target, source, nativeClaim, al.Conflict},
		{target, source, opBad, al.Invalid},
		{target, source, rawBundle, al.Conflict}, {target, source, entryPlan, al.Conflict},
		{target, source, rawSource, al.Conflict}, {target, source, defPlan, al.Conflict},
		{target, read, sourceCase(read), al.Denied},
		{unsafeTarget, source, unsafe, al.Denied},
		{target, target, sourceCase(target), al.Denied},
		{target, ambient, sourceCase(ambient), al.Version},
		{target, strings.Repeat(" ", MaxDefinitionImportBytes+1), req, al.Limit},
	} {
		r, err := ImportDefinitionDraft(t.Context(), snapshot, []byte(tc.dst), []byte(tc.src), tc.req)
		if r != (DefinitionImport{}) || !al.Is(err, tc.code) {
			t.Fatalf("want no draft and %s, got %v", tc.code, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if r, err := ImportDefinitionDraft(ctx, snapshot, []byte(target), []byte(source), req); r != (DefinitionImport{}) || !al.Is(err, al.Canceled) {
		t.Fatal("canceled import returned data")
	}
	if hits.Load() != 0 {
		t.Fatal("compilation or admission called a handler")
	}
	// A separate explicit test caller invokes v2; the imported entry stays v1.
	manual := strings.Replace(got.Formula,
		"formula root; let p=local.limit@1.0.0(); output result=$steps.p;",
		"formula root; input n:int64; let p=local.limit@2.0.0(n=$inputs.n); output result=$steps.p;", 1)
	p, err := CompileWorkflowDocument([]byte(manual), base)
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.Execute(t.Context(), al.Inputs{"n": int64(math.MaxInt64)}, al.Limits{})
	if err != nil || hits.Load() != 1 {
		t.Fatal("explicit v2 run failed", err)
	}
	row, ok := out["result"].(al.Inputs)
	if !ok || row["result"] != int64(math.MaxInt64) {
		t.Fatal("expected exact v2 output")
	}
}

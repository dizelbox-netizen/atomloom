package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/packs"
)

const (
	wrapTestID  = "portable.text@2.0.0"
	wrapTestOp  = "portable.text.echo@3.0.0"
	wrapTestDoc = `{"schema":1,"name":"wrap_context","inputs":{"n":"int64"},"steps":[{"id":"echo","use":"fixture.echo@1.0.0","with":{"n":{"ref":"inputs.n"}}}],"outputs":{"value":{"ref":"steps.echo"}}}`
)

func wrapTestRegistry(t *testing.T) (al.Snapshot, *int) {
	t.Helper()
	var r al.Registry
	calls := new(int)
	for _, spec := range []al.Spec{
		{Name: "fixture.echo", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure},
		{Name: "fixture.read", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Read, Capabilities: []string{"fixture.read"}},
	} {
		if err := r.Register(al.Func{Descriptor: spec, Apply: func(_ context.Context, in al.Inputs) (any, error) {
			*calls++
			return in["n"], nil
		}}); err != nil {
			t.Fatal(err)
		}
	}
	return r.Snapshot(), calls
}

func wrapTestWrite(t *testing.T, dir, name, body string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func wrapTestArgs(source, id, op, expect, out string) []string {
	return []string{"pack-wrap", source, "--id", id, "--operation", op, "--expect-plan", expect, "--out", out}
}

func TestPackWrapDeterministicDetachedConsumerParity(t *testing.T) {
	ctx := context.Background()
	s, calls := wrapTestRegistry(t)
	d := t.TempDir()
	source := wrapTestWrite(t, d, "source.json", wrapTestDoc)
	relocated := wrapTestWrite(t, d, "relocated.json", "\n  "+wrapTestDoc+"\n")
	plan, err := (al.Compiler{Atoms: s}).CompileJSON([]byte(wrapTestDoc))
	if err != nil {
		t.Fatal(err)
	}
	planHash := plan.Hash()
	one, two := filepath.Join(d, "one.pack"), filepath.Join(d, "two.pack")
	first, err := packWrapCommand(ctx, s, wrapTestArgs(source, wrapTestID, wrapTestOp, planHash, one))
	if err != nil {
		t.Fatal(err)
	}
	second, err := packWrapCommand(ctx, s, []string{
		"pack-wrap", relocated, "--expect-plan", planHash, "--out", two, "--operation", wrapTestOp, "--id", wrapTestID,
	})
	if err != nil {
		t.Fatal(err)
	}
	a, err := os.ReadFile(one)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(two)
	if err != nil {
		t.Fatal(err)
	}
	want := []byte(fmt.Sprintf(`{"schema":1,"id":%q,"operations":{%q:%s}}`, wrapTestID, wrapTestOp, plan.Canonical()))
	if *calls != 0 || !bytes.Equal(a, b) || !bytes.Equal(a, want) || !reflect.DeepEqual(first, second) || plan.Hash() != planHash {
		t.Fatal("wrap was nondeterministic, changed the reviewed plan, or invoked a handler")
	}
	sha := fmt.Sprintf("%x", sha256.Sum256(a))
	if !reflect.DeepEqual(first, al.Inputs{"id": wrapTestID, "operation": wrapTestOp, "sha256": sha, "plan_sha256": planHash}) {
		t.Fatalf("incorrect metadata receipt: %v", first)
	}

	consumer := packs.New(s)
	if err := consumer.InstallPinned(a, sha); err != nil {
		t.Fatal(err)
	}
	exact, found := consumer.Lookup(wrapTestOp)
	if !found || exact.Hash() != plan.Hash() || !bytes.Equal(exact.Canonical(), plan.Canonical()) {
		t.Fatal("independent local pack consumer got different plan")
	}
	if _, found := consumer.Lookup("portable.text.echo@2.0.0"); found {
		t.Fatal("consumer resolved a different operation version")
	}
	for _, n := range []int64{math.MinInt64, math.MaxInt64} {
		in := al.Inputs{"n": n}
		original, err := plan.Run(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		reused, err := exact.Run(ctx, in)
		if err != nil || !reflect.DeepEqual(reused, original) || reused["value"] != n {
			t.Fatalf("consumer lost exact result %d: %v %v", n, reused, err)
		}
	}
	if *calls != 4 {
		t.Fatalf("unexpected invocation count after explicit consumer runs: %d", *calls)
	}
}

func TestPackWrapFailuresDoNotWriteOrRun(t *testing.T) {
	ctx := context.Background()
	s, calls := wrapTestRegistry(t)
	d := t.TempDir()
	source := wrapTestWrite(t, d, "formula.json", wrapTestDoc)
	output := filepath.Join(d, "absent.pack")
	notFound := filepath.Join(d, "absent.formula")
	effectful := wrapTestWrite(t, d, "effect.json", strings.Replace(wrapTestDoc, "fixture.echo", "fixture.read", 1))
	missingAtom := wrapTestWrite(t, d, "missing-atom.json", strings.Replace(wrapTestDoc, "fixture.echo", "fixture.unknown", 1))
	tooLarge := wrapTestWrite(t, d, "too-large.json", strings.Repeat(" ", packWrapMaxBytes+1))
	const p = `{"schema":1,"name":"large","inputs":{},"steps":[],"outputs":{"v":{"value":"`
	const suffix = `"}}}`
	nearLimit := wrapTestWrite(t, d, "near-limit.json", p+strings.Repeat("x", packWrapMaxBytes-len(p)-len(suffix))+suffix)
	keep := wrapTestWrite(t, d, "existing.pack", "original destination bytes\n")
	compiler := al.Compiler{Atoms: s}
	plan, err := compiler.CompileJSON([]byte(wrapTestDoc))
	if err != nil {
		t.Fatal(err)
	}
	near, err := os.ReadFile(nearLimit)
	if err != nil {
		t.Fatal(err)
	}
	nearPlan, err := compiler.CompileJSON(near)
	if err != nil {
		t.Fatal(err)
	}

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	for _, tc := range []struct {
		name string
		ctx  context.Context
		args []string
		code al.Code
	}{
		{"wrong reviewed hash", ctx, wrapTestArgs(source, wrapTestID, wrapTestOp, strings.Repeat("0", 64), output), al.Conflict},
		{"not exact operation", ctx, wrapTestArgs(notFound, wrapTestID, "portable.text.echo", plan.Hash(), output), al.Invalid},
		{"bad namespace", ctx, wrapTestArgs(notFound, wrapTestID, "portable.textual.echo@3.0.0", plan.Hash(), output), al.Invalid},
		{"native collision", ctx, wrapTestArgs(notFound, "fixture@1.0.0", "fixture.echo@1.0.0", plan.Hash(), output), al.Conflict},
		{"uppercase plan pin", ctx, wrapTestArgs(notFound, wrapTestID, wrapTestOp, strings.Repeat("A", 64), output), al.Invalid},
		{"duplicate flag", ctx, []string{"pack-wrap", notFound, "--id", wrapTestID, "--id", wrapTestID, "--expect-plan", plan.Hash(), "--out", output}, al.Invalid},
		{"unknown flag", ctx, []string{"pack-wrap", notFound, "--id", wrapTestID, "--alternate", wrapTestOp, "--expect-plan", plan.Hash(), "--out", output}, al.Invalid},
		{"missing flag value", ctx, []string{"pack-wrap", notFound, "--id", wrapTestID, "--operation", wrapTestOp, "--expect-plan", plan.Hash(), "--out"}, al.Invalid},
		{"already canceled", canceled, wrapTestArgs(notFound, wrapTestID, wrapTestOp, plan.Hash(), output), al.Canceled},
		{"absent source", ctx, wrapTestArgs(notFound, wrapTestID, wrapTestOp, plan.Hash(), output), al.Unavailable},
		{"non-regular source", ctx, wrapTestArgs(d, wrapTestID, wrapTestOp, plan.Hash(), output), al.Unavailable},
		{"oversize source", ctx, wrapTestArgs(tooLarge, wrapTestID, wrapTestOp, plan.Hash(), output), al.Limit},
		{"oversize wrapped manifest", ctx, wrapTestArgs(nearLimit, wrapTestID, wrapTestOp, nearPlan.Hash(), output), al.Limit},
		{"effectful source", ctx, wrapTestArgs(effectful, wrapTestID, wrapTestOp, plan.Hash(), output), al.Denied},
		{"unknown dependency", ctx, wrapTestArgs(missingAtom, wrapTestID, wrapTestOp, plan.Hash(), output), al.Version},
		{"existing destination", ctx, wrapTestArgs(source, wrapTestID, wrapTestOp, plan.Hash(), keep), al.Conflict},
		{"same source destination", ctx, wrapTestArgs(source, wrapTestID, wrapTestOp, plan.Hash(), source), al.Conflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := packWrapCommand(tc.ctx, s, tc.args)
			if got != nil || !al.Is(err, tc.code) || *calls != 0 {
				t.Fatalf("expected %s with no receipt or execution; got %v, %v, calls=%d", tc.code, got, err, *calls)
			}
			if _, err := os.Stat(output); !os.IsNotExist(err) {
				t.Fatalf("failed wrap created destination: %v", err)
			}
		})
	}
	for path, want := range map[string]string{keep: "original destination bytes\n", source: wrapTestDoc} {
		got, err := os.ReadFile(path)
		if err != nil || string(got) != want {
			t.Fatalf("failure changed an existing file: %v", err)
		}
	}
	files, err := os.ReadDir(d)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if strings.HasPrefix(file.Name(), ".atomloom-freeze-") {
			t.Fatal("temporary artifact left behind")
		}
	}
}

const (
	wrapBaseKey = "wrap.base.read@1.0.0"
	wrapMidKey  = "wrap.mid.read@1.0.0"
	wrapBaseID  = "wrap.base@1.0.0"
	wrapMidID   = "wrap.mid@1.0.0"
)

func wrapTestCall(key string) string {
	return fmt.Sprintf(`{"schema":1,"name":"call_only","inputs":{"n":"int64"},"steps":[{"id":"nested","use":%q,"with":{"n":{"ref":"inputs.n"}}}],"outputs":{"value":{"ref":"steps.nested"}}}`, key)
}

func wrapTestPackBytes(id, key, formula string) string {
	return fmt.Sprintf(`{"schema":1,"id":%q,"operations":{%q:%s}}`, id, key, formula)
}

func wrapTestDependency(t *testing.T, dir, name, raw string) []string {
	t.Helper()
	return []string{"--pack", wrapTestWrite(t, dir, name, raw), fmt.Sprintf("%x", sha256.Sum256([]byte(raw)))}
}

func wrapTestReviewed(t *testing.T, s al.Snapshot, source string, ordered ...[]string) *al.Plan {
	t.Helper()
	reviewLibrary := packs.New(s)
	for _, dependency := range ordered {
		raw, err := os.ReadFile(dependency[1])
		if err != nil {
			t.Fatal(err)
		}
		if err := reviewLibrary.InstallPinned(raw, dependency[2]); err != nil {
			t.Fatal(err)
		}
	}
	plan, err := reviewLibrary.Compiler().CompileJSON([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

func TestPackWrapPinnedDependenciesDeterministicAcrossSuppliedOrder(t *testing.T) {
	ctx := context.Background()
	s, calls := wrapTestRegistry(t)
	d := t.TempDir()
	base := wrapTestDependency(t, d, "base.pack", wrapTestPackBytes(wrapBaseID, wrapBaseKey, wrapTestDoc))
	mid := wrapTestDependency(t, d, "mid.pack", wrapTestPackBytes(wrapMidID, wrapMidKey, wrapTestCall(wrapBaseKey)))
	formula := wrapTestCall(wrapMidKey)
	source := wrapTestWrite(t, d, "selected.json", formula)
	reviewed := wrapTestReviewed(t, s, formula, base, mid)
	out := func(name string, supplied ...[]string) ([]byte, string) {
		t.Helper()
		path := filepath.Join(d, name)
		args := wrapTestArgs(source, wrapTestID, wrapTestOp, reviewed.Hash(), path)
		// The optional flags are accepted anywhere after the positional source.
		a := append([]string(nil), args[:2]...)
		for _, option := range supplied {
			a = append(a, option...)
		}
		a = append(a, args[2:]...)
		got, err := packWrapCommand(ctx, s, a)
		if err != nil {
			t.Fatal(err)
		}
		payload, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		pin := fmt.Sprintf("%x", sha256.Sum256(payload))
		if !reflect.DeepEqual(got, al.Inputs{"id": wrapTestID, "operation": wrapTestOp, "sha256": pin, "plan_sha256": reviewed.Hash()}) {
			t.Fatalf("unexpected receipt: %+v", got)
		}
		return payload, pin
	}
	first, pin := out("from-reverse.pack", mid, base)
	again, againPin := out("from-ordered.pack", base, mid)
	want := []byte(wrapTestPackBytes(wrapTestID, wrapTestOp, string(reviewed.Canonical())))
	if *calls != 0 || !bytes.Equal(first, again) || !bytes.Equal(first, want) || pin != againPin {
		t.Fatal("optional dependencies caused a different manifest, a handler call, or a new dependency schema")
	}
	baseRaw, err := os.ReadFile(base[1])
	if err != nil {
		t.Fatal(err)
	}
	midRaw, err := os.ReadFile(mid[1])
	if err != nil {
		t.Fatal(err)
	}
	report, consumer, err := packs.PreparePinnedInstall(s, []packs.PinnedSource{
		{Bytes: first, SHA256: pin}, {Bytes: midRaw, SHA256: mid[2]}, {Bytes: baseRaw, SHA256: base[2]},
	})
	if err != nil || !report.Ready {
		t.Fatalf("consumer did not resolve dependency order: %+v %v", report, err)
	}
	exact, exists := consumer.Lookup(wrapTestOp)
	if !exists || exact.Hash() != reviewed.Hash() || !bytes.Equal(exact.Canonical(), reviewed.Canonical()) {
		t.Fatal("consumer target differs from the independently reviewed plan")
	}
	for _, n := range []int64{math.MinInt64, math.MaxInt64} {
		params := al.Inputs{"n": n}
		original, err := reviewed.Run(ctx, params)
		if err != nil {
			t.Fatal(err)
		}
		reused, err := exact.Run(ctx, params)
		want := al.Inputs{"value": al.Inputs{"value": al.Inputs{"value": n}}}
		if err != nil || !reflect.DeepEqual(reused, original) || !reflect.DeepEqual(reused, want) {
			t.Fatalf("consumer lost exact dependency value %d: %v %v", n, reused, err)
		}
	}
	if *calls != 4 {
		t.Fatal("unexpected handler invocations")
	}
}

func TestPackWrapPinnedDependenciesFailClosedBeforePublish(t *testing.T) {
	ctx := context.Background()
	s, calls := wrapTestRegistry(t)
	d := t.TempDir()
	baseBytes := wrapTestPackBytes(wrapBaseID, wrapBaseKey, wrapTestDoc)
	base := wrapTestDependency(t, d, "base.pack", baseBytes)
	mid := wrapTestDependency(t, d, "mid.pack", wrapTestPackBytes(wrapMidID, wrapMidKey, wrapTestCall(wrapBaseKey)))
	source := wrapTestWrite(t, d, "source.json", wrapTestCall(wrapMidKey))
	reviewed := wrapTestReviewed(t, s, wrapTestCall(wrapMidKey), base, mid)
	native := wrapTestWrite(t, d, "native.json", wrapTestDoc)
	nativePlan := wrapTestReviewed(t, s, wrapTestDoc)
	out := filepath.Join(d, "absent.pack")
	changed := wrapTestDependency(t, d, "changed.pack", strings.Replace(baseBytes, `{"ref":"steps.echo"}`, `{"value":7}`, 1))
	whitespace := wrapTestDependency(t, d, "whitespace.pack", baseBytes+"\n")
	wrongRawPin := []string{"--pack", whitespace[1], base[2]}
	duplicate := wrapTestDependency(t, d, "base-copy.pack", baseBytes)
	collision := wrapTestDependency(t, d, "collision.pack", wrapTestPackBytes("fixture@1.0.0", "fixture.echo@1.0.0", wrapTestDoc))
	blocked := wrapTestDependency(t, d, "effect.pack", wrapTestPackBytes("fixture.blocked@1.0.0", "fixture.blocked.read@1.0.0",
		strings.Replace(wrapTestDoc, "fixture.echo", "fixture.read", 1)))
	// This set becomes ready only if the proposed export is introduced;
	// the reference is present in an unselected branch. It must be refused.
	bridgeFormula := fmt.Sprintf(`{"schema":1,"name":"bridge","inputs":{"n":"int64"},"steps":[{"id":"choose","use":%q,"with":{"n":{"ref":"inputs.n"},"when":{"value":true}},"control":{"op":"if","cases":{"else":%q}}}],"outputs":{"value":{"ref":"steps.choose"}}}`, wrapBaseKey, wrapTestOp)
	bridge := wrapTestDependency(t, d, "bridge.pack", wrapTestPackBytes("wrap.bridge@1.0.0", "wrap.bridge.read@1.0.0", bridgeFormula))
	missingOperand := []string{"--pack", base[1]}
	badPin := []string{"--pack", base[1], strings.Repeat("X", 64)}
	duplicateSourcePath := []string{"--pack", source, base[2]}
	var excessCount []string
	for i := range maxHubPacks {
		excessCount = append(excessCount, "--pack", filepath.Join(d, fmt.Sprintf("absent-%d.pack", i)), base[2])
	}
	var excessBytes []string
	for i := range packWrapTotalBytes / packWrapMaxBytes {
		namespace := fmt.Sprintf("wrap.large%d", i)
		jsonPack := wrapTestPackBytes(namespace+"@1.0.0", namespace+".read@1.0.0", wrapTestDoc)
		padded := jsonPack + strings.Repeat(" ", packWrapMaxBytes-len(jsonPack))
		excessBytes = append(excessBytes, wrapTestDependency(t, d, namespace+".pack", padded)...)
	}
	with := func(primary, pin string, options ...[]string) []string {
		args := wrapTestArgs(primary, wrapTestID, wrapTestOp, pin, out)
		for _, o := range options {
			args = append(args, o...)
		}
		return args
	}
	for _, tc := range []struct {
		name string
		args []string
		code al.Code
	}{
		{"omitted base", with(source, reviewed.Hash(), mid), al.Version},
		{"correctly repinned semantic drift", with(source, reviewed.Hash(), changed, mid), al.Conflict},
		{"raw whitespace drift with old pin", with(source, reviewed.Hash(), wrongRawPin, mid), al.Conflict},
		{"duplicate dependency file", with(source, reviewed.Hash(), base, mid, base), al.Invalid},
		{"same file as source and pack", with(source, reviewed.Hash(), duplicateSourcePath, base, mid), al.Invalid},
		{"duplicate pack identity in distinct files", with(source, reviewed.Hash(), base, mid, duplicate), al.Conflict},
		{"dependency collides with native", with(source, reviewed.Hash(), base, mid, collision), al.Conflict},
		{"unused incoming effect", with(source, reviewed.Hash(), base, mid, blocked), al.Denied},
		{"incoming depends on the proposed export", with(native, nativePlan.Hash(), base, bridge), al.Conflict},
		{"missing pack operand", with(source, reviewed.Hash(), base, missingOperand), al.Invalid},
		{"malformed pin", with(source, reviewed.Hash(), base, badPin), al.Invalid},
		{"no room for export at max pack count", with(source, reviewed.Hash(), excessCount), al.Limit},
		{"combined byte limit reserves output space", with(native, nativePlan.Hash(), excessBytes), al.Limit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := packWrapCommand(ctx, s, tc.args)
			if got != nil || !al.Is(err, tc.code) || *calls != 0 {
				t.Fatalf("expected %s with no receipt or execution; got %v, %v, calls=%d", tc.code, got, err, *calls)
			}
			if _, err := os.Stat(out); !os.IsNotExist(err) {
				t.Fatalf("failed dependency check wrote export: %v", err)
			}
		})
	}
}

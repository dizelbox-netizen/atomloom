package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestHubWorkspaceCompileOnlyPinned(t *testing.T) {
	var calls atomic.Int64
	var registry al.Registry
	err := registry.Register(al.Func{
		Descriptor: al.Spec{Name: "fixture.counted", Version: "1.0.0", Inputs: al.Ports{"x": al.Int}, Output: al.Int, Effect: al.Pure},
		Apply:      func(_ context.Context, in al.Inputs) (any, error) { calls.Add(1); return in["x"], nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	atoms := registry.Snapshot()
	dir := t.TempDir()
	write := func(name, text string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	const fixture = `{"schema":1,"id":"fixture@1.0.0","operations":{"fixture.entry@1.0.0":{"schema":1,"name":"entry","inputs":{"x":"int64"},"steps":[{"id":"evaluate","use":"fixture.counted@1.0.0","with":{"x":{"ref":"inputs.x"}}}],"outputs":{"answer":{"ref":"steps.evaluate"}}}}}`
	sum := sha256.Sum256([]byte(fixture))
	pack := []string{"--pack", write("pack.json", fixture), hex.EncodeToString(sum[:])}
	const operation = "fixture.entry@1.0.0"
	bare, err := hubResolvedCommand(t.Context(), atoms, operation, pack, true)
	if err != nil {
		t.Fatal(err)
	}
	formula := bare.(json.RawMessage)
	p, err := textdsl.CompileWorkflowDocument(formula, al.Compiler{Atoms: atoms})
	if err != nil {
		t.Fatal(err)
	}
	conditions := func(pin, path string) []string {
		return append(append([]string(nil), pack...), "--expect-plan", pin, "--workspace-inputs", path)
	}
	const sample = "  { \"x\" : 9223372036854775807 }\r\n"
	good := write("valid.json", sample)
	data, err := hubResolvedCommand(t.Context(), atoms, operation, conditions(p.Hash(), good), true)
	got, ok := data.(al.Inputs)
	if err != nil || !ok || len(got) != 4 || got["formula"] != string(formula) || got["inputs"] != sample ||
		got["version"] != int64(1) || got["format"] != "atomloom.studio.workspace" || calls.Load() != 0 {
		t.Fatal("bad compile-only result", err)
	}
	missing := filepath.Join(dir, "does-not-exist")
	for _, tc := range []struct {
		args   []string
		export bool
		code   al.Code
	}{
		{conditions(strings.Repeat("0", 64), missing), true, al.Conflict},
		{conditions(p.Hash(), missing), true, al.Unavailable},
		{conditions(p.Hash(), write("type.json", `{"x":"9223372036854775807"}`)), true, al.Invalid},
		{conditions(p.Hash(), write("duplicate.json", `{"x":1,"x":2}`)), true, al.Invalid},
		{conditions(p.Hash(), write("oversized.json", strings.Repeat(" ", hubWorkspaceInputsBytes+1))), true, al.Limit},
		{append(append([]string{}, pack...), "--expect-plan", p.Hash()), true, al.Invalid},
		{append(append([]string{}, pack...), "--workspace-inputs", good), true, al.Invalid},
		{conditions(p.Hash(), good), false, al.Invalid},
	} {
		value, err := hubResolvedCommand(t.Context(), atoms, operation, tc.args, tc.export)
		if value != nil || !al.Is(err, tc.code) || calls.Load() != 0 {
			t.Fatal("expected bounded preflight", err, calls.Load())
		}
	}
}

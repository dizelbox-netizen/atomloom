package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestReferenceFreezeCLI(t *testing.T) {
	ctx := context.Background()
	s := std.Registry().Snapshot()
	path := filepath.Join(t.TempDir(), "draft.json")
	src := "../../examples/reference-draft"
	args := []string{"freeze-reference-draft", filepath.Join(src, "contract.json"), filepath.Join(src, "traces.json"), filepath.Join(src, "holdout.json"), "--out", path}
	raw, e := referenceFreezeCommand(ctx, s, args)
	if e != nil {
		t.Fatal(e)
	}
	out := raw.(al.Inputs)
	pin := out["sha256"].(string)
	if out["status"] != "frozen_draft" || out["checks"] != 3 || len(pin) != 64 {
		t.Fatal(out)
	}
	if _, e := referenceFreezeCommand(ctx, s, args); !al.Is(e, al.Conflict) {
		t.Fatal(e)
	}
	fresh := filepath.Join(filepath.Dir(path), "fresh.json")
	if e = os.WriteFile(fresh, []byte(`[{"case_id":"new-id","family":"new-family","input":{"text":" hello "},"expected":{"count":5}}]`), 0600); e != nil {
		t.Fatal(e)
	}
	run := []string{"verify-reference-draft", path, pin, fresh}
	raw, e = referenceFreezeCommand(ctx, s, run)
	if e != nil || raw.(al.Inputs)["status"] != "draft" || raw.(al.Inputs)["cases"] != 1 {
		t.Fatal(raw, e)
	}
	run[3] = filepath.Join(src, "holdout.json")
	if _, e := referenceFreezeCommand(ctx, s, run); !al.Is(e, al.Conflict) {
		t.Fatal(e)
	}
	run[2], run[3] = strings.Repeat("0", 64), filepath.Join(filepath.Dir(path), "missing.json")
	if _, e := referenceFreezeCommand(ctx, s, run); !al.Is(e, al.Conflict) {
		t.Fatal(e)
	}
	run[2] = pin
	if _, e := referenceFreezeCommand(ctx, s, run); !al.Is(e, al.Unavailable) {
		t.Fatal(e)
	}
}

func TestReferenceFreezeCLISourceCases(t *testing.T) {
	src := "../../examples/reference-draft"
	dir := t.TempDir()
	write := func(file, body string) string {
		t.Helper()
		p := filepath.Join(dir, file)
		if err := os.WriteFile(p, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	sources := write("source.json", `[
{"case_id":"public-trace-1","family":"preview","input":{"text":"  source-marker  "},"expected":{"count":13}},
{"case_id":"public-trace-2","family":"index","input":{"text":"second-marker"},"expected":{"count":13}},
{"case_id":"public-trace-3","family":"search","input":{"text":"third-marker"},"expected":{"count":12}}]`)
	reused := write("reused.json", `[
{"case_id":"new-label","family":"new-group","input":{"text":"  source-marker  "},"expected":{"count":13}}]`)
	s := std.Registry().Snapshot()
	artifact := filepath.Join(dir, "artifact.json")
	args := []string{"freeze-reference-draft", filepath.Join(src, "contract.json"), filepath.Join(src, "traces.json"),
		filepath.Join(src, "holdout.json"), "--out", artifact, "--source-cases", sources}
	out, e := referenceFreezeCommand(t.Context(), s, args)
	if e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(artifact)
	if e != nil || strings.Contains(string(b), "source-marker") || strings.Contains(string(b), "third-marker") {
		t.Fatalf("unexpected artifact: %v", e)
	}
	pin := out.(al.Inputs)["sha256"].(string)
	verify := []string{"verify-reference-draft", artifact, pin, reused}
	if got, err := referenceFreezeCommand(t.Context(), s, verify); got != nil || !al.Is(err, al.Conflict) {
		t.Fatalf("relabeled source accepted: %#v %v", got, err)
	}
	verify[3] = filepath.Join(src, "fresh.json")
	if got, err := referenceFreezeCommand(t.Context(), s, verify); err != nil || got.(al.Inputs)["cases"] != 2 {
		t.Fatalf("fresh cases rejected: %#v %v", got, err)
	}
	args[6] = "--unknown"
	if _, err := referenceFreezeCommand(t.Context(), s, args); !al.Is(err, al.Invalid) {
		t.Fatalf("unknown optional flag accepted: %v", err)
	}
}

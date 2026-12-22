package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestWorkspaceJobUsesQueueAdmissionWithoutDispatch(t *testing.T) {
	var registry al.Registry
	calls := 0
	err := registry.Register(al.Func{Descriptor: al.Spec{Name: "fixture.count", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure},
		Apply: func(_ context.Context, in al.Inputs) (any, error) { calls++; return in["n"], nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	atoms := registry.Snapshot()
	const formula = `loom 1; formula export_fixture; input n: int64; let counted = fixture.count@1.0.0(n = $inputs.n); output value = $steps.counted;`
	p, err := textdsl.CompileWorkflowDocument([]byte(formula), al.Compiler{Atoms: atoms})
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "review.json")
	makeWorkspace := func(source, input string) string {
		b, e := json.Marshal(al.Inputs{"format": "atomloom.studio.workspace", "version": 1, "formula": source, "inputs": input})
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(file, b, 0600); e != nil {
			t.Fatal(e)
		}
		return fmt.Sprintf("%x", sha256.Sum256(b))
	}
	args := []string{"workspace-job", file, "--expect-workspace", makeWorkspace(formula, `{"n":9223372036854775807}`), "--expect-plan", p.Hash(), "--id", "review-fixture", "--max-attempts", "2"}
	got, err := workspaceJobCommand(t.Context(), atoms, args)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(got)
	if err != nil || !bytes.Contains(raw, []byte("9223372036854775807")) || calls != 0 {
		t.Fatal(string(raw), err, calls)
	}
	job, err := parseQueueCLIJobMode(raw, true)
	if err != nil || job.Inputs["n"] != int64(9223372036854775807) || job.Attempts != 2 {
		t.Fatal(job, err)
	}
	check := func(index int, replacement string, code al.Code) {
		t.Helper()
		original := args[index]
		args[index] = replacement
		defer func() { args[index] = original }()
		if v, e := workspaceJobCommand(t.Context(), atoms, args); v != nil || !al.Is(e, code) || calls != 0 {
			t.Fatal(v, e, calls)
		}
	}
	check(3, strings.Repeat("0", 64), al.Conflict)
	check(5, strings.Repeat("0", 64), al.Conflict)
	check(7, "wrong.id", al.Invalid)
	check(3, makeWorkspace(formula, `{"n":"bad"}`), al.Invalid)
	check(3, makeWorkspace(formula, `{"n":7,"extra":"`+strings.Repeat("x", 256<<10)+`"}`), al.Limit)
}

func TestWorkspaceJobAuthoredBundleMatchesCompileText(t *testing.T) {
	atoms := std.Registry().Snapshot()
	original, err := os.ReadFile("../../examples/two-revision-worker-replay/AtomLoom-Historical-Replay-Workspace.json")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	sourcePath := filepath.Join(root, "source.loom")
	workspacePath := filepath.Join(root, "workspace.json")
	jobPath := filepath.Join(root, "job.json")
	history := al.Inputs{}
	if err := json.Unmarshal(original, &history); err != nil {
		t.Fatal(err)
	}
	// json.Unmarshal above only reads the Workspace's string fields; we
	// never round-trip the exact sample numbers via floating point.
	const entry = `entry { loom 1; formula main; input n: int64; output value = $inputs.n; }`
	const unused = `def local.unused@1.0.0 { loom 1; formula unused; input n: int64; output result = $inputs.n; }`
	for _, tc := range []struct {
		name, source, inputs string
		definitions          int
	}{
		{"historical", history["formula"].(string), history["inputs"].(string), 2},
		{"unused", "loom bundle 1; " + unused + entry, `{"n":9223372036854775807}`, 1},
		{"empty", "loom bundle 1; " + entry, `{"n":-9223372036854775808}`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if e := os.WriteFile(sourcePath, []byte(tc.source), 0600); e != nil {
				t.Fatal(e)
			}
			compiled, e := textCommand(t.Context(), atoms, []string{"compile-text", sourcePath})
			if e != nil {
				t.Fatal(e)
			}
			portable, e := json.Marshal(compiled)
			if e != nil {
				t.Fatal(e)
			}
			bundle, ok, e := textdsl.ParseBundleDocumentJSON(portable)
			if e != nil || !ok || len(bundle.Definitions) != tc.definitions {
				t.Fatal(ok, len(bundle.Definitions), e)
			}
			p, e := bundle.Compile(al.Compiler{Atoms: atoms})
			if e != nil {
				t.Fatal(e)
			}
			export := func(formula string) (queueCheckReceipt, []byte) {
				t.Helper()
				workspace, e := json.Marshal(al.Inputs{"format": "atomloom.studio.workspace", "version": 1, "formula": formula, "inputs": tc.inputs})
				if e != nil {
					t.Fatal(e)
				}
				if e := os.WriteFile(workspacePath, workspace, 0600); e != nil {
					t.Fatal(e)
				}
				pin := fmt.Sprintf("%x", sha256.Sum256(workspace))
				v, e := workspaceJobCommand(t.Context(), atoms, []string{"workspace-job", workspacePath, "--expect-workspace", pin, "--expect-plan", p.Hash(), "--id", "same-job", "--max-attempts", "2"})
				if e != nil {
					t.Fatal(e)
				}
				job := v.(workspaceJob)
				encoded, e := json.Marshal(job)
				if e != nil || !bytes.Equal(job.Formula, portable) {
					t.Fatal("portable bytes do not match independent compile-text", e)
				}
				if e := os.WriteFile(jobPath, encoded, 0600); e != nil {
					t.Fatal(e)
				}
				bound, e := queueCheckJobCommand(t.Context(), atoms, []string{"queue-check-job", "--job", jobPath})
				if e != nil {
					t.Fatal(e)
				}
				return bound.(queueCheckReceipt), encoded
			}
			a, authored := export(tc.source)
			b, detached := export(string(portable))
			if a != b || a.PlanSHA256 != p.Hash() || !bytes.Equal(authored, detached) {
				t.Fatal("authored/portable identity mismatch", a, b)
			}
		})
	}
}

func TestWorkspaceJobAuthoredBundleRefusesEffectAndExpandedLimit(t *testing.T) {
	registry := std.Registry()
	if err := registry.Register(al.Func{Descriptor: al.Spec{
		Name: "fixture.read", Version: "1.0.0", Inputs: al.Ports{}, Output: al.String,
		Effect: al.Read, Capabilities: []string{"fixture.read"},
	}, Apply: func(context.Context, al.Inputs) (any, error) {
		t.Fatal("effect executed")
		return nil, nil
	}}); err != nil {
		t.Fatal(err)
	}
	atoms := registry.Snapshot()
	file := filepath.Join(t.TempDir(), "workspace.json")
	check := func(source, pin string, code al.Code) {
		t.Helper()
		b, e := json.Marshal(al.Inputs{"format": "atomloom.studio.workspace", "version": 1, "formula": source, "inputs": `{"n":1}`})
		if e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(file, b, 0600); e != nil {
			t.Fatal(e)
		}
		rawPin := fmt.Sprintf("%x", sha256.Sum256(b))
		v, e := workspaceJobCommand(t.Context(), atoms, []string{"workspace-job", file, "--expect-workspace", rawPin, "--expect-plan", pin, "--id", "review", "--max-attempts", "1"})
		if v != nil || !al.Is(e, code) {
			t.Fatal(v, e)
		}
	}
	const entry = `entry { loom 1; formula main; input n: int64; output value = $inputs.n; }`
	check(`loom bundle 1; def local.unused@1.0.0 {
		loom 1; formula denied; let x = fixture.read@1.0.0(); output result = $steps.x;
	}`+entry, strings.Repeat("0", 64), al.Denied)

	// HTML-escaped JSON text is significantly larger than the authored
	// source: compile-only export does not bypass queue's document cap.
	source := `loom bundle 1; def local.unused@1.0.0 {
		loom 1; formula expanded; let x = text.trim@1.0.0(text = "` + strings.Repeat("<", 45<<10) + `"); output result = $steps.x;
	}` + entry
	expanded, e := textdsl.CompileWorkflowDocument([]byte(source), al.Compiler{Atoms: atoms})
	if e != nil {
		t.Fatal(e)
	}
	check(source, expanded.Hash(), al.Limit)
}

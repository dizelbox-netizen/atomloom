package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestRepairAtomCLIRejectsMalformedRequests(t *testing.T) {
	s := std.Registry().Snapshot()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	pin := strings.Repeat("e", 64)
	args := []string{"repair-atom", "spec", "validation", "formula", "--expect-spec", pin, "--expect-file", pin, "--expect-incumbent", pin, "--out", "artifact"}
	if result, err := repairAtomCommand(ctx, s, args); result != nil || !al.Is(err, al.Canceled) {
		t.Fatal(result, err)
	}
	check := func(argv []string) {
		t.Helper()
		if result, err := repairAtomCommand(t.Context(), s, argv); result != nil || !al.Is(err, al.Invalid) {
			t.Fatal(argv, result, err)
		}
	}
	check(nil)
	check(args[:len(args)-1])
	check(append(slices.Clone(args), "--holdout", "unseen.json"))
	for i, invalid := range []string{"other", "", "--holdout", "file\x00", "--spec", strings.ToUpper(pin), "--expect-spec", "short", "--plan", pin + "0", "--publish", "--out"} {
		argv := slices.Clone(args)
		argv[i] = invalid
		check(argv)
	}
}

func TestRepairAtomBuiltCLI(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and executes the standalone CLI")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	dir := t.TempDir()
	binary := filepath.Join(dir, "atomloom")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	build := exec.CommandContext(ctx, filepath.Join(runtime.GOROOT(), "bin", "go"), "build", "-p=1", "-buildvcs=false", "-mod=readonly", "-o", binary, ".")
	build.Env = append(os.Environ(), "GOENV=off", "GOWORK=off", "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local",
		"GOFLAGS=", "GOAUTH=off", "GOPRIVATE=", "GONOPROXY=none", "GONOSUMDB=none", "GOVCS=*:off", "GOMAXPROCS=2")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("offline CLI build failed: %v\n%s", err, out)
	}
	examples, err := filepath.Abs("../../examples/experiment-hypotheses")
	if err != nil {
		t.Fatal(err)
	}
	fixture := func(name string) string { return filepath.Join(examples, name+".json") }
	read := func(name string) []byte {
		t.Helper()
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	write := func(name string, data []byte) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	pin := func(name string) string { return fmt.Sprintf("%x", sha256.Sum256(read(name))) }
	call := func(code al.Code, argv ...string) []byte {
		t.Helper()
		cmd := exec.CommandContext(ctx, binary, argv...)
		cmd.Dir = dir
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		if code != "" {
			var problem struct {
				Code al.Code `json:"code"`
			}
			if err == nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 1 || stdout.Len() != 0 ||
				json.Unmarshal(stderr.Bytes(), &problem) != nil || problem.Code != code {
				t.Fatalf("%s should reject with %s, got %v, stdout %s, stderr %s", argv[0], code, err, stdout.Bytes(), stderr.Bytes())
			}
			return nil
		}
		if err != nil || stderr.Len() != 0 || !json.Valid(stdout.Bytes()) {
			t.Fatalf("%s: %v, %s, %s", argv[0], err, stdout.Bytes(), stderr.Bytes())
		}
		return stdout.Bytes()
	}
	plan := func(path string) string {
		t.Helper()
		var result struct{ Hash string }
		if err := json.Unmarshal(call("", "validate", path), &result); err != nil || !formulaPin(result.Hash) {
			t.Fatal(err, result)
		}
		return result.Hash
	}
	// A typed multiplication by one compiles but misses the expected increment.
	original := read(fixture("add-one.loom"))
	broken := bytes.Replace(original, []byte("integer.add@"), []byte("integer.multiply@"), 1)
	source := write("wrong.json", broken)
	sourcePin, planPin := pin(source), plan(source)
	spec := fixture("spec-pass")
	history := fixture("validation")
	artifact := filepath.Join(dir, "experiment.json")
	args := []string{"repair-atom", spec, history, source, "--expect-spec", pin(spec),
		"--expect-file", sourcePin, "--expect-incumbent", planPin, "--out", artifact}
	for _, index := range []int{5, 7, 9} {
		bad := slices.Clone(args)
		bad[index] = strings.Repeat("0", 64)
		call(al.Conflict, bad...)
	}
	stale := slices.Clone(args)
	stale[2] = write("stale.json", append(read(history), ' '))
	call(al.Conflict, stale...)
	extra := slices.Clone(args)
	extra[1] = write("extra.json", bytes.Replace(read(spec), []byte(`"schema": 1`), []byte(`"schema": 1, "publish": true`), 1))
	extra[5] = pin(extra[1])
	call(al.Invalid, extra...)
	blocked := slices.Clone(args)
	blocked[11] = source
	call(al.Conflict, blocked...)
	if !bytes.Equal(read(source), broken) {
		t.Fatal("repair replaced the input")
	}

	for _, src := range []string{fixture("add-one.loom"), fixture("double.loom")} {
		skip := slices.Clone(args)
		skip[3], skip[7], skip[9] = src, pin(src), plan(src)
		var got struct{ Report lab.AtomRepairReport }
		expected := "healthy"
		if src == fixture("double.loom") {
			expected = "no_repair"
		}
		if err := json.Unmarshal(call("", skip...), &got); err != nil || got.Report.Status != expected || got.Report.Document != nil || got.Report.ArtifactSHA256 != "" {
			t.Fatal(err, got)
		}
	}
	if _, err := os.Lstat(artifact); !os.IsNotExist(err) {
		t.Fatal("unexpected output after rejection or abstention", err)
	}
	var proposal []byte
	for _, kind := range []string{"pass", "shift"} {
		cfg := fixture("spec-" + kind)
		freeze := filepath.Join(dir, kind+".json")
		search := slices.Clone(args)
		search[1], search[5], search[11] = cfg, pin(cfg), freeze
		var result struct {
			Schema int
			Report lab.AtomRepairReport
		}
		raw := call("", search...)
		if err := json.Unmarshal(raw, &result); err != nil {
			t.Fatal(err)
		}
		r := result.Report
		if result.Schema != 1 || r.Status != "review_only" || r.Incumbent.PlanSHA256 != planPin ||
			r.Incumbent.Wrong != 3 || len(r.Trials) != 1 || r.Trials[0].Score.Correct != 3 ||
			r.Trials[0].Step != "calibrated" || r.Trials[0].To != "integer.add@1.0.0" ||
			r.ArtifactSHA256 != pin(freeze) || bytes.Contains(raw, []byte("validation-0")) {
			t.Fatal(result)
		}
		if proposal != nil && !bytes.Equal(proposal, r.Document) {
			t.Fatal("holdout changed the proposal")
		}
		proposal = r.Document
		editable := write("draft.json", r.Document)
		if plan(editable) != r.Trials[0].Score.PlanSHA256 || plan(editable) != plan(fixture("add-one.loom")) {
			t.Fatal("editable proposal differs from the selected plan")
		}
		input := write("input.json", []byte(`{"n":10}`))
		if strings.TrimSpace(string(call("", "run", editable, "--input", input))) != `{"result":11}` {
			t.Fatal("proposal did not execute")
		}
		// Local edits must not affect the frozen holdout evaluation.
		write("draft.json", broken)
		call(al.Conflict, search...)
		if pin(freeze) != r.ArtifactSHA256 || !bytes.Equal(read(source), broken) {
			t.Fatal("overwrote protected files")
		}
		held := fixture("holdout-" + kind)
		call(al.Conflict, "experiment-verify", freeze, strings.Repeat("0", 64), held)
		var ev lab.ExperimentEvaluation
		if err := json.Unmarshal(call("", "experiment-verify", freeze, r.ArtifactSHA256, held), &ev); err != nil {
			t.Fatal(err)
		}
		if ev.PlanSHA256 != r.Trials[0].Score.PlanSHA256 || ev.Winner != r.Winner || ev.Cases != 3 ||
			(kind == "pass" && (ev.Status != "passed" || ev.Correct != 3)) ||
			(kind == "shift" && (ev.Status != "not_passed" || ev.Correct != 1)) {
			t.Fatal(ev)
		}
		t.Logf("%s: %s → %s at %s; historically %d/%d; holdout %s %d/%d",
			kind, r.Trials[0].From, r.Trials[0].To, r.Trials[0].Step,
			r.Trials[0].Score.Correct, r.Cases, ev.Status, ev.Correct, ev.Cases)
	}

	// Both input formats must freeze the identical candidate under this contract.
	text := write("wrong.loom", []byte(`loom 1; formula add-one; input n: int64;
        let calibrated = integer.multiply@1.0.0(left = $inputs.n, right = 1);
        output result = $steps.calibrated;`))
	compiled := write("compiled.json", call("", "compile-text", text))
	if plan(compiled) != planPin {
		t.Fatal("different compiled source")
	}
	fromText := slices.Clone(args)
	fromText[3], fromText[7] = text, pin(text)
	call("", fromText...)
	if !bytes.Equal(read(artifact), read(filepath.Join(dir, "pass.json"))) {
		t.Fatal("format changed frozen evidence")
	}
}

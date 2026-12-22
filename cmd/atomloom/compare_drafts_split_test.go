package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestCompareDraftsSplitPinnedCLI(t *testing.T) {
	var r al.Registry
	var calls atomic.Int64
	for _, name := range []string{"older", "newer"} {
		if err := r.Register(al.Func{Descriptor: al.Spec{Name: "fixture." + name, Version: "1.0.0", Inputs: al.Ports{"x": al.Int}, Output: al.Int, Effect: al.Pure}, Apply: func(_ context.Context, in al.Inputs) (any, error) {
			calls.Add(1)
			x := in["x"].(int64)
			if name == "newer" {
				x++
			}
			return x, nil
		}}); err != nil {
			t.Fatal(err)
		}
	}
	s := r.Snapshot()
	dir := t.TempDir()
	write := func(name, text string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	pin := func(text string) string {
		sum := sha256.Sum256([]byte(text))
		return hex.EncodeToString(sum[:])
	}
	doc := func(name string) string {
		return `{"schema":1,"name":"split","inputs":{"x":"int64"},"steps":[{"id":"s","use":"fixture.` + name + `@1.0.0","with":{"x":{"ref":"inputs.x"}}}],"outputs":{"y":{"ref":"steps.s"}}}`
	}
	plan := func(raw string) string {
		t.Helper()
		f, err := al.Parse([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		p, err := al.Compile(s, f)
		if err != nil {
			t.Fatal(err)
		}
		return p.Hash()
	}
	contract := `{"description":"paired split","inputs":{"x":"int64"},"outputs":{"y":"int64"},"allow":["fixture.older@1.0.0","fixture.newer@1.0.0"]}`
	regression := `[{"case_id":"before","family":"baseline","input":{"x":0},"expected":{"y":0}}]`
	fresh := `[{"case_id":"later","family":"holdout","input":{"x":5},"expected":{"y":6}}]`
	old, next := doc("older"), doc("newer")
	args := []string{"compare-drafts-split", write("contract.json", contract), write("old.json", old), write("new.json", next),
		write("regression.json", regression), write("fresh.json", fresh), "--expect-incumbent", plan(old), "--expect-candidate", plan(next),
		"--expect-contract", pin(contract), "--expect-regression", pin(regression), "--expect-fresh", pin(fresh)}
	edit := func(i int, value string) []string {
		updated := slices.Clone(args)
		updated[i] = value
		return updated
	}
	swapped := slices.Clone(args)
	swapped[4], swapped[5] = swapped[5], swapped[4]
	relabelled := strings.ReplaceAll(fresh, `"x":5`, `"x":0`)
	replayed := edit(5, write("relabelled.json", relabelled))
	replayed[15] = pin(relabelled)
	badPath := edit(1, filepath.Join(dir, "missing"))
	badPath[5] = "-"
	badFlag := edit(1, filepath.Join(dir, "missing"))
	badFlag[6] = "--wrong"
	for _, tc := range []struct {
		name string
		args []string
		code al.Code
	}{
		{"stale candidate", edit(9, plan(old)), al.Conflict},
		{"stale incumbent", edit(7, plan(next)), al.Conflict},
		{"changed contract bytes", edit(1, write("changed-contract.json", contract+"\n")), al.Conflict},
		{"changed regression bytes", edit(4, write("changed-regression.json", regression+"\n")), al.Conflict},
		{"changed fresh bytes", edit(5, write("changed-fresh.json", fresh+"\n")), al.Conflict},
		{"swapped suites", swapped, al.Conflict},
		{"repinned relabelled overlapping input", replayed, al.Conflict},
		{"bad path before reading absent contract", badPath, al.Invalid},
		{"malformed flags before reading", badFlag, al.Invalid},
		{"duplicate flag", edit(14, "--expect-regression"), al.Invalid},
		{"incomplete pins", args[:14], al.Invalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := compareDraftsSplitCommand(context.Background(), s, tc.args)
			if result != nil || !al.Is(err, tc.code) || calls.Load() != 0 {
				t.Fatalf("unexpected report/error/dispatch: %v %v %d", result, err, calls.Load())
			}
		})
	}
	var expected any
	for _, size := range []int{8, 10, 16} {
		before := calls.Load()
		result, err := compareDraftsSplitCommand(context.Background(), s, args[:size])
		if err != nil || calls.Load()-before != 4 || result == nil {
			t.Fatalf("comparison %d returned %v %v", size, result, err)
		}
		if size == 8 {
			expected = result
		} else if !reflect.DeepEqual(result, expected) {
			t.Fatalf("comparison %d changed legacy report", size)
		}
	}
}

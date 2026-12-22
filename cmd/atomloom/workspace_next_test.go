package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestWorkspaceNextCompileOnly(t *testing.T) {
	const source = "loom 1;\r\n# exact authored text — keep\r\nformula carry;\r\n" +
		"input previous: records; input current: records; input tag: string;\r\n" +
		"let selected = fixture.carry@1.0.0(rows=$inputs.current);\r\n" +
		"output next_snapshot=$steps.selected; output note=$inputs.tag;\r\n"
	const input = `{"previous":[{"id":"old"}],"current":[{"id":"fresh","n":-9223372036854775808}],"tag":"kept"}`
	const result = `{"next_snapshot":[{"id":"new","n":9223372036854775807}],"note":"not carried"}`
	var registry al.Registry
	calls := 0
	for _, effect := range []al.Effect{al.Pure, al.Read} {
		spec := al.Spec{Name: "fixture.carry", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records},
			Output: al.Records, Effect: effect}
		if effect == al.Read {
			spec.Name = "fixture.read"
			spec.Capabilities = []string{"fixture"}
		}
		err := registry.Register(al.Func{Descriptor: spec, Apply: func(_ context.Context, in al.Inputs) (any, error) {
			calls++
			return in["rows"], nil
		}})
		if err != nil {
			t.Fatal(err)
		}
	}
	atoms := registry.Snapshot()
	compile := func(s string, allow map[al.Effect]bool) string {
		t.Helper()
		plan, err := textdsl.CompileWorkflowDocument([]byte(s), al.Compiler{Atoms: atoms, Allow: allow})
		if err != nil {
			t.Fatal(err)
		}
		return plan.Hash()
	}
	dir := t.TempDir()
	workspace := filepath.Join(dir, "next.json")
	resultFile := filepath.Join(dir, "result.json")
	put := func(path, raw string) string {
		t.Helper()
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("%x", sha256.Sum256([]byte(raw)))
	}
	makeWorkspace := func(formula, input string) string {
		t.Helper()
		out, err := json.Marshal(al.Inputs{"format": "atomloom.studio.workspace",
			"version": 1, "formula": formula, "inputs": input})
		if err != nil {
			t.Fatal(err)
		}
		return put(workspace, string(out))
	}
	plan := compile(source, nil)
	args := []string{"workspace-next", workspace, "--expect-workspace", makeWorkspace(source, input),
		"--expect-plan", plan, "--result", resultFile, "--expect-result", put(resultFile, result),
		"--output", "next_snapshot", "--input", "previous"}
	read := func(path string) []byte {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	beforeWorkspace, beforeResult := read(workspace), read(resultFile)
	got, err := workspaceNextCommand(t.Context(), atoms, args)
	if err != nil || calls != 0 {
		t.Fatal(err, calls)
	}
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	carried := filepath.Join(dir, "carried.json")
	newPin := put(carried, string(raw))
	formula, sample, err := loadStudioWorkspace(carried, newPin)
	if err != nil || formula != source {
		t.Fatal("authored bytes changed", err)
	}
	actual, err := decodeStudioWorkspaceInputs(sample)
	expected, _ := decodeStudioWorkspaceInputs(`{"previous":[{"id":"new","n":9223372036854775807}],"current":[{"id":"fresh","n":-9223372036854775808}],"tag":"kept"}`)
	if err != nil || !reflect.DeepEqual(actual, expected) || !bytes.Equal(read(workspace), beforeWorkspace) ||
		!bytes.Equal(read(resultFile), beforeResult) {
		t.Fatal("wrong carry, unrelated values changed, or source modified", err)
	}
	if _, err := studioWorkspaceCommand(t.Context(), atoms,
		[]string{"check-workspace", carried, "--expect-workspace", newPin}); err != nil || calls != 0 {
		t.Fatal("returned Workspace failed ordinary preflight", err, calls)
	}

	reject := func(a []string, code al.Code) {
		t.Helper()
		if v, e := workspaceNextCommand(t.Context(), atoms, a); v != nil || !al.Is(e, code) || calls != 0 {
			t.Fatal(v, e, calls)
		}
	}
	for _, index := range []int{3, 5, 9} {
		bad := append([]string(nil), args...)
		bad[index] = strings.Repeat("0", 64)
		reject(bad, al.Conflict)
	}
	for _, ports := range [][2]string{{"next_snapshot", "tag"}, {"note", "tag"}, {"unknown", "previous"}} {
		bad := append([]string(nil), args...)
		bad[11], bad[13] = ports[0], ports[1]
		reject(bad, al.Invalid)
	}
	reject(append(args, "--extra"), al.Invalid)
	for _, index := range []int{1, 7} {
		bad := append([]string(nil), args...)
		bad[index] = "-"
		reject(bad, al.Invalid)
	}
	absent := filepath.Join(dir, "never-created.json")
	if _, err := os.Lstat(absent); !os.IsNotExist(err) {
		t.Fatal("result fixture must not exist", err)
	}
	stale := append([]string(nil), args...)
	stale[5], stale[7] = strings.Repeat("0", 64), absent
	reject(stale, al.Conflict)
	for _, raw := range []string{
		`{"next_snapshot":[]}`,
		`{"next_snapshot":[],"note":7}`,
		`{"next_snapshot":[],"note":"ok","extra":"x"}`,
		`{"next_snapshot":[],"next_snapshot":[],"note":"ok"}`,
		`{"next_snapshot":[null],"note":"ok"}`,
		`{"next_snapshot":[{"n":9223372036854775808}],"note":"ok"}`,
		result + " " + result,
	} {
		bad := append([]string(nil), args...)
		bad[9] = put(resultFile, raw)
		reject(bad, al.Invalid)
	}
	large := append([]string(nil), args...)
	large[9] = put(resultFile, `{"next_snapshot":[{"v":"`+strings.Repeat("x", 512<<10)+`"}],"note":"ok"}`)
	reject(large, al.Limit)
	incomplete := append([]string(nil), args...)
	incomplete[3] = makeWorkspace(source, `{"current":[],"tag":"ok"}`)
	incomplete[9] = put(resultFile, result)
	reject(incomplete, al.Invalid)
	impure := append([]string(nil), args...)
	readSource := strings.Replace(source, "fixture.carry@", "fixture.read@", 1)
	impure[3] = makeWorkspace(readSource, input)
	impure[5] = compile(readSource, map[al.Effect]bool{al.Read: true})
	impure[7] = absent
	impure[9] = put(resultFile, result)
	reject(impure, al.Denied)
}

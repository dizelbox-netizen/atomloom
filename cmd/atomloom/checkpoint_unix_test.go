//go:build darwin || linux || freebsd

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestCheckpointCLILocalStoreAndFences(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	store := filepath.Join(root, "state")
	statePath := filepath.Join(store, "state.json")
	registry := &al.Registry{}
	invoked := 0
	for _, effect := range []al.Effect{al.Pure, al.Read} {
		name := "fixture.step"
		var caps []string
		if effect == al.Read {
			name, caps = "fixture.read", []string{"fixture.read"}
		}
		if err := registry.Register(al.Func{
			Descriptor: al.Spec{Name: name, Version: "1.0.0", Effect: effect, Capabilities: caps, Inputs: al.Ports{"n": al.Int}, Output: al.Int},
			Apply: func(_ context.Context, in al.Inputs) (any, error) {
				invoked++
				return in["n"], nil
			},
		}); err != nil {
			t.Fatal(err)
		}
	}
	s := registry.Snapshot()
	put := func(name string, content []byte) string {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.WriteFile(path, content, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	mkPlan := func(name, last string) (string, string) {
		t.Helper()
		p := al.New(name, al.Ports{"n": al.Int})
		p.Steps = append(p.Steps, al.Step{ID: "first", Use: "fixture.step@1.0.0", With: map[string]al.Expr{"n": al.Ref("inputs.n")}},
			al.Step{ID: "second", Use: last, With: map[string]al.Expr{"n": al.Ref("steps.first")}})
		p.Outputs["result"] = al.Ref("steps.second")
		plan, err := (al.Compiler{Atoms: s, Allow: map[al.Effect]bool{al.Read: true}}).Compile(p)
		if err != nil {
			t.Fatal(err)
		}
		return put(name+".json", plan.Canonical()), plan.Hash()
	}
	plan, hash := mkPlan("normal", "fixture.step@1.0.0")
	drift, driftHash := mkPlan("different", "fixture.step@1.0.0")
	impure, impureHash := mkPlan("impure", "fixture.read@1.0.0")
	input := put("input.json", []byte(`{"n":9223372036854775807}`))
	typeErr := put("wrong-type.json", []byte(`{"n":"9223372036854775807"}`))
	const id = "scratch-reference"
	common := []string{"--store", store, "--id", id}
	mutate := func(cmd, src, pin string, rest ...string) []string {
		return append(append([]string{cmd, src, "--expect-plan", pin}, common...), rest...)
	}
	start := func(src, pin, input, steps string) []string {
		return mutate("checkpoint-start", src, pin, "--input", input, "--steps", steps,
			"--bytes", "16384", "--retries", "2", "--timeout-ms", "5000")
	}
	advance := func(src, pin, rev string) []string {
		return mutate("checkpoint-advance", src, pin, "--revision", rev)
	}
	call := func(args []string, code al.Code) any {
		t.Helper()
		out, err := checkpointCommand(ctx, s, args)
		if code != "" {
			if out != nil || !al.Is(err, code) {
				t.Fatalf("%s: %v %v, expected %q", args[0], out, err, code)
			}
		} else if err != nil {
			t.Fatalf("%s: %v", args[0], err)
		}
		return out
	}
	status, result := append([]string{"checkpoint-status"}, common...), append([]string{"checkpoint-result"}, common...)
	pinned := func(pin, revision string) []string {
		return append(append([]string{"checkpoint-result-pinned"}, common...), "--expect-plan", pin, "--expect-revision", revision)
	}

	wrong := fmt.Sprintf("%x", sha256.Sum256([]byte("other reviewed plan")))
	call(start(plan, wrong, input, "10"), al.Conflict)
	call(start(plan, hash, typeErr, "10"), al.Invalid)
	call(start(plan, hash, input, "100001"), al.Limit)
	call(start(plan, hash, input, "010"), al.Invalid)
	for _, n := range []string{"0", "-1", "01", "1.5"} {
		call(append(start(plan, hash, input, "10"), "--workers", n), al.Invalid)
	}
	call(append(start(plan, hash, input, "10"), "--workers", "129"), al.Limit)
	call(append(start(plan, hash, input, "10"), "--workers", "2", "--workers", "3"), al.Invalid)
	call(start(impure, impureHash, input, "10"), al.Denied)
	call(advance(plan, hash, "1"), al.Unavailable)
	call(status, al.Unavailable)
	call(result, al.Unavailable)
	call(pinned(hash, "1"), al.Unavailable)
	for _, rev := range []string{"0", "01", "-1", "18446744073709551616"} {
		code := al.Invalid
		if rev == "18446744073709551616" {
			code = al.Limit
		}
		call(pinned(hash, rev), code)
	}
	call(append(pinned(hash, "1"), "--revision", "1"), al.Invalid)
	call(pinned("not-a-pin", "1"), al.Invalid)

	if _, err := os.Stat(store); !os.IsNotExist(err) || invoked != 0 {
		t.Fatalf("invalid start or open changed disk/execution: %v / %d calls", err, invoked)
	}
	read := func() []byte {
		t.Helper()
		raw, err := os.ReadFile(statePath)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	want := process.PrefixStatus{ID: id, PlanSHA256: hash, Revision: 1, Total: 2}
	if got := call(start(plan, hash, input, "10"), ""); got != want || invoked != 0 {
		t.Fatalf("start: %+v / %d calls", got, invoked)
	}
	before := read()
	call(append(advance(plan, hash, "1"), "--workers", "2"), al.Invalid)
	call(start(plan, hash, input, "10"), al.Conflict)
	call(advance(plan, wrong, "1"), al.Conflict)
	call(advance(drift, driftHash, "1"), al.Version)
	call(advance(plan, hash, "2"), al.Conflict)
	call(result, al.Unavailable)
	if !bytes.Equal(before, read()) || invoked != 0 {
		t.Fatal("rejected commands advanced or rewrote store")
	}
	if err := os.Remove(input); err != nil {
		t.Fatal(err)
	}
	want.Revision, want.Completed = 2, 1
	if got := call(advance(plan, hash, "1"), ""); got != want || invoked != 1 {
		t.Fatalf("first advance: %+v / %d calls", got, invoked)
	}
	before = read()
	db, err := al.OpenExistingFileStore(store)
	if err != nil {
		t.Fatal(err)
	}
	if got := call(status, ""); got != want {
		t.Fatalf("status under writer lock: %+v", got)
	} else if b, err := json.Marshal(got); err != nil || bytes.Contains(b, []byte("9223372036854775807")) {
		t.Fatalf("invalid or leaky status: %s %v", b, err)
	}
	call(result, al.Unavailable)
	call(pinned(hash, "2"), al.Unavailable)
	call(pinned(hash, "1"), al.Conflict)
	call(advance(plan, hash, "2"), al.Conflict)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, read()) || invoked != 1 {
		t.Fatal("locked read or refused advance changed state")
	}
	want.Revision, want.Completed, want.Done = 3, 2, true
	if got := call(advance(plan, hash, "2"), ""); got != want || invoked != 2 {
		t.Fatalf("final advance: %+v / %d calls", got, invoked)
	}
	before = read()
	db, err = al.OpenExistingFileStore(store)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if got := call(result, ""); !reflect.DeepEqual(got, al.Inputs{"result": int64(math.MaxInt64)}) {
		t.Fatalf("locked final result: %#v", got)
	}
	stat, err := os.Stat(statePath)
	if err != nil {
		t.Fatal(err)
	}
	expected := process.PinnedPrefixResult{PrefixStatus: want, Result: al.Inputs{"result": int64(math.MaxInt64)}}
	if got := call(pinned(hash, "3"), ""); !reflect.DeepEqual(got, expected) {
		t.Fatal(got)
	}
	call(pinned(wrong, "3"), al.Conflict)
	call(pinned(hash, "2"), al.Conflict)
	after, err := os.Stat(statePath)
	if err != nil || stat.ModTime() != after.ModTime() {
		t.Fatal("store mtime changed", err)
	}
	if !bytes.Equal(before, read()) || invoked != 2 {
		t.Fatal("explicit result retrieval changed state")
	}
}

func TestCheckpointBundleSurvivesFormatChange(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store := filepath.Join(dir, "state")
	puts := func(name string, data []byte) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	r := new(al.Registry)
	calls := 0
	err := r.Register(al.Func{
		Descriptor: al.Spec{Name: "fixture.record", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure},
		Apply:      func(_ context.Context, in al.Inputs) (any, error) { calls++; return in["n"], nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	s := r.Snapshot()
	c := al.Compiler{Atoms: s}
	source := `loom bundle 1;
def fixture.nested@1.0.0 {
loom 1;
formula nested;
input n: int64;
let read = fixture.record@1.0.0(n = $inputs.n);
output value = $steps.read;
}
entry {
loom 1;
formula prefix;
input n: int64;
let first = fixture.record@1.0.0(n = $inputs.n);
let nested = fixture.nested@1.0.0(n = $steps.first);
output result = $steps.nested;
}`
	p, err := textdsl.CompileWorkflowDocument([]byte(source), c)
	if err != nil {
		t.Fatal(err)
	}
	document, err := p.PortableJSON()
	if err != nil {
		t.Fatal(err)
	}
	loom := puts("pure.loom", []byte(source))
	portable := puts("portable.json", document)
	input := puts("input.json", []byte(`{"n":-9223372036854775808}`))
	changed := strings.Replace(source, `let read = fixture.record@1.0.0(n = $inputs.n);`, `let read = fixture.record@1.0.0(n = 0);`, 1)
	drift := puts("drift.loom", []byte(changed))
	driftPlan, err := textdsl.CompileWorkflowDocument([]byte(changed), c)
	if err != nil {
		t.Fatal(err)
	}
	const id = "portable-checkpoint"
	common := []string{"--store", store, "--id", id}
	call := func(cmd string, code al.Code, args ...string) any {
		t.Helper()
		argv := append(append([]string{cmd}, args...), common...)
		out, err := checkpointCommand(ctx, s, argv)
		if code != "" {
			if out != nil || !al.Is(err, code) {
				t.Fatalf("%s rejected with %v, want %q", cmd, err, code)
			}
		} else if err != nil {
			t.Fatalf("%s: %v", cmd, err)
		}
		return out
	}
	start := call("checkpoint-start", "", loom, "--expect-plan", p.Hash(), "--input", input,
		"--steps", "15", "--bytes", "16384", "--retries", "2", "--timeout-ms", "2000", "--workers", "2").(process.PrefixStatus)
	if state, err := readEventStore(store); err != nil || !bytes.Contains(state.Data["prefix-checkpoint/v1/"+id], []byte(`"workers":2`)) {
		t.Fatalf("worker budget not persisted: %v", err)
	}
	if start.Revision != 1 || calls != 0 {
		t.Fatalf("start %v / calls %d", start, calls)
	}
	first := call("checkpoint-advance", "", loom, "--expect-plan", p.Hash(), "--revision", "1").(process.PrefixStatus)
	if first.Revision != 2 || first.Completed != 1 || calls != 1 {
		t.Fatalf("prefix %v / calls %d", first, calls)
	}
	if err := os.Remove(input); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(loom); err != nil {
		t.Fatal(err)
	}
	call("checkpoint-advance", al.Version, drift, "--expect-plan", driftPlan.Hash(), "--revision", "2")
	if v := call("checkpoint-status", ""); v != first || calls != 1 {
		t.Fatalf("rejected update changed prefix: %v / %d", v, calls)
	}
	last := call("checkpoint-advance", "", portable, "--expect-plan", p.Hash(), "--revision", "2").(process.PrefixStatus)
	if !last.Done || last.Revision != 3 || calls != 2 {
		t.Fatalf("finish %v / calls %d", last, calls)
	}
	want := al.Inputs{"result": al.Inputs{"value": int64(math.MinInt64)}}
	if v := call("checkpoint-result", ""); !reflect.DeepEqual(v, want) {
		t.Fatalf("result %#v", v)
	}
}

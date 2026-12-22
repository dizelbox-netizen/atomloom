//go:build darwin || linux || freebsd

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/packs"
	"github.com/dizelbox-netizen/atomloom/std"
)

const propertyWorkflowTestOp = "regional.catalog.import_csv@1.0.0"

func propertyWorkflowFixture(t *testing.T, name string) al.Inputs {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "examples", "listing-csv-workflow", name))
	if err != nil {
		t.Fatal(err)
	}
	v, err := al.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	return v.(al.Inputs)
}

func propertyWorkflowTestPack(t *testing.T, s al.Snapshot, dir, file string, doc al.Inputs) (string, string, string) {
	t.Helper()
	path := propertyTestWrite(t, filepath.Join(dir, file), al.Inputs{
		"schema": 1, "id": "regional.catalog@1.0.0",
		"operations": al.Inputs{propertyWorkflowTestOp: doc},
	})
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	pin := appShadowSHA(raw)
	lib := packs.New(s)
	if err := lib.InstallPinned(raw, pin); err != nil {
		t.Fatal(err)
	}
	p, ok := lib.Lookup(propertyWorkflowTestOp)
	if !ok {
		t.Fatal("fixture operation not found")
	}
	return path, pin, p.Hash()
}

func propertyWorkflowTestArgs(dir, pack, packPin, planPin, input string) []string {
	return []string{"property-import", "--store", dir, "--workflow", pack, packPin,
		"--operation", propertyWorkflowTestOp, "--expect-plan", planPin, "--input", input}
}

func propertyWorkflowTestStock(t *testing.T, calls *atomic.Int64) al.Snapshot {
	t.Helper()
	s := std.Registry().Snapshot()
	c := al.Compiler{Atoms: s}
	var r al.Registry
	for _, key := range []string{propertyWorkflowHeader, propertyWorkflowTyped, propertyWorkflowScan, propertyRegistryAtom} {
		spec, ok := s.Lookup(key)
		if !ok {
			t.Fatal(key)
		}
		if err := r.Register(al.Func{Descriptor: spec, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			calls.Add(1)
			return c.Invoke(ctx, key, in, al.Limits{})
		}}); err != nil {
			t.Fatal(err)
		}
	}
	return r.Snapshot()
}

func propertyWorkflowInputs(t *testing.T) (al.Inputs, al.Inputs) {
	t.Helper()
	update := propertyWorkflowFixture(t, "input.json")
	delete(update, "previous")
	initial := al.Inputs{
		"source": update["source"], "scope": update["scope"], "captured_at": int64(100), "complete": true,
		"csv": "external_id,title,currency,price_minor,status,photo_ref,listing_ref\r\n" +
			"A,Учебная карточка A,RUB,500000,active,,\r\nB,Учебная карточка B,RUB,900000,active,,\r\n",
	}
	return initial, update
}

func TestPropertyWorkflowRunsAuthoredCSVExactlyOnceAndCommitsReceipt(t *testing.T) {
	var calls atomic.Int64
	s := propertyWorkflowTestStock(t, &calls)
	ctx := context.Background()
	root := t.TempDir()
	dir := filepath.Join(root, "registry")
	pack, packPin, planPin := propertyWorkflowTestPack(t, s, root, "workflow.pack.json", propertyWorkflowFixture(t, "flow.loom.json"))
	initial, update := propertyWorkflowInputs(t)
	initialPath := propertyTestWrite(t, filepath.Join(root, "initial.json"), initial)
	updatePath := propertyTestWrite(t, filepath.Join(root, "update.json"), update)
	expect := propertyWorkflowFixture(t, "expected.json")["report"].(al.Inputs)
	toBytes := func(v any) []byte {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	var prior = al.Inputs{"source": initial["source"], "scope": initial["scope"], "captured_at": nil, "listings": []any{}}
	var committed []propertyWorkflowRun
	for i, path := range []string{initialPath, updatePath} {
		result, err := propertyRegistryCommand(ctx, s, propertyWorkflowTestArgs(dir, pack, packPin, planPin, path))
		got, ok := result.(propertyRegistryImportReport)
		if err != nil || !ok || got.Run == nil || got.Imports != i+1 || calls.Load() != int64((i+1)*4) {
			t.Fatalf("expected exactly one authored four-step execution: %+v (%v) calls=%d", result, err, calls.Load())
		}
		requestBytes, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		wantRun := propertyWorkflowRun{Operation: propertyWorkflowTestOp, PackSHA256: packPin, PlanSHA256: planPin,
			InputSHA256: appShadowSHA(requestBytes), PreviousStateSHA256: appShadowSHA(toBytes(prior))}
		wantRun.RunSHA256 = wantRun.digest()
		if *got.Run != wantRun {
			t.Fatalf("commit receipt not bound to exact prior state and authored run: got %+v want %+v", got.Run, wantRun)
		}
		committed = append(committed, *got.Run)
		prior = got.State
		if i == 1 && (!reflect.DeepEqual(got.State, expect["state"]) || !bytes.Equal(toBytes(got.Events), toBytes(expect["events"]))) {
			t.Fatalf("authored import does not match checked-in standalone pure formula result: %+v", got)
		}
	}
	current, err := propertyRegistryCommand(ctx, al.Snapshot{}, []string{"property-status", "--store", dir})
	record, ok := current.(propertyRegistryRecord)
	if err != nil || !ok || len(record.History) != 2 || !reflect.DeepEqual(record.State, expect["state"]) ||
		*record.History[0].Run != committed[0] || *record.History[1].Run != committed[1] || record.History[1].Complete {
		t.Fatalf("durable state or receipt missing after reopen: %+v (%v)", current, err)
	}
	if strings.Contains(string(toBytes(record)), "\"csv\"") || strings.Contains(string(toBytes(record)), filepath.Base(updatePath)) {
		t.Fatalf("durable metadata retained original input or path: %s", toBytes(record))
	}
	stateFile := filepath.Join(dir, "state.json")
	before, err := os.ReadFile(stateFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []struct {
		input al.Inputs
		code  al.Code
	}{
		{update, al.Conflict},
		{al.Inputs{"csv": update["csv"], "source": "other-source", "scope": update["scope"], "complete": false, "captured_at": int64(201)}, al.Conflict},
		{al.Inputs{"csv": update["csv"], "source": update["source"], "scope": "other-scope", "complete": false, "captured_at": int64(201)}, al.Conflict},
		{al.Inputs{"csv": update["csv"], "source": update["source"], "scope": update["scope"], "complete": false, "captured_at": int64(201), "previous": prior}, al.Invalid},
	} {
		path := propertyTestWrite(t, filepath.Join(root, "bad.json"), bad.input)
		if out, err := propertyRegistryCommand(ctx, s, propertyWorkflowTestArgs(dir, pack, packPin, planPin, path)); out != nil ||
			!al.Is(err, bad.code) || calls.Load() != 8 {
			t.Fatalf("stale/wrong scope/body state called an atom: %+v (%v), calls=%d", out, err, calls.Load())
		}
	}
	after, err := os.ReadFile(stateFile)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("rejected workflow changed durable records: %v", err)
	}
	// A subsequent legacy scan updates through an old-format batch without
	// replacing the authored history. It does not acquire a hidden run ID.
	legacy := al.Inputs{"source": update["source"], "scope": update["scope"], "captured_at": int64(300), "complete": false, "listings": []any{}}
	legacyPath := propertyTestWrite(t, filepath.Join(root, "legacy.json"), legacy)
	if out, err := propertyRegistryCommand(ctx, s, []string{"property-import", "--store", dir, "--scan", legacyPath}); err != nil ||
		out.(propertyRegistryImportReport).Run != nil {
		t.Fatalf("legacy compatibility changed: %+v (%v)", out, err)
	}
	status, err := propertyRegistryCommand(ctx, s, []string{"property-status", "--store", dir})
	if err != nil || len(status.(propertyRegistryRecord).History) != 3 || status.(propertyRegistryRecord).History[2].Run != nil {
		t.Fatalf("mixed batches not readable: %+v (%v)", status, err)
	}
}

func TestPropertyWorkflowRejectsRepinnedForgeryBeforeStoreOrDispatch(t *testing.T) {
	var calls atomic.Int64
	s := propertyWorkflowTestStock(t, &calls)
	ctx := context.Background()
	root := t.TempDir()
	dir := filepath.Join(root, "absent")
	initial, _ := propertyWorkflowInputs(t)
	path := propertyTestWrite(t, filepath.Join(root, "initial.json"), initial)
	for _, tc := range []struct {
		name   string
		mutate func(al.Inputs)
		code   al.Code
	}{
		{"substitute report literal", func(f al.Inputs) {
			f["outputs"].(al.Inputs)["report"] = al.Inputs{"value": al.Inputs{"state": al.Inputs{}, "events": []any{}}}
		}, al.Conflict},
		{"substitute previous literal", func(f al.Inputs) {
			f["steps"].([]any)[3].(al.Inputs)["with"].(al.Inputs)["previous"] = al.Inputs{"value": al.Inputs{}}
		}, al.Conflict},
		{"substitute completeness literal", func(f al.Inputs) {
			f["steps"].([]any)[2].(al.Inputs)["with"].(al.Inputs)["complete"] = al.Inputs{"value": true}
		}, al.Conflict},
		{"swap metadata strings", func(f al.Inputs) {
			f["steps"].([]any)[2].(al.Inputs)["with"].(al.Inputs)["scope"] = al.Inputs{"ref": "inputs.source"}
		}, al.Conflict},
		{"bypass header", func(f al.Inputs) {
			f["steps"].([]any)[1].(al.Inputs)["with"].(al.Inputs)["text"] = al.Inputs{"ref": "inputs.csv"}
		}, al.Conflict},
		{"change typed schema", func(f al.Inputs) {
			f["steps"].([]any)[1].(al.Inputs)["with"].(al.Inputs)["schema"].(al.Inputs)["value"].(al.Inputs)["price_minor"] = "string"
		}, al.Conflict},
		{"add hidden control", func(f al.Inputs) {
			f["steps"].([]any)[3].(al.Inputs)["control"] = al.Inputs{"op": "timeout", "timeout_ms": int64(1)}
		}, al.Denied},
		{"add unused atom", func(f al.Inputs) {
			copy := al.Inputs{"id": "extra", "use": propertyWorkflowHeader, "with": f["steps"].([]any)[0].(al.Inputs)["with"]}
			f["steps"] = append(f["steps"].([]any), copy)
		}, al.Denied},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := propertyWorkflowFixture(t, "flow.loom.json")
			tc.mutate(doc)
			pack, packPin, planPin := propertyWorkflowTestPack(t, s, root, "alternate.pack.json", doc)
			// Every forged pack compiles and has separately accurate pins;
			// it's the host commit profile that rejects it.
			if out, err := propertyRegistryCommand(ctx, s, propertyWorkflowTestArgs(dir, pack, packPin, planPin, path)); out != nil ||
				!al.Is(err, tc.code) || calls.Load() != 0 {
				t.Fatalf("repinned forged formula was applied: %+v (%v), calls=%d", out, err, calls.Load())
			}
			if _, err := os.Lstat(dir); !os.IsNotExist(err) {
				t.Fatalf("forged workflow created registry path: %v", err)
			}
		})
	}
	pack, packPin, planPin := propertyWorkflowTestPack(t, s, root, "workflow.pack.json", propertyWorkflowFixture(t, "flow.loom.json"))
	for _, ix := range []int{5, 9} {
		args := propertyWorkflowTestArgs(dir, pack, packPin, planPin, path)
		args[ix] = strings.Repeat("0", 64)
		if out, err := propertyRegistryCommand(ctx, s, args); out != nil || !al.Is(err, al.Conflict) || calls.Load() != 0 {
			t.Fatalf("wrong trusted pin called a handler: %+v (%v), calls=%d", out, err, calls.Load())
		}
	}
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		t.Fatalf("wrong pin created registry path: %v", err)
	}
}

func TestPropertyWorkflowAuthoringAndForeignStoreBoundary(t *testing.T) {
	ctx := context.Background()
	var calls atomic.Int64
	s := propertyWorkflowTestStock(t, &calls)
	root := t.TempDir()
	workflow := propertyWorkflowFixture(t, "flow.loom.json")
	workflow["name"] = "author-named-csv"
	steps := workflow["steps"].([]any)
	for i, pair := range [][2]string{{"header", "read_header"}, {"typed", "typed_rows"}, {"scan", "normalized"}, {"reconcile", "commit_candidate"}} {
		steps[i].(al.Inputs)["id"] = pair[1]
		for _, later := range steps {
			for _, raw := range later.(al.Inputs)["with"].(al.Inputs) {
				arg := raw.(al.Inputs)
				if arg["ref"] == "steps."+pair[0] {
					arg["ref"] = "steps." + pair[1]
				}
			}
		}
		if i == len(steps)-1 {
			workflow["outputs"].(al.Inputs)["report"] = al.Inputs{"ref": "steps." + pair[1]}
		}
	}
	slices.Reverse(steps) // the compiler supplies the independent execution order
	pack, packPin, planPin := propertyWorkflowTestPack(t, s, root, "renamed.pack.json", workflow)
	initial, _ := propertyWorkflowInputs(t)
	file := propertyTestWrite(t, filepath.Join(root, "initial.json"), initial)
	dir := filepath.Join(root, "ordinary")
	if out, err := propertyRegistryCommand(ctx, s, propertyWorkflowTestArgs(dir, pack, packPin, planPin, file)); err != nil ||
		out.(propertyRegistryImportReport).Run.PlanSHA256 != planPin || calls.Load() != 4 {
		t.Fatalf("author names/order must remain actual DSL rather than fixed fixture: %+v (%v), calls=%d", out, err, calls.Load())
	}
	dir = filepath.Join(root, "foreign")
	db, closeDB, err := openWatchStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Update(func(s *al.State) error {
		s.Data["foreign/test"] = json.RawMessage(`{"unchanged":true}`)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := closeDB(); err != nil {
		t.Fatal(err)
	}
	statePath := filepath.Join(dir, "state.json")
	before, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if out, err := propertyRegistryCommand(ctx, s, propertyWorkflowTestArgs(dir, pack, packPin, planPin, file)); out != nil ||
		!al.Is(err, al.Denied) || calls.Load() != 4 {
		t.Fatalf("workflow crossed into a foreign store: %+v (%v), calls=%d", out, err, calls.Load())
	}
	after, err := os.ReadFile(statePath)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("foreign store changed: %v", err)
	}
}

func TestPropertyWorkflowMalformedCSVAndEffectDescriptorCannotCreateStore(t *testing.T) {
	ctx := context.Background()
	var calls atomic.Int64
	s := propertyWorkflowTestStock(t, &calls)
	root := t.TempDir()
	dir := filepath.Join(root, "not-created")
	pack, packPin, planPin := propertyWorkflowTestPack(t, s, root, "workflow.pack.json", propertyWorkflowFixture(t, "flow.loom.json"))
	initial, _ := propertyWorkflowInputs(t)
	goodPath := propertyTestWrite(t, filepath.Join(root, "initial.json"), initial)
	initial["csv"] = "wrong,header\nnot,a-scan\n"
	badPath := propertyTestWrite(t, filepath.Join(root, "bad.csv.json"), initial)
	if out, err := propertyRegistryCommand(ctx, s, propertyWorkflowTestArgs(dir, pack, packPin, planPin, badPath)); out != nil ||
		!al.Is(err, al.Invalid) || calls.Load() != 1 {
		t.Fatalf("malformed CSV should fail within the authored header step only: %+v (%v), calls=%d", out, err, calls.Load())
	}
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		t.Fatalf("malformed CSV created a directory: %v", err)
	}

	var effects al.Registry
	for _, key := range []string{propertyWorkflowHeader, propertyWorkflowTyped, propertyWorkflowScan, propertyRegistryAtom} {
		spec, _ := s.Lookup(key)
		if key == propertyRegistryAtom {
			spec.Effect, spec.Capabilities = al.Read, []string{"fixture.read"}
		}
		if err := effects.Register(al.Func{Descriptor: spec, Apply: func(context.Context, al.Inputs) (any, error) {
			t.Fatal("a handler executed despite effectful pack dependency")
			return nil, nil
		}}); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := propertyRegistryCommand(ctx, effects.Snapshot(), propertyWorkflowTestArgs(dir, pack, packPin, planPin, goodPath)); out != nil ||
		!al.Is(err, al.Denied) || calls.Load() != 1 {
		t.Fatalf("effectful exact-version replacement was accepted: %+v (%v)", out, err)
	}
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		t.Fatalf("effectful descriptor created a directory: %v", err)
	}
}

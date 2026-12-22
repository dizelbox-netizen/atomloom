//go:build darwin || linux || freebsd

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

const propertyTestSource = "synthetic-listings"
const propertyTestScope = "two-bedroom-window"

func propertyTestWrite(t *testing.T, path string, data any) string {
	t.Helper()
	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func propertyTestMoney(n int64) al.Inputs { return al.Inputs{"currency": "EUR", "minor": n} }

func propertyTestListing(id, status string, price int64) al.Inputs {
	return al.Inputs{
		"external_id": id, "title": "Synthetic " + id, "price": propertyTestMoney(price), "status": status,
		"photo_ref": "fixture-photo:" + id, "listing_ref": "fixture-listing:" + id,
	}
}

func propertyTestScan(at int64, complete bool, list ...al.Inputs) al.Inputs {
	if list == nil {
		list = []al.Inputs{}
	}
	return al.Inputs{
		"source": propertyTestSource, "scope": propertyTestScope, "captured_at": at,
		"complete": complete, "listings": list,
	}
}

func propertyTestEvents(idsAndKinds ...string) []al.Inputs {
	out := []al.Inputs{}
	for i := 0; i < len(idsAndKinds); i += 2 {
		out = append(out, al.Inputs{"external_id": idsAndKinds[i], "kind": idsAndKinds[i+1]})
	}
	return out
}

func TestPropertyRegistryDurableEventsAndPriceHistory(t *testing.T) {
	ctx := context.Background()
	s := std.Registry().Snapshot()
	root := t.TempDir()
	dir, file := filepath.Join(root, "registry"), filepath.Join(root, "scan.json")
	const at = int64(9007199254740993)
	for i, tc := range []struct {
		scan al.Inputs
		want []al.Inputs
	}{
		{propertyTestScan(at, true, propertyTestListing("b", "active", 200), propertyTestListing("a", "active", math.MaxInt64)), propertyTestEvents("a", "new", "b", "new")},
		{propertyTestScan(at+1, false, propertyTestListing("a", "active", math.MaxInt64-1)), propertyTestEvents("a", "changed")},
		{propertyTestScan(at+2, true, propertyTestListing("a", "active", math.MaxInt64-1)), propertyTestEvents("b", "missing")},
		{propertyTestScan(at+3, true, propertyTestListing("a", "sold_confirmed", math.MaxInt64-1), propertyTestListing("b", "active", 200)), propertyTestEvents("a", "sold_confirmed", "b", "reappeared")},
		{propertyTestScan(at+4, true, propertyTestListing("b", "active", 200)), propertyTestEvents()},
	} {
		result, err := propertyRegistryCommand(ctx, s, []string{"property-import", "--store", dir, "--scan", propertyTestWrite(t, file, tc.scan)})
		r, ok := result.(propertyRegistryImportReport)
		if err != nil || !ok || r.Imports != i+1 || r.State["captured_at"] != at+int64(i) || !reflect.DeepEqual(r.Events, tc.want) {
			t.Fatalf("import %d did not return exact new state/events: %+v (%v)", i, result, err)
		}
		// Each command closes its store. Reopen for each status and follow-up
		// import; no in-memory reconciliation state crosses command boundaries.
		status, err := propertyRegistryCommand(ctx, al.Snapshot{}, []string{"property-status", "--store", dir})
		current, ok := status.(propertyRegistryRecord)
		if err != nil || !ok || len(current.History) != i+1 || !reflect.DeepEqual(current.State, r.State) ||
			!reflect.DeepEqual(current.History[i].Events, r.Events) {
			t.Fatalf("reopened snapshot lost state/history: %+v (%v)", status, err)
		}
	}
	// Prove status can read a committed snapshot even when a writer owns
	// the exclusive lock. No native atom is required for this read.
	_, closeStore, err := openExistingEventStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer closeStore()
	got, err := propertyRegistryCommand(ctx, al.Snapshot{}, []string{"property-status", "--store", dir})
	if err != nil {
		t.Fatal(err)
	}
	status := got.(propertyRegistryRecord)
	list := status.State["listings"].([]any)
	a, b := list[0].(al.Inputs), list[1].(al.Inputs)
	wantPrice := []any{al.Inputs{"at": at, "price": propertyTestMoney(math.MaxInt64)}, al.Inputs{"at": at + 1, "price": propertyTestMoney(math.MaxInt64 - 1)}}
	if a["status"] != "sold_confirmed" || a["first_seen"] != at || a["last_seen"] != at+3 ||
		!reflect.DeepEqual(a["price_history"], wantPrice) || b["status"] != "active" || b["first_seen"] != at || b["last_seen"] != at+4 ||
		len(b["price_history"].([]any)) != 1 || status.History[1].Complete || !status.History[2].Complete ||
		status.History[0].CapturedAt != at || status.History[4].CapturedAt != at+4 ||
		status.History[4].Events == nil {
		t.Fatalf("inexact listing/history after reopening: %+v", status)
	}
}

func TestPropertyRegistryStaleScopeAndInvalidRowsDoNotModifyStore(t *testing.T) {
	ctx := context.Background()
	s := std.Registry().Snapshot()
	root := t.TempDir()
	dir, file := filepath.Join(root, "registry"), filepath.Join(root, "scan.json")
	initial := propertyTestScan(42, true, propertyTestListing("a", "sold_confirmed", 10))
	call := func(scan al.Inputs) (any, error) {
		return propertyRegistryCommand(ctx, s, []string{"property-import", "--store", dir, "--scan", propertyTestWrite(t, file, scan)})
	}
	if _, err := call(initial); err != nil {
		t.Fatal(err)
	}
	readBytes := func() []byte {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(dir, "state.json"))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	before := readBytes()
	wrongScope, wrongSource := propertyTestScan(43, true), propertyTestScan(43, true)
	wrongScope["scope"], wrongSource["source"] = "unreviewed-scope", "unreviewed-source"
	cases := []struct {
		scan al.Inputs
		code al.Code
	}{
		{initial, al.Conflict},
		{propertyTestScan(41, true), al.Conflict},
		{wrongScope, al.Conflict},
		{wrongSource, al.Conflict},
		{propertyTestScan(43, true, propertyTestListing("b", "active", 20), propertyTestListing("b", "active", 30)), al.Invalid},
		{propertyTestScan(43, true, propertyTestListing("b", "sold_by_absence", 20)), al.Invalid},
		{propertyTestScan(43, false, propertyTestListing("a", "active", 10)), al.Conflict},
	}
	for _, tc := range cases {
		if got, err := call(tc.scan); got != nil || !al.Is(err, tc.code) || !bytes.Equal(before, readBytes()) {
			t.Fatalf("bad import %s should leave no data or revision change: %+v (%v)", tc.code, got, err)
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if got, err := propertyRegistryCommand(canceled, s, []string{"property-import", "--store", dir, "--scan", file}); got != nil ||
		!al.Is(err, al.Canceled) || !bytes.Equal(before, readBytes()) {
		t.Fatalf("canceled registry import changed durable state: %+v (%v)", got, err)
	}
}

func TestPropertyRegistryInvalidBootstrapAndForeignStoreUntouched(t *testing.T) {
	ctx := context.Background()
	s := std.Registry().Snapshot()
	root := t.TempDir()
	dir, file := filepath.Join(root, "not-created"), filepath.Join(root, "scan.json")
	unavailable, err := propertyRegistryCommand(ctx, s, []string{"property-status", "--store", dir})
	if unavailable != nil || !al.Is(err, al.Unavailable) {
		t.Fatalf("missing status returned data: %+v (%v)", unavailable, err)
	}
	invalid := propertyTestScan(10, true, propertyTestListing("a", "active", -1))
	if got, err := propertyRegistryCommand(ctx, s, []string{"property-import", "--store", dir, "--scan", propertyTestWrite(t, file, invalid)}); got != nil ||
		!al.Is(err, al.Invalid) {
		t.Fatalf("invalid initial scan passed through: %+v (%v)", got, err)
	}
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		t.Fatalf("invalid initial scan created a directory: %v", err)
	}
	valid := propertyTestWrite(t, file, propertyTestScan(10, true, propertyTestListing("a", "active", 10)))
	if got, err := propertyRegistryCommand(ctx, al.Snapshot{}, []string{"property-import", "--store", dir, "--scan", valid}); got != nil ||
		!al.Is(err, al.Version) {
		t.Fatalf("unavailable exact native atom passed through: %+v (%v)", got, err)
	}
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		t.Fatalf("missing native reducer created a directory: %v", err)
	}
	ordinary := filepath.Join(root, "ordinary")
	if err := os.Mkdir(ordinary, 0700); err != nil {
		t.Fatal(err)
	}
	if got, err := propertyRegistryCommand(ctx, s, []string{"property-import", "--store", ordinary, "--scan", valid}); got != nil ||
		!al.Is(err, al.Unavailable) {
		t.Fatalf("ordinary existing directory must not be adopted: %+v (%v)", got, err)
	}
	if entries, err := os.ReadDir(ordinary); err != nil || len(entries) != 0 {
		t.Fatalf("unexpected files in ordinary directory: %v (%v)", entries, err)
	}
	dir = filepath.Join(root, "foreign")
	db, closeStore, err := openWatchStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Update(func(s *al.State) error {
		s.Data["foreign/private-fixture"] = json.RawMessage(`{"status":"untouched"}`)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err = closeStore(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"property-status", "--store", dir},
		{"property-import", "--store", dir, "--scan", valid},
	} {
		if got, err := propertyRegistryCommand(ctx, s, args); got != nil || !al.Is(err, al.Denied) {
			t.Fatalf("foreign store mixed into registry: %+v (%v)", got, err)
		}
	}
	after, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("foreign store was changed: %v", err)
	}
}

func TestPropertyRegistryBoundsNeverDropHistoryAndResultMustBeTyped(t *testing.T) {
	ctx := context.Background()
	if _, _, err := reconcilePropertyRegistry(ctx, al.Snapshot{}, propertyRegistryRecord{
		History: make([]propertyRegistryBatch, propertyRegistryMaxImports),
	}, al.Inputs{}); !al.Is(err, al.Limit) {
		t.Fatalf("history exhaustion must fail before dispatch: %v", err)
	}
	var r al.Registry
	if err := r.Register(al.Func{
		Descriptor: al.Spec{Name: "property.reconcile_scan", Version: "1.0.0", Effect: al.Pure,
			Inputs: al.Ports{"previous": al.Object, "scan": al.Object}, Output: al.Object},
		Apply: func(context.Context, al.Inputs) (any, error) {
			return al.Inputs{"state": al.Inputs{"source": propertyTestSource, "scope": propertyTestScope, "captured_at": int64(1), "listings": []any{}},
				"events": []any{al.Inputs{"external_id": "not-present", "kind": "new"}}}, nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	path := filepath.Join(root, "not-created")
	f := propertyTestWrite(t, filepath.Join(root, "scan.json"), propertyTestScan(1, true))
	if got, err := propertyRegistryCommand(ctx, r.Snapshot(), []string{"property-import", "--store", path, "--scan", f}); got != nil ||
		!al.Is(err, al.Invalid) {
		t.Fatalf("bad reducer result accepted: %+v (%v)", got, err)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("invalid result created a store path: %v", err)
	}
}

//go:build darwin || linux || freebsd

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestPropertyCapacityDurableBoundary(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	dir, scan := filepath.Join(root, "store"), filepath.Join(root, "scan.json")
	seedAt := int64(propertyRegistryMaxImports - 1)
	listing := propertyTestListing("007", "active", 42)
	seedState := al.Inputs{"source": propertyTestSource, "scope": propertyTestScope, "captured_at": seedAt, "listings": []any{}}
	seed := propertyRegistryRecord{Schema: 1, State: seedState, History: make([]propertyRegistryBatch, seedAt)}
	for i := range seed.History {
		seed.History[i] = propertyRegistryBatch{CapturedAt: int64(i + 1), Complete: true, Events: []al.Inputs{}}
	}
	raw, err := json.Marshal(seed)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decodePropertyRegistry(raw); err != nil {
		t.Fatalf("seed not accepted by real decoder: %v", err)
	}
	_, err = propertyRegistryCommit(ctx, dir, func(propertyRegistryRecord) (propertyRegistryRecord, propertyRegistryBatch, error) {
		return seed, seed.History[seedAt-1], nil
	})
	if err != nil {
		t.Fatalf("seed commit: %v", err)
	}
	capArgs := []string{"property-capacity", "--store", dir}
	read := func() propertyCapacityReport {
		t.Helper()
		v, err := propertyCapacityCommand(ctx, capArgs)
		if err != nil {
			t.Fatal(err)
		}
		return v.(propertyCapacityReport)
	}
	stateBytes := func() []byte {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(dir, "state.json"))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	beforeRead := stateBytes()
	report := read()
	if report.ImportsUsed != 1023 || report.ImportsMax != 1024 || report.LastCommittedAt != seedAt ||
		report.BatchCapReached || report.HTMLCombinedRowsMax != 512 || report.PricePointsMax != 256 ||
		!bytes.Equal(beforeRead, stateBytes()) {
		t.Fatalf("incorrect read-only capacity before last batch: %+v", report)
	}
	at := seedAt + 1
	makeArgs := func(captured int64, rows ...al.Inputs) []string {
		return []string{"property-import", "--store", dir, "--scan",
			propertyTestWrite(t, scan, propertyTestScan(captured, true, rows...))}
	}
	final, err := propertyRegistryCommand(ctx, std.Registry().Snapshot(), makeArgs(at))
	if err != nil {
		t.Fatal(err)
	}
	committed := final.(propertyRegistryImportReport)
	if committed.Imports != 1024 || len(committed.Events) != 0 || !reflect.DeepEqual(committed.State["listings"], []any{}) {
		t.Fatalf("empty success did not count: %+v", committed)
	}
	stable := stateBytes()
	if bytes.Equal(beforeRead, stable) {
		t.Fatal("successful empty batch did not commit")
	}
	if got, err := propertyRegistryCommand(ctx, al.Snapshot{}, makeArgs(at+1, listing)); got != nil || !al.Is(err, al.Limit) {
		t.Fatalf("expected capacity refusal before atom lookup: %+v %v", got, err)
	}
	reopened, err := readPropertyReportRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(reopened.History) != 1024 || !reflect.DeepEqual(reopened.History[:seedAt], seed.History) ||
		reopened.History[seedAt].CapturedAt != at || !reflect.DeepEqual(reopened.State, committed.State) {
		t.Fatal("previous committed history or state changed")
	}
	report = read()
	if report.ImportsUsed != 1024 || report.LastCommittedAt != at || !report.BatchCapReached ||
		!bytes.Equal(stable, stateBytes()) {
		t.Fatalf("capacity read or refusal mutated committed bytes: %+v", report)
	}
}

func TestPropertyCapacityReadDoesNotCreateMissingStore(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "missing")
	got, err := propertyCapacityCommand(context.Background(), []string{"property-capacity", "--store", dir})
	if got != nil || err == nil {
		t.Fatalf("unexpected response for missing store: %+v %v", got, err)
	}
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		t.Fatal("capacity query created missing store")
	}
}

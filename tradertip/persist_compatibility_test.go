package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func incompatibleCheckpointCases() map[string]string {
	return map[string]string{
		"future field":         `{"accountingVersion":2,"futureRiskPolicy":{"maxExposure":0}}`,
		"future nested ledger": `{"ledger":{"SBER":{"qty":5,"avg":100,"settlementRestriction":"blocked"}}}`,
		"future pending":       `{"pending":[{"id":"ord1","ticker":"SBER","status":"предложена","shares":1,"price":100,"futureGate":true}]}`,
		"future version":       `{"accountingVersion":4}`,
		"negative version":     `{"accountingVersion":-1}`,
		"duplicate quantity":   `{"ledger":{"SBER":{"qty":5,"qty":0,"avg":100}}}`,
		"folded quantity":      `{"ledger":{"SBER":{"qty":5,"Qty":0,"avg":100}}}`,
		"folded risk":          `{"riskState":{"halted":true},"riſkState":{"halted":false}}`,
		"null quantity":        `{"ledger":{"SBER":{"qty":null,"avg":100}}}`,
		"null fee":             `{"ledger":{"SBER":{"qty":5,"avg":100,"commission":null}}}`,
		"null version":         `{"accountingVersion":null}`,
		"null object":          `null`,
		"array":                `[]`,
		"trailing document":    `{} {}`,
		"truncated":            `{"ledger":`,
	}
}

func TestStateCompatibilityRejectsUnknownAmbiguousAndNullFinancialState(t *testing.T) {
	for name, raw := range incompatibleCheckpointCases() {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "engine.json")
			if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
				t.Fatal(err)
			}
			if state, err := LoadEngineState(path); err == nil || state != nil {
				t.Fatalf("unsupported checkpoint accepted: %s", name)
			}
			got, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(got, []byte(raw)) {
				t.Fatal("reader changed source", err)
			}
		})
	}
}

func TestStateCompatibilityWriterCannotEraseUnrecognizedExistingState(t *testing.T) {
	for name, raw := range incompatibleCheckpointCases() {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "engine.json")
			if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
				t.Fatal(err)
			}
			cache := []byte("prior-writer-cache")
			before := append([]byte(nil), cache...)
			if err := SaveEngineStateIfChanged(path, engineStateJSON{}, &cache); err == nil {
				t.Fatal("writer erased unsupported checkpoint")
			}
			got, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(got, []byte(raw)) || !bytes.Equal(before, cache) {
				t.Fatal("writer changed evidence/cache", err)
			}
		})
	}
}

func TestStateCompatibilityKnownLegacyAndCurrentShapeRoundTrip(t *testing.T) {
	for _, version := range []int{0, 1, 2} {
		path := filepath.Join(t.TempDir(), "engine.json")
		value := engineStateJSON{AccountingVersion: version, Ledger: map[string]ledgerPosJSON{"SBER": {Qty: 5, Opened: 5, Avg: 100, Commission: 1.5}},
			Pending: []pendingOrderJSON{{ID: "ord7", Ticker: "SBER", Status: statusPartial, OrderID: "fake-order", Shares: 10, Filled: 5, FilledNotional: 500, FilledCommission: 1.5, Price: 100,
				ProactMCID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", CycleID: "cycle", DecisionActionID: "action"}}}
		if err := SaveEngineState(path, value); err != nil {
			t.Fatal(err)
		}
		got, err := LoadEngineState(path)
		if err != nil {
			t.Fatal(err)
		}
		a, _ := json.Marshal(value)
		b, _ := json.Marshal(got)
		// savedAt belongs to the writer, all other fields are exact.
		var av, bv map[string]any
		_ = json.Unmarshal(a, &av)
		_ = json.Unmarshal(b, &bv)
		delete(av, "savedAt")
		delete(bv, "savedAt")
		a, _ = json.Marshal(av)
		b, _ = json.Marshal(bv)
		if !bytes.Equal(a, b) {
			t.Fatal("known financial fields changed")
		}
		if err := SaveEngineState(path, *got); err != nil {
			t.Fatal(err)
		}
	}
}

func TestStateCompatibilityReaderAndWriterRejectSymlinkAndOversizedInput(t *testing.T) {
	root := t.TempDir()
	original := filepath.Join(root, "original.json")
	raw := []byte(`{"ledger":{"SBER":{"qty":5,"avg":100}}}`)
	if err := os.WriteFile(original, raw, 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "engine.json")
	if err := os.Symlink(original, link); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadEngineState(link); err == nil {
		t.Fatal("checkpoint symlink accepted")
	}
	if err := SaveEngineState(link, engineStateJSON{}); err == nil {
		t.Fatal("writer replaced checkpoint symlink")
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("symlink changed", err)
	}
	oversized := filepath.Join(root, "oversized.json")
	file, err := os.Create(oversized)
	if err != nil {
		t.Fatal(err)
	}
	err = file.Truncate((64 << 20) + 1)
	file.Close()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LoadEngineState(oversized); err == nil || !strings.Contains(err.Error(), "read budget") {
		t.Fatal("oversized input was not rejected by the bounded reader", err)
	}
}

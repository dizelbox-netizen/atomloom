package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestStateCompatibilityRestorePreservesUnsupportedCheckpointAndBlocksOrders(t *testing.T) {
	for name, raw := range incompatibleCheckpointCases() {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "engine.json")
			if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
				t.Fatal(err)
			}
			b := &fakeBroker{}
			e := recoveryEngine(t, path, b, nil)
			e.RestoreState()
			if err := e.checkAccountingOrder(Action{Ticker: "SBER", IsBuy: true, Shares: 1, Price: 100}); err == nil {
				t.Fatal("unsupported checkpoint allowed entry")
			}
			if !e.fillRecoveryBlocked() {
				t.Fatal("unsupported checkpoint did not freeze fill recovery")
			}
			e.saveState()
			e.RestoreState()
			if err := e.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 1, Price: 100}, nil); err == nil {
				t.Fatal("unsupported checkpoint reached placement")
			}
			got, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(got, []byte(raw)) {
				t.Fatal("checkpoint overwritten", err)
			}
			if b.buys+b.sells != 0 {
				t.Fatal("recovery sent a broker order")
			}
		})
	}
}

func TestStateCompatibilityForeignFutureCheckpointAfterRestoreIsNotOverwritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	e.saveState()
	r := recoveryEngine(t, path, &fakeBroker{}, nil)
	r.RestoreState()
	raw := []byte(`{"accountingVersion":2,"futurePortfolioRules":{"risk":"unknown"}}`)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	r.saveState()
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatal("older writer erased newer financial semantics", err)
	}
}

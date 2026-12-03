package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAccountingCheckpointHoldSurvivesFailedPrimaryJournalAndRepair(t *testing.T) {
	for _, uncertain := range []bool{false, true} {
		t.Run(map[bool]string{false: "financial", true: "uncertain-order"}[uncertain], func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "engine.json")
			e := recoveryEngine(t, path, &fakeBroker{}, nil)
			e.RestoreState()
			// An actual O_DIRECTORY append failure, not a mocked return value.
			if err := os.Mkdir(path+".holds.jsonl", 0700); err != nil {
				t.Fatal(err)
			}
			e.mu.Lock()
			if uncertain {
				e.uncertainExecutionLocked("A", "test-checkpoint-request")
			} else {
				e.accountingHaltLocked("A", "test-confirmed-financial-dispute")
			}
			e.mu.Unlock()
			e.fillMu.Lock()
			err := e.saveStateSerial()
			e.fillMu.Unlock()
			if err != nil {
				t.Fatal("independent engine checkpoint should remain writable", err)
			}
			if err := os.Remove(path + ".holds.jsonl"); err != nil {
				t.Fatal(err)
			}
			r := recoveryEngine(t, path, &fakeBroker{}, nil)
			r.RestoreState()
			if err := r.checkAccountingOrder(Action{Ticker: "OTHER", IsBuy: true, Shares: 1}); err == nil {
				t.Fatal("successful checkpoint lost independent restriction after primary journal repair")
			}
			if r.uncertainTickers["A"] != uncertain {
				t.Fatal("checkpoint lost order-uncertainty classification")
			}
		})
	}
}

func TestAccountingCheckpointHoldSurvivesMissingPrimaryJournal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	e.RestoreState()
	e.HoldNewEntries("test-checkpointed-independent-hold")
	e.saveState()
	if err := os.Remove(path + ".holds.jsonl"); err != nil {
		t.Fatal(err)
	}
	r := recoveryEngine(t, path, &fakeBroker{}, nil)
	r.RestoreState()
	if err := r.checkAccountingOrder(Action{Ticker: "OTHER", IsBuy: true, Shares: 1}); err == nil {
		t.Fatal("checkpointed hold disappeared with its primary journal")
	}
}

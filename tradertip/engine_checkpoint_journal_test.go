package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/trades"
)

func TestFillCheckpointAcknowledgesCompleteTerminalOrder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &partialThenFullBroker{}
	e := recoveryEngine(t, path, b, nil)
	if err := e.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100}, nil); err != nil {
		t.Fatal(err)
	}
	e.refreshWorking(context.Background())
	st, err := LoadEngineState(path)
	if err != nil || st.AccountingVersion != 3 || st.FillJournal == nil || st.FillJournal.Bytes == 0 || len(st.Pending) != 0 {
		t.Fatalf("terminal fill lacks durable acknowledgement: %+v %v", st, err)
	}
	r := recoveryEngine(t, path, b, nil)
	r.RestoreState()
	if r.fillRecoveryBlocked() || r.ledger["SBER"].qty != 10 {
		t.Fatal("valid checkpoint failed recovery")
	}
}

func TestFillCheckpointCrashAfterJournalBeforeStateBlocksReplay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &partialThenFullBroker{}
	e := recoveryEngine(t, path, b, nil)
	if err := e.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100}, nil); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	r := fillJournalRecord{Version: 1, Ticker: "SBER", Buy: true, Shares: 5, Price: 100, FeeSource: "estimated", At: time.Now(), Order: &orderFillEvidence{OrderID: "partial-full", Ticker: "SBER", Buy: true, RequestedShares: 10, CumulativeShares: 10, CumulativeNotional: 1000}}
	if err := appendAccountingJSON(path+".fills.jsonl", r); err != nil {
		t.Fatal(err)
	}
	restored := recoveryEngine(t, path, b, nil)
	restored.RestoreState()
	if !restored.fillRecoveryBlocked() || !restored.uncertainTickers["*"] {
		t.Fatal("unconsumed fill did not block recovery")
	}
	restored.refreshWorking(context.Background())
	if restored.ledger["SBER"].qty != 5 || restored.pending[0].Filled != 5 {
		t.Fatal("stale state was silently replayed")
	}
	for _, a := range []Action{{Ticker: "SBER", Shares: 5, Price: 100}, {Ticker: "OTHER", IsBuy: true, Shares: 1, Price: 100}} {
		if err := restored.place(context.Background(), a, nil); err == nil {
			t.Fatal("uncertain checkpoint permits new broker mutation")
		}
	}
	restored.saveState()
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("recovery overwrote evidence")
	}
	if err := restored.refreshFinalFill(restored.pending[0]); err == nil {
		t.Fatal("cancel path could double-apply unconsumed fill")
	}
}

func TestFillCheckpointDetectsMissingChangedAndTruncatedJournal(t *testing.T) {
	for _, damage := range []string{"delete", "truncate", "same length change", "extra fill", "checkpoint ahead", "no watermark"} {
		t.Run(damage, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "engine.json")
			e := recoveryEngine(t, path, &fakeBroker{}, nil)
			e.applyFill("A", true, 4, 100, 1, "test", "", nil, time.Now(), false)
			raw, err := os.ReadFile(path + ".fills.jsonl")
			if err != nil {
				t.Fatal(err)
			}
			switch damage {
			case "delete":
				err = os.Remove(path + ".fills.jsonl")
			case "truncate":
				err = os.WriteFile(path+".fills.jsonl", raw[:len(raw)-1], 0600)
			case "same length change":
				err = os.WriteFile(path+".fills.jsonl", bytes.Replace(raw, []byte(`"price":100`), []byte(`"price":101`), 1), 0600)
			case "extra fill":
				err = appendAccountingJSON(path+".fills.jsonl", fillJournalRecord{Ticker: "A", Buy: true, Shares: 1, Price: 100, At: time.Now()})
			case "checkpoint ahead", "no watermark":
				st, loadErr := LoadEngineState(path)
				if loadErr != nil {
					t.Fatal(loadErr)
				}
				if damage == "checkpoint ahead" {
					st.FillJournal.Bytes++
				} else {
					st.FillJournal = nil
					st.AccountingVersion = 1
					st.AccountingOrigin = nil
				}
				if damage == "no watermark" {
					// An archived legacy checkpoint predates the native origin.
					// The current writer must refuse a downgrade, so inject exact
					// historical bytes to exercise recovery of that older format.
					var legacy []byte
					legacy, err = json.Marshal(st)
					if err == nil {
						err = os.WriteFile(path, legacy, 0600)
					}
				} else {
					err = SaveEngineState(path, *st)
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			r := recoveryEngine(t, path, &fakeBroker{}, nil)
			r.RestoreState()
			if !r.fillRecoveryBlocked() {
				t.Fatal("damaged checkpoint/journal accepted")
			}
		})
	}
}

func TestFillCheckpointMissingStateWithExistingJournalIsNotFreshStart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	writeEvidence(t, path+".fills.jsonl", evidenceRecord("a", 4, 4, 100, 400, 1, 1))
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	e.RestoreState()
	if !e.fillRecoveryBlocked() {
		t.Fatal("orphaned fills treated as new account")
	}
}

func TestFillCheckpointUnrestoredStateCannotBeOverwritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	e.saveState()
	r := recoveryEngine(t, path, &fakeBroker{}, nil)
	r.saveState()
	if !r.fillRecoveryBlocked() {
		t.Fatal("fresh process overwrote existing state without restore")
	}
}

func TestFillCheckpointUnverifiedOutboxIsNotPublished(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "engine.json")
	store, err := trades.NewStore(filepath.Join(dir, "trades"))
	if err != nil {
		t.Fatal(err)
	}
	st := engineStateJSON{AccountingVersion: 2, FillJournal: &fillJournalCursor{Version: 1, Bytes: 50, SHA256: "wrong"}, ClosedOutbox: []trades.Trade{{ID: "unverified", Ticker: "A", Qty: 1, EntryPrice: 100, ExitPrice: 101, ExitTime: "2026-11-03T12:00:00+03:00"}}}
	if err := SaveEngineState(path, st); err != nil {
		t.Fatal(err)
	}
	e := recoveryEngine(t, path, &fakeBroker{}, store)
	e.RestoreState()
	all, err := store.All()
	if err != nil || len(all) != 0 || !e.fillRecoveryBlocked() {
		t.Fatal("unverified checkpoint published training outcome")
	}
}

func TestFillCheckpointLateAppendDetectedBeforeNextOrder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	e.saveState()
	if err := appendAccountingJSON(path+".fills.jsonl", fillJournalRecord{Ticker: "A", Buy: true, Shares: 1, Price: 100, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	e.saveState()
	if !e.fillRecoveryBlocked() {
		t.Fatal("foreign append silently acknowledged")
	}
}

// Cancellation can still reduce working-order risk, but its status observation
// cannot change accounting until the checkpoint discrepancy is resolved.
func TestFillCheckpointBlockedCancellationDoesNotApplyFill(t *testing.T) {
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), &cancelStateBroker{state: &broker.OrderState{Status: statusCanceled, FilledShares: 3, Price: 100}}, nil)
	addWorking(e, "pending", "A", true, 10, 100)
	e.mu.Lock()
	_ = e.blockFillCheckpointLocked("test discrepancy")
	e.mu.Unlock()
	if _, err := e.CancelTicker("A"); err == nil {
		t.Fatal("unverified cancellation became accounted")
	}
	if e.ledger["A"] != nil || e.pending[0].Filled != 0 {
		t.Fatal("blocked recovery applied fill")
	}
}

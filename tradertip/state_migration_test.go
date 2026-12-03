package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"tradertip/internal/risk"
	"tradertip/internal/trades"
)

// Only used with directories created by these tests; never account data.
func migrationFiles(t *testing.T, root string) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 {
			t.Fatal("unexpected fixture symlink")
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		raw, err := os.ReadFile(path)
		if err == nil {
			out[filepath.ToSlash(rel)] = raw
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func migrationWriteFiles(t *testing.T, root string, files map[string][]byte) {
	t.Helper()
	for name, raw := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func migrationAccount(t *testing.T) (string, string, *trades.Store) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "account")
	store, err := trades.NewStore(root)
	if err != nil {
		t.Fatal(err)
	}
	return root, filepath.Join(root, "engine_state.json"), store
}

func migrationBundle(t *testing.T, source string) (string, string) {
	t.Helper()
	if os.Getenv("TRADERTIP_RUNTIME_RESTORE_DRIVER") != "" {
		fixture := runtimeRestoreBundle(t, source)
		return fixture.Account, fixture.State
	}
	python, script := os.Getenv("TRADERTIP_MIGRATION_PYTHON"), os.Getenv("TRADERTIP_MIGRATION_SCRIPT")
	if python == "" || script == "" {
		t.Skip("explicit isolated offline migration runner required")
	}
	before := migrationFiles(t, source)
	bundle := filepath.Join(t.TempDir(), "copy")
	invoke := func(args ...string) []byte {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, python, append([]string{"-I", "-B", script}, args...)...)
		cmd.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin"}
		raw, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("offline copier failed: %v: %s", err, raw)
		}
		return raw
	}
	prepared := invoke("prepare", "--source", source, "--out", bundle, "--source-is-offline")
	var receipt struct {
		ManifestSHA256      string
		ExecutionAuthorized bool
	}
	if json.Unmarshal(prepared, &receipt) != nil || receipt.ManifestSHA256 == "" || receipt.ExecutionAuthorized {
		t.Fatal("invalid copier receipt")
	}
	verified := invoke("verify", "--bundle", bundle, "--expected-manifest-sha256", receipt.ManifestSHA256)
	if !reflect.DeepEqual(before, migrationFiles(t, filepath.Join(bundle, "account"))) {
		t.Fatal("recovery copy differs from source bytes")
	}
	export := os.Getenv("TRADERTIP_MIGRATION_EXPORT")
	if export != "" {
		export = filepath.Join(export, strings.ReplaceAll(t.Name(), "/", "_"))
		migrationWriteFiles(t, filepath.Join(export, "source"), before)
		migrationWriteFiles(t, filepath.Join(export, "before"), migrationFiles(t, bundle))
		migrationWriteFiles(t, export, map[string][]byte{"prepare.json": prepared, "verify.json": verified})
	}
	t.Cleanup(func() {
		if !reflect.DeepEqual(before, migrationFiles(t, source)) {
			t.Error("rehearsal changed original source")
		}
		if export != "" && !t.Failed() {
			migrationWriteFiles(t, filepath.Join(export, "after"), migrationFiles(t, bundle))
			raw, _ := json.MarshalIndent(map[string]any{"status": "PASS_RELOCATED_RESTORE", "synthetic": true,
				"sourcePreserved": true, "brokerCalls": 0, "traderRestarts": 0,
				"liveApproved": false, "financialExperiments": 0}, "", "  ")
			migrationWriteFiles(t, export, map[string][]byte{"result.json": append(raw, '\n')})
		}
	})
	account := filepath.Join(bundle, "account")
	return account, filepath.Join(account, "engine_state.json")
}

func TestMigrationRelocatedPartialCumulativeFeesAndStop(t *testing.T) {
	source, path, store := migrationAccount(t)
	e := recoveryEngine(t, path, &cumulativeFeeBroker{}, store)
	if err := e.place(context.Background(), Action{Ticker: "A", IsBuy: true, Shares: 10, Price: 100}, nil); err != nil {
		t.Fatal(err)
	}
	e.mu.Lock()
	e.stops["A"] = 95
	e.mu.Unlock()
	e.saveState()
	account, moved := migrationBundle(t, source)
	newStore, err := trades.NewStore(account)
	if err != nil {
		t.Fatal(err)
	}
	r := recoveryEngine(t, moved, &cumulativeFeeBroker{}, newStore)
	r.RestoreState()
	if r.fillRecoveryBlocked() || len(r.pending) != 1 || r.pending[0].Filled != 2 || r.ledger["A"].qty != 2 || r.stops["A"] != 95 {
		t.Fatal("moved partial order, position or stop lost")
	}
	r.refreshWorking(context.Background())
	r.refreshWorking(context.Background())
	if p := r.ledger["A"]; p.qty != 10 || p.avg != 110 || p.commission != 7 {
		t.Fatalf("cumulative fill duplicated or mispriced: %+v", p)
	}
	r.fillMu.Lock()
	r.applyFillSerial("A", false, 10, 120, 11, "synthetic exit", "", nil, time.Now(), true, "broker")
	r.fillMu.Unlock()
	all, err := newStore.All()
	if err != nil || len(all) != 1 || all[0].PnL != 82 || all[0].Commission != 18 {
		t.Fatal("manual expected 100 gross - 18 fee = 82 net", all, err)
	}
	r.RestoreState()
	all, err = newStore.All()
	if err != nil || len(all) != 1 || r.ledger["A"].qty != 0 {
		t.Fatal("second restore duplicated outcome", err)
	}
}

func TestMigrationRelocatedUncertainSubmissionRetainsHolds(t *testing.T) {
	source, path, _ := migrationAccount(t)
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	e.mu.Lock()
	e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100}
	e.mu.Unlock()
	e.saveState()
	if _, err := e.beginSubmission(Action{Ticker: "A", Shares: 10, Price: 100}, 100); err != nil {
		t.Fatal(err)
	}
	_, moved := migrationBundle(t, source)
	r := recoveryEngine(t, moved, &fakeBroker{}, nil)
	r.RestoreState()
	for _, a := range []Action{{Ticker: "A", Shares: 10}, {Ticker: "B", IsBuy: true, Shares: 1}} {
		if r.checkAccountingOrder(a) == nil {
			t.Fatal("moved unresolved submission allowed duplicate/re-entry", a)
		}
	}
	if !r.uncertainTickers["A"] {
		t.Fatal("submission uncertainty disappeared")
	}
	r.saveState()
}

func TestMigrationRelocatedOutboxExactlyOnceWithPriorHistory(t *testing.T) {
	for _, published := range []bool{false, true} {
		t.Run(map[bool]string{false: "before-publication", true: "after-publication"}[published], func(t *testing.T) {
			source, path, store := migrationAccount(t)
			old := trades.Trade{ID: "old", Ticker: "A", Qty: 1, EntryPrice: 100, ExitPrice: 99, PnL: -1, ExitTime: "2026-11-01T12:00:00+03:00"}
			close := trades.Trade{ID: "closed-stable", Ticker: "A", Qty: 10, EntryPrice: 100, ExitPrice: 99, PnL: -10, ExitTime: "2026-11-02T12:00:00+03:00"}
			if err := store.Add(old); err != nil {
				t.Fatal(err)
			}
			if published {
				if err := store.Add(close); err != nil {
					t.Fatal(err)
				}
			}
			if err := SaveEngineState(path, engineStateJSON{ClosedOutbox: []trades.Trade{close}}); err != nil {
				t.Fatal(err)
			}
			account, moved := migrationBundle(t, source)
			newStore, err := trades.NewStore(account)
			if err != nil {
				t.Fatal(err)
			}
			r := recoveryEngine(t, moved, &fakeBroker{}, newStore)
			callbacks := 0
			r.onClosed = func(trades.Trade) { callbacks++ }
			r.RestoreState()
			r.RestoreState()
			all, err := newStore.All()
			if err != nil || len(all) != 2 || callbacks != 0 {
				t.Fatal("outbox replay repeated/lost history or learning callback", len(all), callbacks, err)
			}
			st, err := LoadEngineState(moved)
			if err != nil || len(st.ClosedOutbox) != 0 || st.AccountingVersion != 3 {
				t.Fatal("outbox not acknowledged in relocated checkpoint", err)
			}
		})
	}
}

func TestMigrationRelocatedRiskAndIndependentHoldProtectReduction(t *testing.T) {
	source, path, _ := migrationAccount(t)
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	e.RestoreState()
	e.mu.Lock()
	e.ledger["A"] = &ledgerPos{qty: 5, opened: 5, avg: 100}
	e.positionChangedLocked("A", 0, 5)
	e.accountingHaltLocked("A", "known financial review")
	e.mu.Unlock()
	now := time.Now()
	e.rk.SetState(risk.State{Day: now, DayStart: 10000, DayPnL: -.04, Halted: true, HaltReason: "synthetic daily loss",
		DrawdownVersion: 1, PeakEquity: 11000, Drawdown: .08, DrawdownHalted: true, DrawdownReason: "synthetic persistent drawdown"})
	e.SetAdaptive(NewAdaptive(adaptiveConfig{Streak: 2, Scale: .5}))
	e.saveState()
	account, moved := migrationBundle(t, source)
	priorEpochs, _ := filepath.Glob(filepath.Join(source, "engine_state.json.adaptive", "*.jsonl"))
	if len(priorEpochs) == 0 {
		t.Fatal("fixture lacks actual original adaptive epoch")
	}
	r := recoveryEngine(t, moved, &fakeBroker{}, nil)
	r.SetAdaptive(NewAdaptive(adaptiveConfig{Streak: 2, Scale: .5}))
	r.RestoreState()
	if r.rk.CanEnter(now).Allow || !r.rk.State().DrawdownHalted || r.accountingIssues["A"] == "" {
		t.Fatal("relocation cleared persisted risk/hold")
	}
	if r.checkAccountingOrder(Action{Ticker: "B", IsBuy: true, Shares: 1}) == nil || r.checkAccountingOrder(Action{Ticker: "A", Shares: 6}) == nil {
		t.Fatal("hold allowed entry or reversal")
	}
	if err := r.checkAccountingOrder(Action{Ticker: "A", Shares: 2}); err != nil {
		t.Fatal("known safe reduction blocked", err)
	}
	r.saveState()
	for _, p := range priorEpochs {
		original, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		movedRaw, err := os.ReadFile(filepath.Join(account, "engine_state.json.adaptive", filepath.Base(p)))
		if err != nil || !reflect.DeepEqual(original, movedRaw) {
			t.Fatal("prior adaptive source rewritten", err)
		}
	}
}

func TestMigrationCheckpointOnlyIsSchemaReadableButNotRecoverable(t *testing.T) {
	source, path, _ := migrationAccount(t)
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	e.applyFill("A", true, 4, 100, 1, "synthetic", "", nil, time.Now(), false)
	e.saveState()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	copyDir, copyPath, _ := migrationAccount(t)
	if err := os.WriteFile(copyPath, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadEngineState(copyPath); err != nil {
		t.Fatal("fixture schema unexpectedly unreadable", err)
	}
	r := recoveryEngine(t, copyPath, &fakeBroker{}, nil)
	r.RestoreState()
	if !r.fillRecoveryBlocked() || r.checkAccountingOrder(Action{Ticker: "A", Shares: 1}) == nil {
		t.Fatal("checkpoint without journals became executable")
	}
	if after, _ := os.ReadFile(copyPath); !reflect.DeepEqual(raw, after) {
		t.Fatal("unsafe restore overwrote evidence")
	}
	// The copier transfers the actual closure, not the incomplete manual copy.
	_, moved := migrationBundle(t, source)
	complete := recoveryEngine(t, moved, &fakeBroker{}, nil)
	complete.RestoreState()
	if complete.fillRecoveryBlocked() || complete.ledger["A"].qty != 4 {
		t.Fatal("complete relocation lost financial position")
	}
	_ = copyDir
}

func TestMigrationRelocatedLegacyVersionsRemainUnapproved(t *testing.T) {
	for _, version := range []int{0, 1, 2} {
		t.Run(string(rune('0'+version)), func(t *testing.T) {
			source, path, _ := migrationAccount(t)
			state := engineStateJSON{AccountingVersion: version, Ledger: map[string]ledgerPosJSON{"A": {Qty: 5, Opened: 5, Avg: 100, Commission: 1}}}
			if version >= 2 {
				empty := sha256.Sum256(nil)
				state.FillJournal = &fillJournalCursor{Version: 1, SHA256: hex.EncodeToString(empty[:])}
			}
			if err := SaveEngineState(path, state); err != nil {
				t.Fatal(err)
			}
			_, moved := migrationBundle(t, source)
			r := recoveryEngine(t, moved, &fakeBroker{}, nil)
			r.RestoreState()
			if r.fillRecoveryBlocked() || r.ledger["A"].qty != 5 || r.ledger["A"].commission != 1 {
				t.Fatal("legacy relocation lost position/fee")
			}
			if version == 0 && !r.ledger["A"].commissionEstimated {
				t.Fatal("legacy unknown fee became confirmed")
			}
			r.saveState()
			st, err := LoadEngineState(moved)
			if err != nil || st.AccountingVersion != 3 || st.AccountingOrigin == nil {
				t.Fatal("legacy not migrated to native contract", err)
			}
		})
	}
}

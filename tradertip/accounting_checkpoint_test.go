package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func checkpointSafety(t *testing.T, path string) *engineStateJSON {
	t.Helper()
	s, err := LoadEngineState(path)
	if err != nil || s == nil || s.AccountingSafety == nil || s.AccountingSafety.Version != 1 {
		t.Fatal("native checkpoint lacks valid independent restrictions", err)
	}
	return s
}

func TestAccountingCheckpointRestoreMergesLateJournalAndCurrentHolds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	e.RestoreState()
	e.mu.Lock()
	e.accountingHaltLocked("A", "earlier financial restriction")
	e.mu.Unlock()
	e.saveState()
	e.mu.Lock()
	e.uncertainExecutionLocked("B", "later-journal-request")
	e.mu.Unlock()
	if checkpointSafety(t, path).AccountingSafety.Uncertain["B"] {
		t.Fatal("fixture incorrectly saved the later incident")
	}
	r := recoveryEngine(t, path, &fakeBroker{}, nil)
	r.RestoreState()
	r.mu.Lock()
	r.accountingHaltLocked("C", "later in-memory restriction")
	r.mu.Unlock()
	r.RestoreState()
	if r.accountingIssues["A"] == "" || r.accountingIssues["B"] == "" || r.accountingIssues["C"] == "" || !r.uncertainTickers["B"] || r.uncertainTickers["A"] {
		t.Fatal("stale restore erased or reclassified a restriction", r.accountingIssues, r.uncertainTickers)
	}
	r.saveState()
	got := checkpointSafety(t, path).AccountingSafety
	if len(got.Issues) != 3 || len(got.Uncertain) != 1 || !got.Uncertain["B"] {
		t.Fatal("merged restrictions not checkpointed", got)
	}
}

func TestAccountingCheckpointIndependentOfAdaptiveSizingRejectsLostNativeSource(t *testing.T) {
	for _, mode := range []string{"absent", "disabled", "enabled"} {
		t.Run(mode, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "engine.json")
			e := recoveryEngine(t, path, &fakeBroker{}, nil)
			e.RestoreState()
			cfg := adaptiveConfig{Scale: .5}
			if mode == "enabled" {
				cfg.Streak = 2
			}
			if mode != "absent" {
				e.SetAdaptive(NewAdaptive(cfg))
			}
			e.mu.Lock()
			e.accountingHaltLocked("A", "independent of optional sizing")
			e.mu.Unlock()
			e.saveState()
			if err := os.Remove(path + ".holds.jsonl"); err != nil {
				t.Fatal(err)
			}
			r := recoveryEngine(t, path, &fakeBroker{}, nil)
			if mode != "absent" {
				r.SetAdaptive(NewAdaptive(cfg))
			}
			r.RestoreState()
			// A known existing position is supplied only to the local gate.
			r.ledger["A"] = &ledgerPos{qty: 5}
			if r.checkAccountingOrder(Action{Ticker: "OTHER", IsBuy: true, Shares: 1}) == nil ||
				r.checkAccountingOrder(Action{Ticker: "A", Shares: 6}) == nil ||
				r.checkAccountingOrder(Action{Ticker: "A", Shares: 2}) == nil || !r.uncertainTickers["*"] {
				t.Fatal("lost checkpointed source permitted a potentially repeated reduction", mode)
			}
			r.mu.Lock()
			r.uncertainExecutionLocked("A", "later-uncertain-reduction")
			r.mu.Unlock()
			if r.checkAccountingOrder(Action{Ticker: "A", Shares: 2}) == nil {
				t.Fatal("uncertain reduction was allowed to duplicate an order")
			}
		})
	}
}

func TestAccountingCheckpointMalformedAndFutureSectionsPreserveOriginalFile(t *testing.T) {
	for name, section := range map[string]string{
		"null": "null", "empty": `{}`, "future": `{"version":2,"issues":{},"uncertain":{}}`,
		"issues-null":     `{"version":1,"issues":null,"uncertain":{}}`,
		"uncertain-null":  `{"version":1,"issues":{},"uncertain":null}`,
		"version-null":    `{"version":null,"issues":{},"uncertain":{}}`,
		"reason-null":     `{"version":1,"issues":{"A":null},"uncertain":{}}`,
		"flag-null":       `{"version":1,"issues":{"A":"known"},"uncertain":{"A":null}}`,
		"flag-false":      `{"version":1,"issues":{"A":"known"},"uncertain":{"A":false}}`,
		"orphan":          `{"version":1,"issues":{},"uncertain":{"A":true}}`,
		"empty-ticker":    `{"version":1,"issues":{"":"known"},"uncertain":{}}`,
		"empty-reason":    `{"version":1,"issues":{"A":""},"uncertain":{}}`,
		"unknown-field":   `{"version":1,"issues":{},"uncertain":{},"clear":true}`,
		"duplicate-field": `{"version":1,"version":1,"issues":{},"uncertain":{}}`,
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "engine.json")
			raw := []byte(`{"accountingVersion":2,"accountingSafety":` + section + `}`)
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadEngineState(path); err == nil {
				t.Fatal("invalid independent restrictions accepted")
			}
			e := recoveryEngine(t, path, &fakeBroker{}, nil)
			e.RestoreState()
			if !e.fillRecoveryBlocked() || e.checkAccountingOrder(Action{Ticker: "OTHER", IsBuy: true, Shares: 1}) == nil {
				t.Fatal("unsupported restrictions became safe absence")
			}
			e.saveState()
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(after, raw) {
				t.Fatal("invalid checkpoint was overwritten", err)
			}
			var out, stderr bytes.Buffer
			if err := runEngineCheckpointCheck([]string{"--checkpoint", path, "--expected-checkpoint-sha256", adaptiveSourceHash(raw)}, &out, &stderr); err == nil || out.Len() != 0 {
				t.Fatal("readonly schema CLI accepted invalid restrictions")
			}
		})
	}
}

func TestAccountingCheckpointWriterCannotClearRestrictionsEvenWithMatchingCache(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	e.RestoreState()
	e.mu.Lock()
	e.uncertainExecutionLocked("A", "checkpoint-write-guard")
	e.mu.Unlock()
	e.saveState()
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"missing-section", "empty", "remove-issue", "remove-uncertainty", "move-issue"} {
		t.Run(kind, func(t *testing.T) {
			next := checkpointSafety(t, path)
			switch kind {
			case "missing-section":
				next.AccountingSafety = nil
			case "empty":
				next.AccountingSafety = &accountingSafetyState{Version: 1, Issues: map[string]string{}, Uncertain: map[string]bool{}}
			case "remove-issue":
				delete(next.AccountingSafety.Issues, "A")
				delete(next.AccountingSafety.Uncertain, "A")
			case "remove-uncertainty":
				delete(next.AccountingSafety.Uncertain, "A")
			case "move-issue":
				next.AccountingSafety.Issues["B"] = next.AccountingSafety.Issues["A"]
				delete(next.AccountingSafety.Issues, "A")
				delete(next.AccountingSafety.Uncertain, "A")
			}
			next.SavedAt = time.Time{}
			cache, _ := json.Marshal(next)
			beforeCache := append([]byte(nil), cache...)
			if err := SaveEngineStateIfChanged(path, *next, &cache); err == nil || !strings.Contains(err.Error(), "cannot weaken") {
				t.Fatal("cached writer was allowed to remove a restriction", kind, err)
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(original, after) || !bytes.Equal(cache, beforeCache) {
				t.Fatal("rejected writer changed checkpoint or cache", err)
			}
		})
	}
	stronger := checkpointSafety(t, path)
	stronger.AccountingSafety.Issues["B"] = "additional known financial restriction"
	if err := SaveEngineState(path, *stronger); err != nil {
		t.Fatal("preserving existing restrictions was refused", err)
	}
}

func TestAccountingCheckpointOwnsMapsAndRejectsResourceOverflow(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	e.accountingHaltLocked("A", "original")
	e.mu.Lock()
	s, err := e.accountingSafetyCheckpointLocked()
	e.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	s.Issues["A"], s.Uncertain["A"] = "detached", true
	if e.accountingIssues["A"] != "original" || e.uncertainTickers["A"] {
		t.Fatal("checkpoint shares mutable restriction maps")
	}
	for _, kind := range []string{"records", "ticker", "reason", "bytes"} {
		t.Run(kind, func(t *testing.T) {
			s := &accountingSafetyState{Version: 1, Issues: map[string]string{}, Uncertain: map[string]bool{}}
			switch kind {
			case "records":
				for i := 0; i < 10001; i++ {
					s.Issues[strconv.Itoa(i)] = "known"
				}
			case "ticker":
				s.Issues[strings.Repeat("A", 129)] = "known"
			case "reason":
				s.Issues["A"] = strings.Repeat("x", 8193)
			case "bytes":
				for i := 0; i < 600; i++ {
					s.Issues[strconv.Itoa(i)] = strings.Repeat("x", 8192)
				}
			}
			if validateAccountingSafetyState(s) == nil {
				t.Fatal("independent restriction budget bypassed", kind)
			}
		})
	}
}

func TestAccountingCheckpointConcurrentSaveRetainsEachRestriction(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	e.RestoreState()
	var done sync.WaitGroup
	done.Add(2)
	go func() {
		defer done.Done()
		for i := 0; i < 10; i++ {
			e.mu.Lock()
			e.accountingHaltLocked("A"+strconv.Itoa(i), "known concurrent hold")
			e.mu.Unlock()
		}
	}()
	go func() {
		defer done.Done()
		for i := 0; i < 10; i++ {
			e.saveState()
		}
	}()
	done.Wait()
	e.saveState()
	if len(checkpointSafety(t, path).AccountingSafety.Issues) != 10 {
		t.Fatal("concurrent checkpoint omitted a restriction")
	}
	if err := os.Remove(path + ".holds.jsonl"); err != nil {
		t.Fatal(err)
	}
	r := recoveryEngine(t, path, &fakeBroker{}, nil)
	r.RestoreState()
	for ticker, reason := range e.accountingIssues {
		if r.accountingIssues[ticker] != reason {
			t.Fatal("restart lost a concurrently checkpointed restriction", ticker)
		}
	}
	if !r.uncertainTickers["*"] || len(r.accountingIssues) != len(e.accountingIssues)+1 || r.checkAccountingOrder(Action{Ticker: "OTHER", IsBuy: true, Shares: 1}) == nil {
		t.Fatal("missing native source did not retain restrictions and latch uncertainty")
	}
}

func TestAccountingCheckpointKnownHoldRemainsVisibleWithoutPrimaryJournal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	e.RestoreState()
	e.HoldNewEntries("checkpointed dashboard restriction")
	e.saveState()
	if err := os.Remove(path + ".holds.jsonl"); err != nil {
		t.Fatal(err)
	}
	r := recoveryEngine(t, path, &fakeBroker{}, nil)
	r.RestoreState()
	status := tradeStatus(r, true)
	if !strings.Contains(status, "сверк") || strings.Contains(status, "автоторговля готова") {
		t.Fatal("dashboard status advertised cleared restrictions", status)
	}
}

func TestAccountingCheckpointNativeRecoveryAndReadonlyExport(t *testing.T) {
	for _, kind := range []string{"failed-financial", "failed-uncertain", "lost-journal"} {
		t.Run(kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "engine.json")
			e := recoveryEngine(t, path, &fakeBroker{}, nil)
			e.RestoreState()
			failed := strings.HasPrefix(kind, "failed-")
			uncertain := kind == "failed-uncertain"
			if failed {
				if err := os.Mkdir(path+".holds.jsonl", 0700); err != nil {
					t.Fatal(err)
				}
			}
			e.mu.Lock()
			if uncertain {
				e.uncertainExecutionLocked("A", "original-export-request")
			} else {
				e.accountingHaltLocked("A", "original-export-financial-hold")
			}
			e.mu.Unlock()
			e.saveState()
			st := checkpointSafety(t, path)
			raw, err := os.ReadFile(path)
			if err != nil || len(st.AccountingSafety.Issues) != 1 || st.AccountingSafety.Uncertain["A"] != uncertain {
				t.Fatal("unexpected exported restriction", err)
			}
			if err := os.Remove(path + ".holds.jsonl"); err != nil {
				t.Fatal(err)
			}
			r := recoveryEngine(t, path, &fakeBroker{}, nil)
			r.RestoreState()
			r.ledger["A"] = &ledgerPos{qty: 5}
			entryBlocked := r.checkAccountingOrder(Action{Ticker: "OTHER", IsBuy: true, Shares: 1}) != nil
			reductionBlocked := r.checkAccountingOrder(Action{Ticker: "A", Shares: 2}) != nil
			if !entryBlocked || reductionBlocked != (uncertain || !failed) {
				t.Fatal("restored restriction classification differs")
			}
			var out, stderr bytes.Buffer
			if err := runEngineCheckpointCheck([]string{"--checkpoint", path, "--expected-checkpoint-sha256", adaptiveSourceHash(raw)}, &out, &stderr); err != nil {
				t.Fatal(err)
			}
			var report map[string]any
			if json.Unmarshal(out.Bytes(), &report) != nil || report["accountingVerified"] != false || report["executionAuthorized"] != false || report["liveApproved"] != false {
				t.Fatal("schema check granted accounting or execution permission")
			}
			if root := os.Getenv("TRADERTIP_ACCOUNTING_SAFETY_EXPORT"); root != "" {
				folder := filepath.Join(root, kind)
				if err := os.MkdirAll(folder, 0700); err != nil {
					t.Fatal(err)
				}
				files := map[string][]byte{"checkpoint.json": raw, "expected.json": out.Bytes()}
				files["recovery.json"], _ = json.Marshal(map[string]any{"sourceID": decisionParametersCode(),
					"kind": kind, "primaryAppendFailed": failed, "primaryJournalMissingAtRestore": true,
					"entryBlocked": entryBlocked, "reductionBlocked": reductionBlocked,
					"syntheticLocalKnownQty": 5, "reductionShares": 2, "reductionTicker": "A", "entryTicker": "OTHER",
					"uncertain": uncertain, "issues": r.accountingIssues, "synthetic": true,
					"brokerCalls": 0, "traderRestarts": 0, "executionAuthorized": false})
				for name, data := range files {
					if err := os.WriteFile(filepath.Join(folder, name), data, 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
		})
	}
}

func TestAccountingCheckpointLegacyAbsenceAndEmptyStateStayDistinct(t *testing.T) {
	for _, raw := range []string{`{"accountingVersion":2}`, `{"accountingVersion":2,"accountingSafety":{"version":1,"issues":{},"uncertain":{}}}`} {
		state, err := decodeEngineCheckpoint([]byte(raw))
		if err != nil {
			t.Fatal("compatible checkpoint refused", err)
		}
		e := recoveryEngine(t, "", &fakeBroker{}, nil)
		e.accountingHaltLocked("A", "current restriction")
		e.mu.Lock()
		err = e.restoreAccountingSafetyLocked(state)
		e.mu.Unlock()
		if err != nil || e.accountingIssues["A"] != "current restriction" {
			t.Fatal("legacy or empty checkpoint cleared a current hold", err)
		}
	}
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	e.RestoreState()
	e.saveState()
	first := checkpointSafety(t, path)
	e.saveState()
	second := checkpointSafety(t, path)
	if !first.SavedAt.Equal(second.SavedAt) || len(second.AccountingSafety.Issues) != 0 || len(second.AccountingSafety.Uncertain) != 0 {
		t.Fatal("unchanged empty restriction state churned the checkpoint")
	}
	// A typed unsupported section cannot be written through the ordinary API.
	first.AccountingSafety.Version = 2
	if err := SaveEngineState(path, *first); err == nil {
		t.Fatalf("future restrictions version accepted: %+v", first.AccountingSafety)
	}
}

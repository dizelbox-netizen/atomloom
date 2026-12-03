package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func originalHoldEngine(t *testing.T) (*Engine, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	e.RestoreState()
	return e, path
}

func originalHoldRows(t *testing.T, raw []byte) []accountingHold {
	t.Helper()
	var rows []accountingHold
	for _, line := range bytes.Split(bytes.TrimSpace(raw), []byte{'\n'}) {
		var row accountingHold
		if json.Unmarshal(line, &row) != nil {
			t.Fatal("original hold fixture invalid")
		}
		rows = append(rows, row)
	}
	return rows
}

func coherentHoldRows(rows []accountingHold) []byte {
	var raw []byte
	for i, row := range rows {
		row.Sequence, row.Previous = i+1, adaptiveSourceHash(raw)
		row.Digest = accountingHoldDigest(row)
		line, _ := json.Marshal(row)
		raw = append(raw, append(line, '\n')...)
	}
	return raw
}

func TestAccountingOriginalNativeCausesAndDifferentConsumedPrefixesReplay(t *testing.T) {
	e, _ := originalHoldEngine(t)
	e.ledger["A"] = &ledgerPos{qty: 5}
	e.mu.Lock()
	e.accountingHaltLocked("A", "original financial issue")
	e.mu.Unlock()
	first, err := e.checkAccountingOrderObserved(Action{Ticker: "A", Shares: 2}, true, "first")
	if err != nil || first.Outcome != "allowed_reduction" || first.Source == nil || first.Source.Records != 1 {
		t.Fatal("financial hold read differs", first, err)
	}
	// Source rows are serialized UTC wall times, with no Go monotonic part.
	// A later call can share the same wall-clock tick; the strict offline
	// reader correctly refuses that ambiguous boundary. This positive fixture
	// deliberately waits for an observable later tick before its next event.
	deadline := time.Now().Add(time.Second)
	for !time.Now().UTC().After(first.CapturedAt) {
		if time.Now().After(deadline) {
			t.Fatal("wall clock did not advance for the positive replay fixture")
		}
		runtime.Gosched()
	}
	e.mu.Lock()
	e.uncertainExecutionLocked("A", "second-uncertain-request")
	e.mu.Unlock()
	second, err := e.checkAccountingOrderObserved(Action{Ticker: "A", Shares: 2}, true, "second")
	if err == nil || second.Outcome != "uncertain_denied" || second.Source.Records != 2 {
		t.Fatal("order uncertainty did not change original prefix")
	}
	raw, ref, err := e.accountingOriginalEvidence()
	if err != nil || ref.Native != 2 || ref.Legacy != 0 || !ref.Durable {
		t.Fatal(err, ref)
	}
	rows := originalHoldRows(t, raw)
	if rows[0].Reason != rows[1].Reason || !strings.Contains(rows[1].Cause, "second-uncertain-request") {
		t.Fatal("source confused original latched reason and later cause", rows)
	}
	for _, read := range []*accountingControlRead{first, second} {
		report, err := replayAccountingOriginal(raw, read)
		if err != nil || !report.GuardReadMatched || report.Outcome != read.Outcome || report.FullHoldProvenance || report.ExecutionAuthorized {
			t.Fatalf("later transition replaced consumed source: error=%v report=%+v read=%+v source=%+v first=%+v second=%+v", err, report, read, read.Source, rows[0], rows[1])
		}
	}
}

func TestAccountingOriginalCoincidentWallClockBoundaryRemainsUnverified(t *testing.T) {
	e, _ := originalHoldEngine(t)
	e.ledger["A"] = &ledgerPos{qty: 5}
	e.mu.Lock()
	e.accountingHaltLocked("A", "synthetic boundary hold")
	e.mu.Unlock()
	read, err := e.checkAccountingOrderObserved(Action{Ticker: "A", Shares: 2}, true, "clock-boundary")
	if err != nil || read == nil || read.Source == nil {
		t.Fatal("known financial reduction fixture unavailable", err)
	}
	raw, _, err := e.accountingOriginalEvidence()
	if err != nil {
		t.Fatal(err)
	}
	first := originalHoldRows(t, raw)[0]
	for _, delta := range []time.Duration{-time.Nanosecond, 0, time.Nanosecond} {
		t.Run(delta.String(), func(t *testing.T) {
			next := accountingHold{Version: 1, Ticker: "A", Reason: first.Reason, Uncertain: true,
				Cause: "synthetic later uncertainty", At: read.CapturedAt.UTC().Add(delta)}
			joined := coherentHoldRows([]accountingHold{first, next})
			if _, err := parseAccountingOriginal(joined); err != nil {
				t.Fatal("native chain fixture invalid", err)
			}
			report, err := replayAccountingOriginal(joined, read)
			if delta <= 0 {
				if err == nil || report.GuardReadMatched || report.ExecutionAuthorized {
					t.Fatal("ambiguous or earlier next event acquired invented ordering proof")
				}
			} else if err != nil || !report.GuardReadMatched || report.ExecutionAuthorized {
				t.Fatal("strictly later positive boundary was rejected", err)
			}
		})
	}
}

func TestAccountingOriginalLegacyPrefixRemainsExplicitAndCannotFollowNative(t *testing.T) {
	e, path := originalHoldEngine(t)
	legacy := []byte("{\"ticker\":\"A\",\"reason\":\"legacy financial\"}\r\n")
	if err := os.WriteFile(path+".holds.jsonl", legacy, 0600); err != nil {
		t.Fatal(err)
	}
	e.restoreAccountingHolds()
	e.mu.Lock()
	e.uncertainExecutionLocked("A", "new-native-request")
	e.mu.Unlock()
	raw, ref, err := e.accountingOriginalEvidence()
	if err != nil || ref.Legacy != 1 || ref.Native != 1 || !bytes.HasPrefix(raw, legacy) {
		t.Fatal("legacy prefix was rewritten or credited as original native input", err, ref)
	}
	report, err := replayAccountingOriginal(raw, nil)
	if err != nil || report.FullHoldProvenance || report.CheckpointEpochLineage || report.Reference.Legacy != 1 {
		t.Fatal(err, report)
	}
	if _, err := parseAccountingOriginal(append(raw, legacy...)); err == nil {
		t.Fatal("unversioned writer appended after native source was silently accepted")
	}
	nativeOnly := coherentHoldRows(originalHoldRows(t, raw[len(legacy):]))
	if _, err := parseAccountingOriginal(nativeOnly); err != nil {
		t.Fatal("canonical native control must pass before CRLF mutation", err)
	}
	if _, err := parseAccountingOriginal(bytes.ReplaceAll(nativeOnly, []byte{'\n'}, []byte{'\r', '\n'})); err == nil {
		t.Fatal("noncanonical native CRLF rows accepted")
	}
}

func TestAccountingOriginalCoherentSourceAndReadMutationsStayUnverified(t *testing.T) {
	e, _ := originalHoldEngine(t)
	e.mu.Lock()
	e.accountingHaltLocked("A", "held")
	e.uncertainExecutionLocked("A", "original-request")
	e.mu.Unlock()
	read, _ := e.checkAccountingOrderObserved(Action{Ticker: "A", Shares: 2}, true, "original")
	raw, _, _ := e.accountingOriginalEvidence()
	for _, kind := range []string{"version", "reason", "cause", "clock", "omit", "reorder", "outcome", "state", "reference", "stale"} {
		t.Run(kind, func(t *testing.T) {
			encoded, _ := json.Marshal(read)
			var changed accountingControlRead
			_ = json.Unmarshal(encoded, &changed)
			rows := originalHoldRows(t, raw)
			forged := raw
			switch kind {
			case "version":
				rows[1].Version = 2
			case "reason":
				rows[1].Reason = "rewritten reason"
			case "cause":
				rows[1].Cause = ""
			case "clock":
				rows[1].At = rows[0].At.Add(-time.Hour)
			case "omit":
				rows = rows[:1]
			case "reorder":
				rows[0], rows[1] = rows[1], rows[0]
			case "outcome":
				changed.Outcome = "allowed_no_hold"
			case "state":
				delete(changed.State.Uncertain, "A")
				changed.Outcome = "entry_denied"
			case "reference":
				changed.Source.PrefixSHA256 = strings.Repeat("f", 64)
			case "stale":
				j, err := parseAccountingOriginal(bytes.SplitAfterN(raw, []byte{'\n'}, 2)[0])
				if err != nil {
					t.Fatal(err)
				}
				changed.Source = j.reference()
			}
			if kind == "version" || kind == "reason" || kind == "cause" || kind == "clock" || kind == "omit" || kind == "reorder" {
				forged = coherentHoldRows(rows)
				if j, err := parseAccountingOriginal(forged); err == nil {
					changed.Source = j.reference()
				}
			}
			if _, err := replayAccountingOriginal(forged, &changed); err == nil {
				t.Fatal("coherent or captured read substitution accepted", kind)
			}
		})
	}
}

func TestAccountingOriginalBadSourcePreservedAcrossLaterHoldAndCheckpoint(t *testing.T) {
	e, path := originalHoldEngine(t)
	e.saveState()
	bad := []byte("{\"ticker\":\"A\",\"reason\":\"test-private-detail\",\"uncertain_order\":null}\n")
	if err := os.WriteFile(path+".holds.jsonl", bad, 0600); err != nil {
		t.Fatal(err)
	}
	r := recoveryEngine(t, path, &fakeBroker{}, nil)
	r.RestoreState()
	r.HoldNewEntries("later known event")
	r.saveState()
	after, _ := os.ReadFile(path + ".holds.jsonl")
	if !bytes.Equal(after, bad) || !checkpointSafety(t, path).AccountingSafety.Uncertain["*"] {
		t.Fatal("invalid source was changed or uncertainty was not backed up")
	}
	if !strings.Contains(r.accountingIssues["*"], "later known event") || !strings.Contains(r.accountingIssues["*"], accountingSourceUnknownReason) {
		t.Fatal("generic source diagnostic hid the known triggering failure")
	}
	if _, _, err := r.accountingOriginalEvidence(); err == nil || strings.Contains(err.Error(), "test-private-detail") {
		t.Fatal("failed source gained evidence or leaked payload", err)
	}
}

func TestAccountingOriginalKnownAppendFailureAndUnknownReadAreDifferent(t *testing.T) {
	for _, restored := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "engine.json")
		e := recoveryEngine(t, path, &fakeBroker{}, nil)
		if restored {
			e.RestoreState() // source absence observed before the later write failure
		}
		if err := os.Mkdir(path+".holds.jsonl", 0700); err != nil {
			t.Fatal(err)
		}
		e.mu.Lock()
		e.accountingHaltLocked("A", "known financial event")
		e.mu.Unlock()
		if e.uncertainTickers["*"] == restored || e.accountingIssues["A"] == "" {
			t.Fatal("known failed append confused with unknown startup source", restored)
		}
		if _, _, err := e.accountingOriginalEvidence(); err == nil {
			t.Fatal("append/read failure received source coverage")
		}
	}
}

func TestAccountingOriginalGuardNeverReadsSourceFileAndCheckpointOverlayIsUnverified(t *testing.T) {
	e, path := originalHoldEngine(t)
	e.mu.Lock()
	e.accountingHaltLocked("A", "recorded")
	e.mu.Unlock()
	raw, ref, err := e.accountingOriginalEvidence()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path + ".holds.jsonl"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path+".holds.jsonl", 0700); err != nil {
		t.Fatal(err)
	}
	read, _ := e.checkAccountingOrderObserved(Action{Ticker: "OTHER", IsBuy: true, Shares: 1}, true, "memory-only")
	if read.Source == nil || read.Source.PrefixSHA256 != ref.PrefixSHA256 || e.uncertainTickers["*"] {
		t.Fatal("native guard read or renewed its source on disk")
	}
	if _, err := replayAccountingOriginal(raw, read); err != nil {
		t.Fatal(err)
	}
	e.mu.Lock()
	_ = e.restoreAccountingSafetyLocked(&engineStateJSON{AccountingSafety: &accountingSafetyState{
		Version: 1, Issues: map[string]string{"B": "checkpoint-only hold"}, Uncertain: map[string]bool{}}})
	e.mu.Unlock()
	read, _ = e.checkAccountingOrderObserved(Action{Ticker: "OTHER", IsBuy: true, Shares: 1}, true, "overlay")
	if read.Source != nil || read.SourceIssue != "checkpoint_or_unobserved_restrictions_not_in_original_prefix" {
		t.Fatal("checkpoint-only restriction acquired invented original history", read)
	}
}

func TestAccountingOriginalConcurrentHoldAndGuardSnapshotsReplay(t *testing.T) {
	e, _ := originalHoldEngine(t)
	var done sync.WaitGroup
	done.Add(1)
	go func() {
		defer done.Done()
		for i := 0; i < 10; i++ {
			e.mu.Lock()
			e.uncertainExecutionLocked("A", "concurrent-request")
			e.mu.Unlock()
		}
	}()
	reads := []*accountingControlRead{}
	for i := 0; i < 10; i++ {
		read, _ := e.checkAccountingOrderObserved(Action{Ticker: "A", IsBuy: true, Shares: 1}, true, "concurrent")
		reads = append(reads, read)
	}
	done.Wait()
	raw, _, err := e.accountingOriginalEvidence()
	if err != nil {
		t.Fatal(err)
	}
	for _, read := range reads {
		if _, err := replayAccountingOriginal(raw, read); err != nil {
			t.Fatal("concurrent source replaced actual consumed prefix", err)
		}
	}
}

func TestAccountingOriginalResourceAndSymlinkInputsFailClosed(t *testing.T) {
	legacy := []byte("{\"ticker\":\"A\",\"reason\":\"legacy\"}\n")
	if _, err := parseAccountingOriginal(bytes.Repeat(legacy, maxAccountingOriginalRecords+1)); err == nil {
		t.Fatal("source record budget bypassed")
	}
	e, path := originalHoldEngine(t)
	target := filepath.Join(filepath.Dir(path), "synthetic-target.jsonl")
	if err := os.WriteFile(target, legacy, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path+".holds.jsonl"); err != nil {
		t.Fatal(err)
	}
	e.restoreAccountingHolds()
	if !e.uncertainTickers["*"] {
		t.Fatal("unexpected source symlink did not block duplicate operations")
	}
	after, _ := os.ReadFile(target)
	if !bytes.Equal(after, legacy) {
		t.Fatal("source symlink target was modified")
	}
}

func TestAccountingOriginalActualFinalGuardReceiptsAndOfflineCLI(t *testing.T) {
	for _, kind := range []string{"financial", "uncertain"} {
		t.Run(kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "engine.json")
			b := &revocationEngineBroker{snapshotBroker: validSnapshotBroker(), t: t, path: path}
			e := recoveryEngine(t, path, b, nil)
			e.RestoreState()
			b.beforePost = func() {
				e.mu.Lock()
				defer e.mu.Unlock()
				if kind == "financial" {
					e.accountingHaltLocked("A", "late original financial event")
				} else {
					e.uncertainExecutionLocked("A", "late original uncertain request")
				}
			}
			a := freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, time.Now())
			if err := e.place(context.Background(), a, nil); err == nil || b.entered != 1 || b.effects != 0 {
				t.Fatal("actual final guard failed to revoke dispatch", err)
			}
			data, err := os.ReadFile(path + ".entry-preflights.jsonl")
			if err != nil {
				t.Fatal(err)
			}
			pairs, err := readEntryPreflights(bytes.NewReader(data), 64<<20)
			if err != nil || len(pairs) != 1 {
				t.Fatal(err)
			}
			checks := pairs[0].Concluded.AccountingChecks
			if len(checks) < 4 || checks[len(checks)-1].Stage != "adapter_guard_begin" ||
				checks[len(checks)-1].Outcome != map[string]string{"financial": "entry_denied", "uncertain": "uncertain_denied"}[kind] {
				t.Fatal("actual original final read not retained", checks)
			}
			raw, _, err := e.accountingOriginalEvidence()
			if err != nil {
				t.Fatal(err)
			}
			for i, check := range checks {
				report, err := replayAccountingOriginal(raw, &check)
				if err != nil || !report.GuardReadMatched || report.FullHoldProvenance || report.ExecutionAuthorized {
					t.Fatal("native final guard could not be replayed", err, report)
				}
				if root := os.Getenv("TRADERTIP_ACCOUNTING_ORIGINAL_EXPORT"); root != "" {
					folder := filepath.Join(root, kind, check.Stage)
					if err := os.MkdirAll(folder, 0700); err != nil {
						t.Fatal(err)
					}
					guard, _ := json.Marshal(check)
					expected, _ := json.Marshal(report)
					for name, input := range map[string][]byte{"journal.jsonl": raw, "read.json": guard, "expected.json": expected, "preflights.jsonl": data} {
						if err := os.WriteFile(filepath.Join(folder, name), input, 0600); err != nil {
							t.Fatal(err)
						}
					}
				}
				if i == len(checks)-1 {
					guard, _ := json.Marshal(check)
					readPath := filepath.Join(t.TempDir(), "guard.json")
					if err := os.WriteFile(readPath, guard, 0600); err != nil {
						t.Fatal(err)
					}
					var out, stderr bytes.Buffer
					if err := runAccountingOriginalCheck([]string{"--journal", path + ".holds.jsonl", "--expected-journal-sha256", adaptiveSourceHash(raw),
						"--read", readPath, "--expected-read-sha256", adaptiveSourceHash(guard)}, &out, &stderr); err != nil {
						t.Fatal("actual offline CLI failed", err)
					}
				}
			}
		})
	}
}

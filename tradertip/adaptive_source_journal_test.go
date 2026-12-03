package main

import (
	"bytes"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/trades"
)

func adaptiveSourceRows(t *testing.T, raw []byte) []adaptiveSourceRecord {
	t.Helper()
	var rows []adaptiveSourceRecord
	for _, line := range bytes.Split(bytes.TrimSpace(raw), []byte("\n")) {
		var row adaptiveSourceRecord
		if err := json.Unmarshal(line, &row); err != nil {
			t.Fatal(err)
		}
		rows = append(rows, row)
	}
	return rows
}

func adaptiveSourceCoherent(rows []adaptiveSourceRecord, ref adaptiveSourceRef) ([]byte, adaptiveSourceRef) {
	var raw []byte
	prior, epoch := "", ""
	for i := range rows {
		rows[i].Sequence, rows[i].Previous, rows[i].Epoch = i+1, prior, epoch
		rows[i].ID = adaptiveSourceRecordID(rows[i])
		if epoch == "" {
			epoch = rows[i].ID
		}
		line, _ := json.Marshal(rows[i])
		raw = append(raw, append(line, '\n')...)
		prior = rows[i].ID
	}
	ref.Epoch, ref.HeadSHA256, ref.PrefixSHA256 = epoch, prior, adaptiveSourceHash(raw)
	ref.Bytes, ref.Records, ref.LastAt = len(raw), len(rows), rows[len(rows)-1].ObservedAt
	return raw, ref
}

func TestAdaptiveSourceOriginalInputsReasonsAndTransitionsReplay(t *testing.T) {
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .5, BlockWR: .5, MinTrades: 1})
	a.onDayStart(time.Now())
	if !a.loadRecent(adaptiveHoldRecoveryStore(t), time.Now().AddDate(0, 0, -14)) {
		t.Fatal("store load failed")
	}
	tr := admittedLearningTrade("second-loss", -10, time.Now().Add(-time.Second))
	a.account(tr)
	a.account(tr)
	future := trades.CopyTrade(tr)
	future.ExitTime = time.Now().Add(time.Hour).Format(time.RFC3339Nano)
	a.account(future)
	if !a.unblock("A") {
		t.Fatal("reset fixture absent")
	}
	a.restoreResets(a.stateJSON())
	a.account(adaptiveOutboxRejected(t))
	raw, ref, err := a.sourceEvidence()
	if err != nil {
		t.Fatal(err)
	}
	report, err := replayAdaptiveSource(raw, *ref)
	if err != nil {
		t.Fatal(err)
	}
	if report.Transitions != 9 || !report.CheckpointInputsObserved || !report.OriginalTransitionsReplayed || report.FullAdmissionProvenance || report.ExecutionAuthorized || report.ValidatedOOS || report.LiveApproved {
		t.Fatal("source replay omitted transitions or acquired unsupported authority", report)
	}
	reasons := map[string]int{}
	for _, row := range adaptiveSourceRows(t, raw) {
		if row.Phase == "END" {
			reasons[row.Reason]++
		}
	}
	for _, reason := range []string{"initialized", "day_advanced", "store_rebuilt", "accepted", "duplicate", "outcome_not_available", "ticker_reset", "checkpoint_restrictions_consumed", "unconfirmed_commission"} {
		if reasons[reason] != 1 {
			t.Fatal("original decision reason not retained", reason, reasons)
		}
	}
}

func TestAdaptiveSourceStoreRetainsRejectedInputsAndReadFailure(t *testing.T) {
	for _, failed := range []bool{false, true} {
		t.Run(map[bool]string{false: "rejected-rows", true: "read-failed"}[failed], func(t *testing.T) {
			a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .5})
			store := adaptiveHoldRecoveryStore(t)
			bad := adaptiveOutboxRejected(t)
			bad.ExitTime = time.Now().Add(-time.Second).Format(time.RFC3339Nano)
			if err := store.Add(bad); err != nil {
				t.Fatal(err)
			}
			if failed {
				// The declared read failure is a real filesystem error in this private store.
				day, _ := time.Parse(time.RFC3339Nano, bad.ExitTime)
				day = day.In(time.FixedZone("MSK", 10800))
				if err := os.WriteFile(filepath.Join(store.Dir(), day.Format("2006"), day.Format("01"), day.Format("02")+".json"), []byte("[broken"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			loaded := a.loadRecent(store, time.Now().AddDate(0, 0, -14))
			if loaded == failed || !a.status().NeedsRebuild {
				t.Fatal("fixture did not preserve the store uncertainty", a.status())
			}
			raw, ref, err := a.sourceEvidence()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := replayAdaptiveSource(raw, *ref); err != nil {
				t.Fatal(err)
			}
			rows := adaptiveSourceRows(t, raw)
			var input adaptiveRebuildInput
			if err := json.Unmarshal(rows[2].Input, &input); err != nil {
				t.Fatal(err)
			}
			if input.ReadFailed != failed || !failed && len(input.Rows) != 2 {
				t.Fatal("raw rejected slice was replaced by accepted history", input)
			}
		})
	}
}

func TestAdaptiveSourceOfflineCLIAndAPIBindOriginalReference(t *testing.T) {
	e, a, path, _ := adaptiveOutboxEngine(t, false)
	raw, ref, err := a.sourceEvidence()
	if err != nil {
		t.Fatal(err)
	}
	folder := t.TempDir()
	reference := filepath.Join(folder, "reference.json")
	refRaw, _ := json.Marshal(ref)
	if err := os.WriteFile(reference, refRaw, 0600); err != nil {
		t.Fatal(err)
	}
	journal := filepath.Join(path+".adaptive", ref.Epoch+".jsonl")
	args := []string{"--journal", journal, "--expected-journal-sha256", adaptiveSourceHash(raw), "--reference", reference, "--expected-reference-sha256", adaptiveSourceHash(refRaw)}
	var out, errs bytes.Buffer
	if err := runAdaptiveSourceCheck(args, &out, &errs); err != nil {
		t.Fatal(err)
	}
	var report adaptiveSourceReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil || !report.OriginalTransitionsReplayed || report.FullAdmissionProvenance || report.ExecutionAuthorized {
		t.Fatal("CLI acquired unsupported authority", err, report)
	}
	for _, flag := range []string{"--trade", "--live", "--sandbox"} {
		if err := runAdaptiveSourceCheck(append(append([]string{}, args...), flag), &out, &errs); err == nil {
			t.Fatal("offline verifier accepted a trading override", flag)
		}
	}
	d := &dashboard{eng: e}
	w := httptest.NewRecorder()
	d.apiAdaptiveHandler(w, httptest.NewRequest(http.MethodGet, "/api/adaptive", nil))
	var response adaptiveResp
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || response.Source == nil || response.Source.PrefixSHA256 != ref.PrefixSHA256 || !strings.Contains(response.Note, "полное подтверждение") {
		t.Fatal("API lost the bounded original reference", err, response)
	}
}

func TestAdaptiveSourceInputAndResourceFailureLatchWithoutLeakingPaths(t *testing.T) {
	for _, kind := range []string{"input", "budget", "bind"} {
		t.Run(kind, func(t *testing.T) {
			e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), &fakeBroker{}, nil)
			a := NewAdaptive(adaptiveConfig{Scale: .5})
			if kind == "bind" {
				if err := os.MkdirAll(e.statePath+".adaptive", 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(e.statePath+".adaptive", a.sourceEvents.epoch+".jsonl"), []byte("existing evidence"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			e.SetAdaptive(a)
			if kind == "input" {
				tr := admittedLearningTrade("unrepresentable", -10, time.Now().Add(-time.Second))
				tr.Score = math.NaN()
				e.accountAdaptiveOutcome(tr)
			}
			if kind == "budget" {
				a.mu.Lock()
				a.sourceEvents.last.Sequence = 20002
				a.mu.Unlock()
				e.accountAdaptiveOutcome(admittedLearningTrade("over-budget", -10, time.Now().Add(-time.Second)))
			}
			if !a.status().NeedsRebuild || e.checkAccountingOrder(Action{Ticker: "OTHER", IsBuy: true, Shares: 1}) == nil {
				t.Fatal("source evidence failure restored new exposure", kind)
			}
			if _, _, err := a.sourceEvidence(); err == nil || strings.Contains(err.Error(), e.statePath) {
				t.Fatal("invalid evidence was admitted or exposed a raw path", err)
			}
		})
	}
}

func TestAdaptiveSourceDurableOriginalOutboxAndRecoveryOrigins(t *testing.T) {
	e, a, path, store := adaptiveOutboxEngine(t, true)
	loss := admittedLearningTrade("pending-new-loss", -10, time.Now().Add(-time.Second))
	e.mu.Lock()
	e.closedOutbox = []trades.Trade{loss}
	e.mu.Unlock()
	adaptiveOutboxCheckpointOnly(t, e)
	r := recoveryEngine(t, path, &fakeBroker{}, store)
	b := NewAdaptive(a.cfg)
	r.SetAdaptive(b)
	r.RestoreState()
	raw, ref, err := b.sourceEvidence()
	if err != nil || !ref.Durable {
		t.Fatal("original file not durable", err)
	}
	if _, err := replayAdaptiveSource(raw, *ref); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, row := range adaptiveSourceRows(t, raw) {
		if row.Operation == "OUTCOME" && row.Phase == "BEGIN" {
			found = row.Origin == "RECOVERY"
		}
	}
	if !found {
		t.Fatal("recovery pretended to be initial/direct intake")
	}
	stored, err := os.ReadFile(filepath.Join(path+".adaptive", ref.Epoch+".jsonl"))
	if err != nil || !bytes.Equal(stored, raw) {
		t.Fatal("durable file differs", err)
	}
}

func TestAdaptiveSourceCoherentlyRehashedForgeriesAreRejected(t *testing.T) {
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .5})
	a.account(admittedLearningTrade("loss", -10, time.Now().Add(-time.Second)))
	raw, ref, err := a.sourceEvidence()
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"reason", "config", "outcome", "before", "after", "origin", "clock", "policy", "omit", "reorder", "partial"} {
		t.Run(kind, func(t *testing.T) {
			rows := adaptiveSourceRows(t, raw)
			switch kind {
			case "reason":
				rows[3].Reason = "duplicate"
			case "config":
				var c adaptiveConfigSource
				_ = json.Unmarshal(rows[0].Input, &c)
				c.Streak = 20
				rows[0].Input, _ = json.Marshal(c)
			case "outcome":
				var tr trades.Trade
				_ = json.Unmarshal(rows[2].Input, &tr)
				tr.PnL = 100
				rows[2].Input, _ = json.Marshal(tr)
			case "before":
				rows[2].Before = adaptiveSourceHash([]byte("forged"))
			case "after":
				rows[3].After = adaptiveSourceHash([]byte("forged"))
			case "origin":
				rows[2].Origin = "RESEARCH_TRAINING"
			case "clock":
				rows[2].Clock = rows[2].ObservedAt.Add(time.Hour)
			case "policy":
				rows[2].AdmissionVersion++
			case "omit":
				rows = rows[:2]
			case "reorder":
				rows[2], rows[3] = rows[3], rows[2]
			case "partial":
				rows = rows[:3]
			}
			forged, claimed := adaptiveSourceCoherent(rows, *ref)
			if _, err := replayAdaptiveSource(forged, claimed); err == nil {
				t.Fatal("coherent identity changes granted source coverage", kind)
			}
		})
	}
}

func TestAdaptiveSourceTamperedDurableFileLatchesIndependentHold(t *testing.T) {
	e, a, path, _ := adaptiveOutboxEngine(t, false)
	raw, ref, err := a.sourceEvidence()
	if err != nil {
		t.Fatal(err)
	}
	raw[10] ^= 1
	if err := os.WriteFile(filepath.Join(path+".adaptive", ref.Epoch+".jsonl"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.sourceEvidence(); err == nil {
		t.Fatal("tampered file received a durable source reference")
	}
	if e.checkAccountingOrder(Action{Ticker: "OTHER", IsBuy: true, Shares: 1}) == nil {
		t.Fatal("disabled sizing bypassed an observed evidence failure")
	}
}

func TestAdaptiveSourceIncompleteWriteAndUnloggedMutationStayUnverified(t *testing.T) {
	for _, kind := range []string{"pending", "history", "seen", "configuration"} {
		t.Run(kind, func(t *testing.T) {
			a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .5})
			a.account(admittedLearningTrade("owned", -10, time.Now().Add(-time.Second)))
			a.mu.Lock()
			switch kind {
			case "configuration":
				a.cfg.MinTrades++
			case "pending":
				_ = a.beginSourceLocked("OUTCOME", admittedLearningTrade("pending", -10, time.Now().Add(-time.Second)), time.Now(), "DIRECT")
			case "history":
				a.history[0].Reason = "unobserved replacement"
			case "seen":
				tr := trades.CopyTrade(a.seen["owned"])
				tr.Reason = "unobserved replacement"
				a.seen["owned"] = tr
			}
			a.mu.Unlock()
			if _, _, err := a.sourceEvidence(); err == nil {
				t.Fatal("incomplete or unlogged source granted coverage")
			}
		})
	}
}

func TestAdaptiveSourceRecordsNonfiniteConfigurationWithoutInvalidJSON(t *testing.T) {
	a := NewAdaptive(adaptiveConfig{Scale: math.NaN(), BlockWR: math.Inf(1)})
	raw, ref, err := a.sourceEvidence()
	if err != nil {
		t.Fatal(err)
	}
	if !a.status().NeedsRebuild || a.scale() != 0 {
		t.Fatal("invalid configuration lost safety restriction")
	}
	if _, err := replayAdaptiveSource(raw, *ref); err != nil {
		t.Fatal("raw float bits cannot be independently replayed", err)
	}
}

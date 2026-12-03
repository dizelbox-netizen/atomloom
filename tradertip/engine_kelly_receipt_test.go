package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/risk"
)

func kellyReceiptFixture(t *testing.T, mode string) (entryPreflightPair, []byte, []byte) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &preflightContextBroker{executionOriginBroker: &executionOriginBroker{workflowTestBroker: &workflowTestBroker{cash: 10000}, t: t, path: path}}
	s := kellyRawStore(t, kellyTenLosses(time.Now()))
	e := recoveryEngine(t, path, b, s)
	e.cfg.KellyCap, e.cfg.MaxShare = true, .2
	rc := e.rk.Config()
	rc.MaxPosShare = .2
	e.rk = risk.New(rc)
	if err := configureDecisionAudit(e, filepath.Join(filepath.Dir(path), "audit"), decisionParametersCode(), 8<<20); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.closeDecisionAudit() })
	if f := e.kellySizeFactor(); f != .2 {
		t.Fatal(f)
	}
	if mode != "allowed" {
		b.beforeGuard = func() {
			if mode == "risk-change" {
				rc.PerTradeRisk /= 2
				e.rk = risk.New(rc)
				return
			}
			if err := s.Add(kellyFinancialTrade("new-outcome", -10, time.Now().Add(-time.Second))); err != nil {
				t.Fatal(err)
			}
			if mode == "fresh-read" && e.kellySizeFactor() != .2 {
				t.Fatal("new complete calibration failed")
			}
		}
	}
	err := e.place(context.Background(), freshnessAction(t, Action{Ticker: "SBER", IsBuy: true, Shares: 3, Price: 100, StopDist: .05}, time.Now()), nil)
	refused := mode == "history-change" || mode == "risk-change"
	if (err != nil) != refused || (len(b.requests) == 0) != refused {
		t.Fatal("wrong native result", mode, err, len(b.requests))
	}
	raw, err := os.ReadFile(path + ".entry-preflights.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	submissions, err := os.ReadFile(path + ".submissions.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	pairs, err := readEntryPreflights(bytes.NewReader(raw), maxEntryPreflightJournalBytes)
	if err != nil || len(pairs) != 1 {
		t.Fatal("native receipt did not replay", mode, err)
	}
	return pairs[0], raw, submissions
}

func TestKellyReceiptNativeSourcesCapsAndAdapterRefusalsReplay(t *testing.T) {
	for _, mode := range []string{"allowed", "history-change", "risk-change", "fresh-read"} {
		t.Run(mode, func(t *testing.T) {
			pair, raw, submissions := kellyReceiptFixture(t, mode)
			result, err := verifyEntryPreflightBundle(raw, submissions, decisionParametersCode(), maxEntryPreflightJournalBytes)
			if err != nil || !result.Bindings[0].KellyFinalControlVerified || result.FullExecutionReady || result.ExecutionAuthorized || result.LiveApproved {
				t.Fatal("missing native final coverage or overstated readiness", err)
			}
			last := pair.Concluded.KellyChecks[len(pair.Concluded.KellyChecks)-1]
			if last.Stage != "adapter_guard" {
				t.Fatal("final observation was from an earlier engine checkpoint")
			}
			if mode == "history-change" || mode == "risk-change" {
				if last.Outcome != "control_stale" || pair.Concluded.Outcome != "adapter_guard_unsent" {
					t.Fatal("refusal source unavailable", last.Outcome)
				}
			} else if last.Kind != "capital" || last.CapitalCapacity != 400 || last.RiskCapacity != 20 || last.Notional != 300 || last.Outcome != "allowed" {
				t.Fatal("native Kelly arithmetic differs", last)
			}
			if mode == "fresh-read" && (len(pair.Prepared.KellySources) != 1 || len(pair.Concluded.KellySources) != 2) {
				t.Fatal("new admission replaced the original source")
			}
			if root := os.Getenv("TRADERTIP_KELLY_RECEIPT_EXPORT"); root != "" {
				folder := filepath.Join(root, mode)
				if err := os.MkdirAll(folder, 0700); err != nil {
					t.Fatal(err)
				}
				r, _ := json.Marshal(result)
				for name, value := range map[string][]byte{"preflights.jsonl": raw, "submissions.jsonl": submissions, "result.json": r} {
					if err := os.WriteFile(filepath.Join(folder, name), value, 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
		})
	}
}

func reencodeKellyPair(t *testing.T, pair entryPreflightPair) []byte {
	t.Helper()
	digest, err := preflightRecordDigest(pair.Prepared)
	if err != nil {
		t.Fatal(err)
	}
	pair.Concluded.Previous = digest
	return encodePreflightTestRecords(t, pair.Prepared, pair.Concluded)
}

func TestKellyReceiptRepinnedResealedTamperingRejected(t *testing.T) {
	original, _, _ := kellyReceiptFixture(t, "allowed")
	for name, edit := range map[string]func(*entryPreflightPair){
		"factor":       func(p *entryPreflightPair) { p.Concluded.KellyChecks[0].Gate.Control.Factor = 1 },
		"generation":   func(p *entryPreflightPair) { p.Concluded.KellyChecks[0].Gate.SourceGeneration++ },
		"epoch":        func(p *entryPreflightPair) { p.Concluded.KellyChecks[0].Gate.OutcomeEpoch++ },
		"source-ready": func(p *entryPreflightPair) { p.Concluded.KellyChecks[0].Gate.SourceReady = false },
		"risk":         func(p *entryPreflightPair) { p.Concluded.KellyChecks[0].Gate.ConfiguredRisk = .1 },
		"source": func(p *entryPreflightPair) {
			for id := range p.Concluded.KellySources {
				p.Concluded.KellySources[id] = `{}`
			}
		},
		"capital":  func(p *entryPreflightPair) { p.Concluded.KellyChecks[0].CapitalCapacity++ },
		"stop":     func(p *entryPreflightPair) { p.Concluded.KellyChecks[0].StopDistance /= 2 },
		"notional": func(p *entryPreflightPair) { p.Concluded.KellyChecks[0].Notional-- },
		"quantity": func(p *entryPreflightPair) { p.Concluded.KellyChecks[0].Action.Shares++ },
		"outcome":  func(p *entryPreflightPair) { p.Concluded.KellyChecks[0].Outcome = "cap_exceeded" },
		"future":   func(p *entryPreflightPair) { p.Concluded.KellyChecks[0].CompletedAt = p.Concluded.At.Add(time.Second) },
		"expiry": func(p *entryPreflightPair) {
			p.Concluded.KellyChecks[0].Gate.Control.ExpiresAt = p.Concluded.At.Add(time.Hour)
		},
		"missing": func(p *entryPreflightPair) { p.Concluded.KellyChecks = nil },
		"wrong-stage": func(p *entryPreflightPair) {
			p.Concluded.KellyChecks[len(p.Concluded.KellyChecks)-1].Stage = "pre_dispatch"
		},
		"required": func(p *entryPreflightPair) { p.Concluded.KellyRequired = nil },
		"unversioned": func(p *entryPreflightPair) {
			p.Prepared.Schema, p.Concluded.Schema = entryAdaptivePreflightRecordSchema, entryAdaptivePreflightRecordSchema
		},
	} {
		t.Run(name, func(t *testing.T) {
			raw, _ := json.Marshal(original)
			var pair entryPreflightPair
			_ = json.Unmarshal(raw, &pair)
			edit(&pair)
			if _, err := readEntryPreflights(bytes.NewReader(reencodeKellyPair(t, pair)), maxEntryPreflightJournalBytes); err == nil {
				t.Fatal("resealed changed Kelly observation accepted", name)
			}
		})
	}
}

func TestKellyReceiptLegacyHistoryCannotAcquireFinalCoverage(t *testing.T) {
	pair, _, submissions := kellyReceiptFixture(t, "allowed")
	for _, r := range []*entryPreflightRecord{&pair.Prepared, &pair.Concluded} {
		r.Schema = entryAdaptivePreflightRecordSchema
		r.KellyRequired, r.KellyAdapterGuardRequired, r.KellyChecks, r.KellySources = nil, nil, nil, nil
	}
	result, err := verifyEntryPreflightBundle(reencodeKellyPair(t, pair), submissions, decisionParametersCode(), maxEntryPreflightJournalBytes)
	if err != nil || result.Bindings[0].KellyFinalControlVerified || result.Bindings[0].KellyChecks != 0 || !result.Bindings[0].AdaptiveCapitalVerified {
		t.Fatal("legacy receipt failed compatibility or acquired new coverage", err)
	}
}

func TestKellyReceiptPublishedSourceIsImmutable(t *testing.T) {
	e, _, _, a := kellyFinalEngine(t)
	_, read := e.kellySizeFactorObserved(true)
	read.Input[0].RMultiple = 100000
	read.Admission.Accepted = 999
	read.Factor = 1
	basis, err := e.checkBrokerAccountEvidence(a, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.checkKellyCapital(a, basis, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := verifyKellyEntryChecks(basis.preflight, basis.kellySources, basis.kellyChecks); err != nil {
		t.Fatal("caller mutation changed original private source", err)
	}
	if basis.kellyChecks[0].Gate.Control.Factor != .2 {
		t.Fatal("public read changed private limit")
	}
}

func TestKellyReceiptCommonChainLinksOnlyVersionedNativeChecks(t *testing.T) {
	in := runtimeChainFixture(t, true, "kelly-losses")
	r, err := verifyRuntimeChain(in)
	if err != nil || !r.Cycles[0].Actions[0].KellyFinalControlVerified || r.Cycles[0].Actions[0].KellyFinalChecks < 5 || r.Cycles[0].Actions[0].FullSizingVerified {
		t.Fatal("native request lost final Kelly lineage", err)
	}
	for _, gap := range r.MissingBindings {
		if gap == "kelly_independent_final_control" {
			t.Fatal("verified final control still missing")
		}
	}
	if r.FullProfileReady || r.ExecutionAuthorized || r.LiveApproved {
		t.Fatal("one Kelly binding promoted incomplete product")
	}
}

func TestKellyReceiptCommonChainLegacyDoesNotLoseReleaseGap(t *testing.T) {
	in := runtimeChainFixture(t, true, "kelly-losses")
	pairs, err := readEntryPreflights(bytes.NewReader(in.Preflights), maxEntryPreflightJournalBytes)
	if err != nil || len(pairs) != 1 {
		t.Fatal(err)
	}
	pair := pairs[0]
	for _, r := range []*entryPreflightRecord{&pair.Prepared, &pair.Concluded} {
		r.Schema = entryAdaptivePreflightRecordSchema
		r.KellyRequired, r.KellyAdapterGuardRequired, r.KellyChecks, r.KellySources = nil, nil, nil, nil
	}
	in.Preflights = reencodeKellyPair(t, pair)
	r, err := verifyRuntimeChain(in)
	if err != nil || r.Cycles[0].Actions[0].KellyFinalControlVerified {
		t.Fatal("legacy common chain acquired final coverage", err)
	}
	found := false
	for _, gap := range r.MissingBindings {
		found = found || gap == "kelly_independent_final_control"
	}
	if !found {
		t.Fatal("missing original final control gap was silently removed")
	}
}

func TestKellyReceiptConsistentFactorCannotOverrideSourceMathematics(t *testing.T) {
	pair, _, _ := kellyReceiptFixture(t, "allowed")
	for _, r := range []*entryPreflightRecord{&pair.Prepared, &pair.Concluded} {
		next := map[string]string{}
		for _, raw := range r.KellySources {
			var source kellySizingRead
			_ = json.Unmarshal([]byte(raw), &source)
			source.Factor = 1
			w := kellyControlForRead(&source)
			source.ControlID = w.ID
			changed, _ := json.Marshal(source)
			next[w.ID] = string(changed)
			for i := range r.KellyChecks {
				r.KellyChecks[i].Gate.Control = &w
				if r.KellyChecks[i].Kind == "capital" {
					r.KellyChecks[i].CapitalCapacity, r.KellyChecks[i].RiskCapacity = 2000, 100
				}
			}
		}
		r.KellySources = next
	}
	if _, err := readEntryPreflights(bytes.NewReader(reencodeKellyPair(t, pair)), maxEntryPreflightJournalBytes); err == nil {
		t.Fatal("consistent factor, IDs and money overrides passed without an admitted advantage")
	}
}

func TestKellyReceiptSourceBudgetRefusesWithoutTruncationOrIntent(t *testing.T) {
	e, b, _, a := kellyFinalEngine(t)
	rows := kellyTenLosses(time.Now())
	for i := range rows {
		rows[i].Reason = strings.Repeat("x", maxKellyReceiptSourceBytes/8)
	}
	// New isolated engine: history cannot be replaced in an attached controller.
	e = recoveryEngine(t, "", b, kellyRawStore(t, rows))
	e.cfg.KellyCap, e.cfg.MaxShare = true, .2
	rc := e.rk.Config()
	rc.MaxPosShare = .2
	e.rk = risk.New(rc)
	if f := e.kellySizeFactor(); f != .2 || e.kellyControl == nil || len(e.kellyControl.snapshot) <= maxKellyReceiptSourceBytes {
		t.Fatal("complete oversized source fixture not retained", f)
	}
	err := e.place(context.Background(), a, nil)
	if err == nil || b.buys != 0 || e.entryAttempts != 0 {
		t.Fatal("oversized evidence reached intent or broker", err, b.buys, e.entryAttempts)
	}
}

func TestKellyReceiptBusyObservationDoesNotWaitToLog(t *testing.T) {
	e, _, _, a := kellyFinalEngine(t)
	basis, err := e.checkBrokerAccountEvidence(a, false)
	if err != nil {
		t.Fatal(err)
	}
	e.mu.Lock()
	done := make(chan error, 1)
	go func() { done <- e.checkKellyGateObserved(a, basis, time.Now(), "pre_dispatch") }()
	select {
	case err := <-done:
		e.mu.Unlock()
		if err == nil {
			t.Fatal("busy control allowed entry")
		}
	case <-time.After(time.Second):
		e.mu.Unlock()
		t.Fatal("Kelly observation blocked merely to record its busy refusal")
	}
	if len(basis.kellyChecks) != 1 || basis.kellyChecks[0].Gate.Mode != "BUSY" || verifyKellyEntryChecks(basis.preflight, basis.kellySources, basis.kellyChecks) != nil {
		t.Fatal("busy refusal did not retain a truthful bounded observation")
	}
}

type missingKellyGuardBroker struct{ *executionOriginBroker }

func (b *missingKellyGuardBroker) SubmitOrderContext(_ context.Context, request broker.OrderRequest) (*broker.Order, error) {
	// Deliberately broken adapter: no CheckSubmissionGuard invocation.
	return b.executionOriginBroker.SubmitOrder(request)
}

func TestKellyReceiptMissingDeclaredAdapterGuardHoldsFurtherEntries(t *testing.T) {
	e, _, _, a := kellyFinalEngine(t)
	a.Ticker, a.EntryDecision = "SBER", nil
	a = freshnessAction(t, a, time.Now())
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &missingKellyGuardBroker{executionOriginBroker: &executionOriginBroker{workflowTestBroker: &workflowTestBroker{cash: 10000}, t: t, path: path}}
	e.br = b
	e.SetStatePath(path)
	if err := configureDecisionAudit(e, filepath.Join(filepath.Dir(path), "audit"), decisionParametersCode(), 8<<20); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.closeDecisionAudit() })
	if err := e.place(context.Background(), a, nil); err != nil || len(b.requests) != 1 || b.cash != 9700 {
		t.Fatal("broken-adapter fixture did not preserve actual returned fill", err, b.cash)
	}
	a.Ticker = "B"
	a = freshnessAction(t, a, time.Now())
	if err := e.place(context.Background(), a, nil); err == nil || len(b.requests) != 1 {
		t.Fatal("missing native adapter guard permitted further entries", err)
	}
	raw, err := os.ReadFile(path + ".entry-preflights.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := readEntryPreflights(bytes.NewReader(raw), maxEntryPreflightJournalBytes); err == nil || !bytes.Contains(raw, []byte("original_final_kelly_observation_invalid")) {
		t.Fatal("unobserved adapter execution was reported verified")
	}
}

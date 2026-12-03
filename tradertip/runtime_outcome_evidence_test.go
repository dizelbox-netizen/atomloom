package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/filljournal"
	"tradertip/internal/model"
	"tradertip/internal/researchstore"
	"tradertip/internal/trades"
)

func runtimeOutcomeFixture(t *testing.T) (trades.Trade, []byte, time.Time) {
	t.Helper()
	at := time.Date(2026, 9, 1, 10, 0, 0, 0, time.UTC)
	tr := admittedLearningTrade("observed-only", -10, at)
	entry, _ := time.Parse(time.RFC3339Nano, tr.EntryTime)
	d, err := trades.SealEntryDecision(trades.EntryDecision{At: entry.Add(-time.Second), Ticker: tr.Ticker, Buy: true,
		ReferencePrice: tr.EntryPrice, Ind: make([]float64, 14), Strats: make([]float64, 15)})
	if err != nil {
		t.Fatal(err)
	}
	tr.EntryDecision, tr.Ind, tr.EntryStrats = d, append([]float64(nil), d.Ind...), append([]float64(nil), d.Strats...)
	basis := &trades.InitialRiskBasis{Schema: trades.InitialRiskSchema, Convention: trades.InitialRiskConvention, Ticker: tr.Ticker, OpenedShares: tr.Qty}
	var raw []byte
	for i, event := range []struct {
		at    time.Time
		price float64
	}{{entry, tr.EntryPrice}, {at, tr.ExitPrice}} {
		o := &filljournal.OrderEvidence{OrderID: tr.ID + []string{"-entry", "-exit"}[i], Ticker: tr.Ticker, Buy: i == 0,
			RequestedShares: tr.Qty, CumulativeShares: tr.Qty, CumulativeNotional: event.price * float64(tr.Qty), CumulativeCommission: .5}
		if i == 0 {
			o.SizingLimitPrice, o.SizingStopDist, o.EntryDecision = tr.EntryPrice, .05, trades.CopyEntryDecision(d)
			leg := trades.InitialRiskLeg{OrderID: o.OrderID, At: event.at.Format(time.RFC3339Nano), Shares: tr.Qty,
				RequestedShares: tr.Qty, CumulativeShares: tr.Qty, CumulativeNotional: o.CumulativeNotional,
				FillPrice: event.price, LimitPrice: o.SizingLimitPrice, StopDist: o.SizingStopDist}
			amount, err := leg.NominalRisk()
			if err != nil {
				t.Fatal(err)
			}
			basis.Legs, basis.NominalRub = []trades.InitialRiskLeg{leg}, amount
		}
		r := filljournal.Record{Version: 1, Ticker: tr.Ticker, Buy: i == 0, Shares: tr.Qty, Price: event.price, Fee: .5, FeeSource: "broker", At: event.at, Order: o}
		encoded, _ := json.Marshal(r)
		raw = append(raw, append(encoded, '\n')...)
	}
	if err := basis.Seal(); err != nil {
		t.Fatal(err)
	}
	tr.InitialRisk, tr.RMultiple = basis, tr.PnL/basis.NominalRub
	return tr, raw, at
}

func runtimeOutcomeCatalogueBytes(t *testing.T, rows []trades.Trade) []byte {
	t.Helper()
	raw, err := json.Marshal(runtimeOutcomeCatalogue{Datasets: [][]trades.Trade{rows}})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestRuntimeOutcomeExactSourcesAndResealedRiskRemainDistinct(t *testing.T) {
	tr, fills, at := runtimeOutcomeFixture(t)
	rows, admission := prepareKellyHistory([]trades.Trade{tr}, at)
	if len(rows) != 1 {
		t.Fatal(admission)
	}
	b, err := matchRuntimeOutcomeSource(context.Background(), "kelly", "synthetic-control", admission.DatasetSHA256, at, 1, rows, rows, fills, true, true)
	if err != nil || !b.ObservedSourcesMatched || b.EntryRiskMatched != 1 || b.EntryDecisionMatched != 1 {
		t.Fatal(b, err)
	}
	exportOutcomeEvidence(t, "good", tr, fills, at)
	tr.InitialRisk.Legs[0].StopDist = .1
	tr.InitialRisk.NominalRub = 100
	_ = tr.InitialRisk.Seal()
	tr.RMultiple = tr.PnL / 100
	exportOutcomeEvidence(t, "changed-risk", tr, fills, at)
	rows, admission = prepareKellyHistory([]trades.Trade{tr}, at)
	if len(rows) != 1 {
		t.Fatal("negative control must pass internal admission", admission)
	}
	b, err = matchRuntimeOutcomeSource(context.Background(), "kelly", "synthetic-control", admission.DatasetSHA256, at, 1, rows, rows, fills, true, true)
	if err != nil || b.ObservedSourcesMatched || b.CashMatched != 1 || b.EntryRiskMatched != 0 || b.EntryDecisionMatched != 1 {
		t.Fatal(b, err)
	}
}

func exportOutcomeEvidence(t *testing.T, name string, tr trades.Trade, fills []byte, at time.Time) {
	t.Helper()
	if root := os.Getenv("TRADERTIP_OUTCOME_EVIDENCE_EXPORT"); root != "" {
		if err := os.MkdirAll(root, 0700); err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal([]trades.Trade{tr})
		meta, _ := json.Marshal(struct{ AsOf time.Time }{at})
		for suffix, data := range map[string][]byte{"-trades.json": raw, "-fills.jsonl": fills, "-meta.json": meta} {
			if err := os.WriteFile(filepath.Join(root, name+suffix), data, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestRuntimeOutcomeAllOriginalReadStagesUseTheirOwnDatasets(t *testing.T) {
	tr, fills, at := runtimeOutcomeFixture(t)
	rows := []trades.Trade{tr}
	an, _ := model.NewAnalyzer("")
	an.Rebuild(rows)
	snapshot, err := an.Snapshot()
	if err != nil || snapshot.Info().Trades != 1 {
		t.Fatal(err)
	}
	a := NewAdaptive(adaptiveConfig{Streak: 1, Scale: .5})
	a.onDayStart(at)
	a.account(tr)
	adaptive, err := a.snapshot(at.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	_, admission := prepareKellyHistory(rows, at)
	kr := &kellySizingRead{Schema: kellySizingSchema, Enabled: true, Mode: "CAPTURED", At: at, Input: rows, Admission: admission}
	experience, _ := json.Marshal(experienceConsumption{Mode: "FROZEN_RESEARCH", Model: string(snapshot.Artifact()), At: at})
	blocking, _ := json.Marshal(adaptiveBlockingRead{Mode: "CAPTURED", State: string(adaptive.Artifact()), CapturedAt: at.Add(time.Minute)})
	cycle := &runtimeCycle{profile: decisionParameterAuditRecord{ExperienceObservation: string(experience), AdaptiveObservation: string(blocking)},
		sizing: map[int]decisionAuditRecord{0: {AdaptiveSizing: &adaptiveSizingRead{Mode: "CAPTURED", State: string(adaptive.Artifact()), CapturedAt: at.Add(time.Minute), Kelly: kr}}}}
	krRaw, _ := json.Marshal(kr)
	pairs := map[string]entryPreflightPair{"request": {Concluded: entryPreflightRecord{AdaptiveChecks: []adaptiveCapitalCheck{{Control: adaptiveControlRead{Mode: "CAPTURED", State: string(adaptive.Artifact()), CapturedAt: at.Add(time.Minute)}}}, KellySources: map[string]string{"control": string(krRaw)}}}}
	in := runtimeChainInputs{Fills: fills, OutcomeHistories: runtimeOutcomeCatalogueBytes(t, rows)}
	result := runtimeChainResult{}
	if err := verifyRuntimeOutcomeEvidence(in, []string{"cycle"}, map[string]*runtimeCycle{"cycle": cycle}, pairs, &result, map[string]bool{}); err != nil {
		t.Fatal(err)
	}
	if len(result.OutcomeEvidence) != 6 {
		t.Fatal(result)
	}
	for _, b := range result.OutcomeEvidence {
		if !b.ObservedSourcesMatched || b.CashMatched != 1 || b.EntryDecisionMatched != 1 {
			t.Fatal(b)
		}
	}
	if result.FullProfileReady || result.ExecutionAuthorized || result.LiveApproved || result.ValidatedOOS {
		t.Fatal("source matching granted authority")
	}
	// Same snapshot with a missing catalogue cannot be replaced by other history.
	in.OutcomeHistories = []byte(`{"datasets":[]}`)
	missing := runtimeChainResult{}
	if err := verifyRuntimeOutcomeEvidence(in, []string{"cycle"}, map[string]*runtimeCycle{"cycle": cycle}, pairs, &missing, map[string]bool{}); err != nil {
		t.Fatal(err)
	}
	for _, b := range missing.OutcomeEvidence {
		if b.Consumer != "kelly_sizing" && b.Consumer != "kelly_final_capital" && (b.DatasetMatched || b.ExpectedRecords != 1) {
			t.Fatal(b)
		}
	}
}

func TestRuntimeOutcomeFullChainMissingOriginalFillsNeverBecomesCoverage(t *testing.T) {
	in := runtimeChainFixture(t, true, "kelly-losses")
	legacy, err := verifyRuntimeChain(in)
	if err != nil {
		t.Fatal(err)
	}
	if legacy.OutcomeEvidence != nil || legacy.Schema != "recorded-runtime-chain-v1" {
		t.Fatal("legacy format changed")
	}
	in.OutcomeHistories = []byte(`{"datasets":[]}`)
	r, err := verifyRuntimeChain(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.OutcomeEvidence) < 2 || r.Schema != "recorded-runtime-chain-v2-outcome-sources" {
		t.Fatal(r)
	}
	for _, b := range r.OutcomeEvidence {
		if b.ObservedSourcesMatched || b.ExpectedRecords != 10 || b.CashMatched != 0 || b.Status != "SOURCE_GAPS" {
			t.Fatal(b)
		}
	}
	again, err := verifyRuntimeChain(in)
	if err != nil || !reflect.DeepEqual(r, again) {
		t.Fatal("nondeterministic evidence", err)
	}
	if r.Inputs["outcomeHistories"] != researchstore.Hash(in.OutcomeHistories) || r.FullProfileReady || r.ExecutionAuthorized {
		t.Fatal("unbound input or authority")
	}
	exportRuntimeChain(t, in, r, "outcome-source-gaps")
}

func TestRuntimeOutcomeCatalogueRejectsNullDuplicatesUnknownFieldsAndUnconsumed(t *testing.T) {
	for _, raw := range []string{`null`, `{}`, `{"datasets":null}`, `{"datasets":[null]}`, `{"datasets":[[],[]]}`, `{"datasets":[],"extra":1}`, `{"datasets":[],"datasets":[]}`} {
		if _, err := parseRuntimeOutcomeCatalogue([]byte(raw)); err == nil {
			t.Fatal("invalid catalogue accepted", raw)
		}
	}
	in := runtimeChainFixture(t, false)
	in.OutcomeHistories = runtimeOutcomeCatalogueBytes(t, []trades.Trade{})
	if _, err := verifyRuntimeChain(in); err == nil {
		t.Fatal("unconsumed dataset accepted")
	}
}

func TestRuntimeOutcomeCLIRequiresCataloguePinAndPreservesSource(t *testing.T) {
	in := runtimeChainFixture(t, false)
	root := t.TempDir()
	args := []string{"--code-sha256", in.CodeID}
	for name, raw := range map[string][]byte{"audit": in.Events, "profiles": in.Profiles, "preflights": in.Preflights, "submissions": in.Submissions, "fills": in.Fills, "checkpoint": in.Checkpoint} {
		path := filepath.Join(root, name+".json")
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		args = append(args, "--"+name, path, "--expected-"+name+"-sha256", researchstore.Hash(raw))
	}
	path := filepath.Join(root, "outcomes.json")
	raw := []byte(`{"datasets":[]}`)
	_ = os.WriteFile(path, raw, 0600)
	var out, stderr bytes.Buffer
	for _, extra := range [][]string{{"--outcome-histories", path}, {"--expected-outcome-histories-sha256", researchstore.Hash(raw)}, {"--outcome-histories", path, "--expected-outcome-histories-sha256", decisionTestCode}} {
		if err := runRuntimeChainCheck(append(append([]string(nil), args...), extra...), &out, &stderr); err == nil || out.Len() != 0 {
			t.Fatal("missing or wrong catalogue identity accepted")
		}
	}
	args = append(args, "--outcome-histories", path, "--expected-outcome-histories-sha256", researchstore.Hash(raw))
	if err := runRuntimeChainCheck(args, &out, &stderr); err != nil {
		t.Fatal(err)
	}
	var result runtimeChainResult
	_ = json.Unmarshal(out.Bytes(), &result)
	if result.Schema != "recorded-runtime-chain-v2-outcome-sources" || result.ExecutionAuthorized {
		t.Fatal(result)
	}
	retained, _ := os.ReadFile(path)
	if !bytes.Equal(raw, retained) {
		t.Fatal("source catalogue changed")
	}
}

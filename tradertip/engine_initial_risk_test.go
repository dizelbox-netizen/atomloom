package main

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/trades"
)

func TestInitialRiskNativeEvidenceAndProtectionRemainSeparate(t *testing.T) {
	tr := initialRiskNativeRegression(t, []Action{
		{Ticker: "A", IsBuy: true, Shares: 5, Price: 100, StopDist: .02},
		{Ticker: "A", IsBuy: true, Shares: 5, Price: 102, StopDist: 2.0 / 102},
		{Ticker: "A", Shares: 10, Price: 100},
	})
	if tr.InitialRisk == nil || len(tr.InitialRisk.Legs) != 2 || tr.InitialRisk.NominalRub != 20 || trades.VerifyInitialRisk(tr, time.Now()) != nil {
		t.Fatal("original per-fill source not retained", tr)
	}
	if root := os.Getenv("TRADERTIP_INITIAL_RISK_EXPORT"); root != "" {
		if err := os.MkdirAll(root, 0700); err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(tr)
		if err := os.WriteFile(filepath.Join(root, "tighter-addition.json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestInitialRiskLooserAdditionKeepsDeclaredNominalConvention(t *testing.T) {
	tr := initialRiskNativeRegression(t, []Action{
		{Ticker: "A", IsBuy: true, Shares: 5, Price: 100, StopDist: .02},
		{Ticker: "A", IsBuy: true, Shares: 5, Price: 102, StopDist: 7.0 / 102},
		{Ticker: "A", Shares: 10, Price: 100},
	})
	// 5*2 + 5*7 = 45: a tighter protective floor is not a rewritten sizing plan.
	if tr.InitialRisk == nil || tr.InitialRisk.NominalRub != 45 || math.Abs(tr.RMultiple-(-10.0/45)) > 1e-12 {
		t.Fatal("declared nominal convention changed", tr.RMultiple)
	}
}

func TestInitialRiskRestartCannotUseLaterStopMap(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "engine.json")
	b := &initialRiskFixtureBroker{fillStopBroker: fillStopBroker{first: -1}}
	e := fillStopEngine(t, path, b, false)
	s, err := trades.NewStore(filepath.Join(root, "trades"))
	if err != nil {
		t.Fatal(err)
	}
	e.SetTrades(s)
	if err := e.place(context.Background(), freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 10, Price: 100, StopDist: .02}, time.Now()), nil); err != nil {
		t.Fatal(err)
	}
	e.stops["A"], e.entryStops["A"] = 99.5, .005
	e.saveState()
	r := fillStopEngine(t, path, b, false)
	r.SetTrades(s)
	r.RestoreState()
	if r.ledger["A"].initialRisk == nil || r.ledger["A"].initialRisk.NominalRub != 20 || r.stops["A"] != 99.5 {
		t.Fatal("restore rewrote initial risk or loosened protection")
	}
	if err := r.place(context.Background(), Action{Ticker: "A", Shares: 10, Price: 99}, nil); err != nil {
		t.Fatal(err)
	}
	rows, err := s.All()
	if err != nil || len(rows) != 1 || rows[0].RMultiple != -.5 {
		t.Fatal("later stop changed initial R", rows, err)
	}
}

func TestInitialRiskCorruptedCheckpointHoldsEntriesPreservesPosition(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := fillStopEngine(t, path, &initialRiskFixtureBroker{fillStopBroker: fillStopBroker{first: -1}}, false)
	if err := e.place(context.Background(), freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 10, Price: 100, StopDist: .02}, time.Now()), nil); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var state map[string]any
	_ = json.Unmarshal(raw, &state)
	state["ledger"].(map[string]any)["A"].(map[string]any)["initialRisk"].(map[string]any)["NominalRub"] = 1.0
	raw, _ = json.Marshal(state)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	r := fillStopEngine(t, path, &fakeBroker{}, false)
	r.RestoreState()
	if r.ledger["A"] == nil || r.ledger["A"].qty != 10 || r.accountingIssues["A"] == "" {
		t.Fatal("corrupt initial risk erased position or permitted entries")
	}
	if err := r.checkAccountingOrder(Action{Ticker: "A", Shares: 5, Price: 100}); err != nil {
		t.Fatal("known reduction blocked", err)
	}
}

func TestInitialRiskLiveKellyRejectsLegacyButOfflineLegacyRemainsReadable(t *testing.T) {
	at := time.Now()
	rows := kellyTenLosses(at)
	for i := range rows {
		rows[i].InitialRisk = nil
	}
	factor, report, issue := evaluateKellyHistory(rows, at, .01)
	if factor != 0 || issue != "history_quarantined" || report.Excluded["original_initial_risk_unavailable_or_invalid"] != 10 {
		t.Fatal("unproven legacy R entered current Kelly", factor, issue)
	}
	factor, report, issue = evaluateKellyHistoryPolicy(rows, at, .01, false, trades.LegacyLearningPolicyVersion)
	if factor != .2 || issue != "" {
		t.Fatal("legacy arithmetic positive control unavailable")
	}
	read := &kellySizingRead{Schema: legacyVersionedKellySizingSchema, StartedAt: at, At: at, CompletedAt: time.Now(), Enabled: true, Mode: "CAPTURED", PerTradeRisk: .01,
		Factor: factor, Before: 5, After: 1, Input: rows, Admission: report, SourceGeneration: 1}
	if err := verifyKellySizingRead(read, at, time.Now(), true, .01); err != nil {
		t.Fatal("historical read lost compatibility", err)
	}
}

func TestInitialRiskPartialExecutionRestartDeduplicatesRisk(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "engine.json")
	b := &initialRiskFixtureBroker{fillStopBroker: fillStopBroker{first: 3, fill: 100}}
	e := fillStopEngine(t, path, b, false)
	s, err := trades.NewStore(filepath.Join(root, "trades"))
	if err != nil {
		t.Fatal(err)
	}
	e.SetTrades(s)
	if err := e.place(context.Background(), freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 10, Price: 102, StopDist: 4.0 / 102}, time.Now()), nil); err != nil {
		t.Fatal(err)
	}
	if e.ledger["A"].initialRisk.NominalRub != 6 {
		t.Fatal("partial risk not based on executed shares")
	}
	zero := 0.0
	b.state = broker.OrderState{FilledShares: 7, Price: 100, Status: statusCanceled, Commission: &zero}
	r := fillStopEngine(t, path, b, false)
	r.SetTrades(s)
	r.RestoreState()
	p := r.pending[0]
	for i := 0; i < 2; i++ {
		if err := r.refreshFinalFill(p); err != nil {
			t.Fatal(err)
		}
	}
	if r.ledger["A"].initialRisk.NominalRub != 14 || len(r.ledger["A"].initialRisk.Legs) != 2 || r.ledger["A"].qty != 7 {
		t.Fatal("restart or repeated refresh duplicated risk")
	}
	if err := r.place(context.Background(), Action{Ticker: "A", Shares: 7, Price: 99}, nil); err != nil {
		t.Fatal(err)
	}
	rows, err := s.All()
	if err != nil || len(rows) != 1 || rows[0].RMultiple != -.5 || rows[0].InitialRisk.NominalRub != 14 {
		t.Fatal("partial execution risk lost at close", rows, err)
	}
}

type initialRiskFeeBroker struct{ initialRiskFixtureBroker }

func (b *initialRiskFeeBroker) Buy(ticker string, shares int, limit float64) (*broker.Order, error) {
	o, err := b.initialRiskFixtureBroker.Buy(ticker, shares, limit)
	if o != nil {
		fee := 2.0
		o.Commission = &fee
	}
	return o, err
}
func (b *initialRiskFeeBroker) Sell(ticker string, shares int, limit float64) (*broker.Order, error) {
	o, err := b.initialRiskFixtureBroker.Sell(ticker, shares, limit)
	if o != nil {
		fee := 2.0
		o.Commission = &fee
	}
	return o, err
}

func TestInitialRiskNativeBothFeesChangeNumeratorOnly(t *testing.T) {
	root := t.TempDir()
	b := &initialRiskFeeBroker{initialRiskFixtureBroker: initialRiskFixtureBroker{fillStopBroker: fillStopBroker{first: -1}}}
	e := fillStopEngine(t, filepath.Join(root, "engine.json"), b, false)
	s, err := trades.NewStore(filepath.Join(root, "trades"))
	if err != nil {
		t.Fatal(err)
	}
	e.SetTrades(s)
	if err := e.place(context.Background(), freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 10, Price: 100, StopDist: .02}, time.Now()), nil); err != nil {
		t.Fatal(err)
	}
	if err := e.place(context.Background(), Action{Ticker: "A", Shares: 10, Price: 99}, nil); err != nil {
		t.Fatal(err)
	}
	rows, err := s.All()
	if err != nil || len(rows) != 1 || rows[0].Commission != 4 || rows[0].PnL != -14 || rows[0].InitialRisk.NominalRub != 20 || rows[0].RMultiple != -.7 || trades.VerifyInitialRisk(rows[0], time.Now()) != nil {
		t.Fatal("fees changed denominator or disappeared from net R", rows, err)
	}
}

func TestInitialRiskBetterFillBelowOriginalStopRemainsUnknown(t *testing.T) {
	root := t.TempDir()
	b := &initialRiskFixtureBroker{fillStopBroker: fillStopBroker{first: -1, fill: 97}}
	e := fillStopEngine(t, filepath.Join(root, "engine.json"), b, false)
	s, err := trades.NewStore(filepath.Join(root, "trades"))
	if err != nil {
		t.Fatal(err)
	}
	e.SetTrades(s)
	if err := e.place(context.Background(), freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 10, Price: 102, StopDist: 4.0 / 102}, time.Now()), nil); err != nil {
		t.Fatal(err)
	}
	if e.stops["A"] != 98 {
		t.Fatal("unknown risk loosened original protection")
	}
	if err := e.place(context.Background(), Action{Ticker: "A", Shares: 10, Price: 99}, nil); err != nil {
		t.Fatal(err)
	}
	rows, err := s.All()
	if err != nil || len(rows) != 1 || rows[0].PnL != 20 || rows[0].RMultiple != 0 || rows[0].InitialRisk == nil || rows[0].InitialRisk.Issue == "" {
		t.Fatal("nonpositive risk invented a positive denominator", rows, err)
	}
}

func TestInitialRiskEachPositionLifeHasOwnBasis(t *testing.T) {
	root := t.TempDir()
	e := fillStopEngine(t, filepath.Join(root, "engine.json"), &initialRiskFixtureBroker{fillStopBroker: fillStopBroker{first: -1}}, false)
	s, err := trades.NewStore(filepath.Join(root, "trades"))
	if err != nil {
		t.Fatal(err)
	}
	e.SetTrades(s)
	for _, distance := range []float64{.02, .05} {
		if err := e.place(context.Background(), freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 10, Price: 100, StopDist: distance}, time.Now()), nil); err != nil {
			t.Fatal(err)
		}
		if err := e.place(context.Background(), Action{Ticker: "A", Shares: 10, Price: 99}, nil); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := s.All()
	if err != nil || len(rows) != 2 {
		t.Fatal(err)
	}
	amounts := map[float64]bool{}
	for _, row := range rows {
		amounts[row.InitialRisk.NominalRub] = true
		if len(row.InitialRisk.Legs) != 1 {
			t.Fatal("previous life leaked into source")
		}
	}
	if !amounts[20] || !amounts[50] {
		t.Fatal("position lives shared original risk", amounts)
	}
}

func TestInitialRiskVerifiedBreakevenDiffersFromUnknownZeroR(t *testing.T) {
	at := time.Now()
	rows := kellyTenLosses(at)
	zero := kellyFinancialTrade("known-breakeven", 0, at.Add(-time.Second))
	rows = append(rows, zero)
	factor, report, issue := evaluateKellyHistory(rows, at, .01)
	if factor != .2 || issue != "" || report.Accepted != 11 {
		t.Fatal("confirmed breakeven quarantined valid history", factor, issue, report)
	}
	rows[10].InitialRisk = nil
	if factor, _, issue := evaluateKellyHistory(rows, at, .01); factor != 0 || issue != "history_quarantined" {
		t.Fatal("unknown zero R became a confirmed breakeven", factor, issue)
	}
}

func TestInitialRiskCannotBeBackdatedIntoLegacyKellySchema(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, kellyRawStore(t, kellyTenLosses(time.Now())))
	e.cfg.KellyCap = true
	start := time.Now()
	_, read := e.applyKellySizeObserved(5, true)
	read.Schema = legacyVersionedKellySizingSchema
	if err := verifyKellySizingRead(read, start, time.Now(), true, e.rk.Config().PerTradeRisk); err == nil {
		t.Fatal("new original-risk fields acquired a legacy schema without versioning")
	}
}

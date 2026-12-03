package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
	"tradertip/internal/tune"
)

func entryDecisionFixture(t *testing.T) (*Engine, *trades.Store) {
	t.Helper()
	dir := t.TempDir()
	store, err := trades.NewStore(filepath.Join(dir, "trades"))
	if err != nil {
		t.Fatal(err)
	}
	b := &fakeBroker{balance: 10000, bid: 99, ask: 100}
	e := recoveryEngine(t, filepath.Join(dir, "engine.json"), b, store)
	e.cfg.MaxShare = .1
	rc := risk.DefaultConfig()
	rc.TradeOnGap = true
	e.rk = risk.New(rc)
	e.SetManual(true)
	e.Cycle(context.Background(), &exitContinuationSource{price: 100}, mandatoryChoiceIndicator{strategy.Buy}, []Stock{{Ticker: "SBER"}}, 5, 2, 0, 0)
	if len(e.PendingOrders()) != 1 {
		t.Fatal("invalid decision fixture: no proposal")
	}
	return e, store
}

func TestEntryDecisionLateConfirmationDoesNotAdoptCurrentFeatures(t *testing.T) {
	e, store := entryDecisionFixture(t)
	e.prevInd["SBER"] = fillVec(-.7)
	e.prevScore["SBER"] = -.7
	e.prevVol["SBER"] = 7
	e.prevRegime["SBER"] = "future-regime"
	if err := e.Confirm(context.Background(), e.PendingOrders()[0].ID); err != nil {
		t.Fatal(err)
	}
	qty, _ := e.PositionOf("SBER")
	if err := e.place(context.Background(), Action{Ticker: "SBER", Shares: qty, Price: 101}, nil); err != nil {
		t.Fatal(err)
	}
	all, err := store.All()
	if err != nil || len(all) != 1 {
		t.Fatalf("missing close: %v", err)
	}
	if all[0].Score != .99 || all[0].Regime == "future-regime" || all[0].Vol == 7 {
		t.Fatalf("late confirmation adopted future context: %+v", all[0])
	}
}

func TestEntryDecisionMissingOriginalContextRemainsUnknown(t *testing.T) {
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "state.json"), &fakeBroker{}, nil)
	e.prevInd["SBER"], e.prevVol["SBER"] = fillVec(.7), 2
	e.prevRegime["SBER"] = "current-regime"
	if err := e.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100}, nil); err != nil {
		t.Fatal(err)
	}
	lp := e.ledger["SBER"]
	tr := makeClosedTrade(e, "SBER", lp, 101, false, "test", time.Now(), 1)
	if tr.ContextSource != "" {
		t.Fatal("a fill without original decision was labelled a decision snapshot")
	}
}

func TestEntryDecisionFillDoesNotWaitForDecisionGateLock(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	e.gateMu.Lock()
	done := make(chan struct{})
	go func() {
		e.fillMu.Lock()
		defer e.fillMu.Unlock()
		e.applyFillSerial("SBER", true, 10, 100, 0, "test", "", nil, time.Now(), false)
		close(done)
	}()
	timedOut := false
	select {
	case <-done:
	case <-time.After(200 * time.Millisecond):
		timedOut = true
	}
	e.gateMu.Unlock()
	<-done
	if timedOut {
		t.Fatal("fill waits for gateMu while holding engine state: lock inversion remains")
	}
}

func TestEntryDecisionScoreIsActualDecisionScore(t *testing.T) {
	e, _ := entryDecisionFixture(t)
	if err := e.Confirm(context.Background(), e.PendingOrders()[0].ID); err != nil {
		t.Fatal(err)
	}
	tr := makeClosedTrade(e, "SBER", e.ledger["SBER"], 101, false, "test", time.Now(), 1)
	if tr.Score != .99 {
		t.Fatalf("decision score .99 replaced with indicator mean: %g", tr.Score)
	}
}

func TestEntryDecisionFillEvidenceRetainsPolicyIdentity(t *testing.T) {
	p := &PendingOrder{Ticker: "SBER", IsBuy: true, OrderID: "order", Shares: 10, PolicyID: strings.Repeat("a", 64), PolicyContextID: strings.Repeat("b", 64)}
	raw, err := json.Marshal(orderFillEvidenceLocked(p))
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	if fields["policyId"] != p.PolicyID || fields["policyContextId"] != p.PolicyContextID {
		t.Fatal("fill evidence erased the known original policy identities")
	}
}

func TestEntryDecisionVWAPAndBreadthPresenceSurviveCheckpoint(t *testing.T) {
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "state.json"), &fakeBroker{}, nil)
	e.ledger["SBER"] = &ledgerPos{qty: 10, opened: 10, avg: 100, entryVwap: 99, entryVwapPct: 1.01, entryBreadth: .25, entryBreadthOK: true}
	e.saveState()
	r := recoveryEngine(t, e.statePath, &fakeBroker{}, nil)
	r.RestoreState()
	lp := r.ledger["SBER"]
	if lp.entryVwap != 99 || lp.entryVwapPct != 1.01 || !lp.entryBreadthOK {
		t.Fatal("checkpoint lost known entry VWAP or breadth presence")
	}
}

type entryDecisionDelayedBroker struct {
	fakeBroker
	state broker.OrderState
}

func (b *entryDecisionDelayedBroker) Buy(ticker string, qty int, price float64) (*broker.Order, error) {
	b.buys++
	return &broker.Order{ID: "entry-delay", Ticker: ticker, IsBuy: true, Shares: qty, Price: price, Status: broker.StatusWorking}, nil
}
func (b *entryDecisionDelayedBroker) OrderState(string) (*broker.OrderState, error) {
	s := b.state
	return &s, nil
}

func TestEntryDecisionPartialFillAndRestartKeepOriginalSnapshot(t *testing.T) {
	e, store := entryDecisionFixture(t)
	original := trades.CopyEntryDecision(e.PendingOrders()[0].EntryDecision)
	if original == nil {
		t.Fatal("no original decision")
	}
	b := &entryDecisionDelayedBroker{fakeBroker: fakeBroker{balance: 10000, bid: 99, ask: 100}, state: broker.OrderState{Status: broker.StatusWorking}}
	e.br = b
	if err := e.Confirm(context.Background(), e.PendingOrders()[0].ID); err != nil {
		t.Fatal(err)
	}
	requested := e.pending[0].Shares
	fee := .2
	b.state = broker.OrderState{Status: broker.StatusPartial, FilledShares: 2, Price: 100, Commission: &fee}
	e.prevInd["SBER"], e.prevVol["SBER"] = fillVec(-.8), 8
	e.tuneP = &fakeTuneProvider{version: "future-profile"}
	e.refreshWorking(context.Background())
	if e.ledger["SBER"].qty != 2 || !reflect.DeepEqual(e.ledger["SBER"].entryDecision, original) {
		t.Fatal("partial fill changed original context")
	}
	history := e.recordedOrderHistory(context.Background())
	if len(history.Rows) != 1 || history.Rows[0].FilledShares != 2 ||
		history.Rows[0].EntryDecisionID != original.ID || history.Rows[0].EntryStrategy != original.Strategy ||
		history.Rows[0].PolicyID != original.PolicyID || history.Rows[0].PolicyContextID != original.PolicyContextID {
		t.Fatalf("partial fill history lost its original decision: %+v", history)
	}
	r := recoveryEngine(t, e.statePath, b, store)
	r.RestoreState()
	r.tuneP = &fakeTuneProvider{version: "another-future-profile"}
	fee = .5
	b.state = broker.OrderState{Status: broker.StatusFilled, FilledShares: requested, Price: 100, Commission: &fee}
	r.refreshWorking(context.Background())
	if r.ledger["SBER"].qty != requested || !r.ledger["SBER"].entryCaptured || r.ledger["SBER"].entryDecisionIssue != "" {
		t.Fatal("same-order partials became a mixed decision")
	}
	history = r.recordedOrderHistory(context.Background())
	if len(history.Rows) != 1 || history.Rows[0].OrderID != "entry-delay" || history.Rows[0].RecordedDeltas != 2 ||
		history.Rows[0].FilledShares != requested || history.Rows[0].EntryDecisionID != original.ID {
		t.Fatalf("restored fill history lost its original decision: %+v", history)
	}
	if err := r.place(context.Background(), Action{Ticker: "SBER", Shares: requested, Price: 101, Reason: "проверка выхода"}, nil); err != nil {
		t.Fatal(err)
	}
	all, err := store.All()
	if err != nil || len(all) != 1 {
		t.Fatalf("missing trade: %v", err)
	}
	if all[0].EntryDecision == nil || all[0].EntryDecision.ID != original.ID || all[0].ProfileVersion != original.PolicyVersion || trades.ValidateRecordedDecision(all[0]) != nil {
		t.Fatalf("late/restarted fill changed provenance: %+v", all[0])
	}
	history = r.recordedOrderHistory(context.Background())
	if len(history.Rows) != 2 || history.Rows[0].IsBuy || history.Rows[0].EntryDecisionID != "" ||
		history.Rows[0].LastFillReason != all[0].Reason || all[0].Reason != "проверка выхода" {
		t.Fatalf("exit reason does not match the recorded close: %+v, %+v", history, all[0])
	}
}

func TestEntryDecisionCopiesDetachProposalAndTrade(t *testing.T) {
	e, _ := entryDecisionFixture(t)
	inputs := map[string]trades.EntryDecision{"SBER": *e.PendingOrders()[0].EntryDecision}
	d := inputs["SBER"]
	d.Ind = []float64{.1, .2}
	sealed, err := trades.SealEntryDecision(d)
	if err != nil {
		t.Fatal(err)
	}
	a := Action{Ticker: "OTHER", IsBuy: true, Shares: 1, Price: 100, EntryDecision: sealed}
	e.propose(a)
	sealed.Ind[0] = 9
	var stored *trades.EntryDecision
	for _, p := range e.pending {
		if p.Ticker == "OTHER" {
			stored = p.EntryDecision
		}
	}
	if stored == nil || stored.Ind[0] != .1 {
		t.Fatal("proposal aliases caller vectors")
	}
	tr := trades.Trade{EntryDecision: stored, Ind: []float64{.1}}
	cp := trades.CopyTrade(tr)
	cp.EntryDecision.Ind[0] = 7
	cp.Ind[0] = 7
	if tr.EntryDecision.Ind[0] != .1 || tr.Ind[0] != .1 {
		t.Fatal("copied trade aliases original proof")
	}
}

func TestEntryDecisionCorruptionCannotReachBroker(t *testing.T) {
	e, _ := entryDecisionFixture(t)
	b := e.br.(*fakeBroker)
	e.pending[0].EntryDecision.Score = .1
	if err := e.Confirm(context.Background(), e.pending[0].ID); err == nil || b.buys != 0 {
		t.Fatal("corrupt proof reached broker")
	}
}

func TestEntryDecisionMixedAddsAreNotSingleSignalEvidence(t *testing.T) {
	e, _ := entryDecisionFixture(t)
	e.br.(*fakeBroker).reportedCommission = new(float64)
	if err := e.Confirm(context.Background(), e.PendingOrders()[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := e.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 1, Price: 100}, nil); err != nil {
		t.Fatal(err)
	}
	lp := e.ledger["SBER"]
	tr := makeClosedTrade(e, "SBER", lp, 101, false, "test", time.Now(), 1)
	if lp.entryCaptured || tr.ContextSource != "" || tr.EntryDecisionIssue != "multiple_entry_decisions" {
		t.Fatal("mixed adds represented as one clean signal")
	}
}

func TestEntryDecisionCorruptCheckpointKeepsHold(t *testing.T) {
	e, _ := entryDecisionFixture(t)
	if err := e.Confirm(context.Background(), e.PendingOrders()[0].ID); err != nil {
		t.Fatal(err)
	}
	st, err := LoadEngineState(e.statePath)
	if err != nil {
		t.Fatal(err)
	}
	lp := st.Ledger["SBER"]
	lp.EntryDecision.Score = .1
	st.Ledger["SBER"] = lp
	if err := SaveEngineState(e.statePath, *st); err != nil {
		t.Fatal(err)
	}
	r := recoveryEngine(t, e.statePath, &fakeBroker{}, nil)
	r.RestoreState()
	if r.ledger["SBER"].entryCaptured || r.accountingIssues["*"] == "" || r.ledger["SBER"].qty == 0 {
		t.Fatal("corrupt context was trusted or position erased")
	}
}

func TestEntryDecisionLegacyFeeEvidenceDoesNotNeedFeatures(t *testing.T) {
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "state.json"), &fakeBroker{}, nil)
	var tr trades.Trade
	e.onClosed = func(closed trades.Trade) { tr = closed }
	e.applyFillSerial("SBER", true, 10, 100, 1, "entry", "", nil, time.Now(), false, "broker")
	// Complete the actual lifecycle rather than fabricating a closed record
	// while the ten shares are still held.
	e.applyFillSerial("SBER", false, 10, 101, 1, "exit", "", nil, time.Now(), false, "broker")
	if tr.CommissionSource != "broker" || tr.ContextSource != "" || tr.EntryDecisionIssue != "missing_entry_decision" {
		t.Fatal("fee confirmation confused with feature provenance")
	}
	if trades.LearningOutcomeExclusionVersion(tr, time.Now(), trades.LegacyLearningPolicyVersion) != "invalid_entry_decision" {
		t.Fatal("legacy context diagnosis changed")
	}
	if trades.LearningOutcomeExclusion(tr, time.Now()) != "unattributed_execution" {
		t.Fatal("unattributed fill entered current financial learning")
	}
}

func TestEntryDecisionInputSnapshotPrecedesGateMutation(t *testing.T) {
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "state.json"), &fakeBroker{}, nil)
	now := time.Now()
	e.gateCtx["SBER"] = &gateCounts{peak: 2, last: now.Add(-time.Minute)}
	e.gateMu.Lock()
	q := Quote{Ticker: "SBER", Price: 100, Score: .9, Indicators: []float64{.2}}
	inputs := e.entryDecisionInputs([]Quote{q}, now, nil)
	e.gateCtx["SBER"].peak = 7
	q.Indicators[0] = 9
	e.gateMu.Unlock()
	acts := []Action{{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100}}
	attachEntryDecisions(acts, map[string]int{}, inputs)
	if acts[0].EntryDecision == nil || acts[0].EntryDecision.GatePeak != 2 || acts[0].EntryDecision.Ind[0] != .2 {
		t.Fatal("post-decision mutation changed inputs")
	}
}

func TestEntryDecisionSealsOriginalAIObservationIDs(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	now := time.Now()
	q := clientFreshnessQuote(now)
	q.aiObservationID, q.forecastObservationID, q.ai2ObservationID =
		strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)
	acts := []Action{{Ticker: q.Ticker, IsBuy: true, Shares: 1, Price: q.Price}}
	e.recordCycleEntryDecisions(acts, nil, e.entryDecisionInputs([]Quote{q}, now, nil), []Quote{q})
	raw, err := json.Marshal(acts[0].EntryDecision)
	if err != nil {
		t.Fatal(err)
	}
	var saved trades.EntryDecision
	if err := json.Unmarshal(raw, &saved); err != nil || saved.Validate() != nil ||
		saved.AIRecommendationID != q.aiObservationID || saved.AIForecastID != q.forecastObservationID || saved.AI2ObservationID != q.ai2ObservationID {
		t.Fatal("the persisted entry lost an original provider observation", err)
	}
	for _, id := range []*string{&saved.AIRecommendationID, &saved.AIForecastID, &saved.AI2ObservationID} {
		original := *id
		*id = strings.Repeat("f", 64)
		if saved.Validate() == nil {
			t.Fatal("a provider observation was replaced without invalidating the decision")
		}
		*id = original
	}
}

func TestEntryDecisionPublicOrderViewsCannotMutateProof(t *testing.T) {
	e, _ := entryDecisionFixture(t)
	id := e.pending[0].EntryDecision.ID
	for _, orders := range [][]*PendingOrder{e.PendingOrders(), e.Orders()} {
		orders[0].EntryDecision.Score = -.9
		orders[0].EntryDecision.ID = "changed"
	}
	if e.pending[0].EntryDecision.ID != id || e.pending[0].EntryDecision.Validate() != nil {
		t.Fatal("public order view aliases internal proof")
	}
}

func TestEntryDecisionClosedGenerationCannotLeakVWAP(t *testing.T) {
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "state.json"), &fakeBroker{}, nil)
	e.prevVwap["SBER"], e.prevPrice["SBER"] = 99, 100
	e.applyFill("SBER", true, 10, 100, 0, "fixture", "", nil, time.Now(), false)
	if e.ledger["SBER"].entryVwap != 99 {
		t.Fatal("invalid positive control")
	}
	e.applyFill("SBER", false, 10, 101, 0, "fixture", "", nil, time.Now(), true)
	if err := e.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100}, nil); err != nil {
		t.Fatal(err)
	}
	if e.ledger["SBER"].entryVwap != 0 || e.ledger["SBER"].entryCaptured {
		t.Fatal("new unknown entry inherited an old position's VWAP")
	}
}

func TestEntryDecisionChangedProfileCannotRetagAlreadySubmittedFill(t *testing.T) {
	b := &entryDecisionDelayedBroker{fakeBroker: fakeBroker{balance: 10000, bid: 99, ask: 100}, state: broker.OrderState{Status: broker.StatusWorking}}
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "state.json"), b, nil)
	p := profileProvider(t, false, false)
	e.SetParamProvider(p)
	a := profileAction(t, e, p)
	view, err := p.SnapshotExecution(engineFlagBases(e.cfg))
	if err != nil {
		t.Fatal(err)
	}
	d, err := trades.SealEntryDecision(trades.EntryDecision{At: time.Now(), Ticker: "SBER", Buy: true, ReferencePrice: 100, Score: .95, Vol: 1.2, RVOL: 1.5, Turnover: 500000, Regime: "тренд", PolicyID: a.PolicyID, PolicyContextID: a.PolicyContextID, PolicyVersion: view.Version()})
	if err != nil {
		t.Fatal(err)
	}
	a.EntryDecision = d
	if err := e.place(context.Background(), a, nil); err != nil {
		t.Fatal(err)
	}
	if err := p.SetMode(tune.ModeOff); err != nil {
		t.Fatal(err)
	}
	current, err := p.SnapshotExecution(engineFlagBases(e.cfg))
	if err != nil || current.Info().ID == d.PolicyID {
		t.Fatal("invalid changed-profile control")
	}
	fee := .2
	b.state = broker.OrderState{Status: broker.StatusPartial, FilledShares: 2, Price: 100, Commission: &fee}
	e.prevScore["SBER"] = -.9
	e.refreshWorking(context.Background())
	lp := e.ledger["SBER"]
	if lp == nil || lp.qty != 2 || lp.entryPolicyID != d.PolicyID || lp.entryTuneVer != d.PolicyVersion || lp.entryDecision.ID != d.ID {
		t.Fatal("already submitted fill adopted a later profile")
	}
}

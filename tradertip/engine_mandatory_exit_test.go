package main

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/intraday"
	"tradertip/internal/openingrange"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

func TestMandatoryExitLegacyVetoCannotDelayStop(t *testing.T) {
	for _, short := range []bool{false, true} {
		q := Quote{Ticker: "SBER", Price: 98.9, StopLoss: 99, Score: .9, Signal: strategy.Hold}
		qty := 10
		if short {
			q.Price, q.ShortStop, q.Score, qty = 101.1, 101, -.9, -10
		}
		cfg := EngineConfig{StopVetoComp: .3, StopVetoDepth: .3}
		acts := decide(cfg, []Quote{q}, map[string]int{"SBER": qty}, 0, 10000, constLot(""), nil, time.Now(), map[string]float64{"SBER": 100}, nil, 1, nil, map[string]*gateCounts{})
		if len(acts) != 1 || acts[0].IsBuy != short || acts[0].Price != 0 || acts[0].Shares != 10 {
			t.Fatalf("legacy veto delayed the first stop: short=%v acts=%+v", short, acts)
		}
	}
}

func TestMandatoryExitManualCycleExecutesStop(t *testing.T) {
	b := &urgentExitBroker{}
	b.positions = []broker.Position{{Ticker: "SBER", Qty: 10, AvgPrice: 110}}
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), b, nil)
	e.SetManual(true)
	e.ledger["SBER"] = &ledgerPos{qty: 10, opened: 10, avg: 110, entryTime: time.Now().Add(-time.Hour)}
	e.stops["SBER"] = 108
	e.Cycle(context.Background(), &exitContinuationSource{price: 100}, strategy.NewSet(strategy.SetConfig{}), []Stock{{Ticker: "SBER"}}, 5, 2, 0, 0)
	if len(b.submitted) != 1 || b.submitted[0].Price != 0 || len(e.PendingOrders()) != 0 {
		t.Fatalf("manual confirmation delayed a stop: orders=%+v proposals=%+v", b.submitted, e.PendingOrders())
	}
}

func TestMandatoryExitManualContinuationClosesRemainder(t *testing.T) {
	b := &exitContinuationBroker{}
	b.positions = []broker.Position{{Ticker: "SBER", Qty: 10, AvgPrice: 110}}
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), b, nil)
	e.ledger["SBER"] = &ledgerPos{qty: 10, opened: 10, avg: 110, entryTime: time.Now().Add(-time.Hour)}
	e.prevPrice["SBER"] = 100
	if err := e.placeAutomatic(context.Background(), Action{Ticker: "SBER", Shares: 10, EODExit: true}); err != nil {
		t.Fatal(err)
	}
	b.terminal, b.positions[0].Qty = true, 7
	e.SetManual(true)
	e.Cycle(context.Background(), &exitContinuationSource{price: 109}, strategy.NewSet(strategy.SetConfig{}), []Stock{{Ticker: "SBER"}}, 5, 2, 0, 0)
	if len(b.submitted) != 2 || b.submitted[1].Shares != 7 || b.submitted[1].Price != 0 {
		t.Fatalf("manual mode lost an existing exit obligation: %+v", b.submitted)
	}
}

func TestMandatoryExitPartialShortTakeIsCover(t *testing.T) {
	q := Quote{Ticker: "SBER", Price: 95, ShortCover: 96, ShortStop: 102, Signal: strategy.Hold}
	cfg := EngineConfig{TakeProfit: true, ManageWinners: true, ScaleOut: true, ScaleFirst: .5}
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": -10}, 0, 10000, constLot(""), nil, time.Now(), map[string]float64{"SBER": 100}, map[string]bool{}, 1, map[string]float64{}, nil)
	if len(acts) != 1 || !acts[0].IsBuy || !acts[0].Cover || acts[0].Shares != 5 || acts[0].Price != 0 {
		t.Fatalf("partial short take lacks reduce-only cover semantics: %+v", acts)
	}
}

func TestMandatoryExitClassificationPreservesManualChoices(t *testing.T) {
	for _, tc := range []struct {
		name string
		held int
		a    Action
		auto bool
	}{
		{"entry with stop words", 0, Action{IsBuy: true, Shares: 10, Reason: "стоп-лосс"}, false},
		{"reversal with flags", 5, Action{Shares: 10, EODExit: true, Protect: true}, false},
		{"zero quantity", 10, Action{Shares: 0, EODExit: true}, false},
		{"wrong side", 10, Action{IsBuy: true, Shares: 10, EODExit: true}, false},
		{"market stop", 10, Action{Shares: 10}, true},
		{"signal market", 10, Action{Shares: 10, Reason: "сигнал продажи"}, false},
		{"signal limit", 10, Action{Shares: 10, Price: 101, Reason: "сигнал продажи"}, false},
		{"take limit", 10, Action{Shares: 10, Price: 101, Protect: true}, true},
		{"eod", 10, Action{Shares: 10, EODExit: true}, true},
		{"continuation", 10, Action{Shares: 10, ExitIntentID: "existing"}, true},
		{"short cover", -10, Action{IsBuy: true, Cover: true, Shares: 5}, true},
		{"unmarked short buy", -10, Action{IsBuy: true, Shares: 5}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := automaticRiskReduction(tc.a, tc.held); got != tc.auto {
				t.Fatalf("auto=%v want=%v", got, tc.auto)
			}
		})
	}
}

func TestMandatoryExitRecoverySupersedesOnlyMatchedOverduePositions(t *testing.T) {
	e := recoveryEngine(t, "", &urgentExitBroker{}, nil)
	cfg := intraday.DefaultConfig()
	cfg.HoldOvernight = []string{"HOLD"}
	e.SetIntraday(intraday.New(cfg))
	now := scheduleTestDay(11, 0)
	yesterday := now.AddDate(0, 0, -1)
	e.ledger["LONG"] = &ledgerPos{qty: 8, entryTime: yesterday}
	e.ledger["SHORT"] = &ledgerPos{qty: -5, entryTime: yesterday}
	e.ledger["HOLD"] = &ledgerPos{qty: 3, entryTime: yesterday}
	e.ledger["MISMATCH"] = &ledgerPos{qty: 7, entryTime: yesterday}
	positions := map[string]int{"LONG": 8, "SHORT": -5, "HOLD": 3, "MISMATCH": 10}
	in := []Action{{Ticker: "LONG", IsBuy: true, Shares: 2, Price: 100},
		{Ticker: "SHORT", IsBuy: true, Cover: true, Shares: 3, Price: 100},
		{Ticker: "HOLD", Shares: 3, Price: 100}}
	out := e.mandatoryScheduledExits(now, positions, nil, in)
	if len(out) != 3 || !reflect.DeepEqual(out[0], in[2]) {
		t.Fatalf("recovery changed unrelated actions or retained a conflicting action: %+v", out)
	}
	long, short := out[1], out[2]
	if long.Ticker != "LONG" || long.Shares != 8 || long.IsBuy || long.Price != 0 || !long.EODExit ||
		short.Ticker != "SHORT" || short.Shares != 5 || !short.IsBuy || !short.Cover || short.Price != 0 || !short.EODExit {
		t.Fatalf("recovery failed to plan a bounded liquidation on each side: %+v", out)
	}
}

func TestMandatoryExitORBDeadlineSurvivesRestartAndPartialExit(t *testing.T) {
	const ticker = "SBER"
	step := openingrange.ReviewedSignalMinutes * time.Minute
	entryAt := time.Now().Add(-2 * time.Hour).Truncate(step).Add(time.Second)
	deadline := entryAt.Truncate(step).Add(12 * step)
	b := &exitContinuationBroker{}
	b.positions = []broker.Position{{Ticker: ticker, Qty: 10, AvgPrice: 100}}
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, b, nil)
	entry, err := trades.SealEntryDecision(trades.EntryDecision{
		At: entryAt.Add(-time.Second), Ticker: ticker, Buy: true, ReferencePrice: 100,
		Score: 1, Strategy: openingrange.Immediate,
	})
	if err != nil {
		t.Fatal(err)
	}
	p := &ledgerPos{qty: 10, opened: 10, avg: 100}
	p.setEntry(e, ticker, openingrange.Immediate, nil, entryAt, entry)
	p.lastAdd = entryAt.Add(6 * time.Minute)
	e.ledger[ticker] = p
	positions := map[string]int{ticker: 10}
	sell := Action{Ticker: ticker, Shares: 10, Price: 120, Reason: "сигнал продажи"}
	if e.mandatoryCycleExitsDue(deadline.Add(-time.Nanosecond)) ||
		!reflect.DeepEqual(e.mandatoryScheduledExits(deadline.Add(-time.Nanosecond), positions, nil, []Action{sell}), []Action{sell}) {
		t.Fatal("ORB closed before its twelfth M5")
	}
	exactCloseFill := *p
	exactCloseFill.entryTime = entryAt.Truncate(step).Add(step)
	if exactCloseFill.orbHoldingExpired(deadline.Add(-time.Nanosecond)) || !exactCloseFill.orbHoldingExpired(deadline) {
		t.Fatal("the simulator counts a candle closing at the exact first fill")
	}
	stop := Action{Ticker: ticker, Shares: 10, Reason: "стоп-лосс"}
	actions := e.mandatoryScheduledExits(deadline, positions, nil, []Action{sell, stop})
	if len(actions) != 1 || actions[0].Reason != stop.Reason || !actions[0].EODExit {
		t.Fatalf("a timed exit displaced a full protective stop: %+v", actions)
	}
	if err := e.saveStateSerial(); err != nil {
		t.Fatal(err)
	}
	r := recoveryEngine(t, path, b, nil)
	r.RestoreState()
	if !r.mandatoryCycleExitsDue(deadline) || len(r.mandatoryScheduledExits(deadline, map[string]int{ticker: 9}, nil, nil)) != 0 {
		t.Fatal("restored deadline was lost or planned against an unmatched holding")
	}
	for _, offset := range []time.Duration{-time.Second, time.Second} {
		next := r.nextTradeCycleAt(nil, time.Minute, deadline.Add(-15*time.Second), deadline.Add(offset))
		if !next.Equal(deadline) {
			t.Fatalf("restored deadline waited for the next quote poll: got %s, want %s", next, deadline)
		}
	}
	now := deadline.Add(time.Second)
	if next := r.nextTradeCycleAt(nil, time.Minute, deadline, now); !next.Equal(now.Add(time.Minute)) {
		t.Fatalf("an overdue position forced an immediate retry after a post-deadline cycle: %s", next)
	}
	r.SetManual(true)
	source := &exitContinuationSource{price: 101}
	strategies := strategy.NewSet(strategy.SetConfig{})
	stocks := []Stock{{Ticker: ticker}}
	r.Cycle(context.Background(), source, strategies, stocks, 1, 2, 0, 0)
	closing := r.ExitContinuations()
	if len(b.submitted) != 1 || b.submitted[0].Price != 0 || b.submitted[0].Shares != 10 ||
		len(closing) != 1 || closing[0].Reason != orbHoldingExitReason {
		t.Fatalf("ORB did not create a full persistent exit: %+v, %+v", b.submitted, closing)
	}
	fee := 0.15
	b.terminalState = &broker.OrderState{Status: statusCanceled, FilledShares: 3, Price: 100, Commission: &fee}
	b.terminal, b.positions[0].Qty = true, 7
	r.refreshWorking(context.Background())
	afterPartial := recoveryEngine(t, path, b, nil)
	afterPartial.RestoreState()
	remaining := afterPartial.ledger[ticker]
	if remaining == nil || remaining.qty != 7 || remaining.commission != fee || remaining.commissionEstimated {
		t.Fatalf("restored position did not retain the partial fill and its broker fee: %+v", remaining)
	}
	if next := afterPartial.nextTradeCycleAt(nil, time.Minute, deadline.Add(-15*time.Second), now); !next.Equal(now.Add(time.Minute)) {
		t.Fatalf("a persisted exit continuation unexpectedly rescheduled its holding deadline: %s", next)
	}
	afterPartial.Cycle(context.Background(), source, strategies, stocks, 1, 2, 0, 0)
	if len(b.submitted) != 2 || b.submitted[1].Shares != 7 {
		t.Fatalf("restart did not close just the unfilled remainder: %+v", b.submitted)
	}
}

func TestMandatoryExitManualCycleCoversInheritedShort(t *testing.T) {
	b := &urgentExitBroker{}
	b.positions = []broker.Position{{Ticker: "SBER", Qty: -10, AvgPrice: 100}}
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), b, nil)
	e.SetManual(true)
	e.ledger["SBER"] = &ledgerPos{qty: -10, opened: 10, avg: 100, entryTime: time.Now().Add(-time.Hour)}
	e.shortStops["SBER"] = 102
	e.Cycle(context.Background(), &exitContinuationSource{price: 110}, strategy.NewSet(strategy.SetConfig{}), []Stock{{Ticker: "SBER"}}, 5, 2, 0, 0)
	if b.buys != 1 || b.sells != 0 || e.ShortEnabled() || len(e.PendingOrders()) != 0 {
		t.Fatalf("manual mode blocked inherited-short stop: %+v", b.submitted)
	}
}

func TestMandatoryExitManualCycleExecutesAgentCondition(t *testing.T) {
	b := &urgentExitBroker{}
	b.positions = []broker.Position{{Ticker: "SBER", Qty: 10, AvgPrice: 100}}
	e := agentSafetyEngine(t, b)
	e.SetManual(true)
	if err := e.SetAgentProtect("SBER", 101, 110); err != nil {
		t.Fatal(err)
	}
	e.Cycle(context.Background(), &exitContinuationSource{price: 100}, strategy.NewSet(strategy.SetConfig{}), []Stock{{Ticker: "SBER"}}, 5, 2, 0, 0)
	if len(b.submitted) != 1 || b.submitted[0].Price != 0 || len(e.ExitContinuations()) != 1 || len(e.PendingOrders()) != 0 {
		t.Fatalf("agent condition waited for manual confirmation: %+v", b.submitted)
	}
}

func TestMandatoryExitManualCycleExecutesTimeStopDuringEntryHold(t *testing.T) {
	b := &urgentExitBroker{}
	b.positions = []broker.Position{{Ticker: "SBER", Qty: 10, AvgPrice: 100}}
	e := agentSafetyEngine(t, b)
	e.SetManual(true)
	e.cfg.TimeStop = time.Minute
	e.HoldNewEntries("synthetic entry hold")
	e.Cycle(context.Background(), &exitContinuationSource{price: 99.9}, strategy.NewSet(strategy.SetConfig{}), []Stock{{Ticker: "SBER"}}, 5, 2, 0, 0)
	if len(b.submitted) != 1 || b.submitted[0].Price != 0 || len(e.PendingOrders()) != 0 {
		t.Fatalf("time-stop blocked: %+v", b.submitted)
	}
}

func TestTimeStopCycleSupersedesDiscretionaryExit(t *testing.T) {
	for _, manual := range []bool{true, false} {
		name := "confirmation"
		if manual {
			name = "manual"
		}
		t.Run(name, func(t *testing.T) {
			b := &urgentExitBroker{}
			b.balance = 10000
			b.positions = []broker.Position{{Ticker: "SBER", Qty: 10, AvgPrice: 100}}
			e := recoveryEngine(t, filepath.Join(t.TempDir(), "state.json"), b, nil)
			e.cfg.TimeStop, e.cfg.ExecConfirm = time.Minute, 2
			e.ledger["SBER"] = &ledgerPos{qty: 10, opened: 10, avg: 100, entryTime: time.Now().Add(-time.Hour)}
			e.SetManual(manual)
			e.Cycle(context.Background(), &exitContinuationSource{price: 99.9}, mandatoryChoiceIndicator{strategy.Sell}, []Stock{{Ticker: "SBER"}}, 5, 2, 0, 0)
			if got := e.CycleObservation().Decisions; got != 1 {
				t.Fatalf("expected one discretionary sell in the fixture, got %d", got)
			}
			if len(b.submitted) != 1 || b.submitted[0].Price != 0 || b.submitted[0].Shares != 10 ||
				len(e.PendingOrders()) != 0 || len(e.ExitContinuations()) != 1 {
				t.Fatalf("discretionary exit obscured an expired holding: submissions=%+v proposals=%+v exits=%+v",
					b.submitted, e.PendingOrders(), e.ExitContinuations())
			}
		})
	}
}

func TestTimeStopRunsOnDeadlineWithoutFreshCandle(t *testing.T) {
	b := &exitContinuationBroker{}
	b.balance = 10000
	b.positions = []broker.Position{{Ticker: "A", Qty: 10, AvgPrice: 100}}
	path := filepath.Join(t.TempDir(), "state.json")
	e := recoveryEngine(t, path, b, nil)
	e.cfg.TimeStop = time.Hour
	deadline := time.Now().Truncate(time.Second)
	e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100, entryTime: deadline.Add(-time.Hour)}
	if next := e.nextTradeCycleAt(nil, time.Minute, deadline.Add(-10*time.Second), deadline.Add(-time.Second)); !next.Equal(deadline) {
		t.Errorf("expected a cycle at %s, got %s", deadline, next)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var readBudget time.Duration
	source := exitCycleCandleSource{read: func(ctx context.Context) error {
		until, _ := ctx.Deadline()
		readBudget = time.Until(until)
		return context.DeadlineExceeded
	}}
	cycle := func(engine *Engine, at time.Time) {
		engine.cycleWithDecisionClock(ctx, source, strategy.NewSet(strategy.SetConfig{}), []Stock{{Ticker: "A"}}, 5, 2, 0, 0,
			func() time.Time { return at })
	}
	cycle(e, deadline)
	if readBudget <= 0 || readBudget > mandatoryExitPriceReadBudget || len(b.submitted) != 1 || b.submitted[0].Shares != 10 ||
		b.submitted[0].Price != 0 || len(e.ExitContinuations()) != 1 {
		t.Fatalf("the time stop waited for a strategy candle: read budget=%s submissions=%+v exits=%+v",
			readBudget, b.submitted, e.ExitContinuations())
	}
	intentID := e.ExitContinuations()[0].ID
	fee := 0.15
	b.terminalState = &broker.OrderState{Status: statusCanceled, FilledShares: 3, Price: 100, Commission: &fee}
	b.terminal, b.positions[0].Qty = true, 7
	e.refreshWorking(ctx)
	restored := recoveryEngine(t, path, b, nil)
	restored.RestoreState()
	restored.cfg.TimeStop = e.cfg.TimeStop
	closing := restored.ExitContinuations()
	if len(closing) != 1 || closing[0].ID != intentID || closing[0].Remaining != 7 {
		t.Fatalf("partial time stop did not survive restart: %+v", closing)
	}
	cycle(restored, deadline.Add(time.Second))
	cycle(restored, deadline.Add(2*time.Second))
	if len(b.submitted) != 2 || b.submitted[1].Shares != 7 || b.submitted[1].Price != 0 {
		t.Fatalf("the time stop lost or duplicated its residual order: %+v", b.submitted)
	}
}

type exitQuoteClockBroker struct {
	urgentExitBroker
	onQuote func()
}

func (b *exitQuoteClockBroker) Quote(string) (broker.Quote, error) {
	b.onQuote()
	return broker.Quote{}, errors.New("position quote unavailable")
}

func TestTimeStopCrossedDuringPositionQuoteClosesInSameCycle(t *testing.T) {
	deadline := behaviorMidnight(time.Now()).Add(13*time.Hour + 35*time.Minute)
	now := deadline.Add(-time.Second)
	quoteReads := 0
	b := &exitQuoteClockBroker{onQuote: func() {
		now = deadline
		quoteReads++
	}}
	b.balance = 10000
	b.positions = []broker.Position{{Ticker: "SBER", Qty: 10, AvgPrice: 100}}
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "state.json"), b, nil)
	e.cfg.TimeStop = time.Hour
	e.ledger["SBER"] = &ledgerPos{qty: 10, opened: 10, avg: 100, entryTime: deadline.Add(-time.Hour)}
	source := exitCycleCandleSource{read: func(context.Context) error { return errors.New("no strategy candle") }}
	e.cycleWithDecisionClock(context.Background(), source, strategy.NewSet(strategy.SetConfig{}),
		[]Stock{{Ticker: "SBER"}}, 5, 2, 0, 0, func() time.Time { return now })
	if quoteReads == 0 || len(b.submitted) != 1 || b.submitted[0].Shares != 10 || b.submitted[0].Price != 0 {
		t.Fatalf("the deadline was crossed while reading the price: reads=%d orders=%+v", quoteReads, b.submitted)
	}
	closing := e.ExitContinuations()
	if len(closing) != 1 || closing[0].Reason != timeStopExitReason || closing[0].Remaining != 10 {
		t.Fatalf("the time stop did not preserve exactly one exit obligation: %+v", closing)
	}
}

func TestUrgentClosuresPrecedeDiscretionaryExits(t *testing.T) {
	pos := map[string]int{"DIV": 10, "END": 12, "STOP": -8}
	actions := []Action{
		{Ticker: "DIV", Shares: 10, Price: 110, Priority: true, Reason: "сигнал продажи"},
		{Ticker: "END", Shares: 12, EODExit: true, Reason: hardSessionExitReason},
		{Ticker: "BUY", Shares: 4, IsBuy: true, Priority: true},
		{Ticker: "STOP", Shares: 8, IsBuy: true, Cover: true, ExitIntentID: "pending-exit"},
	}
	sortActionsForExecution(actions, pos)
	want := []string{"END", "STOP", "DIV", "BUY"}
	for i, action := range actions {
		if action.Ticker != want[i] {
			t.Fatalf("execution order must start with both urgent closures: %+v", actions)
		}
	}
}

func TestMandatoryExitManualModeCannotBypassUncertainCancellation(t *testing.T) {
	b := &urgentExitBroker{cancelErr: errors.New("timeout")}
	b.positions = []broker.Position{{Ticker: "SBER", Qty: 10, AvgPrice: 110}}
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "state.json"), b, nil)
	e.SetManual(true)
	e.ledger["SBER"] = &ledgerPos{qty: 10, opened: 10, avg: 110, entryTime: time.Now().Add(-time.Hour)}
	e.stops["SBER"] = 108
	addWorking(e, "old", "SBER", false, 10, 111)
	e.Cycle(context.Background(), &exitContinuationSource{price: 100}, strategy.NewSet(strategy.SetConfig{}), []Stock{{Ticker: "SBER"}}, 5, 2, 0, 0)
	if b.sells != 0 || b.cancels != 1 || len(e.PendingOrders()) != 0 {
		t.Fatal("manual safety path duplicated uncertain order")
	}
	r := recoveryEngine(t, e.statePath, b, nil)
	r.RestoreState()
	if err := r.placeAutomatic(context.Background(), Action{Ticker: "SBER", Shares: 10, EODExit: true}); err == nil || b.sells != 0 || b.cancels != 1 {
		t.Fatal("restart bypassed uncertainty")
	}
}

func TestMandatoryExitWitnessReplaysImmediateStopWithLegacyConfig(t *testing.T) {
	a := decisionTestArguments()
	a.Config.StopVetoComp, a.Config.StopVetoDepth = .3, .3
	a.Config.Rebalance = false
	a.Positions = map[string]int{"SBER": 20}
	a.Average = map[string]float64{"SBER": 100}
	a.Quotes[0].Price, a.Quotes[0].StopLoss, a.Quotes[0].Score = 98.9, 99, .9
	envelope := decisionTestCapture(t, a, decisionDependencies{}, nil)
	if len(envelope.Output.Actions) != 1 || envelope.Output.Actions[0].Price != 0 || envelope.Output.Actions[0].Shares != 20 {
		t.Fatal("witness delayed stop")
	}
	raw, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := replayDecisionEnvelope(raw, decisionTestCode); err != nil {
		t.Fatal(err)
	}
}

func TestMandatoryExitFreshContextNeverReauthorizesDelay(t *testing.T) {
	q := Quote{Ticker: "SBER", Price: 98.9, StopLoss: 99, Score: .99, Signal: strategy.Hold}
	for _, gctx := range []map[string]*gateCounts{nil, {}, {"SBER": {stopVeto: true}}} {
		acts := decide(EngineConfig{StopVetoComp: .3, StopVetoDepth: .3}, []Quote{q}, map[string]int{"SBER": 10}, 0, 10000, constLot(""), nil, time.Now(), map[string]float64{"SBER": 100}, nil, 1, nil, gctx)
		if len(acts) != 1 || acts[0].Price != 0 {
			t.Fatal("reset/legacy context delayed stop")
		}
	}
}

type mandatoryChoiceIndicator struct{ signal strategy.Signal }

func (s mandatoryChoiceIndicator) Signal([]float64) (strategy.Signal, string) {
	return s.signal, "test"
}
func (s mandatoryChoiceIndicator) Score([]float64) float64 {
	if s.signal == strategy.Sell {
		return -.99
	}
	return .99
}

func TestMandatoryExitManualCycleStillProposesDiscretionaryChoices(t *testing.T) {
	for _, signal := range []strategy.Signal{strategy.Buy, strategy.Sell} {
		b := &urgentExitBroker{}
		b.balance = 10000
		e := recoveryEngine(t, filepath.Join(t.TempDir(), "state.json"), b, nil)
		e.cfg.MaxShare = .1
		rc := risk.DefaultConfig()
		rc.TradeOnGap = true // keep this synthetic decision test independent of wall-clock session
		e.rk = risk.New(rc)
		e.SetManual(true)
		if signal == strategy.Sell {
			b.positions = []broker.Position{{Ticker: "SBER", Qty: 10, AvgPrice: 90}}
			e.ledger["SBER"] = &ledgerPos{qty: 10, opened: 10, avg: 90, entryTime: time.Now().Add(-time.Hour)}
		}
		e.Cycle(context.Background(), &exitContinuationSource{price: 100}, mandatoryChoiceIndicator{signal}, []Stock{{Ticker: "SBER"}}, 5, 2, 0, 0)
		if b.buys != 0 || b.sells != 0 || len(e.PendingOrders()) != 1 {
			t.Fatalf("manual choice changed to execution or disappeared: %s proposals=%+v", signal, e.PendingOrders())
		}
	}
}

func TestMandatoryExitOptimizerCannotSearchRetiredVeto(t *testing.T) {
	if gridBaseCombo().StopVetoComp != 0 {
		t.Fatal("optimizer enables obsolete veto by default")
	}
	for _, full := range []bool{false, true} {
		for _, axis := range gridAxesAll(full) {
			if strings.Contains(axis.Name, "совет при стопе") {
				t.Fatal("optimizer searches retired stop policy")
			}
		}
	}
}

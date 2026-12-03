package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

func TestCycleStatusShowsSandboxExpiryAtDecisionTime(t *testing.T) {
	e := &Engine{}
	o := e.beginCycleObservation()
	o.update(func(s *cycleObservation) { s.ClosedSandboxCandles = true })
	closeAt := time.Date(2026, 11, 19, 17, 25, 0, 0, time.UTC)
	quotes := []Quote{
		{Ticker: "A", Price: 100, Raw: strategy.Buy, EntryMarket: &trades.EntryMarketData{
			BarBegin: closeAt.Add(-5 * time.Minute), ObservedAt: closeAt.Add(85 * time.Second), IntervalMinutes: 5,
		}},
		{Ticker: "B", Raw: strategy.Buy, PriceDataIssue: "entry_data_missing"},
		{Ticker: "C", PriceDataIssue: entrySourceCandleReadDeadline},
	}
	o.decisions = newCycleDecisionBuilder(quotes, closeAt.Add(90*time.Second))
	o.quotes(quotes, closeAt.Add(90*time.Second), true)
	if got := e.CycleObservation(); got.BuySignals != 1 || got.ExpiredSourceBars != 0 || got.CandleReadTimeouts != 1 {
		t.Fatalf("initial receipt counts differ: %+v", got)
	}
	if a, b := o.decisions.symbol("A").CountedBuy, o.decisions.symbol("B").CountedBuy; a == nil || !*a || b == nil || *b {
		t.Fatal("each signal must use the same quote checks as the cycle total")
	}
	o.quotes(quotes, closeAt.Add(trades.EntrySignalTTL+time.Second), true)
	o.update(func(s *cycleObservation) { s.State = "completed" })
	got := e.CycleObservation()
	if got.BuySignals != 0 || got.InvalidPrices != 3 || got.ExpiredSourceBars != 1 || got.CandleReadTimeouts != 1 ||
		!strings.Contains(cycleObservationText(got), "Движок ждёт новые закрытые свечи") {
		t.Fatalf("decision expiry report differs: %+v", got)
	}
	if a := o.decisions.symbol("A").CountedBuy; a == nil || *a {
		t.Fatal("expired receipt still counted as a buy signal")
	}
}

func TestCycleDistinguishesSandboxM5ExpiredAfterRead(t *testing.T) {
	closeAt := time.Date(2026, 11, 22, 18, 50, 0, 0, risk.MSK)
	deadline := closeAt.Add(trades.EntrySignalTTL)
	confirmed := sandboxConfirmationQuote(deadline, closeAt.Add(-sandboxConfirmationInterval))
	confirmed.Ticker = "FESH"
	confirmed.Raw = strategy.Buy
	historical := confirmed
	historical.Ticker = "ROSN"
	historical.EntryMarket = trades.CopyEntryMarketData(confirmed.EntryMarket)
	historical.EntryMarket.BarBegin = historical.EntryMarket.BarBegin.Add(-sandboxConfirmationInterval)
	quotes := []Quote{confirmed, historical}
	e := &Engine{}
	o := e.beginCycleObservation()
	o.update(func(s *cycleObservation) { s.ClosedSandboxCandles = true })
	o.quotes(quotes, deadline, true)
	if got := e.CycleObservation(); got.ExpiredSourceBars != 1 || got.ExpiredAfterReadM5 != 0 || got.BuySignals != 1 {
		t.Fatalf("expired at the inclusive receipt deadline: %+v", got)
	}

	checked := deadline.Add(time.Nanosecond)
	sanitizePriceQuotes(quotes, checked, true)
	o.quotes(quotes, checked, true)
	o.decisions = newCycleDecisionBuilder(quotes, checked)
	o.finish("completed", "finished")
	s, report := e.cycleStatusSnapshot()
	if s.ExpiredSourceBars != 2 || s.ExpiredAfterReadM5 != 1 || s.BuySignals != 0 ||
		!strings.Contains(cycleObservationText(s), "после получения — у 1") {
		t.Fatalf("the two missing price causes were conflated: %+v", s)
	}
	if got := report.Symbols; len(got) != 2 || got[0].FreshM5ExpiredAt == nil ||
		!got[0].FreshM5ExpiredAt.Equal(deadline) || got[1].FreshM5ExpiredAt != nil {
		t.Fatalf("source deadline was attributed to the wrong ticker: %+v", got)
	}
}

func TestCycleReportsNextClosedCandleBetweenEntryWindows(t *testing.T) {
	start := time.Date(2026, 12, 3, 17, 43, 22, 0, risk.MSK)
	status := cycleObservation{State: "completed", StartedAt: start, FinishedAt: start.Add(11 * time.Second),
		ClosedSandboxCandles: true, closedIntervalMinutes: 5, Quotes: 112, InvalidPrices: 112, ExpiredSourceBars: 111}
	if text := cycleObservationText(status); !strings.Contains(text, "Проверка счёта и заявок завершена") || !strings.Contains(text, "M5 в 17:46:00 МСК") {
		t.Fatalf("unexpected publication-gap status: %s", text)
	}
	status.ExpiredAfterReadM5 = 1
	if text := cycleObservationText(status); !strings.Contains(text, "после получения — у 1") {
		t.Fatalf("a late cycle must show expiration after receipt: %s", text)
	}
}

func TestCycleVisibilityActualAutomaticAndManualOutcomes(t *testing.T) {
	for _, manual := range []bool{false, true} {
		t.Run(fmt.Sprint(manual), func(t *testing.T) {
			br := &workflowTestBroker{cash: 10000}
			e := newExecutionTestEngine(EngineConfig{Manual: manual, MaxShare: .1}, br, broker.NewJournal(""), nil, execution.CostModel{}, false)
			e.SetStatePath(filepath.Join(t.TempDir(), "engine.json"))
			if e.CycleObservation().State != "not_started" || strings.Contains(tradeStatus(e, true), "готова") {
				t.Fatal("new process advertised a completed cycle")
			}
			e.Cycle(context.Background(), workflowTestSource{}, mandatoryChoiceIndicator{strategy.Buy}, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
			s := e.CycleObservation()
			if s.State != "completed" || s.Quotes != 1 || s.BuySignals != 1 || s.Decisions != 1 || s.FinishedAt.Before(s.StartedAt) || s.ResearchBlocked != 0 {
				t.Fatal("actual cycle was not observed", s)
			}
			if manual && (s.Proposed != 1 || s.PlacementAttempts != 0 || br.requests != 0) {
				t.Fatal("proposal confused with execution", s, br.requests)
			}
			if !manual && (s.PlacementAttempts != 1 || s.PlacementOK != 1 || s.PlacementErrors != 0 || br.requests != 1) {
				t.Fatal("actual placement outcome missing", s, br.requests)
			}
			w := httptest.NewRecorder()
			(&dashboard{eng: e, br: br}).apiOrdersHandler(w, httptest.NewRequest(http.MethodGet, "/api/orders", nil))
			var response ordersResp
			if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			want, _ := json.Marshal(s)
			got, _ := json.Marshal(response.Cycle)
			if string(want) != string(got) {
				t.Fatal("API did not expose exact runtime observation", w.Body.String())
			}
			if response.Decision == nil || !response.Decision.CompletedAt.Equal(s.FinishedAt) || len(response.Decision.Symbols) != 1 {
				t.Fatalf("missing decision from completed cycle: %+v", response.Decision)
			}
			completed, _ := json.Marshal(response.Decision.Observation)
			if string(want) != string(completed) {
				t.Fatalf("completed observation differs from the completed cycle: %s", completed)
			}
			row := response.Decision.Symbols[0]
			outcome := "placement_finished"
			if manual {
				outcome = "proposal_published"
			}
			if row.Ticker != "SBER" || row.Signal != strategy.Buy || row.AdjustedSignal != strategy.Buy || row.CountedBuy == nil || !*row.CountedBuy ||
				len(row.StrategyActions) != 1 || len(row.Execution) != 1 || row.Execution[0].Outcome != outcome ||
				!row.Execution[0].Entry || row.Execution[0].Shares <= 0 {
				t.Fatalf("bad decision trace: %+v", row)
			}
			if len(row.MarketBars) != 1 || row.MarketBars[0].IntervalMinutes != 1 || row.MarketBars[0].BarBegin.IsZero() ||
				row.MarketBars[0].ObservedAt.Before(row.MarketBars[0].BarBegin) || row.MarketBars[0].ObservedAt.After(s.FinishedAt) ||
				row.StrategyActions[0].Reason == "" || row.Execution[0].Reason == "" {
				t.Fatalf("source observation or reason lost in API: %+v", row)
			}
		})
	}
}

func TestCycleDecisionDistinguishesStrategyRefusalAndConfirmation(t *testing.T) {
	for _, waiting := range []bool{false, true} {
		t.Run(fmt.Sprint(waiting), func(t *testing.T) {
			br := &workflowTestBroker{cash: 10000}
			cfg := EngineConfig{MaxShare: .1, MinEntryScore: 1.01}
			if waiting {
				cfg.MinEntryScore = 0
				cfg.ExecConfirm, cfg.ExecHold = 2, time.Minute
			}
			e := newExecutionTestEngine(cfg, br, broker.NewJournal(""), nil, execution.CostModel{}, false)
			e.SetStatePath(filepath.Join(t.TempDir(), "engine.json"))
			stocks := []Stock{{Ticker: "SBER"}}
			e.Cycle(context.Background(), workflowTestSource{}, mandatoryChoiceIndicator{strategy.Buy}, stocks, 1, 2, 0, 0)
			s, report := e.cycleStatusSnapshot()
			if s.State != "completed" || report == nil || br.requests != 0 || len(report.Symbols) != 1 {
				t.Fatalf("fixture did not complete without dispatch: %+v, %+v", s, report)
			}
			row := report.Symbols[0]
			if row.Signal != strategy.Buy || len(row.Execution) != 0 {
				t.Fatalf("unexpected dispatch or signal: %+v", row)
			}
			if waiting {
				if len(row.StrategyActions) != 1 || len(row.Awaiting) != 1 || len(row.Rejections) != 0 {
					t.Fatalf("missing confirmation wait: %+v", row)
				}
				if s.ConfirmationWaits != 1 || !strings.Contains(cycleObservationText(s), "кандидатов по стратегиям 1 · ждут подтверждения 1") {
					t.Fatalf("waiting candidate appeared ready for execution: %+v", s)
				}
			} else if len(row.Rejections) == 0 || len(row.StrategyActions) != 0 || len(row.Awaiting) != 0 {
				t.Fatalf("missing strategy refusal: %+v", row)
			} else if text := cycleObservationText(s); !strings.Contains(text, "Сигналы покупки 1 · кандидатов по стратегиям 0") {
				t.Fatalf("status did not distinguish strategy signals from execution decisions: %q", text)
			}
			br.unavailable = true
			e.Cycle(context.Background(), workflowTestSource{}, mandatoryChoiceIndicator{strategy.Hold}, stocks, 1, 2, 0, 0)
			s, after := e.cycleStatusSnapshot()
			if s.State != "blocked" || after != report || after.Observation == nil || after.Observation.BuySignals != 1 || after.Observation.State != "completed" {
				t.Fatal("blocked cycle overwrote the completed observation")
			}
			w := httptest.NewRecorder()
			(&dashboard{eng: e, br: br}).apiOrdersHandler(w, httptest.NewRequest(http.MethodGet, "/api/orders", nil))
			var response ordersResp
			if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || response.Decision == nil ||
				response.Cycle.State != "blocked" || !strings.Contains(response.CycleMessage, "сверка счёта и заявок") ||
				!response.Decision.CompletedAt.Equal(report.CompletedAt) {
				t.Fatal("orders API does not distinguish failure from the last completed decision", err, response.Cycle, response.CycleMessage)
			}
		})
	}
}

func TestCycleDecisionKeepsSourceClockForStaleInput(t *testing.T) {
	seen := time.Date(2026, 11, 19, 17, 25, 40, 0, time.UTC)
	market := &trades.EntryMarketData{BarBegin: seen.Truncate(5 * time.Minute).Add(-5 * time.Minute),
		ObservedAt: seen, IntervalMinutes: 5, Dependencies: []trades.EntryTimeframeObservation{{
			BarBegin: seen.Truncate(15 * time.Minute).Add(-15 * time.Minute), ObservedAt: seen.Add(time.Second), IntervalMinutes: 15,
		}}}
	now := seen.Add(4 * time.Minute)
	b := newCycleDecisionBuilder([]Quote{{Ticker: "A", EntryMarket: market, PriceDataIssue: "entry_source_bar_expired"},
		{Ticker: "B", EntryMarket: market}, {Ticker: "B", EntryMarket: market},
		{Ticker: "C", EntryMarket: &trades.EntryMarketData{BarBegin: seen.Add(time.Minute), ObservedAt: seen, IntervalMinutes: 5}}}, now)
	market.Dependencies[0].ObservedAt = now
	market.ObservedAt = now
	report := b.complete(now.Add(time.Second))
	first := report.Symbols[0]
	if first.InputsIssue != "entry_source_bar_expired" || len(first.MarketBars) != 2 ||
		!first.MarketBars[0].ObservedAt.Equal(seen) || !first.MarketBars[1].ObservedAt.Equal(seen.Add(time.Second)) {
		t.Fatalf("invalid clocks on a refusal: %+v", first)
	}
	if report.Symbols[1].InputsIssue != "duplicate_ticker_observation" || len(report.Symbols[1].MarketBars) != 0 || len(report.Symbols[2].MarketBars) != 0 {
		t.Fatalf("ambiguous or impossible clock displayed: %+v", report.Symbols)
	}
}

func TestCycleDecisionReportsPositionBelowMinimum(t *testing.T) {
	br := &workflowTestBroker{cash: 10000}
	e := newExecutionTestEngine(EngineConfig{MaxShare: .1, MinPositionValue: 1001}, br, broker.NewJournal(""), nil, execution.CostModel{}, false)
	e.SetStatePath(filepath.Join(t.TempDir(), "engine.json"))
	e.Cycle(context.Background(), workflowTestSource{}, mandatoryChoiceIndicator{strategy.Buy}, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)

	w := httptest.NewRecorder()
	(&dashboard{eng: e, br: br}).apiOrdersHandler(w, httptest.NewRequest(http.MethodGet, "/api/orders", nil))
	var result ordersResp
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Decision == nil || len(result.Decision.Symbols) != 1 || br.requests != 0 {
		t.Fatalf("expected a completed decision without a submission, got %+v", result.Decision)
	}
	rows := result.Decision.Symbols[0].Execution
	if len(rows) != 1 || !rows[0].Entry || rows[0].Shares != 0 || rows[0].Outcome != "position_below_minimum" {
		t.Fatalf("minimum position rejection missing from the order dashboard: %+v", rows)
	}
}

type adaptiveSizingTestBroker struct {
	workflowTestBroker
	lot     int
	ask     float64
	onQuote func()
}

func (b *adaptiveSizingTestBroker) Lot(string) int { return b.lot }

func (b *adaptiveSizingTestBroker) Quote(string) (broker.Quote, error) {
	if b.onQuote != nil {
		b.onQuote()
		b.onQuote = nil
	}
	return broker.Quote{At: time.Now(), Bid: 100, Ask: b.ask}, nil
}

func TestCycleAdaptiveSizeRespectsTighterOrderLimit(t *testing.T) {
	for _, tc := range []struct {
		name       string
		losses     int
		minimum    float64
		lot        int
		ask        float64
		wantShares int
		outcome    string
		required   float64
		lateLosses bool
		cash       float64
	}{
		{"normal", 0, 1000, 1, 100, 50, "placement_finished", 0, false, 1_000_000},
		{"reduced", 2, 0, 1, 100, 1, "placement_finished", 0, false, 1_000_000},
		{"reduced below minimum", 2, 1000, 1, 100, 0, "adaptive_cap_below_minimum", 1000, false, 1_000_000},
		{"reduced below minimum with no whole lot", 2, 1000, 2, 100, 0, "adaptive_cap_below_minimum", 1000, false, 1_000_000},
		{"reduced at minimum", 2, 100, 1, 100, 1, "placement_finished", 0, false, 1_000_000},
		{"reduced below lot", 2, 0, 2, 100, 0, "adaptive_cap_below_minimum", 200, false, 1_000_000},
		{"reduced after live price lift", 2, 0, 1, 101, 0, "adaptive_cap_below_minimum", 101, false, 1_000_000},
		{"minimum requires two lots", 2, 1000, 6, 100, 0, "adaptive_cap_below_minimum", 1200, false, 11_000_000},
		{"price lift changes the two-lot minimum", 2, 1000, 6, 101, 0, "adaptive_cap_below_minimum", 1212, false, 12_000_000},
		{"exact capacity for two lots", 2, 1000, 6, 100, 12, "placement_finished", 0, false, 12_000_000},
		{"losses during broker preflight", 0, 0, 1, 100, 50, "adaptive_cap_exceeded", 5000, true, 1_000_000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			br := &adaptiveSizingTestBroker{workflowTestBroker: workflowTestBroker{cash: tc.cash}, lot: tc.lot, ask: tc.ask}
			rc := risk.DefaultConfig()
			rc.MaxPosShare, rc.TradeOnGap = .05, true
			e := newExecutionTestEngine(EngineConfig{MaxShare: .005, MinPositionValue: tc.minimum, LivePrice: !tc.lateLosses}, br, broker.NewJournal(""), risk.New(rc), execution.CostModel{}, false)
			e.SetStatePath(filepath.Join(t.TempDir(), "engine.json"))
			a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .02})
			for i := 0; i < tc.losses; i++ {
				a.account(admittedLearningTrade(fmt.Sprint(i), -10, time.Now().Add(-time.Minute)))
			}
			e.SetAdaptive(a)
			if tc.lateLosses {
				br.onQuote = func() {
					for i := 0; i < 2; i++ {
						e.accountAdaptiveOutcome(admittedLearningTrade(fmt.Sprint(i), -10, time.Now().Add(-time.Minute)))
					}
				}
			}
			e.Cycle(context.Background(), workflowTestSource{}, mandatoryChoiceIndicator{strategy.Buy}, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)

			w := httptest.NewRecorder()
			(&dashboard{eng: e, br: br}).apiOrdersHandler(w, httptest.NewRequest(http.MethodGet, "/api/orders", nil))
			var result ordersResp
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if result.Decision == nil || len(result.Decision.Symbols) != 1 {
				t.Fatalf("missing cycle decision: %+v", result.Decision)
			}
			rows := result.Decision.Symbols[0].Execution
			if len(rows) != 1 || !rows[0].Entry || rows[0].Outcome != tc.outcome || rows[0].Shares != tc.wantShares {
				t.Fatalf("expected outcome %q and %d shares, got %+v", tc.outcome, tc.wantShares, rows)
			}
			if tc.required > 0 {
				want := adaptiveOrderLimit{Scale: .02, CapacityRUB: tc.cash * .005 * .02, RequiredRUB: tc.required}
				if rows[0].AdaptiveLimit == nil || *rows[0].AdaptiveLimit != want || br.requests != 0 || br.quantity != 0 {
					t.Fatalf("wanted limit %+v before dispatch, got %+v and %d requests", want, rows[0].AdaptiveLimit, br.requests)
				}
			} else if rows[0].AdaptiveLimit != nil || br.quantity != tc.wantShares {
				t.Fatalf("unexpected limit or fill: %+v and %d filled shares", rows, br.quantity)
			}
			w = httptest.NewRecorder()
			(&dashboard{eng: e}).apiAdaptiveHandler(w, httptest.NewRequest(http.MethodGet, "/api/adaptive", nil))
			var adaptive adaptiveResp
			if err := json.Unmarshal(w.Body.Bytes(), &adaptive); err != nil || adaptive.ReducedLong == nil ||
				*adaptive.ReducedLong != (adaptiveLongLimit{Scale: .02, EquityShare: .005, MinimumRUB: tc.minimum}) {
				t.Fatalf("dashboard parameters differ from execution sizing: %s", w.Body.String())
			}
		})
	}
}

func TestAdaptiveSizingShortReportsMinimumInWholeLots(t *testing.T) {
	br := &adaptiveSizingTestBroker{workflowTestBroker: workflowTestBroker{cash: 11_000_000}, lot: 6}
	rc := risk.DefaultConfig()
	rc.MaxShortShare, rc.ShortLeverage = .05, 1
	e := newExecutionTestEngine(EngineConfig{MaxShare: .005, MinPositionValue: 1000}, br, broker.NewJournal(""), risk.New(rc), execution.CostModel{}, false)
	a := NewAdaptive(adaptiveConfig{Streak: 1, Scale: .02})
	a.account(admittedLearningTrade("loss", -10, time.Now().Add(-time.Minute)))
	e.SetAdaptive(a)

	quotes := []Quote{{Ticker: "SBER", Price: 100, SellLimit: 100, ShortStop: 105}}
	proposed := Action{Ticker: "SBER", Short: true, Price: 100}
	got, sizing, reason := applyRiskToShortObserved(e, proposed, quotes, br.cash, br.cash, false)
	want := adaptiveOrderLimit{Scale: .02, CapacityRUB: 1100, RequiredRUB: 1200}
	if got.Shares != 0 || reason != "adaptive_cap_below_minimum" || sizing.limit == nil || *sizing.limit != want {
		t.Fatalf("wrong short rejection, got %d shares, %q and %#v", got.Shares, reason, sizing.limit)
	}
}

func TestCycleVisibilityUnavailableBrokerAndCancellation(t *testing.T) {
	br := &workflowTestBroker{cash: 10000, unavailable: true}
	e := newExecutionTestEngine(EngineConfig{}, br, broker.NewJournal(""), nil, execution.CostModel{}, false)
	e.Cycle(context.Background(), workflowTestSource{}, mandatoryChoiceIndicator{strategy.Buy}, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
	s := e.CycleObservation()
	if s.State != "blocked" || s.Stage != "account" || s.FinishedAt.IsZero() || s.PlacementAttempts != 0 || br.requests != 0 {
		t.Fatal("failed account observation looked successful", s)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	e.Cycle(ctx, workflowTestSource{}, mandatoryChoiceIndicator{strategy.Buy}, nil, 1, 2, 0, 0)
	s = e.CycleObservation()
	if s.State != "cancelled" || s.Stage != "context" || s.Quotes != 0 || s.Decisions != 0 || br.requests != 0 {
		t.Fatal("cancelled cycle kept prior observations", s)
	}
}

func TestCycleVisibilityNoSignalDoesNotBecomeReady(t *testing.T) {
	br := &workflowTestBroker{cash: 10000}
	e := newExecutionTestEngine(EngineConfig{}, br, broker.NewJournal(""), nil, execution.CostModel{}, false)
	e.SetStatePath(filepath.Join(t.TempDir(), "engine.json"))
	e.Cycle(context.Background(), workflowTestSource{}, mandatoryChoiceIndicator{strategy.Hold}, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
	s := e.CycleObservation()
	if s.State != "completed" || s.Decisions != 0 || s.PlacementAttempts != 0 || br.requests != 0 || !strings.Contains(tradeStatus(e, true), "без новых заявок") {
		t.Fatal("NO_TRADE observation misrepresented", s)
	}
}

func TestCycleVisibilityOldCycleCannotOverwriteNewerObservation(t *testing.T) {
	e := &Engine{}
	older := e.beginCycleObservation()
	newer := e.beginCycleObservation()
	older.finish("completed", "finished")
	if s := e.CycleObservation(); s.State != "running" || !s.FinishedAt.IsZero() {
		t.Fatal("older completion overwrote running cycle", s)
	}
	newer.finish("blocked", "account")
	older.stage("execution")
	if s := e.CycleObservation(); s.State != "blocked" || s.Stage != "account" {
		t.Fatal("older stage overwrote newer outcome", s)
	}
}

func TestCycleVisibilityReleaseFailureHasStableIdentity(t *testing.T) {
	e := recoveryEngine(t, "", validSnapshotBroker(), nil)
	err := e.checkEntryRelease(time.Now(), Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100, Strategy: strategy.AIProgName})
	if err == nil || !researchEntryReleaseDenied(fmt.Errorf("wrapped: %w", err)) {
		t.Fatal("release denial lost identity", err)
	}
	o := e.beginCycleObservation()
	o.proposal(err)
	o.update(func(s *cycleObservation) { s.PlacementAttempts++ })
	o.placement(err)
	o.finish("completed", "finished")
	s := e.CycleObservation()
	if s.ResearchBlocked != 2 || s.ProposalErrors != 1 || s.PlacementErrors != 1 || !strings.Contains(cycleObservationText(s), "не прошли независимый допуск") {
		t.Fatal("release denial indistinguishable from absent signal", s)
	}
	if researchEntryReleaseDenied(fmt.Errorf("network failed")) {
		t.Fatal("unknown error classified as research denial")
	}
}

func TestCycleVisibilityActualResearchReleaseDenial(t *testing.T) {
	for _, manual := range []bool{false, true} {
		t.Run(fmt.Sprint(manual), func(t *testing.T) {
			br := &workflowTestBroker{cash: 10000}
			e := newExecutionTestEngine(EngineConfig{Manual: manual, MaxShare: .1}, br, broker.NewJournal(""), nil, execution.CostModel{}, false)
			e.SetStatePath(filepath.Join(t.TempDir(), "engine.json"))
			set := strategy.NewSet(strategy.SetConfig{Enabled: map[string]bool{strategy.AIStrategyName: true},
				AISignal: func(string) strategy.Result {
					return strategy.Result{Name: strategy.AIStrategyName, Signal: strategy.Buy, Score: .99, Fired: true}
				}})
			e.Cycle(context.Background(), workflowTestSource{}, set, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
			s, report := e.cycleStatusSnapshot()
			if s.State != "completed" || s.ResearchBlocked != 1 || s.Decisions != 1 || br.requests != 0 || len(e.PendingOrders()) != 0 {
				t.Fatal("actual research denial concealed or reached broker", s, br.requests)
			}
			if report == nil || len(report.Symbols) != 1 || len(report.Symbols[0].Execution) != 1 ||
				report.Symbols[0].Execution[0].Outcome != "ai_entry_review_failed" {
				t.Fatalf("specific per-instrument denial not exposed: %+v", report)
			}
			if manual && (s.ProposalErrors != 1 || s.PlacementAttempts != 0) {
				t.Fatal("manual release denial not observed", s)
			}
			if !manual && (s.PlacementAttempts != 1 || s.PlacementErrors != 1 || s.PlacementOK != 0) {
				t.Fatal("automatic release denial not observed", s)
			}
		})
	}
}

func TestCycleVisibilitySnapshotConcurrentReaders(t *testing.T) {
	e := &Engine{}
	o := e.beginCycleObservation()
	var group sync.WaitGroup
	for i := 0; i < 4; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			for j := 0; j < 100; j++ {
				_ = e.CycleObservation()
			}
		}()
	}
	for j := 0; j < 100; j++ {
		o.stage("quotes")
	}
	group.Wait()
	o.end(context.Background())
	if s := e.CycleObservation(); s.State != "interrupted" || s.FinishedAt.After(time.Now()) {
		t.Fatal("unfinished cycle looked successful", s)
	}
}

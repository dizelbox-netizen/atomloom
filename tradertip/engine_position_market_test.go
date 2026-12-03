package main

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/intraday"
	"tradertip/internal/moex"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

func positionMarketObservation(offset time.Duration) *trades.EntryMarketData {
	now := time.Now()
	return &trades.EntryMarketData{BarBegin: now.Add(offset), ObservedAt: now, IntervalMinutes: 5}
}

type positionMarketSource struct {
	price  float64
	offset time.Duration
}

func (s positionMarketSource) Candles(context.Context, string, int, time.Time, time.Time) ([]moex.Candle, error) {
	return []moex.Candle{{Begin: time.Now().Add(s.offset), Open: s.price, High: s.price, Low: s.price, Close: s.price, Volume: 100}}, nil
}

type positionMarketBroker struct {
	urgentExitBroker
	quote broker.Quote
}

func (b *positionMarketBroker) Quote(string) (broker.Quote, error) { return b.quote, nil }

func positionMarketEngine(t *testing.T, price float64, quoteAt time.Time) (*Engine, *positionMarketBroker) {
	t.Helper()
	b := &positionMarketBroker{quote: broker.Quote{At: quoteAt, Bid: price, Ask: price + .1}}
	b.positions = []broker.Position{{Ticker: "A", Qty: 10, AvgPrice: 100}}
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "state.json"), b, nil)
	e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100, entryTime: time.Now().Add(-time.Hour)}
	e.prevPrice["A"], e.stops["A"], e.entryStops["A"] = 100, 95, .02
	e.cfg.Trailing = true
	e.SetManual(true)
	return e, b
}

func TestPositionMarketFutureCandleCannotRatchetStop(t *testing.T) {
	e, _ := positionMarketEngine(t, 100, time.Now())
	q := Quote{Ticker: "A", Price: 110, Volatility: 1, EntryMarket: positionMarketObservation(time.Minute)}
	e.trailStops([]Quote{q}, map[string]int{"A": 10}, map[string]float64{"A": 100})
	if e.stops["A"] != 95 {
		t.Fatal("future price changed the durable stop", e.stops["A"])
	}
}

func TestPositionMarketNonfiniteVolCannotPoisonStop(t *testing.T) {
	e, _ := positionMarketEngine(t, 100, time.Now())
	e.trailStops([]Quote{{Ticker: "A", Price: 100, Volatility: math.NaN(), EntryMarket: positionMarketObservation(-time.Second)}}, map[string]int{"A": 10}, map[string]float64{"A": 100})
	if e.stops["A"] != 95 || math.IsNaN(e.stops["A"]) {
		t.Fatal("nonfinite volatility poisoned the stop")
	}
}

func TestPositionMarketAgentCannotTriggerFromStaleSource(t *testing.T) {
	e := agentSafetyEngine(t, &fakeBroker{})
	if err := e.SetAgentProtect("SBER", 95, 110); err != nil {
		t.Fatal(err)
	}
	q := Quote{Ticker: "SBER", Price: 90, EntryMarket: positionMarketObservation(-time.Hour)}
	if acts := e.agentProtectionActions([]Quote{q}, map[string]int{"SBER": 10}, nil); len(acts) != 0 {
		t.Fatal("stale source triggered an agent condition", acts)
	}
}

func TestPositionMarketInvalidDataCannotReplaceCachedPrice(t *testing.T) {
	e, _ := positionMarketEngine(t, 100, time.Now())
	e.Cycle(context.Background(), positionMarketSource{110, time.Minute}, mandatoryChoiceIndicator{strategy.Hold}, []Stock{{Ticker: "A"}}, 5, 2, 0, 0)
	if e.prevPrice["A"] != 100 || e.stops["A"] != 95 {
		t.Fatal("invalid source replaced last usable price or ratchet", e.prevPrice["A"], e.stops["A"])
	}
}

func TestPositionMarketBrokerFallbackCanTriggerPreservedStop(t *testing.T) {
	e, b := positionMarketEngine(t, 90, time.Now())
	e.Cycle(context.Background(), positionMarketSource{110, -time.Hour}, mandatoryChoiceIndicator{strategy.Hold}, []Stock{{Ticker: "A"}}, 5, 2, 0, 0)
	if len(b.submitted) != 1 || b.submitted[0].IsBuy || b.submitted[0].Shares != 10 || b.submitted[0].Price != 0 {
		t.Fatal("fresh broker mark did not preserve the stop exit", b.submitted)
	}
}

func TestPositionMarketBrokerFallbackUnblocksElapsedTimeStop(t *testing.T) {
	for _, tc := range []struct {
		name      string
		bid       float64
		short     bool
		age       time.Duration
		wantOrder bool
	}{
		{name: "fresh bid below entry", bid: 99.9, wantOrder: true},
		{name: "fresh bid at entry", bid: 100, wantOrder: true},
		{name: "fresh bid above entry", bid: 100.1},
		{name: "expired bid", bid: 99.9, age: time.Hour},
		{name: "fresh ask above short entry", bid: 99.95, short: true, wantOrder: true},
		{name: "fresh ask below short entry", bid: 99.8, short: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Now()
			e, b := positionMarketEngine(t, tc.bid, now.Add(-tc.age))
			e.cfg.TimeStop = 30 * time.Minute
			e.winPeak["A"] = 100.2
			reason := timeStopExitReason
			if tc.short {
				b.positions[0].Qty, e.ledger["A"].qty = -10, -10
				delete(e.stops, "A")
				e.winPeak["A"] = 99.8
				reason = timeStopShortExitReason
			}
			deadline := e.ledger["A"].timeStopDeadline(e.cfg.TimeStop)
			if next := e.nextTradeCycleAt(nil, time.Minute, deadline.Add(-10*time.Second), deadline.Add(-time.Second)); !next.Equal(deadline) {
				t.Fatalf("expected a cycle at %s, got %s", deadline, next)
			}
			e.Cycle(context.Background(), positionMarketSource{110, -time.Hour}, mandatoryChoiceIndicator{strategy.Hold}, []Stock{{Ticker: "A"}}, 5, 2, 0, 0)
			if !tc.wantOrder {
				if len(b.submitted) != 0 {
					t.Fatalf("unexpected exit: %+v", b.submitted)
				}
				return
			}
			closing := e.ExitContinuations()
			if len(b.submitted) != 1 || b.submitted[0].IsBuy != tc.short || b.submitted[0].Shares != 10 || b.submitted[0].Price != 0 ||
				len(closing) != 1 || closing[0].Reason != reason {
				t.Fatalf("fresh quote did not release overdue position: orders=%+v exits=%+v", b.submitted, closing)
			}
		})
	}
}

func TestPositionMarketMissingBrokerMarkDoesNotInventPrice(t *testing.T) {
	e, b := positionMarketEngine(t, 90, time.Time{})
	e.Cycle(context.Background(), positionMarketSource{90, -time.Hour}, mandatoryChoiceIndicator{strategy.Hold}, []Stock{{Ticker: "A"}}, 5, 2, 0, 0)
	if len(b.submitted) != 0 || e.stops["A"] != 95 || e.prevPrice["A"] != 100 {
		t.Fatal("unknown current price fabricated a price-based exit or state", b.submitted)
	}
}

func TestPositionMarketCycleProfitExitWithoutFreshCandle(t *testing.T) {
	profitWindow := time.Date(2026, 9, 3, 22, 32, 0, 0, mskZone)
	for _, tc := range []struct {
		name        string
		qty         int
		bid, ask    float64
		quoteOffset time.Duration
		hardExit    bool
		stop        float64
		wantReason  string
		partial     bool
		accruedFee  float64
		realized    float64
	}{
		{name: "long uses bid", qty: 10, bid: 105, ask: 106, wantReason: "фиксация прибыли", partial: true},
		{name: "short uses ask", qty: -10, bid: 94, ask: 95, wantReason: "фиксация прибыли шорта", partial: true},
		{name: "long ask alone is not profit", qty: 10, bid: 100, ask: 106},
		{name: "short bid alone is not profit", qty: -10, bid: 94, ask: 100},
		{name: "expired quote", qty: 10, bid: 105, ask: 106, quoteOffset: -time.Hour},
		{name: "future quote", qty: 10, bid: 105, ask: 106, quoteOffset: time.Hour},
		{name: "missing liquidation side", qty: 10, ask: 106},
		{name: "long fee exceeds gross profit", qty: 10, bid: 100.5, ask: 101, accruedFee: 5.25},
		{name: "short fee exceeds gross profit", qty: -10, bid: 99, ask: 99.5, accruedFee: 5.25},
		{name: "estimated exit costs erase remaining profit", qty: 10, bid: 100.5, ask: 101, accruedFee: 4.5},
		{name: "book spread is paid once", qty: 10, bid: 100.5, ask: 101, accruedFee: 3.8, wantReason: "фиксация прибыли к закрытию дня (расчётный итог 0.20 ₽)"},
		{name: "prior long partial fills erase profit", qty: 10, bid: 105, ask: 106, accruedFee: 2, realized: -52},
		{name: "prior short partial fills erase profit", qty: -10, bid: 94, ask: 95, accruedFee: 2, realized: -52},
		{name: "prior loss recovered after costs", qty: 10, bid: 105, ask: 106, accruedFee: 2, realized: -45, wantReason: "фиксация прибыли"},
		{name: "hard exit without a quote", qty: 10, hardExit: true, wantReason: "выход до закрытия дня"},
		{name: "hard exit despite a loss", qty: 10, bid: 100.5, ask: 101, accruedFee: 7, hardExit: true, wantReason: "выход до закрытия дня"},
		{name: "stop takes precedence", qty: 10, bid: 105, ask: 106, stop: 107, wantReason: "стоп-лосс"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, b := positionMarketEngine(t, tc.bid, time.Now().Add(tc.quoteOffset))
			e.SetIntraday(intraday.New(intraday.DefaultConfig()))
			e.cost = execution.Default()
			e.cfg.ExecConfirm, e.cfg.ExecHold = 3, time.Minute
			b.quote.Ask = tc.ask
			b.positions[0].Qty, e.ledger["A"].qty = tc.qty, tc.qty
			e.ledger["A"].commission, e.ledger["A"].realized = tc.accruedFee, tc.realized
			if tc.realized != 0 {
				e.ledger["A"].opened = 20
			}
			if tc.qty < 0 {
				delete(e.stops, "A")
			} else if tc.stop > 0 {
				e.stops["A"] = tc.stop
			}
			at := profitWindow
			if tc.hardExit {
				at = at.Add(10 * time.Minute)
			}
			run := func() {
				e.cycleWithDecisionClock(context.Background(), positionMarketSource{110, -time.Hour},
					mandatoryChoiceIndicator{strategy.Hold}, []Stock{{Ticker: "A"}}, 5, 2, 0, 0,
					func() time.Time { return at })
			}
			run()
			if tc.wantReason == "" {
				if len(b.submitted) != 0 || len(e.ExitContinuations()) != 0 {
					t.Fatalf("unqualified price triggered an exit: %+v", b.submitted)
				}
				return
			}
			if len(b.submitted) != 1 || b.submitted[0].IsBuy != (tc.qty < 0) || b.submitted[0].Shares != 10 || b.submitted[0].Price != 0 {
				t.Fatalf("expected one bounded market exit: %+v", b.submitted)
			}
			in := e.ExitContinuations()
			if len(in) != 1 || in[0].Remaining != 10 || !strings.HasPrefix(in[0].Reason, tc.wantReason) {
				t.Fatalf("unexpected persisted exit: %+v", in)
			}
			run()
			if len(b.submitted) != 1 {
				t.Fatalf("working market exit was duplicated: %+v", b.submitted)
			}
			if !tc.partial {
				return
			}
			id := b.submitted[0].ID
			fillPrice := tc.bid
			if tc.qty < 0 {
				fillPrice = tc.ask
			}
			b.canceled = map[string]bool{id: true}
			b.final = map[string]broker.OrderState{id: {FilledShares: 3, Price: fillPrice}}
			b.positions[0].Qty = tc.qty * 7 / 10
			b.quote.At = time.Time{}
			run()
			if len(b.submitted) != 2 || b.submitted[1].IsBuy != (tc.qty < 0) || b.submitted[1].Shares != 7 || b.submitted[1].Price != 0 {
				t.Fatalf("expected one order for the canceled remainder: %+v", b.submitted)
			}
		})
	}
}

func TestPositionMarketL1UsesLiquidationSideAndRejectsBadEvidence(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		name  string
		q     broker.Quote
		held  int
		price float64
		basis string
		ok    bool
	}{
		{"long bid", broker.Quote{At: now, Bid: 90, Ask: 110}, 10, 90, "broker_l1_bid", true},
		{"short ask", broker.Quote{At: now, Bid: 90, Ask: 110}, -10, 110, "broker_l1_ask", true},
		{"one-sided bid", broker.Quote{At: now, Bid: 90}, 10, 90, "broker_l1_bid", true},
		{"one-sided ask", broker.Quote{At: now, Ask: 110}, -10, 110, "broker_l1_ask", true},
		{"unknown time", broker.Quote{Bid: 90, Ask: 110}, 10, 0, "", false},
		{"future", broker.Quote{At: now.Add(time.Second), Bid: 90, Ask: 110}, 10, 0, "", false},
		{"old", broker.Quote{At: now.Add(-3 * time.Minute), Bid: 90, Ask: 110}, 10, 0, "", false},
		{"crossed", broker.Quote{At: now, Bid: 110, Ask: 90}, 10, 0, "", false},
		{"missing side", broker.Quote{At: now, Ask: 110}, 10, 0, "", false},
		{"NaN", broker.Quote{At: now, Bid: math.NaN(), Ask: 110}, 10, 0, "", false},
		{"flat", broker.Quote{At: now, Bid: 90, Ask: 110}, 0, 0, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mark, ok := brokerPositionPrice(tc.q, tc.held, now)
			if ok != tc.ok || (ok && (mark.Price != tc.price || mark.Basis != tc.basis || !mark.At.Equal(tc.q.At))) {
				t.Fatalf("unexpected evidence: %+v %v", mark, ok)
			}
		})
	}
}

func TestPositionMarketFallbackNeverAuthorizesEntry(t *testing.T) {
	e, b := positionMarketEngine(t, 100, time.Now())
	e.ledger = map[string]*ledgerPos{}
	b.positions = nil
	e.Cycle(context.Background(), positionMarketSource{100, -time.Hour}, mandatoryChoiceIndicator{strategy.Buy}, []Stock{{Ticker: "A"}}, 5, 2, 0, 0)
	if b.buys+b.sells != 0 || len(e.PendingOrders()) != 0 {
		t.Fatal("broker mark revived an entry from invalid source data")
	}
}

func TestPositionMarketFallbackCoversInheritedShort(t *testing.T) {
	e, b := positionMarketEngine(t, 109, time.Now())
	b.positions[0].Qty = -10
	e.ledger["A"].qty = -10
	delete(e.stops, "A")
	e.shortStops["A"] = 102
	e.Cycle(context.Background(), positionMarketSource{90, -time.Hour}, mandatoryChoiceIndicator{strategy.Hold}, []Stock{{Ticker: "A"}}, 5, 2, 0, 0)
	if b.buys != 1 || b.sells != 0 || e.ShortEnabled() {
		t.Fatal("fresh ask did not cover an inherited short without enabling shorts")
	}
}

func TestPositionMarketFallbackAgentConditionUsesDurableExit(t *testing.T) {
	e, b := positionMarketEngine(t, 90, time.Now())
	e.agentOwned["A"] = true
	delete(e.stops, "A")
	if err := e.SetAgentProtect("A", 95, 110); err != nil {
		t.Fatal(err)
	}
	e.Cycle(context.Background(), positionMarketSource{110, -time.Hour}, mandatoryChoiceIndicator{strategy.Hold}, []Stock{{Ticker: "A"}}, 5, 2, 0, 0)
	if len(b.submitted) != 1 || len(e.ExitContinuations()) != 1 {
		t.Fatal("agent condition did not use durable exit")
	}
	if !strings.Contains(e.ExitContinuations()[0].Reason, "broker_l1_bid") {
		t.Fatal("liquidation observation missing from reason")
	}
}

func TestPositionMarketFallbackCannotBypassUncertainCancel(t *testing.T) {
	e, b := positionMarketEngine(t, 90, time.Now())
	b.cancelErr = errors.New("timeout")
	addWorking(e, "existing", "A", false, 10, 110)
	e.Cycle(context.Background(), positionMarketSource{110, -time.Hour}, mandatoryChoiceIndicator{strategy.Hold}, []Stock{{Ticker: "A"}}, 5, 2, 0, 0)
	if b.sells != 0 || b.cancels != 1 || !e.uncertainTickers["A"] {
		t.Fatal("fresh mark bypassed unresolved cancellation")
	}
}

func TestPositionMarketNoPriceDoesNotSuppressTimeExit(t *testing.T) {
	e, b := positionMarketEngine(t, 90, time.Time{})
	e.cfg.TimeStop = time.Minute
	e.Cycle(context.Background(), positionMarketSource{110, -time.Hour}, mandatoryChoiceIndicator{strategy.Hold}, []Stock{{Ticker: "A"}}, 5, 2, 0, 0)
	if len(b.submitted) != 1 || b.submitted[0].Price != 0 || len(e.PendingOrders()) != 0 {
		t.Fatal("unknown price blocked an independent time exit")
	}
}

func TestTimeStopUsesBrokerMarkAndBookedCosts(t *testing.T) {
	for _, tc := range []struct {
		name       string
		commission float64
		wantExit   bool
	}{
		{"profitable at current bid", 1, false},
		{"commission exceeds gain", 100, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, b := positionMarketEngine(t, 105, time.Now())
			e.cfg.TimeStop = time.Minute
			e.ledger["A"].commission = tc.commission
			source := exitCycleCandleSource{read: func(context.Context) error { return errors.New("no closed candle") }}
			e.Cycle(context.Background(), source, mandatoryChoiceIndicator{strategy.Hold}, []Stock{{Ticker: "A"}}, 5, 2, 0, 0)
			if tc.wantExit {
				if len(b.submitted) != 1 || b.submitted[0].Price != 0 || len(e.ExitContinuations()) != 1 {
					t.Fatalf("time stop ignored the full position loss: %+v", b.submitted)
				}
			} else if len(b.submitted) != 0 || len(e.ExitContinuations()) != 0 {
				t.Fatalf("missing strategy candle overrode the profitable broker bid: %+v", b.submitted)
			}
		})
	}
}

func TestPositionMarketNoDataCheckpointKeepsPositionAndStop(t *testing.T) {
	e, _ := positionMarketEngine(t, 90, time.Time{})
	e.Cycle(context.Background(), positionMarketSource{110, -time.Hour}, mandatoryChoiceIndicator{strategy.Hold}, []Stock{{Ticker: "A"}}, 5, 2, 0, 0)
	r := recoveryEngine(t, e.statePath, &fakeBroker{}, nil)
	r.RestoreState()
	if r.ledger["A"].qty != 10 || r.stops["A"] != 95 || r.entryStops["A"] != .02 {
		t.Fatal("invalid source damaged saved risk state")
	}
}

func TestPositionMarketInvalidMetricsRemainSerializable(t *testing.T) {
	e, _ := positionMarketEngine(t, 90, time.Time{})
	q := []Quote{{Ticker: "A", Price: math.Inf(1), Volatility: math.NaN(), TakeProfit: math.Inf(1), Score: math.NaN()}}
	e.sanitizeSourceQuotes(q, time.Now())
	data, err := json.Marshal(q)
	if err != nil || q[0].Price != 0 || q[0].PriceDataIssue == "" || q[0].Error == "" {
		t.Fatal("invalid derived fields broke monitoring or retained a usable price", err, string(data))
	}
}

func TestPositionMarketBadAuxiliaryDataCannotCaptureContext(t *testing.T) {
	e, _ := positionMarketEngine(t, 90, time.Now())
	q := Quote{Ticker: "A", Price: 100, EntryMarket: positionMarketObservation(-time.Second), EntryDataIssue: "entry_dependency_read_failed", Regime: "боковик", Volatility: 1, TurnoverPM: 500000, RVOL: 1, Score: .9}
	e.gateMu.Lock()
	inputs := e.entryDecisionInputs([]Quote{q}, time.Now(), nil)
	e.gateMu.Unlock()
	e.rememberPolicyContexts([]Quote{q}, time.Now())
	if len(inputs) != 0 || len(e.policyContexts) != 0 {
		t.Fatal("invalid auxiliary data became original decision context")
	}
	if why := sourceQuotePriceIssue(q, time.Now(), true); why != "" {
		t.Fatal("usable primary price was lost with auxiliary context", why)
	}
}

type positionMarketAuxFailure struct{ positionMarketSource }

func (s positionMarketAuxFailure) Candles(ctx context.Context, ticker string, interval int, from, till time.Time) ([]moex.Candle, error) {
	if interval == 60 {
		return nil, errors.New("offline")
	}
	return s.positionMarketSource.Candles(ctx, ticker, interval, from, till)
}

func TestPositionMarketAuxFailureKeepsPrimaryStopAvailable(t *testing.T) {
	e, b := positionMarketEngine(t, 90, time.Now())
	e.cfg.H1Bars = 1
	e.Cycle(context.Background(), positionMarketAuxFailure{positionMarketSource{90, -time.Second}}, mandatoryChoiceIndicator{strategy.Buy}, []Stock{{Ticker: "A"}}, 5, 2, 0, 0)
	if len(b.submitted) != 1 || b.submitted[0].Price != 0 {
		t.Fatal("auxiliary outage disabled protection on a usable primary price")
	}
}

func TestPositionMarketDuplicateSourceCannotChangeRatchet(t *testing.T) {
	e, _ := positionMarketEngine(t, 100, time.Now())
	e.Cycle(context.Background(), positionMarketSource{110, -time.Second}, mandatoryChoiceIndicator{strategy.Hold}, []Stock{{Ticker: "A"}, {Ticker: "A"}}, 5, 2, 0, 0)
	if e.stops["A"] != 95 || e.prevPrice["A"] != 100 {
		t.Fatal("duplicate source changed stop or cache")
	}
}

func TestPositionMarketRiskMarkNeverBecomesStrategyPrice(t *testing.T) {
	e, b := positionMarketEngine(t, 90, time.Now())
	q := []Quote{{Ticker: "A", Price: 110, EntryMarket: positionMarketObservation(-time.Hour)}}
	e.sanitizeSourceQuotes(q, time.Now())
	marks := e.positionPriceObservations(context.Background(), q, map[string]int{"A": 10})
	if marks["A"].Price != 90 || q[0].Price != 0 || q[0].PositionRiskPrice != 90 || q[0].PositionPriceSource != "broker_l1_bid" {
		t.Fatal("protection price was mixed with a strategy price")
	}
	b.quote.At = time.Time{}
	marks = e.positionPriceObservations(context.Background(), q, map[string]int{"A": 10})
	if len(marks) != 0 || q[0].PositionRiskPrice != 0 || q[0].PositionPriceIssue == "" {
		t.Fatal("unavailable broker observation retained an old diagnostic mark")
	}
}

func TestPositionMarketConsoleShowsUnknownPnL(t *testing.T) {
	for _, price := range []float64{0, math.NaN(), math.Inf(1)} {
		text := strings.Join(tuiSidebar(tuiInfo{Positions: []ConPos{{Ticker: "A", Qty: 10, Avg: 100, Price: price}}}, 80, 120), "\n")
		if !strings.Contains(text, "P/L неизвестен") {
			t.Fatal("unknown current mark displayed numeric P/L", text)
		}
	}
}

func TestPositionMarketDashboardCannotUseOldQuoteAsCurrent(t *testing.T) {
	d := &dashboard{quotes: []Quote{{Ticker: "A", Price: 110, EntryMarket: positionMarketObservation(-time.Hour)}}}
	if d.quotePrice("A") != 0 || len(d.accountPrices()) != 0 {
		t.Fatal("old price entered a current-account or order calculation")
	}
}

func TestPositionMarketAgentAPIKeepsPositionWithUnknownPnL(t *testing.T) {
	e, _ := positionMarketEngine(t, 90, time.Time{})
	d := &dashboard{eng: e, quotes: []Quote{{Ticker: "A", Price: 110, EntryMarket: positionMarketObservation(-time.Hour)}}}
	w := httptest.NewRecorder()
	d.agentUniverseHandler(w, httptest.NewRequest(http.MethodGet, "/api/agent/universe", nil))
	var body struct {
		Universe []agentUniverseItem `json:"universe"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusOK || len(body.Universe) != 1 || body.Universe[0].Position != 10 || body.Universe[0].Price != 0 || body.Universe[0].UnrealPnLKnown {
		t.Fatal("missing price erased position or fabricated zero P/L", w.Body.String())
	}
}

func TestPositionMarketFallbackProtectsTickerOutsideCurrentUniverse(t *testing.T) {
	e, b := positionMarketEngine(t, 90, time.Now())
	e.Cycle(context.Background(), positionMarketSource{100, -time.Second}, mandatoryChoiceIndicator{strategy.Hold}, []Stock{{Ticker: "B"}}, 5, 2, 0, 0)
	if len(b.submitted) != 1 || b.submitted[0].Ticker != "A" || b.submitted[0].Shares != 10 {
		t.Fatal("missing universe row disabled an existing position stop")
	}
}

func TestPositionMarketIndependentStopRejectsWrongSideOrFutureMark(t *testing.T) {
	e, _ := positionMarketEngine(t, 90, time.Now())
	for _, mark := range []positionPriceObservation{{Price: 90, At: time.Now(), Basis: "broker_l1_ask"}, {Price: 90, At: time.Now().Add(time.Minute), Basis: "broker_l1_bid"}, {Price: 90, At: time.Now(), Basis: "unknown"}} {
		if acts := e.positionPriceStopActions(map[string]positionPriceObservation{"A": mark}, map[string]int{"A": 10}, map[string]float64{"A": 100}, nil); len(acts) != 0 {
			t.Fatal("invalid reduction evidence triggered a stop", acts)
		}
	}
}

func TestPositionMarketAgentAPIExplicitlyDistinguishesKnownZeroPnL(t *testing.T) {
	e, _ := positionMarketEngine(t, 100, time.Now())
	d := &dashboard{eng: e, quotes: []Quote{{Ticker: "A", Price: 100, EntryMarket: positionMarketObservation(-time.Second)}}}
	w := httptest.NewRecorder()
	d.agentUniverseHandler(w, httptest.NewRequest(http.MethodGet, "/api/agent/universe", nil))
	var body struct {
		Universe []agentUniverseItem `json:"universe"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Universe) != 1 || body.Universe[0].Position != 10 || !body.Universe[0].UnrealPnLKnown || body.Universe[0].UnrealPnL != 0 {
		t.Fatal("known zero P/L was represented as unknown", w.Body.String())
	}
}

func TestPositionMarketInvalidVolKeepsEstablishedStopActive(t *testing.T) {
	e, _ := positionMarketEngine(t, 90, time.Now())
	q := []Quote{{Ticker: "A", Price: 90, Volatility: math.NaN(), EntryMarket: positionMarketObservation(-time.Second)}}
	pos, avg := map[string]int{"A": 10}, map[string]float64{"A": 100}
	e.trailStops(q, pos, avg)
	marks := e.positionPriceObservations(context.Background(), q, pos)
	acts := e.positionPriceStopActions(marks, pos, avg, nil)
	if len(acts) != 1 || acts[0].Shares != 10 || acts[0].Price != 0 || e.stops["A"] != 95 {
		t.Fatal("unusable derived volatility disabled an already established stop")
	}
}

func TestPositionMarketDerivedPoisonKeepsPriceAndPreservedStop(t *testing.T) {
	e, _ := positionMarketEngine(t, 90, time.Now())
	q := []Quote{{Ticker: "A", Price: 90, Volatility: math.NaN(), Score: math.Inf(1), Indicators: []float64{math.NaN()}, EntryMarket: positionMarketObservation(-time.Second)}}
	e.sanitizeSourceQuotes(q, time.Now())
	if _, err := json.Marshal(q); err != nil {
		t.Fatal("bad derived metrics broke monitoring", err)
	}
	if q[0].Price != 90 || q[0].DerivedDataIssue == "" || q[0].StopInputsIssue == "" || len(q[0].Indicators) != 0 {
		t.Fatal("valid price lost or broken features passed admission")
	}
	pos, avg := map[string]int{"A": 10}, map[string]float64{"A": 100}
	e.trailStops(q, pos, avg)
	acts := e.positionPriceStopActions(e.positionPriceObservations(context.Background(), q, pos), pos, avg, nil)
	if e.stops["A"] != 95 || len(acts) != 1 || acts[0].Shares != 10 {
		t.Fatal("unknown volatility became a default stop or disabled protection")
	}
}

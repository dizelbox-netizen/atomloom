package backtest

import (
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/marketmeta"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

type clockControl struct {
	Buy, Sell map[int]bool
	Lengths   []int
}

func (c *clockControl) Signal(p []float64) (strategy.Signal, string) {
	c.Lengths = append(c.Lengths, len(p))
	if c.Buy[len(p)] {
		return strategy.Buy, "closed source bar"
	}
	if c.Sell[len(p)] {
		return strategy.Sell, "closed source exit"
	}
	return strategy.Hold, ""
}

func clockTape(count int) []moex.Candle {
	var cs []moex.Candle
	for i := 0; i < count; i++ {
		cs = append(cs, entryCausalCandle(participationAt().Add(time.Duration(i)*time.Minute), 100, 100))
		cs[i].Volume = 100
	}
	return cs
}

func clockStock(ticker string, fine []moex.Candle) BasketStock {
	s := BasketStock{Ticker: ticker, Lot: 1, IntervalMinutes: 5, ExecutionCandles: fine}
	for i := 0; i < len(fine); i += 5 {
		c := fine[i]
		for j := i + 1; j < i+5; j++ {
			c.High, c.Low, c.Close = math.Max(c.High, fine[j].High), math.Min(c.Low, fine[j].Low), fine[j].Close
			c.Volume += fine[j].Volume
		}
		s.Candles = append(s.Candles, c)
	}
	return s
}

func clockParams() BasketParams {
	return BasketParams{Initial: 10000, EntryJournal: true, MinStopPct: .5, MaxPositions: 3,
		Risk: risk.Config{PerTradeRisk: .1, MaxPosShare: .1, MaxDailyLoss: .25, MaxDrawdown: .5},
		Liquidity: &BasketLiquidity{Participation: .1, Availability: 1, EntryPriceBoundPct: .01,
			ParticipationWindowMinutes: 5, ExecutionIntervalMinutes: 1, EntryTTLMinutes: 5}}
}

func clockRun(t *testing.T, ind interface{}, stocks []BasketStock, p BasketParams) *BasketResult {
	t.Helper()
	r := RunBasket(ind, stocks, p)
	if r.Full.InputError != "" {
		t.Fatal(r.Full.InputError)
	}
	if r.Clock == nil || !r.Clock.PortfolioReturnAvailable || r.Clock.EconomicsValidated || r.Clock.LiveAuthorized {
		t.Fatal("missing scope or invented authority", r.Clock)
	}
	if math.Abs(r.Accounting.ReconciliationResidual) > 1e-8 {
		t.Fatal("ledger did not reconcile", r.Accounting)
	}
	metadata := map[string][]json.RawMessage{}
	for _, s := range stocks {
		for _, m := range s.Metadata {
			metadata[s.Ticker] = append(metadata[s.Ticker], m.Artifact())
		}
	}
	raw, err := json.Marshal(map[string]interface{}{"Name": t.Name(), "Parameters": p, "Stocks": stocks, "Metadata": metadata,
		"Cash": r.Cash, "Equity": r.Full.Capital, "Clock": r.Clock, "Positions": r.Positions,
		"Accounting": r.Accounting, "Trades": r.Trades, "Entries": r.EntryEvents, "Exits": r.ExitEvents,
		"Liquidity": r.LiquidityExecution, "Risk": r.RiskExecution})
	if err != nil {
		t.Fatal(err)
	}
	t.Log("MC2_EVIDENCE=" + string(raw))
	return r
}

func TestBasketClockClosedSourceOnlyAndHandPartialCash(t *testing.T) {
	fine := clockTape(15)
	for n, volume := range []int{30, 20, 40} {
		fine[5+n].Volume, fine[10+n].Volume = volume, volume
	}
	for n, price := range []float64{110, 100, 90} {
		fine[10+n] = entryCausalCandle(fine[10+n].Begin, price, price)
		fine[10+n].Volume = []int{30, 20, 40}[n]
	}
	p := clockParams()
	p.Cost = execution.CostModel{CommissionPct: .001}
	ind := &clockControl{Buy: map[int]bool{1: true}, Sell: map[int]bool{2: true}}
	r := clockRun(t, ind, []BasketStock{clockStock("A", fine)}, p)
	if !reflect.DeepEqual(ind.Lengths, []int{1, 2, 3}) || r.Clock.SignalRows != 3 || r.Clock.ExecutionRows != 15 {
		t.Fatal("minute bars leaked into indicators", ind.Lengths)
	}
	if len(r.Clock.Orders) != 1 || r.Clock.Orders[0].Submitted != 9 || r.Clock.Orders[0].Filled != 9 || r.Clock.Orders[0].Status != "FILLED" || r.EntryExecution.Filled != 1 {
		t.Fatal("partial fills became multiple positions", r.Clock.Orders, r.EntryExecution)
	}
	for n, e := range r.EntryEvents {
		if e.Reason != "filled" || e.ExecutionBar != 5+n || e.Shares != []int{3, 2, 4}[n] || !e.SignalBarBegin.Equal(fine[0].Begin) || !e.RequestAt.Equal(fine[5].Begin) || !e.AvailableAt.Equal(fine[5+n].Begin.Add(time.Minute)) {
			t.Fatal("hand entry or premature availability", e)
		}
	}
	if len(r.EntryEvents) != 3 || len(r.Trades) != 1 || len(r.Positions) != 0 || math.Abs(r.Cash-9988.21) > 1e-8 || math.Abs(r.Accounting.ClosedGrossPnL+10) > 1e-8 || math.Abs(r.Accounting.PaidCommission-1.79) > 1e-8 || math.Abs(r.Accounting.Turnover-1790) > 1e-8 {
		t.Fatal("manual 900 buy, 890 sell, 1.79 fees", r.Cash, r.Accounting)
	}
}

func TestBasketClockLosingCloseLimitCountsPositionOnceAfterPartialExecutions(t *testing.T) {
	fine := clockTape(40)
	for _, start := range []int{5, 10, 20, 25} {
		for i, volume := range []int{30, 20, 50} {
			fine[start+i].Volume = volume
		}
	}
	p := clockParams()
	p.Cost = execution.CostModel{CommissionPct: .001}
	p.MaxDailyLosingCloses = 2
	ind := &clockControl{Buy: map[int]bool{1: true, 4: true, 7: true}, Sell: map[int]bool{2: true, 5: true}}
	r := clockRun(t, ind, []BasketStock{clockStock("A", fine)}, p)
	if len(r.Trades) != 2 || len(r.Positions) != 0 || len(r.Clock.Orders) != 2 ||
		r.EntryExecution.Rejected["daily_losing_closes_limit"] != 1 {
		t.Fatalf("partial executions changed the daily closing limit: trades=%d, positions=%d, orders=%d, rejects=%v",
			len(r.Trades), len(r.Positions), len(r.Clock.Orders), r.EntryExecution.Rejected)
	}
	if r.Accounting.PaidCommission <= 0 || r.Accounting.ClosedNetPnL >= 0 {
		t.Fatalf("fee-only losses were not recognized: %+v", r.Accounting)
	}
}

func TestBasketClockTTLSealsQuantityAndCancelsRemainder(t *testing.T) {
	fine := clockTape(15)
	for i := 5; i < 8; i++ {
		fine[i].Volume = 20
	}
	fine[8].Volume, fine[9].Volume = 10000, 10000
	p := clockParams()
	p.Liquidity.EntryTTLMinutes, p.MaxEntriesPerTickerDay = 3, 1
	r := clockRun(t, &clockControl{Buy: map[int]bool{1: true}, Sell: map[int]bool{2: true}}, []BasketStock{clockStock("A", fine)}, p)
	o := r.Clock.Orders[0]
	if o.Submitted != 9 || o.Filled != 6 || o.Cancelled != 3 || o.Remaining != 0 || o.Status != "CANCELLED" || o.Reason != "entry_ttl_expired" || !o.ClosedAt.Equal(fine[8].Begin) || r.EntryExecution.Filled != 1 || r.Cash != 10000 || len(r.Trades) != 1 {
		t.Fatal("TTL or entry quota counted partial executions", o, r.Cash)
	}
}

func TestBasketClockProactiveQuotaCountsSubmittedOrders(t *testing.T) {
	for _, tc := range []struct {
		name    string
		volumes [3]int
		filled  int
		fills   int
	}{
		{name: "cancelled_unfilled", volumes: [3]int{1, 1, 1}},
		{name: "partial_fills", volumes: [3]int{20, 30, 40}, filled: 9, fills: 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prior := clockTape(150)
			for i := range prior {
				prior[i].Begin = prior[i].Begin.AddDate(0, 0, -3)
				prior[i].High, prior[i].Low = 101, 99
			}
			a, b := clockTape(15), clockTape(15)
			for i, v := range tc.volumes {
				a[5+i].Volume = v
			}
			cfg := accountingProactiveCfg("")
			cfg.MaxTradesPerDay = 1
			p := clockParams()
			p.Proactive = &cfg
			p.Cost.CommissionPct = .001
			p.Liquidity.EntryTTLMinutes = 3
			stocks := []BasketStock{
				clockStock("A", append(append([]moex.Candle(nil), prior...), a...)),
				clockStock("B", append(append([]moex.Candle(nil), prior...), b...)),
			}
			r := RunBasket(&clockControl{Buy: map[int]bool{31: true, 32: true}}, stocks, p)
			if r.Full.InputError != "" || r.Clock == nil || r.Proactive == nil {
				t.Fatalf("invalid fixture: %+v", r.Full)
			}
			if r.Proactive.Approved != 1 || len(r.Clock.Orders) != 1 ||
				r.EntryExecution.Rejected["proactive_execution_budget"] != 1 {
				t.Fatalf("quota did not count one admitted order: %+v %+v %+v", r.Clock.Orders, r.EntryExecution, r.Proactive)
			}
			order := r.Clock.Orders[0]
			if order.Ticker != "A" || order.Filled != tc.filled || order.Remaining != 0 ||
				order.Cancelled != order.Submitted-tc.filled {
				t.Fatalf("quota changed the lifecycle of the admitted order: %+v", order)
			}
			fills := 0
			for _, event := range r.EntryEvents {
				if event.Reason == "filled" {
					fills++
				}
			}
			if fills != tc.fills {
				t.Fatalf("expected %d fill events, got %d", tc.fills, fills)
			}
			fee := float64(tc.filled) * 100 * p.Cost.CommissionPct
			if math.Abs(r.Accounting.PaidCommission-fee) > 1e-8 || math.Abs(r.Full.Capital-(p.Initial-fee)) > 1e-8 {
				t.Fatalf("expected commission only on filled shares: %+v", r.Accounting)
			}
		})
	}
}

func TestBasketClockWorkingEntryCancelsOnObservedProactiveLoss(t *testing.T) {
	for _, tc := range []struct {
		name       string
		minutes    int
		lossMinute int
		openGain   bool
	}{
		{name: "lower_valuation_tightens_budget", minutes: 15, lossMinute: 6},
		{name: "open_gain_does_not_expand_budget", minutes: 15, lossMinute: 6, openGain: true},
		{name: "final_observation_cancels_remainder", minutes: 10, lossMinute: 9},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prior := clockTape(150)
			for i := range prior {
				prior[i].Begin = prior[i].Begin.AddDate(0, 0, -3)
				prior[i].High, prior[i].Low = 101, 99
			}
			withPrior := func(ticker string, today []moex.Candle) BasketStock {
				return clockStock(ticker, append(append([]moex.Candle(nil), prior...), today...))
			}
			a, b := clockTape(tc.minutes), clockTape(tc.minutes)
			for i := tc.lossMinute; i < len(a); i++ {
				a[i].Open, a[i].High, a[i].Low, a[i].Close = 89.17, 89.17, 89.17, 89.17
			}
			for i := 6; i < len(b); i++ {
				b[i].Volume = 0
			}
			b[5].Volume, b[tc.lossMinute].Volume = 10, 10
			if tc.lossMinute+1 < len(b) {
				b[tc.lossMinute+1].Volume = 10
			}
			stocks := []BasketStock{withPrior("A", a), withPrior("B", b)}
			if tc.openGain {
				c := clockTape(tc.minutes)
				for i := tc.lossMinute; i < len(c); i++ {
					c[i].Open, c[i].High, c[i].Low, c[i].Close = 122, 122, 122, 122
				}
				stocks = append(stocks, withPrior("C", c))
			}

			cfg := accountingProactiveCfg("")
			cfg.MaxTradesPerDay = len(stocks)
			p := clockParams()
			p.Proactive, p.IntraBarStopTake, p.MinStopPct = &cfg, true, .05
			p.Cost.CommissionPct, p.Risk.MaxDailyLoss, p.Liquidity.EntryTTLMinutes = .001, .01, 8
			r := RunBasket(&clockControl{Buy: map[int]bool{31: true}}, stocks, p)
			if r.Full.InputError != "" || r.Clock == nil || len(r.Clock.Orders) != len(stocks) ||
				r.Proactive == nil || r.Proactive.Approved != len(stocks) || len(r.Trades) != 1 || r.Trades[0].Ticker != "A" {
				t.Fatalf("invalid loss fixture: input=%q, clock=%+v, proactive=%+v, trades=%+v", r.Full.InputError, r.Clock, r.Proactive, r.Trades)
			}
			if r.ExitExecution.DailyHaltedAtDataEnd || r.RiskExecution.DrawdownHalted {
				t.Fatalf("fixture hit the independent portfolio stop: %+v", r.Accounting)
			}
			order := r.Clock.Orders[1]
			observed := b[tc.lossMinute].Begin.Add(time.Minute)
			if order.Ticker != "B" || order.Submitted != 9 || order.Filled != 2 || order.Cancelled != 7 || order.Remaining != 0 ||
				order.Reason != "proactive_working_entry_budget" || !order.ClosedAt.Equal(observed) {
				t.Fatalf("wrong cancellation at %s after the two observable fills: %+v, P/L=%.5f, equity=%.5f", observed, order, r.Proactive.DayPnL, r.Full.Capital)
			}
			if tc.openGain {
				if r.Full.Capital <= p.Initial || r.Proactive.DayPnL > -p.Initial*p.Risk.MaxDailyLoss || r.Proactive.DayPnL <= -r.Full.Capital*p.Risk.MaxDailyLoss {
					t.Fatalf("loss must breach the starting basis only: P/L=%.5f equity=%.5f", r.Proactive.DayPnL, r.Full.Capital)
				}
			} else if r.Proactive.DayPnL <= -p.Initial*p.Risk.MaxDailyLoss || r.Proactive.DayPnL > -r.Full.Capital*p.Risk.MaxDailyLoss {
				t.Fatalf("loss must breach the reduced basis only: P/L=%.5f equity=%.5f", r.Proactive.DayPnL, r.Full.Capital)
			}
			if math.Abs(r.Accounting.ReconciliationResidual) > 1e-8 || r.Clock.ReservedCashAtDataEnd != 0 {
				t.Fatalf("cancellation left cash unreconciled: %+v, remainder=%v", r.Accounting, r.Clock.ReservedCashAtDataEnd)
			}
		})
	}
}

func TestBasketClockProactiveRolloverUsesRealizedPnL(t *testing.T) {
	for _, tc := range []struct {
		name     string
		closeA   bool
		wantMode string
	}{
		{name: "unrealized_loss", wantMode: "обычный"},
		{name: "realized_loss_offset_by_open_gain", closeA: true, wantMode: "суженный"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prior := clockTape(150)
			for i := range prior {
				prior[i].Begin = prior[i].Begin.AddDate(0, 0, -3)
				prior[i].High, prior[i].Low = 101, 99
			}
			session := func(ticker string, count, moveAt int, price float64) BasketStock {
				current, next := clockTape(count), clockTape(5)
				for i := moveAt; i < len(current); i++ {
					current[i].Open, current[i].High, current[i].Low, current[i].Close = price, price, price, price
				}
				for i := range next {
					next[i].Begin = next[i].Begin.AddDate(0, 0, 1)
					next[i].Open, next[i].High, next[i].Low, next[i].Close = price, price, price, price
				}
				fine := append(append([]moex.Candle(nil), prior...), current...)
				return clockStock(ticker, append(fine, next...))
			}

			cfg := accountingProactiveCfg("")
			cfg.NarrowLossPct, cfg.NarrowTopN = .01, 0
			p := clockParams()
			p.Proactive = &cfg
			indicator := &clockControl{Buy: map[int]bool{31: true}}
			stocks := []BasketStock{session("A", 20, 10, 80)}
			if tc.closeA {
				indicator.Sell = map[int]bool{33: true}
				stocks = append(stocks, session("B", 10, 6, 130))
				p.Cost.CommissionPct = .001
			}

			var plans map[string]string
			debugBasketPlans = func(result map[string]string) { plans = result }
			t.Cleanup(func() { debugBasketPlans = nil })
			r := RunBasket(indicator, stocks, p)
			if r.Full.InputError != "" || r.Proactive == nil || len(r.Positions) != 1 {
				t.Fatalf("invalid rollover fixture: input=%q positions=%+v", r.Full.InputError, r.Positions)
			}
			if tc.closeA {
				if len(r.Trades) != 1 || r.Trades[0].Ticker != "A" || r.Positions[0].Ticker != "B" ||
					r.Accounting.ClosedNetPnL >= -100 || r.Accounting.EquityChange <= 0 {
					t.Fatalf("expected a closed loss and an offsetting open gain: %+v positions=%+v", r.Accounting, r.Positions)
				}
			} else if len(r.Trades) != 0 || r.Accounting.PaidCommission != 0 || r.Accounting.EquityChange >= -100 {
				t.Fatalf("expected an unrealized loss only: %+v", r.Accounting)
			}
			for _, stock := range stocks {
				if got := plans[stock.Ticker+"|2026-01-13"]; got != tc.wantMode {
					t.Errorf("%s next session mode = %q, want %q", stock.Ticker, got, tc.wantMode)
				}
			}
		})
	}
}

func TestBasketClockFutureExecutionVolumeCannotResizeSubmission(t *testing.T) {
	var requests []BasketLiquidityRequest
	for _, volume := range []int{10, 10000} {
		fine := clockTape(15)
		fine[5].Volume = volume
		r := clockRun(t, &clockControl{Buy: map[int]bool{1: true}}, []BasketStock{clockStock("A", fine)}, clockParams())
		requests = append(requests, r.LiquidityExecution.Requests[0])
	}
	if !reflect.DeepEqual(requests[0], requests[1]) {
		t.Fatal("future volume changed an already sealed request", requests)
	}
}

func TestBasketClockProtectiveReductionCancelsUnfilledEntry(t *testing.T) {
	fine := clockTape(15)
	fine[5].Volume, fine[6].Volume, fine[6].Low = 30, 20, 40
	fine[7] = entryCausalCandle(fine[7].Begin, 90, 90)
	p := clockParams()
	p.Cost.CommissionPct, p.IntraBarStopTake = .001, true
	r := clockRun(t, &clockControl{Buy: map[int]bool{1: true}}, []BasketStock{clockStock("A", fine)}, p)
	o := r.Clock.Orders[0]
	if o.Filled != 5 || o.Cancelled != 4 || o.Remaining != 0 || o.Status != "CANCELLED" || len(r.Positions) != 0 || len(r.Trades) != 1 || math.Abs(r.Cash-9949.05) > 1e-8 {
		t.Fatal("stop replenished a partially closed entry", o, r.Cash)
	}
	for _, a := range r.LiquidityExecution.Attempts {
		if a.Filled > a.WindowCapacity-a.UsedBefore || a.WindowBegin.Equal(fine[6].Begin) && a.Kind == "attached_stop" && a.Filled != 0 {
			t.Fatal("entry and stop reused physical volume", a)
		}
	}
}

func TestBasketClockMissingSignalBarStillRunsPhysicalProtection(t *testing.T) {
	fine := clockTape(15)
	fine[7].Low = 40
	s := clockStock("A", fine)
	s.Candles = append(s.Candles[:1:1], s.Candles[2:]...)
	p := clockParams()
	p.IntraBarStopTake = true
	ind := &clockControl{Buy: map[int]bool{1: true}}
	r := clockRun(t, ind, []BasketStock{s}, p)
	if len(ind.Lengths) != 2 || len(r.Trades) != 1 || r.Trades[0].ExitTime != 7 || r.Cash != 9460 {
		t.Fatal("missing coarse candle disabled risk or invented signal", ind.Lengths, r.Trades, r.Cash)
	}
}

func TestBasketClockReservedCapitalAndPendingDataEnd(t *testing.T) {
	fine := clockTape(10)
	for i := 5; i < 10; i++ {
		fine[i].Volume = 1
	}
	p := clockParams()
	p.Cost.CommissionPct, p.Risk.MaxPosShare, p.Risk.PerTradeRisk = .001, .6, .6
	p.Liquidity.Participation, p.Liquidity.EntryTTLMinutes, p.MaxPositions = 1, 7, 2
	stocks := []BasketStock{clockStock("C", fine), clockStock("B", fine), clockStock("A", fine)}
	r := clockRun(t, &clockControl{Buy: map[int]bool{1: true}}, stocks, p)
	if len(r.Clock.Orders) != 2 || r.EntryExecution.Filled != 2 || math.Abs(r.Cash-8999) > 1e-8 || math.Abs(r.Full.Capital-9999) > 1e-8 || r.Clock.ReservedCashAtDataEnd <= 0 || r.LiquidityExecution.MaximumReservedCash > p.Initial || len(r.Positions) != 2 {
		t.Fatal("free cash was confused with unreserved cash", r.Cash, r.Full.Capital, r.Clock)
	}
	for _, o := range r.Clock.Orders {
		if o.Filled != 5 || o.Remaining <= 0 || o.Cancelled != 0 || o.Status != "PARTIALLY_FILLED" || !o.ClosedAt.IsZero() || o.Ticker == "C" {
			t.Fatal("unobserved future fabricated cancellation/fill", o)
		}
	}
}

func TestBasketClockHoldAndSignalDelayKeepSourceUnits(t *testing.T) {
	p := clockParams()
	p.MaxHoldBars, p.Liquidity.ExtraSignalDelayBars = 1, 1
	fine := clockTape(25)
	r := clockRun(t, &clockControl{Buy: map[int]bool{1: true}}, []BasketStock{clockStock("A", fine)}, p)
	if len(r.Trades) != 1 || r.Trades[0].EntryTime != 10 || r.Trades[0].ExitTime != 20 {
		t.Fatal("source delay or hold silently became minutes", r.Trades)
	}
}

func TestBasketClockCooldownsKeepSourceUnits(t *testing.T) {
	for _, loss := range []bool{false, true} {
		t.Run(map[bool]string{true: "loss", false: "entry"}[loss], func(t *testing.T) {
			fine := clockTape(35)
			for i := 10; i < 15; i++ {
				fine[i] = entryCausalCandle(fine[i].Begin, 90, 90)
			}
			p := clockParams()
			if loss {
				p.LossCooldown = 3
			} else {
				p.Cooldown = 3
			}
			r := clockRun(t, &clockControl{Buy: map[int]bool{1: true, 3: true, 5: true}, Sell: map[int]bool{2: true, 4: true, 6: true}}, []BasketStock{clockStock("A", fine)}, p)
			if len(r.Trades) != 2 || r.Trades[0].EntryTime != 5 || r.Trades[1].EntryTime != 25 {
				t.Fatal("pause counted physical candles", r.Trades)
			}
		})
	}
}

func TestBasketClockLaterTrailingCannotChangeEarlierMinute(t *testing.T) {
	fine := clockTape(15)
	for n, price := range []float64{100, 102, 110, 120, 102} {
		fine[5+n] = entryCausalCandle(fine[5+n].Begin, price, price)
	}
	fine[6].Low = 96
	fine[10] = entryCausalCandle(fine[10].Begin, 96, 96)
	p := clockParams()
	p.MinStopPct, p.Trailing, p.IntraBarStopTake = .05, true, true
	r := clockRun(t, &clockControl{Buy: map[int]bool{1: true}}, []BasketStock{clockStock("A", fine)}, p)
	if len(r.Trades) != 1 || r.Trades[0].EntryTime != 5 || r.Trades[0].ExitTime != 10 || r.Cash != 9964 {
		t.Fatal("future coarse close tightened past protective level", r.Trades, r.Cash)
	}
}

func TestBasketClockInvalidDataAndDeclarationsReject(t *testing.T) {
	for _, change := range []func(*BasketStock, *BasketParams){
		func(s *BasketStock, p *BasketParams) { s.ExecutionCandles = nil },
		func(s *BasketStock, p *BasketParams) {
			s.ExecutionCandles = append(s.ExecutionCandles[:6:6], s.ExecutionCandles[7:]...)
		},
		func(s *BasketStock, p *BasketParams) { s.ExecutionCandles[6].Volume++ },
		func(s *BasketStock, p *BasketParams) { s.ExecutionCandles[6].Begin = s.ExecutionCandles[5].Begin },
		func(s *BasketStock, p *BasketParams) { p.Liquidity.ExecutionIntervalMinutes = 2 },
		func(s *BasketStock, p *BasketParams) { p.Liquidity.EntryTTLMinutes = 0 },
		func(s *BasketStock, p *BasketParams) { p.Liquidity.ParticipationWindowMinutes = 0 },
		func(s *BasketStock, p *BasketParams) { p.Liquidity.ExecutionIntervalMinutes = 0 },
		func(s *BasketStock, p *BasketParams) { p.Short = true },
	} {
		s, p := clockStock("A", clockTape(15)), clockParams()
		change(&s, &p)
		r := RunBasket(&clockControl{}, []BasketStock{s}, p)
		if r.Full.InputError == "" || r.Dates != 0 || r.LiquidityExecution.RequestedOrders != 0 || r.Cash != 10000 {
			t.Fatal("invalid execution data reached an order", r.Full)
		}
	}
}

func TestBasketClockWeightedPartialPricesAndEveryFillCommission(t *testing.T) {
	fine := clockTape(15)
	for n, price := range []float64{100, 101, 100.5} {
		fine[5+n] = entryCausalCandle(fine[5+n].Begin, price, price)
		fine[5+n].Volume = []int{30, 20, 40}[n]
	}
	p := clockParams()
	p.Cost.CommissionPct = .001
	r := clockRun(t, &clockControl{Buy: map[int]bool{1: true}, Sell: map[int]bool{2: true}}, []BasketStock{clockStock("A", fine)}, p)
	if len(r.Trades) != 1 || math.Abs(r.Cash-9994.196) > 1e-8 || math.Abs(r.Trades[0].Financials.EntryNotional-904) > 1e-8 || math.Abs(r.Accounting.PaidCommission-1.804) > 1e-8 || r.Trades[0].Financials.Shares != 9 {
		t.Fatal("weighted entries or commissions were lost", r.Cash, r.Trades)
	}
}

func TestBasketClockKnownMinuteLossCancelsOtherWorkingRisk(t *testing.T) {
	a, b := clockTape(15), clockTape(15)
	for i := 6; i < 10; i++ {
		a[i] = entryCausalCandle(a[i].Begin, 90, 90)
	}
	b[5].Volume = 10
	p := clockParams()
	p.Risk.MaxDailyLoss, p.Risk.MaxDrawdown = .001, .005
	r := clockRun(t, &clockControl{Buy: map[int]bool{1: true}}, []BasketStock{clockStock("B", b), clockStock("A", a)}, p)
	if !r.RiskExecution.DrawdownHalted || !r.RiskExecution.FirstHaltAt.Equal(a[6].Begin) || !r.ExitExecution.DailyHaltedAtDataEnd {
		t.Fatal("risk waited for the next source close", r.RiskExecution)
	}
	for _, order := range r.Clock.Orders {
		if order.Ticker == "B" && (order.Filled != 1 || order.Cancelled != 8 || order.Reason != "risk_halt_cancelled_entry") {
			t.Fatal("halt continued adding to an existing entry", order)
		}
	}
}

func TestBasketClockPortfolioHaltReleasesWorkingReserveWithoutNextTickerBar(t *testing.T) {
	for _, tc := range []struct {
		name                            string
		minutes, lossMinute             int
		dailyLimit, drawdownLimit       float64
		wantDailyHalt, wantDrawdownHalt bool
	}{
		{"daily limit at final close", 10, 9, .005, 0, true, false},
		{"drawdown on another ticker", 15, 10, .02, .005, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, b := clockTape(tc.minutes), clockTape(10)
			a[tc.lossMinute] = entryCausalCandle(a[tc.lossMinute].Begin, 100, 90)
			for i := 5; i < len(b); i++ {
				b[i].Volume = 0
			}
			b[5].Volume = 10
			p := clockParams()
			p.Risk.MaxDailyLoss, p.Risk.MaxDrawdown = tc.dailyLimit, tc.drawdownLimit
			p.Liquidity.EntryTTLMinutes = 15
			p.Cost.CommissionPct = .001
			r := RunBasket(&clockControl{Buy: map[int]bool{1: true}}, []BasketStock{clockStock("A", a), clockStock("B", b)}, p)
			if r.Full.InputError != "" || r.Clock == nil || len(r.Clock.Orders) != 2 || len(r.Positions) != 2 ||
				r.ExitExecution.DailyHaltedAtDataEnd != tc.wantDailyHalt || r.RiskExecution.DrawdownHalted != tc.wantDrawdownHalt {
				t.Fatalf("portfolio stop fixture failed: input %q, clock %+v, risk %+v", r.Full.InputError, r.Clock, r.RiskExecution)
			}
			order := r.Clock.Orders[1]
			cancelAt := a[tc.lossMinute].Begin.Add(time.Minute)
			if order.Ticker != "B" || order.Status != "CANCELLED" || order.Reason != "risk_halt_cancelled_entry" ||
				order.Submitted != 9 || order.Filled != 1 || order.Cancelled != 8 || order.Remaining != 0 ||
				!order.ClosedAt.Equal(cancelAt) || r.Clock.ReservedCashAtDataEnd != 0 {
				t.Fatalf("halt at %s left a working commitment: %+v, reserve %.4f", cancelAt, order, r.Clock.ReservedCashAtDataEnd)
			}
			if math.Abs(r.Cash-8999) > 1e-8 || math.Abs(r.Accounting.PaidCommission-1) > 1e-8 ||
				math.Abs(r.Accounting.ReconciliationResidual) > 1e-8 {
				t.Fatalf("cancellation changed fills, cash or fees: cash %.4f, account %+v", r.Cash, r.Accounting)
			}
		})
	}
}

func TestBasketClockRechecksWorkingCapitalOnPortfolioMark(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		minutes, firstFill     int
		positionCap, orderCap  float64
		priceDrops, wantCancel bool
	}{
		{"position cap at the final close", 10, 1, .0915, 0, true, true},
		{"order cap before a price recovery", 15, 0, .2, .0915, true, true},
		{"position cap before a price recovery", 15, 1, .0915, 0, true, true},
		{"unchanged valuation keeps the remainder", 15, 1, .0915, 0, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, b := clockTape(tc.minutes), clockTape(tc.minutes)
			a[5].Volume = 1000
			if tc.priceDrops {
				a[9] = entryCausalCandle(a[9].Begin, 100, 90)
			}
			for i := 5; i < len(b); i++ {
				b[i].Volume = 0
			}
			b[5].Volume = 10 * tc.firstFill
			if tc.minutes > 10 {
				b[10].Volume = 1000
			}
			p := clockParams()
			p.Risk.MaxPosShare = tc.positionCap
			p.MaxLongOrderCapitalShare = tc.orderCap
			p.Liquidity.EntryTTLMinutes = 15
			p.Cost.CommissionPct = .001
			r := RunBasket(&clockControl{Buy: map[int]bool{1: true}}, []BasketStock{clockStock("A", a), clockStock("B", b)}, p)
			if r.Full.InputError != "" || r.Clock == nil || len(r.Clock.Orders) != 2 ||
				r.RiskExecution.DrawdownHalted || r.ExitExecution.DailyHaltedAtDataEnd {
				t.Fatalf("expected two working-entry observations without a portfolio halt: input %q, clock %+v, risk %+v", r.Full.InputError, r.Clock, r.RiskExecution)
			}
			order := r.Clock.Orders[1]
			if order.Ticker != "B" || order.Submitted != 9 {
				t.Fatalf("unexpected B order: %+v", order)
			}
			wantFilled := order.Submitted
			if tc.wantCancel {
				wantFilled = tc.firstFill
				if order.Status != "CANCELLED" || order.Reason != "remaining_entry_exceeds_current_limits" ||
					order.Cancelled != order.Submitted-wantFilled || !order.ClosedAt.Equal(a[9].Begin.Add(time.Minute)) {
					t.Fatalf("outside limit at the observed close left an executable remainder: %+v", order)
				}
			} else if order.Status != "FILLED" || order.Cancelled != 0 {
				t.Fatalf("a remainder still inside the limit did not fill: %+v", order)
			}
			wantShares := r.Clock.Orders[0].Filled + wantFilled
			if order.Filled != wantFilled || order.Remaining != 0 || r.Clock.ReservedCashAtDataEnd != 0 ||
				math.Abs(r.Cash-(p.Initial-100.1*float64(wantShares))) > 1e-8 ||
				math.Abs(r.Accounting.PaidCommission-.1*float64(wantShares)) > 1e-8 ||
				math.Abs(r.Accounting.ReconciliationResidual) > 1e-8 {
				t.Fatalf("result did not preserve the observed fills, cash and fees: %+v, cash %.4f, account %+v", order, r.Cash, r.Accounting)
			}
		})
	}
}

func TestBasketClockPhysicalPanicBypassesDiscretionaryDelay(t *testing.T) {
	fine := clockTape(20)
	fine[11] = entryCausalCandle(fine[11].Begin, 100, 95)
	for i := 12; i < 15; i++ {
		fine[i] = entryCausalCandle(fine[i].Begin, 95, 95)
	}
	p := clockParams()
	p.Liquidity.ExtraSignalDelayBars, p.PanicStopPct = 1, .02
	r := clockRun(t, &clockControl{Buy: map[int]bool{1: true}}, []BasketStock{clockStock("A", fine)}, p)
	if len(r.Trades) != 1 || r.Trades[0].EntryTime != 10 || r.Trades[0].ExitTime != 12 || r.Cash != 9955 {
		t.Fatal("risk reduction inherited the five-minute research delay", r.Trades, r.Cash)
	}
}

func TestBasketClockKeepsRemainderAlreadyReducedForSettledLoss(t *testing.T) {
	a, b := clockTape(25), clockTape(25)
	for i := range a {
		if i >= 11 {
			a[i] = entryCausalCandle(a[i].Begin, 90, 90)
		}
		a[i].Volume, b[i].Volume = 10000, 10000
	}
	b[15].Volume = 20
	p := clockParams()
	p.Initial = 1000000
	p.AdvStreak, p.AdvScale = 1, .02
	p.Liquidity.ExtraSignalDelayBars, p.PanicStopPct = 1, .02
	r := clockRun(t, &clockControl{Buy: map[int]bool{1: true}}, []BasketStock{clockStock("A", a), clockStock("B", b[5:])}, p)
	if len(r.Trades) != 1 || r.Trades[0].Ticker != "A" || r.Trades[0].Financials.NetPnL >= 0 || len(r.Clock.Orders) != 2 {
		t.Fatalf("expected a settled loss before B: %+v", r.Trades)
	}
	order := r.Clock.Orders[1]
	if order.Ticker != "B" || order.Submitted <= 2 || order.Filled != order.Submitted || order.Cancelled != 0 {
		t.Fatalf("the already reduced order lost its remainder: %+v", order)
	}
	var filled []int
	for _, e := range r.EntryEvents {
		if e.Ticker == "B" && e.Reason == "filled" {
			if e.SignalScale != 1 || e.ExecutionScale != .02 {
				t.Fatalf("expected full signal and reduced submission: %+v", e)
			}
			filled = append(filled, e.Shares)
		}
	}
	if !reflect.DeepEqual(filled, []int{2, order.Submitted - 2}) {
		t.Fatalf("expected two fills of one reduced order, got %v", filled)
	}
}

func TestBasketClockWorkingEntryUsesRemainingBudgetAfterTwoLosses(t *testing.T) {
	for _, tc := range []struct {
		name      string
		firstFill int
		cancelled int
	}{
		{name: "one share fits", firstFill: 53},
		{name: "two shares exceed the limit", firstFill: 52, cancelled: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, b, c := clockTape(15), clockTape(15), clockTape(15)
			for i := range a {
				a[i].Volume, b[i].Volume, c[i].Volume = 10000, 10000, 10000
				if i >= 6 {
					a[i] = entryCausalCandle(a[i].Begin, 90, 90)
					c[i] = entryCausalCandle(c[i].Begin, 90, 90)
				}
			}
			b[5].Volume, b[6].Volume, b[7].Volume = 10*tc.firstFill, 0, 0
			p := clockParams()
			p.Initial, p.Risk.MaxPosShare = 1_100_000, .005
			p.AdvStreak, p.AdvScale, p.PanicStopPct = 2, .02, .02
			p.Cost.CommissionPct = .001
			r := clockRun(t, &clockControl{Buy: map[int]bool{1: true}}, []BasketStock{
				clockStock("A", a), clockStock("B", b), clockStock("C", c),
			}, p)
			if len(r.Trades) != 2 || r.Trades[0].Financials.NetPnL >= 0 || r.Trades[1].Financials.NetPnL >= 0 || len(r.Clock.Orders) != 3 {
				t.Fatalf("expected two settled losses and three requests: %+v %+v", r.Trades, r.Clock.Orders)
			}
			order := r.Clock.Orders[1]
			if order.Ticker != "B" || order.Submitted != 54 || order.Filled != 54-tc.cancelled || order.Cancelled != tc.cancelled {
				t.Fatalf("working remainder was not checked against the reduced cap: %+v", order)
			}
			if tc.cancelled > 0 && order.Reason != "loss_streak_reduced_entry_budget" {
				t.Fatal("missing reduced-budget cancellation reason", order)
			}
			wantPaid := 20.52 + float64(order.Filled)*.10
			if math.Abs(r.Accounting.PaidCommission-wantPaid) > 1e-8 || math.Abs(r.Full.Capital-(p.Initial-1080-wantPaid)) > 1e-8 {
				t.Fatal("partial fills or cancellations did not reconcile with cash and commission", r.Full.Capital, r.Accounting)
			}
		})
	}
}

func TestBasketClockWorkingTrialKeepsItsDiscountAfterTwoLosses(t *testing.T) {
	prior, a, b, c := clockTape(15), clockTape(15), clockTape(15), clockTape(15)
	for i := range a {
		for _, tape := range [][]moex.Candle{a, b, c} {
			tape[i].Begin = tape[i].Begin.AddDate(0, 0, 1)
			tape[i].Volume = 10000
		}
		if i >= 6 {
			for _, tape := range [][]moex.Candle{prior, a, c} {
				tape[i] = entryCausalCandle(tape[i].Begin, 90, 90)
			}
		}
		prior[i].Volume, a[i].Volume, c[i].Volume = 10000, 10000, 10000
	}
	b[5].Volume, b[6].Volume, b[7].Volume = 120, 0, 0
	p := clockParams()
	p.Initial, p.Risk.MaxPosShare = 1_100_000, .005
	p.AdvStreak, p.AdvScale, p.PanicStopPct = 2, .02, .02
	p.AdvBlockWR, p.AdvMinTrades, p.AdvTrialScore, p.AdvTrialSize = .5, 1, .9, .25
	p.Cost.CommissionPct = .001
	r := clockRun(t, &clockControl{Buy: map[int]bool{1: true, 4: true}}, []BasketStock{
		clockStock("A", a), clockStock("B", append(prior, b...)), clockStock("C", c),
	}, p)
	if len(r.Trades) != 3 || r.Feedback.LossStreak != 2 || len(r.Clock.Orders) != 4 {
		t.Fatalf("expected prior-day B loss and two new losses: %+v %+v", r.Feedback, r.Clock.Orders)
	}
	for _, order := range r.Clock.Orders {
		if order.Ticker != "B" || !order.RequestAt.Equal(b[5].Begin) {
			continue
		}
		if order.Submitted != 13 || order.Filled != 12 || order.Cancelled != 1 || order.Reason != "loss_streak_reduced_entry_budget" {
			t.Fatalf("the combined 2%% and trial cap did not cancel the remaining share: %+v", order)
		}
		return
	}
	t.Fatal("missing second-day trial order")
}

func TestBasketClockAdaptiveCancellationDoesNotRequireAnotherInstrumentBar(t *testing.T) {
	for _, tc := range []struct {
		name      string
		firstFill int
		cancelled int
	}{
		{name: "over reduced cap", firstFill: 52, cancelled: 2},
		{name: "inside reduced cap", firstFill: 53},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, b, c := clockTape(15), clockTape(10), clockTape(15)
			for i := range a {
				if i >= 10 {
					a[i] = entryCausalCandle(a[i].Begin, 90, 90)
					c[i] = entryCausalCandle(c[i].Begin, 90, 90)
				}
				a[i].Volume, c[i].Volume = 10000, 10000
			}
			for i := 0; i < 5; i++ {
				b[i].Volume = 10000
			}
			for i := 6; i < len(b); i++ {
				b[i].Volume = 0
			}
			b[5].Volume = 10 * tc.firstFill
			p := clockParams()
			p.Initial, p.Risk.MaxPosShare = 1_100_000, .005
			p.AdvStreak, p.AdvScale, p.PanicStopPct = 2, .02, .02
			p.Cost.CommissionPct = .001
			p.Liquidity.EntryTTLMinutes = 15
			r := RunBasket(&clockControl{Buy: map[int]bool{1: true}}, []BasketStock{
				clockStock("A", a), clockStock("B", b), clockStock("C", c),
			}, p)
			if r.Full.InputError != "" || r.Clock == nil || len(r.Clock.Orders) != 3 || len(r.Trades) != 2 ||
				r.Feedback.LossStreak != 2 || r.ExitExecution.DailyHaltedAtDataEnd || r.RiskExecution.DrawdownHalted {
				t.Fatalf("fixture did not produce two completed losses and a live remainder: %+v", r)
			}
			order := r.Clock.Orders[1]
			if order.Ticker != "B" || order.Submitted != 54 || order.Filled != tc.firstFill ||
				order.Cancelled != tc.cancelled || order.Remaining != 54-tc.firstFill-tc.cancelled {
				t.Fatalf("account loss streak did not recheck the outstanding order without a new B bar: %+v", order)
			}
			if tc.cancelled != 0 {
				secondLossAt := a[11].Begin.Add(time.Minute)
				if order.Reason != "loss_streak_reduced_entry_budget" || !order.ClosedAt.Equal(secondLossAt) ||
					r.Clock.ReservedCashAtDataEnd != 0 {
					t.Fatalf("breach remained reserved past the second loss: %+v, reserve %.4f, exits %+v", order, r.Clock.ReservedCashAtDataEnd, r.ExitEvents)
				}
			} else if order.Status != "PARTIALLY_FILLED" || math.Abs(r.Clock.ReservedCashAtDataEnd-101.101) > 1e-8 {
				t.Fatalf("compliant remainder was cancelled or released: %+v, reserve %.4f", order, r.Clock.ReservedCashAtDataEnd)
			}
			wantPaid := 20.52 + float64(order.Filled)*.10
			if math.Abs(r.Accounting.PaidCommission-wantPaid) > 1e-8 || math.Abs(r.Full.Capital-(p.Initial-1080-wantPaid)) > 1e-8 {
				t.Fatal("rechecking the remainder changed fills, fees or portfolio value", r.Full.Capital, r.Accounting)
			}
		})
	}
}

func TestBasketClockReducedEntryFitsCapitalAtItsLimitPrice(t *testing.T) {
	fine := clockTape(15)
	for i := range fine {
		fine[i].Volume = 10000
	}
	stocks := []BasketStock{clockStock("A", fine)}
	p := clockParams()
	p.Risk.MaxPosShare, p.MaxLongOrderCapitalShare, p.FixedEntryScale = .05, .005, .02
	p.Initial = 1_010_000
	control := clockRun(t, &clockControl{Buy: map[int]bool{1: true}}, stocks, p)
	if orders := control.Clock.Orders; len(orders) != 1 || orders[0].Submitted != 1 || orders[0].Filled != 1 || orders[0].PriceBound != 101 {
		t.Fatalf("expected the one-share order at the exact 101 RUB budget: %+v", orders)
	}
	p.Initial = 1_000_000
	below := clockRun(t, &clockControl{Buy: map[int]bool{1: true}}, stocks, p)
	if len(below.Clock.Orders) != 0 || len(below.Positions) != 0 || len(below.EntryEvents) != 1 || below.EntryEvents[0].Reason != "liquidity_prior_capacity_or_reserved_risk" {
		t.Fatalf("101 RUB order exceeded the 100 RUB budget: %+v %+v", below.Clock.Orders, below.EntryEvents)
	}
}

func TestBasketClockReducedRemainderBudgetExcludesFilledShares(t *testing.T) {
	for _, nextOpen := range []float64{100, 99} {
		fine := clockTape(15)
		for i := range fine {
			fine[i].Volume = 10000
		}
		fine[5].Volume = 10
		fine[6] = entryCausalCandle(fine[6].Begin, nextOpen, nextOpen)
		fine[6].Volume = 10000
		p := clockParams()
		p.Initial, p.Risk.MaxPosShare, p.FixedEntryScale = 2_020_000, .005, .02
		r := clockRun(t, &clockControl{Buy: map[int]bool{1: true}}, []BasketStock{clockStock("A", fine)}, p)
		if len(r.Clock.Orders) != 1 || r.Clock.Orders[0].Submitted != 2 {
			t.Fatalf("expected two shares under the initial 202 RUB cap: %+v", r.Clock.Orders)
		}
		order := r.Clock.Orders[0]
		if order.Filled != 2 || order.Cancelled != 0 {
			t.Fatalf("affordable remainder did not fill: %+v", order)
		}
	}
}

func TestBasketClockPriceRefusalRetainsOnlySealedTTLQuantity(t *testing.T) {
	fine := clockTape(15)
	fine[5].High = 102
	r := clockRun(t, &clockControl{Buy: map[int]bool{1: true}}, []BasketStock{clockStock("A", fine)}, clockParams())
	first := r.LiquidityExecution.Attempts[0]
	if first.Reason != "entry_price_bound_not_met" || first.Filled != 0 || first.Cancelled != 0 || first.Remaining != 9 || r.Clock.Orders[0].Submitted != 9 || r.Clock.Orders[0].Filled != 9 || len(r.EntryEvents) != 2 || r.EntryEvents[1].ExecutionBar != 6 {
		t.Fatal("one failed minute fabricated an IOC or enlarged the order", first, r.Clock.Orders)
	}
}

func TestBasketClockAmbiguousMinuteStopWins(t *testing.T) {
	fine := clockTape(15)
	fine[6].High, fine[6].Low, fine[6].Close = 210, 40, 200
	p := clockParams()
	p.IntraBarStopTake = true
	r := clockRun(t, &clockControl{Buy: map[int]bool{1: true}}, []BasketStock{clockStock("A", fine)}, p)
	if len(r.Trades) != 1 || r.Trades[0].ExitTime != 6 || r.Cash != 9460 {
		t.Fatal("ambiguous physical candle chose the target", r.Trades, r.Cash)
	}
}

func TestBasketClockEqualIntervalsKeepLegacyMoneyAndPositions(t *testing.T) {
	cs := liquidityRegressionTape()
	cs[1].Volume = 30
	cs[2] = entryCausalCandle(cs[2].Begin, 110, 110)
	cs[2].Volume = 20
	cs[3] = entryCausalCandle(cs[3].Begin, 90, 90)
	cs[3].Volume = 10
	p := liquidityRegressionParams(t, 0)
	p.Cost.CommissionPct = .001
	s := BasketStock{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}
	old := RunBasket(exitCausalControl{}, []BasketStock{s}, p)
	p.Liquidity.ParticipationWindowMinutes, p.Liquidity.ExecutionIntervalMinutes, p.Liquidity.EntryTTLMinutes = 1, 1, 1
	s.ExecutionCandles = append([]moex.Candle(nil), cs...)
	current := clockRun(t, exitCausalControl{}, []BasketStock{s}, p)
	if current.Cash != old.Cash || math.Abs(current.Cash-10009.39) > 1e-8 || !reflect.DeepEqual(current.Trades, old.Trades) || !reflect.DeepEqual(current.Accounting, old.Accounting) || !reflect.DeepEqual(current.Positions, old.Positions) {
		t.Fatal("equal clocks changed portfolio semantics", current.Cash, old.Cash)
	}
}

func TestBasketClockDeclaredTicksAndCostsNotDoubleCharged(t *testing.T) {
	s := clockStock("A", clockTape(15))
	s.Metadata = []*marketmeta.Snapshot{metadataDeclaredFixture(t, func(d *marketmeta.Declaration) {
		d.KnownAt, d.EffectiveFrom, d.EffectiveUntil = participationAt().Add(-time.Hour), participationAt(), participationAt().Add(time.Hour)
		d.Tick = "0.05"
	})}
	p := clockParams()
	p.RequireMetadataCoverage = true
	p.Cost = execution.CostModel{CommissionPct: .001, SpreadPct: .0006, SlippagePct: .0007}
	r := clockRun(t, &clockControl{Buy: map[int]bool{1: true}, Sell: map[int]bool{2: true}}, []BasketStock{s}, p)
	if len(r.Trades) != 1 || math.Abs(r.Cash-9995.5) > 1e-8 || r.EntryEvents[0].Price != 100.15 || math.Abs(r.Accounting.PaidCommission-1.8) > 1e-8 || math.Abs(r.Accounting.ClosedGrossPnL+2.7) > 1e-8 {
		t.Fatal("round-trip spread, slip, tick or fees charged twice", r.Cash, r.Accounting)
	}
}

func TestBasketClockZeroCurrentVolumeCannotSpendEarlierAllowance(t *testing.T) {
	fine := clockTape(15)
	fine[6].Low, fine[6].Volume = 40, 0
	fine[7] = entryCausalCandle(fine[7].Begin, 90, 90)
	p := clockParams()
	p.IntraBarStopTake = true
	r := clockRun(t, &clockControl{Buy: map[int]bool{1: true}}, []BasketStock{clockStock("A", fine)}, p)
	if len(r.Trades) != 1 || r.Trades[0].ExitTime != 7 || r.Cash != 9910 {
		t.Fatal("banked volume created a zero-volume fill", r.Cash, r.Trades)
	}
	for _, attempt := range r.LiquidityExecution.Attempts {
		if attempt.ObservedVolume == 0 && attempt.Filled != 0 {
			t.Fatal("zero physical capacity filled", attempt)
		}
	}
}

func TestBasketClockCacheProfileBindBothTapesAndLegacyJSON(t *testing.T) {
	_, original, p := contractFixture(t)
	ind := strategy.NewSet(strategy.SetConfig{})
	old, err := json.Marshal(p.Liquidity)
	if err != nil || strings.Contains(string(old), "ExecutionIntervalMinutes") || strings.Contains(string(old), "EntryTTLMinutes") {
		t.Fatal("legacy JSON changed", err)
	}
	s := clockStock(original[0].Ticker, clockTape(15))
	s.Metadata, s.Lot = original[0].Metadata, original[0].Lot
	p.Liquidity.ParticipationWindowMinutes, p.Liquidity.ExecutionIntervalMinutes, p.Liquidity.EntryTTLMinutes = 5, 1, 5
	p.Signals = PrecomputeSignals(ind, []BasketStock{s}, p)
	if p.Signals == nil || p.Signals.InputError != "" || len(p.Signals.ByTk[s.Ticker]) != 3 {
		t.Fatal("cache not aligned to source candles", p.Signals)
	}
	profile, err := RegisterBasketResearch(ind, []BasketStock{s}, p)
	if err != nil || profile.Info().Model != basketClockModel {
		t.Fatal("new profile not registered", err)
	}
	p.ResearchProfile = profile
	r := clockRun(t, ind, []BasketStock{s}, p)
	if r.Full.Research == nil || !r.Full.Research.BindingsConsistent {
		t.Fatal("profile not attached")
	}
	var doc basketResearchDocument
	json.Unmarshal(profile.Artifact(), &doc)
	doc.Model = basketParticipationModel
	raw, _ := json.Marshal(doc)
	if _, err := ParseBasketResearchProfile(raw); err == nil {
		t.Fatal("two clocks disguised as the old model")
	}
	s.ExecutionCandles[6].Volume++
	s.Candles[1].Volume++ // still valid aggregation, but a different bound tape
	if r := RunBasket(ind, []BasketStock{s}, p); r.Full.InputError == "" {
		t.Fatal("changed fine tape reused an old profile/cache")
	}
}

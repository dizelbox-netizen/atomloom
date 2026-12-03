package backtest

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/moex"
	"tradertip/internal/proactive"
)

func TestBasketAccountingFullLossAndCommissionReconcileByHand(t *testing.T) {
	r := accountingPartial(entryCausalParams(), 110, 80)
	a := r.Accounting
	if len(r.Trades) != 1 || r.Trades[0].Financials == nil {
		t.Fatalf("missing settled financials: %+v", r)
	}
	f := r.Trades[0].Financials
	// Ten at 100; five at 110 and five at 80. Gross -50, fees 1.95.
	if f.Shares != 10 || f.EntryNotional != 1000 || math.Abs(f.GrossPnL+50) > 1e-9 || math.Abs(f.Commission-1.95) > 1e-9 || math.Abs(f.NetPnL+51.95) > 1e-9 || math.Abs(a.PaidCommission-1.95) > 1e-9 || a.Turnover != 1950 || math.Abs(a.ReconciliationResidual) > 1e-8 || a.Completed != 1 || a.Losses != 1 || a.Wins != 0 || a.ProfitFactorState != "finite" || a.ProfitFactor == nil || *a.ProfitFactor != 0 || a.MeanNetPnL == nil || math.Abs(*a.MeanNetPnL+51.95) > 1e-9 {
		t.Fatalf("whole losing position differs from hand ledger: %+v financials=%+v", a, f)
	}
	if r.Feedback.LossStreak != 1 || len(r.Feedback.Tickers) != 1 || r.Feedback.Tickers[0].Completed != 1 || r.Feedback.Tickers[0].NonLosses != 0 || math.Abs(r.Feedback.Tickers[0].NetPnL+51.95) > 1e-9 {
		t.Fatalf("feedback did not use complete outcome: %+v", r.Feedback)
	}
}

func TestBasketAccountingWinningLifecycleAndUnboundedRatioAreExplicit(t *testing.T) {
	r := accountingPartial(entryCausalParams(), 130, 90)
	a := r.Accounting
	// Five gain 30, five lose 10. Gross +100; commissions 2.10.
	if math.Abs(a.ClosedNetPnL-97.9) > 1e-9 || math.Abs(a.ClosedGrossPnL-100) > 1e-9 || math.Abs(a.PaidCommission-2.1) > 1e-9 || a.Completed != 1 || a.Wins != 1 || a.Losses != 0 || a.ProfitFactor != nil || a.ProfitFactorState != "no_losses" || !math.IsInf(r.Full.ProfitFactor, 1) || r.Feedback.LossStreak != 0 || r.Feedback.Tickers[0].LastLossBar != -1 {
		t.Fatalf("winning position misclassified by its losing remainder: %+v feedback=%+v", a, r.Feedback)
	}
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var data map[string]any
	if err = json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	full := data["Full"].(map[string]any)
	if full["ProfitFactor"] != nil || full["MetricStatus"].(map[string]any)["ProfitFactor"] != "no_losses" {
		t.Fatalf("unbounded ratio hidden in JSON: %s", raw)
	}
}

func TestBasketAccountingPartialOpenPositionIsNotCompletedEvidence(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	cs := []moex.Candle{entryCausalCandle(at, 100, 100), entryCausalCandle(at.Add(time.Minute), 100, 140), entryCausalCandle(at.Add(2*time.Minute), 110, 105)}
	p := entryCausalParams()
	p.MinStopPct = .05
	p.TakeProfit = true
	p.ScaleOut = true
	p.ScaleFirst = .5
	p.ManageWinners = true
	p.Cost = execution.CostModel{CommissionPct: .001}
	r := RunBasket(entryOnceCausal{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}, p)
	a := r.Accounting
	// Cash=8999+549.45=9548.45; remaining mark=5*105=525.
	// Partial net=48.95; remaining gross=25 minus .50 allocated entry fee.
	if math.Abs(r.Cash-9548.45) > 1e-9 || math.Abs(r.Full.Capital-10073.45) > 1e-9 || a.Completed != 0 || a.ClosedNetPnL != 0 || math.Abs(a.OpenMarkedNetPnL-73.45) > 1e-9 || math.Abs(a.OpenRealizedNetPnL-48.95) > 1e-9 || math.Abs(a.OpenCommission-1.55) > 1e-9 || math.Abs(a.ReconciliationResidual) > 1e-8 || a.MeanNetPnL != nil || a.ProfitFactor != nil || a.ProfitFactorState != "no_closed_trades" || len(r.Feedback.Tickers) != 0 || r.Feedback.LossStreak != 0 {
		t.Fatalf("unfinished position leaked into completed evidence: %+v result=%+v", a, r)
	}
}

func TestBasketAccountingFiniteProfitFactorUsesMoneyAcrossLifecycles(t *testing.T) {
	stocks := accountingCycleStocks(false)
	stocks[0].Candles[4] = entryCausalCandle(stocks[0].Candles[4].Begin, 100, 110)
	stocks[0].Candles[5] = entryCausalCandle(stocks[0].Candles[5].Begin, 120, 120)
	p := exitCausalParams()
	p.Risk.MaxPosShare = .2
	r := RunBasket(accountingCycles{}, stocks, p)
	a := r.Accounting
	// First 20 shares lose 10 each. Next 19 gain 20 each: net 180, PF 1.9.
	if a.Completed != 2 || a.Wins != 1 || a.Losses != 1 || a.NetGains != 380 || a.NetLosses != 200 || math.Abs(r.Full.ProfitFactor-1.9) > 1e-12 || a.ProfitFactor == nil || math.Abs(*a.ProfitFactor-1.9) > 1e-12 || a.MeanNetPnL == nil || *a.MeanNetPnL != 90 || r.Full.Capital != 10180 || math.Abs(a.ReconciliationResidual) > 1e-8 {
		t.Fatalf("money-weighted closed PF: %+v", r)
	}
}

func TestBasketAccountingBreakevenHasNoInventedRatio(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	cs := []moex.Candle{entryCausalCandle(at, 100, 100), entryCausalCandle(at.Add(time.Minute), 100, 100), entryCausalCandle(at.Add(2*time.Minute), 100, 100)}
	r := RunBasket(exitCausalControl{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}, exitCausalParams())
	a := r.Accounting
	if a.Completed != 1 || a.Breakeven != 1 || a.Wins != 0 || a.Losses != 0 || a.ProfitFactor != nil || a.ProfitFactorState != "no_nonzero_outcomes" || a.MeanNetPnL == nil || *a.MeanNetPnL != 0 || r.Feedback.Tickers[0].NonLosses != 1 {
		t.Fatalf("breakeven semantics: %+v", r)
	}
	raw, err := json.Marshal(r.Full)
	if err != nil {
		t.Fatal(err)
	}
	var j map[string]any
	json.Unmarshal(raw, &j)
	if j["ProfitFactor"] != nil {
		t.Fatalf("0/0 reported as an economic ratio: %s", raw)
	}
}

func TestBasketAccountingExecutionRechecksNewlySettledStreak(t *testing.T) {
	stocks := accountingCycleStocks(false)
	stocks[0].Candles = stocks[0].Candles[:3]
	at := stocks[0].Candles[0].Begin
	stocks = append(stocks, BasketStock{Ticker: "D", Lot: 1, IntervalMinutes: 1, Candles: []moex.Candle{entryCausalCandle(at.Add(time.Minute), 100, 100), entryCausalCandle(at.Add(2*time.Minute), 100, 100)}})
	p := exitCausalParams()
	p.EntryJournal = true
	p.Risk.MaxPosShare = .2
	p.AdvStreak = 1
	p.AdvScale = .5
	r := RunBasket(accountingCycles{}, stocks, p)
	found := false
	for _, e := range r.EntryEvents {
		if e.Ticker == "D" && e.Reason == "filled" {
			found = true
			// The first position's observed close has already marked equity to
			// 9800, so the queued request is 19 before its loss is settled.
			if e.RequestedShares != 19 || e.Shares != 9 {
				t.Fatalf("queued entry bypassed newly settled loss: %+v", e)
			}
		}
	}
	if !found {
		t.Fatalf("missing positive control fill: %+v", r.EntryEvents)
	}
}

func TestBasketAccountingFixedEntryScaleKeepsWholeAccountBasis(t *testing.T) {
	p := exitCausalParams()
	p.Initial, p.Risk.MaxPosShare, p.EntryJournal = 250000, .2, true
	stocks := accountingCycleStocks(false)
	stocks[0].Lot = 5
	baseline := RunBasket(accountingCycles{}, stocks, p)
	p.FixedEntryScale = .02
	control := RunBasket(accountingCycles{}, stocks, p)
	if baseline.Full.InputError != "" || control.Full.InputError != "" || len(baseline.Trades) != 2 || len(control.Trades) != 2 {
		t.Fatalf("control changed trade opportunities: %v %v", baseline.Full.InputError, control.Full.InputError)
	}
	if baseline.Trades[0].Financials.Shares != 500 || control.Trades[0].Financials.Shares != 10 || control.Trades[1].Financials.Shares != 5 {
		t.Fatalf("unexpected scale or lot rounding: %+v", control.EntryEvents)
	}
	if math.Abs(control.Full.Capital-p.Initial-control.Accounting.ClosedNetPnL) > 1e-8 || math.Abs(control.Accounting.ReconciliationResidual) > 1e-8 {
		t.Fatalf("unallocated cash is missing from the control: %+v", control.Accounting)
	}
	p.AdvStreak = 1
	bad := RunBasket(accountingCycles{}, stocks, p)
	if bad.InputAudit.FailureCodes["invalid_fixed_entry_scale"] != 1 || len(bad.Trades) != 0 {
		t.Fatalf("competing sizing policies reached execution: %+v", bad.InputAudit)
	}
}

func TestBasketAccountingRestoresNormalSizeAfterReducedNetWin(t *testing.T) {
	start := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	var candles []moex.Candle
	for i, close := range []float64{100, 90, 90, 100, 90, 90, 100, 105, 105, 100, 104, 104} {
		open := close
		if i%3 == 1 {
			open = 100
		}
		candles = append(candles, entryCausalCandle(start.Add(time.Duration(i)*time.Minute), open, close))
	}
	stocks := []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: candles}}
	p := exitCausalParams()
	p.Initial, p.Risk.MaxPosShare, p.EntryJournal = 250000, .2, true
	p.Cost.CommissionPct = .001
	for _, tc := range []struct {
		name   string
		streak int
		fixed  float64
		scales [4]float64
	}{
		{name: "loss-streak sizing", streak: 2, scales: [4]float64{1, 1, .02, 1}},
		{name: "fixed small size", fixed: .02, scales: [4]float64{.02, .02, .02, .02}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p.AdvStreak, p.AdvScale, p.FixedEntryScale = tc.streak, .02, tc.fixed
			r := RunBasket(accountingCycles{}, stocks, p)
			if r.Full.InputError != "" || len(r.Trades) != 4 || len(r.EntryEvents) != 4 {
				t.Fatalf("expected four closed positions: %+v %+v", r.Accounting, r.EntryEvents)
			}
			balance := p.Initial
			for i, exit := range []float64{90, 90, 105, 104} {
				fill := r.EntryEvents[i]
				qty := int(float64(int(balance*p.Risk.MaxPosShare/100)) * tc.scales[i])
				net := float64(qty) * (exit - 100 - (100+exit)*p.Cost.CommissionPct)
				if fill.Reason != "filled" || fill.ExecutionScale != tc.scales[i] || fill.Shares != qty || r.Trades[i].Financials == nil ||
					math.Abs(r.Trades[i].Financials.NetPnL-net) > 1e-8 {
					t.Fatalf("position %d differs from hand ledger: %+v %+v", i, fill, r.Trades[i])
				}
				balance += net
			}
			if math.Abs(r.Cash-balance) > 1e-8 || math.Abs(r.Full.Capital-balance) > 1e-8 {
				t.Fatalf("total capital differs from hand ledger: cash=%f equity=%f want=%f", r.Cash, r.Full.Capital, balance)
			}
			t.Logf("initial=%.2f final=%.2f net=%.2f commissions=%.2f", p.Initial, r.Cash, r.Cash-p.Initial, r.Accounting.PaidCommission)
		})
	}
}

func TestBasketAccountingTrialNeedsExplicitBoundAndIsNotScaledTwice(t *testing.T) {
	for _, size := range []float64{0, .25, 1} {
		p := exitCausalParams()
		p.EntryJournal = true
		p.Risk.MaxPosShare = .2
		p.AdvBlockWR = .6
		p.AdvMinTrades = 1
		p.AdvTrialScore = .9
		p.AdvTrialSize = size
		r := RunBasket(accountingCycles{}, accountingCycleStocks(false), p)
		if size == .25 {
			var shares []int
			for _, e := range r.EntryEvents {
				if e.Reason == "filled" {
					shares = append(shares, e.Shares)
				}
			}
			if len(shares) != 2 || shares[1] != 4 {
				t.Fatalf("bounded trial scaled incorrectly: %+v", r.EntryEvents)
			}
		} else if r.EntryExecution.Filled != 1 || r.EntryExecution.Rejected["adaptive_trial_size_missing"] != 1 {
			t.Fatalf("unbounded trial was executed size=%v: %+v", size, r.EntryExecution)
		}
	}
}

func TestBasketAccountingStreakResetsDailyAndKeepsTickerHistory(t *testing.T) {
	stocks := accountingCycleStocks(false)
	at := stocks[0].Candles[0].Begin
	for i := 3; i < len(stocks[0].Candles); i++ {
		stocks[0].Candles[i].Begin = at.Add(24*time.Hour + time.Duration(i-3)*time.Minute)
	}
	p := exitCausalParams()
	p.EntryJournal = true
	p.Risk.MaxPosShare = .2
	p.AdvStreak = 1
	p.AdvScale = .5
	r := RunBasket(accountingCycles{}, stocks, p)
	var fills []BasketEntryEvent
	for _, e := range r.EntryEvents {
		if e.Reason == "filled" {
			fills = append(fills, e)
		}
	}
	if len(fills) != 2 || fills[1].Shares != 19 || len(r.Feedback.Tickers) != 1 || r.Feedback.Tickers[0].Completed != 2 || r.Feedback.Tickers[0].NonLosses != 1 || r.Feedback.Tickers[0].NetPnL != -200 {
		t.Fatalf("session reset erased ticker history or retained old streak: %+v events=%+v", r.Feedback, fills)
	}
}

func TestBasketAccountingMidnightStreakUsesObservedExitTime(t *testing.T) {
	midnight := time.Date(2026, 1, 13, 0, 0, 0, 0, msk)
	for _, tc := range []struct {
		name        string
		stopBegin   time.Time
		signalBegin time.Time
		wantScale   float64
		wantStreak  int
	}{
		{"exit confirmed before midnight", midnight.Add(-2 * time.Minute), midnight.Add(-time.Minute), 1, 0},
		{"exit confirmed at midnight", midnight.Add(-time.Minute), midnight, .02, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entryAt := tc.signalBegin.Add(time.Minute)
			lossTape := []moex.Candle{
				entryCausalCandle(tc.stopBegin.Add(-2*time.Minute), 100, 100),
				entryCausalCandle(tc.stopBegin.Add(-time.Minute), 100, 100),
				entryCausalCandle(tc.stopBegin, 100, 89),
			}
			stocks := []BasketStock{
				{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: lossTape},
				{Ticker: "B", Lot: 1, IntervalMinutes: 1, Candles: lossTape},
				{Ticker: "C", Lot: 1, IntervalMinutes: 1, Candles: []moex.Candle{
					entryCausalCandle(tc.signalBegin, 100, 100),
					entryCausalCandle(entryAt, 100, 100),
				}},
			}
			p := entryCausalParams()
			p.Initial, p.MinStopPct, p.IntraBarStopTake, p.EntryJournal = 1_000_000, .1, true, true
			p.AdvStreak, p.AdvScale, p.Risk.MaxPosShare = 2, .02, .05
			p.Cost.CommissionPct = .001
			r := RunBasket(entryOnceCausal{}, stocks, p)
			if r.Full.InputError != "" || r.Accounting.Completed != 2 || r.Accounting.Losses != 2 || len(r.EntryEvents) != 3 {
				t.Fatalf("expected two settled losses: %+v %+v", r.Accounting, r.ExitEvents)
			}
			fills := exitFilled(r)
			for _, fill := range fills {
				if fill.Phase != "intrabar" || !fill.ExecutionBarBegin.Equal(tc.stopBegin) {
					t.Fatalf("unexpected stop timing: %+v", fill)
				}
			}
			entry := r.EntryEvents[len(r.EntryEvents)-1]
			basis := p.Initial + r.Accounting.ClosedNetPnL
			shares := int(float64(int(basis*p.Risk.MaxPosShare/100)) * tc.wantScale)
			if entry.Ticker != "C" || entry.Reason != "filled" || !entry.ExecutionBarBegin.Equal(entryAt) ||
				entry.ExecutionScale != tc.wantScale || entry.Shares != shares || r.Feedback.LossStreak != tc.wantStreak {
				t.Fatalf("midnight entry should have %d shares at scale %v, got %+v and feedback %+v", shares, tc.wantScale, entry, r.Feedback)
			}

			p.MaxDailyLosingCloses = 2
			withLimit := RunBasket(entryOnceCausal{}, stocks, p)
			if tc.wantStreak == 2 {
				if withLimit.EntryExecution.Filled != 2 || withLimit.EntryExecution.Rejected["daily_losing_closes_limit"] != 1 {
					t.Fatalf("midnight losses must count toward the new day's limit: %+v", withLimit.EntryExecution)
				}
			} else if withLimit.EntryExecution.Filled != 3 {
				t.Fatalf("prior day's losses must not use the new day's limit: %+v", withLimit.EntryExecution)
			}
			t.Logf("shares=%d scale=%.2f streak=%d with-limit=%+v", shares, tc.wantScale, r.Feedback.LossStreak, withLimit.EntryExecution)
		})
	}
}

func TestBasketAccountingPrioritiesIgnoreCurrentAndFutureAggregates(t *testing.T) {
	past := proactive.DayAgg{High: 101, Low: 99, Close: 100, VWAP: 100, MedianVol: 100}
	data := map[string]map[string]proactive.DayAgg{"A": {"2026-01-09": past, "2026-01-12": past, "2026-01-13": past}}
	a := prioritiesBefore("2026-01-12", data)["A"]
	if a <= 0 {
		t.Fatal("invalid positive past-data control")
	}
	data["A"]["2026-01-12"] = proactive.DayAgg{High: 1000, Low: 1, Close: 900, VWAP: 900, MedianVol: 1e12}
	data["A"]["2026-01-13"] = data["A"]["2026-01-12"]
	if b := prioritiesBefore("2026-01-12", data)["A"]; b != a {
		t.Fatalf("future changed current ranking: %v -> %v", a, b)
	}
}

func TestBasketAccountingJSONKeepsFiniteValuesAndRejectsBadCapital(t *testing.T) {
	r := Report{Label: "control", Capital: 10000, Trades: 2, Wins: 1, ProfitFactor: 1.9, ProfitFactorState: "finite", Calmar: 2, Sharpe: 1}
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var j map[string]any
	if err = json.Unmarshal(raw, &j); err != nil {
		t.Fatal(err)
	}
	if j["Capital"] != float64(10000) || j["ProfitFactor"] != 1.9 || j["Sharpe"] != float64(1) || j["Calmar"] != float64(2) {
		t.Fatalf("finite interface changed: %s", raw)
	}
	r.Capital = math.NaN()
	if _, err = json.Marshal(r); err == nil {
		t.Fatal("invalid financial amount was hidden instead of rejected")
	}
}

func TestBasketAccountingMissingAIIsNeutralForProactiveSizing(t *testing.T) {
	cfg := accountingProactiveCfg("unused-research-registry")
	p := entryCausalParams()
	p.Initial = 10200
	p.Proactive = &cfg
	p.MinStopPct = .05
	neutral := accountingProactiveStock("A")
	missing := neutral
	missing.AI = nil
	a := RunBasket(accountingProactiveEntry{}, []BasketStock{neutral}, p)
	b := RunBasket(accountingProactiveEntry{}, []BasketStock{missing}, p)
	if a.EntryExecution.Filled != 1 || b.EntryExecution.Filled != 1 || a.Cash != b.Cash || a.Full.Capital != b.Full.Capital || len(a.Positions) != len(b.Positions) {
		t.Fatalf("missing AI became an opposing prediction: neutral=%+v missing=%+v", a.EntryExecution, b.EntryExecution)
	}
}

func TestBasketAccountingRejectsInvalidAIAndPreservesActualDirections(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	cs := []moex.Candle{entryCausalCandle(at, 100, 100), entryCausalCandle(at.Add(time.Minute), 100, 100), entryCausalCandle(at.Add(2*time.Minute), 100, 100)}
	for _, value := range []float64{math.NaN(), math.Inf(1), -1.1, 1.1, 0, -1, 1} {
		p := exitCausalParams()
		p.Short = true
		p.AIScoreMin = .6
		r := RunBasket(accountingNoSignal{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs, AI: []float64{value, value, value}}}, p)
		if value == 1 || value == -1 {
			if r.EntryExecution.Filled != 1 || len(r.Positions) != 1 || float64(r.Positions[0].Shares)*value <= 0 {
				t.Fatalf("valid AI direction lost value=%v: %+v", value, r.EntryExecution)
			}
		} else if r.EntryExecution.Filled != 0 {
			t.Fatalf("invalid/neutral AI became a directed order value=%v: %+v", value, r.EntryExecution)
		}
	}
}

func TestBasketAccountingCooldownCountsActualOwnFillBoundaries(t *testing.T) {
	for _, c := range []struct{ entry, loss, filled int }{{3, 0, 2}, {4, 0, 1}, {0, 2, 2}, {0, 3, 1}} {
		p := exitCausalParams()
		p.Cooldown = c.entry
		p.LossCooldown = c.loss
		r := RunBasket(accountingCycles{}, accountingCycleStocks(false), p)
		if r.EntryExecution.Filled != c.filled {
			t.Fatalf("cooldown entry=%d loss=%d: fills=%d want %d", c.entry, c.loss, r.EntryExecution.Filled, c.filled)
		}
	}
}

func TestBasketAccountingLegacyTradeIsUnknownRatherThanBreakeven(t *testing.T) {
	a := basketAccounting(10000, 10100, 0, 0, []Trade{{Margin: 1000, ReturnPct: 10}}, nil)
	if a.Completed != 0 || a.Unattributed != 1 || a.Breakeven != 0 || a.ProfitFactor != nil || a.MeanNetPnL != nil || a.ProfitFactorState != "incomplete_trade_financials" || a.ReconciliationResidual != 100 {
		t.Fatalf("legacy return fabricated monetary evidence: %+v", a)
	}
}

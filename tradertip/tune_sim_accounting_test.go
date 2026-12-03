package main

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/execution"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

type simAccountingSignal struct{ BuyAt, SellAt int }

func (s simAccountingSignal) Signal(p []float64) (strategy.Signal, string) {
	if p[0] == 100 && len(p) == s.BuyAt {
		return strategy.Buy, "synthetic accounting control"
	}
	if p[0] == 100 && s.SellAt > 0 && len(p) == s.SellAt {
		return strategy.Sell, "synthetic accounting control"
	}
	return strategy.Hold, ""
}
func (s simAccountingSignal) ResearchDefinition() ([]byte, error) {
	return json.Marshal(struct {
		Schema string
		Signal simAccountingSignal
	}{"sac1-synthetic-control-v1", s})
}

type simAccountingCycles struct{ StopAfter int }

func (s simAccountingCycles) Signal(prices []float64) (strategy.Signal, string) {
	if len(prices) <= 20 || (s.StopAfter > 0 && len(prices) > 20+s.StopAfter) {
		return strategy.Hold, ""
	}
	switch (len(prices) - 20) % 3 {
	case 1:
		return strategy.Buy, "synthetic cycle entry"
	case 2:
		return strategy.Sell, "synthetic cycle exit"
	}
	return strategy.Hold, ""
}

func simAccountingCandle(at time.Time, open, close float64) moex.Candle {
	return moex.Candle{Begin: at, Open: open, Close: close, High: math.Max(open, close), Low: math.Min(open, close), Volume: 200000}
}

func simAccountingKernel(t *testing.T, partial, open bool, warmup int, foreign bool) (*backtest.BasketResult, []backtest.BasketStock, backtest.BasketParams) {
	t.Helper()
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, time.FixedZone("MSK", 10800))
	var cs []moex.Candle
	for i := 0; i < warmup; i++ {
		cs = append(cs, simAccountingCandle(at.Add(time.Duration(i)*time.Minute), 100, 100))
	}
	for i, pair := range [][2]float64{{100, 100}, {100, 110}, {110, 110}} {
		cs = append(cs, simAccountingCandle(at.Add(time.Duration(warmup+i)*time.Minute), pair[0], pair[1]))
	}
	p := backtest.BasketParams{Initial: 10000, MinStopPct: .1, EntryJournal: true, MaxPositions: 3,
		Risk: risk.Config{PerTradeRisk: .01, MaxPosShare: .1}, Cost: execution.CostModel{CommissionPct: .001}}
	sig := simAccountingSignal{BuyAt: warmup + 1, SellAt: warmup + 2}
	if partial {
		cs[warmup+1] = simAccountingCandle(cs[warmup+1].Begin, 100, 140)
		cs[warmup+2] = simAccountingCandle(cs[warmup+2].Begin, 110, 105)
		if !open {
			cs = append(cs, simAccountingCandle(at.Add(time.Duration(warmup+3)*time.Minute), 80, 80))
		}
		p.MinStopPct, p.TakeProfit, p.ScaleOut, p.ScaleFirst, p.ManageWinners = .05, true, true, .5, true
		sig.SellAt = 0
	}
	stocks := []backtest.BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs, WarmupBars: warmup}}
	if foreign {
		var bs []moex.Candle
		for _, c := range cs {
			bs = append(bs, simAccountingCandle(c.Begin, 300, 300))
		}
		stocks = append(stocks, backtest.BasketStock{Ticker: "B", Lot: 1, IntervalMinutes: 1, Candles: bs, WarmupBars: warmup})
	}
	r := backtest.RunBasket(sig, stocks, p)
	if r == nil || r.Full.InputError != "" {
		t.Fatalf("kernel control rejected: %+v", r)
	}
	return r, stocks, p
}

func simAccountingBuild(t *testing.T, r *backtest.BasketResult, stocks []backtest.BasketStock, initial float64) ([]trades.Trade, simHistory, map[string]any) {
	t.Helper()
	all, h, err := buildTuneSimulationHistory(r, stocks, initial, time.Date(2026, 1, 13, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(h)
	if err != nil {
		t.Fatalf("history cannot be serialized: %v", err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	observed, err := json.Marshal(struct {
		Trades  []trades.Trade
		History simHistory
	}{all, h})
	if err != nil {
		t.Fatal(err)
	}
	t.Log("SAC1_OBSERVED=" + string(observed))
	return all, h, fields
}

func simAccountingNear(t *testing.T, label string, got, want float64) {
	t.Helper()
	if math.IsNaN(got) || math.IsInf(got, 0) || math.Abs(got-want) > 1e-8 {
		t.Errorf("%s got %.12f want %.12f", label, got, want)
	}
}

func TestTuneSimulationSettledAccounting(t *testing.T) {
	t.Run("registered_cash_long", func(t *testing.T) {
		raw, stocks, p := basketRequestFixture(t)
		testBasketResearchSession(t, raw)
		at := stocks[0].Candles[0].Begin
		stocks[0].Candles = nil
		stocks[0].WarmupBars = 20
		for i := 0; i < 23; i++ {
			o, c := 100., 100.
			if i == 22 {
				o, c = 110, 110
			}
			stocks[0].Candles = append(stocks[0].Candles, simAccountingCandle(at.Add(time.Duration(i)*time.Minute), o, c))
		}
		p.Cost = execution.CostModel{CommissionPct: .001}
		// Reserve includes the declared price bound and fee. A 1010 RUB
		// synthetic cap fits the intended ten shares; production limits do
		// not change. The entry window is flat, so its worst price is 100.
		p.Risk.MaxPosShare = .101
		p.Risk.PerTradeRisk = .0103 // 103 RUB also covers 10 * (100.2 - 90)
		r := runBasketExperiment(simAccountingSignal{21, 22}, stocks, p)
		if r == nil || r.Full.InputError != "" || r.Attempt == nil || !r.Attempt.Recorded || r.Attempt.State != "TESTED" || len(r.Trades) != 1 {
			t.Fatalf("registered control not settled: %+v", r)
		}
		simAccountingNear(t, "existing percentage arithmetic", r.Trades[0].ReturnPct*r.Trades[0].Margin/100, 97.9)
		all, h, _ := simAccountingBuild(t, r, stocks, p.Initial)
		if len(all) != 1 {
			t.Fatalf("export omitted settled trade: %+v", all)
		}
		tr := all[0]
		if tr.Qty != 10 || tr.EntryPrice != 100 || tr.ExitPrice != 110 || tr.ID == "" {
			t.Errorf("invented/absent execution facts: %+v", tr)
		}
		simAccountingNear(t, "fees", tr.Commission, 2.1)
		simAccountingNear(t, "net", tr.PnL, 97.9)
		simAccountingNear(t, "return on entry notional", tr.PnLPct, 9.79)
		simAccountingNear(t, "summary", h.PnL, 97.9)
		if trades.ContextLearningExclusion(tr) == "" {
			t.Error("simulation gained live-learning authority")
		}
	})
	t.Run("partial_lifecycle", func(t *testing.T) {
		r, stocks, p := simAccountingKernel(t, true, false, 20, false)
		if len(r.Trades) != 1 {
			t.Fatalf("missing partial lifecycle: %+v", r)
		}
		simAccountingNear(t, "settled kernel", r.Trades[0].Financials.NetPnL, -51.95)
		all, h, _ := simAccountingBuild(t, r, stocks, p.Initial)
		if len(all) != 1 {
			t.Fatalf("omitted partial trade: %+v", all)
		}
		simAccountingNear(t, "weighted exit", all[0].ExitPrice, 95)
		simAccountingNear(t, "fees not charged twice", all[0].Commission, 1.95)
		simAccountingNear(t, "complete loss", h.PnL, -51.95)
	})
	t.Run("missing_context_keeps_loss", func(t *testing.T) {
		r, stocks, p := simAccountingKernel(t, true, false, 0, false)
		all, h, fields := simAccountingBuild(t, r, stocks, p.Initial)
		if len(all) != 1 || h.Trades != 1 || fields["contextMissing"] != float64(1) {
			t.Fatalf("unknown context erased lifecycle: %+v %+v", all, fields)
		}
		simAccountingNear(t, "loss retained", h.PnL, -51.95)
	})
	t.Run("open_mark_not_closed_profit", func(t *testing.T) {
		r, stocks, p := simAccountingKernel(t, true, true, 0, false)
		simAccountingNear(t, "kernel final equity", r.Full.Capital, 10073.45)
		all, h, fields := simAccountingBuild(t, r, stocks, p.Initial)
		if len(all) != 0 || h.Trades != 0 || h.PnL != 0 {
			t.Errorf("open position became a closed outcome: %+v", h)
		}
		if fields["finalCapital"] != r.Full.Capital || fields["cash"] != r.Cash || fields["accounting"] == nil {
			t.Fatalf("equity/open mark absent: %+v", fields)
		}
	})
	t.Run("interleaved_causal_context", func(t *testing.T) {
		r, stocks, p := simAccountingKernel(t, false, false, 20, true)
		all, _, _ := simAccountingBuild(t, r, stocks, p.Initial)
		if len(all) != 1 {
			t.Fatalf("interleaved export omitted: %+v", all)
		}
		first := all[0]
		wantEntry := stocks[0].Candles[21].Begin.Format(time.RFC3339)
		if first.EntryTime != wantEntry || first.EntryPrice != 100 {
			t.Errorf("foreign index/price: %+v", first)
		}
		// The request is at this candle's OPEN. Its future close and volume
		// must not change features already available to the entry decision.
		stocks[0].Candles[21].Close, stocks[0].Candles[21].High, stocks[0].Candles[21].Volume = 1000, 1000, 2000000000
		second, _, _ := simAccountingBuild(t, r, stocks, p.Initial)
		if len(second) != 1 {
			t.Fatal("mutated future input erased trade")
		}
		if first.Vol != second[0].Vol || first.Regime != second[0].Regime || first.EntryTurnover != second[0].EntryTurnover || first.EntryBreadth != second[0].EntryBreadth {
			t.Errorf("entry context leaked future fill-bar OHLCV: before=%+v after=%+v", first, second[0])
		}
	})
	t.Run("exit_day_and_observed_zero_days", func(t *testing.T) {
		r, stocks, p := simAccountingKernel(t, false, false, 20, false)
		// The same deterministic receipt is observed the next session.
		at := stocks[0].Candles[22].Begin.AddDate(0, 0, 1)
		stocks[0].Candles[22].Begin = at
		r.ExitEvents[len(r.ExitEvents)-1].ExecutionBarBegin = at
		for i := 2; i <= 21; i++ {
			stocks[0].Candles = append(stocks[0].Candles, simAccountingCandle(at.AddDate(0, 0, i-1), 110, 110))
		}
		_, h, _ := simAccountingBuild(t, r, stocks, p.Initial)
		if h.Days != 22 || h.WindowsN != 3 {
			t.Errorf("non-trading observed days disappeared: days=%d windows=%d", h.Days, h.WindowsN)
		}
		if len(h.Daily) < 2 || h.Daily[0].PnL != 0 || math.Abs(h.Daily[1].PnL-97.9) > 1e-8 {
			t.Errorf("PnL recognized before lifecycle exit: %+v", h.Daily)
		}
	})
	t.Run("ratios_and_empty_windows", func(t *testing.T) {
		r, stocks, p := simAccountingKernel(t, false, false, 20, false)
		at := stocks[0].Candles[22].Begin
		for i := 1; i < 20; i++ {
			stocks[0].Candles = append(stocks[0].Candles, simAccountingCandle(at.AddDate(0, 0, i), 110, 110))
		}
		_, _, fields := simAccountingBuild(t, r, stocks, p.Initial)
		if fields["pf"] != nil || fields["pfState"] != "no_losses" || fields["worstPF"] != nil || fields["worstPFState"] != "no_losses" {
			t.Errorf("undefined PF fabricated/broke JSON: %+v", fields)
		}
		// A second exactly flat lifecycle is an observation, never a win.
		flat, fs, fp := simAccountingKernel(t, false, false, 20, false)
		for i := range fs[0].Candles {
			fs[0].Candles[i] = simAccountingCandle(fs[0].Candles[i].Begin, 100, 100)
		}
		fp.Cost = execution.CostModel{}
		flat = backtest.RunBasket(simAccountingSignal{21, 22}, fs, fp)
		_, h, f := simAccountingBuild(t, flat, fs, fp.Initial)
		if h.Win != 0 || f["pf"] != nil || f["pfState"] != "no_nonzero_outcomes" {
			t.Errorf("breakeven counted as win: %+v", f)
		}
		no := backtest.RunBasket(simAccountingSignal{999, 0}, stocks, p)
		_, h, _ = simAccountingBuild(t, no, stocks, p.Initial)
		if h.WindowsN != 1 || h.OkPct != 0 || h.Days != 20 {
			t.Errorf("no-trade windows became evidence: %+v", h)
		}
		// Twenty winning observed days used to make WorstPF=+Inf, causing
		// json.Marshal to fail after monthly trade files had been written.
		at = stocks[0].Candles[0].Begin
		cs := append([]moex.Candle(nil), stocks[0].Candles[:20]...)
		for day := 0; day < 20; day++ {
			for i, px := range []float64{100, 100, 110} {
				cs = append(cs, simAccountingCandle(at.AddDate(0, 0, day).Add(time.Duration(20+i)*time.Minute), px, px))
			}
		}
		stocks[0].Candles = cs
		r = backtest.RunBasket(simAccountingCycles{}, stocks, p)
		_, h, fields = simAccountingBuild(t, r, stocks, p.Initial)
		if h.Trades != 20 || h.WindowsN != 1 || fields["worstPF"] != nil || fields["worstPFState"] != "no_losses" {
			t.Errorf("all-winning window is not serializable/explicit: %+v", fields)
		}
		// Two same-day lifecycles: +97.90 and -51.95 RUB. Daily netting
		// must not convert PF=97.90/51.95 into an unbounded ratio.
		cs = append([]moex.Candle(nil), cs[:20]...)
		for i, px := range []float64{100, 100, 110, 100, 100, 95} {
			cs = append(cs, simAccountingCandle(at.Add(time.Duration(20+i)*time.Minute), px, px))
		}
		for day := 1; day < 20; day++ {
			cs = append(cs, simAccountingCandle(at.AddDate(0, 0, day), 100, 100))
		}
		stocks[0].Candles = cs
		r = backtest.RunBasket(simAccountingCycles{StopAfter: 6}, stocks, p)
		_, h, fields = simAccountingBuild(t, r, stocks, p.Initial)
		if h.Trades != 2 || h.WindowsN != 1 || fields["worstPFState"] != "finite" || fields["worstPF"] == nil {
			t.Fatalf("mixed outcome window lost trade denominators: %+v", fields)
		}
		simAccountingNear(t, "window PF from individual outcomes", fields["worstPF"].(float64), 97.9/51.95)
	})
	t.Run("inconsistent_receipts_fail_closed", func(t *testing.T) {
		for _, name := range []string{"missing_financials", "wrong_net", "nonfinite", "wrong_ticker_index", "missing_journal", "account_mismatch", "wrong_journal_price", "unknown_exit_index"} {
			t.Run(name, func(t *testing.T) {
				r, stocks, p := simAccountingKernel(t, false, false, 20, false)
				switch name {
				case "missing_financials":
					r.Trades[0].Financials = nil
				case "wrong_net":
					r.Trades[0].Financials.NetPnL++
				case "nonfinite":
					r.Trades[0].Financials.NetPnL = math.NaN()
				case "wrong_ticker_index":
					r.Trades[0].Ticker = "B"
				case "missing_journal":
					r.ExitEvents = nil
				case "account_mismatch":
					r.Accounting.ClosedNetPnL++
				case "wrong_journal_price":
					r.EntryEvents[0].Price++
				case "unknown_exit_index":
					r.Trades[0].ExitTime = len(stocks[0].Candles)
				}
				if _, _, err := buildTuneSimulationHistory(r, stocks, p.Initial, time.Now()); err == nil {
					t.Error("unbound financial result accepted")
				}
			})
		}
	})
}

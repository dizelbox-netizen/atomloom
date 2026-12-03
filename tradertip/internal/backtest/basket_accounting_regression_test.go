package backtest

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/moex"
	"tradertip/internal/proactive"
	"tradertip/internal/strategy"
)

func accountingPartial(p BasketParams, partialOpen, finalOpen float64) *BasketResult {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	cs := []moex.Candle{entryCausalCandle(at, 100, 100), entryCausalCandle(at.Add(time.Minute), 100, 140), entryCausalCandle(at.Add(2*time.Minute), partialOpen, 105), entryCausalCandle(at.Add(3*time.Minute), finalOpen, finalOpen)}
	p.MinStopPct = .05
	p.TakeProfit = true
	p.ScaleOut = true
	p.ScaleFirst = .5
	p.ManageWinners = true
	p.Cost = execution.CostModel{CommissionPct: .001}
	return RunBasket(entryOnceCausal{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}, p)
}

func TestBasketAccountingRegressionProfitFactorUsesWholeLosingPosition(t *testing.T) {
	r := accountingPartial(entryCausalParams(), 110, 80)
	if len(r.Trades) != 1 || r.Trades[0].ReturnPct >= 0 {
		t.Fatalf("invalid losing partial control: %+v", r)
	}
	if r.Full.ProfitFactor != 0 {
		t.Fatalf("a single losing lifecycle cannot have positive leg PF: %v", r.Full.ProfitFactor)
	}
}

type accountingCycles struct{}

func (accountingCycles) Signal(p []float64) (strategy.Signal, string) {
	if p[0] != 100 {
		return strategy.Hold, ""
	}
	if len(p)%3 == 1 {
		return strategy.Buy, "cycle entry"
	}
	if len(p)%3 == 2 {
		return strategy.Sell, "cycle exit"
	}
	return strategy.Hold, ""
}

func accountingCycleStocks(foreign bool) []BasketStock {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	var cs []moex.Candle
	for i, px := range []float64{100, 90, 90, 100, 100, 100} {
		open := px
		if i == 1 {
			open = 100
		}
		cs = append(cs, entryCausalCandle(at.Add(time.Duration(i)*time.Minute), open, px))
	}
	out := []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}
	if foreign {
		// Twenty independent instruments add twenty foreign rows while each
		// retains a valid minute clock; no overlapping one-second candles.
		for i := 0; i < 20; i++ {
			out = append(out, BasketStock{Ticker: string(rune('B' + i)), Lot: 1, IntervalMinutes: 1,
				Candles: []moex.Candle{entryCausalCandle(at.Add(2*time.Minute), 300, 300)}})
		}
	}
	return out
}

func TestBasketAccountingRegressionSettledLossUpdatesStreakSizing(t *testing.T) {
	p := exitCausalParams()
	p.EntryJournal = true
	p.Risk.MaxPosShare = .2
	p.AdvStreak = 1
	p.AdvScale = .5
	r := RunBasket(accountingCycles{}, accountingCycleStocks(false), p)
	var fills []BasketEntryEvent
	for _, e := range r.EntryEvents {
		if e.Reason == "filled" {
			fills = append(fills, e)
		}
	}
	if len(fills) != 2 || fills[0].Shares != 20 || fills[1].Shares != 9 {
		t.Fatalf("loss-streak sizing was inert: %+v", fills)
	}
}

func TestBasketAccountingRegressionSettledLossUpdatesTickerBan(t *testing.T) {
	p := exitCausalParams()
	p.AdvBlockWR = .6
	p.AdvMinTrades = 1
	r := RunBasket(accountingCycles{}, accountingCycleStocks(false), p)
	if r.EntryExecution.Filled != 1 {
		t.Fatalf("settled loss did not update ticker ban: %+v", r.EntryExecution)
	}
}

func TestBasketAccountingRegressionCooldownUsesOwnInstrumentBars(t *testing.T) {
	for _, lossOnly := range []bool{false, true} {
		p := exitCausalParams()
		if lossOnly {
			p.LossCooldown = 3
		} else {
			p.Cooldown = 4
		}
		r := RunBasket(accountingCycles{}, accountingCycleStocks(true), p)
		if r.EntryExecution.Filled != 1 {
			t.Fatalf("foreign ticks bypassed cooldown lossOnly=%v: %+v", lossOnly, r.EntryExecution)
		}
	}
}

func TestBasketElapsedCooldownUsesGapAndExactExpiry(t *testing.T) {
	stock := accountingCycleStocks(false)
	for i := 3; i < len(stock[0].Candles); i++ {
		stock[0].Candles[i].Begin = stock[0].Candles[i].Begin.Add(10 * time.Minute)
	}
	for _, tc := range []struct {
		entry, loss time.Duration
		want        int
	}{
		{13 * time.Minute, 0, 2},
		{13*time.Minute + time.Nanosecond, 0, 1},
		{0, 12 * time.Minute, 2},
		{0, 12*time.Minute + time.Nanosecond, 1},
	} {
		p := exitCausalParams()
		p.EntryCooldownTime, p.LossCooldownTime, p.LossRecoverPct = tc.entry, tc.loss, -1
		r := RunBasket(accountingCycles{}, stock, p)
		if r.EntryExecution.Filled != tc.want {
			t.Fatalf("cooldowns entry=%s loss=%s: filled %d want %d", tc.entry, tc.loss, r.EntryExecution.Filled, tc.want)
		}
	}
	p := exitCausalParams()
	p.Cooldown = 4
	if r := RunBasket(accountingCycles{}, stock, p); r.EntryExecution.Filled != 1 {
		t.Fatalf("a time gap changed the archived bar-count semantics: %+v", r.EntryExecution)
	}
	p.Cooldown = 0
	p.LossCooldownTime = 12 * time.Minute
	if r := RunBasket(accountingCycles{}, stock, p); r.EntryExecution.Filled != 1 {
		t.Fatalf("equal price incorrectly counted as recovery: %+v", r.EntryExecution)
	}
	stock[0].Candles[3].Close, stock[0].Candles[3].High = 101, 101
	if r := RunBasket(accountingCycles{}, stock, p); r.EntryExecution.Filled != 2 {
		t.Fatalf("recovered price did not pass the loss fence: %+v", r.EntryExecution)
	}
}

type accountingWinnerThenEntry struct{}

func (accountingWinnerThenEntry) Signal(p []float64) (strategy.Signal, string) {
	if len(p) == 1 || len(p) == 5 {
		return strategy.Buy, "entry"
	}
	return strategy.Hold, ""
}

func TestBasketAccountingRegressionWinningLifecycleDoesNotSetLossCooldown(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	cs := []moex.Candle{entryCausalCandle(at, 100, 100), entryCausalCandle(at.Add(time.Minute), 100, 140), entryCausalCandle(at.Add(2*time.Minute), 130, 105), entryCausalCandle(at.Add(3*time.Minute), 90, 90), entryCausalCandle(at.Add(4*time.Minute), 100, 100), entryCausalCandle(at.Add(5*time.Minute), 100, 100)}
	p := entryCausalParams()
	p.MinStopPct = .05
	p.TakeProfit = true
	p.ScaleOut = true
	p.ScaleFirst = .5
	p.ManageWinners = true
	p.LossCooldown = 100
	p.Cost = execution.CostModel{CommissionPct: .001}
	r := RunBasket(accountingWinnerThenEntry{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}, p)
	if len(r.Trades) != 1 || r.Trades[0].ReturnPct <= 0 {
		t.Fatalf("invalid winning lifecycle control: %+v", r)
	}
	if r.EntryExecution.Filled != 2 {
		t.Fatalf("losing remainder misclassified a net winner: %+v", r.EntryExecution)
	}
}

func TestBasketAccountingRegressionShortLeverageDoesNotDivideLongMargin(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	cs := []moex.Candle{entryCausalCandle(at, 100, 100), entryCausalCandle(at.Add(time.Minute), 100, 110), entryCausalCandle(at.Add(2*time.Minute), 110, 110)}
	p := exitCausalParams()
	p.Leverage = 2 // existing short parameter must not leverage a long
	r := RunBasket(exitCausalControl{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}, p)
	if len(r.Trades) != 1 || r.Trades[0].Margin != 1000 || math.Abs(r.Trades[0].Margin*r.Trades[0].ReturnPct/100-(r.Full.Capital-10000)) > 1e-8 {
		t.Fatalf("long margin depends on short leverage: %+v", r)
	}
}

func TestBasketAccountingRegressionUndefinedRatiosRemainJSONSerializable(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	cs := []moex.Candle{entryCausalCandle(at, 100, 100), entryCausalCandle(at.Add(time.Minute), 100, 110), entryCausalCandle(at.Add(2*time.Minute), 110, 110)}
	r := RunBasket(exitCausalControl{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}, exitCausalParams())
	if len(r.Trades) != 1 || !math.IsInf(r.Full.ProfitFactor, 1) {
		t.Fatalf("invalid all-winning ratio control: %+v", r)
	}
	if _, err := json.Marshal(r); err != nil {
		t.Fatalf("undefined ratio broke diagnostic JSON: %v", err)
	}
}

func accountingProactiveCfg(path string) proactive.Cfg {
	c := proactive.DefaultCfg()
	c.Enabled = true
	c.RegistryPath = path
	c.Forbidden = nil
	c.SoftMode = true
	c.SoftSizeMul = 1
	c.BreakoutSizeMul = 1
	c.HoldBars = 1
	c.VolMult = .1
	c.MaxDistATR = 10
	c.StopATR = 1
	c.TakeATR = 2
	c.FlatMins = 0
	c.VolSpikeMult = 0
	c.MCSim = 0
	c.NarrowLossPct = 0
	c.MaxTradesPerDay = 0
	return c
}

type accountingProactiveEntry struct{}

func (accountingProactiveEntry) Signal(p []float64) (strategy.Signal, string) {
	if len(p) == 31 {
		return strategy.Buy, "after warmup"
	}
	return strategy.Hold, ""
}

func accountingProactiveStock(ticker string) BasketStock {
	at := time.Date(2026, 1, 9, 10, 0, 0, 0, msk)
	var cs []moex.Candle
	for i := 0; i < 30; i++ {
		cs = append(cs, moex.Candle{Begin: at.Add(time.Duration(i) * time.Minute), Open: 100, High: 101, Low: 99, Close: 100, Volume: 100000})
	}
	at = time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	cs = append(cs, entryCausalCandle(at, 100, 102), entryCausalCandle(at.Add(time.Minute), 102, 140), entryCausalCandle(at.Add(2*time.Minute), 130, 105), entryCausalCandle(at.Add(3*time.Minute), 90, 90))
	return BasketStock{Ticker: ticker, Lot: 1, IntervalMinutes: 1, Candles: cs, AI: make([]float64, len(cs)), WarmupBars: 30}
}

func accountingProactiveRun(t *testing.T) *BasketResult {
	t.Helper()
	cfg := accountingProactiveCfg(filepath.Join(t.TempDir(), "registry.jsonl"))
	p := entryCausalParams()
	p.Initial = 10200
	p.EntryJournal = true
	p.Proactive = &cfg
	p.MinStopPct = .05
	p.TakeProfit = true
	p.ScaleOut = true
	p.ScaleFirst = .5
	p.ManageWinners = true
	p.Cost = execution.CostModel{CommissionPct: .001}
	return RunBasket(accountingProactiveEntry{}, []BasketStock{accountingProactiveStock("A")}, p)
}

func TestBasketAccountingRegressionProactiveUsesWholeLifecycleNet(t *testing.T) {
	r := accountingProactiveRun(t)
	if r.Proactive == nil || len(r.Trades) != 1 || math.Abs(r.Full.Capital-10277.88) > 1e-8 {
		t.Fatalf("invalid proactive control: entries=%+v proactive=%+v cfg=%+v", r.EntryEvents, r.Proactive, accountingProactiveCfg("fixture"))
	}
	if math.Abs(r.Proactive.ApprovedPL-77.88) > 1e-8 {
		t.Fatalf("proactive outcome only included the final remainder: %+v", r.Proactive)
	}
}

func TestBasketAccountingRegressionResearchCannotWriteRegistry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "registry.jsonl")
	raw := []byte("{\"owner_fixture\":true}\n")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	cfg := accountingProactiveCfg(path)
	p := entryCausalParams()
	p.Initial = 10200
	p.Proactive = &cfg
	p.MinStopPct = .05
	p.TakeProfit = true
	p.ScaleOut = true
	p.ScaleFirst = .5
	p.ManageWinners = true
	r := RunBasket(accountingProactiveEntry{}, []BasketStock{accountingProactiveStock("A")}, p)
	if r.Proactive == nil || len(r.Trades) != 1 || len(r.Proactive.BranchFires) == 0 {
		t.Fatalf("no branch-backed control trade: %+v", r)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(raw) {
		t.Fatalf("research mutated the supplied registry: error=%v bytes=%d -> %d", err, len(raw), len(after))
	}
}

func TestBasketAccountingRegressionOpeningBatchRechecksProactiveBudget(t *testing.T) {
	cfg := accountingProactiveCfg(filepath.Join(t.TempDir(), "registry.jsonl"))
	cfg.MaxTradesPerDay = 1
	p := entryCausalParams()
	p.Proactive = &cfg
	p.MinStopPct = .05
	r := RunBasket(accountingProactiveEntry{}, []BasketStock{accountingProactiveStock("A"), accountingProactiveStock("B")}, p)
	if r.EntryExecution.Filled != 1 {
		t.Fatalf("queued entries bypassed proactive daily count: %+v", r.EntryExecution)
	}
}

type accountingNoSignal struct{}

func (accountingNoSignal) Signal([]float64) (strategy.Signal, string) {
	return strategy.Hold, "no technical edge"
}

func TestBasketAccountingRegressionMissingAICannotCreateShortSignal(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	cs := []moex.Candle{entryCausalCandle(at, 100, 100), entryCausalCandle(at.Add(time.Minute), 100, 100), entryCausalCandle(at.Add(2*time.Minute), 100, 100)}
	p := exitCausalParams()
	p.Short = true
	p.AIScoreMin = .6 // exercise the existing optional path; no new strategy
	r := RunBasket(accountingNoSignal{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}, p)
	if r.EntryExecution.Filled != 0 || len(r.Positions) != 0 {
		t.Fatalf("missing model input became a directed order: %+v", r.EntryExecution)
	}
}

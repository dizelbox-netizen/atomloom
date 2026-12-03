package backtest

import (
	"math"
	"testing"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

type windowSignal struct{ BuyAt, SellAt int }

func (s windowSignal) Signal(prices []float64) (strategy.Signal, string) {
	if prices[0] != 100 {
		return strategy.Hold, ""
	}
	if len(prices) == s.BuyAt {
		return strategy.Buy, "window control"
	}
	if len(prices) == s.SellAt {
		return strategy.Sell, "window control"
	}
	return strategy.Hold, ""
}

func evaluationFixture(foreign bool) ([]BasketStock, BasketParams) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	var cs []moex.Candle
	for i := 0; i < 30; i++ {
		cs = append(cs, entryCausalCandle(at.AddDate(0, 0, i-30), 100, 100))
	}
	for i, pair := range [][2]float64{{100, 100}, {100, 110}, {110, 110}} {
		cs = append(cs, entryCausalCandle(at.Add(time.Duration(i)*time.Minute), pair[0], pair[1]))
	}
	stocks := []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}
	if foreign {
		var bs []moex.Candle
		for _, c := range cs {
			bs = append(bs, entryCausalCandle(c.Begin, 300, 300))
		}
		stocks = append(stocks, BasketStock{Ticker: "B", Lot: 1, IntervalMinutes: 1, Candles: bs})
	}
	p := entryCausalParams()
	p.EntryJournal = true
	p.MinStopPct = .1
	p.Cost = execution.CostModel{CommissionPct: .001}
	p.EvaluationWindow = &BasketEvaluationWindow{From: at, Until: at.Add(3 * time.Minute)}
	return stocks, p
}

func TestBasketEvaluationWarmupIsFeatureHistoryNotTradeOrEquityDays(t *testing.T) {
	for _, foreign := range []bool{false, true} {
		stocks, p := evaluationFixture(foreign)
		p.RecordSessionEquity = true
		r := RunBasket(windowSignal{31, 32}, stocks, p)
		if r.Full.InputError != "" || len(r.Trades) != 1 || r.Evaluation == nil {
			t.Fatalf("declared window rejected: %+v", r)
		}
		if math.Abs(r.Full.Capital-10097.9) > 1e-8 || math.Abs(r.Trades[0].Financials.NetPnL-97.9) > 1e-8 {
			t.Fatalf("cash/fees differ from hand control: %+v", r.Accounting)
		}
		factor := 1
		if foreign {
			factor = 2
		}
		if r.Evaluation.WarmupRows != 30*factor || r.Evaluation.EvaluationRows != 3*factor || r.Evaluation.ObservedDays != 1 || r.Evaluation.DailyReturnObservations != 1 {
			t.Fatalf("warmup padded the evaluation: %+v", r.Evaluation)
		}
		if len(r.SessionEquity) != 1 || r.SessionEquity[0] != (BasketSessionEquity{
			Date: "2026-01-12", Open: p.Initial, Close: r.Full.Capital,
		}) {
			t.Fatalf("session equity did not match the bound evaluation: %+v", r.SessionEquity)
		}
		for _, event := range r.EntryEvents {
			if event.Reason == "filled" && (event.SignalBarBegin.Before(p.EvaluationWindow.From) || event.ExecutionBarBegin.Before(p.EvaluationWindow.From)) {
				t.Fatalf("warmup opened a position: %+v", event)
			}
		}
		trimmed := append([]BasketStock(nil), stocks...)
		for i := range trimmed {
			trimmed[i].Candles = trimmed[i].Candles[30:]
		}
		plain := p
		plain.EvaluationWindow = nil
		control := RunBasket(windowSignal{1, 2}, trimmed, plain)
		if r.Full.Sharpe != control.Full.Sharpe || r.Full.Calmar != control.Full.Calmar || r.Full.BuyHoldPct != control.Full.BuyHoldPct || r.Full.TotalRetPct != control.Full.TotalRetPct {
			t.Fatalf("warmup changed period metrics: warm=%+v plain=%+v", r.Full, control.Full)
		}
	}
}

func TestBasketEvaluationCannotQueueSignalsBeforeStart(t *testing.T) {
	stocks, p := evaluationFixture(false)
	r := RunBasket(windowSignal{1, 2}, stocks, p)
	if r.Full.InputError != "" || r.EntryExecution.Candidates != 0 || len(r.Trades) != 0 || len(r.Positions) != 0 || r.Full.Capital != p.Initial {
		t.Fatalf("pre-window signal created a trade: %+v", r)
	}
}

func TestBasketEvaluationCanStartInsideObservedDay(t *testing.T) {
	stocks, p := evaluationFixture(false)
	for i := 0; i < 30; i++ {
		stocks[0].Candles[i].Begin = p.EvaluationWindow.From.Add(time.Duration(i-30) * time.Minute)
	}
	r := RunBasket(windowSignal{31, 32}, stocks, p)
	if r.Full.InputError != "" || r.Evaluation == nil || r.Evaluation.ObservedDays != 1 || r.Evaluation.DailyReturnObservations != 1 || math.Abs(r.Full.Capital-10097.9) > 1e-8 {
		t.Fatalf("same-date warmup suppressed first evaluation day: %+v", r)
	}
}

func TestBasketEvaluationFineClockCannotPromotePreWindowFeature(t *testing.T) {
	fine := clockTape(15)
	stock := clockStock("A", fine)
	p := clockParams()
	p.EvaluationWindow = &BasketEvaluationWindow{From: fine[1].Begin, Until: fine[14].Begin.Add(time.Minute)}
	r := RunBasket(&clockControl{Buy: map[int]bool{1: true}}, []BasketStock{stock}, p)
	if r.Full.InputError != "" || r.EntryExecution.Candidates != 0 || len(r.Positions) != 0 || r.Evaluation.WarmupRows != 1 || r.Evaluation.EvaluationRows != 14 {
		t.Fatalf("fine clock used pre-window source signal: %+v", r)
	}
	p.EvaluationWindow.From = fine[5].Begin
	r = RunBasket(&clockControl{Buy: map[int]bool{2: true}}, []BasketStock{stock}, p)
	if r.Full.InputError != "" || r.EntryExecution.Filled == 0 || r.Evaluation.WarmupRows != 5 || r.Evaluation.EvaluationRows != 10 {
		t.Fatalf("post-window source signal lost causal feature warmup: %+v", r)
	}
}

func TestBasketEvaluationOpenMarkRemainsUnsettled(t *testing.T) {
	stocks, p := evaluationFixture(false)
	stocks[0].Candles[31] = entryCausalCandle(stocks[0].Candles[31].Begin, 100, 140)
	stocks[0].Candles[32] = entryCausalCandle(stocks[0].Candles[32].Begin, 110, 105)
	p.MinStopPct = .05
	p.TakeProfit = true
	p.ScaleOut = true
	p.ScaleFirst = .5
	p.ManageWinners = true
	r := RunBasket(windowSignal{BuyAt: 31}, stocks, p)
	if r.Full.InputError != "" || len(r.Trades) != 0 || math.Abs(r.Cash-9548.45) > 1e-8 || math.Abs(r.Full.Capital-10073.45) > 1e-8 || math.Abs(r.Accounting.OpenMarkedNetPnL-73.45) > 1e-8 || r.Accounting.ClosedNetPnL != 0 || r.Evaluation.ObservedDays != 1 {
		t.Fatalf("window invented liquidation or discarded mark: %+v", r)
	}
}

func TestBasketEvaluationInvalidOrIncompleteScopeIsRejected(t *testing.T) {
	for _, name := range []string{"zero_start", "zero_end", "reversed", "warmup_only", "unknown_clock", "unfinished_source"} {
		t.Run(name, func(t *testing.T) {
			stocks, p := evaluationFixture(false)
			switch name {
			case "zero_start":
				p.EvaluationWindow.From = time.Time{}
			case "zero_end":
				p.EvaluationWindow.Until = time.Time{}
			case "reversed":
				p.EvaluationWindow.Until = p.EvaluationWindow.From
			case "warmup_only":
				stocks[0].Candles = stocks[0].Candles[:30]
			case "unknown_clock":
				stocks[0].IntervalMinutes = 0
			case "unfinished_source":
				p.EvaluationWindow.Until = p.EvaluationWindow.Until.Add(-time.Second)
			}
			r := RunBasket(windowSignal{31, 32}, stocks, p)
			if r.Full.InputError == "" || len(r.Trades) != 0 {
				t.Fatal("invalid evaluation published as a no-trade result", r.Full)
			}
		})
	}
}

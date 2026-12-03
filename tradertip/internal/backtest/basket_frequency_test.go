package backtest

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

type frequencyControl struct{}

func (frequencyControl) Signal(prices []float64) (strategy.Signal, string) {
	if len(prices)%3 == 1 {
		return strategy.Buy, "causal periodic test entry"
	}
	if len(prices)%3 == 2 {
		return strategy.Sell, "causal periodic test exit"
	}
	return strategy.Hold, ""
}
func frequencyTape() []moex.Candle {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	var cs []moex.Candle
	for d := 0; d < 2; d++ {
		for i := 0; i < 12; i++ {
			cs = append(cs, entryCausalCandle(at.AddDate(0, 0, d).Add(time.Duration(i)*time.Minute), 100, 100))
		}
	}
	return cs
}
func TestBasketFrequencyLimitResetsPerMSKDateAndNeverBlocksExit(t *testing.T) {
	p := entryCausalParams()
	p.EntryJournal = true
	p.MaxEntriesPerTickerDay = 2
	for _, liquid := range []bool{false, true} {
		if liquid {
			p.Risk.MaxDailyLoss = .1
			p.Liquidity = &BasketLiquidity{Participation: .1, Availability: 1, EntryPriceBoundPct: .01}
		}
		r := RunBasket(frequencyControl{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: frequencyTape()}}, p)
		if r.Full.InputError != "" || r.EntryExecution.Filled != 4 || len(r.Trades) != 4 || len(r.Positions) != 0 || r.Cash != 10000 || r.EntryExecution.Rejected["ticker_day_entry_limit"] != 4 {
			t.Fatalf("limit/exits liquid=%v: filled=%d trades=%d rejected=%v error=%s", liquid, r.EntryExecution.Filled, len(r.Trades), r.EntryExecution.Rejected, r.Full.InputError)
		}
		counts := map[string]int{}
		for _, e := range r.EntryEvents {
			if e.Reason == "filled" {
				counts[e.ExecutionBarBegin.In(msk).Format("2006-01-02")]++
			}
		}
		if len(counts) != 2 {
			t.Fatal(counts)
		}
		for _, n := range counts {
			if n != 2 {
				t.Fatal(counts)
			}
		}
	}
}
func TestBasketFrequencyZeroIOCDoesNotConsumeEntryQuota(t *testing.T) {
	p := liquidityRegressionParams(t, 0)
	p.MaxEntriesPerTickerDay = 1
	cs := frequencyTape()[:12]
	cs[1].Volume = 0
	r := RunBasket(frequencyControl{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}, p)
	if r.Full.InputError != "" || r.EntryExecution.Filled != 1 || len(r.Trades) != 1 || r.EntryExecution.Rejected["window_capacity_exhausted"] != 1 {
		t.Fatalf("zero IOC consumed quota: fills=%d trades=%d rejected=%v error=%s", r.EntryExecution.Filled, len(r.Trades), r.EntryExecution.Rejected, r.Full.InputError)
	}
	for _, e := range r.EntryEvents {
		if e.Reason == "filled" && e.ExecutionBarBegin.Minute() != 4 {
			t.Fatal("wrong fill", e)
		}
	}
}
func TestBasketFrequencyLimitsAreIndependentAcrossTickers(t *testing.T) {
	p := entryCausalParams()
	p.EntryJournal = true
	p.MaxEntriesPerTickerDay = 1
	r := RunBasket(frequencyControl{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: frequencyTape()[:12]}, {Ticker: "B", Lot: 1, IntervalMinutes: 1, Candles: frequencyTape()[:12]}}, p)
	if r.Full.InputError != "" || r.EntryExecution.Filled != 2 || len(r.Trades) != 2 || len(r.Positions) != 0 {
		t.Fatalf("foreign ticker consumed quota: %d/%d %s", r.EntryExecution.Filled, len(r.Trades), r.Full.InputError)
	}
}

func TestBasketAcceptedEntryLimitCountsUnfilledOrderAcrossTickers(t *testing.T) {
	p := liquidityRegressionParams(t, 0)
	p.MaxAcceptedEntriesDay = 1
	p.MaxLongOrderCapitalShare = .05
	a, b := frequencyTape(), frequencyTape()
	a[1].Volume, b[1].Volume = 0, 0
	r := RunBasket(frequencyControl{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: a}, {Ticker: "B", Lot: 1, IntervalMinutes: 1, Candles: b}}, p)
	if r.Full.InputError != "" || len(r.Trades) != 1 || len(r.Positions) != 0 || r.Cash != p.Initial ||
		r.EntryExecution.Rejected["window_capacity_exhausted"] != 1 || r.EntryExecution.Rejected["daily_accepted_entry_limit"] == 0 {
		t.Fatalf("unfilled acceptance did not spend only its day's quota: trades=%d cash=%g rejected=%v error=%s", len(r.Trades), r.Cash, r.EntryExecution.Rejected, r.Full.InputError)
	}
}

func TestBasketLosingCloseLimitUsesNetCashAndResetsForNextSession(t *testing.T) {
	p := entryCausalParams()
	p.EntryJournal = true
	p.Cost = execution.CostModel{CommissionPct: .001}
	p.Risk.MaxDailyLoss = .25
	p.MaxDailyLosingCloses = 1
	for _, liquid := range []bool{false, true} {
		if liquid {
			p.Liquidity = &BasketLiquidity{Participation: .1, Availability: 1, EntryPriceBoundPct: .01}
		}
		stocks := []BasketStock{
			{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: frequencyTape()},
			{Ticker: "B", Lot: 1, IntervalMinutes: 1, Candles: frequencyTape()},
		}
		r := RunBasket(frequencyControl{}, stocks, p)
		if r.Full.InputError != "" || len(r.Trades) != 4 || len(r.Positions) != 0 ||
			r.EntryExecution.Rejected["daily_losing_closes_limit"] != 12 || r.EntryExecution.Rejected["daily_loss_halt"] != 0 {
			t.Fatalf("settled loss limit or exits differ (liquid=%v): trades=%d rejects=%v error=%q",
				liquid, len(r.Trades), r.EntryExecution.Rejected, r.Full.InputError)
		}
		for _, trade := range r.Trades {
			if trade.Financials.GrossPnL != 0 || trade.Financials.NetPnL >= 0 {
				t.Fatalf("commission-only loss was ignored: %+v", trade.Financials)
			}
		}
	}
}

func TestBasketLosingCloseLimitDoesNotResetOnWinningClose(t *testing.T) {
	p := entryCausalParams()
	p.EntryJournal, p.MaxDailyLosingCloses = true, 2
	p.MinStopPct, p.Risk.MaxDailyLoss = .20, .25
	bars := frequencyTape()[:12]
	for index, price := range map[int]float64{2: 99, 5: 101, 8: 99} {
		bars[index] = entryCausalCandle(bars[index].Begin, price, price)
	}
	r := RunBasket(frequencyControl{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: bars}}, p)
	if r.Full.InputError != "" || len(r.Trades) != 3 || r.EntryExecution.Rejected["daily_losing_closes_limit"] != 1 {
		t.Fatalf("daily losses were treated as consecutive: trades=%d rejects=%v error=%q",
			len(r.Trades), r.EntryExecution.Rejected, r.Full.InputError)
	}
	for i, trade := range r.Trades {
		if (i == 1) != (trade.Financials.NetPnL > 0) {
			t.Fatalf("unexpected close at index %d: %+v", i, trade.Financials)
		}
	}
}

func TestBasketFrequencyDefaultJSONAndNegativeLimit(t *testing.T) {
	p := entryCausalParams()
	raw, _ := json.Marshal(p)
	if strings.Contains(string(raw), "MaxEntriesPerTickerDay") {
		t.Fatal("legacy JSON changed")
	}
	p.MaxEntriesPerTickerDay = -1
	r := RunBasket(frequencyControl{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: frequencyTape()}}, p)
	if r.Full.InputError == "" || r.EntryExecution.Filled != 0 || r.InputAudit.FailureCodes["negative_ticker_day_entry_limit"] != 1 {
		t.Fatal("negative limit accepted")
	}
	if strings.Contains(string(raw), "MaxDailyLosingCloses") {
		t.Fatal("legacy risk parameters changed")
	}
	p.MaxEntriesPerTickerDay, p.MaxDailyLosingCloses = 0, -1
	r = RunBasket(frequencyControl{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: frequencyTape()}}, p)
	if r.Full.InputError == "" || r.EntryExecution.Filled != 0 || r.InputAudit.FailureCodes["negative_daily_losing_closes_limit"] != 1 {
		t.Fatal("negative daily losing close limit accepted")
	}
}

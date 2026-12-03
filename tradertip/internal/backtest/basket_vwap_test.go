package backtest

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/moex"
	"tradertip/internal/sessionstrategy"
)

func basketVWAPFixture(t *testing.T) (*sessionstrategy.VWAPReversion, []BasketStock, BasketParams) {
	t.Helper()
	s, e := sessionstrategy.NewVWAPReversion(sessionstrategy.DefaultVWAPReversionConfig())
	if e != nil {
		t.Fatal(e)
	}
	at := time.Date(2026, 11, 4, 10, 0, 0, 0, msk)
	prices := []float64{100, 101, 99, 101, 99, 101, 99, 101, 99, 101, 99, 98, 98.5, 99, 100, 100.2}
	var cs []moex.Candle
	for i, price := range prices {
		cs = append(cs, moex.Candle{Begin: at.Add(time.Duration(i) * 5 * time.Minute), Open: price, High: price + .1, Low: price - .1, Close: price, Volume: 20000})
	}
	cs[12].Open, cs[12].High, cs[12].Low = 98.2, 98.6, 98.1
	p := calendarParams(calendarFixture(t, calendarRecord(at, at.Add(8*time.Hour))))
	p.Cost = execution.CostModel{CommissionPct: .001}
	p.MaxHoldBars = 12
	// The research target exit must not wait for the old 1% profit floor.
	// Position, loss, drawdown and stop limits remain calendarParams defaults.
	p.MinExitProfit = 0
	return s, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 5, Candles: cs}}, p
}

func TestBasketVWAPTargetExitHandMoneyAndCachedDirectParity(t *testing.T) {
	s, stocks, p := basketVWAPFixture(t)
	direct := RunBasket(s, stocks, p)
	p.Signals = PrecomputeSignals(s, stocks, p)
	cached := RunBasket(s, stocks, p)
	if p.Signals.InputError != "" || direct.Full.InputError != "" || cached.Full.InputError != "" {
		t.Fatal("VWAP replay unavailable", p.Signals.InputError, direct.Full.InputError, cached.Full.InputError)
	}
	if !reflect.DeepEqual(direct.EntryEvents, cached.EntryEvents) || !reflect.DeepEqual(direct.ExitEvents, cached.ExitEvents) ||
		!reflect.DeepEqual(direct.Accounting, cached.Accounting) || direct.Cash != cached.Cash {
		t.Fatal("VWAP cached/direct paths differ")
	}
	// Buy5x99 at11:05 after closed11:00 signal; SELL at VWAP closes11:15,
	// sale5x100.2. Turnover996, commission0.996, net5.004, cash10005.004.
	if math.Abs(cached.Cash-10005.004) > 1e-9 || len(cached.Trades) != 1 || len(cached.Positions) != 0 ||
		math.Abs(cached.Accounting.PaidCommission-.996) > 1e-12 || math.Abs(cached.Accounting.Turnover-996) > 1e-10 || cached.Trades[0].Financials.Shares != 5 {
		t.Fatal("VWAP manual accounting mismatch", cached.Cash, cached.Accounting, cached.Trades)
	}
	var entry, exit time.Time
	for _, event := range cached.EntryEvents {
		if event.Reason == "filled" {
			entry = event.ExecutionBarBegin
		}
	}
	for _, event := range cached.ExitEvents {
		if event.Status == "filled" {
			exit = event.ExecutionBarBegin
			if event.Reason != "reversal_signal" {
				t.Fatal("VWAP target used another exit", event)
			}
		}
	}
	if !entry.Equal(stocks[0].Candles[13].Begin) || !exit.Equal(stocks[0].Candles[15].Begin) {
		t.Fatal("VWAP execution preceded the closed decision", entry, exit)
	}
	b, e := json.Marshal(map[string]interface{}{"Parameters": p, "Cash": cached.Cash, "Accounting": cached.Accounting,
		"Entries": cached.EntryEvents, "Exits": cached.ExitEvents, "Trades": cached.Trades, "Calendar": cached.SessionCalendar,
		"Decisions": p.Signals.Decisions})
	if e != nil {
		t.Fatal(e)
	}
	t.Log("VW1_EXECUTION=" + string(b))
}

func TestBasketVWAPMetricsJournalTamperingAndInvalidRehashReject(t *testing.T) {
	for _, rehash := range []bool{false, true} {
		s, stocks, p := basketVWAPFixture(t)
		p.Signals = PrecomputeSignals(s, stocks, p)
		p.Signals.Decisions["A"][12].Reversion.Sigma = -1
		if rehash {
			p.Signals.Binding.DecisionID, _ = sessionDecisionID(p.Signals.Decisions)
		}
		r := RunBasket(s, stocks, p)
		if r.Full.InputError == "" || r.Dates != 0 || r.Cash != p.Initial || r.EntryExecution.Filled != 0 {
			t.Fatal("VWAP journal mutation reached simulation", rehash, r.Full.InputError)
		}
	}
}

func TestBasketVWAPCostConfigurationCannotReuseCache(t *testing.T) {
	s, stocks, p := basketVWAPFixture(t)
	p.Signals = PrecomputeSignals(s, stocks, p)
	c := sessionstrategy.DefaultVWAPReversionConfig()
	c.EstimatedRoundTripCostPct *= 2
	other, _ := sessionstrategy.NewVWAPReversion(c)
	r := RunBasket(other, stocks, p)
	if r.Full.InputError == "" || r.Dates != 0 || r.EntryExecution.Filled != 0 {
		t.Fatal("cost assumption reused another strategy's decisions", r.Full.InputError)
	}
}

func TestBasketVWAPExecutionContractRejectsShortLeverageProfitFloorAndNoTimeout(t *testing.T) {
	for _, name := range []string{"short", "leverage", "profit_floor", "unbounded_hold"} {
		t.Run(name, func(t *testing.T) {
			s, stocks, p := basketVWAPFixture(t)
			switch name {
			case "short":
				p.Short = true
			case "leverage":
				p.Leverage = 1
			case "profit_floor":
				p.MinExitProfit = .01
			case "unbounded_hold":
				p.MaxHoldBars = 0
			}
			cache := PrecomputeSignals(s, stocks, p)
			r := RunBasket(s, stocks, p)
			if cache.InputError == "" || r.Full.InputError == "" || r.Dates != 0 || r.EntryExecution.Filled != 0 || r.Cash != p.Initial {
				t.Fatal("incompatible research parameters reached trading", cache.InputError, r.Full.InputError)
			}
		})
	}
}

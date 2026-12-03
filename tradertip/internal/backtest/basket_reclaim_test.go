package backtest

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/sessionstrategy"
)

func basketReclaimFixture(t *testing.T) (*sessionstrategy.VWAPReclaim, []BasketStock, BasketParams) {
	t.Helper()
	_, stocks, p := basketVWAPFixture(t)
	s, err := sessionstrategy.NewVWAPReclaim(sessionstrategy.DefaultVWAPReclaimConfig())
	if err != nil {
		t.Fatal(err)
	}
	at := stocks[0].Candles[0].Begin
	var cs []moex.Candle
	for i := 0; i < 27; i++ {
		price, volume := 102., 40000
		if i < 12 {
			if i%2 == 1 {
				price = 100
			}
		} else {
			price, volume = 97.6, 20000
			if i == 12 {
				price = 98.5
			} else if i < 24 && i%2 == 0 {
				price = 98.6
			} else if i == 24 {
				price = 99.2
			} else if i == 25 {
				price = 100.3
			} else if i == 26 {
				price = 100.4
			}
		}
		cs = append(cs, moex.Candle{Begin: at.Add(time.Duration(i) * 5 * time.Minute),
			Open: price, High: price + .05, Low: price - .05, Close: price, Volume: volume})
	}
	cs[24].Open, cs[24].High, cs[24].Low = 99, 99.25, 98.95
	cs[25].Open, cs[25].Low = 100, 99.95
	stocks[0].Candles = cs
	p.TrendBars = 20
	p.BlockEntriesOnPendingExit = true
	return s, stocks, p
}

func TestBasketReclaimHandMoneyClosedExecutionAndCacheParity(t *testing.T) {
	s, stocks, p := basketReclaimFixture(t)
	direct := RunBasket(s, stocks, p)
	p.Signals = PrecomputeSignals(s, stocks, p)
	cached := RunBasket(s, stocks, p)
	if direct.Full.InputError != "" || p.Signals.InputError != "" || cached.Full.InputError != "" {
		t.Fatal("reclaim replay unavailable", direct.Full.InputError, p.Signals.InputError, cached.Full.InputError)
	}
	if direct.InputAudit.SignalCache != nil || cached.InputAudit.SignalCache == nil || !cached.InputAudit.SignalCache.DeclaredBindingsConsistent {
		t.Fatal("cache path did not declare its distinct input provenance")
	}
	comparison := cached
	comparison.InputAudit.SignalCache = nil
	if !reflect.DeepEqual(direct, comparison) {
		a, b := reflect.ValueOf(direct), reflect.ValueOf(comparison)
		var fields []string
		for i := 0; i < a.NumField(); i++ {
			if !reflect.DeepEqual(a.Field(i).Interface(), b.Field(i).Interface()) {
				fields = append(fields, a.Type().Field(i).Name)
			}
		}
		t.Fatal("cached and direct results differ beyond cache provenance", fields)
	}
	// BUY5x100 at12:05, after the12:00 candle closes. Target is known12:10,
	// SELL5x100.4 at12:10. Turnover1002, fees1.002, net0.998.
	if math.Abs(cached.Cash-10000.998) > 1e-9 || len(cached.Trades) != 1 || len(cached.Positions) != 0 ||
		math.Abs(cached.Accounting.PaidCommission-1.002) > 1e-12 || math.Abs(cached.Accounting.Turnover-1002) > 1e-10 ||
		cached.Trades[0].Financials.Shares != 5 {
		t.Fatal("manual reclaim cash/fees/position differ", cached.Cash, cached.Accounting, cached.Trades)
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
				t.Fatal("target used unrelated exit", event)
			}
		}
	}
	if !entry.Equal(stocks[0].Candles[25].Begin) || !exit.Equal(stocks[0].Candles[26].Begin) {
		t.Fatal("execution preceded closed decision", entry, exit)
	}
	raw, err := json.Marshal(map[string]interface{}{"Parameters": p, "Cash": cached.Cash, "Accounting": cached.Accounting,
		"Entries": cached.EntryEvents, "Exits": cached.ExitEvents, "Trades": cached.Trades, "Decisions": p.Signals.Decisions})
	if err != nil {
		t.Fatal(err)
	}
	t.Log("VW3_EXECUTION=" + string(raw))
}

func TestBasketReclaimClockAndShapeTamperingRejectBeforeSimulation(t *testing.T) {
	for _, name := range []string{"unhashed_sma", "future_setup", "previous_day", "age_mismatch", "active_consumed", "invalid_state", "warm_sma", "negative_sma", "expired_active"} {
		t.Run(name, func(t *testing.T) {
			s, stocks, p := basketReclaimFixture(t)
			p.Signals = PrecomputeSignals(s, stocks, p)
			if p.Signals.InputError != "" {
				t.Fatal(p.Signals.InputError)
			}
			m := p.Signals.Decisions["A"][24].Reclaim
			switch name {
			case "unhashed_sma":
				m.SMA++
			case "future_setup":
				m.SetupAt = p.Signals.Decisions["A"][24].At.Add(5 * time.Minute)
			case "previous_day":
				m.SetupAt = m.SetupAt.AddDate(0, 0, -1)
			case "age_mismatch":
				m.SetupAgeBars--
			case "active_consumed":
				m.Active = true
			case "invalid_state":
				m.State = "approved"
			case "warm_sma":
				p.Signals.Decisions["A"][0].Reclaim.SMA = 1
			case "negative_sma":
				m.PreviousSMA = -1
			case "expired_active":
				m.Active, m.State, m.SetupMaxBars = true, "active", 11
			}
			if name != "unhashed_sma" {
				p.Signals.Binding.DecisionID, _ = sessionDecisionID(p.Signals.Decisions)
			}
			r := RunBasket(s, stocks, p)
			if r.Full.InputError == "" || r.Dates != 0 || r.EntryExecution.Filled != 0 || r.Cash != p.Initial {
				t.Fatal("invalid journal reached simulation", r.Full.InputError)
			}
		})
	}
}

func TestBasketReclaimConfigurationAndVersionCannotReuseCache(t *testing.T) {
	for _, name := range []string{"sma", "expiry", "cost", "vw1"} {
		t.Run(name, func(t *testing.T) {
			s, stocks, p := basketReclaimFixture(t)
			p.Signals = PrecomputeSignals(s, stocks, p)
			cfg := sessionstrategy.DefaultVWAPReclaimConfig()
			var other sessionstrategy.Evaluator
			switch name {
			case "sma":
				cfg.SMABars++
			case "expiry":
				cfg.SetupMaxBars++
			case "cost":
				cfg.Reversion.EstimatedRoundTripCostPct *= 2
			case "vw1":
				other, _ = sessionstrategy.NewVWAPReversion(cfg.Reversion)
			}
			if other == nil {
				other, _ = sessionstrategy.NewVWAPReclaim(cfg)
			}
			r := RunBasket(other, stocks, p)
			if r.Full.InputError == "" || r.Dates != 0 || r.EntryExecution.Filled != 0 {
				t.Fatal("cache reused across different strategy definition", r.Full.InputError)
			}
		})
	}
}

func TestBasketReclaimCompatibilityAndExecutionLimitsRemainIndependent(t *testing.T) {
	s, stocks, p := basketReclaimFixture(t)
	warn := func(a *BasketCompatibility, code string) bool {
		for _, issue := range a.Issues {
			if issue.Code == code {
				return true
			}
		}
		return false
	}
	before := p
	if a := AssessBasketCompatibility(s, p); a.Blocked || warn(a, "countertrend_long_with_sma_direction_gate") || !reflect.DeepEqual(p, before) {
		t.Fatal("matching crossover altered limits or got contradictory SMA warning", a)
	}
	p.TrendBars = 19
	if a := AssessBasketCompatibility(s, p); !warn(a, "countertrend_long_with_sma_direction_gate") {
		t.Fatal("mismatched engine SMA was not flagged", a)
	}
	p.TrendBars = 20
	p.VWAPFilter, p.MomentumGate, p.AvoidSideways, p.RVOLMin = true, true, true, 1
	a := AssessBasketCompatibility(s, p)
	for _, code := range []string{"countertrend_long_with_vwap_direction_gate", "countertrend_long_with_momentum_gate", "nontrending_entry_with_sideways_veto", "strategy_and_engine_rvol_definitions_differ"} {
		if !warn(a, code) {
			t.Fatal("unrelated engine gate warning disappeared", code, a)
		}
	}
	for _, name := range []string{"short", "leverage", "risk_leverage", "profit_floor", "unbounded_hold"} {
		t.Run(name, func(t *testing.T) {
			q := before
			switch name {
			case "short":
				q.Short = true
			case "leverage":
				q.Leverage = 1
			case "risk_leverage":
				q.Risk.ShortLeverage = 1
			case "profit_floor":
				q.MinExitProfit = .01
			case "unbounded_hold":
				q.MaxHoldBars = 0
			}
			cache, r := PrecomputeSignals(s, stocks, q), RunBasket(s, stocks, q)
			if cache.InputError == "" || r.Full.InputError == "" || r.Dates != 0 || r.Cash != q.Initial || r.EntryExecution.Filled != 0 {
				t.Fatal("strategy bypassed independent execution requirement", cache.InputError, r.Full.InputError)
			}
		})
	}
}

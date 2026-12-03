package backtest

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/moex"
)

func profitPolicyFixture(mode string, prices []float64) ([]BasketStock, BasketParams) {
	p := entryCausalParams()
	p.EntryJournal, p.IntraBarStopTake = true, true
	p.MinStopPct = .1
	p.Risk.MaxDailyLoss, p.Risk.MaxDrawdown = .25, .5
	p.MaxPositions = 1
	p.TakeProfit, p.ManageWinners, p.ScaleOut = false, false, false
	p.ManageWinPct, p.ScaleFirst = .1, .5
	start := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	var cs []moex.Candle
	for i, price := range prices {
		c := entryCausalCandle(start.Add(time.Duration(i)*time.Minute), price, price)
		c.Volume = 10000
		cs = append(cs, c)
	}
	stock := BasketStock{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}
	if mode == "window" {
		p.Liquidity = &BasketLiquidity{Participation: .1, Availability: 1}
	}
	if mode == "dual" {
		var fine []moex.Candle
		for i, price := range prices {
			for j := 0; j < 5; j++ {
				c := entryCausalCandle(start.Add(time.Duration(i*5+j)*time.Minute), price, price)
				c.Volume = 10000
				fine = append(fine, c)
			}
		}
		stock = clockStock("A", fine)
		p.Liquidity = &BasketLiquidity{Participation: .1, Availability: 1, ParticipationWindowMinutes: 5, ExecutionIntervalMinutes: 1, EntryTTLMinutes: 5}
	}
	return []BasketStock{stock}, p
}

func profitPolicyRun(t *testing.T, mode, scenario string, stocks []BasketStock, p BasketParams) *BasketResult {
	t.Helper()
	r := RunBasket(entryOnceCausal{}, stocks, p)
	if r.Full.InputError != "" {
		t.Fatal(r.Full.InputError)
	}
	if math.Abs(r.Accounting.ReconciliationResidual) > 1e-8 {
		t.Fatal("ledger mismatch", r.Accounting)
	}
	raw, e := json.Marshal(map[string]interface{}{"Mode": mode, "Scenario": scenario, "Stocks": stocks, "Parameters": p, "Result": r})
	if e != nil {
		t.Fatal(e)
	}
	t.Log("TP1_EVIDENCE=" + string(raw))
	return r
}

func TestBasketProfitPolicyDisabledKeepsPositionAcrossTarget(t *testing.T) {
	for _, mode := range []string{"legacy", "window", "dual"} {
		t.Run(mode, func(t *testing.T) {
			s, p := profitPolicyFixture(mode, []float64{100, 100, 130, 130, 130, 130})
			r := profitPolicyRun(t, mode, "disabled", s, p)
			if len(r.Positions) != 1 || len(r.Trades) != 0 || len(exitFilled(r)) != 0 || r.Cash != 9000 || r.Full.Capital != 10300 {
				t.Fatalf("disabled target sold or lost hand balances: cash=%v equity=%v positions=%v exits=%v", r.Cash, r.Full.Capital, r.Positions, exitFilled(r))
			}
		})
	}
}

func TestBasketProfitPolicyFixedTargetStillExecutes(t *testing.T) {
	for _, mode := range []string{"legacy", "window", "dual"} {
		t.Run(mode, func(t *testing.T) {
			s, p := profitPolicyFixture(mode, []float64{100, 100, 130, 130, 130, 130})
			p.TakeProfit = true
			r := profitPolicyRun(t, mode, "fixed", s, p)
			fills := exitFilled(r)
			want := 10300.
			if mode == "legacy" {
				want = 10200
			}
			if len(r.Positions) != 0 || len(r.Trades) != 1 || len(fills) != 1 || r.Cash != want {
				t.Fatalf("fixed target changed: cash=%v trades=%v exits=%v", r.Cash, len(r.Trades), fills)
			}
		})
	}
}

func TestBasketProfitPolicyManagedWinnerWaitsForPullback(t *testing.T) {
	for _, mode := range []string{"legacy", "window", "dual"} {
		t.Run(mode, func(t *testing.T) {
			s, p := profitPolicyFixture(mode, []float64{100, 100, 130, 140, 125, 124, 124})
			p.TakeProfit, p.ManageWinners = true, true
			r := profitPolicyRun(t, mode, "managed", s, p)
			fills := exitFilled(r)
			if len(fills) != 1 || fills[0].Reason != "winner_pullback" || fills[0].Price != 124 || r.Cash != 10240 || len(r.Positions) != 0 {
				t.Fatalf("managed winner was cut at fixed target: cash=%v exits=%v", r.Cash, fills)
			}
		})
	}
}

func TestBasketProfitPolicyScaleOutThenWinnerPullback(t *testing.T) {
	for _, mode := range []string{"legacy", "window", "dual"} {
		t.Run(mode, func(t *testing.T) {
			s, p := profitPolicyFixture(mode, []float64{100, 100, 130, 140, 125, 124, 124})
			p.TakeProfit, p.ManageWinners, p.ScaleOut = true, true, true
			r := profitPolicyRun(t, mode, "scale_managed", s, p)
			fills := exitFilled(r)
			if len(fills) != 2 || fills[0].Reason != "profit_scale_out" || fills[0].Shares != 5 || fills[0].Price != 140 || fills[1].Reason != "winner_pullback" || fills[1].Shares != 5 || fills[1].Price != 124 || r.Cash != 10320 {
				t.Fatalf("partial/managed exit overridden: cash=%v exits=%v", r.Cash, fills)
			}
		})
	}
}

func TestBasketProfitPolicyScaleWithoutManagement(t *testing.T) {
	for _, mode := range []string{"legacy", "window", "dual"} {
		t.Run(mode, func(t *testing.T) {
			s, p := profitPolicyFixture(mode, []float64{100, 100, 130, 140, 125, 124, 124})
			p.TakeProfit, p.ScaleOut = true, true
			r := profitPolicyRun(t, mode, "scale_fixed", s, p)
			fills := exitFilled(r)
			if len(fills) != 2 || fills[0].Reason != "profit_scale_out" || fills[0].Shares != 5 || fills[0].Price != 140 || fills[1].Reason != "profit_target" || fills[1].Shares != 5 || fills[1].Price != 125 || r.Cash != 10325 {
				t.Fatalf("scale flag ignored: cash=%v exits=%v", r.Cash, fills)
			}
		})
	}
}

func TestBasketProfitPolicyStopKeepsPriorityWhenTargetDisabled(t *testing.T) {
	for _, mode := range []string{"legacy", "window", "dual"} {
		t.Run(mode, func(t *testing.T) {
			s, p := profitPolicyFixture(mode, []float64{100, 100, 100, 100})
			p.ManageWinners, p.ScaleOut = true, true
			if mode == "dual" {
				for j := 10; j < 15; j++ {
					s[0].ExecutionCandles[j].High, s[0].ExecutionCandles[j].Low, s[0].ExecutionCandles[j].Close = 130, 80, 125
				}
				s[0].Candles = clockStock("A", s[0].ExecutionCandles).Candles
			} else {
				s[0].Candles[2].High, s[0].Candles[2].Low, s[0].Candles[2].Close = 130, 80, 125
			}
			r := profitPolicyRun(t, mode, "stop_disabled_target", s, p)
			fills := exitFilled(r)
			want := 9800.
			if mode == "legacy" {
				want = 9900
			}
			if len(fills) != 1 || len(r.Positions) != 0 || r.Cash != want || fills[0].Reason != "standing_intrabar_stop" {
				t.Fatalf("profit flags disabled or overtook stop: cash=%v exits=%v", r.Cash, fills)
			}
		})
	}
}

func TestBasketProfitPolicyManagedFeesByHand(t *testing.T) {
	for _, mode := range []string{"legacy", "window", "dual"} {
		t.Run(mode, func(t *testing.T) {
			s, p := profitPolicyFixture(mode, []float64{100, 100, 130, 140, 125, 124, 124})
			p.TakeProfit, p.ManageWinners, p.ScaleOut = true, true, true
			p.Cost = execution.CostModel{CommissionPct: .001}
			r := profitPolicyRun(t, mode, "scale_fees", s, p)
			// Buy1000+1; sell700-.7 and620-.62 => net317.68.
			if math.Abs(r.Cash-10317.68) > 1e-8 || math.Abs(r.Accounting.PaidCommission-2.32) > 1e-10 || len(r.Trades) != 1 {
				t.Fatalf("two-sided partial fees wrong: cash=%v fees=%v", r.Cash, r.Accounting.PaidCommission)
			}
		})
	}
}

func TestBasketProfitPolicyDisabledStillClosesAtScheduledTime(t *testing.T) {
	s, p := profitPolicyFixture("dual", []float64{100, 100, 130, 140, 125, 124, 123, 123})
	p.Intraday = true
	p.IntradayEntryCutoffMin = 740
	p.IntradayExitMin, p.IntradayProfitExitMin = 735, 735
	r := profitPolicyRun(t, "dual", "scheduled_disabled_target", s, p)
	fills := exitFilled(r)
	if len(fills) != 1 || fills[0].Reason != "scheduled_intraday_open_exit" || r.Cash != 10230 || len(r.Positions) != 0 || r.ExitExecution.OvernightCarryViolations != 0 {
		t.Fatalf("profit flag disabled scheduled exit: cash=%v exits=%v", r.Cash, fills)
	}
}

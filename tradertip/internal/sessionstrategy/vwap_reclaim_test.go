package sessionstrategy

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

// Synthetic prices test the state machine and arithmetic, never profitability.
func reclaimFixture(t *testing.T) (*VWAPReclaim, []moex.Candle) {
	t.Helper()
	s, err := NewVWAPReclaim(DefaultVWAPReclaimConfig())
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 11, 4, 10, 0, 0, 0, moscow)
	var cs []moex.Candle
	for i := 0; i < 27; i++ {
		price, volume := 102., 40000
		if i < 12 {
			if i%2 == 1 {
				price = 100
			}
		} else {
			volume = 20000
			price = 97.6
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
	return s, cs
}

func TestVWAPReclaimHandSMAWeightedMomentsAndClosedClock(t *testing.T) {
	s, cs := reclaimFixture(t)
	d := s.EvaluateClosed(cs[:25], 5)
	// Current20:706+1177.1+99.2; previous20:808+1177.1.
	if d.Signal != strategy.Buy || d.Reason != "reclaim_sma_rebound_confirmed" || d.Score != 1 || d.Reclaim == nil || d.Reversion == nil ||
		math.Abs(d.Reclaim.SMA-99.115) > 1e-11 || math.Abs(d.Reclaim.PreviousSMA-99.255) > 1e-11 ||
		math.Abs(d.VWAPProxy-100.0063063063063) > 1e-10 || math.Abs(d.Reversion.EfficiencyRatio-.056) > 1e-11 ||
		math.Abs(d.Reversion.PriorMeanTurnover-1962000) > 1e-7 || d.RelativeVolume != 1 ||
		d.Reclaim.SetupAgeBars != 12 || d.Reclaim.Active || d.Reclaim.State != "consumed" ||
		!d.Reclaim.SetupAt.Equal(cs[12].Begin.Add(5*time.Minute)) || !d.At.Equal(cs[24].Begin.Add(5*time.Minute)) ||
		d.SourceBars != 25 || d.SessionDay != "2026-11-04" {
		t.Fatal("manual reclaim observation differs", d, d.Reclaim, d.Reversion)
	}
	var trace []Decision
	for i := range cs {
		trace = append(trace, s.EvaluateClosed(cs[:i+1], 5))
	}
	raw, err := json.Marshal(map[string]interface{}{"Candles": cs, "Config": s.config, "Decisions": trace})
	if err != nil {
		t.Fatal(err)
	}
	t.Log("VW3_SIGNALS=" + string(raw))
}

func TestVWAPReclaimSetupDoesNotBuyRefreshOrSurviveExpiry(t *testing.T) {
	s, cs := reclaimFixture(t)
	for i := 12; i < 24; i++ {
		d := s.EvaluateClosed(cs[:i+1], 5)
		if d.Signal == strategy.Buy || d.Reclaim == nil || !d.Reclaim.Active || d.Reclaim.SetupAgeBars != i-12 ||
			!d.Reclaim.SetupAt.Equal(cs[12].Begin.Add(5*time.Minute)) {
			t.Fatal("setup bought early or its clock was refreshed", i, d, d.Reclaim)
		}
	}
	// Delay the first actual SMA crossover to age13. It must not use age12's
	// setup or extend it merely because prices remain below the entry level.
	cs[24].Open, cs[24].High, cs[24].Low, cs[24].Close = 97.6, 97.65, 97.55, 97.6
	cs[25].Open, cs[25].High, cs[25].Low, cs[25].Close = 99, 99.25, 98.95, 99.2
	d := s.EvaluateClosed(cs[:26], 5)
	if d.Signal != strategy.Hold || d.Reason != "reclaim_setup_expired" || d.Reclaim == nil || d.Reclaim.Active ||
		d.Reclaim.State != "expired" || d.Reclaim.SetupAgeBars != 13 {
		t.Fatal("expired setup became an entry", d, d.Reclaim)
	}
}

func TestVWAPReclaimRequiresActualCrossoverAndOwnBullishBar(t *testing.T) {
	for _, name := range []string{"below_sma", "doji", "already_above"} {
		t.Run(name, func(t *testing.T) {
			s, cs := reclaimFixture(t)
			switch name {
			case "below_sma":
				cs[24].Open, cs[24].High, cs[24].Low, cs[24].Close = 98.7, 99.05, 98.65, 99
			case "doji":
				cs[24].Open = cs[24].Close
			case "already_above":
				cs[23].Open, cs[23].High, cs[23].Low, cs[23].Close = 99.5, 99.55, 99.45, 99.5
				cs[24].Open, cs[24].High, cs[24].Low, cs[24].Close = 99.55, 99.7, 99.5, 99.65
			}
			if d := s.EvaluateClosed(cs[:25], 5); d.Signal != strategy.Hold || d.Reason != "reclaim_cross_unconfirmed" {
				t.Fatal("rebound without required crossover became BUY", d, d.Reclaim)
			}
		})
	}
}

func TestVWAPReclaimLiquidityTrendAnomalyAndCostVeto(t *testing.T) {
	for _, name := range []string{"liquidity", "relative_volume", "trend", "anomaly", "costs"} {
		t.Run(name, func(t *testing.T) {
			s, cs := reclaimFixture(t)
			cfg, want := s.config, ""
			switch name {
			case "liquidity":
				for i := range cs {
					cs[i].Volume /= 100
				}
				want = "reclaim_liquidity_unconfirmed"
			case "relative_volume":
				cs[24].Volume = 1000
				want = "reclaim_liquidity_unconfirmed"
			case "trend":
				cfg.Reversion.MaxEfficiencyRatio = .01
				want = "reclaim_trending_regime"
			case "anomaly":
				cs[24].High = 103
				want = "reclaim_anomalous_move"
			case "costs":
				cfg.Reversion.EstimatedRoundTripCostPct = .02
				want = "reclaim_cost_room_insufficient"
			}
			s, _ = NewVWAPReclaim(cfg)
			if d := s.EvaluateClosed(cs[:25], 5); d.Signal != strategy.Hold || d.Reason != want {
				t.Fatal("independent entry veto bypassed", d, d.Reversion, d.Reclaim)
			}
		})
	}
}

func TestVWAPReclaimTargetAndAnomalyCancelSetup(t *testing.T) {
	for _, name := range []string{"target", "anomaly"} {
		t.Run(name, func(t *testing.T) {
			s, cs := reclaimFixture(t)
			want, signal := "cancelled_anomaly", strategy.Hold
			if name == "target" {
				cs[13].Open, cs[13].High, cs[13].Low, cs[13].Close = 101, 101.05, 100.95, 101
				want, signal = "cancelled_target", strategy.Sell
			} else {
				cs[13].High = 104
			}
			d := s.EvaluateClosed(cs[:14], 5)
			if d.Signal != signal || d.Reclaim == nil || d.Reclaim.Active || d.Reclaim.State != want || d.Reclaim.SetupAgeBars != 1 {
				t.Fatal("setup survived cancellation", d, d.Reclaim)
			}
		})
	}
}

func TestVWAPReclaimOneBuyAndExitIndependentOfEntryCutoff(t *testing.T) {
	s, cs := reclaimFixture(t)
	buys := 0
	for i := range cs {
		if s.EvaluateClosed(cs[:i+1], 5).Signal == strategy.Buy {
			buys++
		}
	}
	if buys != 1 {
		t.Fatal("qualified signal not limited to one per session", buys)
	}
	if d := s.EvaluateClosed(cs[:26], 5); d.Signal != strategy.Sell || d.Reason != "reclaim_target_reached" {
		t.Fatal("return to VWAP did not request reduction", d)
	}
	cfg := s.config
	cfg.Reversion.LastEntryMinute = 660
	s, _ = NewVWAPReclaim(cfg)
	if d := s.EvaluateClosed(cs[:25], 5); d.Signal != strategy.Hold || d.Reason != "reclaim_outside_entry_window" {
		t.Fatal("late entry escaped cutoff", d)
	}
	if d := s.EvaluateClosed(cs[:26], 5); d.Signal != strategy.Sell {
		t.Fatal("entry cutoff blocked target exit", d)
	}
}

func TestVWAPReclaimInvalidHistoryAndNewSessionCannotCarrySetup(t *testing.T) {
	for _, name := range []string{"missing_open", "gap", "duplicate", "zero_volume", "nan", "bad_ohlc", "new_day"} {
		t.Run(name, func(t *testing.T) {
			s, cs := reclaimFixture(t)
			cs = cs[:25]
			want := "reclaim_invalid_or_illiquid_bar"
			switch name {
			case "missing_open":
				cs = cs[1:]
				want = "reclaim_opening_history_missing"
			case "gap":
				cs = append(cs[:13:13], cs[14:]...)
				want = "reclaim_session_gap_or_disorder"
			case "duplicate":
				cs[13].Begin = cs[12].Begin
				want = "reclaim_session_gap_or_disorder"
			case "zero_volume":
				cs[13].Volume = 0
			case "nan":
				cs[13].High = math.NaN()
			case "bad_ohlc":
				cs[13].Low = cs[13].High + 1
			case "new_day":
				next := cs[0]
				next.Begin = next.Begin.AddDate(0, 0, 1)
				cs = append(cs, next)
				want = "reclaim_history_warming"
			}
			d := s.EvaluateClosed(cs, 5)
			if d.Signal != strategy.Hold || d.Reason != want || (name == "new_day" && (d.Reclaim == nil || d.Reclaim.Active || !d.Reclaim.SetupAt.IsZero())) {
				t.Fatal("invalid prefix or prior day supplied setup", d, d.Reclaim)
			}
		})
	}
}

func TestVWAPReclaimFutureCallsTimezoneAndInputsRemainIndependent(t *testing.T) {
	s, cs := reclaimFixture(t)
	before := append([]moex.Candle(nil), cs...)
	want := s.EvaluateClosed(cs[:25], 5)
	prior := append([]moex.Candle(nil), cs...)
	for i := range prior {
		prior[i].Begin = prior[i].Begin.AddDate(0, 0, -1)
		prior[i].Volume *= 10
	}
	if d := s.EvaluateClosed(append(prior, cs[:25]...), 5); !reflect.DeepEqual(d, want) {
		t.Fatal("prior-day history changed today's decision", d, want)
	}
	s.EvaluateClosed(cs, 5)
	if !reflect.DeepEqual(cs, before) {
		t.Fatal("evaluator mutated caller candles")
	}
	for i := 25; i < len(cs); i++ {
		cs[i].Open, cs[i].High, cs[i].Low, cs[i].Close = 200, 300, 100, 250
	}
	s.EvaluateClosed(cs, 5)
	for i := range cs {
		cs[i].Begin = cs[i].Begin.UTC()
	}
	if d := s.EvaluateClosed(cs[:25], 5); !reflect.DeepEqual(d, want) {
		t.Fatal("future evaluation or timezone representation changed prefix", d, want)
	}
}

func TestVWAPReclaimConfigurationIsCopiedValidatedAndResearchOnly(t *testing.T) {
	s, cs := reclaimFixture(t)
	before, _ := s.ResearchDefinition()
	cfg := DefaultVWAPReclaimConfig()
	other, _ := NewVWAPReclaim(cfg)
	cfg.SMABars = 10
	cfg.Reversion.EstimatedRoundTripCostPct = .02
	after, _ := other.ResearchDefinition()
	if string(before) != string(after) {
		t.Fatal("strategy retained mutable config")
	}
	for _, mutate := range []func(*VWAPReclaimConfig){
		func(c *VWAPReclaimConfig) { c.SMABars = 1 },
		func(c *VWAPReclaimConfig) { c.SMABars = 241 },
		func(c *VWAPReclaimConfig) { c.SetupMaxBars = 0 },
		func(c *VWAPReclaimConfig) { c.SetupMaxBars = 121 },
		func(c *VWAPReclaimConfig) { c.Reversion.EstimatedRoundTripCostPct = 0 },
		func(c *VWAPReclaimConfig) { c.Reversion.EntrySigma = math.NaN() },
	} {
		c := DefaultVWAPReclaimConfig()
		mutate(&c)
		if _, err := NewVWAPReclaim(c); err == nil {
			t.Fatal("invalid configuration accepted", c)
		}
	}
	var absent *VWAPReclaim
	if _, err := absent.ResearchDefinition(); err == nil || absent.EvaluateClosed(cs[:25], 5).Signal != strategy.Hold {
		t.Fatal("nil strategy admitted trading")
	}
	for _, interval := range []int{0, 7, 60} {
		if d := s.EvaluateClosed(cs[:25], interval); d.Reason != "reclaim_interval_unsupported" || d.Signal != strategy.Hold {
			t.Fatal("unsupported source interval admitted", interval, d)
		}
	}
	for _, interval := range []int{1, 5, 10, 15} {
		if d := s.EvaluateClosed(cs[:1], interval); d.Reason == "reclaim_interval_unsupported" {
			t.Fatal("declared interval unavailable", interval)
		}
	}
	req := s.ResearchRequirements()
	if !req.CashLongOnly || !req.ExitWithoutProfitFloor || !req.RequireHoldingLimit || s.ResearchAdmissionProfile().LongSMAReclaimBars != 20 {
		t.Fatal("research execution contract missing", req)
	}
}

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

func vwapFixture(t *testing.T) (*VWAPReversion, []moex.Candle) {
	t.Helper()
	s, e := NewVWAPReversion(DefaultVWAPReversionConfig())
	if e != nil {
		t.Fatal(e)
	}
	at := time.Date(2026, 11, 4, 10, 0, 0, 0, moscow)
	prices := []float64{100, 101, 99, 101, 99, 101, 99, 101, 99, 101, 99, 98, 98.5, 99, 100, 100.2}
	cs := make([]moex.Candle, len(prices))
	for i, p := range prices {
		cs[i] = moex.Candle{Begin: at.Add(time.Duration(i) * 5 * time.Minute), Open: p, High: p + .1, Low: p - .1, Close: p, Volume: 20000}
	}
	cs[12].Open, cs[12].High, cs[12].Low = 98.2, 98.6, 98.1
	return s, cs
}

func TestVWAPHandWeightedMomentsLiquidityAndClosedClock(t *testing.T) {
	s, cs := vwapFixture(t)
	d := s.EvaluateClosed(cs[:13], 5)
	mean := 1296.4 / 13
	sigma := math.Sqrt(129296.56/13 - mean*mean)
	if d.Signal != strategy.Buy || d.Score != 1 || d.Reason != "vwap_rebound_confirmed" || d.SourceBars != 13 || d.Reversion == nil ||
		math.Abs(d.VWAPProxy-mean) > 1e-12 || math.Abs(d.Reversion.Sigma-sigma) > 1e-10 ||
		math.Abs(d.Reversion.DeviationSigma-(98.5-mean)/sigma) > 1e-10 ||
		math.Abs(d.Reversion.EfficiencyRatio-3./41) > 1e-12 || d.Reversion.PriorMeanTurnover != 1990000 || d.RelativeVolume != 1 ||
		!d.At.Equal(cs[12].Begin.Add(5*time.Minute)) || d.SessionDay != "2026-11-04" {
		t.Fatal("manual VWAP observation mismatch", d, d.Reversion)
	}
	var trace []Decision
	for i := range cs {
		trace = append(trace, s.EvaluateClosed(cs[:i+1], 5))
	}
	b, e := json.Marshal(map[string]interface{}{"Candles": cs, "Config": s.config, "Decisions": trace})
	if e != nil {
		t.Fatal(e)
	}
	t.Log("VW1_SIGNALS=" + string(b))
}

func TestVWAPConfirmedReboundIsNotEveryFallingPrice(t *testing.T) {
	s, cs := vwapFixture(t)
	if d := s.EvaluateClosed(cs[:12], 5); d.Signal == strategy.Buy {
		t.Fatal("bought the falling bar before confirmation", d)
	}
	cs[12].Open = cs[12].Close
	if d := s.EvaluateClosed(cs[:13], 5); d.Signal != strategy.Hold || d.Reason != "vwap_rebound_unconfirmed" {
		t.Fatal("doji became a confirmed rebound", d)
	}
}

func TestVWAPTrendLiquidityAnomalyAndCostsRefuseEntry(t *testing.T) {
	for _, name := range []string{"trend", "liquidity", "relative_volume", "anomaly", "costs"} {
		t.Run(name, func(t *testing.T) {
			s, cs := vwapFixture(t)
			want := ""
			switch name {
			case "trend":
				for i := 0; i < 13; i++ {
					p := 102.5 - float64(i)*.3
					if i == 12 {
						p = 99.3
					}
					cs[i].Open, cs[i].High, cs[i].Low, cs[i].Close = p-.02, p+.1, p-.1, p
				}
				want = "vwap_trending_regime"
			case "liquidity":
				for i := range cs {
					cs[i].Volume = 100
				}
				want = "vwap_liquidity_unconfirmed"
			case "relative_volume":
				cs[12].Volume = 1000
				want = "vwap_liquidity_unconfirmed"
			case "anomaly":
				cs[12].High = 103
				want = "vwap_anomalous_move"
			case "costs":
				c := s.config
				c.EstimatedRoundTripCostPct = .02
				s, _ = NewVWAPReversion(c)
				want = "vwap_cost_room_insufficient"
			}
			if d := s.EvaluateClosed(cs[:13], 5); d.Signal != strategy.Hold || d.Reason != want {
				t.Fatal("economic or regime gate was bypassed", d, d.Reversion)
			}
		})
	}
}

func TestVWAPOneBuyPerDayAndTargetExitSurvivesEntryCutoff(t *testing.T) {
	s, cs := vwapFixture(t)
	if d := s.EvaluateClosed(cs[:14], 5); d.Signal != strategy.Hold || d.Reason != "vwap_already_signalled" {
		t.Fatal("unchanged setup emitted repeated entry", d)
	}
	if d := s.EvaluateClosed(cs[:15], 5); d.Signal != strategy.Sell || d.Score != -1 || d.Reason != "vwap_target_reached" {
		t.Fatal("closed return to VWAP did not request exit", d)
	}
	c := s.config
	c.LastEntryMinute = 660
	other, _ := NewVWAPReversion(c)
	if d := other.EvaluateClosed(cs[:15], 5); d.Signal != strategy.Sell {
		t.Fatal("entry cutoff prevented risk reduction", d)
	}
	if d := other.EvaluateClosed(cs[:13], 5); d.Signal != strategy.Hold || d.Reason != "vwap_outside_entry_window" {
		t.Fatal("late buy passed the cutoff", d)
	}
}

func TestVWAPIncompleteInvalidAndDisorderedHistoryNeverBuys(t *testing.T) {
	for _, name := range []string{"missing_open", "gap", "duplicate", "zero_volume", "nan", "bad_ohlc"} {
		t.Run(name, func(t *testing.T) {
			s, cs := vwapFixture(t)
			cs = cs[:13]
			want := "vwap_invalid_or_illiquid_bar"
			switch name {
			case "missing_open":
				cs = cs[1:]
				want = "vwap_opening_history_missing"
			case "gap":
				cs = append(cs[:5:5], cs[6:]...)
				want = "vwap_session_gap_or_disorder"
			case "duplicate":
				cs[4].Begin = cs[3].Begin
				want = "vwap_session_gap_or_disorder"
			case "zero_volume":
				cs[5].Volume = 0
			case "nan":
				cs[5].High = math.NaN()
			case "bad_ohlc":
				cs[5].Low = cs[5].High + 1
			}
			if d := s.EvaluateClosed(cs, 5); d.Signal != strategy.Hold || d.Reason != want {
				t.Fatal("invalid history created an entry", d)
			}
		})
	}
}

func TestVWAPFutureSuffixTimezoneAndPriorDayDoNotChangeClosedPrefix(t *testing.T) {
	s, cs := vwapFixture(t)
	prior := append([]moex.Candle(nil), cs...)
	for i := range prior {
		prior[i].Begin = prior[i].Begin.AddDate(0, 0, -1)
		prior[i].Volume *= 10
	}
	want := s.EvaluateClosed(cs[:13], 5)
	if d := s.EvaluateClosed(append(prior, cs[:13]...), 5); !reflect.DeepEqual(d, want) {
		t.Fatal("previous session changed today's VWAP", d, want)
	}
	for i := 13; i < len(cs); i++ {
		cs[i].Open, cs[i].High, cs[i].Low, cs[i].Close, cs[i].Volume = 200, 300, 100, 250, 9000000
	}
	s.EvaluateClosed(cs, 5)
	for i := range cs {
		cs[i].Begin = cs[i].Begin.UTC()
	}
	if d := s.EvaluateClosed(cs[:13], 5); !reflect.DeepEqual(d, want) {
		t.Fatal("future call or UTC representation changed a closed decision", d, want)
	}
}

func TestVWAPConfigurationIsValidatedCopiedAndResearchOnly(t *testing.T) {
	s, cs := vwapFixture(t)
	before, _ := s.ResearchDefinition()
	c := DefaultVWAPReversionConfig()
	other, _ := NewVWAPReversion(c)
	c.EstimatedRoundTripCostPct = .02
	after, _ := other.ResearchDefinition()
	if string(before) != string(after) {
		t.Fatal("caller configuration was not copied")
	}
	for _, mutate := range []func(*VWAPReversionConfig){
		func(c *VWAPReversionConfig) { c.EstimatedRoundTripCostPct = 0 },
		func(c *VWAPReversionConfig) { c.CostMargin = .5 },
		func(c *VWAPReversionConfig) { c.EntrySigma = math.NaN() },
		func(c *VWAPReversionConfig) { c.MaxEfficiencyRatio = 1.1 },
		func(c *VWAPReversionConfig) { c.SessionStartMinute = 1440 },
		func(c *VWAPReversionConfig) { c.VolumeLookbackBars = 0 },
	} {
		c := DefaultVWAPReversionConfig()
		mutate(&c)
		if _, e := NewVWAPReversion(c); e == nil {
			t.Fatal("invalid research configuration accepted", c)
		}
	}
	var absent *VWAPReversion
	if _, e := absent.ResearchDefinition(); e == nil || absent.EvaluateClosed(cs[:13], 5).Signal != strategy.Hold {
		t.Fatal("nil strategy admitted a trade")
	}
	for _, interval := range []int{0, 7, 60} {
		if d := s.EvaluateClosed(cs[:13], interval); d.Signal != strategy.Hold || d.Reason != "vwap_interval_unsupported" {
			t.Fatal("unsupported interval admitted", interval, d)
		}
	}
	for _, interval := range []int{1, 5, 10, 15} {
		if d := s.EvaluateClosed(cs[:1], interval); d.Reason == "vwap_interval_unsupported" {
			t.Fatal("declared interval unavailable", interval)
		}
	}
}

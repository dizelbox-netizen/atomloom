package sessionstrategy

import (
	"bytes"
	"math"
	"testing"

	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

func TestVWAPObservedTurnoverHandCalculation(t *testing.T) {
	legacy, cs := vwapFixture(t)
	cfg := legacy.config
	cfg.ObservedTurnoverCurrency = "RUB"
	cfg.MinPriorMeanTurnover = 1_989_000
	observed, err := NewVWAPReversion(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for i := range cs {
		cs[i].TradedValue = cs[i].Low * float64(cs[i].Volume)
	}
	cs[12].Volume, cs[12].TradedValue = 40_000, 98.1*40_000
	got := observed.EvaluateClosed(cs[:13], 5)
	want := (1196.8*20_000 + 98.1*40_000) / 280_000
	if got.Reversion == nil || math.Abs(got.Reversion.ObservedVWAP-want) > 1e-12 ||
		math.Abs(got.Reversion.PriorMeanTurnover-1_988_000) > 1e-8 ||
		got.VWAPProxy != 0 || got.RelativeVolume != 2 ||
		got.Signal != strategy.Hold || got.Reason != "vwap_liquidity_unconfirmed" {
		t.Fatal("closed cash / shares and prior liquidity differ from the hand calculation", got, got.Reversion)
	}
	cfg.ObservedTurnoverCurrency = ""
	old, _ := NewVWAPReversion(cfg)
	if d := old.EvaluateClosed(cs[:13], 5); d.Signal != strategy.Buy || d.VWAPProxy <= 0 || d.Reversion.ObservedVWAP != 0 {
		t.Fatal("legacy contrast did not buy using the closing-price liquidity proxy", d, d.Reversion)
	}
}

func TestVWAPTurnoverDeclinesBrokenValuesBeforePublishingLevel(t *testing.T) {
	legacy, cs := vwapFixture(t)
	cfg := legacy.config
	cfg.ObservedTurnoverCurrency = "RUB"
	observed, _ := NewVWAPReversion(cfg)
	reclaimCfg := DefaultVWAPReclaimConfig()
	reclaimCfg.Reversion = cfg
	reclaim, _ := NewVWAPReclaim(reclaimCfg)
	for i := range cs {
		cs[i].TradedValue = cs[i].Close * float64(cs[i].Volume)
	}
	for _, tc := range []struct {
		name   string
		change func(*moex.Candle)
		reason string
	}{
		{"missing", func(c *moex.Candle) { c.TradedValue = 0 }, "observed_turnover_missing"},
		{"scaled", func(c *moex.Candle) { c.TradedValue *= 100 }, "observed_turnover_outside_ohlc"},
		{"lots", func(c *moex.Candle) { c.VolumeUnit = moex.VolumeLots }, "observed_turnover_share_volume_invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := append([]moex.Candle(nil), cs...)
			tc.change(&input[12])
			for _, s := range []Evaluator{observed, reclaim} {
				before := s.EvaluateClosed(input[:12], 5)
				after := s.EvaluateClosed(input[:13], 5)
				if before.Reversion == nil || before.Reversion.ObservedVWAP <= 0 ||
					after.Reason != tc.reason || after.Signal != strategy.Hold || after.Reversion != nil {
					t.Fatal("a broken close affected a previous level or admitted a new level", before, after)
				}
			}
		})
	}
}

func TestVWAPTurnoverDefinitionsVersionObservedModeOnly(t *testing.T) {
	legacy, _ := vwapFixture(t)
	before, _ := legacy.ResearchDefinition()
	cfg := legacy.config
	cfg.ObservedTurnoverCurrency = "RUB"
	s, _ := NewVWAPReversion(cfg)
	after, _ := s.ResearchDefinition()
	if !bytes.Contains(before, []byte(`"Schema":"vwap-reversion-long-v1"`)) ||
		bytes.Contains(before, []byte("ObservedTurnoverCurrency")) ||
		!bytes.Contains(after, []byte(`"Schema":"vwap-reversion-long-v2"`)) {
		t.Fatal("research definitions lost mode or legacy identity", string(before), string(after))
	}
	cfg.ObservedTurnoverCurrency = "USD"
	if _, err := NewVWAPReversion(cfg); err == nil {
		t.Fatal("foreign cash treated as RUB")
	}
}

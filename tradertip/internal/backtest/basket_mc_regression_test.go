package backtest

import (
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/proactive"
	"tradertip/internal/strategy"
)

type mcOneCandidate struct{}

func (mcOneCandidate) Signal(prices []float64) (strategy.Signal, string) {
	if len(prices) == 61 {
		return strategy.Buy, "one closed breakout after warmup"
	}
	return strategy.Hold, ""
}

// There are 29 adjacent prior-day increments and 30 current-day increments.
// Missing current-day minute bars leave fewer than 50 usable increments even
// though the price array still has 61 values. No overnight bridge is allowed.
func mcBasketStock(gaps bool) BasketStock {
	s := accountingProactiveStock("A")
	s.Candles = append([]moex.Candle(nil), s.Candles[:30]...)
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	for i := 0; i < 33; i++ {
		minute := i
		if gaps {
			minute = 2 * i
			if i > 30 {
				minute = 60 + i - 30
			}
		}
		price := 100.0
		if i >= 30 {
			price = 102
		}
		s.Candles = append(s.Candles, entryCausalCandle(at.Add(time.Duration(minute)*time.Minute), price, price))
	}
	s.AI = make([]float64, len(s.Candles))
	return s
}

func TestBasketMCRegressionUnknownOrInvalidCannotApproveEntry(t *testing.T) {
	for _, tc := range []struct {
		name                string
		n                   int
		gaps                bool
		wantFills, wantRuns int
		wantReason          string
	}{
		{"disabled control", 0, false, 1, 0, ""},
		{"enabled complete history", 128, false, 1, 1, ""},
		{"negative setting refuses", -1, false, 0, 0, "mc_settings_invalid"},
		{"gaps are not ordinary increments", 128, true, 0, 0, "mc_step_sample_insufficient"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := accountingProactiveCfg(filepath.Join(t.TempDir(), "registry.jsonl"))
			cfg.MCSim, cfg.MCMaxPStop = tc.n, 1
			p := entryCausalParams()
			p.MinStopPct = .05
			p.Proactive = &cfg
			r := RunBasket(mcOneCandidate{}, []BasketStock{mcBasketStock(tc.gaps)}, p)
			if r.Proactive == nil || r.EntryExecution.Filled != tc.wantFills || r.Proactive.MCRun != tc.wantRuns {
				t.Fatalf("MC did not control actual entry: execution=%+v stats=%+v", r.EntryExecution, r.Proactive)
			}
			if tc.wantReason != "" && r.Proactive.Reasons["MC: "+proactive.MCExplanation(tc.wantReason)] != 1 {
				t.Fatalf("actual rejection was not explained: %+v", r.Proactive)
			}
		})
	}
}

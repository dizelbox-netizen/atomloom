package backtest

import (
	"math"
	"testing"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

type mandatoryExitInd struct{}

func (mandatoryExitInd) Signal([]float64) (strategy.Signal, string) { return strategy.Buy, "test" }
func (mandatoryExitInd) Score([]float64) float64                    { return .9 }
func (mandatoryExitInd) Name() string                               { return "test" }

func TestMandatoryExitLegacyVetoCannotDelayBasketStop(t *testing.T) {
	start := time.Date(2026, 11, 3, 12, 0, 0, 0, msk)
	var candles []moex.Candle
	for i := 0; i < 45; i++ {
		price := 100.0
		if i == 40 {
			price = 98.9
		} else if i > 40 {
			price = 97
		}
		candles = append(candles, moex.Candle{Begin: start.Add(time.Duration(i) * time.Minute), Open: price, High: price, Low: price, Close: price, Volume: 100000})
	}
	stocks := []BasketStock{{Ticker: "SBER", Lot: 1, Candles: candles, WarmupBars: 30}}
	rc := risk.DefaultConfig()
	rc.StopPct, rc.TakePct, rc.UseVolStop, rc.MaxPosShare = .01, .03, false, .1
	p := BasketParams{Initial: 10000, MinStopPct: .01, Risk: rc, MinScore: .5}
	control := RunBasket(mandatoryExitInd{}, stocks, p)
	if len(control.Trades) == 0 || control.Trades[0].ExitTime != 41 || math.Abs(control.Full.Capital-9970) > 1e-8 {
		t.Fatalf("invalid positive control: ten shares at 100 observe close=98.9 then execute at next open=97, losing 30: %+v %+v", control.Trades, control.Full)
	}
	p.StopVetoComp, p.StopVetoDepth = .3, .3
	legacy := RunBasket(mandatoryExitInd{}, stocks, p)
	if len(legacy.Trades) == 0 || legacy.Trades[0].ExitTime != control.Trades[0].ExitTime {
		t.Fatalf("legacy veto changed first stop time: legacy=%+v control=%+v", legacy.Trades, control.Trades)
	}
}

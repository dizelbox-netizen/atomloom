package main

import (
	"time"
	"tradertip/internal/trades"
)

// Existing direct-fill fixtures represent synchronous synthetic entries. This
// adapter is test-only: production broker fills cannot manufacture a decision
// from mutable prev fields at execution time.
func (e *Engine) fixtureEntryDecision(ticker string, isBuy bool, price float64, entryStrategy string, entryStrats []float64, at time.Time) *trades.EntryDecision {
	e.gateMu.RLock()
	e.mu.Lock()
	d := trades.EntryDecision{At: at, Ticker: ticker, Buy: isBuy, ReferencePrice: price, Score: meanOf(e.prevInd[ticker]), Ind: append([]float64(nil), e.prevInd[ticker]...), Vol: e.prevVol[ticker], Regime: e.prevRegime[ticker], RVOL: e.prevRvol[ticker], Drop: e.prevDrop[ticker], VWAP: e.prevVwap[ticker], Turnover: e.prevTurnover[ticker], TrendOK: e.prevTrendOK[ticker], HTFOK: e.prevHTFOK[ticker], HTFDown: e.prevHTFDown[ticker], Strategy: entryStrategy, Strats: append([]float64(nil), entryStrats...)}
	if d.Strategy == "" {
		d.Strategy = e.prevStrat[ticker]
	}
	if len(d.Strats) == 0 {
		d.Strats = append([]float64(nil), e.prevStrats[ticker]...)
	}
	if d.VWAP > 0 && e.prevPrice[ticker] > 0 {
		d.VWAPPct = (e.prevPrice[ticker]/d.VWAP - 1) * 100
	}
	if e.prevBreadthOK {
		d.Breadth, d.BreadthKnown = e.prevBreadth, true
	}
	if g := e.gateCtx[ticker]; g != nil && !g.last.IsZero() && !at.Before(g.last) && at.Sub(g.last) <= e.gateWindow() {
		d.GatePeak, d.GateKnife, d.GateWall = g.peak, g.knife, g.wall
	}
	if e.tuneP != nil {
		d.PolicyVersion = e.tuneP.Version()
	}
	e.mu.Unlock()
	e.gateMu.RUnlock()
	snapshot, _ := trades.SealEntryDecision(d)
	return snapshot
}

func (e *Engine) applyFill(ticker string, isBuy bool, shares int, price, commission float64, reason, entryStrategy string, entryStrats []float64, at time.Time, noShortOpen bool) {
	snapshot := e.fixtureEntryDecision(ticker, isBuy, price, entryStrategy, entryStrats, at)
	e.fillMu.Lock()
	defer e.fillMu.Unlock()
	e.applyFillRecordedSerial(ticker, isBuy, shares, price, commission, reason, entryStrategy, entryStrats, at, noShortOpen, "estimated", nil, snapshot)
}

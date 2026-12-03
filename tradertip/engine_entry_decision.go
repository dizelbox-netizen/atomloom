package main

import (
	"time"

	"tradertip/internal/trades"
	"tradertip/internal/tune"
)

// Caller holds gateMu. Capture after model transforms, before decide mutates
// gate counters. Each value owns its vectors and can outlive the cycle.
func (e *Engine) entryDecisionInputs(quotes []Quote, at time.Time, policy *tune.ExecutionSnapshot) map[string]trades.EntryDecision {
	e.mu.Lock()
	breadth, known := e.prevBreadth, e.prevBreadthOK
	e.mu.Unlock()
	out := map[string]trades.EntryDecision{}
	seen := map[string]bool{}
	for _, q := range quotes {
		if seen[q.Ticker] {
			delete(out, q.Ticker)
			continue
		}
		seen[q.Ticker] = true
		if q.Error != "" || q.SanityBad || q.Price <= 0 || q.EntryDataIssue != "" || q.PriceDataIssue != "" {
			continue
		}
		d := trades.EntryDecision{At: at, Ticker: q.Ticker, ReferencePrice: q.Price, Score: q.Score, Vol: q.Volatility, RVOL: q.RVOL, Drop: q.DropPct, VWAP: q.Vwap, Turnover: q.TurnoverPM, TrendOK: q.TrendOK, HTFOK: q.HTFOK, HTFDown: q.HTFDown, Regime: q.Regime, Strategy: q.Strategy, Ind: append([]float64(nil), q.Indicators...), Strats: append([]float64(nil), q.Strats...)}
		d.Market = trades.CopyEntryMarketData(q.EntryMarket)
		d.ExperienceModelID = q.ExperienceModelID
		d.AIRecommendationID = q.aiObservationID
		d.AIForecastID = q.forecastObservationID
		d.AI2ObservationID = q.ai2ObservationID
		e.mu.Lock()
		b, behaviorErr := e.behaviorQuoteEvidenceLocked(q.Ticker, q.BehaviorStateID, at)
		e.mu.Unlock()
		if behaviorErr != nil {
			continue
		}
		d.Behavior = b
		if known {
			d.Breadth, d.BreadthKnown = breadth, true
		}
		if q.Vwap > 0 {
			d.VWAPPct = (q.Price/q.Vwap - 1) * 100
		}
		if policy != nil {
			d.PolicyVersion = policy.Version()
		}
		if gc := e.gateCtx[q.Ticker]; gc != nil && !gc.last.IsZero() && !at.Before(gc.last) && at.Sub(gc.last) <= e.gateWindow() {
			d.GatePeak, d.GateKnife, d.GateWall = gc.peak, gc.knife, gc.wall
		}
		out[q.Ticker] = d
	}
	return out
}

func attachEntryDecisions(acts []Action, pos map[string]int, inputs map[string]trades.EntryDecision) {
	for i := range acts {
		a := &acts[i]
		if !manualEntry(*a, pos[a.Ticker]) {
			continue
		}
		d, ok := inputs[a.Ticker]
		if !ok {
			continue
		}
		d.Buy, d.PolicyID, d.PolicyContextID = a.IsBuy, a.PolicyID, a.PolicyContextID
		if a.Strategy != "" {
			d.Strategy = a.Strategy
		}
		if len(a.Strats) > 0 {
			d.Strats = append([]float64(nil), a.Strats...)
		}
		snapshot, err := trades.SealEntryDecision(d)
		if err == nil {
			a.EntryDecision = snapshot
		}
	}
}

func (e *Engine) recordCycleEntryDecisions(acts []Action, pos map[string]int, inputs map[string]trades.EntryDecision, quotes []Quote) {
	attachEntryDecisions(acts, pos, inputs)
	if e.portfolioProfile == nil {
		return
	}
	byTicker := make(map[string]*Quote, len(quotes))
	for i := range quotes {
		byTicker[quotes[i].Ticker] = &quotes[i]
	}
	observed := make(map[string]struct{})
	ai := make(map[string]entryAIObservation)
	remaining := decisionAuditMaxRecord
	for _, a := range acts {
		input, recorded := inputs[a.Ticker]
		d := a.EntryDecision
		if !recorded || !manualEntry(a, pos[a.Ticker]) || d == nil || !d.At.Equal(input.At) {
			continue
		}
		if d.ExperienceModelID != "" && d.ExperienceModelID == input.ExperienceModelID {
			observed[d.ID] = struct{}{}
		}
		if q := byTicker[a.Ticker]; q != nil && (entryActionAISources(a) != 0 || decisionHasAIReferences(d) || q.AIDriven || q.AIStrongBuy) {
			witness, size, err := captureEntryAIObservation(a, *q, pos[a.Ticker], remaining)
			if err != nil {
				witness.issue = err.Error()
			}
			ai[d.ID] = witness
			remaining -= size
		}
	}
	e.mu.Lock()
	e.experienceDecisions = observed
	e.entryAIObservations = ai
	e.mu.Unlock()
}

// Missing evidence is never rebuilt from the current cycle or fill-time model.
func (lp *ledgerPos) setEntry(_ *Engine, _ string, strategy string, strats []float64, at time.Time, snapshots ...*trades.EntryDecision) {
	lp.entryTime = at
	lp.entryStrat, lp.entryStrats = strategy, append([]float64(nil), strats...)
	lp.entryCaptured = false
	lp.entryDecisionIssue = "missing_entry_decision"
	if len(snapshots) == 0 || snapshots[0] == nil {
		return
	}
	d := trades.CopyEntryDecision(snapshots[0])
	if d.Validate() != nil || d.At.After(at) {
		lp.entryDecisionIssue = "invalid_entry_decision"
		return
	}
	lp.entryDecision = d
	lp.entryPolicyID, lp.entryPolicyContextID = d.PolicyID, d.PolicyContextID
	lp.entryInd, lp.entryStrats = append([]float64(nil), d.Ind...), append([]float64(nil), d.Strats...)
	lp.entryStrat, lp.entryVol, lp.entryRegime = d.Strategy, d.Vol, d.Regime
	lp.entryRvol, lp.entryDrop, lp.entryVwap, lp.entryVwapPct = d.RVOL, d.Drop, d.VWAP, d.VWAPPct
	lp.entryTrendOK, lp.entryHTFOK, lp.entryHTFDown = d.TrendOK, d.HTFOK, d.HTFDown
	lp.entryTurnover, lp.entryBreadth, lp.entryBreadthOK = d.Turnover, d.Breadth, d.BreadthKnown
	lp.entryGatePeak, lp.entryGateKnife, lp.entryGateWall = d.GatePeak, d.GateKnife, d.GateWall
	lp.entryTuneVer = d.PolicyVersion
	lp.entryCaptured, lp.entryDecisionIssue = true, ""
}

const multipleConfirmedEntryDecisions = "multiple_confirmed_entry_decisions"

// Keep the original decision for the open position and its execution journal.
// An addition from a different verified decision prevents attributing the
// eventual net outcome to any one decision or its features.
func (lp *ledgerPos) recordAdditionDecision(ticker string, buy bool, at time.Time, d *trades.EntryDecision, order *orderFillEvidence) {
	if lp.entryDecision == nil || (d != nil && d.ID == lp.entryDecision.ID) {
		return
	}
	if lp.entryDecisionIssue != multipleConfirmedEntryDecisions && (lp.entryDecisionIssue != "" || !lp.entryCaptured) {
		return
	}
	lp.entryCaptured = false
	lp.entryDecisionIssue = "multiple_entry_decisions"
	if order != nil && order.OrderID != "" && order.Ticker == ticker && order.Buy == buy &&
		d != nil && d.Ticker == ticker && d.Buy == buy && d.PolicyID == order.PolicyID && d.PolicyContextID == order.PolicyContextID &&
		!d.At.After(at) && d.Validate() == nil {
		lp.entryDecisionIssue = multipleConfirmedEntryDecisions
	}
}

func entryDecisionID(d *trades.EntryDecision) string {
	if d == nil {
		return ""
	}
	return d.ID
}

func (e *Engine) validateRestoredEntryDecisionLocked(ticker string, lp *ledgerPos) {
	d := lp.entryDecision
	if d == nil {
		return
	}
	if d.Validate() != nil || d.Ticker != ticker || (lp.qty != 0 && d.Buy != (lp.qty > 0)) || d.At.After(lp.entryTime) || d.PolicyID != lp.entryPolicyID || d.PolicyContextID != lp.entryPolicyContextID {
		lp.entryCaptured = false
		lp.entryDecisionIssue = "invalid_entry_decision_checkpoint"
		e.accountingHaltLocked("*", "invalid original entry decision checkpoint")
	}
}

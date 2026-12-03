package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"time"

	"tradertip/internal/risk"
	"tradertip/internal/tune"
)

func engineFlagBases(cfg EngineConfig) tune.Bases {
	return tune.Bases{MinScore: cfg.MinEntryScore, RVOLMin: cfg.RVOLMin, MinTurnover: cfg.MinTurnover}
}

func decisionTuneContext(q *Quote, at time.Time) tune.EntryCtx {
	return tune.EntryCtx{Hour: at.In(risk.MSK).Hour(), Regime: q.Regime,
		Turnover: q.TurnoverPM, Vol: q.Volatility, Ticker: q.Ticker}
}

func prepareDecisionProfile(cfg EngineConfig, p tune.ParamProvider) (EngineConfig, tune.ParamProvider, *tune.ExecutionSnapshot, error) {
	if !decisionNonNil(p) {
		return cfg, nil, nil, nil
	}
	var snapshot *tune.ExecutionSnapshot
	var err error
	if frozen, ok := p.(*tune.ExecutionSnapshot); ok {
		snapshot = frozen
	} else if source, ok := p.(tune.ExecutionSnapshotProvider); ok {
		snapshot, err = source.SnapshotExecution(engineFlagBases(cfg))
		if snapshot == nil && err == nil {
			err = fmt.Errorf("execution policy snapshot missing")
		}
	}
	if err != nil {
		return cfg, &deniedDecisionProfile{}, nil, err
	}
	if snapshot == nil {
		return cfg, p, nil, nil
	}
	b := snapshot.Info().Bases
	cfg.MinEntryScore = math.Max(cfg.MinEntryScore, b.MinScore)
	cfg.RVOLMin = math.Max(cfg.RVOLMin, b.RVOLMin)
	cfg.MinTurnover = math.Max(cfg.MinTurnover, b.MinTurnover)
	return cfg, snapshot, snapshot, nil
}

type deniedDecisionProfile struct{}

func (*deniedDecisionProfile) Active(tune.EntryCtx) tune.Thresholds {
	return tune.Thresholds{Forbidden: true}
}
func (*deniedDecisionProfile) Observe(tune.EntryCtx, tune.Outcome, time.Time) {}
func (*deniedDecisionProfile) Report(time.Time, float64, float64)             {}
func (*deniedDecisionProfile) Version() string                                { return "unavailable" }
func (*deniedDecisionProfile) Close()                                         {}

type policyContextObservation struct {
	Context tune.EntryCtx
	At      time.Time
}

func policyContextID(c tune.EntryCtx) string {
	data, _ := json.Marshal(c)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func (e *Engine) rememberPolicyContexts(quotes []Quote, now time.Time) {
	observed := map[string]policyContextObservation{}
	seen := map[string]bool{}
	for _, q := range quotes {
		if seen[q.Ticker] {
			delete(observed, q.Ticker)
			continue
		}
		seen[q.Ticker] = true
		if q.Error != "" || q.SanityBad || q.Price <= 0 || q.EntryDataIssue != "" || q.PriceDataIssue != "" || q.Regime == "" || q.Volatility <= 0 || q.TurnoverPM <= 0 || q.RVOL <= 0 {
			continue
		}
		valid := true
		for _, v := range []float64{q.Price, q.Score, q.Volatility, q.TurnoverPM, q.RVOL} {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				valid = false
			}
		}
		if !valid {
			continue
		}
		c := tune.EntryCtx{Ticker: q.Ticker, Hour: now.In(risk.MSK).Hour(), Regime: q.Regime, Turnover: q.TurnoverPM, Vol: q.Volatility, Score: q.Score, RVOL: q.RVOL}
		observed[q.Ticker] = policyContextObservation{Context: c, At: now}
	}
	e.mu.Lock()
	e.policyContexts = observed
	e.mu.Unlock()
}

func (e *Engine) checkExecutionProfile(a Action, ref *PendingOrder, now time.Time) error {
	return e.evaluateExecutionProfile(a, ref, now, e.HoldNewEntries)
}

// The submission path supplies the safety hold for an invalid policy snapshot.
func (e *Engine) evaluateExecutionProfile(a Action, ref *PendingOrder, now time.Time, holdInvalid func(string)) error {
	e.mu.Lock()
	p, required, bases := e.tuneP, e.policyRequired, engineFlagBases(e.cfg)
	observation, known := e.policyContexts[a.Ticker]
	e.mu.Unlock()
	if p == nil {
		if required || a.PolicyID != "" {
			return fmt.Errorf("execution policy unavailable; new decision required")
		}
		return nil
	}
	source, ok := p.(tune.ExecutionSnapshotProvider)
	if !ok {
		return fmt.Errorf("execution policy snapshot unavailable")
	}
	view, err := source.SnapshotExecution(bases)
	if err != nil {
		holdInvalid("execution profile invalid: " + err.Error())
		return err
	}
	if view == nil {
		holdInvalid("execution policy snapshot missing")
		return fmt.Errorf("execution policy snapshot missing")
	}
	info := view.Info()
	if info.EntryBlocked {
		return fmt.Errorf("execution policy holds entries: %s", info.Reason)
	}
	if ref != nil && a.PolicyID == "" {
		return fmt.Errorf("legacy proposal has no execution policy identity; refresh decision")
	}
	if a.PolicyID != "" && a.PolicyID != info.ID {
		return fmt.Errorf("execution policy changed after decision; refresh decision")
	}
	c := tune.EntryCtx{Ticker: a.Ticker, Hour: now.In(risk.MSK).Hour()}
	if view.RequiresContext() {
		if !known || now.Before(observation.At) || now.In(risk.MSK).Format("2006-01-02 15") != observation.At.In(risk.MSK).Format("2006-01-02 15") {
			return fmt.Errorf("нет свежих данных для действующей политики входа")
		}
		c = observation.Context
		if a.PolicyContextID != "" && a.PolicyContextID != policyContextID(c) {
			return fmt.Errorf("entry context changed after decision; refresh decision")
		}
	}
	th, err := view.Thresholds(c)
	if err != nil {
		holdInvalid("execution profile composition invalid: " + err.Error())
		return err
	}
	if th.Forbidden {
		return fmt.Errorf("execution policy forbids this entry")
	}
	if view.RequiresContext() {
		strength := c.Score
		if !a.IsBuy {
			strength = -strength
		}
		if floor := info.Bases.MinScore + th.MinScoreAdd; info.Bases.MinScore > 0 && strength < floor {
			return fmt.Errorf("оценка сигнала %.3f ниже порога %.3f", strength, floor)
		}
		if floor := info.Bases.RVOLMin + th.RVOLAdd; info.Bases.RVOLMin > 0 && c.RVOL < floor {
			return fmt.Errorf("относительный объём %.2f ниже порога %.2f", c.RVOL, floor)
		}
		if floor := info.Bases.MinTurnover * math.Max(1, th.TurnMult); info.Bases.MinTurnover > 0 && c.Turnover < floor {
			return fmt.Errorf("оборот %.0f ₽/мин ниже порога %.0f ₽/мин", c.Turnover, floor)
		}
	}
	return nil
}

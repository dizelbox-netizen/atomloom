package backtest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"time"

	"tradertip/internal/sessionstrategy"
	"tradertip/internal/strategy"
	"tradertip/internal/strictjson"
)

func validSessionDefinition(raw []byte) bool {
	return len(raw) > 0 && len(raw) <= 1<<20 && json.Valid(raw) && strictjson.Check(raw) == nil
}

func sessionExecutionFailure(ind interface{}, p BasketParams) string {
	restricted, ok := ind.(interface {
		ResearchRequirements() sessionstrategy.ExecutionRequirements
	})
	if !ok {
		return ""
	}
	r := restricted.ResearchRequirements()
	if r.CashLongOnly && (p.Short || p.Leverage != 0 || p.Risk.ShortLeverage != 0) {
		return "session_strategy_requires_cash_long_only"
	}
	if r.ExitWithoutProfitFloor && p.MinExitProfit != 0 {
		return "session_strategy_requires_unrestricted_target_exit"
	}
	if r.RequireHoldingLimit && p.MaxHoldBars <= 0 {
		return "session_strategy_requires_holding_limit"
	}
	if r.ObservedTurnoverCurrency != "" && r.ObservedTurnoverCurrency != p.ObservedTurnoverCurrency {
		return "session_strategy_requires_observed_turnover"
	}
	return ""
}

func cachedSessionDecision(d sessionstrategy.Decision) CachedBar {
	c := CachedBar{Score: d.Score}
	if d.Signal == strategy.Buy {
		c.Sig, c.MaxOppBuy = 1, d.Score
		if d.Score >= .5 {
			c.NStrongBuy = 1
		}
	} else if d.Signal == strategy.Sell {
		c.Sig, c.MinOppSell = 2, d.Score
		if d.Score <= -.5 {
			c.NStrongSell = 1
		}
	}
	return c
}

func sessionDecisionID(decisions map[string][]sessionstrategy.Decision) (string, bool) {
	if decisions == nil {
		return "", false
	}
	// Encoding/json sorts map keys. Struct field order is fixed by this version.
	raw, err := json.Marshal(decisions)
	if err != nil {
		return "", false
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), true
}

func sessionCacheInputFailure(stocks []BasketStock, p BasketParams) string {
	c := p.Signals
	if c.Binding.DecisionID == "" && c.Decisions == nil {
		return ""
	}
	id, ok := sessionDecisionID(c.Decisions)
	if !ok || !validCacheID(c.Binding.DecisionID) || id != c.Binding.DecisionID || len(c.Decisions) != len(stocks) {
		return "cache_session_decisions_mismatch"
	}
	msk := time.FixedZone("MSK", 3*60*60)
	for _, s := range stocks {
		decisions, exists := c.Decisions[s.Ticker]
		if !exists || len(decisions) != len(s.Candles) || len(c.ByTk[s.Ticker]) != len(s.Candles) {
			return "cache_session_decisions_mismatch"
		}
		for i, d := range decisions {
			if reason := marketDecisionFailure(d, s.Ticker, stocks); reason != "" {
				return reason
			}
			if d.Schema != sessionstrategy.DecisionSchema || !d.At.Equal(s.Candles[i].Begin.Add(time.Duration(s.IntervalMinutes)*time.Minute)) ||
				d.SessionDay != s.Candles[i].Begin.In(msk).Format("2006-01-02") || d.Reason == "" || len(d.Reason) > 128 ||
				d.SourceBars < 0 || d.SourceBars > i+1 || d.OpeningLow < 0 || d.OpeningHigh < d.OpeningLow || d.VWAPProxy < 0 || d.RelativeVolume < 0 {
				return "cache_session_decisions_invalid"
			}
			for _, v := range []float64{d.Score, d.OpeningHigh, d.OpeningLow, d.VWAPProxy, d.RelativeVolume} {
				if !finiteBasketValue(v) {
					return "cache_session_decisions_invalid"
				}
			}
			if m := d.Reversion; m != nil {
				for _, v := range []float64{m.Sigma, m.DeviationSigma, m.EfficiencyRatio, m.PriorMeanTurnover, m.RoomToVWAPPct, m.EstimatedRoundTripCostPct, m.ObservedVWAP} {
					if !finiteBasketValue(v) {
						return "cache_session_reversion_invalid"
					}
				}
				if m.Sigma <= 0 || m.EfficiencyRatio < 0 || m.EfficiencyRatio > 1 || m.PriorMeanTurnover < 0 || m.EstimatedRoundTripCostPct <= 0 {
					return "cache_session_reversion_invalid"
				}
				if m.ObservedVWAP < 0 || m.ObservedVWAP > 0 && (d.VWAPProxy != 0 || p.ObservedTurnoverCurrency != "RUB") {
					return "cache_session_reversion_invalid"
				}
			}
			if m := d.Reclaim; m != nil {
				if !finiteBasketValue(m.SMA) || !finiteBasketValue(m.PreviousSMA) || m.SMA < 0 || m.PreviousSMA < 0 ||
					m.SMABars < 2 || m.SMABars > 240 || m.SetupMaxBars < 1 || m.SetupMaxBars > 120 ||
					m.SetupAgeBars < 0 || m.SetupAgeBars >= d.SourceBars || (m.Active && (m.State != "active" || m.SetupAgeBars > m.SetupMaxBars)) {
					return "cache_session_reclaim_invalid"
				}
				switch m.State {
				case "idle", "active", "expired", "cancelled_target", "cancelled_anomaly", "consumed", "cancelled_session":
				default:
					return "cache_session_reclaim_invalid"
				}
				if (m.Active != (m.State == "active")) || (d.SourceBars > m.SMABars && (m.SMA <= 0 || m.PreviousSMA <= 0)) ||
					(d.SourceBars <= m.SMABars && (m.SMA != 0 || m.PreviousSMA != 0)) {
					return "cache_session_reclaim_invalid"
				}
				if m.SetupAt.IsZero() {
					if m.SetupAgeBars != 0 || m.Active || m.State != "idle" {
						return "cache_session_reclaim_invalid"
					}
				} else if m.SetupAt.After(d.At) || m.SetupAt.In(msk).Format("2006-01-02") != d.SessionDay ||
					d.At.Sub(m.SetupAt) != time.Duration(m.SetupAgeBars*s.IntervalMinutes)*time.Minute {
					return "cache_session_reclaim_invalid"
				}
			}
			if (d.Signal == strategy.Hold && d.Score != 0) || (d.Signal == strategy.Buy && (d.Score <= 0 || d.Score > 1)) ||
				(d.Signal == strategy.Sell && (d.Score >= 0 || d.Score < -1)) ||
				(d.Signal != strategy.Hold && d.Signal != strategy.Buy && d.Signal != strategy.Sell) {
				return "cache_session_decisions_invalid"
			}
			if cachedSessionDecision(d) != c.ByTk[s.Ticker][i] {
				return "cache_session_values_disagree"
			}
		}
	}
	return ""
}

func precomputeSessionSignals(ind sessionstrategy.Evaluator, stocks []BasketStock, p BasketParams) *SignalCache {
	c := &SignalCache{ByTk: map[string][]CachedBar{}, Decisions: map[string][]sessionstrategy.Decision{}}
	if reason := sessionExecutionFailure(ind, p); reason != "" {
		c.InputError = reason
		return c
	}
	check := p
	check.Signals = nil
	if audit := ValidateBasketInputs(stocks, check); audit.FatalCount > 0 {
		c.InputError = audit.RejectionReason()
		return c
	}
	definitionID, ok := signalDefinitionID(ind)
	if !ok {
		c.InputError = "cache strategy definition unavailable"
		return c
	}
	dataID := signalCacheDataID(stocks)
	// Stable iteration is useful for adapters and deterministic reporting even
	// though the Evaluator contract itself prohibits cross-ticker state.
	ordered := append([]BasketStock(nil), stocks...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Ticker < ordered[j].Ticker })
	for _, s := range ordered {
		values := make([]CachedBar, len(s.Candles))
		decisions := make([]sessionstrategy.Decision, len(s.Candles))
		for i := range s.Candles {
			window := s.Candles[:i+1]
			if p.EvalWindow > 0 && len(window) > p.EvalWindow {
				window = window[len(window)-p.EvalWindow:]
			}
			decisions[i] = ind.EvaluateClosed(window, s.IntervalMinutes)
			values[i] = cachedSessionDecision(decisions[i])
		}
		c.ByTk[s.Ticker], c.Decisions[s.Ticker] = values, decisions
	}
	valuesID, valuesOK := signalCacheValuesID(c.ByTk)
	decisionsID, decisionsOK := sessionDecisionID(c.Decisions)
	afterID, afterOK := signalDefinitionID(ind)
	if !valuesOK || !decisionsOK || !afterOK || afterID != definitionID || signalCacheDataID(stocks) != dataID {
		c.InputError = "cache inputs or strategy changed during precomputation"
		c.ByTk, c.Decisions = map[string][]CachedBar{}, map[string][]sessionstrategy.Decision{}
		return c
	}
	c.Binding = &SignalCacheBinding{Schema: signalCacheSchema, DataID: dataID, DefinitionID: definitionID,
		ValuesID: valuesID, EvalWindow: p.EvalWindow, DecisionID: decisionsID}
	check.Signals = c
	if reason := sessionCacheInputFailure(stocks, check); reason != "" {
		c.InputError = reason
		c.Binding = nil
	}
	return c
}

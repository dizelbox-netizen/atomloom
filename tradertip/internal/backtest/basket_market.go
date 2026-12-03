package backtest

import (
	"reflect"
	"sort"
	"time"

	"tradertip/internal/marketstrategy"
	"tradertip/internal/sessionstrategy"
	"tradertip/internal/strategy"
)

// A market evaluator runs once per common source-close clock, after ALL
// contemporaneous prefixes advance. It never sees physical execution bars.
// Callers must bind this cache before registering a research profile.
func precomputeMarketSignals(ind marketstrategy.Evaluator, stocks []BasketStock, p BasketParams) *SignalCache {
	c := &SignalCache{ByTk: map[string][]CachedBar{}, Decisions: map[string][]sessionstrategy.Decision{}}
	fail := func(reason string) *SignalCache {
		c.InputError, c.Binding = reason, nil
		c.ByTk, c.Decisions = map[string][]CachedBar{}, map[string][]sessionstrategy.Decision{}
		return c
	}
	if compatibility := AssessBasketCompatibility(ind, p); compatibility.Blocked {
		for _, issue := range compatibility.Issues {
			if issue.Severity == "block" {
				return fail(issue.Code)
			}
		}
	}
	check := p
	check.Signals = nil
	if audit := ValidateBasketInputs(stocks, check); audit.FatalCount > 0 {
		return fail(audit.RejectionReason())
	}
	definitionID, ok := signalDefinitionID(ind)
	if !ok {
		return fail("cache strategy definition unavailable")
	}
	dataID := signalCacheDataID(stocks)
	ordered := append([]BasketStock(nil), stocks...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Ticker < ordered[j].Ticker })
	clocks := map[time.Time]bool{}
	for _, s := range ordered {
		if s.IntervalMinutes <= 0 {
			return fail("market_strategy_interval_required")
		}
		for _, bar := range s.Candles {
			clocks[bar.Begin.Add(time.Duration(s.IntervalMinutes)*time.Minute).UTC()] = true
		}
		c.ByTk[s.Ticker] = make([]CachedBar, len(s.Candles))
		c.Decisions[s.Ticker] = make([]sessionstrategy.Decision, len(s.Candles))
	}
	times := make([]time.Time, 0, len(clocks))
	for at := range clocks {
		times = append(times, at)
	}
	sort.Slice(times, func(i, j int) bool { return times[i].Before(times[j]) })
	cursor := make([]int, len(ordered))
	for _, at := range times {
		series := make([]marketstrategy.Series, len(ordered))
		closing := make([]bool, len(ordered))
		for i, s := range ordered {
			n := cursor[i]
			for n < len(s.Candles) && !s.Candles[n].Begin.Add(time.Duration(s.IntervalMinutes)*time.Minute).After(at) {
				n++
			}
			closing[i] = n > cursor[i]
			cursor[i] = n
			lo := 0
			if p.EvalWindow > 0 && n > p.EvalWindow {
				lo = n - p.EvalWindow
			}
			series[i] = marketstrategy.Series{Ticker: s.Ticker, IntervalMinutes: s.IntervalMinutes, Candles: s.Candles[lo:n:n]}
		}
		decisions, err := ind.EvaluateMarketClosed(at, series)
		if err != nil {
			return fail("market_evaluation_failed: " + err.Error())
		}
		if len(decisions) != len(ordered) {
			return fail("market_decision_universe_mismatch")
		}
		for i, s := range ordered {
			d, exists := decisions[s.Ticker]
			if !exists {
				return fail("market_decision_universe_mismatch")
			}
			if closing[i] {
				n := cursor[i] - 1
				c.ByTk[s.Ticker][n], c.Decisions[s.Ticker][n] = cachedSessionDecision(d), d
			}
		}
	}
	valuesID, valuesOK := signalCacheValuesID(c.ByTk)
	decisionsID, decisionsOK := sessionDecisionID(c.Decisions)
	afterID, afterOK := signalDefinitionID(ind)
	if !valuesOK || !decisionsOK || !afterOK || afterID != definitionID || signalCacheDataID(stocks) != dataID {
		return fail("cache inputs or strategy changed during precomputation")
	}
	c.Binding = &SignalCacheBinding{Schema: signalCacheSchema, DataID: dataID, DefinitionID: definitionID,
		ValuesID: valuesID, EvalWindow: p.EvalWindow, DecisionID: decisionsID}
	check.Signals = c
	if reason := sessionCacheInputFailure(stocks, check); reason != "" {
		return fail(reason)
	}
	if reason := signalCacheStrategyFailure(ind, c); reason != "" {
		return fail(reason)
	}
	return c
}

func sortedMarketSubset(values, universe []string) bool {
	for i, ticker := range values {
		if i > 0 && ticker <= values[i-1] {
			return false
		}
		j := sort.SearchStrings(universe, ticker)
		if j == len(universe) || universe[j] != ticker {
			return false
		}
	}
	return true
}

func marketDecisionFailure(d sessionstrategy.Decision, ticker string, stocks []BasketStock) string {
	m := d.Market
	if m == nil {
		return ""
	}
	invalid := "cache_market_context_invalid"
	universe := make([]string, len(stocks))
	for i, s := range stocks {
		universe[i] = s.Ticker
	}
	sort.Strings(universe)
	if m.Schema != "closed-market-context-v1" || !m.At.Equal(d.At) || !reflect.DeepEqual(m.Universe, universe) ||
		len(m.Peers) != len(universe) || len(m.Eligible) == 0 || len(m.Selected) == 0 ||
		!sortedMarketSubset(m.Eligible, universe) || !sortedMarketSubset(m.PreviousEligible, universe) || !sortedMarketSubset(m.Selected, m.Eligible) ||
		(!m.PreviousKnown && len(m.PreviousEligible) != 0) || (m.PreviousKnown && reflect.DeepEqual(m.Eligible, m.PreviousEligible)) ||
		(m.Control != "absolute" && m.Control != "relative" && m.Control != "random") ||
		(m.Control == "random" && m.Seed <= 0) || (m.Control != "random" && m.Seed != 0) {
		return invalid
	}
	var eligible []string
	selectedOwn := false
	for i, peer := range m.Peers {
		if peer.Ticker != universe[i] || !peer.At.Equal(d.At) || peer.ATR < 0 || peer.VWAP <= 0 {
			return invalid
		}
		for _, v := range []float64{peer.Momentum, peer.ATR, peer.VWAP, peer.Normalized} {
			if !finiteBasketValue(v) {
				return invalid
			}
		}
		if peer.Eligible {
			if peer.Momentum <= 0 || peer.Normalized <= 0 || peer.ATR <= 0 {
				return invalid
			}
			eligible = append(eligible, peer.Ticker)
		}
	}
	if !reflect.DeepEqual(eligible, m.Eligible) || !reflect.DeepEqual(marketstrategy.Select(m.Control, m.Seed, m.At, m.Peers), m.Selected) {
		return invalid
	}
	for _, chosen := range m.Selected {
		selectedOwn = selectedOwn || ticker == chosen
	}
	if (d.Signal == strategy.Buy) != selectedOwn {
		return invalid
	}
	return ""
}

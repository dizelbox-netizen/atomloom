package backtest

import (
	"math"
	"time"
)

type BasketRejectedOutcomes struct {
	Candidates  int
	Resolved    int
	Wins        int
	NetRub      float64
	Unavailable map[string]int
}

// BasketRejectedOutcomeAudit is a scenario on observed prices, with risk-normalized
// size at signal time. It supplies no order, liquidity, or economic admission.
type BasketRejectedOutcomeAudit struct {
	Scope      string
	Plan       BasketRejectedOutcomes
	MonteCarlo BasketRejectedOutcomes
}

type rejectedCase struct {
	entry, stop, take, shares float64
	long                      bool
	next                      time.Time
}

type rejectedGroup struct {
	stats  BasketRejectedOutcomes
	active map[string]rejectedCase
}

type basketRejectedTracker struct {
	plan, monteCarlo rejectedGroup
	commission       float64
	buy, sell        func(float64) float64
}

func newBasketRejectedTracker(commission float64, buy, sell func(float64) float64) *basketRejectedTracker {
	t := &basketRejectedTracker{commission: commission, buy: buy, sell: sell}
	for _, group := range []*rejectedGroup{&t.plan, &t.monteCarlo} {
		group.active = map[string]rejectedCase{}
		group.stats.Unavailable = map[string]int{}
	}
	return t
}

func (g *rejectedGroup) start(ticker string, at time.Time, long bool, entry, stopDist, budget float64) {
	g.stats.Candidates++
	if _, exists := g.active[ticker]; exists {
		g.stats.Unavailable["overlapping_signal"]++
		return
	}
	if at.IsZero() || !finiteBasketValue(entry) || entry <= 0 ||
		!finiteBasketValue(stopDist) || stopDist <= 0 || stopDist >= 1 ||
		!finiteBasketValue(budget) || budget <= 0 {
		g.stats.Unavailable["signal_price_clock_or_size_unknown"]++
		return
	}
	direction := 1.
	if !long {
		direction = -1
	}
	position := rejectedCase{entry: entry, long: long, next: at, shares: budget / (entry * stopDist),
		stop: entry * (1 - direction*stopDist), take: entry * (1 + 2*direction*stopDist)}
	if !finiteBasketValue(position.shares) || position.take <= 0 || !finiteBasketValue(position.take) {
		g.stats.Unavailable["signal_price_clock_or_size_unknown"]++
		return
	}
	g.active[ticker] = position
}

func (t *basketRejectedTracker) tracks(ticker string) bool {
	_, plan := t.plan.active[ticker]
	_, monteCarlo := t.monteCarlo.active[ticker]
	return plan || monteCarlo
}

func (t *basketRejectedTracker) observe(ticker string, begin, end time.Time, open, high, low, close, volume float64, marketAllowed bool) {
	for _, group := range []*rejectedGroup{&t.plan, &t.monteCarlo} {
		path, exists := group.active[ticker]
		if !exists || begin.Before(path.next) {
			continue
		}
		reason := ""
		switch {
		case !begin.Equal(path.next):
			reason = "source_gap"
		case !marketAllowed:
			reason = "market_window_not_supported"
		case !end.After(begin) || volume <= 0 || !basketRangeUsable(open, high, low, close):
			reason = "unusable_bar"
		}
		if reason != "" {
			group.stats.Unavailable[reason]++
			delete(group.active, ticker)
			continue
		}
		var exit float64
		stopHit := path.long && low <= path.stop || !path.long && high >= path.stop
		takeHit := path.long && high > path.take || !path.long && low < path.take
		if stopHit {
			exit = math.Min(open, path.stop)
			if !path.long {
				exit = math.Max(open, path.stop)
			}
		} else if takeHit {
			exit = path.take
		} else {
			path.next = end
			group.active[ticker] = path
			continue
		}
		var move float64
		if path.long {
			exit = t.sell(exit)
			move = exit - path.entry
		} else {
			exit = t.buy(exit)
			move = path.entry - exit
		}
		net := path.shares * (move - (path.entry+exit)*t.commission)
		if !finiteBasketValue(net) || !finiteBasketValue(group.stats.NetRub+net) {
			group.stats.Unavailable["nonfinite_outcome"]++
		} else {
			group.stats.Resolved++
			group.stats.NetRub += net
			if net > 0 {
				group.stats.Wins++
			}
		}
		delete(group.active, ticker)
	}
}

func (t *basketRejectedTracker) expire(reason string) {
	for _, group := range []*rejectedGroup{&t.plan, &t.monteCarlo} {
		for ticker := range group.active {
			group.stats.Unavailable[reason]++
			delete(group.active, ticker)
		}
	}
}

func (t *basketRejectedTracker) snapshot() *BasketRejectedOutcomeAudit {
	return &BasketRejectedOutcomeAudit{
		Scope: "risk_normalized_rejected_signal_bar_scenario", Plan: t.plan.stats, MonteCarlo: t.monteCarlo.stats,
	}
}

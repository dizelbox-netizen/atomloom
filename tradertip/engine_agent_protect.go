package main

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// Agent conditions supplement independent engine protection. They never
// authorize entries or replace a broker-native stop order.
type agentProtect struct {
	Stop      float64   `json:"stop"`
	Take      float64   `json:"take"`
	EntryTime time.Time `json:"entryTime"`
	Short     bool      `json:"short,omitempty"`
}

func validAgentProtect(p agentProtect) bool {
	for _, v := range []float64{p.Stop, p.Take} {
		if v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	if p.Stop == 0 && p.Take == 0 {
		return false
	}
	return p.Stop == 0 || p.Take == 0 || (!p.Short && p.Stop < p.Take) || (p.Short && p.Stop > p.Take)
}

// SetAgentProtect acknowledges a condition only after its checkpoint is saved.
// The lock order matches execution and fills, so the entry cannot change while
// a condition is validated and bound. Zero/zero removes only agent conditions.
func (e *Engine) SetAgentProtect(ticker string, stop, take float64) error {
	e.orderMu.Lock()
	defer e.orderMu.Unlock()
	e.fillMu.Lock()
	defer e.fillMu.Unlock()
	e.mu.Lock()
	if e.statePath == "" {
		e.accountingHaltLocked("*", "agent protection requires a persistent checkpoint")
		e.mu.Unlock()
		return fmt.Errorf("agent protection checkpoint is not configured")
	}
	lp := e.ledger[ticker]
	if ticker == "" || ticker != strings.ToUpper(strings.TrimSpace(ticker)) || !e.agentOwned[ticker] || lp == nil || lp.qty == 0 {
		e.mu.Unlock()
		return fmt.Errorf("agent protection requires a current agent-owned position")
	}
	p := agentProtect{Stop: stop, Take: take, EntryTime: lp.entryTime, Short: lp.qty < 0}
	if (stop != 0 || take != 0) && !validAgentProtect(p) {
		e.mu.Unlock()
		return fmt.Errorf("invalid agent protection prices or bracket direction")
	}
	previous, existed := e.agentProtects[ticker]
	if stop == 0 && take == 0 {
		delete(e.agentProtects, ticker)
	} else {
		if e.agentProtects == nil {
			e.agentProtects = make(map[string]agentProtect)
		}
		e.agentProtects[ticker] = p
	}
	e.mu.Unlock()
	if err := e.saveStateSerial(); err != nil {
		// A failed acknowledgement cannot silently discard a prior condition.
		// Keep the independent accounting hold installed by saveStateSerial.
		e.mu.Lock()
		if existed {
			e.agentProtects[ticker] = previous
		} else {
			delete(e.agentProtects, ticker)
		}
		e.mu.Unlock()
		return err
	}
	return nil
}

// Caller holds e.mu. Confirmed fills delimit position generations; a working
// agent order does not claim an existing engine-owned position.
func (e *Engine) advanceAgentPositionLocked(ticker string, before int, lp *ledgerPos, reason string) {
	newGeneration := before == 0 || (before < 0) != (lp.qty < 0)
	if lp.qty == 0 || newGeneration {
		delete(e.agentProtects, ticker)
		delete(e.agentOwned, ticker)
	}
	if lp.qty != 0 && newGeneration && isAgentReason(reason) {
		e.agentOwned[ticker] = true
		if lp.entryDecision == nil {
			lp.entryStrat = agentReasonPrefix
		}
	}
}

// Caller holds e.mu during checkpoint restoration. Invalid conditions do not
// silently become successful protection or authorize additional risk.
func (e *Engine) restoreAgentProtectsLocked(saved map[string]agentProtect) {
	e.agentProtects = make(map[string]agentProtect, len(saved))
	for ticker, p := range saved {
		lp := e.ledger[ticker]
		if !validAgentProtect(p) || !e.agentOwned[ticker] || lp == nil || lp.qty == 0 || p.Short != (lp.qty < 0) || !p.EntryTime.Equal(lp.entryTime) {
			e.accountingHaltLocked("*", "invalid agent protection checkpoint; review position and conditions")
			continue
		}
		e.agentProtects[ticker] = p
	}
}

// Uses this cycle's unambiguous usable quotes, never a cached fallback price.
// Once triggered, a full market reduction enters the ordinary durable exit
// continuation, including cancel/fill reconciliation and bounded residuals.
func (e *Engine) agentProtectionActions(quotes []Quote, pos map[string]int, acts []Action) []Action {
	prices := make(map[string]float64, len(quotes))
	seen := make(map[string]bool, len(quotes))
	for _, q := range quotes {
		if seen[q.Ticker] {
			delete(prices, q.Ticker)
			continue
		}
		seen[q.Ticker] = true
		if sourceQuotePriceIssue(q, time.Now(), e.entryFreshnessRequired()) == "" {
			prices[q.Ticker] = q.Price
		}
	}
	return e.agentProtectionActionsWithPrices(prices, pos, acts)
}

func (e *Engine) agentProtectionActionsWithPrices(prices map[string]float64, pos map[string]int, acts []Action) []Action {
	e.mu.Lock()
	triggered := make(map[string]Action)
	for ticker, p := range e.agentProtects {
		lp := e.ledger[ticker]
		if lp == nil || lp.qty == 0 || !e.agentOwned[ticker] || pos[ticker] != lp.qty {
			continue
		}
		if !validAgentProtect(p) || p.Short != (lp.qty < 0) || !p.EntryTime.Equal(lp.entryTime) {
			e.accountingHaltLocked("*", "agent protection does not match position generation")
			continue
		}
		price, ok := prices[ticker]
		if !ok {
			continue
		}
		stop := p.Stop > 0 && ((!p.Short && price <= p.Stop) || (p.Short && price >= p.Stop))
		take := p.Take > 0 && ((!p.Short && price >= p.Take) || (p.Short && price <= p.Take))
		if !stop && !take {
			continue
		}
		qty := lp.qty
		if qty < 0 {
			qty = -qty
		}
		reason := "ИИ-агент: тейк-профит агента"
		if stop {
			reason = "ИИ-агент: стоп-лосс агента"
		}
		triggered[ticker] = Action{Ticker: ticker, IsBuy: p.Short, Cover: p.Short, Shares: qty, Price: 0, EODExit: true, Reason: reason}
	}
	e.mu.Unlock()
	if len(triggered) == 0 {
		return acts
	}
	out := make([]Action, 0, len(acts)+len(triggered))
	for _, a := range acts {
		if _, closing := triggered[a.Ticker]; !closing {
			out = append(out, a)
		}
	}
	keys := make([]string, 0, len(triggered))
	for ticker := range triggered {
		keys = append(keys, ticker)
	}
	sort.Strings(keys)
	for _, ticker := range keys {
		out = append(out, triggered[ticker])
	}
	return out
}

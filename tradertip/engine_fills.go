package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"time"
)

// cumulativeFeeLocked accounts for the new execution only. A cumulative broker
// total can supply its fee delta only from a confirmed cumulative prefix. An
// earlier estimate/refund may belong to an already closed position; it cannot
// be assigned to a later fill, even when the broker total happens to be zero.
// Caller holds e.mu and has already advanced p.Filled for the same observation.
func (e *Engine) cumulativeFeeLocked(p *PendingOrder, newly int, price float64, reported *float64) (float64, string) {
	// price is an actual execution price. Repricing it through TotalCost would
	// apply hypothetical spread/slippage again to the commission notional.
	fee := e.cost.Commission(price * float64(newly))
	source := "estimated"
	invalid := reported != nil && (math.IsNaN(*reported) || math.IsInf(*reported, 0) || *reported < 0)
	changed := reported != nil && (invalid || *reported != p.FilledCommission)
	unconfirmedPrefix := p.Filled > newly && p.FeeSource != "broker"
	if reported != nil && (newly > 0 || changed || unconfirmedPrefix) {
		// Keep corrections even when no new shares were filled. Never rewrite a
		// previous financial fact without an attributable reconciliation event.
		e.recordFeeObservationLocked(p, *reported, newly)
	}
	if invalid {
		e.accountingHaltLocked(p.Ticker, "invalid broker cumulative commission; reconciliation required")
		reported = nil
	}
	if newly == 0 {
		if reported != nil && (changed || unconfirmedPrefix) {
			e.accountingHaltLocked(p.Ticker, "broker revised commission without a new fill; reconciliation required")
		}
		return 0, p.FeeSource
	}
	if reported != nil && unconfirmedPrefix {
		e.accountingHaltLocked(p.Ticker, "cumulative commission has unconfirmed earlier fills; allocate original fees through reconciliation")
		reported = nil
	}
	if reported != nil && p.Filled == newly && p.FilledCommission != 0 {
		e.accountingHaltLocked(p.Ticker, "commission baseline exists without an earlier fill; reconciliation required")
		reported = nil
	}
	if reported != nil && *reported < p.FilledCommission {
		// A correction/refund belongs to the original fills, which may already
		// belong to a closed position. Do not turn it into a negative new fee.
		e.accountingHaltLocked(p.Ticker, "confirmed cumulative commission decreased; reconciliation required")
		reported = nil
	}
	if reported != nil {
		fee = *reported - p.FilledCommission
		source = "broker"
	} else {
		// Preserve the executed position and provisional cost, but do not let
		// an estimate become permission for new risk. This hold is independent
		// of adaptation/AI and persists through the existing accounting journal.
		e.accountingHaltLocked(p.Ticker, "broker commission unavailable for executed fill; reconciliation required")
	}
	if math.IsNaN(fee) || math.IsInf(fee, 0) || fee < 0 {
		e.accountingHaltLocked(p.Ticker, "invalid commission estimate; reconciliation required")
		fee, source = 0, "unknown"
	}
	if reported != nil {
		// Keep the actual cumulative snapshot exactly. Adding its floating point
		// difference back can invent a small revision on an identical next read.
		p.FilledCommission = *reported
	} else {
		p.FilledCommission += fee
	}
	p.FeeSource = source
	return fee, source
}

func (e *Engine) recordFeeObservationLocked(p *PendingOrder, reported float64, newly int) {
	if e.statePath == "" {
		return
	}
	observation := struct {
		NewShares      int       `json:"new_shares"`
		Allocation     string    `json:"allocation"`
		OrderID        string    `json:"order_id"`
		Ticker         string    `json:"ticker"`
		Shares         int       `json:"cumulative_shares"`
		Previous       float64   `json:"previous_commission"`
		PreviousSource string    `json:"previous_source"`
		Reported       string    `json:"reported_commission"` // preserves NaN/Inf as evidence, never as money
		At             time.Time `json:"observed_at"`
	}{NewShares: newly, Allocation: cumulativeFeeAllocation(p, newly, reported),
		OrderID: p.OrderID, Ticker: p.Ticker, Shares: p.Filled,
		Previous: p.FilledCommission, PreviousSource: p.FeeSource,
		Reported: strconv.FormatFloat(reported, 'g', -1, 64)}
	// Receipt time is not part of semantic identity. Keep only one transient
	// digest per pending order; restart intentionally reobserves the first read.
	raw, err := json.Marshal(observation)
	if err != nil {
		e.accountingHaltLocked("*", "cannot persist broker commission evidence: "+err.Error())
		return
	}
	digest := sha256.Sum256(raw)
	if digest == p.feeObservationDigest {
		return
	}
	observation.At = time.Now().UTC()
	if err := appendAccountingJSON(e.statePath+".fee-observations.jsonl", observation); err != nil {
		e.accountingHaltLocked("*", "cannot persist broker commission evidence: "+err.Error())
		return
	}
	p.feeObservationDigest = digest
}

// The append-only observation describes what can be inferred, not whether a
// later financial checkpoint was committed. It cannot clear an accounting hold.
func cumulativeFeeAllocation(p *PendingOrder, newly int, reported float64) string {
	switch {
	case !fillNumber(reported) || reported < 0:
		return "invalid_report"
	case newly == 0:
		return "cumulative_only_requires_reconciliation"
	case p.Filled > newly && p.FeeSource != "broker":
		return "unconfirmed_prefix_requires_reconciliation"
	case p.Filled == newly && p.FilledCommission != 0:
		return "baseline_without_prefix_requires_reconciliation"
	case reported < p.FilledCommission:
		return "revision_requires_reconciliation"
	default:
		return "increment_from_confirmed_prefix"
	}
}

// advanceFillLocked converts cumulative broker VWAP to the NEW execution's
// price. Applying the cumulative average to each partial fill double-weights
// earlier executions. Caller holds e.mu; the consumed notional is checkpointed.
func (e *Engine) advanceFillLocked(p *PendingOrder, total int, average float64) (int, float64) {
	if total < p.Filled {
		e.accountingHaltLocked(p.Ticker, "broker cumulative quantity decreased; reconciliation required")
		return 0, 0
	}
	if total == p.Filled {
		if total > 0 && average > 0 && p.FilledNotional > 0 && math.Abs(average*float64(total)-p.FilledNotional) > .01 {
			e.accountingHaltLocked(p.Ticker, fmt.Sprintf("execution price revised: order %s, quantity %d, notional %.6f -> %.6f", p.OrderID, total, p.FilledNotional, average*float64(total)))
		}
		return 0, 0
	}
	if e.statePath != "" {
		if err := appendAccountingJSON(e.statePath+".order-events.jsonl", struct {
			ID               string    `json:"id"`
			Ticker           string    `json:"ticker"`
			CumulativeShares int       `json:"cumulative_shares"`
			ReportedAverage  float64   `json:"reported_average"`
			At               time.Time `json:"observed_at"`
		}{fmt.Sprintf("%s/%d", p.OrderID, total), p.Ticker, total, average, time.Now().UTC()}); err != nil {
			e.accountingHaltLocked(p.Ticker, "cannot persist broker order evidence: "+err.Error())
		}
	}
	if total > p.Shares {
		e.accountingHaltLocked(p.Ticker, "executed quantity exceeds requested quantity; evidence preserved")
	}
	newly := total - p.Filled
	previous := p.FilledNotional
	if p.Filled > 0 && previous <= 0 {
		previous = p.Price * float64(p.Filled)
		e.accountingHaltLocked(p.Ticker, "legacy partial fill has no cumulative notional; provisional basis requires reconciliation")
	}
	price := average
	if average > 0 && !math.IsNaN(average) && !math.IsInf(average, 0) {
		price = (average*float64(total) - previous) / float64(newly)
	} else {
		e.accountingHaltLocked(p.Ticker, "missing execution price; provisional order-price estimate")
		price = p.Price
	}
	if price <= 0 || math.IsNaN(price) || math.IsInf(price, 0) {
		e.accountingHaltLocked(p.Ticker, "invalid incremental fill price; broker reconciliation required")
		return 0, 0
	}
	if p.Price > 0 && (price < p.Price*.49 || price > p.Price*2.04) {
		e.accountingHaltLocked(p.Ticker, "execution differs materially from order reference; original price preserved")
	}
	p.Filled = total
	p.FilledNotional = previous + price*float64(newly)
	return newly, price
}

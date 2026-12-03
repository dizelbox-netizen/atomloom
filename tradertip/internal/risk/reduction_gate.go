package risk

import (
	"strings"
	"time"
)

// PendingReduction is trusted execution state, never a strategy suggestion.
// Shares and Target are absolute position quantities. This snapshot says
// nothing about broker reconciliation, data freshness or LIVE authorization.
type PendingReduction struct {
	Ticker, Lifecycle string
	Shares, Target    int
	KnownAt           time.Time
}

// ReductionSnapshot must explicitly assert a consistent execution view. Its
// zero value fails closed; an empty, consistent view merely passes this one
// extra check. All other risk and execution checks remain mandatory.
type ReductionSnapshot struct {
	Consistent bool
	Pending    []PendingReduction
}

// CheckPendingReductions forbids additional risk while a confirmed reduction
// remains outstanding. It cannot cancel or prevent a risk-reducing order,
// change financial limits, invent liquidity or authorize a broker operation.
func CheckPendingReductions(view ReductionSnapshot, now time.Time) EntryResult {
	if now.IsZero() {
		return EntryResult{false, "reduction_clock_unknown"}
	}
	if !view.Consistent {
		return EntryResult{false, "unreconciled_reduction_state"}
	}
	seen := map[string]bool{}
	for _, p := range view.Pending {
		if p.Ticker == "" || strings.TrimSpace(p.Ticker) != p.Ticker || p.Lifecycle == "" ||
			seen[p.Ticker] || p.Shares <= 0 || p.Target < 0 || p.Target >= p.Shares ||
			p.KnownAt.IsZero() || p.KnownAt.After(now) {
			return EntryResult{false, "unreconciled_reduction_state"}
		}
		seen[p.Ticker] = true
	}
	if len(view.Pending) > 0 {
		return EntryResult{false, "pending_risk_reduction"}
	}
	return EntryResult{Allow: true}
}

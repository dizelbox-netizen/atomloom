package main

import "tradertip/internal/broker"

// Read-only description of the robot's local price condition. It is neither an
// exchange stop order nor authority to submit, resize or otherwise trade.
type positionProtectionView struct {
	State      string  `json:"state"`
	Issue      string  `json:"issue,omitempty"`
	StopPrice  float64 `json:"stopPrice,omitempty"`
	SizingStop float64 `json:"sizingStop,omitempty"`
}

// Caller holds mu after matching the source snapshot to the captured lifecycle.
func (e *Engine) positionProtectionLocked(ticker string, p *ledgerPos) *positionProtectionView {
	unknown := func(issue string) *positionProtectionView {
		return &positionProtectionView{State: "unavailable", Issue: issue}
	}
	if p == nil || p.qty == 0 {
		return unknown("position_unconfirmed")
	}
	if e.accountingIssues[ticker] != "" || e.accountingIssues["*"] != "" || e.submissionHoldLocked(ticker) {
		return unknown("accounting_unconfirmed")
	}
	stop := e.stops[ticker]
	if p.qty < 0 {
		stop = e.shortStops[ticker]
	}
	if !fillNumber(stop) || stop <= 0 {
		return unknown("local_stop_unavailable")
	}
	sizing := 0.0
	if p.qty > 0 {
		if !fillNumber(p.sizingStop) || p.sizingStop < 0 || stop < p.sizingStop {
			return unknown("sizing_stop_inconsistent")
		}
		sizing = p.sizingStop
	}
	return &positionProtectionView{State: "local_stop", StopPrice: stop, SizingStop: sizing}
}

type positionExitView struct {
	State     string `json:"state"`
	Remaining int    `json:"remaining,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

// Export a quantity only when it belongs to the position in this broker snapshot.
func (e *Engine) positionExitViewLocked(p broker.Position, confirmed bool, in exitContinuation) *positionExitView {
	if !confirmed || in.ID == "" || in.Ticker != p.Ticker || in.CreatedAt.IsZero() || in.Remaining <= 0 ||
		in.IsBuy != (p.Qty < 0) || in.Remaining != max(p.Qty, -p.Qty) ||
		e.accountingIssues[p.Ticker] != "" || e.accountingIssues["*"] != "" || e.submissionHoldLocked(p.Ticker) {
		return &positionExitView{State: "unconfirmed"}
	}
	state := "continuing"
	if in.Suspended {
		state = "suspended"
	}
	return &positionExitView{State: state, Remaining: in.Remaining, Reason: in.Reason}
}

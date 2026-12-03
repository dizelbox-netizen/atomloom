package main

import (
	"net/http"
	"net/netip"
	"slices"
	"time"
)

type rejectedBreadthView struct {
	Pending int                      `json:"pending"`
	Rows    []rejectedBreadthOutcome `json:"rows"`
}

func (d *dashboard) apiRejectedEntryOutcomes(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "GET required", http.StatusMethodNotAllowed)
		return
	}
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil || !peer.Addr().Unmap().IsLoopback() {
		http.Error(w, "local connection required", http.StatusForbidden)
		return
	}
	if d.eng == nil || executionEnvironment(d.br) != "SANDBOX" {
		http.Error(w, "Sandbox rejection sampling unavailable", http.StatusServiceUnavailable)
		return
	}
	audit := d.eng.decisionAudit.activeSegment()
	if audit == nil || audit.books == nil {
		http.Error(w, "Sandbox rejection sampling unavailable", http.StatusServiceUnavailable)
		return
	}
	sampler := audit.books
	sampler.mu.Lock()
	rows := append([]rejectedBookOutcome{}, sampler.recentRejected...)
	breadth := rejectedBreadthView{Pending: sampler.breadthPending,
		Rows: append([]rejectedBreadthOutcome{}, sampler.recentBreadth...)}
	pending := len(sampler.rejectedPending) + breadth.Pending
	sampler.mu.Unlock()
	slices.SortFunc(breadth.Rows, func(a, b rejectedBreadthOutcome) int {
		return b.Outcome.Origin.DecisionAt.Compare(a.Outcome.Origin.DecisionAt)
	})
	learning := sampler.rejectedLearning.snapshot(time.Now())
	if learning != nil {
		seen := make(map[string]bool, len(rows))
		for _, row := range rows {
			seen[row.ID] = true
		}
		for _, row := range learning.recent {
			if !seen[row.ID] {
				rows = append(rows, row)
			}
		}
	}
	slices.SortFunc(rows, func(a, b rejectedBookOutcome) int { return b.Origin.DecisionAt.Compare(a.Origin.DecisionAt) })
	rows = rows[:min(len(rows), rejectedBookLimit)]
	count := make(map[string]int)
	for i := range rows {
		rows[i].Status = rows[i].reportedStatus()
		count[rows[i].Status]++
	}
	writeJSON(w, struct {
		Schema              string                `json:"schema"`
		Scope               string                `json:"scope"`
		CashControlRub      int                   `json:"cashControlRub"`
		ReadOnly            bool                  `json:"readOnly"`
		ExecutionAuthorized bool                  `json:"executionAuthorized"`
		Pending             int                   `json:"pending"`
		Counts              map[string]int        `json:"counts"`
		Rows                []rejectedBookOutcome `json:"rows"`
		Learning            *rejectedLearningView `json:"learning,omitempty"`
		PairedBreadth       rejectedBreadthView   `json:"pairedBreadth"`
	}{"sandbox-rejected-entry-outcomes-v1", "recent_independent_book_scenarios", 0, true, false, pending, count, rows, learning, breadth})
}

package main

import (
	"testing"
	"time"
)

func TestExitProposalInvalidationOnPositionFill(t *testing.T) {
	for _, scenario := range []struct {
		name       string
		held, fill int
		buy        bool
	}{{"full-close", 10, 10, false}, {"partial-close", 10, 4, false}, {"scale-in", 10, 2, true}, {"inherited-short-cover", -10, 4, true}} {
		t.Run(scenario.name, func(t *testing.T) {
			b := &fakeBroker{}
			e := manualReduceFixture(t, scenario.held, b)
			proposal := &PendingOrder{ID: "ord1", Ticker: "A", IsBuy: scenario.held < 0, Cover: scenario.held < 0, Shares: 10, Price: 100, Status: statusProposed, PositionLifeID: e.positionLifeLocked("A")}
			working := &PendingOrder{ID: "ord2", Ticker: "A", Shares: 1, Price: 100, Status: statusWorking, Protect: true, OrderID: "broker-working"}
			other := &PendingOrder{ID: "ord3", Ticker: "B", Shares: 1, Price: 100, Status: statusProposed, IsBuy: true}
			entry := &PendingOrder{ID: "ord4", Ticker: "A", Shares: 1, Price: 100, Status: statusProposed, IsBuy: true}
			e.pending = []*PendingOrder{proposal, working, other, entry}
			positionReferenceFill(t, e, scenario.buy, scenario.fill)
			if proposal.Status != statusCanceled || proposal.ErrMsg != stalePositionProposal || proposal.Updated.IsZero() {
				t.Fatal("position fill left an actionable old exit", proposal)
			}
			if working.Status != statusWorking || working.OrderID != "broker-working" || other.Status != statusProposed || entry.Status != statusProposed || b.buys+b.sells != 0 {
				t.Fatal("local proposal invalidation changed a broker order or unrelated entry")
			}
			if err := e.saveStateSerial(); err != nil {
				t.Fatal(err)
			}
			st, err := LoadEngineState(e.statePath)
			if err != nil || st == nil {
				t.Fatal("fill checkpoint lost local invalidation", err)
			}
			// Terminal local proposals are normally pruned from the checkpoint.
			// Persistence must never resurrect one as actionable after the fill.
			for _, row := range st.Pending {
				if row.ID == proposal.ID && row.Status == statusProposed {
					t.Fatal("checkpoint resurrected a canceled exit proposal")
				}
			}
		})
	}
}

func TestExitProposalInvalidationViewForLegacyClosedPosition(t *testing.T) {
	b := &fakeBroker{}
	e := manualReduceFixture(t, 0, b)
	proposal := &PendingOrder{ID: "ord1", Ticker: "A", Shares: 52, Price: 918.91, Status: statusProposed,
		PositionLifeID: "old-runtime-position", Created: time.Now()}
	e.pending = []*PendingOrder{proposal}
	beforeRevision := proposalRevision(proposal)
	for i := 0; i < 2; i++ {
		orders := e.Orders()
		if len(orders) != 1 || orders[0].Status != statusCanceled || orders[0].Revision != "" || orders[0].ErrMsg != stalePositionProposal || len(e.PendingOrders()) != 0 {
			t.Fatal("old closed-position proposal still advertised for confirmation", orders)
		}
	}
	if proposal.Status != statusProposed || proposalRevision(proposal) != beforeRevision || b.buys+b.sells != 0 {
		t.Fatal("GET-style projection rewrote source state or sent an order")
	}
	// An accepted confirmation owns its late-fill adjustment until execution
	// returns. A concurrent UI read must not report that accepted operation as
	// canceled while its owner is shrinking the still-unsubmitted remainder.
	e.ledger["A"].qty = 7
	e.confirmingProposal = proposal
	view := e.Orders()[0]
	if view.Status != statusProposed || view.ErrMsg == stalePositionProposal {
		t.Fatal("accepted confirmation advertised as canceled during its late-fill adjustment", view)
	}
}

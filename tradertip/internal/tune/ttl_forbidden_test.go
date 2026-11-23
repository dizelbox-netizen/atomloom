package tune

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

func TestTuneForbiddenCellTTLOnlyProposes(t *testing.T) {
	lowEvidence(t, MinCellN)
	p := newTestProvider(t, ModeOff)
	past := time.Now().Add(-48 * time.Hour).Format(time.RFC3339)
	cell := (&Cell{Hour: 11, Regime: "волатильность", Liquidity: "высокая >1M", Vol: "средняя 1-3%"}).String()
	ctx := EntryCtx{Hour: 11, Regime: "волатильность", Turnover: 2000000, Vol: 2}
	for i := 0; i < 50; i++ {
		pnl := 100.0
		if i >= 40 {
			pnl = -10
		}
		observeSourceFixture(t, p, ctx, pnl, time.Now())
	}
	p.tbl.Cells[cell].Forbidden = true
	p.tbl.Cells[cell].LastChange = past
	p.tbl.Cells[cell].LastTighten = past
	if err := p.SetMode(ModeApply); err != nil {
		t.Fatal(err)
	}
	observeSourceFixture(t, p, ctx, -10, time.Now())
	if !p.tbl.Cells[cell].Forbidden {
		t.Fatal("Observe removed a ban by age")
	}
	proposal := readPolicyProposal(t, p)
	if proposal.Source != "bandit-ttl" {
		t.Fatalf("missing TTL research request: %+v", proposal)
	}
}

func TestPurgeStaleCreatesExactPlanWithoutApplying(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	p.tbl.Axes["час 11"] = &CellState{Forbidden: true, N: 13, Wins: 9, PnL: 2046}
	p.tbl.Axes["ликв высокая >1M"] = &CellState{Forbidden: true, N: 5, Wins: 4, PnL: 324}
	p.tbl.Axes["час 17"] = &CellState{Forbidden: true, N: 20, Wins: 5, PnL: -3000}
	p.tbl.Axes["час 10"] = &CellState{Forbidden: true, N: 10, Wins: 9, PnL: 500, LastTighten: time.Now().Add(-time.Hour).Format(time.RFC3339)}
	p.tbl.Cells["11ч|empty"] = &CellState{Forbidden: true}
	p.tbl.Cells["17ч|empty"] = &CellState{Forbidden: true}
	before := p.SnapshotTable()
	if n := p.PurgeStale(time.Now()); n != 0 {
		t.Fatal("a research request is not applied")
	}
	proposal := readPolicyProposal(t, p)
	var changes []PolicyDelta
	if err := json.Unmarshal(proposal.Payload, &changes); err != nil {
		t.Fatal(err)
	}
	if len(changes) != 4 {
		t.Fatalf("expected the four historical hypotheses, got %+v", changes)
	}
	for _, c := range changes {
		if !c.Before.Forbidden || c.After.Forbidden || c.Key == "час 10" || c.Key == "час 17" {
			t.Fatalf("incorrect candidate delta: %+v", c)
		}
	}
	after := p.SnapshotTable()
	if !reflect.DeepEqual(before.Axes, after.Axes) || !reflect.DeepEqual(before.Cells, after.Cells) || after.Version != before.Version || len(after.Versions) != 0 {
		t.Fatal("purge changed execution policy or erased observations")
	}
}

func TestTTLSweepPreservesExpiredFreshAndUnknownBans(t *testing.T) {
	for _, mode := range []string{ModeOff, ModeObserve, ModeApply} {
		t.Run(mode, func(t *testing.T) {
			p := newTestProvider(t, mode)
			p.tbl.Cells["expired"] = &CellState{Forbidden: true, N: 50, Wins: 40, LastTighten: time.Now().Add(-48 * time.Hour).Format(time.RFC3339)}
			p.tbl.Axes["fresh"] = &CellState{Forbidden: true, LastTighten: time.Now().Add(-time.Hour).Format(time.RFC3339)}
			p.tbl.Axes["unknown"] = &CellState{Forbidden: true}
			before := p.SnapshotTable()
			p.relaxExpiredForbidden(time.Now())
			after := p.SnapshotTable()
			if !reflect.DeepEqual(before.Cells, after.Cells) || !reflect.DeepEqual(before.Axes, after.Axes) || after.Version != 0 {
				t.Fatal("TTL changed existing restrictions")
			}
			if mode == ModeOff {
				if after.PolicyReview != nil {
					t.Fatal("off created an automatic proposal")
				}
				return
			}
			var changes []PolicyDelta
			proposal := readPolicyProposal(t, p)
			if err := json.Unmarshal(proposal.Payload, &changes); err != nil {
				t.Fatal(err)
			}
			if len(changes) != 1 || changes[0].Key != "expired" || !changes[0].Before.Forbidden || changes[0].After.Forbidden {
				t.Fatalf("incorrect TTL candidate: %+v", changes)
			}
		})
	}
}

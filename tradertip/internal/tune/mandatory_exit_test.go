package tune

import "testing"

func TestMandatoryExitRetiredStopGateCannotMaskRestriction(t *testing.T) {
	p := newTestProvider(t, ModeObserve)
	c := thresholdContext()
	p.tbl.Cells[ctxKeys(c)[0]] = &CellState{Gates: Thresholds{StopVetoAdd: .1}}
	p.tbl.Axes["час 13"] = &CellState{Forbidden: true}
	if !p.Active(c).Forbidden {
		t.Fatal("obsolete stop-veto cell masks the current hour restriction")
	}
}

func TestMandatoryExitRetiredRungIsNotPlanned(t *testing.T) {
	for _, name := range GateRungNames() {
		if name == "stop-veto" {
			t.Fatal("obsolete gate advertised as active")
		}
	}
	if len(buildGateLadder([]string{"stop-veto"})) != 0 {
		t.Fatal("obsolete gate entered active ladder")
	}
	if len(buildGateLadder([]string{"stop-veto", "breadth"})) != 1 {
		t.Fatal("retirement removed a live gate")
	}
}

func TestMandatoryExitMixedLegacyGateRetainsLiveRestrictions(t *testing.T) {
	p := newTestProvider(t, ModeObserve)
	c := thresholdContext()
	p.tbl.Cells[ctxKeys(c)[0]] = &CellState{Gates: Thresholds{StopVetoAdd: .1, MinScoreAdd: .02}}
	p.tbl.Axes["тикер SBER"] = &CellState{Forbidden: true}
	th := p.Active(c)
	if !th.Forbidden || th.MinScoreAdd != .02 {
		t.Fatalf("live restriction lost while retiring veto: %+v", th)
	}
}

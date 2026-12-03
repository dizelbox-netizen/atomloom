package tune

import (
	"math"
	"path/filepath"
	"testing"
	"time"
)

func TestPolicyProfilePinIsRetainedBeforeSetBases(t *testing.T) {
	dir := t.TempDir()
	if err := saveBasesPin(filepath.Join(dir, "tune", "tune-bases.json"), basesPin{Flags: Bases{MinScore: .6}, Pinned: Bases{MinScore: .9}}); err != nil {
		t.Fatal(err)
	}
	p, err := NewLiveProvider(dir, ModeObserve, false)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if p.Bases().MinScore != .9 {
		t.Fatal("retained pin is invisible before a second configuration call")
	}
}

func TestPolicyProfileSnapshotsAreDetachedAndCountersDoNotChangeIdentity(t *testing.T) {
	p := newTestProvider(t, ModeObserve)
	c := thresholdContext()
	p.tbl.Cells[ctxKeys(c)[0]] = &CellState{MinScoreSteps: 1}
	a, err := p.SnapshotExecution(Bases{MinScore: .6})
	if err != nil {
		t.Fatal(err)
	}
	p.tbl.Cells[ctxKeys(c)[0]].N = 10
	p.tbl.Cells[ctxKeys(c)[0]].Wins = 2
	p.tbl.Cells["statistics-only"] = &CellState{N: 5}
	b, err := p.SnapshotExecution(Bases{MinScore: .6})
	if err != nil || a.Info().ID != b.Info().ID {
		t.Fatal("learning counters changed execution identity")
	}
	p.tbl.Cells[ctxKeys(c)[0]].MinScoreSteps = 2
	d, err := p.SnapshotExecution(Bases{MinScore: .6})
	if err != nil || a.Info().ID == d.Info().ID || a.Active(c).MinScoreAdd != .05 || d.Active(c).MinScoreAdd != .1 {
		t.Fatal("snapshot aliased mutable source policy")
	}
}

func TestPolicyProfileModeChangeDoesNotMutateExistingSnapshot(t *testing.T) {
	p := newTestProvider(t, ModeObserve)
	p.tbl.Global = &CellState{Forbidden: true}
	a, err := p.SnapshotExecution(Bases{})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.SetMode(ModeOff); err != nil {
		t.Fatal(err)
	}
	b, err := p.SnapshotExecution(Bases{})
	if err != nil || a.Info().ID == b.Info().ID || !a.Active(EntryCtx{}).Forbidden || b.Active(EntryCtx{}).Forbidden {
		t.Fatal("mode change mutated an already captured decision")
	}
}

func TestPolicyProfileMetadataAndResearchCannotAuthorizeRelease(t *testing.T) {
	p := newTestProvider(t, ModeObserve)
	a, err := p.SnapshotExecution(Bases{MinScore: .6})
	if err != nil {
		t.Fatal(err)
	}
	info := a.Info()
	info.Bases.MinScore = .1
	if a.Info().Bases.MinScore != .6 {
		t.Fatal("caller changed snapshot bases")
	}
	if _, err := p.ProposePolicyChange("test", map[string]any{"stage": "LIVE_APPROVED", "releaseAllowed": true}, time.Now()); err != nil {
		t.Fatal(err)
	}
	b, err := p.SnapshotExecution(Bases{MinScore: .6})
	if err != nil || a.Info().ID != b.Info().ID {
		t.Fatal("research metadata changed execution profile")
	}
}

func TestPolicyProfileRetainedPinAppliesToOffSnapshot(t *testing.T) {
	dir := t.TempDir()
	if err := saveBasesPin(filepath.Join(dir, "tune", "tune-bases.json"), basesPin{Flags: Bases{MinScore: .6}, Pinned: Bases{MinScore: .9}}); err != nil {
		t.Fatal(err)
	}
	p, err := NewLiveProvider(dir, ModeOff, false)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	view, err := p.SnapshotExecution(Bases{MinScore: .6})
	if err != nil || view.Info().Bases.MinScore != .9 || !view.Info().Pinned {
		t.Fatal("off removed a retained base restriction")
	}
}

func TestPolicyProfileInvalidStateCannotCreateSnapshot(t *testing.T) {
	p := newTestProvider(t, ModeObserve)
	p.tbl.Global = &CellState{Gates: Thresholds{CooldownMult: .5}}
	if view, err := p.SnapshotExecution(Bases{}); err == nil || view != nil {
		t.Fatal("invalid policy created usable snapshot")
	}
}

func TestPolicyProfileInvalidBasesHoldEntries(t *testing.T) {
	p := newTestProvider(t, ModeObserve)
	if err := p.SetBases(Bases{MinScore: math.NaN()}); err == nil {
		t.Fatal("invalid bases accepted")
	}
	if p.EntryBlockReason() == "" {
		t.Fatal("configuration failure left entries enabled")
	}
}

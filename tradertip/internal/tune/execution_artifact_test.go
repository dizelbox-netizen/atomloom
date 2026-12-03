package tune

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
)

func TestExecutionArtifactReplaysExactThresholdsAndIsDetached(t *testing.T) {
	p := newTestProvider(t, ModeObserve)
	p.tbl.Global = &CellState{MinScoreSteps: 1}
	p.tbl.Axes["тикер SBER"] = &CellState{Forbidden: true}
	s, err := p.SnapshotExecution(Bases{MinScore: .6})
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseExecutionSnapshot(s.Artifact())
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Info() != s.Info() || parsed.Active(EntryCtx{Ticker: "SBER"}) != s.Active(EntryCtx{Ticker: "SBER"}) {
		t.Fatal("offline policy differs")
	}
	raw := s.Artifact()
	raw[0] = '!'
	p.tbl.Global.MinScoreSteps = 3
	if bytes.Equal(raw, s.Artifact()) || parsed.Active(EntryCtx{Ticker: "OTHER"}).MinScoreAdd != .05 {
		t.Fatal("artifact or decoded policy aliased producer")
	}
}

func TestExecutionArtifactRejectsAlteredSemanticsAndNoncanonicalPayload(t *testing.T) {
	p := newTestProvider(t, ModeObserve)
	s, err := p.SnapshotExecution(Bases{MinScore: .6})
	if err != nil {
		t.Fatal(err)
	}
	var doc executionSnapshotArtifact
	if json.Unmarshal(s.Artifact(), &doc) != nil {
		t.Fatal("fixture")
	}
	for _, change := range []func(*executionSnapshotArtifact){
		func(d *executionSnapshotArtifact) { d.Info.ID = s.Info().ID },
		func(d *executionSnapshotArtifact) { d.Info.Mode = "LIVE" },
		func(d *executionSnapshotArtifact) { d.Info.Version++ },
		func(d *executionSnapshotArtifact) { d.Info.EntryBlocked = true },
		func(d *executionSnapshotArtifact) { d.Info.Bases.MinScore = -1 },
		func(d *executionSnapshotArtifact) { d.Table.Global = &CellState{Gates: Thresholds{CooldownMult: .5}} },
	} {
		var copy executionSnapshotArtifact
		json.Unmarshal(s.Artifact(), &copy)
		change(&copy)
		raw, _ := json.Marshal(copy)
		if got, err := ParseExecutionSnapshot(raw); err == nil || got != nil {
			t.Fatal("altered or risk-weakening policy accepted")
		}
	}
	if _, err := ParseExecutionSnapshot(append(s.Artifact(), '\n')); err == nil {
		t.Fatal("noncanonical bytes silently renamed")
	}
}

func TestExecutionArtifactBusyCaptureNeverWaits(t *testing.T) {
	p := newTestProvider(t, ModeObserve)
	p.mu.Lock()
	s, err := p.TrySnapshotExecution(Bases{})
	p.mu.Unlock()
	if s != nil || !errors.Is(err, ErrExecutionSnapshotBusy) {
		t.Fatal("busy provider did not fail immediately")
	}
	if s, err = p.TrySnapshotExecution(Bases{}); err != nil || s == nil {
		t.Fatal("capture did not recover after busy", err)
	}
}

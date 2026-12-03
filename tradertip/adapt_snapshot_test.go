package main

import (
	"errors"
	"testing"
	"time"

	"tradertip/internal/adaptation"
)

func TestAdaptiveSnapshotMatchesControllerAndOwnsHistory(t *testing.T) {
	at := time.Now()
	a := NewAdaptive(adaptiveConfig{Streak: 1, Scale: .5, BlockWR: .5, MinTrades: 1})
	for _, id := range []string{"0", "1"} {
		a.account(admittedLearningTrade(id, -10, at.Add(-time.Minute)))
	}
	s, err := a.snapshot(at)
	if err != nil {
		t.Fatal(err)
	}
	view, err := adaptation.Parse(s.Artifact())
	if err != nil {
		t.Fatal(err)
	}
	d := view.Evaluate("A", at)
	if d.Scale != a.scale() || d.Blocked != a.blocked("A") || view.Info().Observations != 2 || view.Info().ID != s.Info().ID {
		t.Fatal("detached decision differs from controller")
	}
	a.unblock("A")
	if !view.Evaluate("A", time.Now()).Blocked {
		t.Fatal("controller mutation changed existing snapshot")
	}
	next, err := a.snapshot(time.Now())
	if err != nil || next.Info().ID == s.Info().ID || next.Evaluate("A", time.Now()).Blocked {
		t.Fatal("reset absent from next identity", err)
	}
	if _, err := a.snapshot(at); err == nil {
		t.Fatal("future reset used in historical snapshot")
	}
}

func TestAdaptiveSnapshotBusyAndFutureOutcomesAreUnavailable(t *testing.T) {
	a := adaptiveLosses(1)
	a.mu.Lock()
	_, err := a.snapshot(time.Now())
	a.mu.Unlock()
	if !errors.Is(err, errAdaptiveSnapshotBusy) {
		t.Fatal("snapshot waited or concealed busy state", err)
	}
	if _, err := a.snapshot(time.Now().Add(-time.Hour)); err == nil {
		t.Fatal("future financial outcome entered a historical view")
	}
}

func TestCandidateProfileCapturesAdaptiveOrExplicitBusyState(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	a := adaptiveLosses(1)
	e.SetAdaptive(a)
	view, err := a.snapshot(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	s := mustCandidate(t, e)
	if part := candidatePart(t, s, "adaptive"); part.State != "CAPTURED" || part.ID != view.Info().ID {
		t.Fatal("adaptive bytes missing from composition", part)
	}
	a.mu.Lock()
	busy := mustCandidate(t, e)
	a.mu.Unlock()
	if part := candidatePart(t, busy, "adaptive"); part.State != "UNAVAILABLE" || part.Issue != "snapshot_busy" || part.ID != "" {
		t.Fatal("busy state reused a previous adaptive identity", part)
	}
	if s.Info().ExecutionAuthorized || s.Info().FullProfileReady {
		t.Fatal("snapshot gave trading authority")
	}
}

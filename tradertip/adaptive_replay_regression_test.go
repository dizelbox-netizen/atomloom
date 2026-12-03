package main

import (
	"testing"
	"time"

	"tradertip/internal/risk"
)

func adaptiveReplayLosses(t *testing.T) *adaptive {
	t.Helper()
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .25})
	now := time.Now()
	a.onDayStart(now)
	a.account(admittedLearningTrade("source-loss-1", -10, now.Add(-time.Minute)))
	a.account(admittedLearningTrade("source-loss-2", -10, now.Add(-time.Second)))
	if a.scale() != .25 {
		t.Fatal("negative source control absent", a.status())
	}
	return a
}

func TestAdaptiveReplayRestoredLowerStreakCannotIncreaseRisk(t *testing.T) {
	a := adaptiveReplayLosses(t)
	saved := a.stateJSON()
	saved.LossStreak = 0
	restored := NewAdaptive(a.cfg)
	restored.restore(saved)
	if restored.scale() > .25 {
		t.Fatal("internally bounded saved streak erased actual consecutive losses", restored.status())
	}
}

func TestAdaptiveReplayDayStartPreservesObservedCurrentDayLosses(t *testing.T) {
	now := time.Now().In(risk.MSK)
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, risk.MSK)
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .25})
	a.onDayStart(day.AddDate(0, 0, -1))
	a.account(admittedLearningTrade("morning-loss-1", -10, day.Add(time.Nanosecond)))
	a.account(admittedLearningTrade("morning-loss-2", -10, day.Add(2*time.Nanosecond)))
	a.onDayStart(now)
	if a.scale() > .25 {
		t.Fatal("late first Cycle erased already observed current-day losses", a.status())
	}
}

func TestAdaptiveReplayOldDayCannotResetCurrentStreak(t *testing.T) {
	a := adaptiveReplayLosses(t)
	before := a.day
	a.onDayStart(time.Now().AddDate(0, 0, -1))
	if a.scale() > .25 || !a.day.Equal(before) {
		t.Fatal("old day reset current risk controller", a.status(), a.day)
	}
}

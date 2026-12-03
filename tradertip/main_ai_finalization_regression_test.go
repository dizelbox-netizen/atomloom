package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"tradertip/internal/aistrat"
)

func TestAIFinalizationLegacyKeepsLateSessionObservation(t *testing.T) {
	staged, release := make(chan struct{}), make(chan struct{})
	var stageOnce, releaseOnce sync.Once
	ai, cfg, _, _ := enabledModulesAI(t, t.TempDir(), func(message string) {
		if strings.Contains(message, "catch-up staged day") {
			stageOnce.Do(func() { close(staged) })
			<-release
		}
	})
	defer releaseOnce.Do(func() { close(release) })
	day := time.Now().In(mskZone).AddDate(0, 0, -1)
	raw, err := cfg.Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	enabledModulesRaw(t, raw, day, "SBER", 100)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	checked := false
	deadline := time.Now().Add(3 * time.Second)
	clock := func() time.Time {
		calls++
		observedJob := false
		select {
		case <-staged:
			observedJob = true
		default:
		}
		if !checked && (observedJob || time.Now().After(deadline)) {
			checked = true
			at := time.Date(day.Year(), day.Month(), day.Day(), 23, 20, 0, 0, mskZone)
			// The existing recorder builds indicator-bearing raw rows. Include
			// enough context so missing output cannot be blamed on warmup.
			var bars []aistrat.Bar
			for i := 79; i >= 0; i-- {
				bars = append(bars, aistrat.Bar{Time: at.Add(-time.Duration(i) * time.Minute), Open: 100, High: 100, Low: 100, Close: 100, Volume: 10})
			}
			ai.ProcessCandlesAt("EXTRA", bars, 1, at.Add(time.Minute))
			_, readErr := os.Stat(filepath.Join(raw, day.Format("2006/01/02"), "EXTRA.txt"))
			if readErr != nil || !ai.RawRecordingStatus().Running {
				t.Errorf("automatic research late observation: observed_job=%v running=%v archive_error=%v", observedJob, ai.RawRecordingStatus().Running, readErr)
			}
			releaseOnce.Do(func() { close(release) })
			cancel()
		}
		return time.Date(day.Year(), day.Month(), day.Day(), 23, 11, 0, 0, mskZone)
	}
	runAIClock(ctx, nil, nil, ai, 1, time.Millisecond, clock)
	if calls < 3 || !checked {
		t.Fatal("actual polling loop did not reach the second observation")
	}
}

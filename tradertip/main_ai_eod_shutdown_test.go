package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"tradertip/internal/moex"
)

func TestAIScheduledEODShutdownJoinsActualWorkflow(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	ai, cfg, _, _ := enabledModulesAI(t, t.TempDir(), func(message string) {
		if strings.Contains(message, "catch-up staged day") {
			close(entered)
			<-release
		}
	})
	day := time.Now().In(mskZone).AddDate(0, 0, -1)
	raw, err := cfg.Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	enabledModulesRaw(t, raw, day, "SBER", 100)
	if err := ai.ReopenDay(); err != nil {
		t.Fatal(err)
	}
	if err := ai.ReopenDay(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	today := time.Now().In(mskZone)
	scheduled := time.Date(today.Year(), today.Month(), today.Day(), 12, 0, 0, 0, mskZone)
	// Market observation uses the real clock even when the scheduler has a
	// simulated midday. A synthetic future candle is correctly refused at night.
	closedAt := time.Now().Truncate(time.Minute).Add(-10 * time.Minute)
	source := aiClosedSource{bars: []moex.Candle{{Begin: closedAt, Open: 100, High: 100, Low: 100, Close: 100, Volume: 10}}}
	calls := 0
	go func() {
		runAIClock(ctx, source, []Stock{{Ticker: "SBER"}}, ai, 1, time.Millisecond, func() time.Time {
			calls++
			// A transient recorder lock legitimately restarts the quiet period.
			// Keep distinct successful polls after that reset, within one date.
			return scheduled.Add(time.Duration(min(calls, 3900)) * 10 * time.Second)
		})
		close(done)
	}()
	// Cancellation and the release handshake must precede TempDir cleanup even
	// when setup times out. Otherwise the worker may still be publishing files.
	t.Cleanup(func() {
		cancel()
		once.Do(func() { close(release) })
		select {
		case <-done:
		case <-time.After(30 * time.Second):
			t.Error("scheduled EOD worker did not stop during cleanup")
		}
	})
	select {
	case <-entered:
	case <-time.After(30 * time.Second): // includes filesystem setup of the research workflow
		t.Fatalf("actual scheduled EOD did not enter the workflow: finalization=%+v research=%+v", ai.FinalizationStatus(), ai.LatestResearchStatus(context.Background()))
	}
	cancel()
	select {
	case <-done:
		t.Error("polling returned with a detached EOD still blocked")
	case <-time.After(30 * time.Millisecond):
	}
	once.Do(func() { close(release) })
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("polling failed to join canceled EOD")
	}
	path := filepath.Join(cfg.BaseDir(), "training-store", "current.json")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("canceled scheduled workflow published staged labels", err)
	}
	if ai.EODRuns() != 0 || ai.Trained() || ai.DatasetSize() != 0 || ai.RawRecordingStatus().Running {
		t.Fatal("shutdown trained or left recording running")
	}
}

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

func TestAIManagedStartupShutdownJoinsActualWorkflow(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	ai, cfg, _, _ := enabledModulesAI(t, t.TempDir(), func(message string) {
		if strings.Contains(message, "catch-up staged day") {
			close(entered)
			<-release
		}
	})
	now := time.Now().In(mskZone)
	clock := func() time.Time { return time.Date(now.Year(), now.Month(), now.Day(), 12, 0, 0, 0, mskZone) }
	stop := startAIPollingClock(context.Background(), aiCollector{}, nil, ai, 1, time.Millisecond, true, clock)
	defer func() { once.Do(func() { close(release) }); stop() }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("managed startup did not enter real classifier workflow")
	}
	done := make(chan struct{})
	go func() { stop(); close(done) }()
	select {
	case <-done:
		t.Error("application stop returned with detached startup still blocked")
	case <-time.After(30 * time.Millisecond):
	}
	once.Do(func() { close(release) })
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("application stop failed to join startup")
	}
	if _, err := os.Stat(filepath.Join(cfg.BaseDir(), "training-store", "current.json")); !os.IsNotExist(err) {
		t.Fatal("canceled managed startup published staged labels", err)
	}
	if ai.Trained() || ai.EODRuns() != 0 || ai.RawRecordingStatus().Running {
		t.Fatal("joined application retained training/recording work")
	}
}

func TestAIManagedProfilesOnlyPreservesNoCatchupOption(t *testing.T) {
	ready := make(chan struct{})
	var once sync.Once
	ai, cfg, _, _ := enabledModulesAI(t, t.TempDir(), func(message string) {
		if strings.Contains(message, "профили пересобраны") {
			once.Do(func() { close(ready) })
		}
	})
	now := time.Now().In(mskZone)
	clock := func() time.Time { return time.Date(now.Year(), now.Month(), now.Day(), 12, 0, 0, 0, mskZone) }
	stop := startAIPollingClock(context.Background(), aiCollector{}, nil, ai, 1, time.Millisecond, false, clock)
	defer stop()
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		t.Fatal("profiles-only managed startup did not finish")
	}
	stop()
	for _, rel := range []string{"training-store/current.json", "forecast-store/current.json", "catchup-work/progress.json"} {
		if _, err := os.Stat(filepath.Join(cfg.BaseDir(), filepath.FromSlash(rel))); !os.IsNotExist(err) {
			t.Fatal("no-catchup option admitted historical model fit", rel, err)
		}
	}
	if ai.Trained() || ai.RawRecordingStatus().Running {
		t.Fatal("managed stop left a model fit or recording")
	}
}

func TestAIManagedStartupResumesProfilesOnPollingTick(t *testing.T) {
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	cfg.CatchUpWork.MaxRows = 620
	raw := filepath.Join(cfg.BaseDir(), "raw")
	now := time.Now().In(mskZone)
	for _, ticker := range []string{"FESH", "SBER"} {
		enabledModulesRaw(t, raw, now.AddDate(0, 0, -1), ticker, 100)
	}
	ready := make(chan struct{})
	ai := aistrat.NewAIStrategy(cfg, func(message string) {
		if strings.HasPrefix(message, "[aistrat] профили пересобраны:") {
			close(ready)
		}
	})
	clock := func() time.Time { return time.Date(now.Year(), now.Month(), now.Day(), 12, 0, 0, 0, mskZone) }
	stop := startAIPollingClock(context.Background(), aiCollector{}, nil, ai, 1, 10*time.Millisecond, false, clock)
	defer stop()
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		t.Fatal("managed startup did not resume after exhausting the first budget")
	}
	if q := ai.Info().ShapeHistoryQuality; q.SelectedFiles != 2 || q.InputID == "" {
		t.Fatalf("missing completed profile inspection: %+v", q)
	}
}

func TestAIManagedStartupResumesCatchUpOnPollingTick(t *testing.T) {
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	cfg.Model.CatchUpWindowDays = 1
	cfg.CatchUpWork.MaxRows = 650
	now := time.Now().In(mskZone)
	raw := filepath.Join(cfg.BaseDir(), "raw")
	for _, ticker := range []string{"FESH", "SBER"} {
		enabledModulesRaw(t, raw, now.AddDate(0, 0, -2), ticker, 100)
	}
	ready := make(chan struct{})
	var once sync.Once
	ai := aistrat.NewAIStrategy(cfg, func(message string) {
		if strings.HasPrefix(message, "фоновая сверка завершена:") {
			once.Do(func() { close(ready) })
		}
	})
	if err := ai.SaveModel(); err != nil {
		t.Fatal(err)
	}
	clock := func() time.Time { return time.Date(now.Year(), now.Month(), now.Day(), 12, 0, 0, 0, mskZone) }
	stop := startAIPollingClock(context.Background(), aiCollector{}, nil, ai, 1, 10*time.Millisecond, true, clock)
	defer stop()
	select {
	case <-ready:
	case <-time.After(10 * time.Second):
		t.Fatal("the startup owner did not complete the resumed catch-up")
	}
	if work := ai.CatchUpWorkStatus(context.Background()); work.ForecastPending || work.ShapesPending || work.ForecastReview == nil || work.State != "acknowledged" {
		t.Fatalf("missing forecast review or shape acknowledgement: %+v", work)
	}
}

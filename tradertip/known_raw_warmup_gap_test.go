package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
	"tradertip/internal/aistrat"
)

func TestKnownRawWarmupGapRetainsValidOHLCV(t *testing.T) {
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	ai := aistrat.NewAIStrategy(cfg, nil)
	if err := ai.ReopenDay(); err != nil {
		t.Fatal(err)
	}
	defer ai.FlushRecordingContext(context.Background())
	at := time.Now()
	end := at.Truncate(time.Minute).Add(-time.Minute)
	row := aistrat.Bar{Time: end, DurationMinutes: 1, Open: 100, High: 100, Low: 100, Close: 100, Volume: 10}
	ai.ProcessCandlesAt("SYNTH", []aistrat.Bar{row}, 1, at)
	var control []aistrat.Bar
	for i := 79; i >= 0; i-- {
		b := row
		b.Time = end.Add(-time.Duration(i) * time.Minute)
		control = append(control, b)
	}
	ai.ProcessCandlesAt("CONTEXT", control, 1, at)
	folder := filepath.Join(cfg.BaseDir(), "raw", end.In(mskZone).Format("2006/01/02"))
	if _, err := os.Stat(filepath.Join(folder, "CONTEXT.txt")); err != nil {
		t.Fatal("healthy writer positive control failed", err)
	}
	if _, err := os.Stat(filepath.Join(folder, "SYNTH.txt")); err != nil {
		t.Fatal("valid closed OHLCV was discarded because indicator warmup is unavailable", err)
	}
}

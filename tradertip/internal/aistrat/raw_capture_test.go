package aistrat

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"tradertip/internal/strategy"
)

func rawCaptureStrategy(t *testing.T) (*AIStrategy, Config, time.Time) {
	t.Helper()
	cfg := trainingTestConfig(t)
	s := NewAIStrategy(cfg, nil)
	if err := s.ReopenDay(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.FlushRecordingContext(context.Background()); err != nil {
			t.Error(err)
		}
	})
	return s, cfg, forecastDate(time.Now())
}

func TestRawCaptureSingletonAndWholeWindow(t *testing.T) {
	s, cfg, day := rawCaptureStrategy(t)
	rows := rawCaptureRows(day, 80, 1)
	first := rows[0].Bar
	s.ProcessCandlesAt("SINGLE", []Bar{first}, 1, first.Time.Add(time.Minute))
	bars := make([]Bar, len(rows))
	for i := range rows {
		bars[i] = rows[i].Bar
	}
	at := bars[len(bars)-1].Time.Add(time.Minute)
	s.ProcessCandlesAt("SYNTH", bars, 1, at)
	s.ProcessCandlesAt("SYNTH", bars, 1, at)
	got, err := readRawTrainingDay(cfg, day)
	if err != nil || len(got) != 81 {
		t.Fatal("missing warmup rows or duplicate rolling window", len(got), err)
	}
	for _, r := range got {
		if r.Observation.Schema != RawOHLCVSchema || len(r.Ind) != 0 || len(r.Strats) != 0 {
			t.Fatal("capture invented features")
		}
	}
	if len(s.DayBars(day, "SYNTH")) != 80 || s.Trained() {
		t.Fatal("warmup capture changed training state")
	}
}

func TestRawCaptureRejectsFormingInvalidAndDuplicateInput(t *testing.T) {
	for _, kind := range []string{"forming", "future", "invalid", "duplicate", "interval", "order"} {
		t.Run(kind, func(t *testing.T) {
			s, cfg, day := rawCaptureStrategy(t)
			row := rawCaptureRows(day, 1, 1)[0].Bar
			at := row.Time.Add(time.Minute)
			bars := []Bar{row}
			want := 0
			switch kind {
			case "forming":
				at = row.Time.Add(30 * time.Second)
			case "future":
				at = row.Time.Add(-time.Minute)
			case "invalid":
				bars[0].High = 1
			case "duplicate":
				bars = append(bars, row)
			case "interval":
				bars[0].DurationMinutes = 5
			case "order":
				older := row
				older.Time = older.Time.Add(-time.Minute)
				bars = append(bars, older)
			}
			s.ProcessCandlesAt("SYNTH", bars, 1, at)
			path := filepath.Join(cfg.BaseDir(), "raw", day.Format("2006/01/02"), "SYNTH.txt")
			if raw, err := os.ReadFile(path); !os.IsNotExist(err) || len(raw) != want {
				t.Fatal("invalid/unavailable source was archived", string(raw), err)
			}
		})
	}
}

func TestRawCaptureBackfillKeepsWarmupAndIntervals(t *testing.T) {
	for _, mode := range []string{"raw", "labeled"} {
		t.Run(mode, func(t *testing.T) {
			cfg := trainingTestConfig(t)
			s := NewAIStrategy(cfg, nil)
			day := forecastDate(time.Now()).AddDate(0, 0, -3)
			row := rawCaptureRows(day, 1, 5)[0]
			if mode == "raw" {
				if n := s.WriteRawBackfill(row.Ticker, []Bar{row.Bar}, ""); n != 1 {
					t.Fatal("raw-only singleton count", n)
				}
			} else {
				if n := s.BackfillTickerAt(row.Ticker, []Bar{row.Bar}, 5, row.Bar.Time.Add(5*time.Minute)); n != 0 {
					t.Fatal("warmup invented labels", n)
				}
			}
			got, err := readRawTrainingDay(cfg, day)
			if err != nil || len(got) != 1 || !reflect.DeepEqual(got[0], row) {
				t.Fatal("backfill discarded warmup or interval", got, err)
			}
			if s.WriteRawBackfill("../BAD", []Bar{row.Bar}, "") != 0 || s.BackfillTickerAt("../BAD", []Bar{row.Bar}, 5, time.Now()) != 0 {
				t.Fatal("unsafe ticker accepted")
			}
		})
	}
}

func TestRawCaptureHistoricalRebuildIsCausal(t *testing.T) {
	cfg := trainingTestConfig(t)
	cfg.AnalysisIntervalMin = 5
	s := NewAIStrategy(cfg, nil)
	day := forecastDate(time.Now()).AddDate(0, 0, -3)
	rows := rawCaptureRows(day, 600, 1)
	bars := make([]Bar, len(rows))
	for i := range rows {
		bars[i] = rows[i].Bar
	}
	if n := s.WriteRawBackfill("SYNTH", bars, ""); n != 600 {
		t.Fatal("warmup backfill loss", n)
	}
	input, report, err := readHistoricalDays(filepath.Join(cfg.BaseDir(), "raw"), 5, day, day.AddDate(0, 0, 1))
	if err != nil || len(input) != 1 || len(report.Files) != 1 || report.Files[0].Rows != 600 {
		t.Fatal("strict historical raw-only input", err, report)
	}
	recs, _, err := s.analyzeAt("SYNTH", bars, 1, day.AddDate(0, 0, 1), true)
	if err != nil || len(recs) == 0 {
		t.Fatal("expected causal feature control", err)
	}
	// Both the archive and source reconstruct from exactly the same prefix.
	archived, err := readCatchUpTicker(context.Background(), cfg, day, "SYNTH", map[string]string{})
	if err != nil || len(archived) != 600 {
		t.Fatal("classifier archive reader", err)
	}
	cutoff := day.Add(16 * time.Hour)
	a, _, err := s.analyzeAt("SYNTH", archived, 1, cutoff, true)
	if err != nil || len(a) == 0 {
		t.Fatal("prefix reconstruction", err)
	}
	b, _, err := s.analyzeAt("SYNTH", bars[:360], 1, cutoff, true)
	if err != nil || !reflect.DeepEqual(a, b) {
		t.Fatal("archive/source prefix mismatch or future leakage", err)
	}
	for _, r := range a {
		if _, err := BuildFeaturesChecked(cfg, r); err != nil || r.Observation.Schema != DenseFeatureSchema {
			t.Fatal("reconstructed features ineligible", err)
		}
	}
	// Exercise the actual classifier catch-up, including independent strategy state.
	expected := s.makeRecordsWith("SYNTH", resampleBarsToMin(bars, 5), strategy.NewSet(strategy.SetConfig{}))
	want := s.anl.TrainingBars(expected)
	got, err := s.labelCatchUpDay(context.Background(), day, map[string]string{})
	if err != nil || len(got) == 0 || !reflect.DeepEqual(got, want) {
		t.Fatal("classifier reconstruction changed features/labels", len(got), len(want), err)
	}
	for _, r := range got {
		if strings.Contains(encodeDatasetLine(r), "@raw:") {
			t.Fatal("raw capture bypassed causal feature reconstruction")
		}
	}
}

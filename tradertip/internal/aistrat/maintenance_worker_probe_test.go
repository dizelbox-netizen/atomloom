package aistrat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMaintenanceWorkerProbeReviewBoundary(t *testing.T) {
	for _, mode := range []string{"save", "reset", "invalidate", "backfill"} {
		t.Run(mode, func(t *testing.T) {
			cfg := trainingTestConfig(t)
			cfg.AnalysisIntervalMin, cfg.Model.ValDays = 1, 0
			rows := []LabeledBar{trainingTestRow(0), trainingTestRow(1)}
			if err := NewDayAnalyzer(cfg, nil, nil).AppendToDataset(rows); err != nil {
				t.Fatal(err)
			}
			s := NewAIStrategy(cfg, nil)
			s.dataset = rows
			if _, err := cfg.Dir("raw"); err != nil {
				t.Fatal(err)
			}
			workerLegacyHold(t, s, forecastDate(time.Now()).AddDate(0, 0, -3))
			before := catchUpView(t, cfg).id
			beforeModel, beforeSize := s.mdl, s.DatasetSize()
			barrierPath := filepath.Join(dailyBarrierRoot(cfg), "current.json")
			barrier, err := os.ReadFile(barrierPath)
			if err != nil {
				t.Fatal(err)
			}
			rawBefore, _, err := fullRelabelDaysContext(context.Background(), cfg)
			if err != nil {
				t.Fatal(err)
			}
			imported := 0
			var cause error
			switch mode {
			case "save":
				cause = s.SaveModel()
			case "reset":
				cause = s.ResetTrainingData()
			case "invalidate":
				from := forecastDate(trainingTestRow(0).Bar.Time)
				cause = s.InvalidateTrainingCoverage(from, from.Add(24*time.Hour))
			case "backfill":
				bars := replayRegressionBars()
				imported = s.BackfillTickerAt("SBER", bars, 1, bars[len(bars)-1].Time.Add(time.Minute))
			}
			after := catchUpView(t, cfg).id
			afterBarrier, err := os.ReadFile(barrierPath)
			if err != nil {
				t.Fatal(err)
			}
			rawAfter, _, err := fullRelabelDaysContext(context.Background(), cfg)
			if err != nil {
				t.Fatal(err)
			}
			x, _ := json.Marshal(rawBefore)
			y, _ := json.Marshal(rawAfter)
			if before != after || beforeModel != s.mdl || beforeSize != s.DatasetSize() || imported != 0 || !bytes.Equal(x, y) || !bytes.Equal(barrier, afterBarrier) {
				t.Fatalf("review bypass: mode=%s training_changed=%t model_changed=%t dataset=%d->%d imported=%d raw_changed=%t barrier_changed=%t err=%v", mode, before != after, beforeModel != s.mdl, beforeSize, s.DatasetSize(), imported, !bytes.Equal(x, y), !bytes.Equal(barrier, afterBarrier), cause)
			}
			if mode != "backfill" && !errors.Is(cause, ErrDailyResearchReview) {
				t.Fatal("missing explicit review refusal", mode, cause)
			}
		})
	}
}

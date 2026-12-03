package aistrat

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStartupShapeHistoryResumesWithSameProfileQuality(t *testing.T) {
	cfg := trainingTestConfig(t)
	cfg.Shape.Days, cfg.Shape.MinDays, cfg.Shape.PathEnabled = 5, 2, false
	cfg.CatchUpWork.MaxRows = 150
	root, today := filepath.Join(cfg.BaseDir(), "raw"), forecastTrainingDay()
	for offset := 1; offset <= 5; offset++ {
		forecastTrainingFile(t, root, today.AddDate(0, 0, -offset), "SBER", 5, -1)
	}
	forecastTrainingFile(t, root, today.AddDate(0, 0, -1), "FESH", 5, 30)
	s := NewAIStrategy(cfg, nil)
	ctx := context.Background()
	if err := s.refreshShapesAt(today.AddDate(0, 0, -2)); err != nil {
		t.Fatal(err)
	}
	old := s.Info().ShapeHistoryQuality
	if old.InputID == "" || s.shape("SBER") == nil {
		t.Fatal("missing baseline profile")
	}
	defer s.FlushRecordingContext(ctx)
	passes := 0
	for ; passes < 5; passes++ {
		err := s.StartupResearchContext(ctx, false)
		if err == nil {
			break
		}
		if !errors.Is(err, ErrShapeRefreshPending) || !errors.Is(err, ErrWorkBudget) {
			t.Fatal(err)
		}
		if s.Info().ShapeHistoryQuality != old {
			t.Fatal("unfinished startup replaced the last complete profile set")
		}
		if status := s.LatestResearchStatus(ctx); status.State != "deferred" || status.Issue != "resource_deferred" {
			t.Fatalf("missing resource evidence: %+v", status)
		}
	}
	if passes < 2 || passes == 5 || s.startupShapes != nil {
		t.Fatalf("expected multiple passes followed by a clean finish, deferred passes=%d", passes)
	}
	window, _ := shapeHistoryWindow(cfg.Shape.Days)
	input, err := readShapeDays(root, cfg.AnalysisIntervalMin, window, today)
	if err != nil {
		t.Fatal(err)
	}
	input.quality.ProfileTickerDays = 5
	if got := s.Info().ShapeHistoryQuality; got != input.quality || got.ExcludedGaps != 1 {
		t.Fatalf("resumed quality %+v differs from full quality %+v", got, input.quality)
	}
	if profile := s.shape("SBER"); profile == nil || profile.nDays != 5 {
		t.Fatal("fresh profile was not installed")
	}
	if status := s.LatestResearchStatus(ctx); status.State != "completed" {
		t.Fatalf("missing completed receipt: %+v", status)
	}
}

func TestStartupShapeHistoryRechecksCapturedBytesAndMembership(t *testing.T) {
	for _, change := range []string{"none", "earlier_file", "added", "removed", "changed"} {
		t.Run(change, func(t *testing.T) {
			cfg := trainingTestConfig(t)
			root, today := filepath.Join(cfg.BaseDir(), "raw"), forecastTrainingDay()
			yesterday := today.AddDate(0, 0, -1)
			path := forecastTrainingFile(t, root, yesterday, "SBER", 5, -1)
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			s := NewAIStrategy(cfg, nil)
			limits := WorkLimits{MaxInputBytes: int64(len(data))}
			if change == "earlier_file" {
				forecastTrainingFile(t, root, yesterday, "VTBR", 5, -1)
			}
			refresh := func(limits WorkLimits) error {
				ctx, cancel, _, err := newWorkContext(context.Background(), limits)
				if err != nil {
					t.Fatal(err)
				}
				defer cancel()
				return s.refreshStartupShapesContext(ctx, today)
			}
			if err := refresh(limits); !errors.Is(err, ErrShapeRefreshPending) || s.shapeHistoryID != "" {
				t.Fatal("expected an unpublished continuation", err)
			}
			switch change {
			case "earlier_file":
				forecastTrainingFile(t, root, yesterday, "FESH", 5, -1)
			case "added":
				forecastTrainingFile(t, root, yesterday, "VTBR", 5, -1)
			case "removed":
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			case "changed":
				if err := os.WriteFile(path, append(data, '\n'), 0600); err != nil {
					t.Fatal(err)
				}
			}
			err = refresh(DefaultWorkLimits())
			if change == "none" {
				if err != nil || s.shapeHistoryID == "" || s.startupShapes != nil {
					t.Fatal("verification-only pass did not publish", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "changed") || s.shapeHistoryID != "" || s.startupShapes != nil {
				t.Fatal("published or kept stale historical data", err)
			}
			if err := refresh(DefaultWorkLimits()); err != nil || s.shapeHistoryID == "" {
				t.Fatal("fresh scan rejected an updated source", err)
			}
		})
	}
}

func TestStartupShapeHistoryStopsWhenOneFileCannotFit(t *testing.T) {
	cfg := trainingTestConfig(t)
	s := NewAIStrategy(cfg, nil)
	root, today := filepath.Join(cfg.BaseDir(), "raw"), forecastTrainingDay()
	forecastTrainingFile(t, root, today.AddDate(0, 0, -1), "SBER", 5, -1)
	ctx, cancel, _, err := newWorkContext(context.Background(), WorkLimits{MaxRows: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	if err := s.refreshStartupShapesContext(ctx, today); !errors.Is(err, ErrWorkBudget) || errors.Is(err, ErrShapeRefreshPending) || s.startupShapes != nil {
		t.Fatal("unworkable file would keep the startup worker retrying", err)
	}
}

func TestStartupShapeHistoryRejectsAChangeAfterPartialVerification(t *testing.T) {
	if !relabelStableRawIdentity {
		t.Skip("platform does not provide stable change times")
	}
	cfg := trainingTestConfig(t)
	s := NewAIStrategy(cfg, nil)
	root, today := filepath.Join(cfg.BaseDir(), "raw"), forecastTrainingDay()
	yesterday := today.AddDate(0, 0, -1)
	first := forecastTrainingFile(t, root, yesterday, "FESH", 5, -1)
	second := forecastTrainingFile(t, root, yesterday, "SBER", 5, -1)
	stat, err := os.Stat(first)
	if err != nil {
		t.Fatal(err)
	}
	other, err := os.Stat(second)
	if err != nil {
		t.Fatal(err)
	}
	refresh := func() error {
		// Parse both files in the first pass and verify one file per later pass.
		limit := stat.Size() + other.Size()
		if s.startupShapes != nil {
			limit = stat.Size()
			if other.Size() > limit {
				limit = other.Size()
			}
		}
		ctx, cancel, _, err := newWorkContext(context.Background(), WorkLimits{MaxInputBytes: limit})
		if err != nil {
			t.Fatal(err)
		}
		defer cancel()
		return s.refreshStartupShapesContext(ctx, today)
	}
	if err := refresh(); !errors.Is(err, ErrShapeRefreshPending) || !s.startupShapes.scanned {
		t.Fatal("expected verification to be deferred", err)
	}
	if err := refresh(); !errors.Is(err, ErrShapeRefreshPending) || len(s.startupShapes.verified) != 1 {
		t.Fatal("expected one fully verified file", err)
	}
	data, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}
	data[len(data)-1] = ' '
	if err := os.WriteFile(first, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(first, stat.ModTime(), stat.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := refresh(); err == nil || !strings.Contains(err.Error(), "changed after verification") || s.shapeHistoryID != "" || s.startupShapes != nil {
		t.Fatal("verified stamp did not detect the same-size update with a restored mtime", err)
	}
}

func TestStartupShapeHistoryResetsOnChangedDay(t *testing.T) {
	cfg := trainingTestConfig(t)
	cfg.Shape.Days = 1
	s := NewAIStrategy(cfg, nil)
	root, today := filepath.Join(cfg.BaseDir(), "raw"), forecastTrainingDay()
	window, _ := shapeHistoryWindow(cfg.Shape.Days)
	boundary := today.AddDate(0, 0, -window)
	forecastTrainingFile(t, root, boundary, "SBER", 5, -1)
	forecastTrainingFile(t, root, today, "SBER", 5, -1)
	forecastTrainingFile(t, root, today.AddDate(0, 0, -1), "SBER", 5, -1)
	ctx, cancel, _, err := newWorkContext(context.Background(), WorkLimits{MaxRows: 61})
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	if err := s.refreshStartupShapesContext(ctx, today); !errors.Is(err, ErrShapeRefreshPending) {
		t.Fatal("expected staged work from the previous window", err)
	}
	tomorrow := today.AddDate(0, 0, 1)
	want, err := readShapeDays(root, cfg.AnalysisIntervalMin, window, tomorrow)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.refreshStartupShapesContext(context.Background(), tomorrow); err != nil || s.shapeHistoryID != want.quality.InputID || s.shapeHistoryQuality.SelectedFiles != 2 {
		t.Fatal("new window was not selected from scratch", err)
	}
}

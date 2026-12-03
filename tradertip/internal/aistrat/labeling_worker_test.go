package aistrat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func labelingWorkerFixture(t *testing.T) (*AIStrategy, Config) {
	t.Helper()
	cfg := trainingTestConfig(t)
	root, err := cfg.Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct {
		day    int
		ticker string
		base   float64
	}{
		{3, "SBER", 200}, {4, "SBER", 200}, {17, "SBER", 100}, {18, "SBER", 100}, {17, "GAZP", 400}, {18, "GAZP", 400},
	} {
		day := time.Date(2026, 10, item.day, 10, 0, 0, 0, mskZone)
		dir := filepath.Join(root, day.Format("2006/01/02"))
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		var raw strings.Builder
		for i := 0; i <= 530; i++ {
			price := item.base * (1 + .02*math.Sin(float64(i)*math.Pi/60))
			fmt.Fprintf(&raw, "%s\t%.6f\t%.6f\t%.6f\t%.6f\t100\t@raw:{\"schema\":\"raw_ohlcv_shares_v2\",\"intervalMinutes\":1}\n", day.Add(time.Duration(i)*time.Minute).Format(time.RFC3339), price, price*1.0001, price*.9999, price)
		}
		if err := os.WriteFile(filepath.Join(dir, item.ticker+".txt"), []byte(raw.String()), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return NewAIStrategy(cfg, nil), cfg
}

func TestLabelingWorkerFullMathAndLineage(t *testing.T) {
	s, cfg := labelingWorkerFixture(t)
	result, err := s.LabelAllAndRetrainContext(context.Background())
	if err != nil || result.Error != "" || !result.ModelUpdated || !result.DatasetUpdated || !result.WorkflowComplete || result.Days != 4 || result.ProcessedDays != 4 || result.RemainingDays != 0 || result.Points != 168 || result.Train != 47 || result.Val != 121 {
		t.Fatal(result, err)
	}
	rows, err := s.LoadDatasetFromDisk(time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	if labelingContextControlHash(t, raw, "base") != "2bdd228aeb27067198d13510ff82a27aa6b8a35d4b3ff6949b380e08dc042f25" {
		t.Fatalf("old full-history numerical control changed: %s", trainingHash(raw))
	}
	if result.Eval == nil || result.Eval.N != 121 || result.Eval.Confusion != [3][3]int{{0, 0, 3}, {0, 0, 3}, {0, 0, 115}} || result.Net == nil || result.Net.Available {
		t.Fatal("original classification/diagnostic arithmetic changed", result)
	}
	view := workerView(t, cfg)
	if view.start.Start.Mode != "full_relabel" || view.last.End.Status != "completed" || !view.last.End.Published || !view.last.End.ModelTrained || !view.last.End.WorkflowComplete {
		t.Fatal("wrong research outcome", view.last.End)
	}
	if s.mdl.fit == nil || len(s.mdl.fit.RawInputs) == 0 || s.mdl.fit.RawInputsSHA256 == "" {
		t.Fatal("raw lineage missing")
	}
	fit := s.mdl.fit
	if fit.TrainingRange == nil || fit.TrainingRange.Tickers != 1 || fit.Validation == nil ||
		fit.Validation.Observations != result.Val || fit.Validation.Tickers != 2 || fit.Validation.DatasetSHA256 == fit.DatasetSHA256 {
		t.Fatal("training and validation coverage was lost", fit.TrainingRange, fit.Validation)
	}
	snapshot, err := s.mdl.Snapshot()
	if err != nil || snapshot.Info().ID != result.Eval.ModelID {
		t.Fatal("held-out metrics refer to a different classifier", err)
	}
	damaged := cloneFit(fit)
	damaged.Validation.FirstBar = damaged.TrainingRange.LastBar
	if damaged.validate() == nil || fit.validate() != nil {
		t.Fatal("overlapping held-out rows were accepted or shared with the published model")
	}
	badCandidate := s.mdl.detached()
	badCandidate.fit = damaged
	if _, err := badCandidate.modelBytes(); err == nil {
		t.Fatal("invalid candidate could be encoded for publication")
	}
	noBuy := 0
	for _, row := range rows {
		if row.NoBuy {
			noBuy++
		}
		if row.LabelKnownAt.IsZero() || !row.LabelKnownAt.After(row.Bar.Time) {
			t.Fatal("immature label")
		}
	}
	if noBuy == 0 {
		t.Fatal("negative labels lost")
	}
	modelPath, err := s.ModelArtifactPath()
	if err != nil {
		t.Fatal(err)
	}
	loaded := NewTradingModel(cfg.Model, FeatureDim(cfg))
	if err := loaded.LoadModel(modelPath); err != nil || !loaded.Trained() || loaded.fit.RawInputsSHA256 != s.mdl.fit.RawInputsSHA256 {
		t.Fatal("durable model lineage lost", err)
	}
}

func TestLabelingWorkerReviewCannotPublish(t *testing.T) {
	s, cfg := labelingWorkerFixture(t)
	workerLegacyHold(t, s, time.Date(2026, 10, 1, 0, 0, 0, 0, mskZone))
	path := filepath.Join(dailyBarrierRoot(cfg), "current.json")
	prior, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	before := catchUpView(t, cfg).id
	s = NewAIStrategy(cfg, nil)
	result, cause := s.LabelAllAndRetrainContext(context.Background())
	current, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !errors.Is(cause, ErrDailyResearchReview) || result.ModelUpdated || result.DatasetUpdated || catchUpView(t, cfg).id != before || !bytes.Equal(prior, current) {
		t.Fatal("review bypass", result, cause)
	}
	// The compatible public entry cannot be used as an alternate route.
	if result := s.LabelAllAndRetrain(); result.Error == "" || result.ModelUpdated {
		t.Fatal(result)
	}
}

func TestLabelingWorkerCancellationAndPartialPublication(t *testing.T) {
	for _, boundary := range []string{"preflight", "start", "day", "precommit", "committed"} {
		t.Run(boundary, func(t *testing.T) {
			s, cfg := labelingWorkerFixture(t)
			before := catchUpView(t, cfg).id
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			reached := boundary == "preflight"
			if reached {
				cancel()
			}
			marker := map[string]string{"start": "начата переразметка", "day": "full relabel staged day", "precommit": "full relabel candidate ready;", "committed": "full relabel publication committed"}[boundary]
			s.log = func(line string) {
				if !reached && marker != "" && strings.Contains(line, marker) {
					reached = true
					cancel()
				}
			}
			result, err := s.LabelAllAndRetrainContext(ctx)
			if !reached || !errors.Is(err, context.Canceled) || result.WorkflowComplete {
				t.Fatal("cancel boundary not exercised", result, err)
			}
			published := boundary == "committed"
			if result.ModelUpdated != published || result.DatasetUpdated != published || (catchUpView(t, cfg).id != before) != published {
				t.Fatal("false/lost publication", result)
			}
			if boundary != "preflight" {
				view := workerView(t, cfg)
				if view.last.End.Status != "canceled" || view.last.End.Published != published || view.last.End.ModelTrained != published {
					t.Fatal(view.last.End)
				}
			}
			// No worker was detached; later reads retain exactly the returned head.
			after := catchUpView(t, cfg).id
			if catchUpView(t, cfg).id != after {
				t.Fatal("late mutation")
			}
		})
	}
}

func TestLabelingWorkerBudgetsAndGlobalLease(t *testing.T) {
	for _, boundary := range []string{"rows", "days", "shared", "busy"} {
		t.Run(boundary, func(t *testing.T) {
			s, cfg := labelingWorkerFixture(t)
			before := catchUpView(t, cfg).id
			ctx := context.Background()
			switch boundary {
			case "rows":
				s.cfg.CatchUpWork.MaxRows = 1
			case "days":
				s.cfg.CatchUpWork.MaxDays = 1
			case "shared":
				limits := cfg.CatchUpWork
				limits.MaxInputBytes = 1
				bounded, release, _, err := newWorkContext(ctx, limits)
				if err != nil {
					t.Fatal(err)
				}
				defer release()
				ctx = bounded
			case "busy":
				if err := trainingMkdir(dailyBarrierRoot(cfg)); err != nil {
					t.Fatal(err)
				}
				release, err := lockTrainingStore(dailyBarrierRoot(cfg))
				if err != nil {
					t.Fatal(err)
				}
				defer release()
			}
			result, err := s.LabelAllAndRetrainContext(ctx)
			if err == nil || result.ModelUpdated || result.DatasetUpdated || catchUpView(t, cfg).id != before {
				t.Fatal("refusal changed active data", result, err)
			}
			if boundary != "busy" && !errors.Is(err, ErrWorkBudget) {
				t.Fatal("resource cause lost", err)
			}
			if boundary == "days" && (!result.ResourceDeferred || result.Days != 4 || result.RemainingDays != 3 || result.ProcessedDays != 1 || !result.StagingSaved || result.StageID == "") {
				t.Fatal("shortened full rebuild presented as complete", result)
			}
		})
	}
}

func TestLabelingWorkerChangedInputsAndStateFence(t *testing.T) {
	for _, fault := range []string{"contents", "new_file", "model", "storage"} {
		t.Run(fault, func(t *testing.T) {
			s, cfg := labelingWorkerFixture(t)
			before := catchUpView(t, cfg).id
			reached := false
			s.log = func(line string) {
				if reached || !strings.Contains(line, "full relabel candidate ready;") {
					return
				}
				reached = true
				if !s.mu.TryLock() {
					t.Fatal("historical work holds live mutex")
				}
				s.mu.Unlock()
				switch fault {
				case "contents":
					path := filepath.Join(cfg.BaseDir(), "raw/2026/10/03/SBER.txt")
					raw, err := os.ReadFile(path)
					if err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(path, append(raw, '\n'), 0600); err != nil {
						t.Fatal(err)
					}
				case "new_file":
					path := filepath.Join(cfg.BaseDir(), "raw/2026/10/03/GAZP.txt")
					if err := os.WriteFile(path, []byte{}, 0600); err != nil {
						t.Fatal(err)
					}
				case "model":
					s.mdl.mu.Lock()
					s.mdl.generation++
					s.mdl.mu.Unlock()
				case "storage":
					s.mu.Lock()
					s.storageError = "synthetic hold"
					s.mu.Unlock()
				}
			}
			result, err := s.LabelAllAndRetrainContext(context.Background())
			if !reached || err == nil || result.ModelUpdated || result.DatasetUpdated || catchUpView(t, cfg).id != before {
				t.Fatal("stale publication", result, err)
			}
		})
	}
}

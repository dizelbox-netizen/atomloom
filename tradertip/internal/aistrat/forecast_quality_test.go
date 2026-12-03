package aistrat

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestAutomaticForecastReviewComparesClosedPriceWithFlat(t *testing.T) {
	for _, scenario := range []struct {
		name, decision  string
		validationDates int
		drift           float64
	}{
		{"published", "published", 5, .002},
		{"flat", "baseline_not_beaten", 5, 0},
		{"short", "insufficient_validation", 1, .002},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			cfg := trainingTestConfig(t)
			s := NewAIStrategy(cfg, nil)
			root, err := cfg.Dir("raw")
			if err != nil {
				t.Fatal(err)
			}
			previous := newFnet()
			previous.B2 = .003
			update, err := s.beginForecastUpdate()
			if err != nil {
				t.Fatal(err)
			}
			before, err := update.commit(previous, nil, nil)
			update.close()
			if err != nil {
				t.Fatal(err)
			}
			today := forecastTrainingDay()
			days := 30
			if scenario.validationDates == 1 {
				days = 4
			}
			for d := days; d > 0; d-- {
				day := today.AddDate(0, 0, -d)
				prices := make([]float64, 150)
				drift := .002
				if d <= scenario.validationDates {
					drift = scenario.drift
				}
				for i := range prices {
					prices[i] = 100 * math.Pow(1+drift, float64(i))
				}
				writeWSDay(t, root, day, "SBER", prices)
			}
			ctx := context.Background()
			_, inputs, err := readForecastInputs(root, cfg.AnalysisIntervalMin, time.Time{}, today)
			if err != nil {
				t.Fatal(err)
			}
			n, review, err := s.fitForecastNetContext(ctx, root, time.Time{}, inputs.ID())
			if err != nil || review == nil || review.Decision != scenario.decision || review.Dates != scenario.validationDates {
				t.Fatalf("unexpected review: %+v, %v", review, err)
			}
			after, err := readForecastSnapshot(cfg)
			if err != nil || !review.matches(inputs.ID(), after.id) {
				t.Fatalf("review does not identify the retained or published model: %+v %v", review, err)
			}
			if scenario.decision != "published" {
				if n != 0 || !review.Retained || after.id != before.id || s.fnet.B2 != previous.B2 {
					t.Fatal("rejected candidate changed runtime or committed weights")
				}
			} else if n <= 0 || len(review.Scores) != 3 || after.id == before.id || after.network.Fit.InputsSHA256 != inputs.ID() {
				t.Fatal("passing candidate did not publish the checked weights")
			}
		})
	}
}

func TestForecastReviewExpandsTheHoldoutOnlyAtDateBoundaries(t *testing.T) {
	first := forecastTrainingDay().AddDate(0, 0, -14)
	var series []fSeries
	for i, rows := range [][]int{{2}, {1, 6}, {1, 1}, {1}, {0}, {1}, {0}, {0}, {2}, {1}} {
		for _, anchors := range rows {
			series = append(series, fSeries{
				date:   first.AddDate(0, 0, i),
				closes: make([]float64, fnetK+1+12*anchors),
			})
		}
	}
	train, validation := splitForecastReviewSeries(series, 5)
	// First prove that the window targets are a separate constraint.
	// Even with four comparable dates, 20 windows cannot be reserved here.
	if len(train) != 10 || len(validation) != 2 {
		t.Fatalf("expected conventional split when the threshold cannot be met, got %d/%d", len(train), len(validation))
	}
	series[2].closes = make([]float64, fnetK+1+12*13)
	train, validation = splitForecastReviewSeries(series, 5)
	if len(train) != 1 || len(validation) != len(series)-1 || !validation[0].date.Equal(validation[1].date) || !train[0].date.Before(validation[0].date) {
		t.Fatalf("expected earlier complete dates and the whole boundary date, got %d/%d", len(train), len(validation))
	}
}

func TestForecastReviewShowsLegacyDecisionWithoutReusingIt(t *testing.T) {
	cfg := trainingTestConfig(t)
	input, store := trainingHash([]byte("source")), trainingHash([]byte("model"))
	legacy := &ForecastUpdateReview{Policy: legacyForecastReviewPolicy, InputID: input, StoreID: store, Decision: "insufficient_validation", Dates: 2}
	if err := saveForecastUpdateReview(cfg, legacy); err != nil {
		t.Fatal(err)
	}
	read, err := readForecastUpdateReview(context.Background(), cfg)
	if err != nil || !reflect.DeepEqual(read, legacy) || read.canReuseRejection(input, store) {
		t.Fatalf("legacy decision should remain visible and be reassessed: %+v %v", read, err)
	}
	read.Policy = forecastReviewPolicy
	if !read.canReuseRejection(input, store) {
		t.Fatal("current-policy rejection lost its restart protection")
	}
}

func TestAutomaticForecastReviewPublishesOnlyTheReproducibleSplit(t *testing.T) {
	cfg := trainingTestConfig(t)
	s := NewAIStrategy(cfg, nil)
	root := t.TempDir()
	today := forecastTrainingDay()
	prices := make([]float64, 150)
	for i := range prices {
		prices[i] = 100 * math.Pow(1.002, float64(i))
	}
	for d := 12; d > 0; d-- {
		writeWSDay(t, root, today.AddDate(0, 0, -d), "SBER", prices)
	}
	days, inputs, err := readForecastInputs(root, cfg.AnalysisIntervalMin, time.Time{}, today)
	if err != nil {
		t.Fatal(err)
	}
	n, review, err := s.fitForecastInputsContext(context.Background(), root, days, inputs, true)
	if err != nil || n == 0 || review == nil || review.Decision != "published" || review.Dates != 4 || review.Targets < forecastReviewMinimumTargets {
		t.Fatalf("expanded chronological split did not reach and pass the existing gate: %+v %v", review, err)
	}
	stored, err := readForecastSnapshot(cfg)
	if err != nil {
		t.Fatal(err)
	}
	f := stored.network.Fit
	if f.Method != automaticForecastFitMethod || len(f.Training) != 8 || len(f.Validation) != 4 || !f.Training[7].Date.Before(f.Validation[0].Date) {
		t.Fatalf("published training and validation differ from the checked split: %+v", f)
	}
	raw, err := readForecastObject(cfg, stored.manifest.Network)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyForecastFitReproduction(raw, root); err != nil {
		t.Fatal(err)
	}
}

func TestAutomaticForecastReviewRestoresRejectionAndContinuesShapes(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	cfg.Model.ValDays, cfg.Model.Trees, cfg.Model.Depth = 1, 8, 2
	root, err := cfg.Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	today := forecastTrainingDay()
	for d := 2; d <= 4; d++ {
		writeWSDay(t, root, today.AddDate(0, 0, -d), "SBER", vsDay(100+float64(d)))
	}
	s := NewAIStrategy(cfg, nil)
	net := newFnet()
	up, err := s.beginForecastUpdate()
	if err != nil {
		t.Fatal(err)
	}
	original, err := up.commit(net, nil, nil)
	up.close()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	first := s.CatchUpRetrainContext(ctx)
	if first.Error != "" || !first.ModelTrained || !first.WorkflowComplete || !first.ShapesRefreshed || first.ForecastRetrained ||
		first.ForecastReview == nil || first.ForecastReview.Decision != "insufficient_validation" || !first.ForecastReview.Retained {
		t.Fatalf("rejection did not preserve the rest of research: %+v", first)
	}
	progress, err := loadCatchUpProgress(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	progress.ForecastPending = true // crash after the review was saved, before acknowledgement
	if err := saveCatchUpProgress(cfg, progress); err != nil {
		t.Fatal(err)
	}
	fits := 0
	fresh := NewAIStrategy(cfg, func(msg string) {
		if strings.HasPrefix(msg, "[forecast-net] обучение:") {
			fits++
		}
	})
	again := fresh.CatchUpRetrainContext(ctx)
	if again.Error != "" || !again.WorkflowComplete || again.ForecastRetrained || fits != 0 || fresh.forecastStoreID != original.id || fresh.fnet == nil {
		t.Fatalf("the existing forecast was not restored after restart: %+v (%d fits)", again, fits)
	}
	status := fresh.CatchUpWorkStatus(ctx)
	if status.ForecastPending || status.ForecastReview == nil || !status.ForecastReview.matches(first.ForecastReview.InputID, original.id) {
		t.Fatalf("persisted review missing from status: %+v", status)
	}
	// A fit and a reused decision should need the same number of raw rows.
	// Recompute the prior decision with exactly the measured single-scan budget.
	if err := os.Remove(filepath.Join(catchUpRoot(cfg), "forecast-review.json")); err != nil {
		t.Fatal(err)
	}
	fresh.cfg.CatchUpWork.MaxRows = again.Usage.Rows
	recomputed := fresh.CatchUpRetrainContext(ctx)
	if recomputed.Error != "" || !recomputed.WorkflowComplete || fits != 1 ||
		!reflect.DeepEqual(recomputed.ForecastReview, first.ForecastReview) {
		t.Fatalf("review exceeded the single-scan budget or changed: %+v (fits %d)", recomputed, fits)
	}
	fresh.cfg.CatchUpWork = cfg.CatchUpWork
	writeWSDay(t, root, today.AddDate(0, 0, -1), "SBER", vsDay(99))
	changed := fresh.CatchUpRetrainContext(ctx)
	if changed.Error != "" || !changed.WorkflowComplete || fits != 2 || changed.ForecastReview == nil ||
		changed.ForecastReview.InputID == first.ForecastReview.InputID || fresh.forecastStoreID != original.id {
		t.Fatalf("changed source was not reassessed: %+v (fits %d)", changed, fits)
	}
}

func TestAutomaticForecastReviewRejectsLateArchiveFile(t *testing.T) {
	cfg := trainingTestConfig(t)
	root, err := cfg.Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	today := forecastTrainingDay()
	day := today.AddDate(0, 0, -2)
	writeWSDay(t, root, day, "SBER", vsDay(100))
	days, inputs, err := readForecastInputs(root, cfg.AnalysisIntervalMin, time.Time{}, today)
	if err != nil {
		t.Fatal(err)
	}
	s := NewAIStrategy(cfg, func(msg string) {
		if strings.HasPrefix(msg, "[forecast-net] завершённых непрерывных серий:") {
			writeWSDay(t, root, day, "FESH", vsDay(103))
		}
	})
	before, err := readForecastSnapshot(cfg)
	if err != nil {
		t.Fatal(err)
	}
	_, review, err := s.fitForecastInputsContext(context.Background(), root, days, inputs, true)
	if err == nil || !strings.Contains(err.Error(), "forecast source changed across phase") || review != nil {
		t.Fatalf("changed input was accepted: review=%+v err=%v", review, err)
	}
	after, err := readForecastSnapshot(cfg)
	if err != nil || after.id != before.id {
		t.Fatalf("changed input modified the forecast store: before=%s after=%+v err=%v", before.id, after, err)
	}
}

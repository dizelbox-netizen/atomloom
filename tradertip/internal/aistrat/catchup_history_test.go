package aistrat

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCatchUpHistoryPreservesBothInputIdentities(t *testing.T) {
	for _, forecastDays := range []int{0, 5, 30} {
		cfg := trainingTestConfig(t)
		cfg.Model.ForecastRetrainDays, cfg.Shape.Days = forecastDays, 1
		root, today := filepath.Join(cfg.BaseDir(), "raw"), forecastTrainingDay()
		for _, offset := range []int{0, 1, 5, 6, 17, 18, 30, 31} {
			forecastTrainingFile(t, root, today.AddDate(0, 0, -offset), "FESH", 5, -1)
		}
		forecastTrainingFile(t, root, today.AddDate(0, 0, -1), "SBER", 1, 21)
		s := NewAIStrategy(cfg, nil)
		stage, err := s.catchUpHistoryAt(today)
		if err != nil {
			t.Fatal(err)
		}
		if err := stage.read(context.Background(), root); err != nil {
			t.Fatal(err)
		}
		series, report, err := readForecastInputs(root, cfg.AnalysisIntervalMin, stage.forecastFrom, today)
		if err != nil || report.ID() != stage.forecastReport.ID() || !reflect.DeepEqual(series, stage.forecast) {
			t.Fatal("shared read changed the forecast's inputs", forecastDays, err)
		}
		window, err := shapeHistoryWindow(cfg.Shape.Days)
		if err != nil {
			t.Fatal(err)
		}
		shape, err := readShapeDays(root, cfg.AnalysisIntervalMin, window, today)
		if err != nil || !reflect.DeepEqual(shape, stage.shape) {
			t.Fatal("shared read changed the shape history", forecastDays, err)
		}
	}
}

func TestDailyResearchResumesSharedHistoricalRead(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	ctx := context.Background()
	root, today := filepath.Join(cfg.BaseDir(), "raw"), forecastTrainingDay()
	for offset := 4; offset <= 9; offset++ {
		writeWSDay(t, root, today.AddDate(0, 0, -offset), "SBER", vsDay(100))
	}
	s.cfg.Model.CatchUpWindowDays = 3
	if seed := s.CatchUpClassifierContext(ctx); seed.Error != "" || !seed.ModelTrained {
		t.Fatal("could not seed classifier", seed)
	}
	if err := s.ReopenDayContext(ctx); err != nil {
		t.Fatal(err)
	}
	defer s.FlushRecordingContext(ctx)
	s.cfg.Model.CatchUpWindowDays = 1
	s.cfg.CatchUpWork.MaxRows = 950
	yesterday := today.AddDate(0, 0, -1)
	before := catchUpView(t, cfg).Model
	var err error
	deferred := 0
	for i := 0; i < 8; i++ {
		err = s.ResearchDayContext(ctx, yesterday)
		if err == nil {
			break
		}
		if !errors.Is(err, ErrHistoricalReadPending) || !errors.Is(err, ErrWorkBudget) || s.shapeHistoryID != "" {
			t.Fatal("unexpected outcome before the archive was verified", err)
		}
		if status := s.DailyResearchStatus(ctx, yesterday); status.State != "deferred" || status.Issue != "resource_deferred" {
			t.Fatalf("budget pause is missing from the daily journal: %+v", status)
		}
		deferred++
	}
	if err != nil || deferred < 2 || s.catchUpHistory != nil || catchUpView(t, cfg).Model != before || !s.RawRecordingStatus().Running {
		t.Fatal("daily research did not complete in bounded passes", deferred, err)
	}
	if info := s.Info().ShapeHistoryQuality; info.SelectedFiles != 9 || info.InputID == "" {
		t.Fatalf("completed history was not installed: %+v", info)
	}
	view, err := readDailyJob(ctx, cfg, yesterday, true)
	if err != nil || view.last.End.Status != "completed" || !view.last.End.SourceRechecked || !view.last.End.ShapesRefreshed {
		t.Fatal("day did not acknowledge the fully checked history", err)
	}
}

func TestHistoricalReadDeadlineRetainsParsedDaysForVerification(t *testing.T) {
	stage := &historicalReadBatch{}
	before := stage.progress()
	if err := stage.continueAfter(context.DeadlineExceeded, before); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("deadline without any parsed history was hidden", err)
	}
	stage.report.Files = append(stage.report.Files, HistoricalFileReceipt{Path: "2026/11/30/SBER.txt"})
	for _, atStart := range []historicalReadProgress{before, stage.progress()} {
		if err := stage.continueAfter(context.DeadlineExceeded, atStart); !errors.Is(err, ErrHistoricalReadPending) {
			t.Fatal("deadline discarded history needed for the next verification pass", err)
		}
	}
	if err := stage.continueAfter(context.Canceled, before); !errors.Is(err, context.Canceled) || errors.Is(err, ErrHistoricalReadPending) {
		t.Fatal("explicit cancellation was treated as a resource deferral", err)
	}
	corrupt := errors.New("changed source")
	if err := stage.continueAfter(corrupt, before); !errors.Is(err, corrupt) {
		t.Fatal("source validation failure was treated as a resource deferral", err)
	}
}

func TestDailyResearchReusesVerifiedHistoryAfterTerminalBudgetExhaustion(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	ctx := context.Background()
	if err := s.ReopenDayContext(ctx); err != nil {
		t.Fatal(err)
	}
	defer s.FlushRecordingContext(ctx)
	bounded, cancel, work, err := newWorkContext(ctx, DefaultWorkLimits())
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	s.log = func(msg string) {
		if strings.HasPrefix(msg, "фоновая сверка завершена:") {
			if err := workSpend(bounded, "", 0, work.limits.MaxRows-work.snapshot().Rows-1); err != nil {
				t.Error(err)
			}
		}
	}
	day := forecastTrainingDay().AddDate(0, 0, -1)
	if err := s.researchDayWorkflowContext(bounded, work, day, "civil_day", nil); !errors.Is(err, ErrHistoricalReadPending) || s.catchUpHistory == nil || !s.catchUpHistory.ready {
		t.Fatal("terminal source recheck should defer without discarding verified history", err)
	}
	quality := s.Info().ShapeHistoryQuality
	s.log = func(string) {}
	if err := s.ResearchDayContext(ctx, day); err != nil || s.catchUpHistory != nil || s.Info().ShapeHistoryQuality != quality {
		t.Fatal("terminal retry did not acknowledge the same inputs", err)
	}
	view, err := readDailyJob(ctx, cfg, day, true)
	if err != nil || !view.last.End.SourceRechecked || view.last.End.ShapesRefreshed || view.last.End.ForecastRetrained {
		t.Fatal("verified inputs were not reused after acknowledgement ran out of budget", err)
	}
}

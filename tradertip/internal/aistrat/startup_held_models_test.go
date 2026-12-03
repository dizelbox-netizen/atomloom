package aistrat

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStartupReviewRestoresOnlyExactPreviousModels(t *testing.T) {
	for _, scenario := range []struct {
		name          string
		newClassifier bool
		newForecast   bool
		configuration bool
		sourceChange  string
	}{
		{name: "same published artifacts"},
		{name: "classifier changed after start", newClassifier: true},
		{name: "forecast changed after start", newForecast: true},
		{name: "configuration changed", configuration: true},
		{name: "source changed before retry", sourceChange: "retry"},
		{name: "source changed during research", sourceChange: "terminal"},
		{name: "source and classifier changed", sourceChange: "retry", newClassifier: true},
		{name: "source and forecast changed", sourceChange: "terminal", newForecast: true},
		{name: "source and configuration changed", sourceChange: "retry", configuration: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			ctx := context.Background()
			cfg := trainingTestConfig(t)
			publishClassifier := func(target int) string {
				t.Helper()
				row := trainingTestRow(0)
				row.Target = target
				batch, err := beginTrainingBatch(cfg)
				if err != nil {
					t.Fatal(err)
				}
				model := NewTradingModel(cfg.Model, FeatureDim(cfg))
				model.SetStrategyNames(cfg.StrategyNames)
				if err := model.train([]LabeledBar{row}, true); err != nil {
					t.Fatal(err)
				}
				raw, err := model.modelBytes()
				if err != nil {
					t.Fatal(err)
				}
				state, err := batch.commit(raw)
				if err != nil {
					t.Fatal(err)
				}
				return state.Model
			}
			classifierID := publishClassifier(TargetBuy)
			owner := newAIStrategyState(cfg, nil)
			update, err := owner.beginForecastUpdate()
			if err != nil {
				t.Fatal(err)
			}
			forecast, err := update.commit(newFnet(), nil, nil)
			update.close()
			if err != nil {
				t.Fatal(err)
			}
			owner, err = StartAIStrategyContext(ctx, cfg, nil)
			if err != nil || !owner.Trained() || owner.Info().ForecastStorageID != forecast.id {
				t.Fatal("fixture did not start with both published models", err)
			}
			day := forecastDate(time.Now()).AddDate(0, 0, -1)
			mode := "startup_profiles"
			if scenario.sourceChange != "" {
				mode = "civil_day"
			}
			attempt, _, err := owner.beginDailyJob(ctx, day, mode)
			if err != nil {
				t.Fatal(err)
			}
			if scenario.sourceChange == "retry" {
				if err := attempt.finish(ctx, &CatchUpReport{Phase: "fixture"}, context.Canceled); !errors.Is(err, context.Canceled) {
					t.Fatal("fixture did not record the canceled attempt", err)
				}
			}
			if scenario.sourceChange != "" {
				path := filepath.Join(cfg.BaseDir(), "raw", day.Format("2006/01/02"), "SBER.txt")
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte("\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if scenario.sourceChange == "terminal" {
				if err := attempt.finish(ctx, &CatchUpReport{Phase: "fixture", WorkflowComplete: true}, nil); !errors.Is(err, ErrDailyResearchReview) {
					t.Fatal("source change did not stop finalization", err)
				}
			}
			if scenario.sourceChange == "" {
				attempt.release() // process stops after the start is recorded
			}
			if err := owner.FlushRecordingContext(ctx); err != nil {
				t.Fatal(err)
			}
			if _, _, err := owner.beginDailyJob(ctx, day, mode); !errors.Is(err, ErrDailyResearchReview) {
				t.Fatal("attempt did not enter review", err)
			}
			if scenario.newClassifier && publishClassifier(TargetSell) == classifierID {
				t.Fatal("fixture must replace the classifier")
			}
			if scenario.newForecast {
				update, err := owner.beginForecastUpdate()
				if err != nil {
					t.Fatal(err)
				}
				network := newFnet()
				network.B2 = 0.001
				changed, err := update.commit(network, nil, nil)
				update.close()
				if err != nil || changed.id == forecast.id {
					t.Fatal("fixture must replace the forecast", err)
				}
			}
			keep := []string{filepath.Join(dailyBarrierRoot(cfg), "current.json"),
				filepath.Join(dailyJobRoot(cfg, day), "current.json"), filepath.Join(trainingRoot(cfg), "current.json"),
				filepath.Join(forecastRoot(cfg), "current.json")}
			contents := make([][]byte, len(keep))
			for i, path := range keep {
				contents[i], err = os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
			}
			if scenario.configuration {
				cfg.Model.Trees++
			}
			restarted, err := StartAIStrategyContext(ctx, cfg, nil)
			defer restarted.FlushRecordingContext(ctx)
			if !errors.Is(err, ErrDailyResearchReview) || !restarted.RawRecordingStatus().Running {
				t.Fatal("restart lost either the review or raw collection", err)
			}
			info := restarted.Info()
			if info.Trained != (!scenario.newClassifier && !scenario.configuration) ||
				info.Trained && info.ModelArtifactID != classifierID ||
				info.ForecastNetwork != (!scenario.newForecast && !scenario.configuration) ||
				info.ForecastNetwork && info.ForecastStorageID != forecast.id {
				t.Fatalf("restored the wrong models: classifier=%q, forecast=%q, startup error=%v", info.ModelArtifactID, info.ForecastStorageID, err)
			}
			for i, path := range keep {
				got, readErr := os.ReadFile(path)
				if readErr != nil || !bytes.Equal(contents[i], got) {
					t.Fatalf("restart changed %s: %v", path, readErr)
				}
			}
		})
	}
}

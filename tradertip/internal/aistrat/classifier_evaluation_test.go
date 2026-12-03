package aistrat

import (
	"bytes"
	"context"
	"testing"
	"time"
)

func classifierEvaluationFixture(t *testing.T) (Config, []LabeledBar, *TradingModel) {
	t.Helper()
	cfg := trainingTestConfig(t)
	cfg.Model.ValDays = 1
	row := func(day, minute, target int) LabeledBar {
		at := time.Date(2025, 10, day, 12, minute, 0, 0, mskZone)
		record := mkBar(at, 100+float64(minute))
		return LabeledBar{BarRecord: record, Target: target, LabelKnownAt: at.Add(time.Hour)}
	}
	input := []LabeledBar{row(1, 0, TargetBuy), row(1, 5, TargetSell), row(3, 0, TargetBuy), row(3, 5, TargetSell)}
	if err := NewDayAnalyzer(cfg, nil, nil).AppendToDataset(input); err != nil {
		t.Fatal(err)
	}
	rows, err := NewAIStrategy(cfg, nil).LoadDatasetFromDisk(time.Time{})
	if err != nil || len(rows) != len(input) {
		t.Fatal("load classifier fixture", len(rows), err)
	}
	model := NewTradingModel(cfg.Model, FeatureDim(cfg))
	if err := model.train(rows[:2], true); err != nil {
		t.Fatal(err)
	}
	return cfg, rows, model
}

func TestClassifierEvaluationReplaysLegacySnapshotOnLoad(t *testing.T) {
	cfg, rows, model := classifierEvaluationFixture(t)
	model.fit.TrainingRange = nil
	if evaluation := model.Evaluate(rows[2:]); evaluation == nil {
		t.Fatal("missing archived metrics")
	}
	raw, err := model.modelBytes()
	if err != nil {
		t.Fatal(err)
	}
	batch, err := beginTrainingBatch(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := batch.append(rows); err != nil {
		t.Fatal(err)
	}
	if _, err := batch.commit(raw); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadAIStrategyArchive(context.Background(), cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	info := loaded.Info()
	if fit := info.ClassifierTraining; fit == nil || fit.EvaluationSource != "replayed" || fit.Examples != 2 ||
		fit.Ticker != "SBER" || fit.Validation == nil || fit.Validation.Ticker != "SBER" || fit.Validation.Examples != 2 ||
		info.LastEval.ModelID != model.LastEvaluation().ModelID {
		t.Fatalf("snapshot did not confirm the archived evaluation: %+v", fit)
	}
	if after, err := loaded.mdl.modelBytes(); err != nil || !bytes.Equal(raw, after) {
		t.Fatal("replay changed saved model bytes", err)
	}
	var different TradingModel
	if err := different.loadModelBytes(raw); err != nil {
		t.Fatal(err)
	}
	rows[0].Target = TargetHold
	different.replaySavedEvaluation(context.Background(), rows, latestLabelObservation(rows))
	if fit, _ := different.classifierDiagnostics(); fit.EvaluationSource != "" {
		t.Fatal("replay accepted a different training sample", fit)
	}
}

func TestClassifierEvaluationChecksSavedModelAndSampleReferences(t *testing.T) {
	_, rows, model := classifierEvaluationFixture(t)
	if _, err := model.evaluateCandidateContext(context.Background(), rows[2:]); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		edit func(*EvalResult)
		want string
	}{
		{name: "matches", edit: func(*EvalResult) {}, want: "artifact"},
		{name: "wrong model", edit: func(report *EvalResult) { report.ModelID = report.ValidationSHA256 }},
		{name: "wrong sample", edit: func(report *EvalResult) { report.ValidationSHA256 = report.ModelID }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			edited := model.detached()
			tc.edit(edited.LastEval)
			raw, err := edited.modelBytes()
			if err != nil {
				t.Fatal(err)
			}
			var restored TradingModel
			if err := restored.loadModelBytes(raw); err != nil {
				t.Fatal(err)
			}
			if fit, _ := restored.classifierDiagnostics(); fit.EvaluationSource != tc.want {
				t.Fatalf("evaluation source = %q, want %q", fit.EvaluationSource, tc.want)
			}
		})
	}
}

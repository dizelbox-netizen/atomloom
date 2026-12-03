package aistrat

import (
	"context"
	"slices"
	"time"
)

type replayedClassifierSamples struct {
	training   ClassifierSampleInfo
	validation ClassifierSampleInfo
}

// replaySavedEvaluation is called on a freshly loaded model with its saved
// label snapshot. The replay is display evidence and is never serialized back
// into the archived model. A changed label snapshot may leave it unverified.
func (m *TradingModel) replaySavedEvaluation(ctx context.Context, rows []LabeledBar, asOf time.Time) {
	report := m.LastEval
	lineage := m.fit
	if lineage == nil || report == nil || report.validationBound || report.ValidationSHA256 != "" ||
		report.Scope != "classification_labels_only" || !trainingDigest(report.ModelID) ||
		report.N <= 0 || report.N > len(rows) || lineage.Observations > len(rows)-report.N ||
		asOf.IsZero() || asOf.After(time.Now()) || workCheck(ctx) != nil {
		return
	}

	partition := AIStrategy{cfg: Config{Model: m.cfg, StrategyNames: m.names}}
	train, val := partition.splitVal(partition.trimWindow(slices.Clone(rows), asOf), asOf)
	if len(train) != lineage.Observations || len(val) != report.N {
		return
	}
	fit, err := describeClassifierSample(ctx, train)
	if err != nil || fit == nil || fit.DatasetSHA256 != lineage.DatasetSHA256 || !fit.LabelsThrough.Equal(lineage.Through) {
		return
	}
	eval, err := describeClassifierSample(ctx, val)
	if err != nil || eval == nil || !fit.LastBar.Before(eval.FirstBar) ||
		eval.FirstBar.Before(fit.LabelsThrough) || eval.FirstBar.Before(lineage.CalibrationThrough) ||
		lineage.Validation != nil && eval.DatasetSHA256 != lineage.Validation.DatasetSHA256 {
		return
	}
	replayed, err := m.detached().EvaluateContext(ctx, val)
	if err != nil || replayed == nil || replayed.ModelID != report.ModelID ||
		replayed.Confusion != report.Confusion || classificationRates(replayed) != classificationRates(report) {
		return
	}

	report.replayedSamples = &replayedClassifierSamples{
		training:   replayedClassifierSample(fit, train[0].Ticker),
		validation: replayedClassifierSample(eval, val[0].Ticker),
	}
}

func replayedClassifierSample(sample *classifierSample, firstTicker string) ClassifierSampleInfo {
	info := classifierSampleInfo(&sample.classifierBarRange, sample.Observations, sample.LabelsThrough, sample.DatasetSHA256)
	if sample.Tickers == 1 {
		info.Ticker = firstTicker
	}
	return info
}

func classificationRates(report *EvalResult) [6]float64 {
	return [6]float64{report.PrecisionBuy, report.RecallBuy, report.F1Buy, report.PrecisionSell, report.RecallSell, report.F1Sell}
}

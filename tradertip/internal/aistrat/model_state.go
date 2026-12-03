package aistrat

import "time"

type ClassifierTrainingInfo struct {
	ClassifierSampleInfo
	Validation       *ClassifierSampleInfo `json:"validation,omitempty"`
	EvaluationSource string                `json:"evaluation_source,omitempty"`
}

type ClassifierSampleInfo struct {
	Examples      int    `json:"examples"`
	LabelsThrough string `json:"labels_through"`
	DatasetSHA256 string `json:"dataset_sha256"`
	From          string `json:"from,omitempty"`
	Through       string `json:"through,omitempty"`
	Tickers       int    `json:"tickers,omitempty"`
	Ticker        string `json:"ticker,omitempty"`
}

func (m *TradingModel) classifierDiagnostics() (*ClassifierTrainingInfo, *EvalResult) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	report := copyEvalResult(m.LastEval)
	if !m.trained || m.fit == nil {
		return nil, report
	}
	info := &ClassifierTrainingInfo{ClassifierSampleInfo: classifierSampleInfo(m.fit.TrainingRange, m.fit.Observations, m.fit.Through, m.fit.DatasetSHA256)}
	if val := m.fit.Validation; val != nil {
		validation := classifierSampleInfo(&val.classifierBarRange, val.Observations, val.LabelsThrough, val.DatasetSHA256)
		info.Validation = &validation
	}
	if report != nil {
		if report.replayedSamples != nil {
			info.ClassifierSampleInfo = report.replayedSamples.training
			validation := report.replayedSamples.validation
			info.Validation = &validation
			info.EvaluationSource = "replayed"
		} else if report.validationBound {
			info.EvaluationSource = "artifact"
		}
	}
	return info, report
}

// The report and lineage are saved separately. Validate both references after
// loading the frozen weights before treating the report as held-out evidence.
func (m *TradingModel) bindSavedEvaluationLocked() {
	e := m.LastEval
	if !m.trained || e == nil || e.Scope != "classification_labels_only" || e.ValidationSHA256 == "" ||
		m.fit == nil || m.fit.Validation == nil {
		return
	}
	validation := m.fit.Validation
	if e.N != validation.Observations || e.ValidationSHA256 != validation.DatasetSHA256 {
		return
	}
	core, err := snapshotModel(m)
	e.validationBound = err == nil && core.Info().ID == e.ModelID
}

func classifierSampleInfo(span *classifierBarRange, count int, labelsThrough time.Time, digest string) ClassifierSampleInfo {
	info := ClassifierSampleInfo{Examples: count, LabelsThrough: labelsThrough.In(mskZone).Format(time.DateOnly), DatasetSHA256: digest}
	if span != nil {
		info.From, info.Through = span.FirstBar.In(mskZone).Format(time.DateOnly), span.LastBar.In(mskZone).Format(time.DateOnly)
		info.Tickers = span.Tickers
	}
	return info
}

// Detached views share only immutable tree nodes. No fit/load/calibration path
// mutates a published node. Slices, names and diagnostic maps are owned copies.
func (m *TradingModel) detached() *TradingModel {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.detachedLocked()
}

func (m *TradingModel) detachedLocked() *TradingModel {
	return &TradingModel{
		buyTrees: append([]*gbNode(nil), m.buyTrees...), sellTrees: append([]*gbNode(nil), m.sellTrees...),
		buyBase: m.buyBase, sellBase: m.sellBase, cfg: m.cfg, nFeatures: m.nFeatures, featureSchema: m.featureSchema, fit: cloneFit(m.fit),
		names: append([]string(nil), m.names...), trained: m.trained, generation: m.generation,
		LastEval: copyEvalResult(m.LastEval), calibT: m.calibT,
	}
}

func copyEvalResult(e *EvalResult) *EvalResult {
	if e == nil {
		return nil
	}
	c := *e
	if e.PerTicker != nil {
		c.PerTicker = make(map[string]TickerAccStat, len(e.PerTicker))
		for ticker, stat := range e.PerTicker {
			c.PerTicker[ticker] = stat
		}
	}
	return &c
}

// LastEvaluation returns caller-owned diagnostics. LastEval remains exported
// for compatibility; concurrent callers should use this accessor.
func (m *TradingModel) LastEvaluation() *EvalResult {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return copyEvalResult(m.LastEval)
}

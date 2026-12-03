package aistrat

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// A completed native phase may propose immutable parameters. This only stages
// a candidate; technical review, selection and runtime adoption are separate.
func (a *dailyJobAttempt) stageSandboxCandidate(ctx context.Context, s *AIStrategy, report *CatchUpReport, cause error) error {
	if cause != nil {
		return cause
	}
	if err := workCheck(ctx); err != nil {
		return err
	}
	if !report.ModelTrained && !report.Published && !report.ForecastRetrained && !report.ShapesRefreshed && report.CalibrationPublished == "" {
		return nil
	}
	p, err := s.SnapshotParameters()
	if err != nil {
		return fmt.Errorf("sandbox candidate capture: %w", err)
	}
	tickers := map[string]bool{}
	for ticker := range p.document.Shapes {
		if trainingTicker(ticker) {
			tickers[ticker] = true
		}
	}
	var forecastInputs []HistoricalFileReceipt
	if p.document.Network != nil && p.document.Network.Fit != nil {
		forecastInputs = append(forecastInputs, p.document.Network.Fit.Inputs.Files...)
	}
	if p.document.ShapeCalibration != nil && p.document.ShapeCalibration.Fit != nil {
		forecastInputs = append(forecastInputs, p.document.ShapeCalibration.Fit.Inputs.Files...)
	}
	for _, input := range forecastInputs {
		if strings.HasSuffix(input.Path, ".txt") {
			ticker := strings.TrimSuffix(filepath.Base(input.Path), ".txt")
			if trainingTicker(ticker) {
				tickers[ticker] = true
			}
		}
	}
	classifierInputs, err := p.core.model.fit.readRawInputs(ctx, s.cfg)
	if err != nil {
		return err
	}
	for path := range classifierInputs {
		if strings.HasPrefix(path, "raw/") && strings.HasSuffix(path, ".txt") {
			ticker := strings.TrimSuffix(filepath.Base(path), ".txt")
			if trainingTicker(ticker) {
				tickers[ticker] = true
			}
		}
	}
	if len(tickers) == 0 {
		return nil
	} // An imported model needs an explicit import universe, never an invented one.
	options := SandboxCandidateOptions{Classifier: p.Info().ClassifierTrained, Forecast: p.document.Network != nil || len(p.document.Shapes) > 0}
	if !options.Classifier && !options.Forecast {
		return nil
	}
	for ticker := range tickers {
		options.Tickers = append(options.Tickers, ticker)
	}
	sort.Strings(options.Tickers)
	anchor := &sandboxCandidateAnchor{Day: a.view.head.Day, Attempt: a.view.start.Attempt, Start: dailyEventID(a.view.start)}
	candidate, err := stageSandboxCandidateContext(ctx, s.cfg, p.Artifact(), options, anchor)
	if err != nil {
		return err
	}
	a.sandboxCandidate, a.sandboxParameters = candidate.ID, candidate.ParametersID
	return nil
}

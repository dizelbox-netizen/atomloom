package aistrat

import (
	"encoding/json"
	"fmt"
	"reflect"
	"time"
)

// ReplayForecast uses a previously detached parameter set and explicit market
// inputs only. Unlike classifier Replay it checks the selected forecast source,
// so an unused classifier or network cannot veto a valid shape forecast.
// It reads no files, caches, current weights or providers and grants no authority.
func (s *ParametersSnapshot) ReplayForecast(input ParametersInput) (ForecastView, error) {
	if s == nil || input.Day.IsZero() || input.At.IsZero() || shapeTicker(input.Ticker) == "" || input.Classification != nil || len(input.Bars) > 20000 {
		return ForecastView{}, fmt.Errorf("explicit bounded forecast input required")
	}
	raw, err := json.Marshal(input)
	if err != nil || len(raw) > 16<<20 {
		return ForecastView{}, fmt.Errorf("invalid or oversized forecast input")
	}
	var owned ParametersInput
	if json.Unmarshal(raw, &owned) != nil {
		return ForecastView{}, fmt.Errorf("cannot own forecast input")
	}
	view := &AIStrategy{cfg: s.config.Clone(), fnet: s.document.Network, fCalib: s.document.NetworkCalibration,
		sCalib: s.document.ShapeCalibration, shapes: s.shapes, recs: map[string]Recommendation{}}
	for _, record := range owned.Bars {
		if record.Ticker != owned.Ticker {
			return ForecastView{}, fmt.Errorf("mixed-ticker forecast input")
		}
	}
	if r := owned.Recommendation; r != nil {
		if r.Ticker != owned.Ticker {
			return ForecastView{}, fmt.Errorf("forecast recommendation ticker differs")
		}
		view.recs[owned.Ticker] = *r
	}
	source, selected := view.forecastSourceLocked(owned.Day, owned.Ticker, owned.At)
	result := ForecastView{Source: source}
	if source.Issue != "" {
		result.Plan = forecastUnavailablePlan(source)
		return result, nil
	}
	closed := view.forecastInputAt(owned.Day, owned.Bars, owned.At)
	if source.Method == "network" {
		result.networkInputRefusal = forecastNetworkInputRefusal(closed, view.cfg.AnalysisIntervalMin, owned.At)
	}
	curve := view.forecastFromClosedInput(owned.Day, owned.Ticker, owned.At, closed, selected)
	result.Forecast = forecastAfter(curve, owned.At)
	curvePlan := forecastTradePlanFrom(result.Forecast)
	result.Plan = selectPlanNear(mergePlans(curvePlan, view.reversalPlanLocked(closed, owned.Day, owned.Ticker, owned.At)), owned.At)
	result.ReversalInput = view.reversalInputIssue(closed, owned.At)
	if result.ReversalInput != nil && result.decisionRefusal() == nil {
		result.reversalCheckedPlan = forecastPlanWithoutReversal(curvePlan, result.ReversalInput, owned.At)
	}
	return result, nil
}

// Compare only the parameter families consumed by this forecast. A concurrent
// classifier retraining or accuracy update is not a change of forecast maths.
// Configuration and calibrations are deliberately compared in full.
func (s *ParametersSnapshot) CheckForecastParameters(other *ParametersSnapshot, ticker string) error {
	if s == nil || other == nil || shapeTicker(ticker) == "" {
		return fmt.Errorf("forecast parameter sets required")
	}
	project := func(p *ParametersSnapshot) any {
		return struct {
			Config                               json.RawMessage
			Network                              *fnet
			NetworkCalibration, ShapeCalibration *fCalibStore
			Shape                                *parameterShape
		}{p.document.Config, p.document.Network, p.document.NetworkCalibration, p.document.ShapeCalibration, p.document.Shapes[ticker]}
	}
	// Compare canonical bytes rather than time.Time representation or map order.
	a, ea := json.Marshal(project(s))
	b, eb := json.Marshal(project(other))
	if ea != nil || eb != nil || !reflect.DeepEqual(a, b) {
		return fmt.Errorf("consumed forecast parameters differ from definition")
	}
	return nil
}

// Bound the lifetime of an observed forecast by its analysis interval. This is
// a necessary input-clock check, not a claim of economic or feed validation.
func (s *ParametersSnapshot) CheckForecastConsumption(at, usedAt time.Time) error {
	if s == nil || at.IsZero() || usedAt.Before(at) || !usedAt.Before(at.Add(time.Duration(s.config.AnalysisIntervalMin)*time.Minute)) {
		return fmt.Errorf("forecast consumption clock is unavailable or expired")
	}
	return nil
}

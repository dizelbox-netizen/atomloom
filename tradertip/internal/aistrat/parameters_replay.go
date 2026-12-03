package aistrat

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
)

type ParametersInput struct {
	Day            time.Time       `json:"day"`
	At             time.Time       `json:"at"`
	Ticker         string          `json:"ticker"`
	Bars           []BarRecord     `json:"bars"`
	Recommendation *Recommendation `json:"recommendation"`
	Classification *BarRecord      `json:"classification"`
}
type ParametersReplay struct {
	Scope               string             `json:"scope"`
	ParametersID        string             `json:"parametersID"`
	InputSHA256         string             `json:"inputSHA256"`
	Forecast            []ForecastPoint    `json:"forecast"`
	Plan                *ForecastTradePlan `json:"plan"`
	Classification      Prediction         `json:"classification"`
	ClassificationIssue string             `json:"classificationIssue,omitempty"`
	MissingBindings     []string           `json:"missingBindings"`
	ValidatedOOS        bool               `json:"validatedOOS"`
	ExecutionAuthorized bool               `json:"executionAuthorized"`
	LiveAuthorized      bool               `json:"liveAuthorized"`
}

// Replay runs the shared classifier/forecast mathematics without data readers,
// caches, learning, providers or broker connections. It is not the complete
// Engine decision or a claim that these model weights existed in the past.
func (s *ParametersSnapshot) Replay(input ParametersInput) (ParametersReplay, error) {
	if s == nil || s.core == nil || input.Day.IsZero() || input.At.IsZero() || shapeTicker(input.Ticker) == "" || len(input.Bars) > 20000 {
		return ParametersReplay{}, fmt.Errorf("explicit valid AI replay observation required")
	}
	if err := s.CheckDeclaredAvailability(input.At); err != nil {
		return ParametersReplay{}, err
	}
	raw, err := json.Marshal(input)
	if err != nil || len(raw) > 16<<20 {
		return ParametersReplay{}, fmt.Errorf("invalid or oversized AI replay inputs")
	}
	// Own the provided observation; no returned result aliases caller storage.
	var owned ParametersInput
	if json.Unmarshal(raw, &owned) != nil {
		return ParametersReplay{}, fmt.Errorf("invalid AI replay observation")
	}
	view := &AIStrategy{cfg: s.config.Clone(), fnet: s.document.Network, fCalib: s.document.NetworkCalibration, sCalib: s.document.ShapeCalibration, shapes: s.shapes, recs: map[string]Recommendation{}}
	for _, record := range owned.Bars {
		if record.Ticker != input.Ticker {
			return ParametersReplay{}, fmt.Errorf("mixed-ticker AI observations")
		}
	}
	if owned.Recommendation != nil {
		if owned.Recommendation.Ticker != input.Ticker {
			return ParametersReplay{}, fmt.Errorf("recommendation ticker mismatch")
		}
		view.recs[input.Ticker] = *owned.Recommendation
	}
	curve := view.forecastFromInput(owned.Day, owned.Ticker, owned.At, owned.Bars)
	future := make([]ForecastPoint, 0, len(curve))
	for _, point := range curve {
		at, err := time.Parse(time.RFC3339Nano, point.Time)
		if err != nil || !coreFinite(point.Price) || point.Price <= 0 || !coreFinite(point.Lo) || !coreFinite(point.Hi) {
			return ParametersReplay{}, fmt.Errorf("invalid detached forecast output")
		}
		if at.After(owned.At) {
			future = append(future, point)
		}
	}
	closed := view.forecastInputAt(owned.Day, owned.Bars, owned.At)
	reversal := view.reversalPlanLocked(closed, owned.Day, owned.Ticker, owned.At)
	plan := selectPlanNear(mergePlans(forecastTradePlanFrom(future), reversal), owned.At)
	h := sha256.Sum256(raw)
	result := ParametersReplay{Scope: "classifier_and_forecast_math", ParametersID: s.id, InputSHA256: hex.EncodeToString(h[:]), Forecast: future, Plan: plan, Classification: Prediction{Action: "HOLD"}, MissingBindings: append([]string{}, s.missing...)}
	if record := owned.Classification; record != nil {
		if record.Ticker != owned.Ticker || record.Bar.DurationMinutes <= 0 || record.Bar.Time.Add(time.Duration(record.Bar.DurationMinutes)*time.Minute).After(owned.At) {
			return ParametersReplay{}, fmt.Errorf("classification observation not available")
		}
		result.Classification, result.ClassificationIssue = s.core.model.PredictObservation(s.config, *record)
	}
	return result, nil
}
func (s *ParametersSnapshot) TickerAccuracy(ticker string) (float64, int, bool) {
	if s == nil {
		return 0, 0, false
	}
	stat, ok := s.document.Accuracy[ticker]
	if !ok || stat.Total <= 0 {
		return 0, 0, false
	}
	return stat.Acc(), stat.Total, true
}

// ForecastSourceAt replays the exact selected-source availability guard from
// immutable parameter bytes. It reads no history/cache/files and grants no
// deployment authority. The observer generation is intentionally zero.
func (s *ParametersSnapshot) ForecastSourceAt(day time.Time, ticker string, at time.Time) (ForecastSource, error) {
	if s == nil || s.core == nil || day.IsZero() || at.IsZero() || shapeTicker(ticker) == "" {
		return ForecastSource{}, fmt.Errorf("explicit forecast-source observation required")
	}
	view := &AIStrategy{cfg: s.config.Clone(), fnet: s.document.Network, fCalib: s.document.NetworkCalibration, sCalib: s.document.ShapeCalibration, shapes: s.shapes}
	source, _ := view.forecastSourceLocked(day, ticker, at)
	return source, nil
}

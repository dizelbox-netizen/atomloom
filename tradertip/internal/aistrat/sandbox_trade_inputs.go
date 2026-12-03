package aistrat

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"
)

func sandboxTickerAllowed(g *sandboxModelGeneration, ticker string) bool {
	if g == nil {
		return false
	}
	at := sort.SearchStrings(g.options.Tickers, ticker)
	return at < len(g.options.Tickers) && g.options.Tickers[at] == ticker
}

func (s *AIStrategy) captureSandboxRecommendationLocked(record BarRecord, at time.Time, coverage BarCoverage) {
	delete(s.sandboxRecommendations, record.Ticker)
	g, err := s.sandboxGeneration()
	if err != nil || !sandboxTickerAllowed(g, record.Ticker) || at.Before(g.boundAt) {
		return
	}
	cfg, err := parameterConfigJSON(s.cfg)
	if err != nil || !bytes.Equal(cfg, g.parameters.document.Config) || g.parameters.CheckDeclaredAvailability(at) != nil {
		return
	}
	definition, err := s.stratSetVal.SnapshotDefinition()
	if err != nil || string(definition.Artifact()) != g.parameters.document.Strategies {
		return
	}
	p := g.parameters
	result := recommendationFromView(p.config, p.core.model, record, at, coverage)
	raw, err := json.Marshal(recommendationObservationDocument{Schema: RecommendationObservationSchema, ModelID: p.core.id, Configuration: string(p.document.Config), Record: record, Recommendation: result})
	if err != nil || len(raw) > RecommendationObservationMaxBytes {
		return
	}
	var owned recommendationObservationDocument
	if json.Unmarshal(raw, &owned) != nil {
		return
	}
	if s.sandboxRecommendations == nil {
		s.sandboxRecommendations = map[string]*RecommendationObservation{}
	}
	if len(s.sandboxRecommendations) >= 4096 {
		return
	}
	s.sandboxRecommendations[record.Ticker] = &RecommendationObservation{raw: string(raw), id: hashRecommendation(raw), doc: owned, model: p.core, cfg: p.config.Clone()}
}

// Research training cannot replace this immutable Sandbox generation or its
// paired recommendations. Counters/weights read from mutable research storage
// never silently become auxiliary sizing or entry inputs.
func (s *AIStrategy) ReadTradeInputs(ticker string, original *RecommendationObservation) (TradeInputs, error) {
	g, err := s.sandboxGeneration()
	if err != nil {
		return TradeInputs{}, err
	}
	if shapeTicker(ticker) == "" || !sandboxTickerAllowed(g, ticker) {
		return TradeInputs{}, fmt.Errorf("ticker outside sandbox generation")
	}
	if !s.mu.TryRLock() {
		return TradeInputs{}, ErrTradeInputsBusy
	}
	defer s.mu.RUnlock()
	config, err := parameterConfigJSON(s.cfg)
	if err != nil || !bytes.Equal(config, g.parameters.document.Config) {
		return TradeInputs{}, fmt.Errorf("sandbox configuration changed")
	}
	out := TradeInputs{Config: g.parameters.config.Clone()}
	o := original
	if o == nil {
		o = s.sandboxRecommendations[ticker]
	}
	if o != nil {
		if o.ModelID() != g.parameters.core.id || o.doc.Recommendation.Ticker != ticker || o.doc.Configuration != string(g.parameters.document.Config) || o.doc.Recommendation.Time.Before(g.boundAt) {
			return TradeInputs{}, fmt.Errorf("recommendation differs from admitted sandbox generation")
		}
		result := o.Recommendation()
		out.Recommendation, out.Observation = &result, o
	}
	out.Accuracy, out.AccuracyPresent = g.parameters.AccuracyStat(ticker)
	return out, nil
}
func (s *AIStrategy) TradingParametersAt(at time.Time) (*ParametersSnapshot, error) {
	g, err := s.sandboxGeneration()
	if err != nil {
		return nil, err
	}
	if at.IsZero() || at.Before(g.boundAt) || at.After(time.Now()) {
		return nil, fmt.Errorf("sandbox generation unavailable at requested time")
	}
	if !s.mu.TryRLock() {
		return nil, ErrTradeInputsBusy
	}
	defer s.mu.RUnlock()
	configuration, err := parameterConfigJSON(s.cfg)
	if err != nil || !bytes.Equal(configuration, g.parameters.document.Config) {
		return nil, fmt.Errorf("sandbox configuration changed")
	}
	return g.parameters, nil
}

// Trading forecasts use only the selected generation and original admitted
// classification, while raw observations continue to arrive independently.
func (s *AIStrategy) SandboxForecastInputAt(day time.Time, ticker string, at time.Time) (*ParametersSnapshot, ParametersInput, error) {
	p, err := s.TradingParametersAt(at)
	if err != nil {
		return nil, ParametersInput{}, err
	}
	g, err := s.sandboxGeneration()
	if err != nil || !sandboxTickerAllowed(g, ticker) {
		return nil, ParametersInput{}, fmt.Errorf("sandbox forecast ticker unavailable")
	}
	input := ParametersInput{Day: day, At: at, Ticker: ticker}
	for _, record := range s.DayBars(day, ticker) {
		minutes := forecastSourceMinutes(record)
		if minutes > 0 && minutes <= 1440 && !record.Bar.Time.Add(time.Duration(minutes)*time.Minute).After(at) {
			input.Bars = append(input.Bars, record)
		}
	}
	trades, err := s.ReadTradeInputs(ticker, nil)
	if err != nil {
		return nil, ParametersInput{}, err
	}
	if trades.Recommendation != nil && recommendationKnownAt(*trades.Recommendation, day, at) {
		input.Recommendation = trades.Recommendation
	}
	if err := checkForecastOriginInput(input); err != nil {
		return nil, ParametersInput{}, err
	}
	return p, input, nil
}

func (s *AIStrategy) TradingParametersForTickerAt(ticker string, at time.Time) (*ParametersSnapshot, error) {
	g, err := s.sandboxGeneration()
	if err != nil || !sandboxTickerAllowed(g, ticker) {
		return nil, ErrSandboxModelNotAdmitted
	}
	return s.TradingParametersAt(at)
}
func (s *AIStrategy) CheckSandboxForecastOrigin(origin *ForecastOrigin) error {
	if origin == nil {
		return fmt.Errorf("sandbox forecast origin absent")
	}
	if origin.refusal != nil {
		return errors.New(origin.refusal.Issue)
	}
	g, err := s.sandboxGeneration()
	if err != nil {
		return err
	}
	if !sandboxTickerAllowed(g, origin.Ticker()) || origin.Parameters().id != g.parameters.id || origin.RequestedAt().Before(g.boundAt) {
		return fmt.Errorf("forecast origin predates or differs from sandbox generation")
	}
	return nil
}

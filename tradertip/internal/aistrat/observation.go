package aistrat

import (
	"fmt"
	"slices"
	"time"
	"tradertip/internal/rawdata"
)

const DenseFeatureSchema = rawdata.DenseSharesSchema
const LegacyFeatureSchema = "legacy_sparse_or_unknown_v1"

// ObservationContext is attached before selecting labels. Its value contains
// only the immediately preceding observed bar of the dense source sequence.
// It is never reconstructed from other selected labels or cached predictions.
type ObservationContext struct {
	IntervalMinutes int       `json:"intervalMinutes,omitempty"`
	Schema          string    `json:"schema"`
	HasPrevious     bool      `json:"hasPrevious"`
	PreviousTime    time.Time `json:"previousTime"`
	PreviousClose   float64   `json:"previousClose"`
	PreviousVolume  float64   `json:"previousVolume"`
}

func observationContext(previous *Bar) ObservationContext {
	c := ObservationContext{Schema: DenseFeatureSchema}
	if previous != nil {
		c.HasPrevious = true
		c.PreviousTime = previous.Time
		c.PreviousClose = previous.Close
		c.PreviousVolume = previous.Volume
	}
	return c
}

func (c ObservationContext) validate(current Bar) error {
	if c.IntervalMinutes < 0 || c.IntervalMinutes > 1440 || c.IntervalMinutes != 0 && 1440%c.IntervalMinutes != 0 || current.DurationMinutes != 0 && c.IntervalMinutes != current.DurationMinutes {
		return fmt.Errorf("inconsistent observation interval")
	}
	if c.Schema != DenseFeatureSchema {
		return fmt.Errorf("causal observation context missing; rebuild labels from dense raw history")
	}
	if !c.HasPrevious {
		if !c.PreviousTime.IsZero() || c.PreviousClose != 0 || c.PreviousVolume != 0 {
			return fmt.Errorf("contradictory first-observation context")
		}
		return nil
	}
	if c.PreviousTime.IsZero() || !c.PreviousTime.Before(current.Time) || !coreFinite(c.PreviousClose) || c.PreviousClose <= 0 || !coreFinite(c.PreviousVolume) || c.PreviousVolume < 0 {
		return fmt.Errorf("invalid or noncausal previous observation")
	}
	return nil
}

func (c ObservationContext) previous(ticker string) *BarRecord {
	if !c.HasPrevious {
		return nil
	}
	return &BarRecord{Ticker: ticker, Bar: Bar{Time: c.PreviousTime, Close: c.PreviousClose, Volume: c.PreviousVolume}}
}

func validObservationBar(b Bar) bool {
	return !b.Time.IsZero() && coreFinite(b.Open) && coreFinite(b.High) && coreFinite(b.Low) && coreFinite(b.Close) && coreFinite(b.Volume) && b.Open > 0 && b.Close > 0 && b.Low > 0 && b.High >= b.Low && b.Open >= b.Low && b.Open <= b.High && b.Close >= b.Low && b.Close <= b.High && b.Volume >= 0
}

// BuildFeaturesChecked is shared by fitting, scoring and current predictions.
// Historical records without a genuine dense context remain readable for
// diagnostics, but cannot silently train or evaluate the new feature schema.
func BuildFeaturesChecked(cfg Config, rec BarRecord) ([]float64, error) {
	if rec.Ticker == "" || !validObservationBar(rec.Bar) || len(rec.Ind) != indicatorCount() {
		return nil, fmt.Errorf("invalid observation bar or indicator dimensions")
	}
	if err := rec.Observation.validate(rec.Bar); err != nil {
		return nil, err
	}
	x := BuildFeatures(cfg, rec, nil)
	if len(x) != FeatureDim(cfg) {
		return nil, fmt.Errorf("feature dimension mismatch")
	}
	for _, v := range x {
		if !coreFinite(v) {
			return nil, fmt.Errorf("nonfinite observation feature")
		}
	}
	return x, nil
}

func checkLabeledFeatures(data []LabeledBar, names []string) error {
	seen := map[string]bool{}
	for _, row := range data {
		if row.Target != TargetBuy && row.Target != TargetSell && row.Target != TargetHold {
			return fmt.Errorf("invalid classification label")
		}
		key := row.Ticker + "/" + row.Bar.Time.UTC().Format(time.RFC3339Nano)
		if seen[key] {
			return fmt.Errorf("duplicate labeled observation")
		}
		seen[key] = true
		if _, err := BuildFeaturesChecked(Config{StrategyNames: names}, row.BarRecord); err != nil {
			return err
		}
	}
	return nil
}

// PredictObservation refuses old weight semantics and mismatched strategy
// order. Predict([]float64) remains available for explicit core diagnostics.
func (m *TradingModel) PredictObservation(cfg Config, rec BarRecord) (Prediction, string) {
	work := m.detached()
	return work.predictDetachedObservation(cfg, rec)
}

// Caller owns this immutable detached model. Both ordinary prediction and the
// original-input witness use exactly this view, not another read after scoring.
func (work *TradingModel) predictDetachedObservation(cfg Config, rec BarRecord) (Prediction, string) {
	if work.featureSchema != DenseFeatureSchema {
		return Prediction{Action: "HOLD"}, "classifier_feature_schema_incompatible"
	}
	if work.fit != nil {
		if reason := work.replayIssue(rec.Bar.Time); reason != "" {
			return Prediction{Action: "HOLD"}, reason
		}
	}
	if cfg.StrategyNames != nil && !slices.Equal(cfg.StrategyNames, work.names) {
		return Prediction{Action: "HOLD"}, "classifier_feature_order_incompatible"
	}
	x, err := BuildFeaturesChecked(Config{StrategyNames: work.names}, rec)
	if err != nil {
		return Prediction{Action: "HOLD"}, err.Error()
	}
	if work.nFeatures != len(x) {
		return Prediction{Action: "HOLD"}, "classifier_feature_dimensions_incompatible"
	}
	return work.Predict(x), ""
}

func (m *TradingModel) featureInputStatus(expected []string) (string, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.featureSchema, m.featureSchema == DenseFeatureSchema && m.nFeatures == FeatureDim(Config{StrategyNames: m.names}) && slices.Equal(expected, m.names)
}

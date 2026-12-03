package aistrat

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"time"
)

// This is declared lineage of inputs available before a hypothetical prediction,
// not evidence that a model existed then or an independent economic approval.
type FitLineage struct {
	Version                 string              `json:"version"`
	Method                  string              `json:"method,omitempty"`
	RawInputs               map[string]string   `json:"rawInputs,omitempty"`
	RawInputsSHA256         string              `json:"rawInputsSHA256,omitempty"`
	RawInputsFileCount      int                 `json:"rawInputsFileCount,omitempty"`
	DatasetSHA256           string              `json:"datasetSHA256"`
	Through                 time.Time           `json:"through"`
	Observations            int                 `json:"observations"`
	TrainingRange           *classifierBarRange `json:"trainingRange,omitempty"`
	Validation              *classifierSample   `json:"validation,omitempty"`
	CalibrationSHA256       string              `json:"calibrationSHA256,omitempty"`
	CalibrationThrough      time.Time           `json:"calibrationThrough,omitempty"`
	CalibrationObservations int                 `json:"calibrationObservations,omitempty"`
}

const classifierTrainingMethod = "weighted-logistic-gradient-v2"

type classifierBarRange struct {
	FirstBar time.Time `json:"firstBar"`
	LastBar  time.Time `json:"lastBar"`
	Tickers  int       `json:"tickers"`
}

type classifierSample struct {
	classifierBarRange
	DatasetSHA256 string    `json:"datasetSHA256"`
	LabelsThrough time.Time `json:"labelsThrough"`
	Observations  int       `json:"observations"`
}

func normalizeFitRow(r LabeledBar) LabeledBar {
	r.Bar.Time = r.Bar.Time.UTC()
	r.LabelKnownAt = r.LabelKnownAt.UTC()
	r.Observation.PreviousTime = r.Observation.PreviousTime.UTC()
	return r
}

func cloneFit(v *FitLineage) *FitLineage {
	if v == nil {
		return nil
	}
	c := *v
	if v.TrainingRange != nil {
		training := *v.TrainingRange
		c.TrainingRange = &training
	}
	if v.Validation != nil {
		validation := *v.Validation
		c.Validation = &validation
	}
	if v.RawInputs != nil {
		c.RawInputs = map[string]string{}
		for key, hash := range v.RawInputs {
			c.RawInputs[key] = hash
		}
	}
	return &c
}
func knownLabelDataset(rows []LabeledBar) (string, time.Time, bool) {
	sample, _ := describeClassifierSample(context.Background(), rows)
	if sample == nil {
		return "", time.Time{}, false
	}
	return sample.DatasetSHA256, sample.LabelsThrough, true
}

func describeClassifierSample(ctx context.Context, rows []LabeledBar) (*classifierSample, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	ordered := slices.Clone(rows)
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].Ticker != ordered[j].Ticker {
			return ordered[i].Ticker < ordered[j].Ticker
		}
		return ordered[i].Bar.Time.Before(ordered[j].Bar.Time)
	})
	h := sha256.New()
	sample := &classifierSample{Observations: len(rows)}
	for i, r := range ordered {
		if err := workCheck(ctx); err != nil {
			return nil, err
		}
		if r.LabelKnownAt.IsZero() || !r.LabelKnownAt.After(r.Bar.Time) {
			return nil, nil
		}
		r = normalizeFitRow(r)
		raw, err := json.Marshal(r)
		if err != nil {
			return nil, err
		}
		h.Write(raw)
		h.Write([]byte{'\n'})
		if i == 0 || r.Ticker != ordered[i-1].Ticker {
			sample.Tickers++
		}
		if i == 0 || r.Bar.Time.Before(sample.FirstBar) {
			sample.FirstBar = r.Bar.Time
		}
		if i == 0 || r.Bar.Time.After(sample.LastBar) {
			sample.LastBar = r.Bar.Time
		}
		if r.LabelKnownAt.After(sample.LabelsThrough) {
			sample.LabelsThrough = r.LabelKnownAt
		}
	}
	sample.DatasetSHA256 = hex.EncodeToString(h.Sum(nil))
	return sample, nil
}

func fitLineage(ctx context.Context, rows []LabeledBar) (*FitLineage, error) {
	sample, err := describeClassifierSample(ctx, rows)
	if err != nil || sample == nil {
		return nil, err
	}
	return &FitLineage{
		Version: "gbm-fit-lineage-v1", Method: classifierTrainingMethod,
		DatasetSHA256: sample.DatasetSHA256, Through: sample.LabelsThrough, Observations: sample.Observations,
		TrainingRange: &sample.classifierBarRange,
	}, nil
}

func (r classifierBarRange) valid(labelsThrough time.Time, observations int) bool {
	return !r.FirstBar.IsZero() && !r.LastBar.Before(r.FirstBar) && labelsThrough.After(r.LastBar) &&
		r.Tickers > 0 && r.Tickers <= observations
}

func (v *FitLineage) validate() error {
	if v == nil {
		return nil
	}
	if v.Version != "gbm-fit-lineage-v1" || !trainingDigest(v.DatasetSHA256) || v.Through.IsZero() || v.Observations < 1 {
		return fmt.Errorf("invalid model fit lineage")
	}
	if v.Method != "" && v.Method != classifierTrainingMethod {
		return fmt.Errorf("unsupported classifier training method")
	}
	if v.TrainingRange != nil && !v.TrainingRange.valid(v.Through, v.Observations) {
		return fmt.Errorf("invalid classifier training range")
	}
	if val := v.Validation; val != nil &&
		(!trainingDigest(val.DatasetSHA256) || !val.valid(val.LabelsThrough, val.Observations) ||
			val.FirstBar.Before(v.Through) || val.FirstBar.Before(v.CalibrationThrough)) {
		return fmt.Errorf("invalid classifier validation sample")
	}
	if len(v.RawInputs) > classifierInlineInputsMaxFiles {
		return fmt.Errorf("classifier raw receipt exceeds file boundary")
	}
	if v.RawInputsFileCount != 0 {
		if len(v.RawInputs) != 0 || !v.rawInputReference().valid() {
			return fmt.Errorf("invalid external classifier raw receipt")
		}
	} else if len(v.RawInputs) > 0 {
		if err := validateClassifierInputPaths(context.Background(), v.RawInputs); err != nil {
			return err
		}
		raw, err := json.Marshal(v.RawInputs)
		if err != nil || trainingHash(raw) != v.RawInputsSHA256 {
			return fmt.Errorf("classifier raw receipt checksum mismatch")
		}
	} else if v.RawInputsSHA256 != "" {
		return fmt.Errorf("classifier raw receipt is incomplete")
	}
	if v.CalibrationSHA256 == "" {
		if !v.CalibrationThrough.IsZero() || v.CalibrationObservations != 0 {
			return fmt.Errorf("incomplete calibration lineage")
		}
	} else if !trainingDigest(v.CalibrationSHA256) || v.CalibrationThrough.IsZero() || v.CalibrationObservations < 30 {
		return fmt.Errorf("invalid calibration lineage")
	}
	return nil
}

func (m *TradingModel) replayIssue(at time.Time) string {
	if m.fit == nil || m.fit.validate() != nil {
		return "model_training_provenance_missing"
	}
	if m.fit.Through.After(at) || m.fit.CalibrationThrough.After(at) {
		return "model_inputs_not_available_at_prediction"
	}
	return ""
}

package aistrat

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"tradertip/internal/durablefile"
)

const (
	legacyForecastReviewPolicy   = "closed_price_holdout_v1"
	forecastReviewPolicy         = "closed_price_holdout_v2"
	automaticForecastFitMethod   = "chronological_review_coverage_v1"
	forecastReviewMinimumDates   = 4
	forecastReviewMinimumTargets = 20
	forecastReviewMinimumGain    = .02
)

type ForecastHoldoutScore struct {
	Minutes   int     `json:"minutes"`
	ModelRMSE float64 `json:"modelRMSE"`
	FlatRMSE  float64 `json:"flatRMSE"`
	ModelMAE  float64 `json:"modelMAE"`
	FlatMAE   float64 `json:"flatMAE"`
}

type ForecastUpdateReview struct {
	Policy   string                 `json:"policy"`
	InputID  string                 `json:"inputID"`
	StoreID  string                 `json:"storeID"`
	Decision string                 `json:"decision"`
	Retained bool                   `json:"retained"`
	Dates    int                    `json:"dates"`
	Targets  int                    `json:"targets"`
	Scores   []ForecastHoldoutScore `json:"scores,omitempty"`
}

func (v *ForecastUpdateReview) keepCurrent() bool { return v.Decision != "published" }

func (v *ForecastUpdateReview) matches(inputID, storeID string) bool {
	return v != nil && v.InputID == inputID && v.StoreID == storeID
}

func (v *ForecastUpdateReview) canReuseRejection(inputID, storeID string) bool {
	return v.matches(inputID, storeID) && v.Policy == forecastReviewPolicy && v.keepCurrent()
}

func readForecastUpdateReview(ctx context.Context, cfg Config) (*ForecastUpdateReview, error) {
	raw, err := trainingReadContext(ctx, filepath.Join(catchUpRoot(cfg), "forecast-review.json"), 1<<16)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var review ForecastUpdateReview
	if trainingJSON(raw, &review) != nil || !trainingDigest(review.InputID) ||
		!trainingDigest(strings.TrimPrefix(review.StoreID, "legacy:")) ||
		review.Dates < 0 || review.Targets < 0 {
		return nil, fmt.Errorf("invalid forecast review")
	}
	if review.Policy != forecastReviewPolicy && review.Policy != legacyForecastReviewPolicy {
		return nil, nil
	}
	switch review.Decision {
	case "published", "insufficient_validation", "invalid_forecast", "baseline_not_beaten":
		return &review, nil
	default:
		return nil, fmt.Errorf("invalid forecast review decision")
	}
}

func saveForecastUpdateReview(cfg Config, review *ForecastUpdateReview) error {
	raw, err := json.Marshal(review)
	if err != nil {
		return err
	}
	return durablefile.Write(filepath.Join(catchUpRoot(cfg), "forecast-review.json"), raw, 0600)
}

// Score the same price path that the chart renders, on targets observable
// after fitting. Within a series, successive forecast horizons do not overlap.
func forecastReviewHorizons(step int) []int {
	horizons := []int{1}
	for _, minutes := range []int{30, 60} {
		bars := (minutes + step - 1) / step
		if bars > horizons[len(horizons)-1] {
			horizons = append(horizons, bars)
		}
	}
	return horizons
}

// Start with the chronological split. Expand only towards older dates until
// the validation suffix can supply enough complete targets at every horizon.
// This uses date and series length only. It never inspects target prices or
// moves any part of a validation date back into training.
func splitForecastReviewSeries(series []fSeries, step int) ([]fSeries, []fSeries) {
	train, validation := splitForecastSeries(series)
	horizons := forecastReviewHorizons(step)
	maxHorizon := horizons[len(horizons)-1]
	dates, targets := 0, 0
	for end := len(series); end > 0; {
		start := end
		day := forecastDate(series[end-1].date)
		dayTargets := 0
		for start > 0 && forecastDate(series[start-1].date).Equal(day) {
			start--
			last := len(series[start].closes) - 1 - maxHorizon
			if last >= fnetK {
				dayTargets += 1 + (last-fnetK)/maxHorizon
			}
		}
		if start == 0 {
			break // Keep at least the oldest training date.
		}
		if dayTargets != 0 {
			dates++
			targets += dayTargets
		}
		if start <= len(train) && dates >= forecastReviewMinimumDates && targets >= forecastReviewMinimumTargets {
			return series[:start], series[start:]
		}
		end = start
	}
	return train, validation
}

func reviewForecastCandidate(ctx context.Context, m *fnet, validation []fSeries, step int, inputID string) (*ForecastUpdateReview, error) {
	horizons := forecastReviewHorizons(step)
	maxHorizon := horizons[len(horizons)-1]
	review := &ForecastUpdateReview{Policy: forecastReviewPolicy, InputID: inputID, Decision: "insufficient_validation"}
	scores := make([]ForecastHoldoutScore, len(horizons))
	dates := map[time.Time]struct{}{}
	invalid := false
	for _, series := range validation {
		for anchor := fnetK; anchor+maxHorizon < len(series.closes); anchor += maxHorizon {
			if err := workCheck(ctx); err != nil {
				return nil, err
			}
			first := series.mins[anchor] + step
			start := anchor - fnetK
			path := m.predictPath(series.closes[start:anchor+1], series.mins[start:anchor+1],
				first, step, first+maxHorizon*step, 0, 0, nil)
			dates[forecastDate(series.date)] = struct{}{}
			review.Targets++
			if len(path) != maxHorizon || path[maxHorizon-1].networkSaturated {
				invalid = true
				continue
			}
			seed := series.closes[anchor]
			for i, horizon := range horizons {
				target := series.closes[anchor+horizon]
				errorModel := (path[horizon-1].close - target) / seed
				errorFlat := (seed - target) / seed
				score := &scores[i]
				score.ModelRMSE += errorModel * errorModel
				score.FlatRMSE += errorFlat * errorFlat
				score.ModelMAE += math.Abs(errorModel)
				score.FlatMAE += math.Abs(errorFlat)
			}
		}
	}
	review.Dates = len(dates)
	if invalid {
		review.Decision = "invalid_forecast"
		return review, nil
	}
	if review.Dates < forecastReviewMinimumDates || review.Targets < forecastReviewMinimumTargets {
		return review, nil
	}
	review.Decision = "published"
	n := float64(review.Targets)
	for i, horizon := range horizons {
		score := &scores[i]
		score.Minutes = step * horizon
		score.ModelRMSE, score.FlatRMSE = math.Sqrt(score.ModelRMSE/n), math.Sqrt(score.FlatRMSE/n)
		score.ModelMAE, score.FlatMAE = score.ModelMAE/n, score.FlatMAE/n
		if !coreFinite(score.ModelRMSE) || !coreFinite(score.FlatRMSE) || !coreFinite(score.ModelMAE) || !coreFinite(score.FlatMAE) {
			review.Decision = "invalid_forecast"
			return review, nil
		}
		if score.FlatRMSE <= 0 || score.FlatMAE <= 0 ||
			score.ModelRMSE > (1-forecastReviewMinimumGain)*score.FlatRMSE ||
			score.ModelMAE > (1-forecastReviewMinimumGain)*score.FlatMAE {
			review.Decision = "baseline_not_beaten"
		}
	}
	review.Scores = scores
	return review, nil
}

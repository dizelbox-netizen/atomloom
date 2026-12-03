package ai2runtime

import (
	"fmt"
	"time"

	"tradertip/internal/ai2"
	"tradertip/internal/risk"
)

const forecastStep = 15 * time.Minute

type ForecastQuality struct {
	Status          string                         `json:"status"`
	InputContract   string                         `json:"input_contract,omitempty"`
	IntervalMinutes int                            `json:"interval_minutes"`
	Horizons        map[int]ForecastHorizonQuality `json:"horizons"`
}

type ForecastHorizonQuality struct {
	Status    string   `json:"status"`
	Samples   int      `json:"samples"`
	Sessions  int      `json:"sessions"`
	ModelRMSE *float64 `json:"model_rmse,omitempty"`
	FlatRMSE  float64  `json:"flat_rmse,omitempty"`
	Skill     float64  `json:"skill,omitempty"`
	Coverage  float64  `json:"coverage,omitempty"`
}

func (q ForecastHorizonQuality) passed() bool {
	return q.Status == "passed" && q.Samples >= 20 && q.Sessions >= 4 &&
		q.FlatRMSE > 0 && finite(q.FlatRMSE) && q.ModelRMSE != nil && *q.ModelRMSE >= 0 &&
		1-*q.ModelRMSE/q.FlatRMSE >= 0.02 && q.Coverage >= 0.65 && q.Coverage <= 1
}

// ForecastAt verifies the source candle, timestamps and calibration of the
// published path. The caller screens chart points against the trading phase.
func (r *Record) ForecastAt(at time.Time, sandboxResearch bool) ([]Point, string) {
	if !currentObservation(r, at) {
		return nil, "forecast_observation_unavailable"
	}
	q := r.ForecastQuality
	if q == nil {
		return nil, "forecast_evidence_missing"
	}
	if (q.InputContract != ai2.CompleteM15Contract && !sandboxResearch) || q.IntervalMinutes != 15 {
		return nil, "input_coverage_unconfirmed"
	}
	switch q.Status {
	case "no_verified_horizons", "outside_observation_day", "invalid_forecast_values":
		return nil, q.Status
	case "passed":
	default:
		return nil, "forecast_evidence_invalid"
	}
	day := at.In(risk.MSK).Format(time.DateOnly)
	if r.SourceBar.IsZero() || !r.SourceBar.Equal(r.SourceBar.Truncate(forecastStep)) ||
		!r.SourceBar.Add(forecastStep).Equal(r.AsOf) || r.SourceBar.In(risk.MSK).Format(time.DateOnly) != day {
		return nil, "forecast_source_clock_invalid"
	}
	if len(r.Forecast) == 0 {
		return nil, "forecast_points_missing"
	}
	points := make([]Point, 0, len(r.Forecast))
	previous := r.AsOf
	for _, point := range r.Forecast {
		if !point.Time.After(previous) || !(point.Lo > 0 && point.Lo <= point.Price && point.Price <= point.Hi) || !finite(point.Hi) {
			return nil, "invalid_forecast_values"
		}
		horizon := point.Time.Sub(r.AsOf)
		if horizon%forecastStep != 0 || !q.Horizons[int(horizon/forecastStep)].passed() {
			return nil, "forecast_horizon_unverified"
		}
		previous = point.Time
		if point.Time.In(risk.MSK).Format(time.DateOnly) == day {
			points = append(points, point)
		}
	}
	if len(points) == 0 {
		return nil, "outside_observation_day"
	}
	return points, ""
}

type ForecastEstimate struct {
	Point   Point
	Minutes int
	Return  float64
}

// ForecastEstimateAt selects exactly the producer's declared signal horizon,
// keeping the feature comparable across tickers and evaluation sessions.
func (r *Record) ForecastEstimateAt(at time.Time) (ForecastEstimate, string) {
	points, issue := r.ForecastAt(at, false)
	switch issue {
	case "":
	case "forecast_observation_unavailable":
		return ForecastEstimate{}, "расчёт устарел или ещё недоступен на выбранное время"
	case "forecast_evidence_missing":
		return ForecastEstimate{}, "нет оценки точности ценового прогноза"
	case "input_coverage_unconfirmed":
		return ForecastEstimate{}, "для заявки нужны подтверждённые свечи M15"
	case "forecast_source_clock_invalid":
		return ForecastEstimate{}, "время опорной свечи не совпадает со временем расчёта"
	case "invalid_forecast_values":
		return ForecastEstimate{}, "цены или границы интервала прогноза некорректны"
	default:
		return ForecastEstimate{}, "цена на заявленном горизонте не прошла проверку"
	}
	if !finite(r.SourceClose) || r.SourceClose <= 0 {
		return ForecastEstimate{}, "нет подтверждённой опорной цены"
	}
	minutes := r.ExpectedHorizonMinutes
	if minutes <= 0 || minutes >= 24*60 || minutes%15 != 0 {
		return ForecastEstimate{}, "некорректный горизонт ценового прогноза"
	}
	target := r.AsOf.Add(time.Duration(minutes) * time.Minute)
	if !target.After(at) {
		return ForecastEstimate{}, fmt.Sprintf("цель на %d мин уже прошла", minutes)
	}
	for _, point := range points {
		if point.Time.Equal(target) {
			change := (point.Price - r.SourceClose) / r.SourceClose
			if !finite(change) {
				break
			}
			return ForecastEstimate{Point: point, Minutes: minutes, Return: change}, ""
		}
	}
	return ForecastEstimate{}, fmt.Sprintf("нет подтверждённой цели на %d мин", minutes)
}

package aistrat

import (
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"time"
)

//go:embed forecast_gap_range.json
var gapRangeArtifact []byte

type gapRangeCalibration struct {
	Lookback                  int
	MaximumLookbackMinutes    int
	MaximumGapMinutes         int
	FreshnessExclusiveMinutes int
	VolatilityFloor           float64
	EvaluationSessions        int
	Fresh, Lagged             []priceRangeBand
}

func loadGapRangeCalibration() (gapRangeCalibration, error) {
	const expected = "a768adfae88ceecaca3841acc7617d3f87833cd94dde14b659f335285adf7212"
	var calibration gapRangeCalibration
	if fmt.Sprintf("%x", sha256.Sum256(gapRangeArtifact)) != expected || json.Unmarshal(gapRangeArtifact, &calibration) != nil {
		return calibration, fmt.Errorf("gap range calibration differs from the evaluated artifact")
	}
	return calibration, nil
}

// GapPriceRange is only used when the complete-window calculation is absent.
// The clock and the distances between actual closes match the calibration.
func (m *ResearchChartForecast) GapPriceRange(s *AIStrategy, day, at time.Time, bars []BarRecord) (ForecastView, bool) {
	available := time.Date(2026, 11, 12, 0, 0, 0, 0, mskZone)
	if m == nil || s == nil || s.cfg.AnalysisIntervalMin != 5 || at.Before(available) {
		return ForecastView{}, false
	}
	cal := m.gapRange
	closed := s.forecastInputAt(day, bars, at)
	if len(closed) < cal.Lookback {
		return ForecastView{}, false
	}
	window := closed[len(closed)-cal.Lookback:]
	last := window[len(window)-1].Bar
	anchor := last.Time.Add(priceRangeStep)
	age := at.Sub(anchor)
	if age < 0 || age >= time.Duration(cal.FreshnessExclusiveMinutes)*time.Minute ||
		last.Time.Sub(window[0].Bar.Time) > time.Duration(cal.MaximumLookbackMinutes)*time.Minute {
		return ForecastView{}, false
	}
	var sum float64
	for i := 1; i < len(window); i++ {
		start, end := window[i-1].Bar, window[i].Bar
		gap := end.Time.Sub(start.Time)
		if gap < priceRangeStep || gap > time.Duration(cal.MaximumGapMinutes)*time.Minute {
			return ForecastView{}, false
		}
		change := math.Log(end.Close) - math.Log(start.Close)
		sum += change * change / float64(gap/priceRangeStep)
	}
	scale := math.Max(cal.VolatilityFloor, math.Sqrt(sum/float64(len(window)-1)))
	bands := cal.Fresh
	if age >= priceRangeStep {
		bands = cal.Lagged
	}
	view := ForecastView{Source: ForecastSource{Method: PriceRangeMethod, At: at,
		Scope: "research_chart_price_range_gaps", InputsAvailableThrough: available, InputBoundKnown: true}}
	detail := fmt.Sprintf("Короткий диапазон по %d закрытым свечам с учётом интервалов между ними. Последняя свеча закрылась в %s МСК. ",
		cal.Lookback, anchor.In(mskZone).Format("15:04"))
	return priceRangeView(view, day, anchor, last.Close, scale, bands, detail, cal.EvaluationSessions)
}

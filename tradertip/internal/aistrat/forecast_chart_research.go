package aistrat

import (
	_ "embed"
	"fmt"
	"time"
)

// This diagnostic model reproduced the weights in
// research/forecast-archive-forward-2026-11-19. It is independent of the
// forecast store and never supplies a decision plan.
//
//go:embed forecast_chart_archive.json
var researchChartWeights []byte

type ResearchChartForecast struct {
	net       *fnet
	interval  priceRangeCalibration
	gapRange  gapRangeCalibration
	quantiles *quantileRangeModel
}

func LoadResearchChartForecast() (*ResearchChartForecast, error) {
	net, err := parseForecastNetwork(researchChartWeights)
	if err != nil {
		return nil, err
	}
	const expected = "b35db5256e6f70196576faaa1af8abc36e31b0c7ac5001ed94448a7c4b0c58b1"
	if id, err := forecastWeightsHash(net); err != nil || id != expected {
		return nil, fmt.Errorf("research chart weights differ from the evaluated model")
	}
	interval, err := loadPriceRangeCalibration()
	if err != nil {
		return nil, err
	}
	gapRange, err := loadGapRangeCalibration()
	if err != nil {
		return nil, err
	}
	quantiles, err := loadQuantileRangeModel()
	if err != nil {
		return nil, err
	}
	return &ResearchChartForecast{net: net, interval: interval, gapRange: gapRange, quantiles: quantiles}, nil
}

// Chart can serve the most recent earlier calculation for an unpinned view.
// A user-selected instant still requires a full window ending at that instant.
func (m *ResearchChartForecast) Chart(s *AIStrategy, day, at time.Time, bars []BarRecord, allowEarlier bool) (ForecastView, bool) {
	const step, horizon = 5, 60
	// The model used candles before 2026. Keep the displayed sample after
	// the latest session used to evaluate the research release.
	available := time.Date(2026, 11, 12, 0, 0, 0, 0, mskZone)
	if m == nil || s == nil || s.cfg.AnalysisIntervalMin != step || at.Before(available) {
		return ForecastView{}, false
	}
	closed := s.forecastInputAt(day, bars, at)
	detail := "Исследовательский прогноз до 60 минут. На 55 сессиях модель не показала устойчивого преимущества перед сценарием неизменной цены."
	if forecastNetworkInputRefusal(closed, step, at) != nil {
		if !allowEarlier {
			return ForecastView{}, false
		}
		latest, run := -1, 0
		for i, row := range closed {
			if i == 0 || !closed[i-1].Bar.Time.Add(step*time.Minute).Equal(row.Bar.Time) {
				run = 0
			}
			run++
			if run >= fnetK+1 {
				latest = i
			}
		}
		if latest < 0 {
			return ForecastView{}, false
		}
		closed = closed[:latest+1]
		at = closed[latest].Bar.Time.Add(step * time.Minute)
		detail = fmt.Sprintf("Последний доступный расчёт на %s МСК. %s", at.In(mskZone).Format("15:04"), detail)
	}
	closes, minutes := analysisCloses(closed[len(closed)-fnetK-1:], step)
	if len(minutes) != fnetK+1 {
		return ForecastView{}, false
	}
	start := minutes[len(minutes)-1] + step
	curve := forecastAfter(forecastPoints(day, step, m.net.predictPath(closes, minutes, start, step, min(24*60, start+horizon), 0, 0, nil)), at)
	if len(curve) == 0 || forecastNetworkSaturated(curve) {
		return ForecastView{}, false
	}
	last := closed[len(closed)-1].Bar
	anchor := ForecastPoint{Time: last.Time.Add(step * time.Minute).Format(time.RFC3339), Price: last.Close}
	return ForecastView{
		Source: ForecastSource{Method: "network", At: at, InputsAvailableThrough: available,
			InputBoundKnown: true, Detail: detail, Scope: "research_chart_network"},
		Alternative:   &ForecastAlternative{Method: "network_research", Points: append([]ForecastPoint{anchor}, curve...)},
		Plan:          &ForecastTradePlan{Signal: "HOLD", Reason: detail},
		ReversalInput: s.reversalInputIssue(closed, at),
	}, true
}

// MarketPath shows the recursive model output alongside the calibrated range.
// Only the market chart uses this path. The first saturated point ends it.
func (m *ResearchChartForecast) MarketPath(s *AIStrategy, day, at, until time.Time, bars []BarRecord) []ForecastPoint {
	const step = 5
	available := time.Date(2026, 11, 12, 0, 0, 0, 0, mskZone)
	if m == nil || s == nil || s.cfg.AnalysisIntervalMin != step || at.Before(available) || !until.After(at) {
		return nil
	}
	closed := s.forecastInputAt(day, bars, at)
	if forecastNetworkInputRefusal(closed, step, at) != nil {
		return nil
	}
	closes, minutes := analysisCloses(closed[len(closed)-fnetK-1:], step)
	if len(minutes) != fnetK+1 {
		return nil
	}
	end := 24 * 60
	if until.Before(SessionEnd(day)) {
		local := until.In(mskZone)
		end = local.Hour()*60 + local.Minute()
	}
	end -= end % step // Forecast prices are stamped at the candle's close.
	start := minutes[len(minutes)-1] + step
	curve := forecastAfter(forecastPoints(day, step, m.net.predictPath(closes, minutes, start, step, end, 0, 0, nil)), at)
	for i, point := range curve {
		if point.networkSaturated {
			curve = curve[:i]
			break
		}
	}
	if len(curve) == 0 {
		return nil
	}
	last := closed[len(closed)-1].Bar
	anchor := ForecastPoint{Time: last.Time.Add(step * time.Minute).Format(time.RFC3339), Price: last.Close}
	return append([]ForecastPoint{anchor}, curve...)
}

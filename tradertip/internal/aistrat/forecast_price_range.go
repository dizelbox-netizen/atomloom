package aistrat

import (
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"time"
)

const PriceRangeMethod = "price_range_research"
const priceRangeStep = 5 * time.Minute

//go:embed forecast_price_range.json
var priceRangeArtifact []byte

// ComparePriceRanges evaluates the chart model and its price-only control on
// exactly the same causal window. Neither view grants execution permission.
func (m *ResearchChartForecast) ComparePriceRanges(s *AIStrategy, day, at time.Time, bars []BarRecord) (candidate, control ForecastView, ok bool) {
	if m == nil || m.quantiles == nil || at.Before(m.quantiles.RegisteredAt) {
		return candidate, control, false
	}
	candidate, ok = m.PriceRange(s, day, at, bars, false)
	if !ok || candidate.Source.Scope != quantileRangeScope {
		return candidate, control, false
	}
	baseline := *m
	baseline.quantiles = nil
	control, ok = baseline.PriceRange(s, day, at, bars, false)
	return candidate, control, ok
}

func QuantileRangeIdentity() string {
	return fmt.Sprintf("%x", sha256.Sum256(quantileRangeArtifact))
}

type priceRangeBand struct {
	Minute      int
	Lo          float64
	Hi          float64
	CoverageMin float64
	CoverageMax float64
}

type priceRangeCalibration struct {
	Lookback         int
	VolatilityFloor  float64
	NominalCoverage  float64
	EvaluationBefore string
	Bands            []priceRangeBand
}

func loadPriceRangeCalibration() (priceRangeCalibration, error) {
	const expected = "0ed232986378ee63f22e557a42f6f8672aa08df6eb207f9852f37a949b003149"
	var m priceRangeCalibration
	if fmt.Sprintf("%x", sha256.Sum256(priceRangeArtifact)) != expected || json.Unmarshal(priceRangeArtifact, &m) != nil {
		return m, fmt.Errorf("price range calibration differs from the evaluated artifact")
	}
	return m, nil
}

// PriceRange estimates dispersion around the last close. Its points are
// chart data and are never passed to signal or execution evaluation.
func (m *ResearchChartForecast) PriceRange(s *AIStrategy, day, at time.Time, bars []BarRecord, allowEarlier bool) (ForecastView, bool) {
	available := time.Date(2026, 11, 12, 0, 0, 0, 0, mskZone)
	v := ForecastView{Source: ForecastSource{Method: PriceRangeMethod, At: at,
		Scope: "research_chart_price_range", InputsAvailableThrough: available, InputBoundKnown: true}}
	if m == nil || s == nil || s.cfg.AnalysisIntervalMin != 5 || at.Before(available) {
		v.Source.Issue = "forecast_range_date_unavailable"
		v.Source.Detail = "Оценка диапазона доступна для сессий с 12 ноября 2026 года."
		return v, false
	}
	cal := m.interval
	closed := s.forecastInputAt(day, bars, at)
	count, anchor := recentClosedWindow(closed, priceRangeStep, cal.Lookback)
	detail := ""
	if count < cal.Lookback || !at.Before(anchor.Add(priceRangeStep)) {
		if allowEarlier {
			latest, run := -1, 0
			for i, row := range closed {
				if i == 0 || !closed[i-1].Bar.Time.Add(priceRangeStep).Equal(row.Bar.Time) {
					run = 0
				}
				run++
				if run >= cal.Lookback {
					latest = i
				}
			}
			if latest >= 0 {
				closed = closed[:latest+1]
				count, anchor = recentClosedWindow(closed, priceRangeStep, cal.Lookback)
				at, v.Source.At = anchor, anchor
				detail = fmt.Sprintf("Последний доступный расчёт от %s МСК. ", anchor.In(mskZone).Format("15:04"))
			}
		}
		if count < cal.Lookback || !at.Before(anchor.Add(priceRangeStep)) {
			v.Source.Issue = "forecast_range_window_unavailable"
			v.ChartBars = closed[len(closed)-count:]
			if anchor.IsZero() {
				v.Source.Detail = "На выбранное время нет подтверждённых закрытых пятиминутных свечей."
			} else {
				v.Source.Detail = fmt.Sprintf("В непрерывной серии %d из %d нужных свечей. Последняя свеча закрылась в %s МСК.",
					count, cal.Lookback, anchor.In(mskZone).Format("15:04"))
				if !at.Before(anchor.Add(priceRangeStep)) {
					v.Source.Detail += " Следующая пятиминутная свеча отсутствует."
				}
			}
			return v, false
		}
	}
	window := closed[len(closed)-cal.Lookback:]
	last := window[len(window)-1].Bar.Close
	scale := recentRangeVolatility(window, cal.VolatilityFloor)
	if m.quantiles != nil {
		if features, ok := quantileRangeFeatures(window, anchor, scale); ok {
			v.Source.Scope = quantileRangeScope
			if anchor.Before(m.quantiles.RegisteredAt) {
				detail += "Ретроспективный расчёт по закрытым свечам. "
			}
			detail += "Диапазон учитывает движение цены, объём и время дня. "
			return priceRangeView(v, day, anchor, last, scale, m.quantiles.bands(features), detail, m.quantiles.Sessions)
		}
		detail += "Данных для оценки по цене и объёму недостаточно. "
	}
	return priceRangeView(v, day, anchor, last, scale, cal.Bands, detail+"Диапазон по недавним изменениям цены. ", 55)
}

func recentRangeVolatility(window []BarRecord, floor float64) float64 {
	var sum float64
	for i := 1; i < len(window); i++ {
		change := math.Log(window[i].Bar.Close) - math.Log(window[i-1].Bar.Close)
		sum += change * change
	}
	return math.Max(floor, math.Sqrt(sum/float64(len(window)-1)))
}

func priceRangeView(v ForecastView, day, anchor time.Time, last, scale float64, bands []priceRangeBand, detail string, sessions int) (ForecastView, bool) {
	points := []ForecastPoint{{Time: anchor.In(mskZone).Format(time.RFC3339), Price: last, Lo: last, Hi: last}}
	minCoverage, maxCoverage := 1.0, 0.0
	for _, band := range bands {
		target := anchor.Add(time.Duration(band.Minute) * time.Minute).In(mskZone)
		if target.Before(SessionEnd(day.In(mskZone))) && target.After(v.Source.At) {
			lo, hi := last*math.Exp(band.Lo*scale), last*math.Exp(band.Hi*scale)
			if !coreFinite(lo) || !coreFinite(hi) || lo <= 0 || hi < lo {
				v.Source.Issue = "forecast_range_invalid_bounds"
				v.Source.Detail = "Границы диапазона выходят за допустимые числовые значения."
				return v, false
			}
			points = append(points, ForecastPoint{Time: target.Format(time.RFC3339), Price: last,
				Lo: lo, Hi: hi})
			minCoverage = math.Min(minCoverage, band.CoverageMin)
			maxCoverage = math.Max(maxCoverage, band.CoverageMax)
		}
	}
	if len(points) < 2 {
		v.Source.Issue = "forecast_range_no_remaining_time"
		v.Source.Detail = "За выбранным временем в этой дате нет полного пятиминутного горизонта."
		return v, false
	}
	v.Source.Detail = detail + fmt.Sprintf("На %d проверенных сессиях фактическая цена попадала в диапазон в %.1f–%.1f%% случаев в зависимости от горизонта и периода. Точность прогноза направления пока не подтверждена.",
		sessions, 100*minCoverage, 100*maxCoverage)
	v.Alternative = &ForecastAlternative{Method: PriceRangeMethod, Points: points}
	v.Plan = &ForecastTradePlan{Signal: "HOLD", Reason: v.Source.Detail}
	return v, true
}

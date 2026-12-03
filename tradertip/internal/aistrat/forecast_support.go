package aistrat

import (
	"math"
	"time"
)

// fBar.min is a target candle's beginning, consistent with the training rows.
// Public forecast prices refer to that candle's close, not its opening time.
func forecastTargetTime(day time.Time, begin, step int) (time.Time, bool) {
	if step <= 0 || step > 1440 || begin < 0 || begin >= 1440 || begin%step != 0 {
		return time.Time{}, false
	}
	day = forecastDate(day)
	at := day.Add(time.Duration(begin+step) * time.Minute)
	return at, at.Before(day.AddDate(0, 0, 1))
}

func forecastPoints(day time.Time, step int, bars []fBar) []ForecastPoint {
	points := make([]ForecastPoint, 0, len(bars))
	for _, bar := range bars {
		if !coreFinite(bar.close) || bar.close <= 0 || !coreFinite(bar.lo) || !coreFinite(bar.hi) {
			return nil
		}
		at, ok := forecastTargetTime(day, bar.min, step)
		if !ok {
			continue
		}
		points = append(points, ForecastPoint{Time: at.Format(time.RFC3339), Price: bar.close, Lo: bar.lo, Hi: bar.hi,
			networkSaturated: bar.networkSaturated})
	}
	return points
}

func forecastCutoff(day, requested, now time.Time) time.Time {
	if !requested.IsZero() {
		return requested
	}
	if forecastDate(day).Equal(forecastDate(now)) {
		return now
	}
	// Preserve the existing retrospective full-day chart, which is research
	// with current weights, not a claim that these predictions existed then.
	return time.Time{}
}

func forecastAfter(points []ForecastPoint, at time.Time) []ForecastPoint {
	if at.IsZero() {
		return points
	}
	result := make([]ForecastPoint, 0, len(points))
	for _, point := range points {
		when, err := time.Parse(time.RFC3339Nano, point.Time)
		if err == nil && when.After(at) {
			result = append(result, point)
		}
	}
	return result
}

func observedBuckets(sp *shapeProfile, closes []float64, minutes []int) []bool {
	if sp == nil || sp.nb <= 0 || sp.step <= 0 {
		return nil
	}
	known := make([]bool, sp.nb)
	if len(closes) != len(minutes) {
		return known
	}
	for i, minute := range minutes {
		if minute >= 0 && minute%sp.step == 0 && minute/sp.step < sp.nb && coreFinite(closes[i]) && closes[i] > 0 {
			known[minute/sp.step] = true
		}
	}
	return known
}

func observedWindow(known []bool, first, last int) bool {
	if first < 0 || last < first || last >= len(known) {
		return false
	}
	for i := first; i <= last; i++ {
		if !known[i] {
			return false
		}
	}
	return true
}

// Indicators need 32 real one-step returns, hence 33 consecutive prices. EMA
// starts at the first observation of this segment, without fabricated pre-open
// or break prices. Time-of-day remains the original absolute bucket coordinate.
func observedFeatureVector(path []float64, known []bool, at, nb int, context []float64) []float64 {
	if !observedWindow(known, at-stateWarmup, at) || at >= len(path) {
		return nil
	}
	start := at
	for start > 0 && known[start-1] {
		start--
	}
	prefix := append([]float64(nil), path[:at+1]...)
	for i := 0; i < start; i++ {
		prefix[i] = path[start]
	}
	return featVecCtx(prefix, at, nb, context)
}

// Map a historical anchor onto today's anchor by elapsed horizon. NaN means
// no observed target, never a zero return or a fake closed-market price.
func analogRelative(path []float64, known []bool, historical, current, nb int) []float64 {
	result := make([]float64, nb)
	for i := range result {
		result[i] = math.NaN()
	}
	if historical < 0 || historical >= len(path) || historical >= len(known) || !known[historical] {
		return result
	}
	for i := current; i < nb; i++ {
		target := historical + i - current
		if i < 0 || target < 0 || target >= len(path) || target >= len(known) {
			continue
		}
		if known[target] {
			result[i] = path[target] - path[historical]
		}
	}
	return result
}

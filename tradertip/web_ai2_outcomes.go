package main

import (
	"cmp"
	"math"
	"slices"
	"time"

	"tradertip/internal/ai2"
	"tradertip/internal/aistrat"
	"tradertip/internal/risk"
)

type ai2Outcome struct {
	AI2Point
	Minutes              int                   `json:"minutes"`
	Status               string                `json:"status"`
	Actual               float64               `json:"actual,omitempty"`
	Error                *float64              `json:"error,omitempty"`
	FlatError            *float64              `json:"flatError,omitempty"`
	FlatComparison       string                `json:"flatComparison,omitempty"`
	PublicationReference *ai2ForecastReference `json:"publicationReference,omitempty"`
	Inside               *bool                 `json:"inside,omitempty"`
}

type ai2ForecastReference struct {
	ClosedAt   time.Time `json:"closedAt"`
	Price      float64   `json:"price"`
	Error      float64   `json:"error"`
	Comparison string    `json:"comparison"`
}

type ai2ModuleOutcome struct {
	Status            string     `json:"status"`
	Target            *time.Time `json:"target,omitempty"`
	Minutes           int        `json:"minutes,omitempty"`
	ExpectedReturnPct *float64   `json:"expectedReturnPct,omitempty"`
	ActualReturnPct   *float64   `json:"actualReturnPct,omitempty"`
	DirectionMatches  *bool      `json:"directionMatches,omitempty"`
}

func confirmedChartClose(bar aistrat.BarRecord, ticker string) time.Time {
	minutes := bar.Bar.DurationMinutes
	if minutes == 0 {
		minutes = bar.Observation.IntervalMinutes
	}
	if ticker == "" || bar.Ticker != ticker || minutes <= 0 || minutes > 15 || bar.Bar.Time.IsZero() ||
		!(bar.Bar.Close > 0) || math.IsInf(bar.Bar.Close, 0) || !(bar.Bar.Volume > 0) || math.IsInf(bar.Bar.Volume, 0) {
		return time.Time{}
	}
	return bar.Bar.Time.Add(time.Duration(minutes) * time.Minute)
}

type chartCloseSeries map[int64]float64

const (
	forecastSourceCloseConflict  = "source_close_conflict"
	forecastOutcomeCloseConflict = "outcome_close_conflict"
)

// The broker and CSV decoders can round the same exchange price to adjacent floats.
// Zero remains distinct from any observed price because it marks conflicting input.
func sameChartClose(a, b float64) bool {
	if a == b {
		return true
	}
	low, high := math.Min(a, b), math.Max(a, b)
	return low > 0 && !math.IsInf(high, 0) && high <= math.Nextafter(low, math.Inf(1))
}

// Zero at a recorded clock means the sources disagreed. An absent clock has
// no observation and must not cancel the comparison of a known target.
func (series chartCloseSeries) conflictsAt(at time.Time) bool {
	price, present := series[at.UnixNano()]
	return present && price == 0
}

func (series chartCloseSeries) withoutConflicts(bars []aistrat.BarRecord) []aistrat.BarRecord {
	disputed := func(bar aistrat.BarRecord) bool { return series.conflictsAt(aiChartClosedAt(bar)) }
	if !slices.ContainsFunc(bars, disputed) {
		return bars
	}
	return slices.DeleteFunc(slices.Clone(bars), disputed)
}

func (series chartCloseSeries) add(at time.Time, price float64, day string, now time.Time) {
	if at.IsZero() || at.After(now) || at.In(risk.MSK).Format(time.DateOnly) != day ||
		!(price > 0) || math.IsInf(price, 0) {
		return
	}
	key := at.UnixNano()
	if previous, ok := series[key]; ok {
		if !sameChartClose(price, previous) {
			// Conflicting rows at one instant do not have an authoritative price.
			series[key] = 0
		}
		return
	}
	series[key] = price
}

type aiChartData struct {
	bars   []aistrat.BarRecord
	closes chartCloseSeries
	gaps   map[int64]bool
}

func (history aiChartData) withBrokerBars(bars []aistrat.BarRecord, ticker, day string, now time.Time) aiChartData {
	merged := mergeChartHistory(history.bars, bars, ticker, day, now)
	for clock, price := range history.closes {
		if price == 0 {
			merged.closes[clock] = 0
		}
	}
	return merged.withoutConflicts()
}

func (history aiChartData) withoutConflicts() aiChartData {
	history.bars = history.closes.withoutConflicts(history.bars)
	for clock, price := range history.closes {
		if price != 0 {
			continue
		}
		next, _ := slices.BinarySearchFunc(history.bars, clock, func(bar aistrat.BarRecord, at int64) int {
			return cmp.Compare(aiChartClosedAt(bar).UnixNano(), at)
		})
		if next < len(history.bars) {
			if history.gaps == nil {
				history.gaps = make(map[int64]bool)
			}
			history.gaps[aiChartClosedAt(history.bars[next]).UnixNano()] = true
		}
	}
	return history
}

// Merge on the close clock, retaining the local chart and filling only gaps.
// A disagreement at one clock withholds the corresponding outcome.
func mergeChartHistory(local, broker []aistrat.BarRecord, ticker, day string, now time.Time) aiChartData {
	actual := make(chartCloseSeries)
	displayed := make(chartCloseSeries)
	for _, bar := range local {
		if bar.Ticker == ticker {
			displayed.add(aiChartClosedAt(bar), bar.Bar.Close, day, now)
			actual.add(confirmedChartClose(bar, ticker), bar.Bar.Close, day, now)
		}
	}
	var extra []aistrat.BarRecord
	for _, bar := range broker {
		at := aiChartClosedAt(bar)
		if bar.Ticker != ticker || bar.Bar.Time.IsZero() || at.After(now) || at.In(risk.MSK).Format(time.DateOnly) != day ||
			!(bar.Bar.Close > 0) || math.IsInf(bar.Bar.Close, 0) {
			continue
		}
		if _, exists := displayed[at.UnixNano()]; !exists {
			extra = append(extra, bar)
			displayed.add(at, bar.Bar.Close, day, now)
		}
		if verified := confirmedChartClose(bar, ticker); !verified.IsZero() {
			displayed.add(at, bar.Bar.Close, day, now)
			actual.add(verified, bar.Bar.Close, day, now)
		}
	}
	for clock, price := range actual {
		if !sameChartClose(displayed[clock], price) {
			actual[clock] = 0
		}
	}
	bars := local
	if len(extra) > 0 {
		bars = append(slices.Clone(local), extra...)
		slices.SortStableFunc(bars, func(a, b aistrat.BarRecord) int {
			return aiChartClosedAt(a).Compare(aiChartClosedAt(b))
		})
	}
	return (aiChartData{bars: bars, closes: actual, gaps: chartPriceGaps(local, broker, ticker, day, now)}).withoutConflicts()
}

func (f aiTickerForecast) ai2ChartCloses(day string, now time.Time) chartCloseSeries {
	if f.chartCloses != nil || len(f.Bars) == 0 {
		return f.chartCloses
	}
	closes := make(chartCloseSeries)
	for _, bar := range f.Bars {
		closes.add(bar.confirmedAt, bar.C, day, now)
	}
	return closes
}

func (r *AI2Rec) chartSourceIssue(closes chartCloseSeries) string {
	if r == nil || r.AsOf.IsZero() {
		return ""
	}
	if closes.conflictsAt(r.AsOf) {
		return forecastSourceCloseConflict
	}
	if anchor := closes[r.AsOf.UnixNano()]; anchor > 0 && r.SourceClose > 0 && !sameChartClose(anchor, r.SourceClose) {
		return "source_revised"
	}
	return ""
}

func (r *ai2ChartRecord) setOutcomes(closes chartCloseSeries, now time.Time) {
	if r == nil {
		return
	}
	r.SourceIssue = r.chartSourceIssue(closes)
	r.ModuleOutcome = r.observeModule(closes, now)
	r.ForecastPublication.setOutcomes(closes, now)
	if len(r.Forecast) == 0 {
		return
	}
	outcomes := make([]ai2Outcome, 0, len(r.Forecast))
	anchor := closes[r.AsOf.UnixNano()]
	closeAt, closePrice := r.closeBeforePublication(closes)
	for _, point := range r.Forecast {
		out := ai2Outcome{AI2Point: point, Minutes: int(point.Time.Sub(r.AsOf) / time.Minute)}
		actual := closes[point.Time.UnixNano()]
		switch {
		case r.publishedAt.IsZero() || !point.Time.After(r.publishedAt):
			out.Status = "late_publication"
		case r.SourceIssue != "":
			out.Status = r.SourceIssue
		case point.Time.After(now):
			out.Status = "pending"
		case closes.conflictsAt(point.Time):
			out.Status = forecastOutcomeCloseConflict
		case actual <= 0:
			out.Status = "close_unavailable"
		default:
			errorRub := math.Abs(point.Price - actual)
			inside := point.Lo <= actual && actual <= point.Hi
			out.Status, out.Actual, out.Error, out.Inside = "observed", actual, &errorRub, &inside
			if anchor > 0 {
				flatError := math.Abs(anchor - actual)
				out.FlatError = &flatError
				out.FlatComparison = compareAI2Errors(errorRub, flatError)
			}
			if !closeAt.IsZero() {
				referenceError := math.Abs(closePrice - actual)
				out.PublicationReference = &ai2ForecastReference{ClosedAt: closeAt, Price: closePrice,
					Error: referenceError, Comparison: compareAI2Errors(errorRub, referenceError)}
			}
		}
		outcomes = append(outcomes, out)
	}
	r.Outcomes = outcomes
}

// The chart can reconstruct a newer close by exchange time. That history does
// not attest when the client received the price, so this is a retrospective
// comparison, separate from the original-input benchmark.
func (r *ai2ChartRecord) closeBeforePublication(closes chartCloseSeries) (time.Time, float64) {
	published := r.publishedAt
	if r.AsOf.IsZero() || !published.After(r.AsOf) || r.phase.from.IsZero() ||
		published.Before(r.phase.from) || !published.Before(r.phase.until) {
		return time.Time{}, 0
	}
	latest := r.AsOf.UnixNano()
	var price float64
	for at, value := range closes {
		if at > latest && at >= r.phase.from.UnixNano() && at <= published.UnixNano() {
			latest, price = at, value
		}
	}
	closedAt := time.Unix(0, latest).In(risk.MSK)
	if !(price > 0) || math.IsInf(price, 0) || published.Sub(closedAt) > brokerChartMinutes*time.Minute {
		return time.Time{}, 0
	}
	return closedAt, price
}

func compareAI2Errors(modelError, flatError float64) string {
	// Match the precision used in the outcome table.
	switch model, flat := math.Round(modelError*1e4), math.Round(flatError*1e4); {
	case model < flat:
		return "lower_error"
	case model > flat:
		return "higher_error"
	default:
		return "equal_error"
	}
}

// The module's return starts at its input close and uses its own horizon.
// A charted range may use a different model, base price or target.
func (r *ai2ChartRecord) observeModule(closes chartCloseSeries, now time.Time) *ai2ModuleOutcome {
	const step = 15 * time.Minute
	horizon := r.ExpectedHorizonMinutes
	if horizon == 0 || r.SourceClose == 0 {
		return &ai2ModuleOutcome{Status: "metadata_unavailable"}
	}
	q := r.ForecastQuality
	expected := r.ExpectedReturn * 100
	if horizon < 15 || horizon > 24*60 || horizon%15 != 0 ||
		!(r.SourceClose > 0) || math.IsInf(r.SourceClose, 0) || math.IsNaN(expected) || math.IsInf(expected, 0) ||
		q == nil || q.IntervalMinutes != 15 || (q.InputContract != ai2.CompleteM15Contract && !r.sandboxResearch()) ||
		!r.SourceBar.Equal(r.SourceBar.Truncate(step)) || !r.SourceBar.Add(step).Equal(r.AsOf) ||
		r.publishedAt.IsZero() || r.publishedAt.Before(r.AsOf) {
		return &ai2ModuleOutcome{Status: "metadata_unverified"}
	}
	target := r.AsOf.Add(time.Duration(horizon) * time.Minute)
	out := &ai2ModuleOutcome{Target: &target, Minutes: horizon, ExpectedReturnPct: &expected}
	switch {
	case !target.After(r.publishedAt):
		out.Status = "late_publication"
	case r.SourceIssue != "":
		out.Status = r.SourceIssue
	case r.phase.issue != "":
		out.Status = r.phase.issue
	case !sameChartDay(r.SourceBar, target) || (!r.phase.until.IsZero() && (r.SourceBar.Before(r.phase.from) || target.After(r.phase.until))):
		out.Status = "forecast_range_no_remaining_time"
	case target.After(now):
		out.Status = "pending"
	case closes[r.AsOf.UnixNano()] <= 0:
		out.Status = "anchor_unavailable"
	default:
		for at := r.AsOf.Add(step); !at.After(target); at = at.Add(step) {
			if closes.conflictsAt(at) {
				out.Status = forecastOutcomeCloseConflict
				return out
			}
			if closes[at.UnixNano()] <= 0 {
				out.Status = "close_unavailable"
				return out
			}
		}
		actual := (closes[target.UnixNano()]/r.SourceClose - 1) * 100
		if math.IsNaN(actual) || math.IsInf(actual, 0) {
			out.Status = "close_unavailable"
			return out
		}
		out.Status, out.ActualReturnPct = "observed", &actual
		if r.Direction == 1 || r.Direction == -1 {
			matches := float64(r.Direction)*actual > 0
			out.DirectionMatches = &matches
		}
	}
	return out
}

func sameChartDay(a, b time.Time) bool {
	return a.In(risk.MSK).Format(time.DateOnly) == b.In(risk.MSK).Format(time.DateOnly)
}

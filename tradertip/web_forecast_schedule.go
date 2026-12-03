package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/researchstore"
	"tradertip/internal/risk"
	"tradertip/internal/sessioncalendar"
	"tradertip/internal/sessionfeed"
)

type chartSchedulePublication struct {
	calendar             *sessioncalendar.Calendar
	observed, validUntil time.Time
}

const (
	chartScheduleCacheDays = 4
	chartScheduleCacheTTL  = 30 * time.Second
)

// Keep recently selected days, ordered from least to most recently used.
type chartScheduleHistory struct {
	mu   sync.Mutex
	days []*chartScheduleDay
}

type chartScheduleDay struct {
	root, day    string
	mu           sync.Mutex
	loaded       time.Time
	publications []chartSchedulePublication
}

func (history *chartScheduleHistory) cachedDay(root, day string) *chartScheduleDay {
	history.mu.Lock()
	defer history.mu.Unlock()
	for i, entry := range history.days {
		if entry.root == root && entry.day == day {
			copy(history.days[i:], history.days[i+1:])
			history.days[len(history.days)-1] = entry
			return entry
		}
	}
	entry := &chartScheduleDay{root: root, day: day}
	if len(history.days) == chartScheduleCacheDays {
		copy(history.days, history.days[1:])
		history.days[len(history.days)-1] = entry
	} else {
		history.days = append(history.days, entry)
	}
	return entry
}

func (history *chartScheduleHistory) publicationsFor(root string, at time.Time) []chartSchedulePublication {
	day := at.In(risk.MSK).Format("20060102")
	cached := history.cachedDay(root, day)
	// A slow archive read for one day leaves the other cached days available.
	cached.mu.Lock()
	defer cached.mu.Unlock()
	now := time.Now()
	if now.Sub(cached.loaded) < chartScheduleCacheTTL {
		return cached.publications
	}
	var publications []chartSchedulePublication
	entries, _ := os.ReadDir(root)
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), day+"-") {
			continue
		}
		path := filepath.Join(root, entry.Name(), "current.json")
		raw, err := researchstore.ReadFile(path, 2<<20)
		if err != nil {
			continue
		}
		cal, pub, issue := sessionfeed.Verify(path, raw, now)
		if issue == "" {
			publications = append(publications, chartSchedulePublication{cal, pub.ObservedAt, pub.ValidUntil})
		}
	}
	cached.loaded, cached.publications = now, publications
	return publications
}

type chartTradingPhase struct {
	from, until time.Time
	issue       string
}

const forecastInstrumentPhaseUnconfirmed = "forecast_instrument_phase_unconfirmed"

func (d *dashboard) forecastPhase(ticker string, at time.Time) chartTradingPhase {
	if d.eng == nil || d.eng.sessionSchedule == nil {
		return chartTradingPhase{}
	}
	schedule := d.eng.sessionSchedule
	schedule.mu.RLock()
	var latest chartSchedulePublication
	if schedule.issue == "" && schedule.Calendar != nil && !schedule.ObservedAt.After(at) && !schedule.ReceivedAt.After(at) {
		latest = chartSchedulePublication{schedule.Calendar, schedule.ObservedAt, schedule.ValidUntil}
	}
	schedule.mu.RUnlock()
	if schedule.path != "" {
		for _, pub := range d.aiChartSchedule.publicationsFor(filepath.Join(filepath.Dir(schedule.path), "evidence"), at) {
			if !pub.observed.After(at) && pub.observed.After(latest.observed) {
				latest = pub
			}
		}
	}
	if latest.calendar == nil {
		return chartTradingPhase{issue: "forecast_calendar_unavailable"}
	}
	phase := latest.calendar.WindowFor(ticker, at, at.Add(time.Nanosecond), at)
	if phase.Reason == "calendar_day_unknown" || phase.Reason == "calendar_not_yet_known" {
		return chartTradingPhase{issue: "forecast_calendar_unavailable"}
	}
	if !phase.Allowed || !at.Before(latest.validUntil) {
		return chartTradingPhase{issue: "forecast_outside_confirmed_phase"}
	}
	if ticker != "" && !latest.calendar.HasInstrumentRecord(ticker, at) {
		return chartTradingPhase{issue: forecastInstrumentPhaseUnconfirmed}
	}
	if latest.validUntil.Before(phase.PhaseUntil) {
		phase.PhaseUntil = latest.validUntil
	}
	return chartTradingPhase{from: phase.PhaseFrom, until: phase.PhaseUntil}
}

func forecastCalendarMessage(issue string) string {
	switch issue {
	case "forecast_calendar_unavailable":
		return "На выбранное время нет подтверждённого расписания торгов TQBR."
	case forecastInstrumentPhaseUnconfirmed:
		return "Фаза торгов TQBR подтверждена. Для этой акции на выбранное время ещё нет подтверждения активных торгов."
	case "forecast_range_no_remaining_time":
		return "До конца подтверждённой фазы торгов нет полного горизонта прогноза."
	default:
		return "Выбранное время вне подтверждённой непрерывной фазы торгов TQBR."
	}
}

// When the default view has no range at its observation time, try the most
// recent completed phase with enough data for a historical comparison.

func (d *dashboard) closedPhaseComparison(ctx context.Context, day time.Time, ticker string, history aiChartData, at time.Time, view aiChartRange) (aiChartRange, time.Time) {
	bars := history.bars
	if d.aiChartResearch == nil || ticker == "" || len(bars) < 2 {
		return view, time.Time{}
	}
	switch view.Source.Issue {
	case "forecast_outside_confirmed_phase", "forecast_calendar_unavailable", forecastInstrumentPhaseUnconfirmed,
		"forecast_range_window_unavailable", "forecast_range_no_remaining_time":
	default:
		return view, time.Time{}
	}
	attempted := make(map[int64]bool)
	for i := len(bars) - 1; i >= 0 && ctx.Err() == nil; i-- {
		close := aiChartClosedAt(bars[i])
		if close.After(at) {
			continue
		}
		phase := d.forecastPhase(ticker, close.Add(-time.Nanosecond))
		anchor := phase.until.Add(-30 * time.Minute)
		if phase.issue != "" || phase.until.IsZero() || phase.until.After(at) || anchor.Before(phase.from) || bars[i].Bar.Time.Before(phase.from) {
			continue
		}
		phaseStart := phase.from.UnixNano()
		if attempted[phaseStart] {
			continue
		}
		attempted[phaseStart] = true
		if close.Before(anchor) {
			anchor = close
		}
		comparison := d.aiChartForecast(ctx, day, ticker, anchor, anchor, history.closes, true)
		if comparison.Alternative == nil || comparison.Alternative.Method != aistrat.PriceRangeMethod {
			continue
		}
		comparison.Source.Detail = "Сравнение прогноза с ценами закрывшегося торгового окна. " + comparison.Source.Detail
		if view.Source.Issue != "forecast_outside_confirmed_phase" {
			comparison.Source.Detail = fmt.Sprintf("Расчёт на %s МСК недоступен. %s %s",
				at.In(risk.MSK).Format("15:04"), view.Source.Detail, comparison.Source.Detail)
		}
		return comparison, comparison.Source.At
	}
	return view, time.Time{}
}

func (phase chartTradingPhase) rangeBars(bars []aistrat.BarRecord) []aistrat.BarRecord {
	if phase.until.IsZero() {
		return bars
	}
	var eligible []aistrat.BarRecord
	for _, bar := range bars {
		if !bar.Bar.Time.Before(phase.from) && !aiChartClosedAt(bar).After(phase.until) {
			eligible = append(eligible, bar)
		}
	}
	return eligible
}

func (phase chartTradingPhase) limitRange(view aistrat.ForecastView) aistrat.ForecastView {
	if phase.until.IsZero() || view.Alternative == nil {
		return view
	}
	points := view.Alternative.Points
	n := 0
	for _, point := range points {
		at, err := time.Parse(time.RFC3339, point.Time)
		if err != nil || at.After(phase.until) {
			break
		}
		n++
	}
	if n < 2 {
		view.Alternative = nil
		view.Source.Issue = "forecast_range_no_remaining_time"
		view.Source.Detail = forecastCalendarMessage(view.Source.Issue)
	} else if n < len(points) {
		view.Alternative.Points = points[:n]
		view.Source.Detail += fmt.Sprintf(" Горизонты до %s МСК, конца подтверждённого окна.", phase.until.In(risk.MSK).Format("15:04"))
	}
	if view.Plan != nil {
		view.Plan.Issue, view.Plan.Reason = view.Source.Issue, view.Source.Detail
	}
	return view
}

func (d *dashboard) ai2ForecastForChart(ticker string, at time.Time, closes chartCloseSeries, now time.Time) (*ai2ChartRecord, []AI2Point, string, string) {
	var phase chartTradingPhase
	if d.ai2 != nil && !at.IsZero() {
		phase = d.forecastPhase(ticker, at)
	}
	view, points, issue, forecastIssue := d.ai2.chartForecastInPhase(ticker, at, phase, closes)
	view.setOutcomes(closes, now)
	return view, points, issue, forecastIssue
}

// A settled chart comparison preserves the archived publication and checks its
// validity at publication time. The current AI2 recommendation uses at separately.
func (d *dashboard) ai2ClosedComparison(ctx context.Context, ticker string, at time.Time, history aiChartData, now time.Time) *ai2ChartRecord {
	if d.ai2 == nil || at.IsZero() || at.After(now) {
		return nil
	}
	switch d.forecastPhase(ticker, at).issue {
	case "forecast_outside_confirmed_phase", "forecast_calendar_unavailable", forecastInstrumentPhaseUnconfirmed:
	default:
		return nil
	}
	day := at.In(risk.MSK).Format(time.DateOnly)
	var disputed *ai2ChartRecord
	for cursor := at; ctx.Err() == nil; {
		phase := d.closedAI2Phase(ctx, ticker, cursor, history)
		if phase.until.IsZero() || !phase.from.Before(cursor) || !sameChartDay(phase.from, at) {
			break
		}
		comparison, rejected := d.archivedAI2PhaseComparison(ctx, ticker, day, phase, history.closes)
		if comparison != nil {
			comparison.setOutcomes(history.closes, now)
			return comparison
		}
		if disputed == nil {
			disputed = rejected
		}
		cursor = phase.from
	}
	disputed.setOutcomes(history.closes, now)
	return disputed
}

func (d *dashboard) archivedAI2PhaseComparison(ctx context.Context, ticker, day string, phase chartTradingPhase, closes chartCloseSeries) (*ai2ChartRecord, *ai2ChartRecord) {
	const step = 15 * time.Minute
	var disputed *ai2ChartRecord
	for slot := phase.until.Truncate(step); slot.After(phase.from) && sameChartDay(slot, phase.from) && ctx.Err() == nil; slot = slot.Add(-step) {
		var latest *ai2ChartRecord
		for _, provider := range []*AI2{d.ai2, d.ai2.chartResearch} {
			rec := provider.archivedChartSlot(ticker, day, slot)
			if rec == nil || rec.publishedAt.Before(phase.from) || !rec.publishedAt.Before(phase.until) ||
				chartRecommendationIssue(rec, rec.publishedAt) != "" {
				continue
			}
			known := d.forecastPhase(ticker, rec.publishedAt)
			if known.issue != "" || known.until.IsZero() {
				continue
			}
			if phase.from.After(known.from) {
				known.from = phase.from
			}
			if phase.until.Before(known.until) {
				known.until = phase.until
			}
			points, _ := known.ai2PointsAt(rec, rec.publishedAt)
			if len(points) == 0 {
				continue
			}
			rec.Forecast = points
			comparison := &ai2ChartRecord{AI2Rec: rec, phase: known, Archived: true}
			if rec.chartSourceIssue(closes) != "" {
				// Keep the newest disputed publication as an explanation if no earlier one is usable.
				if disputed == nil || rec.AsOf.Equal(disputed.AsOf) && rec.publishedAt.After(disputed.publishedAt) {
					disputed = comparison
				}
				continue
			}
			if latest == nil || rec.publishedAt.After(latest.publishedAt) {
				latest = comparison
			}
		}
		if latest != nil {
			return latest, disputed
		}
	}
	return nil, disputed
}

func (d *dashboard) closedAI2Phase(ctx context.Context, ticker string, at time.Time, history aiChartData) chartTradingPhase {
	if phase := d.forecastPhase(ticker, at.Add(-time.Nanosecond)); phase.issue == "" && phase.until.Equal(at) {
		return phase
	}
	for i := len(history.bars) - 1; i >= 0 && ctx.Err() == nil; i-- {
		close := confirmedChartClose(history.bars[i], ticker)
		if close.IsZero() || !sameChartDay(close, at) || close.After(at) {
			continue
		}
		phase := d.forecastPhase(ticker, close.Add(-time.Nanosecond))
		if phase.issue == "" && !phase.until.IsZero() && !phase.until.After(at) && !history.bars[i].Bar.Time.Before(phase.from) {
			return phase
		}
	}
	return chartTradingPhase{}
}

// Screen each publication before comparing the candidates for a chart.
// The source M15 and targets must fit the phase. A target must follow publication.
func (phase chartTradingPhase) ai2PointsAt(r *AI2Rec, at time.Time) ([]AI2Point, string) {
	if r != nil && phase.issue != "" {
		return nil, phase.issue
	}
	points, issue := r.forecastAt(at)
	if len(points) == 0 {
		return points, issue
	}
	if !phase.from.IsZero() && r.SourceBar.Before(phase.from) {
		return nil, "forecast_outside_confirmed_phase"
	}
	for len(points) > 0 && !points[0].Time.After(r.publishedAt) {
		points = points[1:]
	}
	if len(points) == 0 {
		return nil, "forecast_targets_passed_before_publication"
	}
	if phase.until.IsZero() {
		return points, ""
	}
	n := 0
	for n < len(points) && !points[n].Time.After(phase.until) {
		n++
	}
	if n == 0 {
		return nil, "forecast_range_no_remaining_time"
	}
	return points[:n], ""
}

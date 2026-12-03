package main

import (
	"context"
	"math"
	"path/filepath"
	"slices"
	"sort"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/risk"
	"tradertip/internal/sessioncalendar"
)

const trajectoryStep = 5 * time.Minute

// Same-stock replays favored shrinking the historical move toward the last
// close. Keep the weights fixed for all instruments and forecast dates.
const chartHistoricalMoveShare = 0.25

type chartTrajectoryInfo struct {
	At              time.Time   `json:"at"`
	SelectedAt      time.Time   `json:"selectedAt"`
	PriorSessions   int         `json:"priorSessions"`
	AI2Method       string      `json:"ai2Method,omitempty"`
	HistoricalPhase bool        `json:"historicalPhase,omitempty"`
	PlannedEvening  bool        `json:"plannedEvening,omitempty"`
	BreakBefore     []time.Time `json:"breakBefore,omitempty"`
}

type chartTrajectoryDay struct {
	closed       map[int]float64
	interpolated map[int]float64
}

func (day chartTrajectoryDay) historicalPrice(minute int) float64 {
	if price, observed := day.closed[minute]; observed {
		return price
	}
	if remainder := minute % 5; minute > 0 && remainder != 0 {
		left := day.historicalPrice(minute - remainder)
		right := day.historicalPrice(minute - remainder + 5)
		if left > 0 && right > 0 {
			return left + (right-left)*float64(remainder)/5
		}
	}
	return day.interpolated[minute]
}

// Interpolate short gaps inside past sessions for analogue matching. Keep
// these estimates separate from observed closes used as anchors and outcomes.
func interpolateChartHistory(days []chartTrajectoryDay) []chartTrajectoryDay {
	const maxGap = 3
	result := slices.Clone(days)
	for i := range result {
		day := &result[i]
		day.interpolated = make(map[int]float64)
		for minute, left := range day.closed {
			if left <= 0 {
				continue
			}
			for steps := 1; steps <= maxGap+1; steps++ {
				right, observed := day.closed[minute+steps*5]
				if !observed {
					continue
				}
				if right > 0 {
					for offset := 1; offset < steps; offset++ {
						day.interpolated[minute+offset*5] = left + (right-left)*float64(offset)/float64(steps)
					}
				}
				break
			}
		}
	}
	return result
}

type chartTrajectoryHistory struct {
	day    time.Time
	loaded time.Time
	days   []chartTrajectoryDay
}

func chartMinute(at time.Time) int {
	local := at.In(risk.MSK)
	return local.Hour()*60 + local.Minute()
}

// Load only earlier days of this instrument. Retain one date per ticker so
// moving the intraday slider does not reload the recorder's files.
func (d *dashboard) chartTrajectoryDays(ctx context.Context, ticker string, day, now time.Time) []chartTrajectoryDay {
	d.chartTrajectoryMu.Lock()
	cached := d.chartTrajectoryHistory[ticker]
	d.chartTrajectoryMu.Unlock()
	if cached.day.Equal(day) && now.Sub(cached.loaded) < 5*time.Minute {
		return cached.days
	}
	if d.ai == nil || !slices.ContainsFunc(d.tradingStocks(), func(stock Stock) bool { return stock.Ticker == ticker }) {
		return nil
	}
	var days []chartTrajectoryDay
	for age := 1; age <= 52 && len(days) < 32 && ctx.Err() == nil; age++ {
		previous := day.AddDate(0, 0, -age)
		prior := make(map[int]float64)
		for _, bar := range d.ai.DayBars(previous, ticker) {
			close := aiChartClosedAt(bar)
			price := bar.Bar.Close
			if !sameChartDay(close, previous) || !close.Equal(close.Truncate(trajectoryStep)) || !fillNumber(price) || price <= 0 {
				continue
			}
			minute := chartMinute(close)
			if old, exists := prior[minute]; exists && !sameChartClose(old, price) {
				prior[minute] = 0
			} else if !exists {
				prior[minute] = price
			}
		}
		if len(prior) >= 12 {
			days = append(days, chartTrajectoryDay{closed: prior})
		}
	}
	if ctx.Err() != nil {
		return nil
	}
	d.chartTrajectoryMu.Lock()
	if d.chartTrajectoryHistory == nil {
		d.chartTrajectoryHistory = make(map[string]chartTrajectoryHistory)
	}
	d.chartTrajectoryHistory[ticker] = chartTrajectoryHistory{day: day, loaded: now, days: days}
	d.chartTrajectoryMu.Unlock()
	return days
}

func (d *dashboard) chartTrajectoryPhases(ticker string, at, now time.Time) (phases []sessioncalendar.Phase, retrospective, plannedEvening bool) {
	if d.eng == nil || d.eng.sessionSchedule == nil {
		return nil, false, false
	}
	schedule := d.eng.sessionSchedule
	schedule.mu.RLock()
	var publications []chartSchedulePublication
	if schedule.issue == "" && schedule.Calendar != nil && !schedule.ReceivedAt.After(now) {
		publications = append(publications, chartSchedulePublication{schedule.Calendar, schedule.ObservedAt, schedule.ValidUntil})
	}
	schedule.mu.RUnlock()
	if schedule.path != "" {
		root := filepath.Join(filepath.Dir(schedule.path), "evidence")
		publications = append(publications, d.aiChartSchedule.publicationsFor(root, at)...)
	}
	// Each publication describes one phase of the day. The latest declaration
	// for that phase supplies its boundaries, including instrument restrictions.
	sort.SliceStable(publications, func(i, j int) bool { return publications[i].observed.After(publications[j].observed) })
	var handled []sessioncalendar.Phase
	for _, pub := range publications {
		if pub.observed.After(now) || !sameChartDay(pub.observed, at) {
			continue
		}
		boards := pub.calendar.DeclaredContinuousFor("", at, pub.observed)
		for _, board := range boards {
			if slices.ContainsFunc(handled, func(p sessioncalendar.Phase) bool {
				return p.From.Before(board.Until) && board.From.Before(p.Until)
			}) {
				continue
			}
			handled = append(handled, board)
			for _, phase := range pub.calendar.DeclaredContinuousFor(ticker, at, pub.observed) {
				if phase.From.Before(board.From) || phase.Until.After(board.Until) {
					continue
				}
				phases = append(phases, phase)
				retrospective = retrospective || (!sameChartDay(at, now) && pub.observed.After(at))
			}
		}
	}
	sort.Slice(phases, func(i, j int) bool { return phases[i].From.Before(phases[j].From) })
	if len(phases) > 0 && sameChartDay(at, now) {
		last := phases[len(phases)-1]
		// During the standard weekday main session, the evening schedule is
		// known for chart planning before an instrument is confirmed for it.
		if chartMinute(last.From) == 9*60+10 && chartMinute(last.Until) == 18*60+55 &&
			at.Weekday() != time.Saturday && at.Weekday() != time.Sunday && now.Before(last.Until) {
			day := behaviorMidnight(at)
			phases = append(phases, sessioncalendar.Phase{From: day.Add(19*time.Hour + time.Minute),
				Until: day.Add(23*time.Hour + 50*time.Minute), Mode: sessioncalendar.Continuous})
			plannedEvening = true
		}
	}
	return phases, retrospective, plannedEvening
}

// Backfill an unpublished morning segment only when confirmed candle
// intervals lead continuously into the standard main session.
func extendChartMorning(phase sessioncalendar.Phase, ticker string, history aiChartData) sessioncalendar.Phase {
	if chartMinute(phase.From) != 9*60+10 {
		return phase
	}
	for i := len(history.bars) - 1; i >= 0; i-- {
		bar := history.bars[i]
		close := confirmedChartClose(bar, ticker)
		if close.IsZero() || !sameChartDay(close, phase.From) || !bar.Bar.Time.Before(phase.From) {
			continue
		}
		if close.Before(phase.From) {
			break
		}
		phase.From = bar.Bar.Time
	}
	return phase
}

// chartTrajectoryTimes keeps the selected minute as the first point. Later
// points fall on candle closes of the remaining scheduled intervals.
func chartTrajectoryTimes(selected time.Time, phases []sessioncalendar.Phase) []time.Time {
	times := []time.Time{selected}
	for _, phase := range phases {
		first := selected.Truncate(trajectoryStep).Add(trajectoryStep)
		phaseClose := phase.From.Truncate(trajectoryStep).Add(trajectoryStep)
		if first.Before(phaseClose) {
			first = phaseClose
		}
		for next := first; !next.After(phase.Until); next = next.Add(trajectoryStep) {
			if next.After(times[len(times)-1]) {
				times = append(times, next)
			}
		}
		if phase.Until.After(times[len(times)-1]) {
			times = append(times, phase.Until)
		}
	}
	return times
}

func chartTrajectoryBreaks(times []time.Time, phases []sessioncalendar.Phase) []time.Time {
	var breaks []time.Time
	for i, stamp := range times[1:] {
		for j, phase := range phases {
			after := phase.From
			if j > 0 && phases[j-1].Until.Equal(after) {
				continue
			}
			if times[i].Before(after) && stamp.After(after) && !stamp.After(phase.Until) {
				breaks = append(breaks, stamp)
				break
			}
		}
	}
	return breaks
}

func analogueTrajectory(days []chartTrajectoryDay, prefix []float64, anchor, until time.Time, stride int) ([]aistrat.ForecastPoint, int) {
	return projectedChartTrajectory(days, prefix, anchor, chartTrajectoryTimes(anchor, []sessioncalendar.Phase{{From: anchor, Until: until}}), stride)
}

func projectedChartTrajectory(days []chartTrajectoryDay, prefix []float64, anchor time.Time, times []time.Time, stride int) ([]aistrat.ForecastPoint, int) {
	if len(prefix) == 0 || len(times) < 2 || len(times) > 289 {
		return nil, 0
	}
	seed := prefix[len(prefix)-1]
	if seed <= 0 || !fillNumber(seed) {
		return nil, 0
	}
	minutes := make([]int, len(times)-1)
	for i, t := range times[1:] {
		minutes[i] = chartMinute(t)
	}
	start := chartMinute(anchor)
	trend, seasonal, count := historicalMoves(days, prefix, start, minutes, stride)
	if !fillMinuteMoves(seasonal, minutes, start) || !fillMinuteMoves(trend, minutes, start) {
		return nil, 0
	}
	weight := historicalMoveWeight(days, len(prefix), start, minutes, stride)
	points := make([]aistrat.ForecastPoint, len(times))
	points[0] = aistrat.ForecastPoint{Time: times[0].Format(time.RFC3339), Price: seed}
	for i, move := range trend {
		expected := seasonal[i] + weight*(move-seasonal[i])
		points[i+1] = aistrat.ForecastPoint{Time: times[i+1].Format(time.RFC3339), Price: seed * math.Exp(expected)}
	}
	return points, count
}

type chartAnalogue struct {
	day    chartTrajectoryDay
	anchor float64
	weight float64
}

func historicalMoves(days []chartTrajectoryDay, prefix []float64, startMinute int, minutes []int, stride int) (trend, seasonal []float64, count int) {
	seed := prefix[len(prefix)-1]
	var history, matched []chartAnalogue
	for _, day := range days {
		pastAnchor := day.historicalPrice(startMinute)
		if pastAnchor <= 0 {
			continue
		}
		sample := chartAnalogue{day: day, anchor: pastAnchor}
		history = append(history, sample)
		var distance float64
		comparisons := 0
		for offset := stride; offset < len(prefix); offset += stride {
			current := prefix[len(prefix)-1-offset]
			previous := day.historicalPrice(startMinute - offset*5)
			if current <= 0 || previous <= 0 {
				continue
			}
			change := math.Log(previous/pastAnchor) - math.Log(current/seed)
			distance += change * change
			comparisons++
		}
		if comparisons >= 3 {
			sample.weight = 1 / (1 + 1e5*distance/float64(comparisons))
			matched = append(matched, sample)
		}
	}
	complete := func(sample chartAnalogue) bool {
		for _, minute := range minutes {
			if sample.day.historicalPrice(minute) <= 0 {
				return false
			}
		}
		return true
	}
	var completeHistory, completeMatches []chartAnalogue
	for _, sample := range history {
		if complete(sample) {
			completeHistory = append(completeHistory, sample)
		}
	}
	for _, sample := range matched {
		if complete(sample) {
			completeMatches = append(completeMatches, sample)
		}
	}
	if len(completeHistory) >= 3 {
		history = completeHistory
		matched = completeMatches
	}
	sort.SliceStable(matched, func(i, j int) bool { return matched[i].weight > matched[j].weight })
	matched = matched[:min(len(matched), 12)]
	trend, seasonal = make([]float64, len(minutes)), make([]float64, len(minutes))
	for i, minute := range minutes {
		seasonal[i] = averageChartMove(history, minute, false)
		trend[i] = averageChartMove(matched, minute, true)
		if !fillNumber(trend[i]) {
			trend[i] = seasonal[i]
		}
	}
	return trend, seasonal, len(history)
}

func averageChartMove(samples []chartAnalogue, minute int, weighted bool) float64 {
	var sum, weightSum float64
	n := 0
	for _, sample := range samples {
		price := sample.day.historicalPrice(minute)
		if price <= 0 {
			continue
		}
		weight := 1.0
		if weighted {
			weight = sample.weight
		}
		sum += weight * math.Log(price/sample.anchor)
		weightSum += weight
		n++
	}
	if n < 3 {
		return math.NaN()
	}
	return sum / weightSum
}

// Fill a sparse knot from adjacent historically supported estimates. The
// endpoint still needs archived prices from that closing time.
func fillMinuteMoves(moves []float64, minutes []int, start int) bool {
	if len(moves) == 0 || !fillNumber(moves[len(moves)-1]) {
		return false
	}
	prevMinute, prevMove := start, 0.0
	missing := 0
	for i, move := range moves {
		if !fillNumber(move) {
			continue
		}
		for j := missing; j < i; j++ {
			fraction := float64(minutes[j]-prevMinute) / float64(minutes[i]-prevMinute)
			moves[j] = prevMove + fraction*(move-prevMove)
		}
		prevMinute, prevMove, missing = minutes[i], move, i+1
	}
	return true
}

// Rolling samples test the analogue as an adjustment to the seasonal curve.
// Each validation date is scored using only earlier dates.
func historicalMoveWeight(days []chartTrajectoryDay, prefixLength, startMinute int, minutes []int, stride int) float64 {
	var cross, squared float64
	validated := 0
	for i, day := range days {
		if len(days)-i-1 < 3 || validated == 10 {
			break
		}
		prefix := make([]float64, prefixLength)
		for j := range prefix {
			prefix[j] = day.closed[startMinute-(prefixLength-1-j)*5]
		}
		anchor := prefix[len(prefix)-1]
		if anchor <= 0 {
			continue
		}
		trend, seasonal, count := historicalMoves(days[i+1:], prefix, startMinute, minutes, stride)
		if count < 3 {
			continue
		}
		for j, minute := range minutes {
			actual := day.closed[minute]
			delta := trend[j] - seasonal[j]
			if actual > 0 && fillNumber(delta) {
				cross += delta * (math.Log(actual/anchor) - seasonal[j])
				squared += delta * delta
			}
		}
		validated++
	}
	if validated < 3 || squared == 0 {
		return 0
	}
	return math.Max(0, math.Min(1, cross/squared))
}

// Match each native AI2 price exactly, using the analogue's intervening
// changes between those prices and its remaining move after the last target.
func steerTrajectory(points []aistrat.ForecastPoint, targets []AI2Point, anchor time.Time) bool {
	indices := make(map[int64]int, len(points))
	for i, point := range points {
		at, err := time.Parse(time.RFC3339, point.Time)
		if err == nil {
			indices[at.UnixNano()] = i
		}
	}
	past, correction := 0, 0.0
	for _, target := range targets {
		index := indices[target.Time.UnixNano()]
		if index <= past || !target.Time.After(anchor) || target.Price <= 0 || !fillNumber(target.Price) {
			continue
		}
		next := math.Log(target.Price / points[index].Price)
		for i := past + 1; i <= index; i++ {
			points[i].Price *= math.Exp(correction + (next-correction)*float64(i-past)/float64(index-past))
		}
		points[index].Price = target.Price
		past, correction = index, next
	}
	if past == 0 {
		return false
	}
	for i := past + 1; i < len(points); i++ {
		points[i].Price *= math.Exp(correction)
	}
	return true
}

func latestTrajectoryClose(closes chartCloseSeries, at time.Time) (time.Time, float64) {
	day := behaviorMidnight(at)
	for clock := at.Truncate(time.Minute); !clock.Before(day) && at.Sub(clock) <= 30*time.Minute; clock = clock.Add(-time.Minute) {
		if price := closes[clock.UnixNano()]; price > 0 && fillNumber(price) {
			return clock, price
		}
	}
	return time.Time{}, 0
}

func calibrateChartPath(points []aistrat.ForecastPoint, price float64) {
	seed := points[0].Price
	for i := range points {
		points[i].Price = price * math.Pow(points[i].Price/seed, chartHistoricalMoveShare)
	}
}

// Use M15 knots for the historical AI2 scenario, while keeping the selected
// point and each phase end on the plotted timeline.
func smoothChartM15(points []aistrat.ForecastPoint, times, breaks []time.Time) {
	start := 0
	for i := 1; i < len(times); i++ {
		nextPhase := i+1 < len(times) && slices.Contains(breaks, times[i+1])
		if slices.Contains(breaks, times[i]) {
			start = i
			continue
		}
		if chartMinute(times[i])%15 != 0 && !nextPhase && i+1 < len(times) {
			continue
		}
		for k := start + 1; k < i; k++ {
			fraction := float64(times[k].Sub(times[start])) / float64(times[i].Sub(times[start]))
			points[k].Price = points[start].Price * math.Exp(fraction*math.Log(points[i].Price/points[start].Price))
		}
		start = i
	}
}

func (d *dashboard) addChartTrajectories(ctx context.Context, f *aiTickerForecast, ticker string, at, now time.Time, history aiChartData) {
	if d.ai == nil || d.aiChartResearch == nil || at.IsZero() || at.After(now) {
		return
	}
	phases, retrospective, planned := d.chartTrajectoryPhases(ticker, at, now)
	if len(phases) == 0 {
		return
	}
	original := phases[0]
	phases[0] = extendChartMorning(original, ticker, history)
	retrospective = retrospective || !phases[0].From.Equal(original.From)
	end := phases[len(phases)-1].Until
	f.MarketWindowEnd = &end
	times := chartTrajectoryTimes(at, phases)
	if len(times) < 2 {
		return
	}
	day := behaviorMidnight(at)
	observed, price := latestTrajectoryClose(history.closes, at)
	if price <= 0 {
		return
	}
	anchor := observed.Truncate(trajectoryStep)
	prefix := make([]float64, 13)
	prefix[len(prefix)-1] = history.closes[anchor.UnixNano()]
	if prefix[len(prefix)-1] <= 0 {
		prefix[len(prefix)-1] = price
	}
	for i := 1; i < len(prefix); i++ {
		earlier := anchor.Add(-time.Duration(i) * trajectoryStep)
		if earlier.Before(day) {
			break
		}
		if close := history.closes[earlier.UnixNano()]; close > 0 && fillNumber(close) {
			prefix[len(prefix)-1-i] = close
		}
	}
	days := interpolateChartHistory(d.chartTrajectoryDays(ctx, ticker, day, now))
	first, count := projectedChartTrajectory(days, prefix, anchor, times, 1)
	second, _ := projectedChartTrajectory(days, prefix, anchor, times, 3)
	if len(first) < 2 {
		return
	}
	breaks := chartTrajectoryBreaks(times, phases)
	calibrateChartPath(first, price)
	f.MarketResearchPath = first
	f.TrajectoryInfo = &chartTrajectoryInfo{At: observed, SelectedAt: at, PriorSessions: count,
		HistoricalPhase: retrospective, PlannedEvening: planned, BreakBefore: breaks}
	if d.ai2 == nil || len(second) < 2 {
		return
	}
	method := "historical_m15"
	calibrateChartPath(second, price)
	smoothChartM15(second, times, breaks)
	for _, p := range phases {
		if !at.Before(p.From) && at.Before(p.Until) {
			phase := chartTradingPhase{from: p.From, until: p.Until}
			if steerTrajectory(second, d.ai2.marketResearchPath(ticker, at, phase, history.closes), at) {
				method = "ai2_with_analogues"
			}
			break
		}
	}
	f.TrajectoryInfo.AI2Method = method
	f.MarketAI2Path = make([]AI2Point, 0, len(second))
	for _, point := range second {
		when, _ := time.Parse(time.RFC3339, point.Time)
		f.MarketAI2Path = append(f.MarketAI2Path, AI2Point{Time: when, Price: point.Price})
	}
}

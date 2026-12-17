package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"sync"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/risk"
	"tradertip/internal/sessioncalendar"
)

// Display-only research. No orders, trade labels, future closes or forecasts
// from the recommendation models are inputs to this distribution.
type historyForecast struct {
	Reason         string         `json:"reason,omitempty"`
	At             time.Time      `json:"at"`
	Price          float64        `json:"price"`
	Frames         []int          `json:"frames,omitempty"`
	Sessions       int            `json:"sessions"`
	From           string         `json:"from,omitempty"`
	Through        string         `json:"through,omitempty"`
	Retrospective  bool           `json:"retrospective,omitempty"`
	DayEnd         time.Time      `json:"dayEnd"`
	PlannedEvening bool           `json:"plannedEvening,omitempty"`
	Points         []historyPoint `json:"points,omitempty"`
}
type historyPoint struct {
	Minutes   int     `json:"minutes"`
	Low       float64 `json:"low"`
	Median    float64 `json:"median"`
	High      float64 `json:"high"`
	Up        int     `json:"up"`
	Neighbors int     `json:"neighbors"`
	Eligible  int     `json:"eligible"`
	Checks    int     `json:"checks"`
	ErrorPct  float64 `json:"errorPct"`
	FlatPct   float64 `json:"flatPct"`
	Covered   int     `json:"covered"`
}

const historyMinDays = 24
const historyHorizon = 24 * 60 / 5 // M5 slots within one Moscow day
type historyDay struct {
	date  string
	close [289]float64 // exact five-minute boundaries in Moscow, never interpolated
}
type historyEntry struct {
	root, ticker, date string
	loaded             time.Time
	days               []historyDay
}
type forecastDayCache struct {
	mu      sync.Mutex
	entries []historyEntry
	loading chan struct{}
}

// Keep just the M5 closes in RAM. Bound concurrent disk scans even when
// several tabs drag the time selector or request different instruments.
func (c *forecastDayCache) earlier(ctx context.Context, root, ticker string, at time.Time) []historyDay {
	date := at.In(risk.MSK).Format(time.DateOnly)
	for {
		c.mu.Lock()
		for _, e := range c.entries {
			if e.ticker == ticker && e.root == root && e.date == date && time.Since(e.loaded) < 10*time.Minute {
				c.mu.Unlock()
				return e.days
			}
		}
		if wait := c.loading; wait != nil {
			c.mu.Unlock()
			select {
			case <-ctx.Done():
				return nil
			case <-wait:
				continue
			}
		}
		c.loading = make(chan struct{})
		c.mu.Unlock()
		break
	}
	days := make([]historyDay, 0, 310)
	for ago := 365; ago > 0 && ctx.Err() == nil; ago-- {
		prior := behaviorMidnight(at).AddDate(0, 0, -ago)
		if day, ok := readHistoryDay(root, ticker, prior); ok {
			days = append(days, day)
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	close(c.loading)
	c.loading = nil
	if ctx.Err() != nil {
		return nil
	}
	if len(days) > 0 {
		if len(c.entries) >= 12 {
			c.entries = c.entries[1:]
		}
		c.entries = append(c.entries, historyEntry{root, ticker, date, time.Now(), days})
	}
	return days
}

// A legacy row contains unverified volume and offline features. Discard both.
// A tagged row must explicitly describe M1. Conflicting closes void the slot.
func readHistoryDay(root, ticker string, day time.Time) (historyDay, bool) {
	var out historyDay
	if root == "" || ticker == "" || filepath.Base(ticker) != ticker || ticker[0] == '.' {
		return out, false
	}
	path := root
	for _, part := range []string{day.Format("2006"), day.Format("01"), day.Format("02"), ticker + ".txt"} {
		path = filepath.Join(path, part)
		st, err := os.Lstat(path)
		if err != nil || st.Mode()&os.ModeSymlink != 0 {
			return out, false
		}
		if part == ticker+".txt" && (!st.Mode().IsRegular() || st.Size() > 8<<20) {
			return out, false
		}
	}
	file, err := os.Open(path)
	if err != nil {
		return out, false
	}
	defer file.Close()
	out.date = day.Format(time.DateOnly)
	scan := bufio.NewScanner(file)
	valid := 0
	for scan.Scan() {
		line := scan.Bytes()
		if len(line) == 0 {
			continue
		}
		clock, rest, ok := bytes.Cut(line, []byte{'\t'})
		if !ok {
			return out, false
		}
		stamp, err := time.Parse(time.RFC3339, string(clock))
		if err != nil || !sameChartDay(stamp, day) || stamp.Second() != 0 || stamp.Nanosecond() != 0 {
			return out, false
		}
		minute := chartMinute(stamp) + 1
		if minute%5 != 0 {
			continue
		}
		fields := bytes.SplitN(rest, []byte{'\t'}, 6)
		if len(fields) < 6 {
			return out, false
		}
		if bytes.HasPrefix(fields[5], []byte("@")) {
			raw, meta, _ := bytes.Cut(fields[5], []byte{':'})
			meta, _, _ = bytes.Cut(meta, []byte{'\t'})
			var tag struct {
				Schema          string
				IntervalMinutes int
			}
			if json.Unmarshal(meta, &tag) != nil || tag.IntervalMinutes != 1 ||
				!(string(raw) == "@raw" && tag.Schema == aistrat.RawOHLCVSchema || string(raw) == "@obs" && tag.Schema == aistrat.DenseFeatureSchema) {
				return out, false
			}
		}
		var p [4]float64
		for j := range p {
			p[j], err = strconv.ParseFloat(string(fields[j]), 64)
			if err != nil || !historyPrice(p[j]) {
				return out, false
			}
		}
		if p[1] < math.Max(p[0], p[3]) || p[2] > math.Min(p[0], p[3]) {
			return out, false
		}
		i := minute / 5
		if out.close[i] == 0 {
			out.close[i] = p[3]
			valid++
		} else if !sameChartClose(out.close[i], p[3]) {
			out.close[i] = -1
		}
	}
	return out, scan.Err() == nil && valid >= 4
}

func historyPrice(p float64) bool { return p >= 1e-10 && p <= 1e12 }

type historyExample struct {
	feature [5]float64
	moves   []float64 // NaN denotes a missing target, not a flat close
}

// Same clock for each earlier session. Divide returns by sqrt(time) so an
// hour of price changes cannot dominate the change over five minutes.
func historyFeatures(d *historyDay, end, n int) (x historyExample, ok bool) {
	if n < 3 || end < n || end >= len(d.close) {
		return x, false
	}
	for j := end - n; j <= end; j++ {
		if !historyPrice(d.close[j]) {
			return x, false
		}
		if j > end-n {
			r := math.Log(d.close[j] / d.close[j-1])
			x.feature[4] += r * r
		}
	}
	x.feature[4] = math.Sqrt(x.feature[4] / float64(n))
	for k, h := range []int{1, 3, 6, 12} {
		if h <= n {
			x.feature[k] = math.Log(d.close[end]/d.close[end-h]) / math.Sqrt(float64(h))
		}
	}
	return x, true
}
func historyNeighbors(examples []historyExample, query historyExample) []int {
	distance := make([]float64, len(examples))
	order := make([]int, len(examples))
	for i, s := range examples {
		order[i] = i
		for k, v := range s.feature {
			delta := v - query.feature[k]
			distance[i] += delta * delta
		}
	}
	sort.Slice(order, func(i, j int) bool {
		a, b := order[i], order[j]
		if distance[a] == distance[b] {
			return a > b
		}
		return distance[a] < distance[b]
	})
	return order
}
func historyDistribution(samples []historyExample, order []int, step int) (point historyPoint) {
	var buf [32]float64
	moves := buf[:0]
	for _, i := range order {
		s := samples[i]
		if step >= len(s.moves) || math.IsNaN(s.moves[step]) {
			continue
		}
		point.Eligible++
		if len(moves) < cap(buf) {
			moves = append(moves, s.moves[step])
			if s.moves[step] > 0 {
				point.Up++
			}
		}
	}
	point.Neighbors = len(moves)
	if len(moves) < historyMinDays {
		return point
	}
	slices.Sort(moves)
	q := func(p float64) float64 {
		pos := float64(len(moves)-1) * p
		left := int(pos)
		return moves[left] + (moves[left+1]-moves[left])*(pos-float64(left))
	}
	point.Low, point.Median, point.High = q(.1), q(.5), q(.9)
	return point
}

// Widen a narrow empirical band using only the preceding forecast errors.
// The 80% target is marginal at each lead time, never a joint path guarantee.
func historyPadding(misses []float64) float64 {
	if len(misses) < 24 {
		return 0
	}
	last := slices.Clone(misses[max(0, len(misses)-40):])
	slices.Sort(last)
	return last[int(math.Ceil(.8*float64(len(last)+1)))-1]
}

func calculateHistory(ctx context.Context, days []historyDay, closes chartCloseSeries, at, from, until time.Time) historyForecast {
	return calculateHistoryDay(ctx, days, closes, at, from, until, nil)
}

// A target is a close inside a scheduled phase. Compute each lead against
// observed closes only. A halt or missing close never supplies a zero return.
func calculateHistoryDay(ctx context.Context, days []historyDay, closes chartCloseSeries, at, from, until time.Time, phases []sessioncalendar.Phase) historyForecast {
	anchor := at.In(risk.MSK).Truncate(trajectoryStep)
	if end := behaviorMidnight(anchor).Add(24 * time.Hour); until.After(end) {
		until = end
	}
	f := historyForecast{At: anchor, Price: closes[anchor.UnixNano()], DayEnd: until}
	if !historyPrice(f.Price) || anchor.Before(from) || !at.Before(until) {
		f.Price = 0
		f.Reason = "Нет подтверждённого закрытия M5 в этой фазе торгов."
		return f
	}
	limit := min(historyHorizon, int(until.Sub(anchor)/trajectoryStep))
	if limit < 1 {
		f.Reason = "До конца торговой фазы нет следующего закрытия M5."
		return f
	}
	slot := chartMinute(anchor) / 5
	var today historyDay
	for i := 0; i <= 12 && i <= slot; i++ {
		clock := anchor.Add(-time.Duration(i) * trajectoryStep)
		if clock.Before(from) {
			break
		}
		today.close[slot-i] = closes[clock.UnixNano()]
	}
	var query historyExample
	var ok bool
	n := 12
	for _, n = range []int{12, 6, 3} {
		if query, ok = historyFeatures(&today, slot, n); ok {
			break
		}
	}
	if !ok {
		f.Reason = "Нужны четыре последовательных закрытия M5 в одной фазе торгов."
		return f
	}
	for _, h := range []int{5, 15, 30, 60} {
		if h <= n*5 {
			f.Frames = append(f.Frames, h)
		}
	}
	targets := make([]int, 0, limit)
	for j := 1; j <= limit && slot+j < len(today.close); j++ {
		end := anchor.Add(time.Duration(j) * trajectoryStep)
		if phases == nil || slices.ContainsFunc(phases, func(p sessioncalendar.Phase) bool {
			return end.After(p.From) && !end.After(p.Until)
		}) {
			targets = append(targets, j)
		}
	}
	samples := make([]historyExample, 0, len(days))
	date := anchor.Format(time.DateOnly)
	for i := range days {
		day := &days[i]
		if day.date >= date {
			continue
		}
		x, ok := historyFeatures(day, slot, n)
		if !ok {
			continue
		}
		x.moves = make([]float64, len(targets))
		have := false
		for column, step := range targets {
			price := day.close[slot+step]
			if !historyPrice(price) {
				x.moves[column] = math.NaN()
				continue
			}
			x.moves[column] = price/day.close[slot] - 1
			have = true
		}
		if !have {
			continue
		}
		if len(samples) == 0 {
			f.From = day.date
		}
		f.Through = day.date
		samples = append(samples, x)
	}
	f.Sessions = len(samples)
	order := historyNeighbors(samples, query)
	columns := make([]int, 0, len(targets))
	for j, step := range targets {
		p := historyDistribution(samples, order, j)
		if p.Neighbors < historyMinDays {
			if phases == nil {
				break
			}
			continue
		}
		columns = append(columns, j)
		p.Minutes = step * 5
		p.Low, p.Median, p.High = f.Price*(1+p.Low), f.Price*(1+p.Median), f.Price*(1+p.High)
		f.Points = append(f.Points, p)
	}
	if len(f.Points) == 0 {
		f.Reason = "Для этого времени нужно хотя бы 24 прошлые сессии с сопоставимыми данными."
		return f
	}
	// Walk forward in chronological order. Each target is scored against
	// exactly the same observations as the unchanged-price baseline.
	var misses [historyHorizon][]float64
	for i := max(historyMinDays, len(samples)-110); i < len(samples); i++ {
		if ctx.Err() != nil {
			return historyForecast{Reason: "Запрос прерван."}
		}
		prior := samples[:i]
		ranking := historyNeighbors(prior, samples[i])
		for j, col := range columns {
			if math.IsNaN(samples[i].moves[col]) {
				continue
			}
			p := historyDistribution(prior, ranking, col)
			if p.Neighbors < historyMinDays {
				continue
			}
			s := &f.Points[j]
			actual := samples[i].moves[col]
			pad := historyPadding(misses[j])
			misses[j] = append(misses[j], max(0, p.Low-actual, actual-p.High))
			if i < len(samples)-60 {
				continue
			}
			s.Checks++
			s.ErrorPct += math.Abs(actual-p.Median) * 100
			s.FlatPct += math.Abs(actual) * 100
			if actual >= p.Low-pad && actual <= p.High+pad {
				s.Covered++
			}
		}
	}
	for i := range f.Points {
		p := &f.Points[i]
		pad := historyPadding(misses[i]) * f.Price
		p.Low = max(0, p.Low-pad)
		p.High += pad
		if p.Checks > 0 {
			p.ErrorPct /= float64(p.Checks)
			p.FlatPct /= float64(p.Checks)
		}
	}
	return f
}

func (d *dashboard) historicalForecast(ctx context.Context, ticker string, at, now time.Time, history aiChartData) *historyForecast {
	if d.ai == nil || d.aiChartResearch == nil || at.IsZero() || at.After(now) ||
		!slices.ContainsFunc(d.tradingStocks(), func(s Stock) bool { return s.Ticker == ticker }) {
		return &historyForecast{Reason: "Нет подтверждённых данных на выбранное время."}
	}
	phases, retro, planned := d.chartTrajectoryPhases(ticker, at, now)
	for i, p := range phases {
		if at.Before(p.From) || !at.Before(p.Until) || planned && i == len(phases)-1 {
			continue
		}
		until := phases[len(phases)-1].Until
		f := calculateHistoryDay(ctx, nil, history.closes, at, p.From, until, phases[i:])
		if len(f.Frames) > 0 {
			days := d.forecastCache.earlier(ctx, d.ai.Config().RawDir(), ticker, at)
			f = calculateHistoryDay(ctx, days, history.closes, at, p.From, until, phases[i:])
		}
		f.PlannedEvening = planned
		f.Retrospective = retro || !sameChartDay(at, now)
		return &f
	}
	return &historyForecast{Reason: "Для выбранного времени нет подтверждённой торговой фазы. Выберите время внутри сессии."}
}

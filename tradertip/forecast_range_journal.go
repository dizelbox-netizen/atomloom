package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/durablefile"
	"tradertip/internal/moex"
	"tradertip/internal/release"
	"tradertip/internal/researchstore"
	"tradertip/internal/risk"
	"tradertip/internal/sessioncalendar"
)

var errM5RangeOutcomeAfterRead = errors.New("M5 range outcome was observed after the read clock")

const (
	m5RangeStep              = 5 * time.Minute
	m5RangeLookback          = 9
	m5RangeHorizons          = 12
	m5RangePublicationSchema = "sandbox-m5-forecast-publication-v1"
	m5RangePhaseSchema       = "sandbox-m5-forecast-publication-v2"
	m5RangeOutcomeSchema     = "sandbox-m5-forecast-outcome-v1"
	m5RangePartialSchema     = "sandbox-m5-forecast-partial-outcome-v1"
	m5RangeProgressSchema    = "sandbox-m5-forecast-progress-v1"
	m5RangeCorrectedInputs   = "source_candles_corrected"
)

type m5RangeInput struct {
	ticker, receipt       string
	lastBegin, observedAt time.Time
	bars                  []moex.Candle
}

type m5RangeTarget struct {
	At                 time.Time
	Candidate, Control [2]float64
}

type m5RangePublication struct {
	Schema, Ticker, ModelSHA256, InputSHA256 string
	ReceiptID, CalendarID, RecordID          string
	Anchor, ObservedAt, CapturedAt           time.Time
	Price                                    float64
	Targets                                  []m5RangeTarget
	PhaseUntil                               *time.Time `json:",omitempty"`
}

func (row m5RangePublication) lastTarget() time.Time {
	return row.Targets[len(row.Targets)-1].At
}

type m5RangeOutcome struct {
	Schema, PublicationSHA256, ReceiptID string
	ObservedAt                           time.Time
	Issue                                string
	Closes                               []float64 // Zero denotes an absent target in a partial outcome.
}

func readM5RangeResult(path, schema, publicationID string, row m5RangePublication, now time.Time) (*m5RangeOutcome, error) {
	raw, err := researchstore.ReadFile(path, 64<<10)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var result m5RangeOutcome
	progress := schema == m5RangeProgressSchema
	firstAllowed := row.lastTarget()
	if progress {
		firstAllowed = row.Targets[0].At
	}
	if release.CheckJSON(raw) != nil || json.Unmarshal(raw, &result) != nil ||
		result.Schema != schema || result.PublicationSHA256 != publicationID ||
		!decisionValidHash(result.ReceiptID) || result.ObservedAt.Before(firstAllowed) ||
		(progress && !result.ObservedAt.Before(row.lastTarget())) {
		return nil, fmt.Errorf("invalid recorded M5 range outcome")
	}
	if result.ObservedAt.After(now) {
		return nil, errM5RangeOutcomeAfterRead
	}
	partial := schema != m5RangeOutcomeSchema
	if schema != m5RangePartialSchema && result.Issue == m5RangeCorrectedInputs && len(result.Closes) == 0 {
		return &result, nil
	}
	if result.Issue != "" || len(result.Closes) != len(row.Targets) {
		return nil, fmt.Errorf("invalid M5 outcome prices")
	}
	missing := 0
	for i, close := range result.Closes {
		if !fillNumber(close) || close < 0 || (close > 0 && row.Targets[i].At.After(result.ObservedAt)) {
			return nil, fmt.Errorf("invalid M5 closing price")
		}
		if close == 0 {
			missing++
		}
	}
	if (!partial && missing != 0) || (partial && (missing == 0 || missing == len(row.Targets))) {
		return nil, fmt.Errorf("invalid M5 outcome coverage")
	}
	return &result, nil
}

func readM5RangeLatest(path, id string, row m5RangePublication, now time.Time) (*m5RangeOutcome, error) {
	if now.Before(row.Targets[0].At) {
		return nil, nil
	}
	files := []struct{ suffix, schema string }{
		{".outcome", m5RangeOutcomeSchema},
		{".partial", m5RangePartialSchema},
		{".progress", m5RangeProgressSchema},
	}
	if now.Before(row.lastTarget()) {
		files = files[2:]
	}
	var latest *m5RangeOutcome
	for _, file := range files {
		// An end-of-window receipt is always later than any live progress.
		if latest != nil && file.schema == m5RangeProgressSchema {
			break
		}
		result, err := readM5RangeResult(path+file.suffix, file.schema, id, row, now)
		if errors.Is(err, errM5RangeOutcomeAfterRead) {
			result, err = readM5RangeResult(path+file.suffix+".original", file.schema, id, row, now)
		}
		if errors.Is(err, errM5RangeOutcomeAfterRead) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if result != nil {
			if result.Issue == m5RangeCorrectedInputs {
				return result, nil
			}
			if latest == nil || result.ObservedAt.After(latest.ObservedAt) {
				latest = result
			}
		}
	}
	return latest, nil
}

type m5RangeJournal struct {
	root, modelID string
	model         *aistrat.ResearchChartForecast
	ai            *aistrat.AIStrategy
	schedule      *runtimeSessionSchedule
	clock         func() time.Time
	queue         chan []m5RangeInput
	classifier    *classifierJournal
	closeRecovery *m5RangeCloseRecovery
}

func m5RangeEligibleTicker(ticker string, day time.Time) bool {
	if len(ticker) > 32 || !behaviorTickerPattern.MatchString(ticker) {
		return false
	}
	// These symbols have a separately frozen confirmation period.
	if day.Before(time.Date(2026, 12, 24, 0, 0, 0, 0, risk.MSK)) {
		switch strings.ToUpper(ticker) {
		case "SBER", "GAZP", "LKOH":
			return false
		}
	}
	return true
}

func newM5RangeJournal(root string, model *aistrat.ResearchChartForecast, ai *aistrat.AIStrategy, schedule *runtimeSessionSchedule) *m5RangeJournal {
	return &m5RangeJournal{root: root, modelID: aistrat.QuantileRangeIdentity(), model: model, ai: ai, schedule: schedule, clock: time.Now,
		queue: make(chan []m5RangeInput, 1)}
}

func (j *m5RangeJournal) start(parent context.Context) func() {
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		var retry <-chan time.Time
		if j.classifier != nil || j.closeRecovery != nil {
			timer := time.NewTicker(10 * time.Second)
			defer timer.Stop()
			retry = timer.C
		}
		j.run(ctx, retry)
	}()
	return func() {
		cancel()
		<-done
	}
}

func (j *m5RangeJournal) run(ctx context.Context, retry <-chan time.Time) {
	pending := make(map[string]classifierCapture)
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return
		case <-retry:
			for ticker, request := range pending {
				if ctx.Err() != nil {
					return
				}
				waiting, err := j.classifier.capture(request, j.classifier.clock().UTC())
				if err != nil {
					log.Printf("[classifier-journal] %s: %v", ticker, err)
				}
				if !waiting {
					delete(pending, ticker)
				}
			}
			if j.closeRecovery != nil {
				j.recoverClosedOutcomes(ctx)
			}
		case batch := <-j.queue:
			for _, input := range batch {
				if ctx.Err() != nil {
					return
				}
				if j.classifier != nil {
					request, err := j.classifier.ingest(input)
					if err != nil {
						log.Printf("[classifier-journal] %s: %v", input.ticker, err)
					}
					if request != nil {
						pending[input.ticker] = *request
					}
				}
				if err := j.ingest(input); err != nil {
					log.Printf("[m5-range] %s: %v", input.ticker, err)
				}
			}
		}
	}
}

// The price reads have already happened in the trading cycle. Copy the last
// few observed dates before the engine continues, and keep the latest batch.
func (j *m5RangeJournal) enqueue(quotes []Quote, candles map[string][]moex.Candle) {
	batch := make([]m5RangeInput, 0, len(quotes))
	for _, quote := range quotes {
		market := quote.EntryMarket
		if market == nil || market.IntervalMinutes != 5 || market.ObservedAt.IsZero() || !decisionValidHash(market.VolumeReceiptID) ||
			!m5RangeEligibleTicker(quote.Ticker, market.ObservedAt) {
			continue
		}
		first := behaviorMidnight(market.ObservedAt).AddDate(0, 0, -3)
		bars := candlesStartingAt(candles[quote.Ticker], first)
		if len(bars) > 0 {
			batch = append(batch, m5RangeInput{ticker: quote.Ticker, receipt: market.VolumeReceiptID,
				lastBegin: market.BarBegin, observedAt: market.ObservedAt, bars: slices.Clone(bars)})
		}
	}
	if len(batch) == 0 {
		return
	}
	select {
	case <-j.queue:
	default:
	}
	select {
	case j.queue <- batch:
	default:
	}
}

func (j *m5RangeJournal) phaseIDs(ticker string, from, through, at time.Time) (string, string, bool) {
	phase := j.confirmedPhase(ticker, from, through, at)
	return phase.CalendarID, phase.RecordID, phase.Allowed
}

func (j *m5RangeJournal) confirmedPhase(ticker string, from, through, at time.Time) sessioncalendar.Decision {
	if j.schedule == nil {
		return sessioncalendar.Decision{}
	}
	j.schedule.mu.RLock()
	cal, observed, received, expires, issue := j.schedule.Calendar, j.schedule.ObservedAt,
		j.schedule.ReceivedAt, j.schedule.ValidUntil, j.schedule.issue
	j.schedule.mu.RUnlock()
	if cal == nil || issue != "" || at.Before(observed) || at.Before(received) || !at.Before(expires) ||
		through.After(expires) || !cal.HasInstrumentRecord(ticker, at) {
		return sessioncalendar.Decision{}
	}
	phase := cal.WindowFor(ticker, from, through, at)
	if phase.Allowed && expires.Before(phase.PhaseUntil) {
		phase.PhaseUntil = expires
	}
	return phase
}

// Return only contiguous candles. The lookup uses exact time, never a close
// from a neighbouring interval or a candle received before it closed.
func m5RangeBars(input m5RangeInput, from time.Time, count int) ([]aistrat.BarRecord, bool) {
	start, ok := slices.BinarySearchFunc(input.bars, from, func(c moex.Candle, at time.Time) int { return c.Begin.Compare(at) })
	if !ok || len(input.bars)-start < count {
		return nil, false
	}
	bars := make([]aistrat.BarRecord, 0, count)
	for i, row := range input.bars[start : start+count] {
		if !row.Begin.Equal(from.Add(time.Duration(i)*m5RangeStep)) ||
			row.Begin.Add(m5RangeStep).After(input.observedAt) || row.Begin.After(input.lastBegin) ||
			!fillNumber(row.Open) || !fillNumber(row.High) || !fillNumber(row.Low) || !fillNumber(row.Close) ||
			row.Low <= 0 || row.Open < row.Low || row.Open > row.High || row.Close < row.Low || row.Close > row.High ||
			row.Volume < 0 || moex.ShareVolumeIssue([]moex.Candle{row}) != "" {
			return nil, false
		}
		bars = append(bars, aistrat.BarRecord{Ticker: input.ticker, Bar: aistrat.Bar{
			Time: row.Begin.UTC(), DurationMinutes: 5, Open: row.Open, High: row.High, Low: row.Low, Close: row.Close, Volume: float64(row.Volume)}})
	}
	return bars, true
}

func m5RangeInputID(bars []aistrat.BarRecord) string {
	raw, _ := json.Marshal(bars)
	return researchstore.Hash(raw)
}

func (j *m5RangeJournal) directory(day time.Time, ticker string) string {
	return filepath.Join(j.root, day.In(risk.MSK).Format(time.DateOnly), ticker)
}

func m5RangePublicationName(anchor time.Time, schema string) string {
	bucket := anchor.Truncate(time.Hour).In(risk.MSK).Format("1504")
	if schema == m5RangePhaseSchema {
		return bucket + ".phase"
	}
	return bucket + ".json"
}

func m5RangeTargetCount(anchor, phaseUntil time.Time) int {
	dayEnd := behaviorMidnight(anchor).AddDate(0, 0, 1).Add(-time.Nanosecond)
	if dayEnd.Before(phaseUntil) {
		phaseUntil = dayEnd
	}
	return max(0, min(m5RangeHorizons, int(phaseUntil.Sub(anchor)/m5RangeStep)))
}

func (j *m5RangeJournal) ingest(input m5RangeInput) error {
	now := j.clock().UTC()
	if input.observedAt.IsZero() || !m5RangeEligibleTicker(input.ticker, input.observedAt) || !decisionValidHash(input.receipt) || input.observedAt.After(now) {
		return nil
	}
	day := behaviorMidnight(input.observedAt)
	for offset := -3; offset <= 0; offset++ {
		date := day.AddDate(0, 0, offset)
		if m5RangeEligibleTicker(input.ticker, date) {
			if err := j.settle(input, date); err != nil {
				return err
			}
		}
	}
	anchor := input.lastBegin.Add(m5RangeStep).UTC()
	if !anchor.Equal(anchor.Truncate(m5RangeStep)) || anchor.After(input.observedAt) ||
		!now.Before(anchor.Add(m5RangeStep)) || !behaviorMidnight(anchor).Equal(day) {
		return nil
	}
	// Keep at most one prospective observation per ticker and clock hour.
	// When input arrives later or the phase is short, the row records the actual anchor.
	for _, schema := range []string{m5RangePublicationSchema, m5RangePhaseSchema} {
		path := filepath.Join(j.directory(day, input.ticker), m5RangePublicationName(anchor, schema))
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			return err // An existing publication is immutable.
		}
	}
	from := anchor.Add(-m5RangeLookback * m5RangeStep)
	bars, ok := m5RangeBars(input, from, m5RangeLookback)
	if !ok {
		return nil
	}
	phase := j.confirmedPhase(input.ticker, from, anchor.Add(m5RangeStep), now)
	if !phase.Allowed {
		return nil
	}
	count := m5RangeTargetCount(anchor, phase.PhaseUntil)
	if count == 0 {
		return nil
	}
	candidate, control, ok := j.model.ComparePriceRanges(j.ai, day, anchor, bars)
	if !ok || len(candidate.Alternative.Points) <= count || len(control.Alternative.Points) <= count ||
		candidate.Alternative.Points[0].Price != control.Alternative.Points[0].Price {
		return nil
	}
	phaseUntil := phase.PhaseUntil.UTC()
	row := m5RangePublication{Schema: m5RangePhaseSchema, Ticker: input.ticker, ModelSHA256: j.modelID,
		InputSHA256: m5RangeInputID(bars), ReceiptID: input.receipt, CalendarID: phase.CalendarID, RecordID: phase.RecordID,
		Anchor: anchor, ObservedAt: input.observedAt.UTC(), Price: candidate.Alternative.Points[0].Price, PhaseUntil: &phaseUntil}
	if count == m5RangeHorizons && anchor.Equal(anchor.Truncate(time.Hour)) {
		row.Schema, row.PhaseUntil = m5RangePublicationSchema, nil
	}
	for i := 1; i <= count; i++ {
		a, b := candidate.Alternative.Points[i], control.Alternative.Points[i]
		target, err := time.Parse(time.RFC3339, a.Time)
		if err != nil || a.Time != b.Time || !target.Equal(anchor.Add(time.Duration(i)*m5RangeStep)) {
			return fmt.Errorf("M5 range views disagree on target time")
		}
		row.Targets = append(row.Targets, m5RangeTarget{At: target.UTC(), Candidate: [2]float64{a.Lo, a.Hi}, Control: [2]float64{b.Lo, b.Hi}})
	}
	path := filepath.Join(j.directory(day, input.ticker), m5RangePublicationName(anchor, row.Schema))
	provisional := path + ".provisional"
	raw, err := json.Marshal(row)
	if err != nil {
		return err
	}
	if err := durablefile.Write(provisional, raw, 0600); err != nil {
		return err
	}
	defer os.Remove(provisional)
	row.CapturedAt = j.clock().UTC() // sampled after the unchanged bounds were synced
	if !row.valid(j.modelID, day, row.CapturedAt) {
		return nil
	}
	return writeJSONAtomic(path, row)
}

func (row m5RangePublication) valid(model string, day, now time.Time) bool {
	if row.ModelSHA256 != model ||
		!decisionValidHash(row.InputSHA256) || !decisionValidHash(row.ReceiptID) ||
		!decisionValidHash(row.CalendarID) || !decisionValidHash(row.RecordID) ||
		!m5RangeEligibleTicker(row.Ticker, day) || !row.Anchor.Equal(row.Anchor.Truncate(m5RangeStep)) ||
		!behaviorMidnight(row.Anchor).Equal(day) || row.Anchor.After(row.ObservedAt) ||
		row.ObservedAt.After(row.CapturedAt) || row.CapturedAt.After(now) ||
		!row.CapturedAt.Before(row.Anchor.Add(m5RangeStep)) || !fillNumber(row.Price) || row.Price <= 0 {
		return false
	}
	switch row.Schema {
	case m5RangePublicationSchema:
		if !row.Anchor.Equal(row.Anchor.Truncate(time.Hour)) || row.PhaseUntil != nil || len(row.Targets) != m5RangeHorizons {
			return false
		}
	case m5RangePhaseSchema:
		if row.PhaseUntil == nil || len(row.Targets) == 0 || len(row.Targets) != m5RangeTargetCount(row.Anchor, *row.PhaseUntil) {
			return false
		}
	default:
		return false
	}
	for i, target := range row.Targets {
		if !target.At.Equal(row.Anchor.Add(time.Duration(i+1)*m5RangeStep)) || !behaviorMidnight(target.At).Equal(day) {
			return false
		}
		for _, band := range [][2]float64{target.Candidate, target.Control} {
			if !fillNumber(band[0]) || !fillNumber(band[1]) || band[0] <= 0 || band[0] > band[1] {
				return false
			}
		}
	}
	return true
}

func (j *m5RangeJournal) readPublication(path string, day time.Time, ticker string) (m5RangePublication, string, error) {
	var row m5RangePublication
	raw, err := researchstore.ReadFile(path, 64<<10)
	if err != nil {
		return row, "", err
	}
	if release.CheckJSON(raw) != nil || json.Unmarshal(raw, &row) != nil || !row.valid(j.modelID, day, j.clock()) ||
		row.Ticker != ticker || m5RangePublicationName(row.Anchor, row.Schema) != filepath.Base(path) {
		return row, "", fmt.Errorf("invalid recorded M5 forecast")
	}
	return row, researchstore.Hash(raw), nil
}

func (j *m5RangeJournal) publications(day time.Time, ticker string, visit func(string, m5RangePublication, string) error) error {
	dir := j.directory(day, ticker)
	fd, err := os.Open(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer fd.Close()
	// Up to 24 each for publications, final, partial and in-progress outcomes, originals,
	// and drafts.
	const maxEntries = 24 * 8
	entries, err := fd.ReadDir(maxEntries + 1)
	if err != nil && err != io.EOF {
		return err
	}
	if len(entries) > maxEntries {
		return fmt.Errorf("too many M5 range journal files")
	}
	// The legacy .json name sorts first if a rollback wrote a full-hour
	// observation into an hour that already had a phase observation.
	slices.SortFunc(entries, func(a, b os.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	previousHour := ""
	for _, item := range entries {
		name := item.Name()
		if (len(name) != 9 || !strings.HasSuffix(name, ".json")) && (len(name) != 10 || !strings.HasSuffix(name, ".phase")) {
			continue
		}
		if name[:4] == previousHour {
			continue
		}
		path := filepath.Join(dir, name)
		row, id, err := j.readPublication(path, day, ticker)
		if err != nil {
			return err
		}
		if err := visit(path, row, id); err != nil {
			return err
		}
		previousHour = name[:4]
	}
	return nil
}

func (j *m5RangeJournal) settle(input m5RangeInput, day time.Time) error {
	return j.publications(day, input.ticker, func(path string, row m5RangePublication, id string) error {
		if input.observedAt.Before(row.Targets[0].At) {
			return nil
		}
		progress := input.observedAt.Before(row.lastTarget())
		previous, err := readM5RangeLatest(path, id, row, j.clock())
		if err != nil {
			return err
		}
		if previous != nil && (previous.Issue == m5RangeCorrectedInputs || !input.observedAt.After(previous.ObservedAt)) {
			return nil
		}
		from := row.Anchor.Add(-m5RangeLookback * m5RangeStep)
		candles, ok := m5RangeBars(input, from, m5RangeLookback)
		if !ok {
			return nil
		}
		result := m5RangeOutcome{Schema: m5RangeOutcomeSchema, PublicationSHA256: id, ReceiptID: input.receipt, ObservedAt: input.observedAt.UTC()}
		outPath := path + ".outcome"
		if progress {
			result.Schema = m5RangeProgressSchema
			outPath = path + ".progress"
		}
		if m5RangeInputID(candles) != row.InputSHA256 {
			result.Issue = m5RangeCorrectedInputs
			return writeM5RangeResult(outPath, result, previous)
		}

		result.Closes = make([]float64, len(row.Targets))
		count := 0
		for i, target := range row.Targets {
			if bar, ok := m5RangeBars(input, target.At.Add(-m5RangeStep), 1); ok {
				result.Closes[i] = bar[0].Bar.Close
				count++
			}
		}
		if count == 0 {
			return nil
		}
		if count == len(row.Targets) {
			return writeM5RangeResult(outPath, result, previous)
		}
		// Keep the broader receipt when the new one only omits prices.
		// A changed close disproves the old snapshot. In that case all
		// scored prices must come from the new receipt.
		if previous != nil {
			missing, revised := false, false
			for i, close := range previous.Closes {
				if close > 0 {
					next := result.Closes[i]
					missing = missing || next == 0
					revised = revised || next > 0 && next != close
				}
			}
			if missing && !revised {
				return nil
			}
		}
		if !progress {
			result.Schema = m5RangePartialSchema
			outPath = path + ".partial"
		}
		return writeM5RangeResult(outPath, result, previous)
	})
}

func writeM5RangeResult(path string, result m5RangeOutcome, previous *m5RangeOutcome) error {
	if previous != nil && previous.Schema == result.Schema &&
		result.Issue == previous.Issue && slices.Equal(result.Closes, previous.Closes) {
		return nil
	}
	// Keep the first receipt in each file even if a different file currently
	// holds the latest result.
	if err := os.Link(path, path+".original"); err == nil || os.IsExist(err) {
		if err := durablefile.SyncDir(filepath.Dir(path)); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	return writeJSONAtomic(path, result)
}

func forecastIntervalScore(price, actual float64, bounds [2]float64) (inside bool, score float64) {
	lo, hi := bounds[0], bounds[1]
	miss := math.Max(lo-actual, 0) + math.Max(actual-hi, 0)
	return miss == 0, (hi - lo + 10*miss) * 10000 / price
}

func forecastLastCloseIntervalScore(price, actual, width float64) float64 {
	miss := math.Max(0, math.Abs(actual-price)-width/2)
	return (width + 10*miss) * 10000 / price
}

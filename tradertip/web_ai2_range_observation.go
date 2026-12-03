package main

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"tradertip/internal/ai2"
	"tradertip/internal/moex"
	"tradertip/internal/release"
	"tradertip/internal/researchstore"
	"tradertip/internal/risk"
)

const ai2RangeStep = 15 * time.Minute
const ai2MorningRangeMethod = "morning_rolling"
const ai2EveningRangeMethod = "evening_m15"
const ai2EveningRangeStart = 21 * time.Hour
const ai2TargetCloseRevisionPending = "target_close_revision_pending"

type ai2RangeStatus struct {
	Schema            string            `json:"schema"`
	CandidateSHA256   string            `json:"candidateSHA256"`
	CandidateByTicker map[string]string `json:"candidateByTicker,omitempty"`
	ObservedAt        time.Time         `json:"observedAt"`
	Tickers           []string          `json:"tickers"`
	Issues            map[string]string `json:"issues"`
}

type ai2RangeCalendarEvidence struct {
	ai2RangePhase
	CalendarID string    `json:"calendarID"`
	CapturedAt time.Time `json:"capturedAt"`
	ValidUntil time.Time `json:"validUntil"`
}

type ai2RangePublication struct {
	Schema            string                    `json:"schema"`
	CandidateSHA256   string                    `json:"candidateSHA256"`
	Scope             string                    `json:"scope"`
	Ticker            string                    `json:"ticker"`
	SourceBar         time.Time                 `json:"sourceBar"`
	SourceBodySHA256  string                    `json:"sourceBodySHA256"`
	AsOf              time.Time                 `json:"asOf"`
	PublishedAt       time.Time                 `json:"publishedAt"`
	TargetAt          time.Time                 `json:"targetAt"`
	Anchor            float64                   `json:"anchor"`
	Center            float64                   `json:"center"`
	Scaled            [2]float64                `json:"scaled"`
	Fixed             [2]float64                `json:"fixed"`
	RangeMethod       string                    `json:"rangeMethod,omitempty"`
	CalibrationBefore *time.Time                `json:"calibrationBefore,omitempty"`
	Calendar          *ai2RangeCalendarEvidence `json:"calendar,omitempty"`
}

type ai2RangeOutcome struct {
	Actual           float64 `json:"actual"`
	ScaledInside     bool    `json:"scaledInside"`
	FixedInside      bool    `json:"fixedInside"`
	FlatScaledInside *bool   `json:"flatScaledInside,omitempty"`
}

type ai2RangeObservation struct {
	State            string               `json:"state"`
	Publication      *ai2RangePublication `json:"publication,omitempty"`
	Outcome          *ai2RangeOutcome     `json:"outcome,omitempty"`
	FlatScaled       *[2]float64          `json:"flatScaled,omitempty"`
	ArchivedClose    bool                 `json:"archivedClose,omitempty"`
	PublicationIssue string               `json:"publicationIssue,omitempty"`
	CheckedAt        *time.Time           `json:"checkedAt,omitempty"`
}

func (row ai2RangePublication) flatScaledRange() *[2]float64 {
	if row.RangeMethod == "pooled_flat" || row.RangeMethod == ai2MorningRangeMethod || row.RangeMethod == ai2EveningRangeMethod {
		return nil
	}
	low := row.Anchor + (row.Scaled[0] - row.Center)
	high := row.Anchor + (row.Scaled[1] - row.Center)
	if low <= 0 || math.IsInf(high, 0) {
		return nil
	}
	return &[2]float64{low, high}
}

func (row ai2RangePublication) candleCount() int {
	if row.RangeMethod == ai2EveningRangeMethod {
		return 2
	}
	return 3
}

func rangeSHA256(id string) bool {
	raw, err := hex.DecodeString(id)
	return err == nil && len(raw) == 32 && hex.EncodeToString(raw) == id
}

func readRangeJSON(path string, target any) bool {
	raw, err := researchstore.ReadFile(path, 64<<10)
	return err == nil && release.CheckJSON(raw) == nil && json.Unmarshal(raw, target) == nil
}

func (row ai2RangePublication) hasConfirmedCalendarWindow() bool {
	cal := row.Calendar
	return cal != nil && !cal.From.IsZero() && !cal.CapturedAt.IsZero() &&
		rangeSHA256(cal.CalendarID) && rangeSHA256(cal.RecordID) &&
		!row.SourceBar.Before(cal.From) && !cal.CapturedAt.Before(cal.From) &&
		!row.PublishedAt.Before(cal.CapturedAt) && row.PublishedAt.Before(cal.Until) &&
		row.PublishedAt.Before(cal.ValidUntil) && !row.TargetAt.After(cal.Until) && !row.TargetAt.After(cal.ValidUntil)
}

func (row ai2RangePublication) valid(ticker, candidate, day, filename string, at time.Time) bool {
	if row.RangeMethod != "" && ((row.RangeMethod != "pooled_flat" && row.RangeMethod != ai2MorningRangeMethod && row.RangeMethod != ai2EveningRangeMethod) ||
		row.Anchor != row.Center || row.Calendar == nil) {
		return false
	}
	if row.Calendar != nil && !row.hasConfirmedCalendarWindow() {
		return false
	}
	validPrice := func(price float64) bool {
		return price > 0 && !math.IsInf(price, 0)
	}
	validBand := func(bounds [2]float64) bool {
		return validPrice(bounds[0]) && validPrice(bounds[1]) && bounds[0] <= row.Center && row.Center <= bounds[1]
	}
	origin := row.AsOf.In(risk.MSK)
	if row.RangeMethod == ai2EveningRangeMethod {
		minute := origin.Hour()*60 + origin.Minute()
		if minute < int(ai2EveningRangeStart/time.Minute) || minute >= 23*60+45 {
			return false
		}
	}
	if row.RangeMethod == ai2MorningRangeMethod {
		minute := origin.Hour()*60 + origin.Minute()
		if (minute != 450 && minute != 480 && minute != 510) ||
			!row.Calendar.From.Equal(behaviorMidnight(origin).Add(7*time.Hour)) ||
			row.CalibrationBefore == nil || row.CalibrationBefore.IsZero() || !row.CalibrationBefore.Before(origin) ||
			!row.PublishedAt.Before(origin.Add(10*time.Minute)) {
			return false
		}
	}
	return row.Schema == "ai2-sandbox-range-observation-v1" && row.Scope == "research_only" &&
		row.Ticker == ticker && row.CandidateSHA256 == candidate && rangeSHA256(row.SourceBodySHA256) &&
		!origin.IsZero() && origin.Format(time.DateOnly) == day && filename == origin.Format("1504")+".json" &&
		origin.Equal(origin.Truncate(ai2RangeStep)) && row.SourceBar.Add(ai2RangeStep).Equal(origin) &&
		row.SourceBar.In(risk.MSK).Format(time.DateOnly) == day &&
		row.TargetAt.Equal(origin.Add(time.Duration(row.candleCount()-1)*ai2RangeStep)) && row.TargetAt.In(risk.MSK).Format(time.DateOnly) == day &&
		!row.PublishedAt.Before(origin) && row.PublishedAt.Before(row.TargetAt) && !row.PublishedAt.After(at) &&
		validPrice(row.Anchor) && validPrice(row.Center) && validBand(row.Scaled) && validBand(row.Fixed)
}

type archivedAI2Range struct {
	row      ai2RangePublication
	name, id string
}

func walkAI2RangePublications(root, ticker, candidate, day string, at time.Time, visit func(archivedAI2Range) bool) {
	dir := root
	for _, part := range []string{candidate, day, ticker} {
		dir = filepath.Join(dir, part)
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() {
			return
		}
	}
	f, err := os.Open(dir)
	if err != nil {
		return
	}
	defer f.Close()
	names, err := f.Readdirnames(97)
	if err != nil && err != io.EOF || len(names) > 96 {
		return
	}
	slices.Sort(names)
	local := at.In(risk.MSK)
	cutoff := "2400"
	if day == local.Format(time.DateOnly) {
		cutoff = local.Format("1504")
	}
	for i := len(names) - 1; i >= 0; i-- {
		name := names[i]
		if len(name) != 9 || filepath.Base(name) != name || !strings.HasSuffix(name, ".json") ||
			name[:4] > cutoff {
			continue
		}
		var row ai2RangePublication
		raw, err := researchstore.ReadFile(filepath.Join(dir, name), 64<<10)
		if err == nil && release.CheckJSON(raw) == nil && json.Unmarshal(raw, &row) == nil &&
			(strings.HasSuffix(root, "-evening") == (row.RangeMethod == ai2EveningRangeMethod)) &&
			row.valid(ticker, candidate, day, name, at) && !visit(archivedAI2Range{row: row, name: name, id: researchstore.Hash(raw)}) {
			return
		}
	}
}

func readAI2RangeCandles(path string) ([]moex.Candle, string) {
	raw, err := researchstore.ReadFile(path, ai2.CSVMaxBytes)
	if err != nil || !bytes.HasPrefix(raw, []byte(ai2.SandboxHistoryPrelude)) {
		return nil, ""
	}
	bars, err := ai2.DecodeCSV(raw)
	if err != nil {
		return nil, ""
	}
	return bars, researchstore.Hash(raw)
}

func ai2RangeTargetCandles(bars []moex.Candle, row ai2RangePublication) ([3]ai2RangeClose, bool) {
	var result [3]ai2RangeClose
	start, _ := slices.BinarySearchFunc(bars, row.SourceBar, func(bar moex.Candle, at time.Time) int {
		return bar.Begin.Compare(at)
	})
	complete := true
	for i := range result[:row.candleCount()] {
		begin := row.SourceBar.Add(time.Duration(i) * ai2RangeStep)
		for start < len(bars) && bars[start].Begin.Before(begin) {
			start++
		}
		if start == len(bars) || !bars[start].Begin.Equal(begin) {
			complete = false
			continue
		}
		bar := bars[start]
		if bar.Volume <= 0 || bar.Close <= 0 || !fillNumber(bar.Close) {
			complete = false
			continue
		}
		result[i] = ai2RangeClose{Begin: bar.Begin.UTC(), Close: bar.Close, Volume: bar.Volume}
	}
	return result, complete
}

// The range is evaluated against the price at TargetAt. For a verified
// trading phase, the two end candles establish that price and its input.
func ai2RangeHasEndpoints(row ai2RangePublication, candles [3]ai2RangeClose) bool {
	return row.candleCount() == 3 && row.hasConfirmedCalendarWindow() &&
		candles[0].Close > 0 && candles[2].Close > 0
}

func setAI2RangeOutcome(observation *ai2RangeObservation, actual float64) {
	row := observation.Publication
	observation.State = "observed"
	observation.Outcome = &ai2RangeOutcome{
		Actual: actual, ScaledInside: row.Scaled[0] <= actual && actual <= row.Scaled[1],
		FixedInside: row.Fixed[0] <= actual && actual <= row.Fixed[1],
	}
	if bounds := observation.FlatScaled; bounds != nil {
		inside := bounds[0] <= actual && actual <= bounds[1]
		observation.Outcome.FlatScaledInside = &inside
	}
}

func (d *dashboard) ai2RangeRoot() string {
	if d.ai2 == nil {
		return ""
	}
	if d.ai2.sandboxRange != "" {
		return d.ai2.sandboxRange
	}
	if d.ai2.chartResearch == nil || d.ai2.chartResearch.path == "" {
		return ""
	}
	return strings.TrimSuffix(d.ai2.chartResearch.path, ".json") + ".range"
}

func resolveAI2RangeClose(root string, publication archivedAI2Range, bars []moex.Candle, now time.Time, observation *ai2RangeObservation) {
	observation.State = "close_unavailable"
	candles, complete := ai2RangeTargetCandles(bars, publication.row)
	saved, _, err := readAI2RangeClosingReceipt(root, publication, now)
	if candles[0].Close > 0 && candles[0].Close != publication.row.Anchor ||
		err == nil && saved.corrected() {
		observation.State = "source_close_corrected"
		return
	}
	if err != nil && !os.IsNotExist(err) {
		return
	}
	actual := candles[publication.row.candleCount()-1].Close
	// Let the settlement worker record the revision before using a new
	// ending price. The archived forecast itself still describes its time.
	if err == nil && (complete || ai2RangeHasEndpoints(publication.row, candles)) &&
		actual != saved.Candles[len(saved.Candles)-1].Close {
		observation.State = ai2TargetCloseRevisionPending
		return
	}
	if complete {
		setAI2RangeOutcome(observation, actual)
	} else if err == nil {
		setAI2RangeOutcome(observation, saved.Candles[len(saved.Candles)-1].Close)
		observation.ArchivedClose = true
	}
}

func (d *dashboard) ai2RangeForChart(ticker string, day, at, now time.Time) *ai2RangeObservation {
	return ai2RangeFromArchive(d.ai2RangeRoot(), ticker, day, at, now)
}

func (d *dashboard) ai2EveningRangeForChart(ticker string, day, at, now time.Time) *ai2RangeObservation {
	root, start := d.ai2RangeRoot(), day.Add(ai2EveningRangeStart)
	if root == "" || now.Before(start) || !at.IsZero() && (at.Before(start) || at.After(now)) {
		return nil
	}
	observation := ai2RangeFromArchive(root+"-evening", ticker, day, at, now)
	if observation != nil && (observation.Publication != nil || observation.State == "journal_ambiguous") {
		return observation
	}
	return nil
}

func (d *dashboard) ai2ChartRanges(ticker string, day, at, now time.Time, closes chartCloseSeries) (regular, evening *ai2RangeObservation) {
	regular = d.ai2RangeForChart(ticker, day, at, now)
	evening = d.ai2EveningRangeForChart(ticker, day, at, now)
	regular.reconcileChartCloses(closes)
	evening.reconcileChartCloses(closes)
	return regular, evening
}

func (o *ai2RangeObservation) reconcileChartCloses(closes chartCloseSeries) {
	if o == nil || o.Publication == nil || o.State == "source_close_corrected" {
		return
	}
	row := o.Publication
	anchor, hasAnchor := closes[row.AsOf.UnixNano()]
	target, hasTarget := closes[row.TargetAt.UnixNano()]
	switch {
	case hasAnchor && !sameChartClose(anchor, row.Anchor):
		o.State = forecastSourceCloseConflict
	case o.State != "pending" && o.State != ai2TargetCloseRevisionPending && hasTarget &&
		(target == 0 || o.Outcome != nil && !sameChartClose(target, o.Outcome.Actual)):
		o.State = forecastOutcomeCloseConflict
	default:
		return
	}
	o.Outcome = nil
	o.ArchivedClose = false
}

func ai2RangeFromArchive(root, ticker string, day, at, now time.Time) *ai2RangeObservation {
	if root == "" || len(ticker) > 32 || !behaviorTickerPattern.MatchString(ticker) {
		return nil
	}
	if at.IsZero() {
		at = day.AddDate(0, 0, 1).Add(-time.Nanosecond)
		if at.After(now) {
			at = now
		}
	}
	if at.After(now) || day.After(now) {
		return &ai2RangeObservation{State: "future_selection"}
	}
	dayKey := day.In(risk.MSK).Format(time.DateOnly)
	publication, ambiguous := latestAI2ArchivedRange(root, ticker, dayKey, at)
	if ambiguous {
		return &ai2RangeObservation{State: "journal_ambiguous"}
	}
	if publication != nil {
		row := &publication.row
		observation := &ai2RangeObservation{Publication: row, FlatScaled: row.flatScaledRange(), State: "pending"}
		status := ai2RangeUnpublishedState(root, ticker, dayKey, at, now)
		if status.CheckedAt != nil && status.CheckedAt.After(row.PublishedAt) {
			observation.PublicationIssue, observation.CheckedAt = status.State, status.CheckedAt
		}
		if row.TargetAt.After(now) {
			return observation
		}
		bars, _ := readAI2RangeCandles(filepath.Join(filepath.Dir(root), "csv-sandbox-iss", ticker+".csv"))
		resolveAI2RangeClose(root, *publication, bars, now, observation)
		return observation
	}
	return ai2RangeUnpublishedState(root, ticker, dayKey, at, now)
}

func ai2RangeUnpublishedState(root, ticker, day string, at, now time.Time) *ai2RangeObservation {
	var status ai2RangeStatus
	if !readRangeJSON(filepath.Join(root, "status.json"), &status) || status.Schema != "ai2-sandbox-range-status-v1" ||
		!rangeSHA256(status.CandidateSHA256) || status.ObservedAt.IsZero() || status.ObservedAt.After(now) {
		return &ai2RangeObservation{State: "journal_unavailable"}
	}
	if id, present := status.CandidateByTicker[ticker]; present && (!rangeSHA256(id) || id == status.CandidateSHA256) {
		return &ai2RangeObservation{State: "journal_unavailable"}
	}
	state := "no_publication"
	if len(status.Tickers) > 0 && !slices.Contains(status.Tickers, ticker) {
		state = "range_not_calibrated"
	} else if issue := status.Issues[ticker]; issue != "" &&
		!status.ObservedAt.After(at) && status.ObservedAt.In(risk.MSK).Format(time.DateOnly) == day {
		return &ai2RangeObservation{State: issue, CheckedAt: &status.ObservedAt}
	}
	return &ai2RangeObservation{State: state}
}

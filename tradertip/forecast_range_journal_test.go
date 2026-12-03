package main

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/candlevolume"
	"tradertip/internal/moex"
	"tradertip/internal/researchstore"
	"tradertip/internal/risk"
	"tradertip/internal/sessioncalendar"
)

func m5JournalFixture(t *testing.T) (*m5RangeJournal, m5RangeInput, time.Time) {
	t.Helper()
	day := time.Date(2026, 11, 23, 0, 0, 0, 0, risk.MSK)
	anchor := day.Add(11 * time.Hour)
	phase := sessioncalendar.Phase{From: day.Add(10 * time.Hour), Until: day.Add(13 * time.Hour), Mode: sessioncalendar.Continuous}
	declare := func(ticker string) sessioncalendar.Record {
		return sessioncalendar.Record{Day: day.Format(time.DateOnly), Ticker: ticker, KnownAt: day, PublishedAt: day,
			SourceURL: "https://example.test/session", SourceSHA256: strings.Repeat("a", 64), Phases: []sessioncalendar.Phase{phase}}
	}
	raw, err := json.Marshal(sessioncalendar.Document{Schema: sessioncalendar.Schema, Board: "TQBR", Records: []sessioncalendar.Record{declare(""), declare("FESH")}})
	if err != nil {
		t.Fatal(err)
	}
	cal, err := sessioncalendar.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	model, err := aistrat.LoadResearchChartForecast()
	if err != nil {
		t.Fatal(err)
	}
	cfg := aistrat.DefaultConfig()
	cfg.DataDir = t.TempDir()
	cfg.AnalysisIntervalMin = 5
	path, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	j := newM5RangeJournal(path, model, aistrat.NewAIStrategy(cfg, nil), &runtimeSessionSchedule{
		scheduleCheckpoint: scheduleCheckpoint{Calendar: cal, ObservedAt: day, ReceivedAt: day, ValidUntil: phase.Until}})
	now := anchor.Add(time.Minute)
	j.clock = func() time.Time { return now }
	input := m5RangeInput{ticker: "FESH", receipt: strings.Repeat("b", 64), lastBegin: anchor.Add(-m5RangeStep), observedAt: now}
	first := anchor.Add(-m5RangeLookback * m5RangeStep)
	for i := 0; i < m5RangeLookback+m5RangeHorizons; i++ {
		close := 100. + float64(i)*.06
		input.bars = append(input.bars, moex.Candle{Begin: first.Add(time.Duration(i) * m5RangeStep),
			Open: close - .05, High: close + .09, Low: close - .10, Close: close, Volume: 200 + i*3})
	}
	return j, input, anchor
}

func TestM5RangeChartIncludesPublicationAfterLastCloseInSlider(t *testing.T) {
	j, input, anchor := m5JournalFixture(t)
	day := behaviorMidnight(anchor)
	captured := anchor.Add(42 * time.Second)
	input.observedAt = captured
	j.clock = func() time.Time { return captured }
	if err := j.ingest(input); err != nil {
		t.Fatal(err)
	}
	j.clock = func() time.Time { return captured.Add(time.Minute) }
	raw, err := j.ai.Config().Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	writeDeclaredAIForecastBars(t, raw, anchor.Add(-2*m5RangeStep), input.ticker,
		[]float64{input.bars[m5RangeLookback-2].Close, input.bars[m5RangeLookback-1].Close})
	d := &dashboard{m5RangeJournal: j, aiChartResearch: j.model, ai: j.ai,
		eng: &Engine{sessionSchedule: j.schedule}, stocks: []Stock{{Ticker: input.ticker}}}
	for _, tc := range []struct {
		minute    time.Time
		published bool
	}{
		{minute: anchor},
		{minute: anchor.Add(time.Minute), published: true},
	} {
		clock := tc.minute.In(risk.MSK).Format("15:04")
		t.Run(clock, func(t *testing.T) {
			query := "/api/ai-strategy/forecast-at?ticker=" + input.ticker + "&day=" + day.Format(time.DateOnly) + "&t=" + clock
			res := httptest.NewRecorder()
			d.apiAIForecastAtHandler(res, httptest.NewRequest(http.MethodGet, query, nil))
			var view aiForecastAtResp
			if err := json.Unmarshal(res.Body.Bytes(), &view); err != nil || res.Code != http.StatusOK || view.ForecastSource == nil {
				t.Fatalf("HTTP %d %v %s", res.Code, err, res.Body.String())
			}
			if view.MaxBar != anchor.In(risk.MSK).Format("15:04") || len(view.Bars) != 2 {
				t.Fatalf("incorrect candle bound %s with %d bars", view.MaxBar, len(view.Bars))
			}
			source := view.ForecastSource
			if !tc.published {
				if source.PublishedAt != nil || view.SelectableThrough != "" {
					t.Fatalf("unpublished calculation reached the slider: %q %+v", view.SelectableThrough, source)
				}
				return
			}
			if source.PublishedAt == nil || !source.PublishedAt.Equal(captured) || source.PublicationSHA256 == "" ||
				view.SelectableThrough != clock || view.ForecastAlternative == nil {
				t.Fatalf("published range is missing or unreachable: slider through %q, source %+v", view.SelectableThrough, source)
			}
		})
	}
}

func TestM5RangeChartShowsPublishedBoundsAndCheckedCloses(t *testing.T) {
	j, input, anchor := m5JournalFixture(t)
	day := behaviorMidnight(anchor)
	if err := j.ingest(input); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(j.directory(day, input.ticker), "1100.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var row m5RangePublication
	if err := json.Unmarshal(raw, &row); err != nil {
		t.Fatal(err)
	}
	now := anchor.Add(time.Hour + time.Minute)
	j.clock = func() time.Time { return now }
	input.lastBegin, input.observedAt = input.bars[len(input.bars)-1].Begin, now
	if err := j.settle(input, day); err != nil {
		t.Fatal(err)
	}
	d := &dashboard{m5RangeJournal: j, aiChartResearch: j.model, ai: j.ai,
		eng: &Engine{sessionSchedule: &runtimeSessionSchedule{}}, stocks: []Stock{{Ticker: input.ticker}}}
	read := func(at time.Time) aiForecastAtResp {
		t.Helper()
		query := "/api/ai-strategy/forecast-at?ticker=" + input.ticker + "&day=" + day.Format(time.DateOnly) +
			"&t=" + at.In(risk.MSK).Format("15:04")
		res := httptest.NewRecorder()
		d.apiAIForecastAtHandler(res, httptest.NewRequest(http.MethodGet, query, nil))
		var payload aiForecastAtResp
		if err := json.Unmarshal(res.Body.Bytes(), &payload); err != nil || res.Code != http.StatusOK {
			t.Fatalf("HTTP %d %v %s", res.Code, err, res.Body.String())
		}
		return payload
	}
	for _, at := range []time.Time{anchor, anchor.Add(m5RangeStep)} {
		if got := read(at); got.ForecastAlternative != nil || got.ForecastSource.Issue != "forecast_calendar_unavailable" {
			t.Fatalf("saved range escaped its publication window: %+v", got.ForecastSource)
		}
	}
	got := read(row.CapturedAt)
	if got.ForecastSource.PublicationSHA256 != researchstore.Hash(raw) ||
		got.ForecastSource.PublishedAt == nil || !got.ForecastSource.PublishedAt.Equal(row.CapturedAt) ||
		got.ForecastAlternative == nil || len(got.ForecastAlternative.Points) != len(row.Targets)+1 ||
		got.Plan == nil || got.Plan.Signal != "HOLD" || got.ForecastSource.ExecutionAuthorized {
		t.Fatalf("saved forecast unavailable without the old calendar: %+v", got.ForecastSource)
	}
	for i, target := range row.Targets {
		point := got.ForecastAlternative.Points[i+1]
		if point.Time != target.At.In(risk.MSK).Format(time.RFC3339) ||
			point.Lo != target.Candidate[0] || point.Hi != target.Candidate[1] {
			t.Fatalf("saved range changed at %v: %+v", target.At, point)
		}
	}
	if len(got.RangeChecks) != len(row.Targets) {
		t.Fatalf("chart checked %d of %d published targets: %+v", len(got.RangeChecks), len(row.Targets), got.RangeChecks)
	}
	for i, check := range got.RangeChecks {
		target := row.Targets[i]
		if check.Minutes != 5*(i+1) || check.Time != target.At.In(risk.MSK).Format("15:04") ||
			check.Status != "observed" || check.Actual != input.bars[m5RangeLookback+i].Close ||
			check.Low != target.Candidate[0] || check.High != target.Candidate[1] || check.Comparison == nil {
			t.Fatalf("chart did not check the published target %d: %+v", i, check)
		}
	}
	pub := j.chartPublication(day, input.ticker, row.CapturedAt)
	view := pub.view(row.CapturedAt)
	checks := view.rangeChecks(
		chartCloseSeries{row.Targets[0].At.UnixNano(): 99}, row.Targets[0].At)
	if checks[0].Status != "close_unavailable" || checks[0].Actual != 0 || checks[1].Status != "pending" {
		t.Fatalf("chart used a close before journal confirmation: %+v", checks)
	}
	anchorKey := row.Anchor.UnixNano()
	targetKey := row.Targets[0].At.UnixNano()
	for _, tc := range []struct {
		name   string
		chart  chartCloseSeries
		status string
	}{
		{"disputed target", chartCloseSeries{targetKey: 0}, "outcome_close_conflict"},
		{"different target", chartCloseSeries{targetKey: 99}, "outcome_close_conflict"},
		{"matching target", chartCloseSeries{targetKey: got.RangeChecks[0].Actual}, "observed"},
		{"adjacent target encoding", chartCloseSeries{targetKey: math.Nextafter(got.RangeChecks[0].Actual, math.Inf(1))}, "observed"},
		{"disputed anchor", chartCloseSeries{anchorKey: 0}, "source_close_conflict"},
		{"different anchor", chartCloseSeries{anchorKey: 99}, "source_close_conflict"},
		{"adjacent anchor encoding", chartCloseSeries{anchorKey: math.Nextafter(row.Price, 0)}, "observed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			view := d.aiChartForecast(context.Background(), day, input.ticker, row.CapturedAt, row.CapturedAt, tc.chart, false)
			checks := view.rangeChecks(tc.chart, now)
			if view.Source.PublicationSHA256 != pub.id || view.Alternative == nil {
				t.Fatalf("the original published range is no longer available: %+v", view.Source)
			}
			if tc.status == forecastSourceCloseConflict {
				if view.Source.Issue != forecastSourceCloseConflict || view.Plan.Issue != view.Source.Issue ||
					!strings.Contains(view.Source.Detail, "Опорная цена") {
					t.Fatalf("source price conflict is missing from the forecast: %+v", view.Source)
				}
			} else if view.Source.Issue != "" {
				t.Fatalf("unexpected issue on the published source: %+v", view.Source)
			}
			if checks[0].Status != tc.status {
				t.Fatalf("unexpected first target: %+v", checks[0])
			}
			if tc.status == "observed" && (checks[0].Actual != got.RangeChecks[0].Actual || checks[0].Comparison == nil ||
				*checks[0].Comparison != *got.RangeChecks[0].Comparison) {
				t.Fatalf("chart encoding changed the recorded closing price or interval score: %+v", checks[0])
			}
			if tc.status != "observed" && (checks[0].Actual != 0 || checks[0].Inside != nil ||
				checks[0].Miss != nil || checks[0].Comparison != nil) {
				t.Fatalf("disputed target received an accuracy result: %+v", checks[0])
			}
			if tc.status == "outcome_close_conflict" && checks[1].Status != "observed" {
				t.Fatalf("a different target lost its accuracy result: %+v", checks[1])
			}
		})
	}
	t.Run("corrected volume with unchanged anchor price", func(t *testing.T) {
		rawDir, err := j.ai.Config().Dir("raw")
		if err != nil {
			t.Fatal(err)
		}
		writeDeclaredAIForecastBars(t, rawDir, anchor.Add(-2*m5RangeStep), input.ticker,
			[]float64{input.bars[m5RangeLookback-2].Close, row.Price})
		before := read(row.CapturedAt)
		if len(before.Bars) != 2 || !sameChartClose(before.Bars[1].C, row.Price) ||
			len(before.RangeChecks) != len(row.Targets) || before.RangeChecks[0].Status != "observed" {
			t.Fatalf("expected a matching anchor and a score before correction: source %+v, bars %d, checks %+v",
				before.ForecastSource, len(before.Bars), before.RangeChecks)
		}
		now = now.Add(time.Minute)
		input.observedAt, input.receipt = now, strings.Repeat("d", 64)
		input.bars[1].Volume++
		if err := j.settle(input, day); err != nil {
			t.Fatal(err)
		}
		after := read(row.CapturedAt)
		if after.ForecastSource == nil || after.ForecastSource.Issue != m5RangeCorrectedInputs ||
			!strings.Contains(after.ForecastSource.Detail, "Брокер уточнил исходные свечи") ||
			after.ForecastSource.PublicationSHA256 != before.ForecastSource.PublicationSHA256 ||
			after.Plan == nil || after.Plan.Issue != after.ForecastSource.Issue || after.Plan.Reason != after.ForecastSource.Detail {
			t.Fatalf("correction is missing from the original publication: %+v", after.ForecastSource)
		}
		if after.ForecastAlternative == nil || !slices.Equal(after.ForecastAlternative.Points, before.ForecastAlternative.Points) ||
			len(after.RangeChecks) != len(before.RangeChecks) {
			t.Fatalf("correction changed the published range: %+v", after.ForecastAlternative)
		}
		for _, check := range after.RangeChecks {
			if check.Status != m5RangeCorrectedInputs || check.Actual != 0 || check.Inside != nil || check.Miss != nil || check.Comparison != nil {
				t.Fatalf("corrected input retained an accuracy result: %+v", check)
			}
		}
	})
}

func TestM5RangeJournalRecordsBeforeCloseAndSettlesAfterRestart(t *testing.T) {
	j, input, anchor := m5JournalFixture(t)
	day := behaviorMidnight(anchor)
	if err := j.ingest(input); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(j.directory(day, input.ticker), "1100.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var row m5RangePublication
	if json.Unmarshal(raw, &row) != nil || row.Schema != m5RangePublicationSchema || !row.valid(j.modelID, day, j.clock()) ||
		!row.CapturedAt.Before(row.Targets[0].At) || row.Targets[0].Candidate == row.Targets[0].Control {
		t.Fatal("missing paired range and causal receipt")
	}
	changed := input
	changed.bars = append([]moex.Candle(nil), input.bars...)
	changed.bars[9].Close += .05 // the next candle is present in the slice but still open
	if err := j.ingest(changed); err != nil {
		t.Fatal(err)
	}
	again, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(again, raw) {
		t.Fatal("a repeated read rewrote the original forecast", err)
	}
	if _, err := os.Stat(path + ".outcome"); !os.IsNotExist(err) {
		t.Fatal("future target was settled", err)
	}

	restarted := newM5RangeJournal(j.root, j.model, j.ai, j.schedule)
	now := anchor.Add(time.Hour + time.Minute)
	restarted.clock = func() time.Time { return now }
	d := &dashboard{m5RangeJournal: restarted, stocks: []Stock{{Ticker: "FESH"}, {Ticker: "SBER"}}}
	read := func() m5RangeDailyReport {
		t.Helper()
		w := httptest.NewRecorder()
		d.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/research/m5-range?day="+day.Format(time.DateOnly), nil))
		var r m5RangeDailyReport
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &r) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
		return r
	}
	if got := read(); got.Publications != 1 || got.ClosesUnavailable != 1 || got.Observed != 0 || got.EligibleTickers != 1 {
		t.Fatalf("unobserved outcome entered scores after restart: %+v", got)
	}
	input.lastBegin, input.observedAt, input.receipt = input.bars[len(input.bars)-1].Begin, now, strings.Repeat("c", 64)
	if err := restarted.ingest(input); err != nil {
		t.Fatal(err)
	}
	got := read()
	if got.Observed != 1 || got.ClosesUnavailable != 0 || len(got.Scores) != 12 {
		t.Fatalf("missing observed range scores: %+v", got)
	}
	hit, candidate := forecastIntervalScore(row.Price, input.bars[9].Close, row.Targets[0].Candidate)
	_, control := forecastIntervalScore(row.Price, input.bars[9].Close, row.Targets[0].Control)
	if (got.Scores[0].CandidateCoverage == 1) != hit || got.Scores[0].CandidateScoreBP != candidate || got.Scores[0].ControlScoreBP != control {
		t.Fatalf("wrong realized score: %+v", got.Scores[0])
	}
	if len(got.LastCloseScores) != m5RangeHorizons {
		t.Fatalf("missing comparison with the last close: %+v", got.LastCloseScores)
	}
	for i, score := range got.LastCloseScores {
		width := row.Targets[i].Candidate[1] - row.Targets[i].Candidate[0]
		_, expected := forecastIntervalScore(row.Price, input.bars[m5RangeLookback+i].Close,
			[2]float64{row.Price - width/2, row.Price + width/2})
		if score.Minutes != (i+1)*5 || score.Observed != 1 || math.Abs(score.ScoreBP-expected) > 1e-9 {
			t.Fatalf("last-close comparison for horizon %d uses the wrong band or close: %+v, want %.9g", i, score, expected)
		}
	}
}

func TestM5RangeJournalShowsFirstClosedHorizonWhileWindowIsOpen(t *testing.T) {
	j, input, anchor := m5JournalFixture(t)
	day := behaviorMidnight(anchor)
	if err := j.ingest(input); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(j.directory(day, input.ticker), "1100.json")
	publication, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var row m5RangePublication
	if err := json.Unmarshal(publication, &row); err != nil {
		t.Fatal(err)
	}
	now := anchor.Add(6 * time.Minute)
	j.clock = func() time.Time { return now }
	input.lastBegin, input.observedAt = input.bars[len(input.bars)-1].Begin, now
	input.receipt = strings.Repeat("c", 64)
	if err := j.ingest(input); err != nil {
		t.Fatal(err)
	}
	restarted := newM5RangeJournal(j.root, j.model, j.ai, j.schedule)
	restarted.clock = j.clock
	stocks := []Stock{{Ticker: input.ticker}}
	before, err := restarted.daily(day, now.Add(-time.Second), stocks)
	if err != nil || before.Pending != 1 || len(before.HorizonScores) != 0 || len(before.LastCloseScores) != 0 {
		t.Fatalf("receipt appeared before it was observed: %+v %v", before, err)
	}
	report, err := restarted.daily(day, now, stocks)
	if err != nil || report.Pending != 1 || report.ProgressObserved != 1 || report.Observed != 0 || len(report.Scores) != 0 ||
		len(report.HorizonScores) != m5RangeHorizons || len(report.LastCloseScores) != m5RangeHorizons {
		t.Fatalf("confirmed five-minute target missing while the hour is open: %+v %v", report, err)
	}
	_, expected := forecastIntervalScore(row.Price, input.bars[m5RangeLookback].Close, row.Targets[0].Candidate)
	if report.HorizonScores[0].Observed != 1 || report.HorizonScores[0].CandidateScoreBP != expected {
		t.Fatalf("wrong first observed target: %+v", report.HorizonScores[0])
	}
	if score := report.LastCloseScores[0]; score.Observed != 1 || score.ScoreBP <= 0 {
		t.Fatalf("last-close comparison should include the observed target: %+v", score)
	}
	for _, later := range report.LastCloseScores[1:] {
		if later.Observed != 0 || later.ScoreBP != 0 {
			t.Fatalf("last-close comparison included a future target: %+v", later)
		}
	}
	for _, later := range report.HorizonScores[1:] {
		if later.Observed != 0 {
			t.Fatalf("open candle included as a fact: %+v", later)
		}
	}
	progressPath := path + ".progress"
	progress, err := readM5RangeResult(progressPath, m5RangeProgressSchema, researchstore.Hash(publication), row, now)
	if err != nil || progress == nil || progress.ReceiptID != input.receipt {
		t.Fatalf("progress is not bound to the input receipt: %+v %v", progress, err)
	}
	progress.Closes[1] = input.bars[m5RangeLookback+1].Close
	if err := writeJSONAtomic(progressPath, progress); err != nil {
		t.Fatal(err)
	}
	if _, err := restarted.daily(day, now, stocks); err == nil {
		t.Fatal("an outcome admitted a close later than its receipt")
	}
}

func TestM5RangeJournalPreservesEarlyInputCorrection(t *testing.T) {
	j, input, anchor := m5JournalFixture(t)
	day := behaviorMidnight(anchor)
	if err := j.ingest(input); err != nil {
		t.Fatal(err)
	}
	now := anchor.Add(6 * time.Minute)
	j.clock = func() time.Time { return now }
	input.lastBegin, input.observedAt = anchor, now
	if err := j.ingest(input); err != nil {
		t.Fatal(err)
	}
	revised := input
	revised.bars = append([]moex.Candle(nil), input.bars...)
	revised.bars[0].Volume++
	now = now.Add(time.Minute)
	revised.observedAt = now
	revised.receipt = strings.Repeat("d", 64)
	if err := j.ingest(revised); err != nil {
		t.Fatal(err)
	}
	stocks := []Stock{{Ticker: input.ticker}}
	before, err := j.daily(day, now.Add(-time.Second), stocks)
	if err != nil || before.ProgressObserved != 1 || before.CorrectedInputs != 0 {
		t.Fatalf("earlier observation was lost: %+v %v", before, err)
	}
	now = anchor.Add(time.Hour + 6*time.Minute)
	restarted := newM5RangeJournal(j.root, j.model, j.ai, j.schedule)
	restarted.clock = j.clock
	input.lastBegin, input.observedAt = input.bars[len(input.bars)-1].Begin, now
	if err := restarted.ingest(input); err != nil {
		t.Fatal(err)
	}
	after, err := restarted.daily(day, now, stocks)
	if err != nil || after.CorrectedInputs != 1 || after.Pending != 0 || after.ProgressObserved != 0 || len(after.HorizonScores) != 0 {
		t.Fatalf("replayed prices reactivated an invalidated forecast: %+v %v", after, err)
	}
	if queue, _ := restarted.missingOutcomeWindows(context.Background(), now, stocks, m5RangeRecentDays); len(queue) != 0 {
		t.Fatalf("invalidated forecast was scheduled for reread: %+v", queue)
	}
}

type m5CloseFixtureSource struct {
	read func(context.Context, string, int, time.Time, time.Time) (candlevolume.Batch, error)
}

func (s m5CloseFixtureSource) ReadBatch(ctx context.Context, ticker string, minutes int, from, through time.Time) (candlevolume.Batch, error) {
	return s.read(ctx, ticker, minutes, from, through)
}

func (s m5CloseFixtureSource) Candles(ctx context.Context, ticker string, minutes int, from, through time.Time) ([]moex.Candle, error) {
	batch, err := s.ReadBatch(ctx, ticker, minutes, from, through)
	return batch.Candles, err
}

func TestM5CloseRecoverySettlesFinalWindowAfterRestart(t *testing.T) {
	for _, tc := range []struct {
		name     string
		days     int
		recovery bool
	}{
		{"following day", 1, true},
		{"after a weekend", 2, true},
		{"oldest retained date", m5RangeArchiveDays - 1, true},
		{"older than archive", m5RangeArchiveDays, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkM5CloseRecoveryAfterRestart(t, tc.days, tc.recovery)
		})
	}
}

func checkM5CloseRecoveryAfterRestart(t *testing.T, days int, wantRecovery bool) {
	t.Helper()
	j, classifier, input, anchor := classifierJournalFixture(t)
	if err := j.ingest(input); err != nil {
		t.Fatal(err)
	}
	if pending, err := classifier.ingest(input); err != nil || pending != nil {
		t.Fatal("classifier publication did not complete", err)
	}
	day := behaviorMidnight(anchor)
	pubPath := filepath.Join(j.directory(day, input.ticker), "1100.json")
	publication, err := os.ReadFile(pubPath)
	if err != nil {
		t.Fatal(err)
	}
	end := anchor.Add(time.Hour)
	now := end.Add(-m5RangeStep)
	open := true
	reads := 0
	restarted := newM5RangeJournal(j.root, j.model, j.ai, j.schedule)
	restarted.clock = func() time.Time { return now }
	restartedClassifier := *classifier
	restartedClassifier.clock = restarted.clock
	restarted.classifier = &restartedClassifier
	restarted.closeRecovery = &m5RangeCloseRecovery{
		stocks:     []Stock{{Ticker: input.ticker}},
		marketOpen: func(time.Time) bool { return open },
		source: m5CloseFixtureSource{read: func(ctx context.Context, ticker string, minutes int, from, through time.Time) (candlevolume.Batch, error) {
			reads++
			deadline, bounded := ctx.Deadline()
			if !bounded || time.Until(deadline) > m5RangeRecoveryReadLimit || ticker != input.ticker || minutes != 5 ||
				!from.Equal(input.bars[0].Begin) || !through.Equal(end) || now.Before(end.Add(m5RangeCloseDelay)) {
				t.Fatalf("invalid recovery read: %s %d %s %s, clock %s deadline %s", ticker, minutes, from, through, now, deadline)
			}
			return candlevolume.Batch{
				Schema: "sandbox-candle-volume-batch-v1", Environment: "SANDBOX", ObservedAt: now,
				ReceiptID: strings.Repeat("c", 64), CodeID: strings.Repeat("d", 64), PolicyID: strings.Repeat("e", 64),
				Candles: input.bars,
			}, nil
		}},
	}

	restarted.recoverClosedOutcomes(context.Background())
	if reads != 0 || len(restarted.closeRecovery.pending) != 0 {
		t.Fatal("recovery competed with the open market")
	}
	// Starting after the original session must still find the old hour.
	open = false
	now = day.AddDate(0, 0, days).Add(20 * time.Minute)
	restarted.recoverClosedOutcomes(context.Background())
	report, err := restarted.daily(day, now, restarted.closeRecovery.stocks)
	if !wantRecovery {
		if err != nil || reads != 0 || report.Publications != 1 || report.Observed != 0 || report.ClosesUnavailable != 1 {
			t.Fatalf("the expired publication triggered a recovery read: %d requests, %+v, %v", reads, report, err)
		}
		return
	}
	if err != nil || reads != 1 || report.Publications != 1 || report.Observed != 1 ||
		report.ClosesUnavailable != 0 || len(report.Scores) != m5RangeHorizons {
		t.Fatalf("final forecast was not settled: %d requests, %+v, %v", reads, report, err)
	}
	tickers := []string{input.ticker}
	directions, err := restartedClassifier.daily(day, now, tickers)
	if err != nil || directions.Recorded != 1 || directions.Settled != 1 || directions.Missing != 0 ||
		directions.Scores.Candidate.PositiveAfterCost != 1 {
		t.Fatalf("the same read did not settle the classifier: %+v %v", directions, err)
	}
	asOf, err := restartedClassifier.daily(day, now.Add(-time.Minute), tickers)
	if err != nil || asOf.Recorded != 1 || asOf.Settled != 0 || asOf.Missing != 1 {
		t.Fatalf("summary counted a receipt saved after the request clock: %+v %v", asOf, err)
	}
	got, err := os.ReadFile(pubPath)
	if err != nil || !bytes.Equal(got, publication) {
		t.Fatal("the read-only market pass rewrote the original forecast", err)
	}
	now = now.Add(m5RangeRecoveryRescan + time.Minute)
	restarted.recoverClosedOutcomes(context.Background())
	if reads != 1 {
		t.Fatal("the recovery reread an already settled window")
	}
}

func TestM5CloseRecoveryWaitsForFinalCandleAndVerifiedReceipt(t *testing.T) {
	j, input, anchor := m5JournalFixture(t)
	if err := j.ingest(input); err != nil {
		t.Fatal(err)
	}
	end := anchor.Add(time.Hour)
	now := end
	j.clock = func() time.Time { return now }
	stocks := []Stock{{Ticker: input.ticker}}
	if windows, next := j.missingOutcomeWindows(context.Background(), now, stocks, m5RangeRecentDays); len(windows) != 0 ||
		!next.Equal(end.Add(m5RangeCloseDelay)) {
		t.Fatal("wrong recovery clock around the final close", windows, next)
	}
	now = end.Add(m5RangeCloseDelay)
	windows, _ := j.missingOutcomeWindows(context.Background(), now, stocks, m5RangeRecentDays)
	if len(windows) != 1 {
		t.Fatal(windows)
	}
	j.closeRecovery = &m5RangeCloseRecovery{
		stocks: stocks, marketOpen: func(time.Time) bool { return false },
		source: m5CloseFixtureSource{read: func(context.Context, string, int, time.Time, time.Time) (candlevolume.Batch, error) {
			return candlevolume.Batch{
				Schema: "sandbox-candle-volume-batch-v1", Environment: "SANDBOX", ObservedAt: now,
				CodeID: strings.Repeat("d", 64), PolicyID: strings.Repeat("e", 64), Candles: input.bars,
			}, nil
		}},
	}
	j.recoverClosedOutcomes(context.Background())
	report, err := j.daily(behaviorMidnight(anchor), now, stocks)
	if err != nil || report.Observed != 0 || report.ClosesUnavailable != 1 {
		t.Fatalf("prices without a source receipt changed the report: %+v, %v", report, err)
	}
}

func TestM5RangeJournalScoresAvailableTargetsAndCompletesAfterRestart(t *testing.T) {
	j, original, anchor := m5JournalFixture(t)
	day := behaviorMidnight(anchor)
	if err := j.ingest(original); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(j.directory(day, original.ticker), "1100.json")
	publication, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	partial := original
	partial.bars = append([]moex.Candle(nil), original.bars[:m5RangeLookback+1]...)
	partial.bars = append(partial.bars, original.bars[m5RangeLookback+2:len(original.bars)-1]...)
	partial.lastBegin = partial.bars[len(partial.bars)-1].Begin
	partial.receipt = strings.Repeat("c", 64)
	now := anchor.Add(55 * time.Minute)
	j.clock = func() time.Time { return now }
	partial.observedAt = now
	if err := j.ingest(partial); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".partial"); !os.IsNotExist(err) {
		t.Fatal("outcome was recorded before the final target closed", err)
	}

	now = anchor.Add(time.Hour + time.Minute)
	partial.observedAt = now
	if err := j.ingest(partial); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path + ".partial")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".outcome"); !os.IsNotExist(err) {
		t.Fatal("incomplete window became a legacy complete outcome", err)
	}
	var row m5RangePublication
	if err := json.Unmarshal(publication, &row); err != nil {
		t.Fatal(err)
	}
	outcome, err := readM5RangeResult(path+".partial", m5RangePartialSchema, researchstore.Hash(publication), row, now)
	if err != nil || outcome == nil || outcome.ReceiptID != partial.receipt || outcome.Closes[1] != 0 || outcome.Closes[11] != 0 ||
		outcome.Closes[2] != original.bars[m5RangeLookback+2].Close {
		t.Fatalf("receipt did not preserve missing and available target identities: %+v %v", outcome, err)
	}

	restarted := newM5RangeJournal(j.root, j.model, j.ai, j.schedule)
	restarted.clock = j.clock
	stocks := []Stock{{Ticker: original.ticker}}
	asOf := now.Add(-30 * time.Second)
	snapshot, err := restarted.daily(day, asOf, stocks)
	if err != nil || snapshot.Publications != 1 || snapshot.Observed != 0 || snapshot.PartiallyObserved != 1 ||
		snapshot.ClosesUnavailable != 1 || len(snapshot.HorizonScores) != m5RangeHorizons || snapshot.HorizonScores[11].Observed != 0 {
		t.Fatalf("summary did not fall back to the earlier verified close receipt: %+v %v", snapshot, err)
	}
	report, err := restarted.daily(day, now, stocks)
	if err != nil || report.Status != "observed" || report.Observed != 0 || report.PartiallyObserved != 1 ||
		report.ClosesUnavailable != 1 || len(report.Scores) != 0 || len(report.HorizonScores) != m5RangeHorizons ||
		report.HorizonScores[0].Observed != 1 || report.HorizonScores[1].Observed != 0 ||
		report.HorizonScores[2].Observed != 1 || report.HorizonScores[11].Observed != 0 {
		t.Fatalf("incorrect per-horizon coverage: %+v %v", report, err)
	}
	if windows, _ := restarted.missingOutcomeWindows(context.Background(), now, stocks, m5RangeRecentDays); len(windows) != 1 {
		t.Fatalf("partial outcome suppressed later retrieval: %+v", windows)
	}

	// A newer, narrower receipt cannot discard a confirmed target.
	now = now.Add(time.Minute)
	narrow := partial
	narrow.bars = append([]moex.Candle(nil), partial.bars[:m5RangeLookback]...)
	narrow.bars = append(narrow.bars, partial.bars[m5RangeLookback+1:]...)
	narrow.observedAt = now
	if err := restarted.ingest(narrow); err != nil {
		t.Fatal(err)
	}
	unmodified, err := os.ReadFile(path + ".partial")
	if err != nil || !bytes.Equal(raw, unmodified) {
		t.Fatal("narrower observation replaced a confirmed outcome", err)
	}

	now = now.Add(time.Minute)
	original.observedAt, original.lastBegin = now, original.bars[len(original.bars)-1].Begin
	original.receipt = strings.Repeat("d", 64)
	if err := restarted.ingest(original); err != nil {
		t.Fatal(err)
	}
	snapshot, err = restarted.daily(day, now.Add(-30*time.Second), stocks)
	if err != nil || snapshot.Observed != 0 || snapshot.PartiallyObserved != 1 ||
		len(snapshot.HorizonScores) != m5RangeHorizons || snapshot.HorizonScores[11].Observed != 0 {
		t.Fatalf("newer complete receipt displaced the earlier partial result: %+v %v", snapshot, err)
	}
	report, err = restarted.daily(day, now, stocks)
	if err != nil || report.Observed != 1 || report.PartiallyObserved != 0 || report.ClosesUnavailable != 0 ||
		len(report.Scores) != m5RangeHorizons || len(report.HorizonScores) != m5RangeHorizons {
		t.Fatalf("fill-in did not complete the forecast: %+v %v", report, err)
	}
	for i, score := range report.HorizonScores {
		if score.Observed != 1 || score.m5RangeDailyScore != report.Scores[i] {
			t.Fatalf("forecast counted twice or incorrect score after fill-in: %+v", score)
		}
	}
}

func TestM5RangeJournalUsesCorrectedCloseFromIncompleteReceipt(t *testing.T) {
	for _, clock := range []struct {
		name   string
		delay  time.Duration
		schema string
	}{
		{name: "open window", delay: 16 * time.Minute, schema: m5RangeProgressSchema},
		{name: "completed window", delay: 61 * time.Minute, schema: m5RangePartialSchema},
	} {
		t.Run(clock.name, func(t *testing.T) {
			j, original, anchor := m5JournalFixture(t)
			day := behaviorMidnight(anchor)
			if err := j.ingest(original); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(j.directory(day, original.ticker), "1100.json")
			row, id, err := j.readPublication(path, day, original.ticker)
			if err != nil {
				t.Fatal(err)
			}
			now := anchor.Add(clock.delay)
			j.clock = func() time.Time { return now }
			original.lastBegin, original.observedAt = original.bars[len(original.bars)-1].Begin, now
			if err := j.ingest(original); err != nil {
				t.Fatal(err)
			}
			before, err := readM5RangeLatest(path, id, row, now)
			if err != nil || before == nil || before.Closes[0] <= 0 || before.Closes[1] <= 0 {
				t.Fatalf("initial receipt missing: %+v %v", before, err)
			}
			now = now.Add(time.Minute)
			correction := original
			correction.bars = append([]moex.Candle(nil), original.bars[:m5RangeLookback+1]...)
			correction.bars = append(correction.bars, original.bars[m5RangeLookback+2:]...)
			bar := &correction.bars[m5RangeLookback]
			bar.High, bar.Close = bar.High+8, bar.Close+8
			correction.observedAt, correction.receipt = now, strings.Repeat("d", 64)
			if err := j.ingest(correction); err != nil {
				t.Fatal(err)
			}
			restarted := newM5RangeJournal(j.root, j.model, j.ai, j.schedule)
			restarted.clock = j.clock
			if err := restarted.ingest(original); err != nil {
				t.Fatal(err)
			}
			current, err := readM5RangeLatest(path, id, row, now)
			if err != nil || current == nil || current.Schema != clock.schema ||
				current.ReceiptID != correction.receipt || current.Closes[0] != bar.Close || current.Closes[1] != 0 {
				t.Fatalf("corrected incomplete receipt missing: %+v %v", current, err)
			}
			earlier, err := readM5RangeLatest(path, id, row, now.Add(-time.Second))
			if err != nil || earlier == nil || earlier.Closes[0] != before.Closes[0] || earlier.Closes[1] != before.Closes[1] {
				t.Fatalf("correction leaked into the earlier read: %+v %v", earlier, err)
			}
			report, err := restarted.daily(day, now, []Stock{{Ticker: original.ticker}})
			_, score := forecastIntervalScore(row.Price, bar.Close, row.Targets[0].Candidate)
			if err != nil || report.Observed != 0 || len(report.Scores) != 0 || len(report.HorizonScores) != m5RangeHorizons ||
				report.HorizonScores[0].CandidateScoreBP != score || report.HorizonScores[1].Observed != 0 {
				t.Fatalf("stale close entered the report: %+v %v", report, err)
			}
			publication := restarted.chartPublication(day, original.ticker, row.CapturedAt)
			if publication == nil {
				t.Fatal("original forecast disappeared after correction")
			}
			view := publication.view(row.CapturedAt)
			checks := view.rangeChecks(nil, now)
			if checks[0].Status != "observed" || checks[0].Actual != bar.Close ||
				checks[1].Minutes != 10 || checks[1].Status != "close_unavailable" ||
				checks[1].Actual != 0 || checks[1].Comparison != nil {
				t.Fatalf("chart used a stale or unconfirmed close: %+v", checks)
			}
			// A later complete receipt restores the omitted target and keeps the revised close.
			now = anchor.Add(64 * time.Minute)
			full := original
			full.bars = append([]moex.Candle(nil), original.bars...)
			full.bars[m5RangeLookback] = *bar
			full.observedAt, full.receipt = now, strings.Repeat("e", 64)
			if err := restarted.ingest(full); err != nil {
				t.Fatal(err)
			}
			settled, err := readM5RangeLatest(path, id, row, now)
			if err != nil || settled == nil || settled.Schema != m5RangeOutcomeSchema ||
				settled.Closes[0] != bar.Close || settled.Closes[1] != before.Closes[1] {
				t.Fatalf("complete receipt could not restore coverage: %+v %v", settled, err)
			}
			for _, want := range []*m5RangeOutcome{before, current} {
				retained, err := readM5RangeLatest(path, id, row, want.ObservedAt)
				if err != nil || retained == nil || retained.Schema != want.Schema || retained.ReceiptID != want.ReceiptID ||
					retained.Closes[0] != want.Closes[0] || retained.Closes[1] != want.Closes[1] {
					t.Fatalf("later settlement hid receipt at %s: %+v %v", want.ObservedAt, retained, err)
				}
			}
		})
	}
}

func TestM5RangeJournalRejectsLateCaptureAndRevisedInputs(t *testing.T) {
	t.Run("late seal", func(t *testing.T) {
		j, input, anchor := m5JournalFixture(t)
		next := false
		j.clock = func() time.Time {
			if next {
				return anchor.Add(m5RangeStep)
			}
			next = true
			return input.observedAt
		}
		if err := j.ingest(input); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(j.directory(behaviorMidnight(anchor), input.ticker), "1100.json")); !os.IsNotExist(err) {
			t.Fatal("forecast became durable after first target had closed", err)
		}
	})
	t.Run("revised source", func(t *testing.T) {
		j, input, anchor := m5JournalFixture(t)
		if err := j.ingest(input); err != nil {
			t.Fatal(err)
		}
		now := anchor.Add(time.Hour + time.Minute)
		j.clock = func() time.Time { return now }
		input.bars[1].Volume++
		input.lastBegin, input.observedAt = input.bars[len(input.bars)-1].Begin, now
		if err := j.ingest(input); err != nil {
			t.Fatal(err)
		}
		got, err := j.daily(behaviorMidnight(anchor), now, []Stock{{Ticker: "FESH"}})
		if err != nil || got.Observed != 0 || got.CorrectedInputs != 1 || len(got.Scores) != 0 {
			t.Fatalf("revised source was scored: %+v %v", got, err)
		}
	})
}

func TestM5RangeJournalReconcilesCorrectionsAfterScoring(t *testing.T) {
	for _, correction := range []string{"target", "input"} {
		t.Run(correction, func(t *testing.T) {
			j, input, anchor := m5JournalFixture(t)
			day := behaviorMidnight(anchor)
			path := filepath.Join(j.directory(day, input.ticker), "1100.json")
			if err := j.ingest(input); err != nil {
				t.Fatal(err)
			}
			publication, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}

			now := anchor.Add(time.Hour + time.Minute)
			j.clock = func() time.Time { return now }
			input.lastBegin = input.bars[len(input.bars)-1].Begin
			input.observedAt = now
			if err := j.ingest(input); err != nil {
				t.Fatal(err)
			}
			first, err := os.ReadFile(path + ".outcome")
			if err != nil {
				t.Fatal(err)
			}
			stocks := []Stock{{Ticker: input.ticker}}
			before, err := j.daily(day, now, stocks)
			if err != nil || before.Observed != 1 || len(before.Scores) != m5RangeHorizons {
				t.Fatalf("missing initial score: %+v %v", before, err)
			}

			restarted := newM5RangeJournal(j.root, j.model, j.ai, j.schedule)
			restarted.clock = j.clock
			now = now.Add(time.Minute)
			revised := input
			revised.observedAt, revised.receipt = now, strings.Repeat("d", 64)
			revised.bars = append([]moex.Candle(nil), input.bars...)
			if correction == "target" {
				bar := &revised.bars[m5RangeLookback]
				bar.High, bar.Close = bar.High+8, bar.Close+8
			} else {
				revised.bars[1].Volume++
				// The broker corrected the input even though a target is missing.
				revised.bars = append(revised.bars[:m5RangeLookback], revised.bars[m5RangeLookback+1:]...)
			}
			if err := restarted.ingest(revised); err != nil {
				t.Fatal(err)
			}
			got, err := restarted.daily(day, now, stocks)
			if err != nil {
				t.Fatal(err)
			}
			if correction == "target" {
				if got.Observed != 1 || len(got.Scores) != m5RangeHorizons ||
					got.Scores[0].CandidateScoreBP <= before.Scores[0].CandidateScoreBP ||
					got.Scores[1] != before.Scores[1] {
					t.Fatalf("target correction did not update just its score: %+v", got)
				}
			} else if got.Observed != 0 || got.CorrectedInputs != 1 || len(got.Scores) != 0 {
				t.Fatalf("corrected input still appears in scores: %+v", got)
			}
			updated, err := os.ReadFile(path + ".outcome")
			if err != nil {
				t.Fatal(err)
			}
			if err := restarted.ingest(input); err != nil {
				t.Fatal(err)
			}
			if correction == "input" {
				// A later read of the old archive cannot restore an invalid forecast.
				now = now.Add(time.Minute)
				input.observedAt = now
				if err := restarted.ingest(input); err != nil {
					t.Fatal(err)
				}
			}
			retained, err := os.ReadFile(path + ".outcome")
			if err != nil || !bytes.Equal(retained, updated) {
				t.Fatal("the old prices replaced a verified correction", err)
			}
			original, err := os.ReadFile(path + ".outcome.original")
			if err != nil || !bytes.Equal(first, original) {
				t.Fatal("the initial score receipt was lost", err)
			}
			frozen, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(frozen, publication) {
				t.Fatal("correcting observations changed a published forecast", err)
			}
		})
	}
}

func TestM5RangeJournalFiltersSelectedTicker(t *testing.T) {
	j, input, anchor := m5JournalFixture(t)
	if err := j.ingest(input); err != nil {
		t.Fatal(err)
	}
	day := behaviorMidnight(anchor)
	malformed := filepath.Join(j.directory(day, "ROSN"), "1100.json")
	if err := os.MkdirAll(filepath.Dir(malformed), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(malformed, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	d := &dashboard{m5RangeJournal: j, stocks: []Stock{{Ticker: "FESH"}, {Ticker: "ROSN"}, {Ticker: "SBER"}}}
	handler := d.handler()
	for _, tc := range []struct {
		query, ticker, status string
		code, count, pending  int
	}{
		{"&ticker=fesh", "FESH", "awaiting_closes", http.StatusOK, 1, 1},
		{"&ticker=SBER", "SBER", "excluded", http.StatusOK, 0, 0},
		{"&ticker=ROSN", "", "", http.StatusServiceUnavailable, 0, 0},
		{"&ticker=UNKNOWN", "", "", http.StatusNotFound, 0, 0},
		{"&ticker=..%2FROSN", "", "", http.StatusNotFound, 0, 0},
		{"", "", "", http.StatusServiceUnavailable, 0, 0},
	} {
		t.Run(tc.query, func(t *testing.T) {
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/research/m5-range?day="+day.Format(time.DateOnly)+tc.query, nil))
			if response.Code != tc.code {
				t.Fatalf("unexpected status %d, body %s", response.Code, response.Body.String())
			}
			if tc.code != http.StatusOK {
				return
			}
			var got m5RangeDailyReport
			err := json.Unmarshal(response.Body.Bytes(), &got)
			if err != nil || got.Ticker != tc.ticker || got.Day != day.Format(time.DateOnly) || got.Status != tc.status ||
				got.Publications != tc.count || got.Pending != tc.pending || len(got.Scores) != 0 {
				t.Fatalf("wrong filtered report %+v %v", got, err)
			}
		})
	}
}

func TestM5RangeJournalReportsNextConfirmedCheck(t *testing.T) {
	j, input, anchor := m5JournalFixture(t)
	d := &dashboard{m5RangeJournal: j, stocks: []Stock{{Ticker: input.ticker}, {Ticker: "ROSN"}}}
	handler := d.handler()
	for _, test := range []struct {
		name, ticker string
		at, day      time.Time
		want         time.Time
	}{
		{"before first check", input.ticker, anchor.Add(-20 * time.Minute), anchor, anchor.Add(-15 * time.Minute)},
		{"within capture window", input.ticker, anchor.Add(time.Minute), anchor, anchor},
		{"next closed candle", input.ticker, anchor.Add(m5RangeStep), anchor, anchor.Add(m5RangeStep)},
		{"short horizon still available", input.ticker, anchor.Add(time.Hour + m5RangeStep), anchor, anchor.Add(time.Hour + m5RangeStep)},
		{"no next close in the phase", input.ticker, anchor.Add(2 * time.Hour), anchor, time.Time{}},
		{"instrument evidence missing", "ROSN", anchor, anchor, time.Time{}},
		{"previous date selected", input.ticker, anchor, anchor.AddDate(0, 0, -1), time.Time{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			j.clock = func() time.Time { return test.at }
			path := "/api/research/m5-range?ticker=" + test.ticker + "&day=" + test.day.Format(time.DateOnly)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
			var report m5RangeDailyReport
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &report) != nil ||
				report.Status != "awaiting_publications" || report.Publications != 0 {
				t.Fatal(w.Code, w.Body.String())
			}
			if test.want.IsZero() && report.CheckAnchor != nil ||
				!test.want.IsZero() && (report.CheckAnchor == nil || !report.CheckAnchor.Equal(test.want)) {
				t.Fatalf("check anchor = %v, want %v", report.CheckAnchor, test.want)
			}
		})
	}
}

func TestM5RangeJournalPublishesAfterCalendarRecovery(t *testing.T) {
	j, input, anchor := m5JournalFixture(t)
	anchor = anchor.Add(15 * time.Minute)
	for i := range input.bars {
		input.bars[i].Begin = input.bars[i].Begin.Add(15 * time.Minute)
	}
	end := anchor.Add(35 * time.Minute)
	day := behaviorMidnight(anchor)
	now := anchor.Add(time.Minute)
	j.schedule.ObservedAt, j.schedule.ReceivedAt = anchor.Add(-6*time.Minute), anchor.Add(-6*time.Minute)
	j.schedule.ValidUntil = end
	j.clock = func() time.Time { return now }
	input.lastBegin, input.observedAt = anchor.Add(-m5RangeStep), now
	if err := j.ingest(input); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(j.directory(day, input.ticker), "1100.phase")
	publication, err := os.ReadFile(path)
	var row m5RangePublication
	if err != nil || json.Unmarshal(publication, &row) != nil || row.Schema != m5RangePhaseSchema ||
		!row.Anchor.Equal(anchor) || row.PhaseUntil == nil || !row.PhaseUntil.Equal(end) || len(row.Targets) != 7 ||
		!row.lastTarget().Equal(end) || !row.CapturedAt.Before(row.Targets[0].At) {
		t.Fatalf("wrong shortened publication: %+v, %v", row, err)
	}
	before, err := j.daily(day, now, []Stock{{Ticker: input.ticker}})
	if err != nil || before.Publications != 1 || before.Pending != 1 || before.ShortWindows != 1 || before.Observed != 0 {
		t.Fatalf("future targets were scored: %+v, %v", before, err)
	}
	now = now.Add(m5RangeStep)
	input.lastBegin, input.observedAt = input.lastBegin.Add(m5RangeStep), now
	if err := j.ingest(input); err != nil {
		t.Fatal(err)
	}
	again, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(again, publication) {
		t.Fatal("later M5 replaced the hourly publication", err)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 2 || entries[0].Name() != "1100.phase" || entries[1].Name() != "1100.phase.progress" {
		t.Fatal("expected one publication and its interim result", entries, err)
	}
	restarted := newM5RangeJournal(j.root, j.model, j.ai, j.schedule)
	restarted.clock = j.clock
	stocks := []Stock{{Ticker: input.ticker}}
	now = end.Add(m5RangeCloseDelay)
	windows, _ := restarted.missingOutcomeWindows(context.Background(), now, stocks, m5RangeRecentDays)
	if len(windows) != 1 || !windows[0].through.Equal(end) {
		t.Fatal("recovery requested closes past the publication", windows)
	}
	input.lastBegin, input.observedAt = end.Add(-m5RangeStep), now
	if err := restarted.settle(input, day); err != nil {
		t.Fatal(err)
	}
	d := &dashboard{m5RangeJournal: restarted, stocks: stocks}
	w := httptest.NewRecorder()
	d.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/research/m5-range?day="+day.Format(time.DateOnly)+"&ticker="+input.ticker, nil))
	var got m5RangeDailyReport
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Publications != 1 ||
		got.Observed != 1 || got.ShortWindows != 1 || got.Pending != 0 || len(got.Scores) != 0 || len(got.HorizonScores) != 12 {
		t.Fatal(w.Code, w.Body.String())
	}
	for i, score := range got.HorizonScores {
		want := 0
		if i < len(row.Targets) {
			want = 1
		}
		if score.Observed != want {
			t.Fatalf("wrong coverage at %d minutes: %d, want %d", score.Minutes, score.Observed, want)
		}
	}
}

func TestM5RangeJournalForecastBrowser(t *testing.T) {
	driver, output := os.Getenv("TRADERTIP_M5_BROWSER_SCRIPT"), os.Getenv("TRADERTIP_M5_BROWSER_OUTPUT")
	if driver == "" || output == "" {
		t.Skip("requires the explicit M5 browser driver")
	}
	j, input, anchor := m5JournalFixture(t)
	if err := j.ingest(input); err != nil {
		t.Fatal(err)
	}
	now := anchor.Add(time.Hour + time.Minute)
	j.clock = func() time.Time { return now }
	j.schedule.ValidUntil = anchor.Add(90 * time.Minute)
	input.lastBegin, input.observedAt = input.bars[len(input.bars)-1].Begin, now
	if err := j.ingest(input); err != nil {
		t.Fatal(err)
	}
	d := &dashboard{preview: true, m5RangeJournal: j, ai: j.ai, stocks: []Stock{{Ticker: "FESH"}, {Ticker: "ROSN"}, {Ticker: "SBER"}}}
	server := httptest.NewServer(d.handler())
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", driver, server.URL, output)
	if log, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("browser M5 journal: %v\n%s", err, log)
	}
}

func TestM5RangeJournalProgressBrowser(t *testing.T) {
	driver, output := os.Getenv("TRADERTIP_M5_PROGRESS_BROWSER_SCRIPT"), os.Getenv("TRADERTIP_M5_PROGRESS_BROWSER_OUTPUT")
	if driver == "" || output == "" {
		t.Skip("requires the explicit M5 progress browser driver")
	}
	j, input, anchor := m5JournalFixture(t)
	if err := j.ingest(input); err != nil {
		t.Fatal(err)
	}
	now := anchor.Add(6 * time.Minute)
	j.clock = func() time.Time { return now }
	input.lastBegin, input.observedAt = anchor, now
	if err := j.ingest(input); err != nil {
		t.Fatal(err)
	}
	d := &dashboard{preview: true, m5RangeJournal: j, ai: j.ai, stocks: []Stock{{Ticker: "FESH"}}}
	server := httptest.NewServer(d.handler())
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", driver, server.URL, output)
	if log, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("browser M5 progress: %v\n%s", err, log)
	}
}

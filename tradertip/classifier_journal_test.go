package main

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/candlevolume"
	"tradertip/internal/moex"
)

func classifierJournalFixture(t *testing.T) (*m5RangeJournal, *classifierJournal, m5RangeInput, time.Time) {
	t.Helper()
	m5, input, anchor := m5JournalFixture(t)
	bar, ok := m5RangeBars(input, anchor.Add(-m5RangeStep), 1)
	if !ok {
		t.Fatal("fixture lacks the reference candle")
	}
	observation := aistrat.ClassifierResearchObservation{ReferenceSHA256: strings.Repeat("d", 64),
		CandidateSHA256: strings.Repeat("e", 64), FeatureSHA256: strings.Repeat("f", 64),
		ObservedAt: input.observedAt, Bar: bar[0].Bar,
		Reference: aistrat.ClassifierResearchSignal{BarClosedAt: anchor, Action: "SELL", Score: .8},
		Candidate: aistrat.ClassifierResearchSignal{BarClosedAt: anchor, Action: "BUY", Score: .75}}
	j := &classifierJournal{root: filepath.Join(m5.root, "classifier"), candidateID: observation.CandidateSHA256,
		clock: m5.clock, phaseIDs: m5.phaseIDs, observe: func(string, time.Time) (aistrat.ClassifierResearchObservation, bool) {
			return observation, true
		}}
	m5.classifier = j
	return m5, j, input, anchor
}

func TestClassifierJournalSettlesPairedSignalsAfterRestart(t *testing.T) {
	m5, j, input, anchor := classifierJournalFixture(t)
	now := input.observedAt
	j.clock = func() time.Time { return now }
	day := behaviorMidnight(anchor)
	path := filepath.Join(j.directory(day, input.ticker), "1100.json")
	stop := m5.start(context.Background())
	m5.queue <- []m5RangeInput{input}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	stop()
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var published classifierPublication
	if json.Unmarshal(original, &published) != nil || !published.CapturedAt.Before(anchor.Add(m5RangeStep)) || !j.valid(published, day, now) {
		t.Fatal("lost model pair or publication clock", published)
	}
	d := &dashboard{m5RangeJournal: m5, stocks: []Stock{{Ticker: input.ticker}, {Ticker: "SBER"}}}
	get := func(path string, code int) classifierDailyReport {
		t.Helper()
		w := httptest.NewRecorder()
		d.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		var result classifierDailyReport
		if w.Code != code || code == 200 && json.Unmarshal(w.Body.Bytes(), &result) != nil {
			t.Fatalf("classifier journal HTTP %d %s", w.Code, w.Body.String())
		}
		return result
	}
	address := "/api/research/classifier?day=" + day.Format(time.DateOnly)
	if r := get(address, 200); r.Pending != 1 || r.Settled != 0 || r.Recorded != 1 {
		t.Fatal("future price entered scores", r)
	}
	now = anchor.Add(time.Hour + time.Minute)
	restarted := *j
	m5.classifier = &restarted
	if r := get(address, 200); r.Missing != 1 || r.Settled != 0 {
		t.Fatal("restarting created a closing result", r)
	}
	input.lastBegin, input.observedAt, input.receipt = input.bars[len(input.bars)-1].Begin, now, strings.Repeat("a", 64)
	if _, err := restarted.ingest(input); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(original, after) {
		t.Fatal("captured signals were replaced", err)
	}
	r := get(address+"&ticker="+input.ticker, 200)
	relative := 100 * (input.bars[len(input.bars)-1].Close/published.Observation.Bar.Close - 1)
	if r.Recorded != 1 || r.Settled != 1 || r.Missing != 0 || r.Scores.Candidate.PositiveAfterCost != 1 ||
		r.Scores.Reference.PositiveAfterCost != 0 || r.ByReference[published.Observation.ReferenceSHA256] == nil ||
		r.Scores.Candidate.MeanAfterCostPct == nil || math.Abs(*r.Scores.Candidate.MeanAfterCostPct-(relative-.3)) > 1e-12 ||
		r.Scores.Reference.MeanAfterCostPct == nil || math.Abs(*r.Scores.Reference.MeanAfterCostPct-(-relative-.3)) > 1e-12 {
		t.Fatalf("incorrect paired markout: %+v", r)
	}
	if r := get(address+"&ticker=SBER", 200); r.Status != "excluded" {
		t.Fatal("reserved ticker entered the journal", r)
	}
	if err := os.WriteFile(path+".outcome", []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	get(address, http.StatusServiceUnavailable)
}

func TestM5CloseRecoveryScoresClassifierWithoutRangePublication(t *testing.T) {
	m5, j, input, anchor := classifierJournalFixture(t)
	if pending, err := j.ingest(input); err != nil || pending != nil {
		t.Fatal("classifier publication did not complete", err)
	}
	day := behaviorMidnight(anchor)
	end := anchor.Add(classifierHorizon)
	now := end.Add(m5RangeCloseDelay)
	m5.clock = func() time.Time { return now }
	j.clock = m5.clock
	j.observe = func(string, time.Time) (aistrat.ClassifierResearchObservation, bool) {
		t.Fatal("post-close scoring recalculated an already recorded signal")
		return aistrat.ClassifierResearchObservation{}, false
	}
	reads := 0
	m5.closeRecovery = &m5RangeCloseRecovery{
		stocks:     []Stock{{Ticker: input.ticker}},
		marketOpen: func(time.Time) bool { return false },
		source: m5CloseFixtureSource{read: func(_ context.Context, ticker string, minutes int, from, through time.Time) (candlevolume.Batch, error) {
			reads++
			if ticker != input.ticker || minutes != 5 || !from.Equal(anchor.Add(-m5RangeStep)) || !through.Equal(end) {
				t.Fatalf("incorrect classifier-only window: %s %d %s %s", ticker, minutes, from, through)
			}
			return candlevolume.Batch{Schema: "sandbox-candle-volume-batch-v1", Environment: "SANDBOX", ObservedAt: now,
				ReceiptID: strings.Repeat("a", 64), CodeID: strings.Repeat("b", 64), PolicyID: strings.Repeat("c", 64),
				Candles: input.bars[m5RangeLookback-1:]}, nil
		}},
	}
	m5.recoverClosedOutcomes(context.Background())
	report, err := j.daily(day, now, []string{input.ticker})
	if err != nil || reads != 1 || report.Settled != 1 || report.Scores.Reference.Sell != 1 || report.Scores.Candidate.Buy != 1 {
		t.Fatalf("classifier-only target was not scored: %d requests, %+v, %v", reads, report, err)
	}
}

func TestClassifierJournalRescoresCorrectedCloseAtItsObservationTime(t *testing.T) {
	m5, journal, input, anchor := classifierJournalFixture(t)
	if _, err := journal.ingest(input); err != nil {
		t.Fatal(err)
	}
	day := behaviorMidnight(anchor)
	target := anchor.Add(classifierHorizon)
	start := target.Add(time.Minute)
	input.lastBegin = target.Add(-m5RangeStep)
	input.observedAt = start
	journal.clock = func() time.Time { return input.observedAt }
	path := filepath.Join(journal.directory(day, input.ticker), "1100.json")
	if err := journal.settle(input, day); err != nil {
		t.Fatal(err)
	}
	first, err := os.ReadFile(path + ".outcome")
	if err != nil {
		t.Fatal(err)
	}
	end := &input.bars[len(input.bars)-1]
	originalClose := end.Close
	end.Close -= .05
	revisedClose := end.Close
	corrected := start.Add(time.Minute)
	input.observedAt, input.receipt = corrected, strings.Repeat("c", 64)
	if err := journal.settle(input, day); err != nil {
		t.Fatal(err)
	}
	d := &dashboard{m5RangeJournal: m5, stocks: []Stock{{Ticker: input.ticker}}}
	before := d.classifierForChart(input.ticker, day, start, corrected)
	after := d.classifierForChart(input.ticker, day, corrected, corrected)
	if before == nil || before.Outcome == nil || after == nil || after.Outcome == nil {
		t.Fatalf("missing classifier outcomes: before=%+v after=%+v", before, after)
	}
	if before.Outcome.TargetClose != originalClose || before.Outcome.TargetRevised ||
		after.Outcome.TargetClose != revisedClose || !after.Outcome.TargetRevised ||
		after.Outcome.ObservedAt == nil || !after.Outcome.ObservedAt.Equal(corrected) {
		t.Fatalf("correction leaked into the past or was ignored: before=%+v after=%+v", before.Outcome, after.Outcome)
	}
	if old, err := os.ReadFile(path + ".outcome"); err != nil || !bytes.Equal(first, old) {
		t.Fatal("correction replaced the original outcome", err)
	}
	w := httptest.NewRecorder()
	d.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/research/classifier?ticker="+input.ticker+"&day="+day.Format(time.DateOnly), nil))
	var report classifierDailyReport
	bars, ok := m5RangeBars(input, anchor.Add(-m5RangeStep), 1)
	if !ok {
		t.Fatal("fixture lacks its opening price")
	}
	want := 100*(revisedClose/bars[0].Bar.Close-1) - .30
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &report) != nil || report.Settled != 1 || report.CorrectedCloses != 1 ||
		report.Scores.Candidate.MeanAfterCostPct == nil || math.Abs(*report.Scores.Candidate.MeanAfterCostPct-want) > 1e-12 {
		t.Fatalf("daily score did not use the corrected close: %d %s", w.Code, w.Body.String())
	}

	restarted := *journal
	duplicates := input
	duplicates.observedAt, duplicates.receipt = corrected.Add(time.Minute), strings.Repeat("d", 64)
	if err := restarted.settle(duplicates, day); err != nil {
		t.Fatal(err)
	}
	older := input
	older.observedAt, older.receipt = start, strings.Repeat("e", 64)
	end.Close = originalClose
	if err := restarted.settle(older, day); err != nil {
		t.Fatal(err)
	}
	m5.classifier = &restarted
	replayed := d.classifierForChart(input.ticker, day, duplicates.observedAt, duplicates.observedAt)
	if replayed.Outcome.TargetClose != revisedClose || !replayed.Outcome.ObservedAt.Equal(corrected) {
		t.Fatalf("duplicate or older data replaced the correction after restart: %+v", replayed.Outcome)
	}

	revisedAnchorAt := corrected.Add(2 * time.Minute)
	input.observedAt, input.receipt = revisedAnchorAt, strings.Repeat("f", 64)
	for i := range input.bars {
		if input.bars[i].Begin.Equal(anchor.Add(-m5RangeStep)) {
			input.bars[i].High += .1
			break
		}
	}
	if err := restarted.settle(input, day); err != nil {
		t.Fatal(err)
	}
	invalidated := d.classifierForChart(input.ticker, day, revisedAnchorAt, revisedAnchorAt)
	if invalidated.Outcome.Status != "revised" || invalidated.Outcome.CandidateNetPct != nil {
		t.Fatalf("edited anchor remained in the forecast's score: %+v", invalidated.Outcome)
	}
	if err := os.WriteFile(path+".revisions", []byte(`[{}]`), 0600); err != nil {
		t.Fatal(err)
	}
	if damaged := d.classifierForChart(input.ticker, day, revisedAnchorAt, revisedAnchorAt); damaged.Outcome.Status != "unavailable" {
		t.Fatalf("malformed revision history restored a stale score: %+v", damaged.Outcome)
	}
}

func TestClassifierArchiveChartUsesPublicationAndOutcomeClocks(t *testing.T) {
	d, day, _ := independentAI2Fixture(t)
	m5, journal, _, _ := classifierJournalFixture(t)
	d.m5RangeJournal = m5
	journal.clock = time.Now
	const ticker = "FESH"
	write := func(hour int, action string) string {
		t.Helper()
		anchor := day.Add(time.Duration(hour) * time.Hour).UTC()
		id := strings.Repeat("a", 64)
		bar := aistrat.Bar{Time: anchor.Add(-m5RangeStep), DurationMinutes: 5, Open: 100, High: 101, Low: 99, Close: 100, Volume: 50}
		row := classifierPublication{Schema: classifierPublicationSchema, Ticker: ticker, Anchor: anchor,
			MarketReceipt: id, CalendarID: id, RecordID: id, AnchorSHA256: m5RangeInputID([]aistrat.BarRecord{{Ticker: ticker, Bar: bar}}),
			MarketObservedAt: anchor.Add(time.Minute), CapturedAt: anchor.Add(90 * time.Second),
			Observation: aistrat.ClassifierResearchObservation{
				ReferenceSHA256: id, CandidateSHA256: journal.candidateID, FeatureSHA256: id, Bar: bar, ObservedAt: anchor.Add(time.Minute),
				Reference: aistrat.ClassifierResearchSignal{BarClosedAt: anchor, Action: "HOLD", Score: .8},
				Candidate: aistrat.ClassifierResearchSignal{BarClosedAt: anchor, Action: action, Score: .75},
			}}
		path := filepath.Join(journal.directory(day, ticker), anchor.In(day.Location()).Format("1504")+".json")
		writeRangeTestJSON(t, path, row)
		return path
	}
	first := write(11, "BUY")
	second := write(13, "SELL")
	outcome := day.Add(12*time.Hour + 90*time.Second)
	raw, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}
	settled := classifierOutcome{Schema: classifierOutcomeSchema, PublicationSHA256: adaptiveSourceHash(raw),
		MarketReceipt: strings.Repeat("a", 64), TargetClose: 102, ObservedAt: outcome}
	writeRangeTestJSON(t, first+".outcome", settled)
	get := func(path string, target any) {
		t.Helper()
		w := httptest.NewRecorder()
		d.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), target) != nil {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
	}
	date := day.Format(time.DateOnly)
	point := func(clock string) *classifierChartObservation {
		t.Helper()
		var result aiForecastAtResp
		get("/api/ai-strategy/forecast-at?ticker=FESH&day="+date+"&t="+clock, &result)
		return result.ClassifierArchive
	}
	if before := point("11:01"); before == nil || before.Status != "no_publication" || before.Publication != nil {
		t.Fatalf("archive exposed a signal before its recorded time: %+v", before)
	}
	if waiting := point("11:02"); waiting == nil || waiting.Publication == nil || waiting.Publication.Candidate.Action != "BUY" ||
		waiting.Outcome == nil || waiting.Outcome.Status != "pending" || waiting.Outcome.TargetClose != 0 {
		t.Fatalf("pending signal or result differed: %+v", waiting)
	}
	if unconfirmed := point("12:01"); unconfirmed == nil || unconfirmed.Outcome == nil ||
		unconfirmed.Outcome.Status != "close_unavailable" || unconfirmed.Outcome.CandidateNetPct != nil {
		t.Fatalf("outcome was shown before its observation: %+v", unconfirmed)
	}
	seen := point("12:02")
	if seen == nil || seen.Outcome == nil || seen.Outcome.CandidateNetPct == nil || math.Abs(*seen.Outcome.CandidateNetPct-1.7) > 1e-12 ||
		seen.Outcome.ReferenceNetPct != nil || seen.Outcome.TargetClose != 102 {
		t.Fatalf("incorrect historical markout or HOLD score: %+v", seen)
	}
	getSecond := func(view *classifierChartObservation) {
		t.Helper()
		if view == nil || view.Publication == nil || view.Publication.Candidate.Action != "SELL" ||
			view.Publication.CapturedAt.In(day.Location()).Format("15:04:05") != "13:01:30" {
			t.Fatalf("latest archived signal did not reach the chart: %+v", view)
		}
	}
	getSecond(point("13:02"))
	raw, err = os.ReadFile(second)
	if err != nil {
		t.Fatal(err)
	}
	late := classifierOutcome{Schema: classifierOutcomeSchema, PublicationSHA256: adaptiveSourceHash(raw),
		MarketReceipt: strings.Repeat("b", 64), TargetClose: 98, ObservedAt: day.AddDate(0, 0, 1).Add(11 * time.Minute)}
	writeRangeTestJSON(t, second+".outcome", late)
	if historical := point("23:59"); historical.Outcome.Status != "close_unavailable" || historical.Outcome.CandidateNetPct != nil ||
		historical.Outcome.ObservedAt != nil {
		t.Fatalf("later confirmation leaked into the selected historical time: %+v", historical)
	}
	checkDaily := func(view *classifierChartObservation) {
		t.Helper()
		getSecond(view)
		if view.Outcome == nil || view.Outcome.Status != "observed" || view.Outcome.TargetClose != 98 ||
			view.Outcome.ObservedAt == nil || !view.Outcome.ObservedAt.Equal(late.ObservedAt) ||
			view.Outcome.CandidateNetPct == nil || math.Abs(*view.Outcome.CandidateNetPct-1.7) > 1e-12 {
			t.Fatalf("the day archive omitted the late confirmed close: %+v", view.Outcome)
		}
	}
	var forecast aiForecastAtResp
	get("/api/ai-strategy/forecast-at?ticker=FESH&day="+date, &forecast)
	checkDaily(forecast.ClassifierArchive)
	var report struct{ ClassifierArchive *classifierChartObservation }
	get("/api/ai-strategy?view=report&ticker=FESH&day="+date, &report)
	checkDaily(report.ClassifierArchive)
	var batch struct{ Forecasts map[string]aiTickerForecast }
	batchURL := "/api/ai-strategy/forecasts?tickers=FESH&day=" + date
	get(batchURL+"&detail=FESH", &batch)
	checkDaily(batch.Forecasts[ticker].ClassifierArchive)
	get(batchURL, &batch)
	if batch.Forecasts[ticker].ClassifierArchive != nil {
		t.Fatal("full market poll loaded an archive")
	}
	settled.TargetClose, settled.Issue = 0, "anchor_corrected"
	writeRangeTestJSON(t, first+".outcome", settled)
	if revised := point("12:02"); revised == nil || revised.Outcome == nil || revised.Outcome.Status != "revised" ||
		revised.Outcome.CandidateNetPct != nil {
		t.Fatalf("revised source was scored: %+v", revised)
	}
	writeRangeTestJSON(t, second, struct{}{})
	if failed := point("13:02"); failed == nil || failed.Status != "unavailable" || failed.Publication != nil {
		t.Fatalf("damaged archive supplied an observation: %+v", failed)
	}
}

func TestClassifierJournalRejectsLateOrInconsistentInput(t *testing.T) {
	t.Run("late sync", func(t *testing.T) {
		_, j, input, anchor := classifierJournalFixture(t)
		stamps := []time.Time{input.observedAt, anchor.Add(m5RangeStep)}
		j.clock = func() time.Time { stamp := stamps[0]; stamps = stamps[1:]; return stamp }
		if _, err := j.ingest(input); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(j.directory(anchor, input.ticker), "1100.json")); !os.IsNotExist(err) {
			t.Fatal("late signal became a prospective comparison", err)
		}
	})
	t.Run("different source", func(t *testing.T) {
		_, j, input, anchor := classifierJournalFixture(t)
		input.bars = append([]moex.Candle(nil), input.bars...)
		input.bars[m5RangeLookback-1].Volume++
		if _, err := j.ingest(input); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(j.directory(anchor, input.ticker), "1100.json")); !os.IsNotExist(err) {
			t.Fatal("disagreeing observations supplied classifier scores", err)
		}
	})
	t.Run("corrected source", func(t *testing.T) {
		_, j, input, anchor := classifierJournalFixture(t)
		now := input.observedAt
		j.clock = func() time.Time { return now }
		if _, err := j.ingest(input); err != nil {
			t.Fatal(err)
		}
		input.bars = append([]moex.Candle(nil), input.bars...)
		input.bars[m5RangeLookback-1].Volume++
		now = anchor.Add(time.Hour + time.Minute)
		input.observedAt, input.lastBegin = now, input.bars[len(input.bars)-1].Begin
		if _, err := j.ingest(input); err != nil {
			t.Fatal(err)
		}
		got, err := j.daily(behaviorMidnight(anchor), now, []string{input.ticker})
		if err != nil || got.Recorded != 1 || got.Revised != 1 || got.Settled != 0 {
			t.Fatal("corrected candle was treated like the original", got, err)
		}
	})
}

func TestClassifierJournalWaitsForConfirmedSchedule(t *testing.T) {
	for _, test := range []struct {
		name  string
		delay time.Duration
	}{
		{"schedule arrives before next close", 2 * time.Minute},
		{"schedule arrives at next close", m5RangeStep},
	} {
		t.Run(test.name, func(t *testing.T) {
			m5, journal, input, anchor := classifierJournalFixture(t)
			now := input.observedAt
			journal.clock = func() time.Time { return now }
			m5.schedule.ReceivedAt = anchor.Add(test.delay)
			observe := journal.observe
			reads := 0
			journal.observe = func(ticker string, at time.Time) (aistrat.ClassifierResearchObservation, bool) {
				reads++
				return observe(ticker, at)
			}
			path := filepath.Join(journal.directory(anchor, input.ticker), "1100.json")
			pending, err := journal.ingest(input)
			if pending == nil || err != nil || reads != 0 {
				t.Fatalf("verified candle did not wait for schedule: pending=%+v, reads=%d, err=%v", pending, reads, err)
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatal("publication preceded confirmation", err)
			}
			now = m5.schedule.ReceivedAt
			if waiting, err := journal.capture(*pending, now); waiting || err != nil {
				t.Fatal("capture should have finished or expired", waiting, err)
			}
			if test.delay == m5RangeStep {
				if _, err := os.Stat(path); !os.IsNotExist(err) || reads != 0 {
					t.Fatal("expired capture inspected the model or published", reads, err)
				}
				return
			}
			raw, err := os.ReadFile(path)
			var row classifierPublication
			phase := m5.confirmedPhase(input.ticker, input.lastBegin, anchor.Add(classifierHorizon), now)
			if err != nil || json.Unmarshal(raw, &row) != nil || !journal.valid(row, behaviorMidnight(anchor), now) ||
				row.MarketReceipt != input.receipt || !row.MarketObservedAt.Equal(input.observedAt) || !row.CapturedAt.Equal(now) ||
				!phase.Allowed || row.CalendarID != phase.CalendarID || row.RecordID != phase.RecordID {
				t.Fatalf("invalid delayed publication: %+v, err=%v", row, err)
			}
			if waiting, err := journal.capture(*pending, now.Add(time.Second)); waiting || err != nil || reads != 1 {
				t.Fatal("retry revisited a published recommendation", waiting, reads, err)
			}
			if after, err := os.ReadFile(path); err != nil || !bytes.Equal(raw, after) {
				t.Fatal("retry rewrote a publication", err)
			}
		})
	}
}

func TestClassifierJournalIsolatesPriorDateSettlementError(t *testing.T) {
	_, journal, input, anchor := classifierJournalFixture(t)
	now := input.observedAt
	journal.clock = func() time.Time { return now }
	if pending, err := journal.ingest(input); pending != nil || err != nil {
		t.Fatal("fixture publication failed", pending, err)
	}
	day := behaviorMidnight(anchor)
	corruptDay := day.AddDate(0, 0, -2)
	corrupt := filepath.Join(journal.directory(corruptDay, input.ticker), "1100.json")
	writeRangeTestJSON(t, corrupt, struct{}{})
	anchor = anchor.Add(classifierHorizon)
	now = anchor.Add(time.Minute)
	input.lastBegin, input.observedAt = anchor.Add(-m5RangeStep), now
	input.receipt = strings.Repeat("c", 64)
	bars, ok := m5RangeBars(input, input.lastBegin, 1)
	if !ok {
		t.Fatal("fixture lacks the next hourly candle")
	}
	observe := journal.observe
	journal.observe = func(ticker string, at time.Time) (aistrat.ClassifierResearchObservation, bool) {
		observation, ok := observe(ticker, at)
		observation.Bar, observation.ObservedAt = bars[0].Bar, now
		observation.Reference.BarClosedAt, observation.Candidate.BarClosedAt = anchor, anchor
		return observation, ok
	}
	pending, err := journal.ingest(input)
	if pending != nil || err == nil || !strings.Contains(err.Error(), "invalid recorded classifier comparison") {
		t.Fatal("corrupt date was not reported", pending, err)
	}
	if report, err := journal.daily(day, now, []string{input.ticker}); err != nil || report.Recorded != 2 || report.Settled != 1 || report.Pending != 1 {
		t.Fatalf("corrupt date blocked current publication or settlement: %+v, err=%v", report, err)
	}
	if _, err := journal.daily(corruptDay, now, []string{input.ticker}); err == nil {
		t.Fatal("corrupt archive was treated as valid")
	}
}

func TestClassifierJournalRetriesWaitingRecommendationBeforeNextClose(t *testing.T) {
	for _, test := range []struct {
		name    string
		delay   time.Duration
		publish bool
	}{
		{"recommendation arrives within the capture window", 2 * time.Minute, true},
		{"closing the next candle ends capture", 5 * time.Minute, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			m5, journal, input, anchor := classifierJournalFixture(t)
			var at atomic.Int64
			at.Store(input.observedAt.UnixNano())
			clock := func() time.Time { return time.Unix(0, at.Load()).UTC() }
			m5.clock, journal.clock = clock, clock
			observe := journal.observe
			observed := make(chan time.Time, 4)
			journal.observe = func(ticker string, now time.Time) (aistrat.ClassifierResearchObservation, bool) {
				observed <- now
				if now.Equal(input.observedAt) {
					return aistrat.ClassifierResearchObservation{}, false
				}
				result, ok := observe(ticker, now)
				result.ObservedAt = now
				return result, ok
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			done := make(chan struct{})
			retry := make(chan time.Time)
			go func() {
				defer close(done)
				m5.run(ctx, retry)
			}()
			defer func() { cancel(); <-done }()
			m5.queue <- []m5RangeInput{input}
			select {
			case first := <-observed:
				if !first.Equal(input.observedAt) {
					t.Fatalf("first comparison occurred at %v", first)
				}
			case <-ctx.Done():
				t.Fatal("verified candle never reached the classifier")
			}
			path := filepath.Join(journal.directory(anchor, input.ticker), "1100.json")
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatal("missing recommendation produced an early publication", err)
			}
			later := anchor.Add(test.delay)
			at.Store(later.UnixNano())
			// The second unbuffered tick waits for the first retry to finish.
			for range [2]struct{}{} {
				select {
				case retry <- later:
				case <-ctx.Done():
					t.Fatal("retry worker did not finish")
				}
			}
			raw, err := os.ReadFile(path)
			if !test.publish {
				if !os.IsNotExist(err) || len(observed) != 0 {
					t.Fatal("expired work inspected a recommendation or created a comparison", err)
				}
				return
			}
			var row classifierPublication
			if err != nil || json.Unmarshal(raw, &row) != nil || row.MarketReceipt != input.receipt ||
				!row.MarketObservedAt.Equal(input.observedAt) || !row.CapturedAt.Equal(later) || !row.Observation.ObservedAt.Equal(later) ||
				!journal.valid(row, behaviorMidnight(anchor), later) || len(observed) != 1 {
				t.Fatalf("invalid delayed comparison: %+v %v", row, err)
			}
		})
	}
}

package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/ai2"
	"tradertip/internal/candlevolume"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
)

func writeRangeTestJSON(t *testing.T, path string, value any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
}

func rangeObservationFixture(t *testing.T) (*dashboard, time.Time, ai2RangePublication, string) {
	t.Helper()
	d, day, _ := independentAI2Fixture(t)
	dir, err := filepath.EvalSymlinks(filepath.Dir(d.ai2.path))
	if err != nil {
		t.Fatal(err)
	}
	d.ai2.chartResearch = NewAI2(filepath.Join(dir, "predictions.sandbox.json"), 0)
	root := filepath.Join(dir, "predictions.sandbox.range")
	at := day.Add(13 * time.Hour)
	id := strings.Repeat("a", 64)
	row := ai2RangePublication{
		Schema: "ai2-sandbox-range-observation-v1", Scope: "research_only", Ticker: "FESH",
		CandidateSHA256: id, SourceBodySHA256: strings.Repeat("b", 64), SourceBar: at.Add(-ai2RangeStep),
		AsOf: at, PublishedAt: at.Add(2 * time.Minute), TargetAt: at.Add(2 * ai2RangeStep),
		Anchor: 71, Center: 72, Scaled: [2]float64{71, 72}, Fixed: [2]float64{70, 73},
		Calendar: &ai2RangeCalendarEvidence{
			ai2RangePhase: ai2RangePhase{From: at.Add(-time.Hour), Until: at.Add(2 * ai2RangeStep), RecordID: strings.Repeat("c", 64)},
			CalendarID:    strings.Repeat("d", 64), CapturedAt: at, ValidUntil: at.Add(time.Hour),
		},
	}
	writeRangeTestJSON(t, filepath.Join(root, "status.json"), ai2RangeStatus{
		Schema: "ai2-sandbox-range-status-v1", CandidateSHA256: id, ObservedAt: at.Add(time.Minute),
		Tickers: []string{"FESH", "SBER"}, Issues: map[string]string{"SBER": "m15_input_unavailable"},
	})
	writeRangeTestJSON(t, filepath.Join(root, id, day.Format(time.DateOnly), "FESH", "1300.json"), row)
	path := filepath.Join(dir, "csv-sandbox-iss", "FESH.csv")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	writeRangeTestCandles(t, path, row, false, false)
	return d, day, row, path
}

func TestAI2RangeArchiveSurvivesSharedSandboxInput(t *testing.T) {
	d, day, row, _ := rangeObservationFixture(t)
	d.ai2 = newSandboxAI2(d.ai2.path, 0)
	observation := d.ai2RangeForChart(row.Ticker, day, row.PublishedAt, row.PublishedAt)
	if observation == nil || observation.Publication == nil || !observation.Publication.AsOf.Equal(row.AsOf) {
		t.Fatalf("shared Sandbox input lost its saved range: %+v", observation)
	}
}

func TestAI2RangeObservationRejectsCalendarOutsideTheForecast(t *testing.T) {
	_, day, row, _ := rangeObservationFixture(t)
	row.Calendar.Until = row.TargetAt.Add(-time.Minute)
	if row.valid(row.Ticker, row.CandidateSHA256, day.Format(time.DateOnly), "1300.json", row.PublishedAt) {
		t.Fatal("archived forecast accepted a target after phase end")
	}
	row.Calendar = nil
	if !row.valid(row.Ticker, row.CandidateSHA256, day.Format(time.DateOnly), "1300.json", row.PublishedAt) {
		t.Fatal("legacy forecast ceased to be readable")
	}
}

func writeRangeTestCandles(t *testing.T, path string, row ai2RangePublication, gap, corrected bool) {
	t.Helper()
	first := "71"
	if corrected {
		first = "70.5"
	}
	writeRangeTestM15(t, path, row, gap, [3]string{first, "71.5", "72.25"})
}

func writeRangeTestM15(t *testing.T, path string, row ai2RangePublication, gap bool, closes [3]string) {
	t.Helper()
	body := ai2.CSVHeader + "\n"
	for i, close := range closes {
		if i == 1 && gap {
			continue
		}
		at := row.SourceBar.Add(time.Duration(i) * ai2RangeStep).Format(time.RFC3339)
		body += fmt.Sprintf("%s,71,73,70,%s,20\n", at, close)
	}
	raw := fmt.Sprintf("%s%x\n%s", ai2.SandboxHistoryPrelude, sha256.Sum256([]byte(body)), body)
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestAI2RangeObservationClockAndOutcomes(t *testing.T) {
	d, day, row, path := rangeObservationFixture(t)
	at := row.PublishedAt.Add(time.Minute)
	now := row.TargetAt.Add(time.Minute)

	before := d.ai2RangeForChart("FESH", day, row.AsOf.Add(time.Minute), now)
	if before.State != "no_publication" || before.Publication != nil || before.FlatScaled != nil {
		t.Fatalf("forecast appeared before publication: %+v", before)
	}
	for symbol, state := range map[string]string{"SBER": "m15_input_unavailable", "LKOH": "range_not_calibrated"} {
		if observation := d.ai2RangeForChart(symbol, day, at, now); observation.State != state {
			t.Fatalf("%s: %+v", symbol, observation)
		}
	}
	if before := d.ai2RangeForChart("SBER", day, row.AsOf, now); before.State != "no_publication" {
		t.Fatalf("future status leaked: %+v", before)
	}
	pending := d.ai2RangeForChart("FESH", day, at, row.TargetAt.Add(-time.Second))
	if pending.State != "pending" || pending.Outcome != nil || pending.Publication == nil ||
		pending.FlatScaled == nil || *pending.FlatScaled != [2]float64{70, 71} {
		t.Fatalf("future close leaked: %+v", pending)
	}
	observed := d.ai2RangeForChart("FESH", day, at, now)
	if observed.State != "observed" || observed.Outcome == nil || observed.Outcome.Actual != 72.25 ||
		observed.Outcome.ScaledInside || !observed.Outcome.FixedInside ||
		observed.Outcome.FlatScaledInside == nil || *observed.Outcome.FlatScaledInside {
		t.Fatalf("unexpected outcome: %+v", observed)
	}
	writeRangeTestCandles(t, path, row, true, false)
	if got := d.ai2RangeForChart("FESH", day, at, now); got.State != "close_unavailable" || got.Outcome != nil {
		t.Fatalf("used a path with missing M15: %+v", got)
	}
	writeRangeTestCandles(t, path, row, false, true)
	if got := d.ai2RangeForChart("FESH", day, at, now); got.State != "source_close_corrected" || got.Outcome != nil {
		t.Fatalf("used a corrected source close: %+v", got)
	}
}

func TestAI2RangeObservationForecastEndpoint(t *testing.T) {
	d, day, row, _ := rangeObservationFixture(t)
	h := d.handler()
	read := func(path string, target any) {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if err := json.Unmarshal(w.Body.Bytes(), target); err != nil || w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s (%v)", path, w.Code, w.Body.String(), err)
		}
	}
	assertPublication := func(got *ai2RangeObservation) {
		t.Helper()
		if got == nil || got.State != "observed" || got.Publication == nil ||
			!got.Publication.PublishedAt.Equal(row.PublishedAt) || !got.Publication.TargetAt.Equal(row.TargetAt) ||
			got.Publication.Scaled != row.Scaled {
			t.Fatalf("range publication changed: %+v", got)
		}
	}
	dayKey := day.Format(time.DateOnly)
	for _, clock := range []string{"13:01", "13:04", "13:22"} {
		var got aiForecastAtResp
		read("/api/ai-strategy/forecast-at?ticker=FESH&day="+dayKey+"&t="+clock, &got)
		if got.RangeObservation == nil || len(got.Bars) != 2 {
			t.Fatalf("%s: range status or price bars missing: %+v", clock, got)
		}
		if clock == "13:01" {
			if got.RangeObservation.State != "no_publication" || got.RangeObservation.Publication != nil {
				t.Fatalf("publication appeared early: %+v", got.RangeObservation)
			}
		} else {
			assertPublication(got.RangeObservation)
		}
	}
	var report aiTickerForecast
	read("/api/ai-strategy?view=report&ticker=FESH&day="+dayKey, &report)
	assertPublication(report.RangeObservation)
	var market struct {
		Forecasts map[string]aiTickerForecast
	}
	read("/api/ai-strategy/forecasts?tickers=FESH&detail=FESH&day="+dayKey, &market)
	assertPublication(market.Forecasts["FESH"].RangeObservation)
	read("/api/ai-strategy/forecasts?tickers=FESH&day="+dayKey, &market)
	if market.Forecasts["FESH"].RangeObservation != nil {
		t.Fatal("bulk market update unexpectedly reads the range archive")
	}

	// A new publisher result can arrive after the last price bar of the chart.
	late := row
	late.SourceBar = row.AsOf
	late.AsOf = row.AsOf.Add(ai2RangeStep)
	late.PublishedAt = late.AsOf.Add(2 * time.Minute)
	late.TargetAt = late.AsOf.Add(2 * ai2RangeStep)
	late.Anchor = 71.5
	late.Calendar = nil
	root := d.ai2RangeRoot()
	writeRangeTestJSON(t, filepath.Join(root, late.CandidateSHA256, dayKey, "FESH", "1315.json"), late)
	checkAt := late.TargetAt.Add(time.Minute)
	writeRangeTestJSON(t, filepath.Join(root, "status.json"), ai2RangeStatus{
		Schema: "ai2-sandbox-range-status-v1", CandidateSHA256: late.CandidateSHA256,
		ObservedAt: checkAt, Issues: map[string]string{"FESH": "forecast_range_no_remaining_time"},
	})

	for _, tc := range []struct {
		name, route string
	}{
		{"forecast", "/api/ai-strategy/forecast-at?ticker=FESH&day=" + dayKey},
		{"module", "/api/ai-strategy?view=report&ticker=FESH&day=" + dayKey},
		{"expanded market row", "/api/ai-strategy/forecasts?tickers=FESH&detail=FESH&day=" + dayKey},
	} {
		var view struct {
			RangeObservation *ai2RangeObservation
			Forecasts        map[string]aiTickerForecast
		}
		read(tc.route, &view)
		observation := view.RangeObservation
		if view.Forecasts != nil {
			observation = view.Forecasts["FESH"].RangeObservation
		}
		if observation == nil || observation.Publication == nil ||
			!observation.Publication.PublishedAt.Equal(late.PublishedAt) ||
			observation.State != "close_unavailable" ||
			observation.PublicationIssue != "forecast_range_no_remaining_time" ||
			observation.CheckedAt == nil || !observation.CheckedAt.Equal(checkAt) {
			t.Fatalf("%s missed the latest publication or the later publisher status: %+v", tc.name, observation)
		}
	}
	var earlier aiForecastAtResp
	read("/api/ai-strategy/forecast-at?ticker=FESH&day="+dayKey+"&t=13:12", &earlier)
	assertPublication(earlier.RangeObservation)
	if earlier.At != "13:12" || earlier.RangeObservation.PublicationIssue != "" {
		t.Fatalf("selected point inherited a later publisher status: %+v", earlier)
	}
}

func TestAI2RangeOutcomeMatchesChartClosesOnEverySurface(t *testing.T) {
	for _, tc := range []struct {
		name, state    string
		source, target float64
	}{
		{name: "source differs", source: 70.5, target: 72.25, state: forecastSourceCloseConflict},
		{name: "target differs", source: 71, target: 72.5, state: forecastOutcomeCloseConflict},
		{name: "closes agree", source: 71, target: 72.25, state: "observed"},
		{name: "adjacent encodings agree", source: math.Nextafter(71, 0), target: math.Nextafter(72.25, math.Inf(1)), state: "observed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, day, row, _ := rangeObservationFixture(t)
			d.SetHistoryClient(selectedHistorySource(func(_ context.Context, ticker string, interval int, from, _ time.Time) ([]moex.Candle, error) {
				if ticker != row.Ticker || interval != 5 || !from.Equal(day) {
					return nil, nil
				}
				return []moex.Candle{
					{Begin: row.AsOf.Add(-5 * time.Minute), Open: 71, High: 72, Low: 70, Close: tc.source, Volume: 100},
					{Begin: row.TargetAt.Add(-5 * time.Minute), Open: 72, High: 73, Low: 71, Close: tc.target, Volume: 100},
				}, nil
			}))
			dayKey := day.Format(time.DateOnly)
			assert := func(view aiTickerForecast) {
				t.Helper()
				got := view.RangeObservation
				if got == nil || got.State != tc.state || got.Publication == nil || got.Publication.Scaled != row.Scaled {
					t.Fatalf("publication or chart agreement was lost: %+v", got)
				}
				if tc.state == "observed" {
					if got.Outcome == nil || got.Outcome.Actual != 72.25 {
						t.Fatalf("verified close missing: %+v", got)
					}
				} else if got.Outcome != nil || got.ArchivedClose {
					t.Fatalf("disputed close was scored: %+v", got)
				}
			}
			for _, url := range []string{
				"/api/ai-strategy/forecast-at?ticker=FESH&t=13:04&day=" + dayKey,
				"/api/ai-strategy?view=report&ticker=FESH&day=" + dayKey,
			} {
				w := httptest.NewRecorder()
				d.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, url, nil))
				var view aiTickerForecast
				if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &view) != nil {
					t.Fatalf("%s: %d %s", url, w.Code, w.Body.String())
				}
				assert(view)
			}
			assert(d.aiMarketDetail(context.Background(), day, row.Ticker, time.Now(), false))
		})
	}
}

func TestAI2RangeDailyReportTracksPendingCorrectionsAndArchivedCloses(t *testing.T) {
	d, day, row, csvPath := rangeObservationFixture(t)
	root := d.ai2RangeRoot()
	read := func(now time.Time) ai2RangeDailyReport {
		t.Helper()
		report, err := dailyAI2RangeReport(root, row.Ticker, day, now, 30)
		if err != nil {
			t.Fatal(err)
		}
		return report
	}
	if got := read(row.PublishedAt.Add(-time.Second)); got.Status != "awaiting_publications" || got.Publications != 0 {
		t.Fatalf("used unpublished forecast: %+v", got)
	}
	if got := read(row.TargetAt.Add(-time.Second)); got.Status != "awaiting_closes" || got.Publications != 1 || got.Pending != 1 || got.Observed != 0 {
		t.Fatalf("used unclosed candle: %+v", got)
	}
	now := row.TargetAt.Add(time.Minute)
	if saved, err := settleAI2RangeArchive(context.Background(), root, filepath.Dir(csvPath), now, ai2RangeSettlementDays); saved != 1 || err != nil {
		t.Fatalf("settlement: %d, %v", saved, err)
	}
	checkScores := func() {
		t.Helper()
		got := read(now)
		if got.Status != "observed" || got.Observed != 1 || got.Publications != 1 || len(got.Groups) != 1 {
			t.Fatalf("unexpected day report: %+v", got)
		}
		group := got.Groups[0]
		if group.ModelSHA256 != row.CandidateSHA256 || group.Method != "volatility" || group.Observed != 1 ||
			group.Scaled != (ai2RangeDailyBand{Hits: 0, MeanScoreBP: 35000.0 / 71}) ||
			group.Fixed != (ai2RangeDailyBand{Hits: 1, MeanScoreBP: 30000.0 / 71}) {
			t.Fatalf("unexpected paired scores: %+v", group)
		}
		if paired := group.CenterComparison; paired == nil || paired.Observed != 1 || paired.Model != group.Scaled ||
			paired.LastPrice != (ai2RangeDailyBand{Hits: 0, MeanScoreBP: 135000.0 / 71}) {
			t.Fatalf("unexpected center comparison: %+v", paired)
		}
	}
	checkScores()
	writeRangeTestCandles(t, csvPath, row, true, true)
	if got := read(now); got.CorrectedInputs != 1 || got.Observed != 0 || len(got.Groups) != 0 {
		t.Fatalf("incomplete CSV hid the corrected input: %+v", got)
	}
	now = now.Add(time.Second)
	if saved, err := settleAI2RangeArchive(context.Background(), root, filepath.Dir(csvPath), now, ai2RangeSettlementDays); saved != 1 || err != nil {
		t.Fatalf("corrected source was not saved: %d, %v", saved, err)
	}
	if err := os.Remove(csvPath); err != nil {
		t.Fatal(err)
	}
	d.ai2.chartResearch = NewAI2(d.ai2.chartResearch.path, 0)
	if got := read(now); got.CorrectedInputs != 1 || got.Observed != 0 || len(got.Groups) != 0 {
		t.Fatalf("used the old score after the corrected CSV was removed: %+v", got)
	}
	if got := d.ai2RangeForChart(row.Ticker, day, row.PublishedAt, now); got.State != "source_close_corrected" || got.Outcome != nil {
		t.Fatalf("chart and journal disagree after restart: %+v", got)
	}
	writeRangeTestCandles(t, csvPath, row, false, false)
	now = now.Add(time.Second)
	if saved, err := settleAI2RangeArchive(context.Background(), root, filepath.Dir(csvPath), now, ai2RangeSettlementDays); saved != 0 || err != nil {
		t.Fatalf("restored CSV replaced the invalidation: %d, %v", saved, err)
	}
	if got := read(now); got.CorrectedInputs != 1 || got.Observed != 0 {
		t.Fatalf("restored CSV revived an excluded score: %+v", got)
	}
	entry, _ := latestAI2ArchivedRange(root, row.Ticker, day.Format(time.DateOnly), row.PublishedAt)
	writeRangeTestJSON(t, ai2RangeReceiptPath(root, *entry), ai2RangeClosingReceipt{})
	if got := read(now); got.ClosesUnavailable != 1 || got.Observed != 0 {
		t.Fatalf("counted a broken closing receipt: %+v", got)
	}
}

func TestAI2RangeDailyEndpointSeparatesMethodsAndExcludesFrozenSample(t *testing.T) {
	d, day, row, _ := rangeObservationFixture(t)
	date := day.Format(time.DateOnly)
	pooled := row
	pooled.RangeMethod, pooled.Center = "pooled_flat", row.Anchor
	pooled.CandidateSHA256 = strings.Repeat("f", 64)
	writeRangeTestJSON(t, filepath.Join(d.ai2RangeRoot(), pooled.CandidateSHA256, date, row.Ticker, "1300.json"), pooled)
	d.stocks = append(d.stocks, Stock{Ticker: "SBER"})
	request := func(ticker, date string, code int) ai2RangeDailyReport {
		t.Helper()
		w := httptest.NewRecorder()
		url := "/api/research/ai2-range?ticker=" + ticker + "&day=" + date
		d.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, url, nil))
		if w.Code != code {
			t.Fatalf("%s: %d %s", url, w.Code, w.Body.String())
		}
		var report ai2RangeDailyReport
		if code == http.StatusOK {
			if err := json.Unmarshal(w.Body.Bytes(), &report); err != nil {
				t.Fatal(err)
			}
		}
		return report
	}
	got := request(row.Ticker, date, http.StatusOK)
	if got.Ticker != row.Ticker || got.Day != date || got.Observed != 2 || len(got.Groups) != 2 ||
		got.Groups[0].Method != "volatility" || got.Groups[0].CenterComparison == nil ||
		got.Groups[1].Method != "pooled_flat" || got.Groups[1].CenterComparison != nil {
		t.Fatalf("model versions or methods were mixed: %+v", got)
	}
	if day.Before(time.Date(2026, 12, 24, 0, 0, 0, 0, day.Location())) {
		if got := request("SBER", date, http.StatusOK); got.Status != "excluded" || got.Publications != 0 {
			t.Fatalf("frozen research sample was exposed: %+v", got)
		}
	}
	request("UNKNOWN", date, http.StatusNotFound)
	request(row.Ticker, "3000-01-01", http.StatusBadRequest)
}

func TestAI2RangeDailyEndpointExplainsMissingCurrentPublication(t *testing.T) {
	d, _, row, _ := rangeObservationFixture(t)
	now := time.Now().In(risk.MSK)
	day := now.Format(time.DateOnly)
	const issue = "awaiting_session_m15"
	root := d.ai2RangeRoot()
	writeRangeTestJSON(t, filepath.Join(root, "status.json"), ai2RangeStatus{
		Schema: "ai2-sandbox-range-status-v1", CandidateSHA256: row.CandidateSHA256,
		ObservedAt: now, Tickers: []string{row.Ticker}, Issues: map[string]string{row.Ticker: issue},
	})
	handler := d.handler()
	read := func(date string) ai2RangeDailyReport {
		t.Helper()
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/research/ai2-range?ticker="+row.Ticker+"&day="+date, nil))
		var got ai2RangeDailyReport
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &got) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
		return got
	}
	got := read(day)
	if got.Publications != 0 || got.InputStatus == nil || got.InputStatus.State != issue ||
		got.InputStatus.CheckedAt == nil || !got.InputStatus.CheckedAt.Equal(now) {
		t.Fatalf("missing current input issue: %+v", got.InputStatus)
	}
	if got := read(now.AddDate(0, 0, -3).Format(time.DateOnly)); got.Publications != 0 || got.InputStatus != nil {
		t.Fatalf("today's worker status affected an earlier date: %+v", got)
	}
	if view := ai2RangeUnpublishedState(root, row.Ticker, day, now.Add(-time.Second), now); view.State != "no_publication" || view.CheckedAt != nil {
		t.Fatalf("worker status showed up before its observation: %+v", view)
	}
}

func TestAI2RangeObservationUsesArchiveAfterRegistryChange(t *testing.T) {
	d, day, old, fixture := rangeObservationFixture(t)
	root := strings.TrimSuffix(d.ai2.chartResearch.path, ".json") + ".range"
	date := old.AsOf.Format(time.DateOnly)
	newer := old
	newer.CandidateSHA256 = strings.Repeat("e", 64)
	newer.PublishedAt = old.PublishedAt.Add(time.Minute)
	writeRangeTestJSON(t, filepath.Join(root, newer.CandidateSHA256, date, old.Ticker, "1300.json"), newer)
	writeRangeTestJSON(t, filepath.Join(root, "status.json"), ai2RangeStatus{
		Schema: "ai2-sandbox-range-status-v1", CandidateSHA256: newer.CandidateSHA256,
		ObservedAt: newer.PublishedAt, Tickers: []string{old.Ticker},
	})
	now := old.TargetAt.Add(time.Minute)
	for _, row := range []ai2RangePublication{old, newer} {
		got := d.ai2RangeForChart(old.Ticker, day, row.PublishedAt, now)
		if got.State != "observed" || got.Publication.CandidateSHA256 != row.CandidateSHA256 || got.ArchivedClose ||
			got.Outcome == nil || got.Outcome.Actual != 72.25 {
			t.Fatal("model change hid or exposed a forecast at the wrong time", got, fixture)
		}
	}
	if err := os.Remove(filepath.Join(root, "status.json")); err != nil {
		t.Fatal(err)
	}
	if got := d.ai2RangeForChart(old.Ticker, day, old.PublishedAt, now); got.Publication == nil || got.Publication.CandidateSHA256 != old.CandidateSHA256 {
		t.Fatal("status file loss hid recorded publication", got)
	}
	duplicate := newer
	duplicate.CandidateSHA256 = strings.Repeat("f", 64)
	writeRangeTestJSON(t, filepath.Join(root, duplicate.CandidateSHA256, date, old.Ticker, "1300.json"), duplicate)
	if got := d.ai2RangeForChart(old.Ticker, day, newer.PublishedAt, now); got.State != "journal_ambiguous" || got.Publication != nil {
		t.Fatal("conflicting publications were silently ordered", got)
	}
}

func TestAI2RangeClosingReceiptSurvivesRollingCSV(t *testing.T) {
	d, day, row, path := rangeObservationFixture(t)
	root := strings.TrimSuffix(d.ai2.chartResearch.path, ".json") + ".range"
	sweep := func(at time.Time, want int) {
		t.Helper()
		if count, err := settleAI2RangeArchive(context.Background(), root, filepath.Dir(path), at, ai2RangeSettlementDays); err != nil || count != want {
			t.Fatalf("unexpected settlement count %d, expected %d: %v", count, want, err)
		}
	}
	now := row.TargetAt.Add(time.Minute)
	sweep(row.TargetAt.Add(-time.Second), 0)
	sweep(now, 1)
	sweep(now, 0)
	entry, _ := latestAI2ArchivedRange(root, row.Ticker, day.Format(time.DateOnly), row.PublishedAt)
	receiptPath := ai2RangeReceiptPath(root, *entry)
	original, err := os.ReadFile(receiptPath)
	if err != nil {
		t.Fatal(err)
	}
	originalSHA := fmt.Sprintf("%x", sha256.Sum256(original))
	history := filepath.Join(root, "outcome-history", originalSHA+".json")
	// The old receipt can already have been copied before an interrupted update.
	if err := writeJSONBytes(history, original); err != nil {
		t.Fatal(err)
	}
	writeRangeTestM15(t, path, row, false, [3]string{"71", "71.5", "71.75"})
	now = now.Add(time.Second)
	if got := d.ai2RangeForChart(row.Ticker, day, row.PublishedAt, now); got.State != "target_close_revision_pending" ||
		got.Outcome != nil || got.Publication == nil || got.Publication.Scaled != row.Scaled {
		t.Fatalf("unreconciled target revision changed the observed result: %+v", got)
	}
	if report, err := dailyAI2RangeReport(root, row.Ticker, day, now, 30); err != nil || report.Publications != 1 ||
		report.TargetRevisions != 1 || report.Observed != 0 || len(report.Groups) > 0 {
		t.Fatalf("unreconciled target revision entered the daily score: %+v, %v", report, err)
	}
	sweep(now, 1)
	sweep(now.Add(time.Second), 0)
	if got := d.ai2RangeForChart(row.Ticker, day, row.PublishedAt, now); got.State != "observed" ||
		got.Outcome == nil || got.Outcome.Actual != 71.75 || got.ArchivedClose {
		t.Fatalf("recorded target revision did not enter the observed result: %+v", got)
	}
	if stored, err := os.ReadFile(history); err != nil || string(stored) != string(original) {
		t.Fatalf("revision lost the original bytes: %v", err)
	}
	var revision ai2RangeClosingReceipt
	if !readRangeJSON(receiptPath, &revision) || revision.PreviousSHA256 != originalSHA {
		t.Fatal("revised receipt did not bind its predecessor")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	d.ai2.chartResearch = NewAI2(d.ai2.chartResearch.path, 0)
	if got := d.ai2RangeForChart(row.Ticker, day, row.PublishedAt, now); got.State != "observed" || !got.ArchivedClose ||
		got.Outcome == nil || got.Outcome.Actual != 71.75 || !got.Outcome.ScaledInside {
		t.Fatal("corrected target was lost when the source CSV rolled", got)
	}
	if report, err := dailyAI2RangeReport(root, row.Ticker, day, now, 30); err != nil || report.Observed != 1 ||
		len(report.Groups) != 1 || report.Groups[0].Scaled.Hits != 1 {
		t.Fatalf("daily journal used pre-correction closing price: %+v, %v", report, err)
	}
	revision.PublicationSHA256 = strings.Repeat("c", 64)
	writeRangeTestJSON(t, receiptPath, revision)
	if got := d.ai2RangeForChart(row.Ticker, day, row.PublishedAt, now); got.State != "close_unavailable" || got.ArchivedClose {
		t.Fatal("receipt for another publication entered results", got)
	}
}

func TestAI2RangeSettlesKnownTargetWithMissingMiddleCandle(t *testing.T) {
	d, day, row, csvPath := rangeObservationFixture(t)
	root := d.ai2RangeRoot()
	now := row.TargetAt.Add(sandboxAI2CloseWait)
	writeRangeTestCandles(t, csvPath, row, true, false)
	recovery := ai2RangeCloseRecovery{root: root, csvDir: filepath.Dir(csvPath)}
	if pending, err := recovery.findMissing(context.Background(), now); len(pending) != 0 || err != nil {
		t.Fatalf("known endpoints were queued for another broker read: %v, %v", pending, err)
	}

	settle := func(want int) {
		t.Helper()
		if count, err := settleAI2RangeArchive(context.Background(), root, filepath.Dir(csvPath), now, ai2RangeSettlementDays); err != nil || count != want {
			t.Fatalf("settled %d, want %d: %v", count, want, err)
		}
	}
	settle(1)
	settle(0)
	entry, _ := latestAI2ArchivedRange(root, row.Ticker, day.Format(time.DateOnly), row.PublishedAt)
	receipt, original, err := readAI2RangeClosingReceipt(root, *entry, now)
	if err != nil || receipt.Schema != ai2RangeEndpointCloseSchema || len(receipt.Candles) != 2 || !receipt.Candles[0].Begin.Equal(row.SourceBar) ||
		!receipt.Candles[1].Begin.Equal(row.TargetAt.Add(-ai2RangeStep)) || receipt.Candles[1].Close != 72.25 {
		t.Fatalf("missing intermediate close was substituted: %+v, %v", receipt, err)
	}
	check := func(actual float64) {
		t.Helper()
		observation := d.ai2RangeForChart(row.Ticker, day, row.PublishedAt, now)
		if observation.State != "observed" || observation.Outcome == nil || observation.Outcome.Actual != actual {
			t.Fatalf("expected observed closing %v: %+v", actual, observation)
		}
		report, err := dailyAI2RangeReport(root, row.Ticker, day, now, 30)
		if err != nil || report.Observed != 1 || report.ClosesUnavailable != 0 || len(report.Groups) != 1 ||
			(report.Groups[0].Scaled.Hits == 1) != (actual == 71.75) {
			t.Fatalf("daily report did not use the same outcome: %+v, %v", report, err)
		}
	}
	check(72.25)

	writeRangeTestM15(t, csvPath, row, true, [3]string{"71", "71.5", "71.75"})
	now = now.Add(time.Second)
	if got := d.ai2RangeForChart(row.Ticker, day, row.PublishedAt, now); got.State != ai2TargetCloseRevisionPending || got.Outcome != nil {
		t.Fatalf("price changed before revised settlement: %+v", got)
	}
	settle(1)
	if err := os.Remove(csvPath); err != nil {
		t.Fatal(err)
	}
	check(71.75)
	if saved, _, err := readAI2RangeClosingReceipt(root, *entry, now); err != nil || saved.PreviousSHA256 != fmt.Sprintf("%x", sha256.Sum256(original)) {
		t.Fatalf("revision didn't bind the prior receipt: %+v, %v", saved, err)
	}
	writeRangeTestM15(t, csvPath, row, false, [3]string{"71", "71.5", "71.75"})
	now = now.Add(time.Second)
	settle(1)
	writeRangeTestM15(t, csvPath, row, true, [3]string{"71", "71.5", "71.75"})
	now = now.Add(time.Second)
	settle(0)
	if saved, _, err := readAI2RangeClosingReceipt(root, *entry, now); err != nil || saved.Schema != ai2RangeCloseSchema || len(saved.Candles) != 3 {
		t.Fatalf("an incomplete copy replaced a complete receipt: %+v, %v", saved, err)
	}
}

func writeEveningRangeFixture(t *testing.T, d *dashboard, day time.Time, row ai2RangePublication) (string, ai2RangePublication) {
	t.Helper()
	root := d.ai2RangeRoot() + "-evening"
	origin := day.Add(23*time.Hour + 30*time.Minute)
	row.RangeMethod, row.Center = ai2EveningRangeMethod, row.Anchor
	row.SourceBar, row.AsOf, row.PublishedAt, row.TargetAt = origin.Add(-ai2RangeStep), origin, origin.Add(time.Minute), origin.Add(ai2RangeStep)
	calendar := *row.Calendar
	calendar.From, calendar.CapturedAt = origin.Add(-time.Hour), origin
	calendar.Until, calendar.ValidUntil = row.TargetAt.Add(5*time.Minute), row.TargetAt.Add(5*time.Minute)
	row.Calendar = &calendar
	writeRangeTestJSON(t, filepath.Join(root, row.CandidateSHA256, day.Format(time.DateOnly), row.Ticker, "2330.json"), row)
	return root, row
}

func TestAI2EveningRangeSettlesFrozenSymbolsInItsOwnExperiment(t *testing.T) {
	d, _, base, csvPath := rangeObservationFixture(t)
	day := time.Date(2026, 11, 27, 0, 0, 0, 0, risk.MSK)
	base.Ticker = "SBER"
	root, row := writeEveningRangeFixture(t, d, day, base)
	now := row.TargetAt.Add(2 * time.Minute)
	recovery := ai2RangeCloseRecovery{root: root}
	pending, err := recovery.findMissing(context.Background(), now)
	if err != nil || len(pending) != 1 || pending[0].row.Ticker != row.Ticker || !pending[0].row.TargetAt.Equal(row.TargetAt) {
		t.Fatalf("the evening recovery skipped an eligible publication: %v, %v", pending, err)
	}
	regular := row
	regular.RangeMethod = "pooled_flat"
	if ai2RangeOutcomeEligible(d.ai2RangeRoot(), regular, day) ||
		ai2RangeOutcomeEligible(d.ai2RangeRoot(), row, day) || ai2RangeOutcomeEligible(root, regular, day) {
		t.Fatal("the two experiments shared outcome eligibility")
	}
	csvDir := filepath.Dir(csvPath)
	writeRangeTestCandles(t, filepath.Join(csvDir, row.Ticker+".csv"), row, false, false)
	saved, err := settleAI2RangeArchive(context.Background(), root, csvDir, now, ai2RangeSettlementDays)
	if err != nil || saved != 1 {
		t.Fatalf("the evening journal saved %d outcomes: %v", saved, err)
	}
	receipt, _, err := readAI2RangeClosingReceipt(root, pending[0], now)
	if err != nil || len(receipt.Candles) != 2 || receipt.Candles[1].Close != 71.5 {
		t.Fatalf("wrong evening close: %v, %v", receipt, err)
	}
}

func TestAI2EveningRangeSettlesExactNextM15InSeparateJournal(t *testing.T) {
	d, day, base, csvPath := rangeObservationFixture(t)
	root, row := writeEveningRangeFixture(t, d, day, base)
	origin, ticker, key := row.AsOf, row.Ticker, day.Format(time.DateOnly)
	if !row.valid(ticker, row.CandidateSHA256, key, "2330.json", row.PublishedAt) || !row.closesCalendarWindow() {
		t.Fatal("last full evening target was not admitted for confirmed closure")
	}
	bad := row
	bad.TargetAt = origin.Add(2 * ai2RangeStep)
	if bad.valid(ticker, bad.CandidateSHA256, key, "2330.json", row.PublishedAt) {
		t.Fatal("evening method accepted a 30-minute target")
	}
	bad = row
	bad.Calendar = nil
	if bad.valid(ticker, bad.CandidateSHA256, key, "2330.json", row.PublishedAt) {
		t.Fatal("evening range accepted a missing calendar")
	}
	sweep := func(at time.Time, want int) {
		t.Helper()
		if n, err := settleAI2RangeArchive(context.Background(), root, filepath.Dir(csvPath), at, ai2RangeSettlementDays); n != want || err != nil {
			t.Fatalf("settled %d, want %d: %v", n, want, err)
		}
	}
	writeRangeTestCandles(t, csvPath, row, true, false)
	sweep(row.TargetAt, 0)
	writeRangeTestCandles(t, csvPath, row, false, false)
	sweep(row.TargetAt.Add(-time.Second), 0)
	now := row.TargetAt.Add(time.Minute)
	sweep(now, 1)
	sweep(now.Add(time.Second), 0)
	entry, ambiguous := latestAI2ArchivedRange(root, ticker, key, now)
	if entry == nil || ambiguous {
		t.Fatal("evening publication is missing")
	}
	receipt, _, err := readAI2RangeClosingReceipt(root, *entry, now)
	if err != nil || len(receipt.Candles) != 2 || receipt.Candles[1].Close != 71.5 {
		t.Fatalf("used a later candle instead of the exact outcome: %+v, %v", receipt, err)
	}
	if err := os.Remove(csvPath); err != nil {
		t.Fatal(err)
	}
	observation := ai2RangeObservation{Publication: &entry.row}
	resolveAI2RangeClose(root, *entry, nil, now, &observation)
	if !observation.ArchivedClose || observation.Outcome == nil || observation.Outcome.Actual != 71.5 {
		t.Fatal("receipt did not survive rolling CSV", observation)
	}
	if chart := d.ai2RangeForChart(ticker, day, time.Time{}, now); chart.Publication == nil ||
		chart.Publication.RangeMethod == ai2EveningRangeMethod {
		t.Fatal("the evening journal displaced the regular observation", chart)
	}
	if chart := d.ai2EveningRangeForChart(ticker, day, row.PublishedAt, row.TargetAt.Add(-time.Second)); chart == nil ||
		chart.Publication == nil || chart.State != "pending" || chart.Outcome != nil {
		t.Fatalf("the evening chart disclosed the target before close: %+v", chart)
	}
	forecast := func(minute string) aiForecastAtResp {
		t.Helper()
		url := "/api/ai-strategy/forecast-at?ticker=" + ticker + "&day=" + key + "&t=" + minute
		w := httptest.NewRecorder()
		d.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, url, nil))
		var view aiForecastAtResp
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &view) != nil {
			t.Fatalf("%s: %d %s", url, w.Code, w.Body.String())
		}
		return view
	}
	if chart := forecast("23:30"); chart.EveningRange != nil || chart.RangeObservation == nil || chart.RangeObservation.Publication == nil {
		t.Fatalf("the slider disclosed a publication before its timestamp: %+v", chart.EveningRange)
	}
	checkEvening := func(chart *ai2RangeObservation) {
		t.Helper()
		if chart == nil || chart.Publication == nil || chart.Publication.RangeMethod != ai2EveningRangeMethod ||
			!chart.Publication.TargetAt.Equal(row.TargetAt) || chart.State != "observed" || !chart.ArchivedClose ||
			chart.Outcome == nil || chart.Outcome.Actual != 71.5 || !chart.Outcome.ScaledInside {
			t.Fatalf("the chart lost the exact archived evening close: %+v", chart)
		}
	}
	checkEvening(forecast("23:31").EveningRange)
	latest := forecast("")
	checkEvening(latest.EveningRange)
	if latest.MaxBar != "13:05" || latest.SelectableThrough != "23:31" {
		t.Fatalf("the slider did not include the evening publication: max bar %q, selectable through %q", latest.MaxBar, latest.SelectableThrough)
	}
	checkEvening(d.aiMarketDetail(context.Background(), day, ticker, now, false).EveningRange)
	w := httptest.NewRecorder()
	d.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/ai-strategy?ticker="+ticker+"&day="+key, nil))
	var module struct {
		EveningRange *ai2RangeObservation `json:"eveningRangeObservation"`
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &module) != nil {
		t.Fatal("AI module report unavailable", w.Code)
	}
	checkEvening(module.EveningRange)
	request := func(horizon string, expectedCode int) ai2RangeDailyReport {
		t.Helper()
		url := "/api/research/ai2-range?ticker=" + ticker + "&day=" + key + "&horizon=" + horizon
		w := httptest.NewRecorder()
		d.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, url, nil))
		if w.Code != expectedCode {
			t.Fatalf("%s: %d %s", url, w.Code, w.Body.String())
		}
		var report ai2RangeDailyReport
		if expectedCode == http.StatusOK && json.Unmarshal(w.Body.Bytes(), &report) != nil {
			t.Fatal(w.Body.String())
		}
		return report
	}
	evening := request("15", http.StatusOK)
	if evening.HorizonMinutes != 15 || evening.Status != "observed" || evening.Observed != 1 ||
		evening.Publications != 1 || len(evening.Groups) != 1 || evening.Groups[0].Method != ai2EveningRangeMethod ||
		evening.Groups[0].CenterComparison != nil {
		t.Fatalf("wrong evening report: %+v", evening)
	}
	if got, want := evening.Groups[0].Scaled.MeanScoreBP, 10000*math.Log(row.Scaled[1]/row.Scaled[0]); math.Abs(got-want) > 1e-9 {
		t.Fatalf("evening interval score = %v, want %v in log returns", got, want)
	}
	if inside, got := row.intervalScore(72.25, row.Scaled); inside ||
		math.Abs(got-10000*(math.Log(row.Scaled[1]/row.Scaled[0])+10*math.Log(72.25/row.Scaled[1]))) > 1e-9 {
		t.Fatalf("evening score for a miss differs from the registered formula: %v, %v", inside, got)
	}
	regular := request("", http.StatusOK)
	if regular.HorizonMinutes != 30 || regular.Publications != 1 || regular.Observed != 0 {
		t.Fatalf("default report included the evening outcome: %+v", regular)
	}
	request("25", http.StatusBadRequest)
}

func TestAI2RangeRecoversLastBrokerCloseAfterCalendarExpiry(t *testing.T) {
	checkAI2RangeBrokerRecovery(t, true, false, ai2RangeBrokerCloseSchema)
}

func TestAI2RangeRecoversMissingCloseInsideConfirmedPhase(t *testing.T) {
	checkAI2RangeBrokerRecovery(t, false, false, ai2RangeBrokerWindowCloseSchema)
}

func TestAI2RangeRecoversBrokerTargetWithMissingMiddleCandle(t *testing.T) {
	checkAI2RangeBrokerRecovery(t, false, true, ai2RangeEndpointCloseSchema)
}

func checkAI2RangeBrokerRecovery(t *testing.T, phaseEnd, omitMiddle bool, expectedSchema string) {
	t.Helper()
	d, day, row, path := rangeObservationFixture(t)
	root := d.ai2RangeRoot()
	if phaseEnd {
		row.Calendar.ValidUntil = row.TargetAt
	} else {
		row.Calendar.Until = row.TargetAt.Add(time.Hour)
		row.Calendar.ValidUntil = row.Calendar.Until
	}
	writeRangeTestJSON(t, filepath.Join(root, row.CandidateSHA256, day.Format(time.DateOnly), row.Ticker, "1300.json"), row)
	now := row.TargetAt.Add(sandboxAI2CloseWait)
	recovery := ai2RangeCloseRecovery{root: root, csvDir: filepath.Dir(path), clock: func() time.Time { return now }}
	if pending, err := recovery.findMissing(context.Background(), now); len(pending) != 0 || err != nil {
		t.Fatalf("complete local M15 was queued for a broker read: %v %v", pending, err)
	}
	// The rolling input retains the first two candles but lacks the last one.
	writeRangeTestM15(t, path, row, false, [3]string{"71", "71.5", "72.25"})
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(raw), "\n")
	body := []byte(strings.Join(lines[1:len(lines)-2], "\n") + "\n")
	rolling := append([]byte(fmt.Sprintf("%s%x\n", ai2.SandboxHistoryPrelude, sha256.Sum256(body))), body...)
	if err := os.WriteFile(path, rolling, 0600); err != nil {
		t.Fatal(err)
	}
	if got := d.ai2RangeForChart(row.Ticker, day, row.PublishedAt, now); got.State != "close_unavailable" {
		t.Fatalf("missing last candle counted before recovery: %+v", got)
	}
	var requests int
	var omitLast = true
	id := strings.Repeat("e", 64)
	reader := m5CloseFixtureSource{read: func(_ context.Context, ticker string, minutes int, from, through time.Time) (candlevolume.Batch, error) {
		requests++
		if ticker != row.Ticker || minutes != 15 || !from.Equal(row.SourceBar) || !through.Equal(row.TargetAt) {
			t.Fatalf("wrong archived M15 range: %s %d %s–%s", ticker, minutes, from, through)
		}
		var candles []moex.Candle
		for index, close := range []float64{71, 71.5, 72.25} {
			if index == 2 && omitLast {
				break
			}
			if index == 1 && omitMiddle {
				continue
			}
			candles = append(candles, moex.Candle{Begin: from.Add(time.Duration(index) * ai2RangeStep), Close: close, Volume: 20})
		}
		return candlevolume.Batch{Schema: "sandbox-candle-volume-batch-v1", Environment: "SANDBOX", ReceiptID: id,
			CodeID: id, PolicyID: id, ObservedAt: now, Candles: candles}, nil
	}}
	recovery.source = reader
	if pending, err := recovery.findMissing(context.Background(), now.Add(-time.Second)); len(pending) != 0 || err != nil {
		t.Fatalf("recovery did not honor the delay for the last candle: %v %v", pending, err)
	}
	if saved := recovery.run(context.Background()); saved != 0 || requests != 1 {
		t.Fatalf("first partial response produced an outcome: %d, %d", saved, requests)
	}
	omitLast = false
	now = now.Add(ai2CloseRecoveryRetry)
	if saved := recovery.run(context.Background()); saved != 1 || requests != 2 {
		t.Fatalf("confirmed last candle did not settle the forecast: %d, %d", saved, requests)
	}
	entry, _ := latestAI2ArchivedRange(root, row.Ticker, day.Format(time.DateOnly), row.PublishedAt)
	saved, _, err := readAI2RangeClosingReceipt(root, *entry, now)
	if err != nil || saved.Schema != expectedSchema || saved.VolumeReceiptID != id || saved.CSVSHA256 != "" {
		t.Fatalf("missing broker provenance: %+v %v", saved, err)
	}
	if unchanged, err := os.ReadFile(path); err != nil || string(unchanged) != string(rolling) {
		t.Fatal("recovery modified the forecast input", err)
	}
	if got := d.ai2RangeForChart(row.Ticker, day, row.PublishedAt, now); got.State != "observed" || !got.ArchivedClose || got.Outcome.Actual != 72.25 {
		t.Fatalf("graph missed the exact broker close: %+v", got)
	}
	if got, err := dailyAI2RangeReport(root, row.Ticker, day, now, 30); err != nil || got.Observed != 1 || got.ClosesUnavailable != 0 {
		t.Fatalf("daily report missed the same broker close: %+v %v", got, err)
	}
	restarted := ai2RangeCloseRecovery{root: root, source: reader, clock: recovery.clock}
	if count := restarted.run(context.Background()); count != 0 || requests != 2 {
		t.Fatal("restart reread a confirmed closing candle")
	}
}

func writeTransferRangeFixture(t *testing.T, d *dashboard, day time.Time, primary ai2RangePublication) {
	t.Helper()
	dir := filepath.Dir(d.ai2.chartResearch.path)
	root := filepath.Join(dir, "predictions.sandbox.range")
	id := strings.Repeat("f", 64)
	transfer := primary
	transfer.Ticker, transfer.RangeMethod, transfer.CandidateSHA256 = "BANEP", "pooled_flat", id
	transfer.Center = transfer.Anchor
	transfer.Scaled = [2]float64{70, 72}
	writeRangeTestJSON(t, filepath.Join(root, "status.json"), ai2RangeStatus{
		Schema: "ai2-sandbox-range-status-v1", CandidateSHA256: primary.CandidateSHA256, ObservedAt: primary.AsOf.Add(time.Minute),
		Tickers: []string{"BANEP", "FESH"}, CandidateByTicker: map[string]string{"BANEP": id},
	})
	writeRangeTestJSON(t, filepath.Join(root, id, day.Format(time.DateOnly), "BANEP", "1300.json"), transfer)
	writeRangeTestCandles(t, filepath.Join(dir, "csv-sandbox-iss", "BANEP.csv"), transfer, false, false)
	d.stocks = append(d.stocks, Stock{Ticker: "BANEP"})
	history := d.histClient
	d.SetHistoryClient(selectedHistorySource(func(ctx context.Context, ticker string, step int, from, to time.Time) ([]moex.Candle, error) {
		if ticker == "BANEP" {
			ticker = "FESH"
		}
		return history.Candles(ctx, ticker, step, from, to)
	}))
}

func TestAI2RangeObservationTransfer(t *testing.T) {
	d, day, row, _ := rangeObservationFixture(t)
	writeTransferRangeFixture(t, d, day, row)
	now := row.TargetAt.Add(time.Minute)
	if before := d.ai2RangeForChart("BANEP", day, row.PublishedAt.Add(-time.Second), now); before.Publication != nil {
		t.Fatalf("transfer appeared before publication: %+v", before)
	}
	at := row.PublishedAt.Add(time.Minute)
	old := d.ai2RangeForChart("FESH", day, at, now)
	if old.State != "observed" || old.Publication.CandidateSHA256 != row.CandidateSHA256 || old.FlatScaled == nil {
		t.Fatalf("primary publication changed: %+v", old)
	}
	transfer := d.ai2RangeForChart("BANEP", day, at, now)
	if transfer.State != "observed" || transfer.Publication.CandidateSHA256 == row.CandidateSHA256 ||
		transfer.Publication.RangeMethod != "pooled_flat" || transfer.FlatScaled != nil || transfer.Outcome.ScaledInside {
		t.Fatalf("unexpected transfer publication: %+v", transfer)
	}
}

func writeMorningRangeFixture(t *testing.T, d *dashboard, day time.Time, row ai2RangePublication) ai2RangePublication {
	t.Helper()
	row.Ticker = "ROSN"
	row.RangeMethod = ai2MorningRangeMethod
	row.CandidateSHA256 = strings.Repeat("e", 64)
	row.AsOf = day.Add(8 * time.Hour)
	row.SourceBar = row.AsOf.Add(-ai2RangeStep)
	row.PublishedAt = row.AsOf.Add(2 * time.Minute)
	row.TargetAt = row.AsOf.Add(2 * ai2RangeStep)
	row.Center = row.Anchor
	cutoff := day.AddDate(0, 0, -10)
	row.CalibrationBefore = &cutoff
	row.Calendar = &ai2RangeCalendarEvidence{
		ai2RangePhase: ai2RangePhase{From: day.Add(7 * time.Hour), Until: day.Add(9 * time.Hour), RecordID: strings.Repeat("c", 64)},
		CalendarID:    strings.Repeat("d", 64), CapturedAt: row.AsOf, ValidUntil: day.Add(9 * time.Hour),
	}
	root := d.ai2RangeRoot()
	statusPath := filepath.Join(root, "status.json")
	var status ai2RangeStatus
	if !readRangeJSON(statusPath, &status) {
		t.Fatal("missing range status fixture")
	}
	status.Tickers = append(status.Tickers, row.Ticker)
	writeRangeTestJSON(t, statusPath, status)
	writeRangeTestJSON(t, filepath.Join(root, row.CandidateSHA256, day.Format(time.DateOnly), row.Ticker, "0800.json"), row)
	writeRangeTestCandles(t, filepath.Join(filepath.Dir(root), "csv-sandbox-iss", row.Ticker+".csv"), row, false, false)
	d.stocks = append(d.stocks, Stock{Ticker: row.Ticker})
	history := d.histClient
	d.SetHistoryClient(selectedHistorySource(func(ctx context.Context, ticker string, step int, from, to time.Time) ([]moex.Candle, error) {
		if ticker != row.Ticker {
			return history.Candles(ctx, ticker, step, from, to)
		}
		return []moex.Candle{
			{Begin: row.AsOf.Add(-5 * time.Minute), Open: 70, High: 72, Low: 69, Close: 71, Volume: 500},
			{Begin: row.AsOf, Open: 71, High: 72, Low: 70, Close: 71.5, Volume: 500},
		}, nil
	}))
	return row
}

func TestAI2RangeObservationMorning(t *testing.T) {
	d, day, base, _ := rangeObservationFixture(t)
	row := writeMorningRangeFixture(t, d, day, base)
	date := day.Format(time.DateOnly)
	for _, field := range []string{"calendar", "phase", "cutoff", "scope", "late"} {
		t.Run(field, func(t *testing.T) {
			bad := row
			calendar := *row.Calendar
			bad.Calendar = &calendar
			switch field {
			case "calendar":
				bad.Calendar = nil
			case "phase":
				bad.Calendar.From = day.Add(7*time.Hour + ai2RangeStep)
			case "cutoff":
				bad.CalibrationBefore = &row.AsOf
			case "scope":
				bad.Scope = "execution_approved"
			case "late":
				bad.PublishedAt = row.AsOf.Add(10 * time.Minute)
			}
			if bad.valid(row.Ticker, row.CandidateSHA256, date, "0800.json", row.TargetAt) {
				t.Fatal("accepted invalid morning publication")
			}
		})
	}
	query := "ticker=" + row.Ticker + "&day=" + date
	h := d.handler()
	read := func(route string, target any) {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, route, nil))
		if err := json.Unmarshal(w.Body.Bytes(), target); w.Code != http.StatusOK || err != nil {
			t.Fatalf("%s: %d %s (%v)", route, w.Code, w.Body.String(), err)
		}
	}
	var before, after aiForecastAtResp
	read("/api/ai-strategy/forecast-at?"+query+"&t=08:01", &before)
	read("/api/ai-strategy/forecast-at?"+query+"&t=08:04", &after)
	if before.RangeObservation == nil || before.RangeObservation.State != "no_publication" || before.RangeObservation.Publication != nil {
		t.Fatalf("forecast appeared before publication: %+v", before.RangeObservation)
	}
	got := after.RangeObservation
	if got == nil || got.State != "observed" || got.Publication == nil || got.Publication.RangeMethod != ai2MorningRangeMethod ||
		got.Publication.Scope != "research_only" || got.Publication.CalibrationBefore == nil ||
		!got.Publication.CalibrationBefore.Equal(*row.CalibrationBefore) || got.FlatScaled != nil ||
		got.Outcome == nil || got.Outcome.Actual != 72.25 || got.Outcome.ScaledInside || !got.Outcome.FixedInside {
		t.Fatalf("morning range or closing evidence was lost: %+v", got)
	}
	var journal ai2RangeDailyReport
	read("/api/research/ai2-range?"+query, &journal)
	if journal.Observed != 1 || len(journal.Groups) != 1 || journal.Groups[0].Method != ai2MorningRangeMethod ||
		journal.Groups[0].Scaled.Hits != 0 || journal.Groups[0].Fixed.Hits != 1 || journal.Groups[0].CenterComparison != nil {
		t.Fatalf("morning publication was scored incorrectly: %+v", journal)
	}
}

func TestAI2RangeObservationBrowser(t *testing.T) {
	python := os.Getenv("TRADERTIP_CHART_BROWSER_PYTHON")
	if python == "" {
		t.Skip("requires the local Playwright Python runtime")
	}
	d, day, row, _ := rangeObservationFixture(t)
	writeTransferRangeFixture(t, d, day, row)
	writeMorningRangeFixture(t, d, day, row)
	root, evening := writeEveningRangeFixture(t, d, day, row)
	now := evening.TargetAt.Add(time.Minute)
	publication, ambiguous := latestAI2ArchivedRange(root, evening.Ticker, day.Format(time.DateOnly), now)
	if publication == nil || ambiguous {
		t.Fatal("missing evening publication fixture")
	}
	candles := [3]ai2RangeClose{{Begin: evening.SourceBar, Close: evening.Anchor, Volume: 20},
		{Begin: evening.AsOf, Close: 71.5, Volume: 20}}
	if saved, err := saveAI2RangeClosingReceipt(root, *publication, candles, true,
		ai2RangeClosingSource{CSV: evening.SourceBodySHA256}, now); !saved || err != nil {
		t.Fatalf("missing closing receipt: %v", err)
	}
	server := httptest.NewServer(d.handler())
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, python, "-I", "-B", "research/ai2-volatility-bands-2026-11-20/range_browser.py",
		server.URL, day.Format(time.DateOnly))
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("browser verification failed: %v\n%s", err, output)
	} else {
		t.Log(string(output))
	}
}

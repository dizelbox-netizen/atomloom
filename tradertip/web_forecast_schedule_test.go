package main

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"tradertip/internal/ai2"
	"tradertip/internal/aistrat"
	"tradertip/internal/moex"
	"tradertip/internal/researchstore"
	"tradertip/internal/risk"
	"tradertip/internal/sessioncalendar"
)

func archiveForecastPhase(t *testing.T, root, name string, day time.Time, from, until, published time.Time, ticker string) {
	t.Helper()
	dir := filepath.Join(root, "evidence", day.Format("20060102")+"-"+name)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	board := sessioncalendar.Record{Day: day.Format(time.DateOnly), KnownAt: published, PublishedAt: published,
		SourceURL: "https://www.moex.com/synthetic-test-only", SourceSHA256: researchstore.Hash([]byte("synthetic TQBR notice")),
		Phases: []sessioncalendar.Phase{{From: from, Until: until, Mode: sessioncalendar.Continuous}}}
	instrument := board
	instrument.Ticker = ticker
	if ticker == "" {
		scheduleTestPublish(t, filepath.Join(dir, "current.json"), published, until, board)
		return
	}
	scheduleTestPublish(t, filepath.Join(dir, "current.json"), published, until, board, instrument)
}

func TestChartScheduleHistoryRetainsTwoSelectedDays(t *testing.T) {
	var history chartScheduleHistory
	root := t.TempDir()
	evidence := filepath.Join(root, "evidence")
	first := time.Date(2026, 11, 19, 10, 0, 0, 0, risk.MSK)
	second := first.AddDate(0, 0, 1)
	for _, at := range []time.Time{first, second} {
		archiveForecastPhase(t, root, "opening", at, at, at.Add(time.Hour), at, "FESH")
	}
	for _, at := range []time.Time{first, second} {
		if got := history.publicationsFor(evidence, at); len(got) != 1 || !got[0].observed.Equal(at) {
			t.Fatalf("initial snapshot for %v: %+v", at, got)
		}
	}
	archiveForecastPhase(t, root, "update", first, first, first.Add(time.Hour), first.Add(time.Minute), "FESH")
	if got := history.publicationsFor(evidence, first); len(got) != 1 || !got[0].observed.Equal(first) {
		t.Fatalf("switching dates discarded a fresh snapshot: %+v", got)
	}
	entry := history.cachedDay(evidence, first.Format("20060102"))
	entry.mu.Lock()
	entry.loaded = time.Now().Add(-chartScheduleCacheTTL)
	entry.mu.Unlock()
	if got := history.publicationsFor(evidence, first); len(got) != 2 || !got[1].observed.Equal(first.Add(time.Minute)) {
		t.Fatalf("expired day missed an updated publication: %+v", got)
	}

	otherRoot := t.TempDir()
	if got := history.publicationsFor(filepath.Join(otherRoot, "evidence"), first); len(got) != 0 {
		t.Fatalf("different calendar roots share a snapshot: %+v", got)
	}
}

func TestChartScheduleHistoryBoundsAndIsolatesDays(t *testing.T) {
	var history chartScheduleHistory
	root := t.TempDir()
	day := time.Date(2026, 11, 19, 10, 0, 0, 0, risk.MSK)
	key := func(offset int) string { return day.AddDate(0, 0, offset).Format("20060102") }
	first := history.cachedDay(root, key(0))
	second := history.cachedDay(root, key(1))
	for i := 2; i < chartScheduleCacheDays; i++ {
		history.cachedDay(root, key(i))
	}
	if history.cachedDay(root, key(0)) != first {
		t.Fatal("first day was unexpectedly evicted")
	}
	history.cachedDay(root, key(chartScheduleCacheDays))
	if len(history.days) != chartScheduleCacheDays || history.cachedDay(root, key(1)) == second {
		t.Fatal("cache did not evict the least recently selected day")
	}

	first.mu.Lock()
	defer first.mu.Unlock()
	done := make(chan struct{})
	go func() {
		history.publicationsFor(root, day.AddDate(0, 0, 1))
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("one archive read blocked another date")
	}
}

func TestForecastAtStalePricesKeepsLaterPublicationSelectable(t *testing.T) {
	now := time.Now().In(risk.MSK).Truncate(5 * time.Minute)
	day := behaviorMidnight(now)
	lastClose := now.Add(-25 * time.Minute)
	if lastClose.Add(-10 * time.Minute).Before(day) {
		t.Skip("today's fixture needs 35 minutes of history")
	}

	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	raw, err := cfg.Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	writeDeclaredAIForecastBars(t, raw, lastClose.Add(-10*time.Minute), "FESH", []float64{70, 71})
	d := &dashboard{ai: aistrat.NewAIStrategy(cfg, nil)}
	read := func(clock string) aiForecastAtResp {
		t.Helper()
		w := httptest.NewRecorder()
		d.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet,
			"/api/ai-strategy/forecast-at?ticker=FESH&day="+day.Format(time.DateOnly)+clock, nil))
		var view aiForecastAtResp
		if err := json.Unmarshal(w.Body.Bytes(), &view); w.Code != http.StatusOK || err != nil {
			t.Fatalf("forecast response: %d, %v", w.Code, err)
		}
		if view.MaxBar != lastClose.Format("15:04") || len(view.Bars) != 2 {
			t.Fatalf("price history reached %s with %d bars, want last candle at %s", view.MaxBar, len(view.Bars), lastClose)
		}
		return view
	}
	if view := read(""); view.At == view.MaxBar || view.SelectableThrough != "" {
		t.Fatalf("wall clock lost or exposed as a slider bound: at=%s selectableThrough=%s", view.At, view.SelectableThrough)
	}

	published := lastClose.Add(4*time.Minute + 30*time.Second)
	path := filepath.Join(t.TempDir(), "predictions.json")
	writeAI2PublicationFixture(t, path, ai2File{
		GeneratedAt: published.Format(time.RFC3339), Timeframe: "15min", Horizon: 2,
		Tickers: map[string]AI2Rec{"FESH": {
			SchemaVersion: "causal-v2", SourceBar: lastClose.Add(-15 * time.Minute), AsOf: lastClose,
			PublishedAt: &published, ValidUntil: lastClose.Add(40 * time.Minute), ExecutionApproval: "research_only",
			Forecast: []AI2Point{{Time: lastClose.Add(30 * time.Minute), Price: 72, Lo: 71, Hi: 73}},
		}},
	})
	d.ai2 = NewAI2(path, 0)
	choice := lastClose.Add(5 * time.Minute).Format("15:04")
	if view := read(""); view.SelectableThrough != choice || view.AI2Rec == nil || view.AI2Rec.PublishedAt == nil ||
		!view.AI2Rec.PublishedAt.Equal(published) {
		t.Fatalf("automatic view lost the between-candle publication: selectableThrough=%s AI2=%+v", view.SelectableThrough, view.AI2Rec)
	}
	if view := read("&t=" + published.Format("15:04")); view.AI2Rec != nil {
		t.Fatal("the preceding minute exposed the publication early")
	}
	if view := read("&t=" + choice); view.At != choice || view.AI2Rec == nil {
		t.Fatalf("failed to read the publication at the first eligible minute: %+v", view)
	}
}

func TestForecastAtRespectsArchivedSessionCloseAndPreservesPriceHistory(t *testing.T) {
	day := time.Date(2026, 11, 19, 0, 0, 0, 0, risk.MSK)
	end := day.Add(18*time.Hour + 55*time.Minute)
	root := t.TempDir()
	archiveForecastPhase(t, root, "main", day, day.Add(10*time.Hour), end, day.Add(10*time.Hour), "FESH")
	archiveForecastPhase(t, root, "evening", day, day.Add(19*time.Hour+time.Minute), day.Add(23*time.Hour+50*time.Minute),
		day.Add(19*time.Hour+5*time.Minute), "FESH")
	model, err := aistrat.LoadResearchChartForecast()
	if err != nil {
		t.Fatal(err)
	}
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	raws, err := cfg.Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	closes := make([]float64, 25)
	for i := range closes {
		closes[i] = 100 + float64(i)*.2
	}
	writeDeclaredAIForecastBars(t, raws, end.Add(-2*time.Hour), "FESH", closes)
	e := configuredWindowEngine(EngineConfig{})
	e.sessionSchedule = newRuntimeSessionSchedule(filepath.Join(root, "current.json"))
	d := &dashboard{eng: e, ai: aistrat.NewAIStrategy(cfg, nil), aiChartResearch: model}
	for _, tc := range []struct {
		clock, issue string
		count        int
	}{
		{"18:45", "", 3},
		{"18:50", "", 2},
		{"18:55", "forecast_outside_confirmed_phase", 0},
		{"19:00", "forecast_outside_confirmed_phase", 0},
		{"09:55", "forecast_calendar_unavailable", 0},
	} {
		t.Run(tc.clock, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/api/ai-strategy/forecast-at?ticker=FESH&day="+
				day.Format(time.DateOnly)+"&t="+tc.clock, nil)
			w := httptest.NewRecorder()
			d.apiAIForecastAtHandler(w, r)
			var resp aiForecastAtResp
			if err := json.Unmarshal(w.Body.Bytes(), &resp); w.Code != 200 || err != nil || resp.ForecastSource == nil ||
				resp.ForecastSource.Issue != tc.issue || len(resp.Bars) != len(closes) || resp.MaxBar != "19:00" || resp.At != tc.clock {
				t.Fatalf("phase or price history changed incorrectly: %d, %v, %s", w.Code, err, w.Body.String())
			}
			if tc.count == 0 {
				if resp.ForecastAlternative != nil {
					t.Fatal("range published outside phase")
				}
				return
			}
			if resp.ForecastAlternative == nil || len(resp.ForecastAlternative.Points) != tc.count ||
				resp.ForecastAlternative.Points[tc.count-1].Time != end.Format(time.RFC3339) {
				t.Fatalf("range crossed the close or lost the final eligible target: %+v", resp.ForecastAlternative)
			}
			if last := resp.RangeChecks[len(resp.RangeChecks)-1]; last.Time != "18:55" || last.Status != "observed" {
				t.Fatalf("the comparison missed the last displayed horizon: %+v", resp.RangeChecks)
			}
		})
	}
	if q := d.forecastPhase("PIKK", end.Add(-time.Minute)); q.issue != forecastInstrumentPhaseUnconfirmed {
		t.Fatal("board schedule alone must not authorize a ticker forecast", q)
	}

	t.Run("automatic comparison", func(t *testing.T) {
		asOf, publishedAt := end.Add(-10*time.Minute), end.Add(-9*time.Minute)
		path := filepath.Join(t.TempDir(), "predictions.json")
		writeAI2PublicationFixture(t, path, ai2File{
			GeneratedAt: publishedAt.Format(time.RFC3339), Timeframe: "15min", Horizon: 1,
			Tickers: map[string]AI2Rec{"FESH": {
				SchemaVersion: "causal-v2", SourceBar: asOf.Add(-15 * time.Minute), AsOf: asOf,
				PublishedAt: &publishedAt, ValidUntil: end.Add(20 * time.Minute), ExecutionApproval: "research_only",
				Forecast: []AI2Point{{Time: asOf.Add(15 * time.Minute), Price: 105, Lo: 104, Hi: 106}},
			}},
		})
		d.ai2 = NewAI2(path, 0)
		for _, tc := range []struct {
			name, maxBar string
			candles      []float64
		}{
			{"after final close", "19:00", closes},
			{"exact final close", "18:55", closes[:len(closes)-1]},
		} {
			t.Run(tc.name, func(t *testing.T) {
				writeDeclaredAIForecastBars(t, raws, end.Add(-2*time.Hour), "FESH", tc.candles)
				d.ai = aistrat.NewAIStrategy(cfg, nil)
				read := func(path string, target any) {
					t.Helper()
					w := httptest.NewRecorder()
					d.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, path+"&day="+day.Format(time.DateOnly), nil))
					if err := json.Unmarshal(w.Body.Bytes(), target); w.Code != http.StatusOK || err != nil {
						t.Fatalf("%s returned %d: %v", path, w.Code, err)
					}
				}
				var chart aiForecastAtResp
				read("/api/ai-strategy/forecast-at?ticker=FESH", &chart)
				if chart.At != "18:25" || chart.MaxBar != tc.maxBar || len(chart.Bars) != len(tc.candles) ||
					chart.ForecastSource == nil || chart.ForecastSource.ValidatedOOS || chart.ForecastAlternative == nil ||
					len(chart.ForecastAlternative.Points) != 7 || len(chart.RangeChecks) != 6 ||
					chart.RangeChecks[5].Status != "observed" || chart.RangeChecks[5].Time != "18:55" {
					t.Fatalf("automatic comparison missing: at %s, last bar %s, source %+v", chart.At, chart.MaxBar, chart.ForecastSource)
				}
				if chart.ObservationAt != tc.maxBar || chart.AI2Rec == nil || chart.AI2Rec.PublishedAt == nil ||
					!chart.AI2Rec.PublishedAt.Equal(publishedAt) || chart.AI2Issue != "" ||
					chart.AI2ForecastIssue != "forecast_outside_confirmed_phase" || len(chart.Forecast2) != 0 {
					t.Fatalf("comparison clock replaced the chart observation: %+v", chart)
				}
				var manual aiForecastAtResp
				read("/api/ai-strategy/forecast-at?ticker=FESH&t="+chart.At, &manual)
				if manual.ObservationAt != "" || manual.AI2Rec != nil || manual.AI2Issue != "prediction_archive_gap" {
					t.Fatalf("an explicitly selected earlier clock exposed the later publication: %+v", manual)
				}
				var report struct {
					aiTickerForecast
					Bars     []aiReportBar     `json:"bars"`
					TickerAI aiTickerConsensus `json:"tickerAI"`
				}
				read("/api/ai-strategy?view=report&ticker=FESH", &report)
				points := chart.ForecastAlternative.Points
				anchor, target := points[0], points[len(points)-1]
				summary := report.TickerAI.Forecast
				if summary.Method != aistrat.PriceRangeMethod || summary.AnchorAt != anchor.Time || summary.TargetAt != target.Time ||
					summary.CalculatedAt != chart.ForecastSource.At.Format(time.RFC3339) ||
					summary.Current != anchor.Price || summary.RangeLow != target.Lo || summary.RangeHigh != target.Hi ||
					summary.Points != len(points)-1 || summary.Direction != "" {
					t.Fatalf("price summary diverges from the plotted range: %+v", summary)
				}
				var market struct{ Forecasts map[string]aiTickerForecast }
				read("/api/ai-strategy/forecasts?tickers=FESH&detail=FESH", &market)
				expanded := market.Forecasts["FESH"]
				if len(report.Bars) != len(chart.Bars) || !reflect.DeepEqual(expanded.Bars, chart.Bars) {
					t.Fatal("comparison replaced the full observed price history")
				}
				for _, view := range []aiTickerForecast{report.aiTickerForecast, expanded} {
					if view.AI2Rec == nil || view.AI2Rec.PublishedAt == nil || !view.AI2Rec.PublishedAt.Equal(publishedAt) ||
						view.AI2Issue != "" || view.AI2ForecastIssue != chart.AI2ForecastIssue || len(view.Forecast2) != 0 {
						t.Fatalf("chart surfaces disagree on the publication visible at the close: %+v", view)
					}
				}
				for _, surface := range []struct {
					name string
					view aiTickerForecast
				}{{"manual", manual.aiTickerForecast}, {"module", report.aiTickerForecast}, {"expanded row", expanded}} {
					view := surface.view
					if view.ForecastSource == nil || !view.ForecastSource.At.Equal(chart.ForecastSource.At) ||
						!reflect.DeepEqual(view.ForecastAlternative, chart.ForecastAlternative) ||
						!reflect.DeepEqual(view.RangeChecks, chart.RangeChecks) {
						t.Fatalf("%s disagrees with the default comparison: source %+v, checks %+v", surface.name, view.ForecastSource, view.RangeChecks)
					}
				}
			})
		}
	})
}

func TestDefaultAIChartsCanCompareEarlierPhaseWhenLateCandlesAreSparse(t *testing.T) {
	day := time.Date(2026, 11, 19, 0, 0, 0, 0, risk.MSK)
	end := day.Add(18*time.Hour + 55*time.Minute)
	evening := day.Add(19*time.Hour + time.Minute)
	lateEnd := day.Add(23*time.Hour + 50*time.Minute)
	model, err := aistrat.LoadResearchChartForecast()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, ticker, issue string
		last                time.Time
	}{
		{name: "inside the later phase", ticker: "FESH", last: evening.Add(14 * time.Minute)},
		{name: "at the later close", ticker: "FESH", last: lateEnd},
		{name: "later phase awaiting instrument", issue: forecastInstrumentPhaseUnconfirmed, last: evening.Add(14 * time.Minute)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			archiveForecastPhase(t, root, "main", day, day.Add(10*time.Hour), end, day.Add(10*time.Hour), "FESH")
			archiveForecastPhase(t, root, "evening", day, evening, lateEnd, evening.Add(4*time.Minute), tc.ticker)
			cfg := aistrat.DefaultConfig()
			cfg.Storage.Path = t.TempDir()
			raws, err := cfg.Dir("raw")
			if err != nil {
				t.Fatal(err)
			}
			closes := make([]float64, 24)
			for i := range closes {
				closes[i] = 100 + float64(i)*.2
			}
			writeDeclaredAIForecastBars(t, raws, end.Add(-2*time.Hour), "FESH", closes)
			writeDeclaredAIForecastBars(t, raws, tc.last.Add(-5*time.Minute), "EXTRA", []float64{110})
			folder := filepath.Join(raws, day.Format("2006/01/02"))
			main, err := os.ReadFile(filepath.Join(folder, "FESH.txt"))
			if err != nil {
				t.Fatal(err)
			}
			last, err := os.ReadFile(filepath.Join(folder, "EXTRA.txt"))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(folder, "FESH.txt"), append(main, last...), 0600); err != nil {
				t.Fatal(err)
			}

			e := configuredWindowEngine(EngineConfig{})
			e.sessionSchedule = newRuntimeSessionSchedule(filepath.Join(root, "current.json"))
			d := &dashboard{eng: e, ai: aistrat.NewAIStrategy(cfg, nil), aiChartResearch: model}
			read := func(path string, value any) {
				t.Helper()
				w := httptest.NewRecorder()
				d.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, path+"&day="+day.Format(time.DateOnly), nil))
				if err := json.Unmarshal(w.Body.Bytes(), value); w.Code != http.StatusOK || err != nil {
					t.Fatalf("%s returned %d: %v", path, w.Code, err)
				}
			}
			var chart aiForecastAtResp
			read("/api/ai-strategy/forecast-at?ticker=FESH", &chart)
			if chart.ForecastAlternative == nil || chart.ForecastSource == nil || chart.ForecastSource.ExecutionAuthorized ||
				chart.At != "18:25" || chart.ObservationAt != tc.last.Format("15:04") ||
				chart.MaxBar != tc.last.Format("15:04") || len(chart.Bars) != len(closes)+1 ||
				!strings.Contains(chart.ForecastSource.Detail, "Сравнение прогноза с ценами закрывшегося торгового окна") {
				t.Fatalf("earlier comparison missing or mislabeled: at=%s observation=%s bars=%d source=%+v",
					chart.At, chart.ObservationAt, len(chart.Bars), chart.ForecastSource)
			}
			points := chart.ForecastAlternative.Points
			if points[len(points)-1].Time != end.Format(time.RFC3339) {
				t.Fatalf("comparison crossed the main-session close: %+v", points)
			}
			var manual aiForecastAtResp
			read("/api/ai-strategy/forecast-at?ticker=FESH&t="+chart.ObservationAt, &manual)
			if manual.ForecastAlternative != nil || manual.ForecastSource.Issue == "" ||
				tc.issue != "" && manual.ForecastSource.Issue != tc.issue {
				t.Fatalf("explicit late selection picked a historical range: %+v", manual.ForecastSource)
			}
			if tc.last.Before(lateEnd) && !strings.Contains(chart.ForecastSource.Detail, manual.ForecastSource.Detail) {
				t.Fatal("automatic comparison hid the reason for the unavailable late range")
			}
			var module aiTickerForecast
			read("/api/ai-strategy?view=report&ticker=FESH", &module)
			var market struct{ Forecasts map[string]aiTickerForecast }
			read("/api/ai-strategy/forecasts?tickers=FESH&detail=FESH", &market)
			for _, view := range []aiTickerForecast{module, market.Forecasts["FESH"]} {
				if !reflect.DeepEqual(view.ForecastAlternative, chart.ForecastAlternative) ||
					!reflect.DeepEqual(view.RangeChecks, chart.RangeChecks) || view.ForecastSource == nil ||
					view.ForecastSource.Detail != chart.ForecastSource.Detail {
					t.Fatalf("the forecast surfaces disagree: source %+v, checks %+v", view.ForecastSource, view.RangeChecks)
				}
			}
		})
	}
}

func TestAIPriceForecastSummaryUsesClosedPriceAtCalculation(t *testing.T) {
	at := time.Date(2026, 11, 19, 15, 4, 0, 0, risk.MSK)
	bars := []aistrat.BarRecord{
		{Bar: aistrat.Bar{Time: at.Add(-9 * time.Minute), Close: 100, DurationMinutes: 5}},
		{Bar: aistrat.Bar{Time: at.Add(-4 * time.Minute), Close: 102, DurationMinutes: 5}},
		{Bar: aistrat.Bar{Time: at.Add(time.Minute), Close: 125, DurationMinutes: 5}},
	}
	targetAt := at.Add(6 * time.Minute).Format(time.RFC3339)
	curve := []aistrat.ForecastPoint{{Time: targetAt, Price: 105}}
	summary := aiPriceForecastSummary(bars, curve, nil, &aistrat.ForecastSource{At: at})
	if summary.Current != 100 || summary.AnchorAt != at.Add(-4*time.Minute).Format(time.RFC3339) ||
		summary.TargetAt != targetAt || summary.EndOfDay != 105 || summary.Direction != "up" {
		t.Fatalf("later candles changed the earlier forecast summary: %+v", summary)
	}
}

func TestAI2ChartPreservesThePublicationWhileClippingHorizons(t *testing.T) {
	d, day, _ := independentAI2Fixture(t)
	phaseStart, phaseEnd := day.Add(12*time.Hour), day.Add(13*time.Hour+15*time.Minute)
	root := t.TempDir()
	archiveForecastPhase(t, root, "main", day, phaseStart, phaseEnd, phaseStart, "FESH")
	d.eng = configuredWindowEngine(EngineConfig{})
	d.eng.sessionSchedule = newRuntimeSessionSchedule(filepath.Join(root, "current.json"))
	at := day.Add(13*time.Hour + 5*time.Minute)
	view, points, issue, forecastIssue := d.ai2ForecastForChart("FESH", at, nil, at)
	if view == nil || len(points) != 1 || len(view.Forecast) != 1 || !points[0].Time.Equal(phaseEnd) || issue != "" || forecastIssue != "" {
		t.Fatal("AI2 lost the valid point or overran the close", view, points, issue, forecastIssue)
	}
	if _, original, _, _ := d.ai2.chartForecast("FESH", at); len(original) != 2 {
		t.Fatal("chart filtering changed the stored publication", original)
	}
}

func TestAI2ChartKeepsEarlierPublicationWithAnInPhaseTarget(t *testing.T) {
	d, day, _ := independentAI2Fixture(t)
	root := t.TempDir()
	phaseStart, phaseEnd := day.Add(12*time.Hour), day.Add(13*time.Hour+30*time.Minute)
	archiveForecastPhase(t, root, "main", day, phaseStart, phaseEnd, phaseStart, "FESH")
	d.eng = configuredWindowEngine(EngineConfig{})
	d.eng.sessionSchedule = newRuntimeSessionSchedule(filepath.Join(root, "current.json"))
	asOf := day.Add(13*time.Hour + 15*time.Minute)
	at, published := asOf.Add(3*time.Minute), asOf.Add(2*time.Minute)
	quality := ai2ForecastQualityFixture(2)
	quality.InputContract = ai2.SandboxHistoryContract
	research := AI2Rec{SchemaVersion: "causal-v2", SourceBar: asOf.Add(-15 * time.Minute), AsOf: asOf,
		PublishedAt: &published, ValidUntil: asOf.Add(30 * time.Minute), ValidationStatus: "unvalidated", ExecutionApproval: "research_only",
		Forecast: []AI2Point{{Time: asOf.Add(30 * time.Minute), Price: 80, Lo: 79, Hi: 81}}, ForecastQuality: quality}
	path := filepath.Join(root, "predictions.sandbox.json")
	writeAI2PublicationFixture(t, path, ai2File{GeneratedAt: published.Format(time.RFC3339), Timeframe: "15min", Horizon: 2,
		Tickers: map[string]AI2Rec{"FESH": research}})
	d.ai2.chartResearch = NewAI2(path, 0)
	if view, points, _, _ := d.ai2.chartForecast("FESH", at); view == nil ||
		!view.AsOf.Equal(day.Add(13*time.Hour)) || view.ForecastPublication == nil ||
		!view.ForecastPublication.AsOf.Equal(asOf) || len(points) != 1 {
		t.Fatal("unrestricted fixture did not prefer the newer research publication", view, points)
	}
	w := httptest.NewRecorder()
	query := "/api/ai-strategy/forecast-at?ticker=FESH&day=" + day.Format(time.DateOnly) + "&t=13:18"
	d.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, query, nil))
	var got aiForecastAtResp
	if err := json.Unmarshal(w.Body.Bytes(), &got); w.Code != http.StatusOK || err != nil || got.AI2Rec == nil ||
		!got.AI2Rec.AsOf.Equal(day.Add(13*time.Hour)) || got.AI2ForecastIssue != "" || len(got.Forecast2) != 1 ||
		!got.Forecast2[0].Time.Equal(phaseEnd) || got.Forecast2[0].Price != 73 || len(got.Bars) != 2 ||
		len(got.AI2Rec.Outcomes) != 2 || got.AI2Rec.Outcomes[0].Minutes != 15 {
		t.Fatalf("in-phase publication or price history lost: %d %v %s", w.Code, err, w.Body.String())
	}
}

func TestAI2ChartRetainsInPhaseArchivedForecastAlongsideLatestModule(t *testing.T) {
	d, day, _ := independentAI2Fixture(t)
	asOf := day.Add(13 * time.Hour)
	phaseEnd := asOf.Add(30 * time.Minute)
	root := t.TempDir()
	phaseStart := asOf.Add(-time.Hour)
	archiveForecastPhase(t, root, "main", day, phaseStart, phaseEnd, phaseStart, "FESH")
	d.eng = configuredWindowEngine(EngineConfig{})
	d.eng.sessionSchedule = newRuntimeSessionSchedule(filepath.Join(root, "current.json"))
	older, issue := d.ai2.chartRecommendation("FESH", asOf.Add(5*time.Minute))
	if older == nil {
		t.Fatal("missing original publication", issue)
	}
	date := day.Format(time.DateOnly)
	archive := filepath.Join(filepath.Dir(d.ai2.path), "predictions.history", date, "FESH")
	if err := os.MkdirAll(archive, 0700); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(ai2ArchivedPublication{Ticker: "FESH", Record: *older})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(archive, "1300.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	newer := *older
	newer.AsOf, newer.SourceBar = asOf.Add(15*time.Minute), asOf
	published := newer.AsOf.Add(time.Minute)
	newer.PublishedAt, newer.ValidUntil = &published, newer.AsOf.Add(30*time.Minute)
	newer.Direction = -1
	newer.Forecast = []AI2Point{{Time: newer.AsOf.Add(30 * time.Minute), Price: 70, Lo: 69, Hi: 71}}
	publish := func(rec AI2Rec) {
		t.Helper()
		writeAI2PublicationFixture(t, d.ai2.path, ai2File{GeneratedAt: published.Format(time.RFC3339), Timeframe: "15min", Horizon: 2,
			Tickers: map[string]AI2Rec{"FESH": rec}})
	}
	read := func(clock string) aiForecastAtResp {
		t.Helper()
		w := httptest.NewRecorder()
		query := "/api/ai-strategy/forecast-at?ticker=FESH&day=" + date + "&t=" + clock
		d.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, query, nil))
		var got aiForecastAtResp
		if err := json.Unmarshal(w.Body.Bytes(), &got); w.Code != http.StatusOK || err != nil || got.AI2Rec == nil {
			t.Fatalf("missing chart record: %d %v %s", w.Code, err, w.Body.String())
		}
		return got
	}
	noHorizons := newer
	quality := *newer.ForecastQuality
	quality.Status = "no_verified_horizons"
	noHorizons.ForecastQuality, noHorizons.Forecast = &quality, nil
	nextDay := newer
	nextDayQuality := *newer.ForecastQuality
	nextDayQuality.Status = "outside_observation_day"
	nextDay.ForecastQuality, nextDay.Forecast = &nextDayQuality, nil
	missingEvidence := newer
	missingEvidence.ForecastQuality, missingEvidence.Forecast = nil, nil
	missingPoints := newer
	missingPoints.Forecast = nil
	for _, tc := range []struct {
		name, issue string
		record      AI2Rec
	}{
		{"outside phase", "forecast_range_no_remaining_time", newer},
		{"no verified horizons", "no_verified_horizons", noHorizons},
		{"targets on the next day", "outside_observation_day", nextDay},
		{"module without price forecast evidence", "forecast_evidence_missing", missingEvidence},
		{"verified metadata without forecast points", "forecast_points_missing", missingPoints},
	} {
		t.Run(tc.name, func(t *testing.T) {
			publish(tc.record)
			got := read("13:18")
			if got.AI2Rec.Direction != -1 || !got.AI2Rec.AsOf.Equal(newer.AsOf) || got.AI2ForecastIssue != "" || len(got.Forecast2) != 1 ||
				!got.Forecast2[0].Time.Equal(phaseEnd) || got.Forecast2[0].Price != 73 || len(got.Bars) != 2 {
				t.Fatalf("a new module result displaced an eligible forecast: at=%s module=%v issue=%s forecast=%+v",
					got.At, got.AI2Rec.AsOf, got.AI2ForecastIssue, got.Forecast2)
			}
			selected := got.AI2Rec.ForecastPublication
			if selected == nil || !selected.Archived || !selected.AsOf.Equal(asOf) || len(selected.Outcomes) != 2 ||
				selected.Outcomes[1].Minutes != 30 || len(got.AI2Rec.Outcomes) != 0 {
				t.Fatalf("forecast outcome was attributed to the wrong publication: %+v", selected)
			}
			expired := read("13:20")
			if expired.AI2ForecastIssue != tc.issue || len(expired.Forecast2) != 0 || expired.AI2Rec.ForecastPublication != nil {
				t.Fatal("the curve outlived the publication", expired.AI2ForecastIssue, expired.Forecast2)
			}
		})
	}

	revised := newer
	revised.SourceClose = 70
	revised.Forecast = []AI2Point{{Time: phaseEnd, Price: 72, Lo: 71, Hi: 73}}
	publish(revised)
	at := asOf.Add(18 * time.Minute)
	closes := chartCloseSeries{asOf.UnixNano(): 71, revised.AsOf.UnixNano(): 72}
	module, points, _, issue := d.ai2ForecastForChart("FESH", at, closes, at)
	if module == nil || module.SourceIssue != "source_revised" || issue != "" ||
		module.ForecastPublication == nil || len(points) != 1 || points[0].Price != 73 {
		t.Fatal("a revised source displaced a valid archived curve", module, points, issue)
	}
	closes[asOf.UnixNano()] = 0
	module, points, _, issue = d.ai2ForecastForChart("FESH", at, closes, at)
	if module == nil || module.ForecastPublication != nil || len(points) != 0 || issue != "source_revised" {
		t.Fatal("a disputed archive bypassed the source check", module, points, issue)
	}
}

func TestAI2ChartKeepsSettledTargetInOutcomesAtItsCutoff(t *testing.T) {
	d, day, _ := independentAI2Fixture(t)
	asOf := day.Add(13 * time.Hour)
	target := asOf.Add(15 * time.Minute)
	publication, issue := d.ai2.chartRecommendation("FESH", target)
	if publication == nil || issue != "" {
		t.Fatal("fixture publication unavailable", issue)
	}
	publication.Forecast = publication.Forecast[:1]
	file := ai2File{GeneratedAt: publication.publishedAt.Format(time.RFC3339), Timeframe: "15min", Horizon: 1,
		Tickers: map[string]AI2Rec{"FESH": *publication}}
	path := filepath.Join(t.TempDir(), "predictions.json")
	writeAI2PublicationFixture(t, path, file)
	d.ai2 = NewAI2(path, 0)
	if _, points, _, issue := d.ai2.chartForecast("FESH", target.Add(-time.Nanosecond)); len(points) != 1 || issue != "" {
		t.Fatal("future point lost before the cutoff", points, issue)
	}
	view, points, issue, forecastIssue := d.ai2.chartForecast("FESH", target)
	if view == nil || len(points) != 0 || len(view.Forecast) != 1 || issue != "" || forecastIssue != "forecast_targets_elapsed_at_selection" {
		t.Fatal("elapsed point appeared in the projection or the publication disappeared", view, points, issue, forecastIssue)
	}
	view.setOutcomes(chartCloseSeries{asOf.UnixNano(): 71, target.UnixNano(): 72}, target)
	if len(view.Outcomes) != 1 || view.Outcomes[0].Status != "observed" || view.Outcomes[0].Actual != 72 ||
		view.Outcomes[0].Inside == nil || !*view.Outcomes[0].Inside {
		t.Fatal("elapsed forecast was lost from evaluation", view.Outcomes)
	}
}

func TestAI2ClosedComparisonAcrossChartSurfaces(t *testing.T) {
	d, day := ai2OutcomeFixture(t)
	asOf := day.Add(13 * time.Hour)
	phaseEnd := asOf.Add(15 * time.Minute)
	date := day.Format(time.DateOnly)
	root := t.TempDir()
	archiveForecastPhase(t, root, "main", day, asOf.Add(-time.Hour), phaseEnd, asOf.Add(-time.Hour), "FESH")
	nextOpen := phaseEnd.Add(time.Minute)
	archiveForecastPhase(t, root, "later-board-only", day, nextOpen, nextOpen.Add(time.Hour), nextOpen, "")
	d.eng = configuredWindowEngine(EngineConfig{})
	d.eng.sessionSchedule = newRuntimeSessionSchedule(filepath.Join(root, "current.json"))
	archived, _ := d.ai2.chartRecommendation("FESH", asOf.Add(5*time.Minute))
	if archived == nil {
		t.Fatal("missing fixture publication")
	}
	archived.Direction = -1 // the current recommendation is separate
	archivedPublished := asOf.Add(6 * time.Minute)
	archived.PublishedAt = &archivedPublished
	archive := filepath.Join(filepath.Dir(d.ai2.path), "predictions.history", date, "FESH")
	if err := os.MkdirAll(archive, 0700); err != nil {
		t.Fatal(err)
	}
	writeSlot := func(name string, record AI2Rec) {
		t.Helper()
		raw, err := json.Marshal(ai2ArchivedPublication{Ticker: "FESH", Record: record})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(archive, name+".json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeSlot("1300", *archived)
	late := *archived
	latePublish := phaseEnd.Add(time.Minute)
	late.AsOf, late.SourceBar, late.PublishedAt = phaseEnd, asOf, &latePublish
	writeSlot("1315", late)

	read := func(query string, output any) {
		t.Helper()
		w := httptest.NewRecorder()
		d.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, query+"&day="+date, nil))
		if err := json.Unmarshal(w.Body.Bytes(), output); w.Code != http.StatusOK || err != nil {
			t.Fatalf("%s returned %d: %v", query, w.Code, err)
		}
	}
	var exact, during, after, boardOnly aiForecastAtResp
	read("/api/ai-strategy/forecast-at?ticker=FESH&t=13:15", &exact)
	read("/api/ai-strategy/forecast-at?ticker=FESH&t=13:14", &during)
	read("/api/ai-strategy/forecast-at?ticker=FESH", &after)
	read("/api/ai-strategy/forecast-at?ticker=FESH&t=13:18", &boardOnly)
	var report aiTickerForecast
	read("/api/ai-strategy?view=report&ticker=FESH", &report)
	var market struct{ Forecasts map[string]aiTickerForecast }
	read("/api/ai-strategy/forecasts?tickers=FESH&detail=FESH", &market)
	if during.AI2Comparison != nil || len(during.Forecast2) != 1 || !during.Forecast2[0].Time.Equal(phaseEnd) {
		t.Fatal("future target changed before the close")
	}
	if exact.AI2Rec == nil || exact.AI2Rec.Direction != 1 {
		t.Fatal("archive displaced the latest model recommendation")
	}
	if boardOnly.AI2ForecastIssue != forecastInstrumentPhaseUnconfirmed || len(boardOnly.Bars) != len(exact.Bars) {
		t.Fatalf("missing instrument schedule must withhold the current forecast and keep prices: %+v", boardOnly.aiTickerForecast)
	}
	for _, view := range []aiTickerForecast{exact.aiTickerForecast, after.aiTickerForecast, boardOnly.aiTickerForecast, report, market.Forecasts["FESH"]} {
		comp := view.AI2Comparison
		if len(view.Forecast2) != 0 || comp == nil || !comp.Archived || comp.Direction != -1 || !comp.AsOf.Equal(asOf) ||
			len(comp.Forecast) != 1 || len(comp.Outcomes) != 1 || !comp.Forecast[0].Time.Equal(phaseEnd) {
			t.Fatalf("missing archived forecast with the single clipped horizon: %+v", comp)
		}
		if target := comp.Outcomes[0]; target.Status != "observed" || target.Actual != 74 || target.Error == nil || *target.Error != 2 ||
			target.PublicationReference == nil || !target.PublicationReference.ClosedAt.Equal(asOf.Add(5*time.Minute)) ||
			target.PublicationReference.Price != 71.5 || target.PublicationReference.Error != 2.5 {
			t.Fatalf("last target disagrees with the actual close: %+v", target)
		}
	}
	t.Run("missing final candle", func(t *testing.T) {
		now := time.Now()
		ctx := context.Background()
		_, history, _ := d.aiChartSession(ctx, day, "FESH", now, false)
		history.bars = slices.DeleteFunc(slices.Clone(history.bars), func(bar aistrat.BarRecord) bool {
			return confirmedChartClose(bar, "FESH").Equal(phaseEnd)
		})
		history.closes = maps.Clone(history.closes)
		delete(history.closes, phaseEnd.UnixNano())
		comparison := d.ai2ClosedComparison(ctx, "FESH", asOf.Add(18*time.Minute), history, now)
		if comparison == nil || len(comparison.Outcomes) != 1 || comparison.Outcomes[0].Status != "close_unavailable" {
			t.Fatalf("a missing close should leave one archived target without an observed result: %+v", comparison)
		}
	})
	t.Run("browser", func(t *testing.T) { checkAI2Browser(t, d, day, "publication-reference") })
	t.Run("corrected source keeps earlier comparable publication", func(t *testing.T) {
		earlier := *archived
		earlier.AsOf = asOf.Add(-15 * time.Minute)
		earlier.SourceBar = earlier.AsOf.Add(-15 * time.Minute)
		published := earlier.AsOf.Add(2 * time.Minute)
		earlier.PublishedAt = &published
		earlier.SourceClose = 70
		earlier.ForecastQuality = ai2ForecastQualityFixture(2)
		earlier.Forecast = []AI2Point{{Time: phaseEnd, Price: 73, Lo: 72, Hi: 76}}
		writeSlot("1245", earlier)
		ctx, now := context.Background(), time.Now()
		_, history, _ := d.aiChartSession(ctx, day, "FESH", now, false)
		history.closes = maps.Clone(history.closes)
		history.closes[earlier.AsOf.UnixNano()] = earlier.SourceClose
		readComparison := func(want time.Time) *ai2ChartRecord {
			t.Helper()
			comparison := d.ai2ClosedComparison(ctx, "FESH", phaseEnd, history, now)
			if comparison == nil || !comparison.AsOf.Equal(want) || len(comparison.Outcomes) != 1 {
				t.Fatalf("wanted comparison from %v, got %+v", want, comparison)
			}
			return comparison
		}
		readComparison(asOf)
		for _, price := range []float64{72, 0} { // Exchange correction or disagreement between candle sources.
			history.closes[asOf.UnixNano()] = price
			comparison := readComparison(earlier.AsOf)
			if outcome := comparison.Outcomes[0]; comparison.SourceIssue != "" || outcome.Status != "observed" ||
				outcome.Actual != 74 || outcome.Error == nil || *outcome.Error != 1 {
				t.Fatalf("earlier forecast lost its verified outcome: %+v", outcome)
			}
		}
		history.closes[earlier.AsOf.UnixNano()] = 0
		if unavailable := readComparison(asOf); unavailable.SourceIssue != forecastSourceCloseConflict ||
			unavailable.Outcomes[0].Status != forecastSourceCloseConflict || unavailable.Outcomes[0].Error != nil {
			t.Fatalf("disputed publications must retain the reason and withhold errors: %+v", unavailable)
		}
	})
}

func TestAI2ClosedComparisonUsesEarlierCompletedPhase(t *testing.T) {
	d, day := ai2OutcomeFixture(t)
	asOf := day.Add(13 * time.Hour)
	mainEnd := asOf.Add(15 * time.Minute)
	evening := day.Add(15 * time.Hour)
	eveningEnd := evening.Add(time.Hour)
	root := t.TempDir()
	archiveForecastPhase(t, root, "main", day, asOf.Add(-time.Hour), mainEnd, asOf.Add(-time.Hour), "FESH")
	archiveForecastPhase(t, root, "evening", day, evening, eveningEnd, evening, "FESH")
	d.eng = configuredWindowEngine(EngineConfig{})
	d.eng.sessionSchedule = newRuntimeSessionSchedule(filepath.Join(root, "current.json"))
	candle := func(closeAt time.Time, price float64) moex.Candle {
		return moex.Candle{Begin: closeAt.Add(-5 * time.Minute), Open: price, High: price, Low: price, Close: price, Volume: 400}
	}
	d.SetHistoryClient(selectedHistorySource(func(_ context.Context, ticker string, interval int, from, _ time.Time) ([]moex.Candle, error) {
		if ticker != "FESH" || interval != 5 || !from.Equal(day) {
			return nil, nil
		}
		return []moex.Candle{candle(asOf, 71), candle(mainEnd, 74), candle(eveningEnd.Add(-15*time.Minute), 80), candle(eveningEnd, 81)}, nil
	}))
	date := day.Format(time.DateOnly)
	archived, _ := d.ai2.chartRecommendation("FESH", asOf.Add(5*time.Minute))
	if archived == nil {
		t.Fatal("missing fixture publication")
	}
	folder := filepath.Join(filepath.Dir(d.ai2.path), "predictions.history", date, "FESH")
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	writeSlot := func(record AI2Rec) {
		t.Helper()
		path := filepath.Join(folder, record.AsOf.In(risk.MSK).Format("1504")+".json")
		raw, err := json.Marshal(ai2ArchivedPublication{Ticker: "FESH", Record: record})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeSlot(*archived)

	read := func(query string, output any) {
		t.Helper()
		w := httptest.NewRecorder()
		d.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, query+"&day="+date, nil))
		if err := json.Unmarshal(w.Body.Bytes(), output); w.Code != http.StatusOK || err != nil {
			t.Fatalf("%s returned %d: %v", query, w.Code, err)
		}
	}
	const forecast = "/api/ai-strategy/forecast-at?ticker=FESH"
	var during, close, overview aiForecastAtResp
	read(forecast+"&t=15:55", &during)
	if during.AI2Comparison != nil {
		t.Fatal("an earlier phase displaced the active phase", during.AI2Comparison)
	}
	read(forecast+"&t=16:00", &close)
	read(forecast, &overview)
	var module aiTickerForecast
	read("/api/ai-strategy?view=report&ticker=FESH", &module)
	var market struct{ Forecasts map[string]aiTickerForecast }
	read("/api/ai-strategy/forecasts?tickers=FESH&detail=FESH", &market)
	for _, view := range []aiTickerForecast{close.aiTickerForecast, overview.aiTickerForecast, module, market.Forecasts["FESH"]} {
		comp := view.AI2Comparison
		if comp == nil || !comp.Archived || !comp.AsOf.Equal(asOf) || len(comp.Outcomes) != 1 ||
			comp.Outcomes[0].Status != "observed" || comp.Outcomes[0].Actual != 74 || len(view.Forecast2) != 0 {
			t.Fatalf("earlier closed forecast should show only as an archived comparison: %+v", comp)
		}
	}
	t.Run("browser", func(t *testing.T) { checkAI2Browser(t, d, day, "earlier-completed-phase") })

	later := *archived
	later.AsOf = eveningEnd.Add(-15 * time.Minute)
	later.SourceBar = later.AsOf.Add(-15 * time.Minute)
	published := later.AsOf.Add(time.Minute)
	later.PublishedAt, later.ValidUntil = &published, eveningEnd.Add(15*time.Minute)
	later.SourceClose = 80
	later.Forecast = []AI2Point{{Time: eveningEnd, Price: 81, Lo: 80, Hi: 82}}
	writeSlot(later)
	read(forecast, &overview)
	if comp := overview.AI2Comparison; comp == nil || !comp.AsOf.Equal(later.AsOf) || len(comp.Outcomes) != 1 || comp.Outcomes[0].Actual != 81 {
		t.Fatalf("the most recent completed phase should take precedence: %+v", comp)
	}
}

func TestAI2ChartScreensTheWholeSourceBarAndPublicationDeadline(t *testing.T) {
	d, day, _ := independentAI2Fixture(t)
	asOf := day.Add(13 * time.Hour)
	at := asOf.Add(16 * time.Minute)
	record, issue := d.ai2.chartRecommendation("FESH", at)
	if record == nil || issue != "" {
		t.Fatal("fixture publication unavailable", issue)
	}
	// The close coincides with the phase opening, so this M15 is outside it.
	phase := chartTradingPhase{from: asOf, until: asOf.Add(time.Hour)}
	if points, reason := phase.ai2PointsAt(record, at); len(points) != 0 || reason != "forecast_outside_confirmed_phase" {
		t.Fatal("source candle before the phase was accepted", points, reason)
	}
	phase.from = record.SourceBar
	record.publishedAt = asOf.Add(15 * time.Minute)
	if points, reason := phase.ai2PointsAt(record, at); len(points) != 1 || points[0].Price != 73 || reason != "" {
		t.Fatal("timely point did not survive the late target", points, reason)
	}
	record.Forecast = record.Forecast[:1]
	if points, reason := phase.ai2PointsAt(record, at); len(points) != 0 || reason != "forecast_targets_passed_before_publication" {
		t.Fatal("late publication displayed as a forecast", points, reason)
	}
	record.ForecastQuality.Status = "no_verified_horizons"
	phase.issue = "forecast_calendar_unavailable"
	if points, reason := phase.ai2PointsAt(record, at); len(points) != 0 || reason != phase.issue {
		t.Fatal("schedule reason is missing when model also rejected the path", points, reason)
	}
}

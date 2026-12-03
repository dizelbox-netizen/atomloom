package main

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"tradertip/internal/ai2"
	"tradertip/internal/aistrat"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

func independentAI2Fixture(t *testing.T) (*dashboard, time.Time, *atomic.Int64) {
	t.Helper()
	day := behaviorMidnight(time.Now()).AddDate(0, 0, -2)
	at := day.Add(13 * time.Hour)
	published := at.Add(2 * time.Minute)
	counts := new(atomic.Int64)
	r := AI2Rec{
		SchemaVersion: "causal-v2", SourceBar: at.Add(-15 * time.Minute), AsOf: at, PublishedAt: &published,
		ValidUntil: at.Add(20 * time.Minute), ExecutionApproval: "research_only", ValidationStatus: "complete",
		Direction: 1, ExpectedReturn: .01, Confidence: .8, MetaPass: true,
		Forecast: []AI2Point{
			{Time: at.Add(15 * time.Minute), Price: 72, Lo: 71, Hi: 73},
			{Time: at.Add(30 * time.Minute), Price: 73, Lo: 71, Hi: 74},
		},
		ForecastQuality: ai2ForecastQualityFixture(1, 2),
	}
	path := filepath.Join(t.TempDir(), "predictions.json")
	raw, err := json.Marshal(ai2File{
		GeneratedAt: published.Format(time.RFC3339), Timeframe: "15min", Horizon: 2,
		Tickers: map[string]AI2Rec{"FESH": r},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	d := &dashboard{preview: true, previewPublicHistory: true, stocks: []Stock{{Ticker: "FESH"}}, ai2: NewAI2(path, 0)}
	d.SetHistoryClient(selectedHistorySource(func(_ context.Context, ticker string, minutes int, from, _ time.Time) ([]moex.Candle, error) {
		counts.Add(1)
		if ticker != "FESH" || minutes != 5 {
			t.Errorf("unexpected history request: %s %d", ticker, minutes)
		}
		if !from.Equal(day) {
			return nil, nil
		}
		return []moex.Candle{
			{Begin: at.Add(-5 * time.Minute), Open: 70, High: 72, Low: 69, Close: 71, Volume: 500},
			{Begin: at, Open: 71, High: 72, Low: 70, Close: 71.5, Volume: 500},
		}, nil
	}))
	return d, day, counts
}

type chartArchiveHistorySource struct {
	selectedHistorySource
	latest time.Time
	reads  int
}

func (source *chartArchiveHistorySource) LatestMinuteCandle(_ context.Context, _ string) (time.Time, error) {
	source.reads++
	return source.latest, nil
}

func TestLatestAIChartUsesExchangeArchiveWhenCurrentPricesAreMissing(t *testing.T) {
	d, _, _ := independentAI2Fixture(t)
	now := time.Now()
	today := behaviorMidnight(now)
	archive := today.AddDate(0, 0, -43)
	at := archive.Add(18 * time.Hour)
	source := &chartArchiveHistorySource{latest: at.Add(6 * time.Minute)}
	source.selectedHistorySource = func(_ context.Context, ticker string, step int, from, _ time.Time) ([]moex.Candle, error) {
		if ticker != "FESH" || step != 5 || !from.Equal(archive) {
			return nil, nil
		}
		return []moex.Candle{
			{Begin: at, Open: 70, Close: 71, High: 72, Low: 69, Volume: 100},
			{Begin: at.Add(5 * time.Minute), Open: 71, Close: 72, High: 73, Low: 70, Volume: 100},
		}, nil
	}
	d.SetHistoryClient(source)
	for _, route := range []string{"/api/ai-strategy?view=report&", "/api/ai-strategy/forecast-at?"} {
		read := func(query string) aiForecastAtResp {
			t.Helper()
			w := httptest.NewRecorder()
			d.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, route+"ticker=FESH"+query, nil))
			var view aiForecastAtResp
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &view) != nil {
				t.Fatalf("invalid chart response: %d %s", w.Code, w.Body.String())
			}
			return view
		}
		latest := read("&session=latest")
		if latest.Day != archive.Format(time.DateOnly) || len(latest.Bars) != 2 || len(latest.Forecast2) != 0 {
			t.Fatalf("old prices were not loaded or gained a prediction: day=%s candles=%d", latest.Day, len(latest.Bars))
		}
		explicit := read("&session=latest&day=" + today.Format(time.DateOnly))
		if explicit.Day != today.Format(time.DateOnly) || len(explicit.Bars) != 0 {
			t.Fatal("latest changed the explicit date")
		}
	}
	if source.reads != 2 {
		t.Fatal("explicit dates triggered an archive lookup", source.reads)
	}
	source.latest = now.AddDate(0, 0, 1)
	shown, history, _ := d.aiChartSession(context.Background(), today, "FESH", now, true)
	if !shown.Equal(today) || len(history.bars) != 0 {
		t.Fatal("a future archive was selected")
	}
}

func TestIndependentAI2PublicationReachesEveryChartWithoutGoModel(t *testing.T) {
	d, day, calls := independentAI2Fixture(t)
	h := d.handler()
	read := func(route string, out any) {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, route, nil))
		if err := json.Unmarshal(w.Body.Bytes(), out); w.Code != http.StatusOK || err != nil {
			t.Fatalf("%s: %d %s (%v)", route, w.Code, w.Body.String(), err)
		}
	}
	date := day.Format(time.DateOnly)
	query := "ticker=FESH&day=" + date
	const reportURL = "/api/ai-strategy?view=report&"
	const pointURL = "/api/ai-strategy/forecast-at?"
	const batchURL = "/api/ai-strategy/forecasts?tickers=FESH&day="
	var status struct{ Enabled, AI2Configured bool }
	read("/api/ai-strategy?view=status", &status)
	if status.Enabled || !status.AI2Configured {
		t.Fatal("disabled Go model hid the configured AI2 source", status)
	}
	batch := func(date string) aiTickerForecast {
		var body struct {
			Enabled, AI2Configured bool
			Forecasts              map[string]aiTickerForecast
		}
		read(batchURL+date, &body)
		if body.Enabled || !body.AI2Configured || len(body.Forecasts) != 1 {
			t.Fatal("batch lost the independent provider", body)
		}
		return body.Forecasts["FESH"]
	}
	if cold := batch(date); cold.AI2Issue != "prediction_observation_time_unavailable" || calls.Load() != 0 {
		t.Fatal("batch loaded missing history", cold, calls.Load())
	}
	var expanded struct{ Forecasts map[string]aiTickerForecast }
	read(batchURL+date+"&detail=FESH", &expanded)
	detail := expanded.Forecasts["FESH"]
	if detail.AI2Rec == nil || len(detail.Forecast2) != 2 || len(detail.Bars) != 2 || calls.Load() != 1 {
		t.Fatal("expanded row did not load its independent publication and prices", detail, calls.Load())
	}
	var report aiForecastAtResp
	var single struct {
		Enabled       bool
		AI2Configured bool
		AI2Rec        *ai2ChartRecord `json:"ai2"`
		Forecast2     []AI2Point
		Bars          []json.RawMessage
		AI2Issue      string
	}
	read(reportURL+query, &single)
	if single.Enabled || !single.AI2Configured || single.AI2Rec == nil || single.AI2Issue != "" || len(single.Forecast2) != 2 || len(single.Bars) != 2 {
		t.Fatal("report lost source data", single)
	}
	read(pointURL+query, &report)
	for _, view := range []aiTickerForecast{detail, report.aiTickerForecast, batch(date)} {
		if !view.AI2Configured || view.AI2Rec == nil || len(view.Bars) != 2 || len(view.Forecast2) != 2 || view.Forecast2[0].Price != 72 ||
			view.ForecastSource == nil || view.ForecastSource.Issue != "forecast_provider_disabled" || view.Plan != nil {
			t.Fatal("chart substituted an input or an admission result", view)
		}
	}
	if report.At != "13:05" || calls.Load() != 1 {
		t.Fatal("selected chart did not reuse the same closed history", report.At, calls.Load())
	}
	for clock, issue := range map[string]string{"13:01": "prediction_after_selected_time", "13:20": "prediction_expired"} {
		var result aiForecastAtResp
		read(pointURL+query+"&t="+clock, &result)
		if result.AI2Rec != nil || len(result.Forecast2) != 0 || result.AI2Issue != issue || len(result.Bars) != 2 {
			t.Fatal("chart displayed an invalid publication or lost its prices", clock, result)
		}
	}
	futureDay := time.Now().In(risk.MSK).AddDate(0, 0, 1).Format(time.DateOnly)
	if f := batch(futureDay); len(f.Bars)+len(f.Forecast2) > 0 || f.AI2Rec != nil || f.AI2Issue != "prediction_after_current_time" || calls.Load() != 1 {
		t.Fatal("future selection read data", f)
	}
	d.SetHistoryClient(nil)
	var pricesUnavailable aiForecastAtResp
	read(pointURL+query+"&t=13:05", &pricesUnavailable)
	if pricesUnavailable.AI2Rec == nil || len(pricesUnavailable.Forecast2) != 2 || len(pricesUnavailable.Bars) != 0 {
		t.Fatal("price outage hid the independent AI2 result", pricesUnavailable)
	}
	module, forecast := ai2ResultsAt(d.ai2, "FESH", day.Add(13*time.Hour+5*time.Minute), nil)
	if module.Signal != strategy.Hold || forecast.Signal != strategy.Hold {
		t.Fatal("research publication acquired order authority", module, forecast)
	}
}

func TestChartPricesRemainAvailableWithBothAIProvidersDisabled(t *testing.T) {
	d, day, calls := independentAI2Fixture(t)
	d.ai2 = nil
	date := day.Format(time.DateOnly)
	query := "ticker=FESH&day=" + date
	h := d.handler()
	read := func(route string, target any) {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, route, nil))
		if err := json.Unmarshal(w.Body.Bytes(), target); w.Code != http.StatusOK || err != nil {
			t.Fatalf("%s: %d %s (%v)", route, w.Code, w.Body.String(), err)
		}
	}
	var batch struct {
		Enabled, AI2Configured bool
		Forecasts              map[string]aiForecastAtResp
	}
	const batchRoute = "/api/ai-strategy/forecasts?tickers=FESH&day="
	read(batchRoute+date, &batch)
	if batch.Enabled || batch.AI2Configured || len(batch.Forecasts) != 0 || calls.Load() != 0 {
		t.Fatal("watchlist poll started a price read with no provider configured", batch, calls.Load())
	}
	for _, route := range []string{
		"/api/ai-strategy?view=report&" + query,
		"/api/ai-strategy/forecast-at?" + query + "&t=13:00",
		"/api/ai-strategy/forecast-at?" + query + "&t=13:05",
		batchRoute + date + "&detail=FESH",
	} {
		var view aiForecastAtResp
		if strings.HasPrefix(route, batchRoute) {
			read(route, &batch)
			view = batch.Forecasts["FESH"]
		} else {
			read(route, &view)
		}
		if view.Enabled || view.AI2Configured || view.Day != date || view.Ticker != "FESH" ||
			len(view.Bars) != 2 || view.ForecastSource == nil || view.ForecastSource.Issue != "forecast_provider_disabled" ||
			len(view.Forecast)+len(view.Forecast2)+len(view.Forecast3) != 0 || view.AI2Rec != nil || view.Plan != nil {
			t.Fatalf("%s lost prices or gained forecast output: %+v", route, view)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("charts made %d reads of the same closed session", calls.Load())
	}
}

func replaceIndependentPublication(t *testing.T, a *AI2, day time.Time) {
	t.Helper()
	raw, err := os.ReadFile(a.path)
	if err != nil {
		t.Fatal(err)
	}
	var current ai2File
	if err := json.Unmarshal(raw, &current); err != nil {
		t.Fatal(err)
	}
	old := current.Tickers["FESH"]
	oldRaw, err := json.Marshal(ai2ArchivedPublication{Ticker: "FESH", Record: old})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(filepath.Dir(a.path), "predictions.history", day.Format(time.DateOnly), "FESH")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "1300.json"), oldRaw, 0600); err != nil {
		t.Fatal(err)
	}
	next := old
	next.AsOf = old.AsOf.Add(15 * time.Minute)
	next.SourceBar = next.AsOf.Add(-15 * time.Minute)
	next.ValidUntil = next.AsOf.Add(30 * time.Minute)
	published := next.AsOf.Add(3 * time.Minute)
	next.PublishedAt = &published
	next.Forecast = []AI2Point{{Time: next.AsOf.Add(15 * time.Minute), Price: 74, Lo: 73, Hi: 75}}
	current.Tickers["FESH"] = next
	current.GeneratedAt = published.Format(time.RFC3339)
	raw, err = json.Marshal(current)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(a.path, raw, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestIndependentAI2SliderReadsThePublicationAvailableAtItsTime(t *testing.T) {
	d, day, _ := independentAI2Fixture(t)
	replaceIndependentPublication(t, d.ai2, day)
	h := d.handler()
	for _, tc := range []struct {
		minute, issue string
		price         float64
		archived      bool
	}{
		{minute: "10:30", issue: "prediction_archive_gap"},
		{minute: "13:01", issue: "prediction_after_selected_time"},
		{minute: "13:05", price: 72, archived: true},
		{minute: "13:16", price: 73, archived: true},
		{minute: "13:18", price: 74},
		{minute: "13:45", issue: "prediction_expired"},
	} {
		t.Run(tc.minute, func(t *testing.T) {
			path := "/api/ai-strategy/forecast-at?ticker=FESH&day=" + day.Format(time.DateOnly) + "&t=" + tc.minute
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
			var result aiForecastAtResp
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || w.Code != http.StatusOK || len(result.Bars) != 2 || result.AI2Issue != tc.issue {
				t.Fatalf("unexpected response %d: %s (%v)", w.Code, w.Body.String(), err)
			}
			if tc.issue != "" {
				if result.AI2Rec != nil || len(result.Forecast2) != 0 {
					t.Fatal("unavailable publication produced chart data", result)
				}
				return
			}
			model := result.AI2Rec
			if model == nil || model.Archived != tc.archived || model.PublishedAt == nil || model.ExecutionApproval != "research_only" ||
				len(result.Forecast2) == 0 || result.Forecast2[0].Price != tc.price || result.Plan != nil {
				t.Fatal("chart lost publication identity or price", result)
			}
		})
	}
	at := day.Add(13*time.Hour + 5*time.Minute)
	module, forecast := ai2ResultsAt(d.ai2, "FESH", at, nil)
	latest := d.ai2.RecommendationByTickerAt("FESH", at)
	if module.Signal != strategy.Hold || forecast.Signal != strategy.Hold || latest == nil || !latest.AsOf.Equal(day.Add(13*time.Hour+15*time.Minute)) {
		t.Fatal("archived publication reached the execution path", module, forecast)
	}
}

func TestSandboxAI2ChartUsesResearchWithoutReplacingTradingInput(t *testing.T) {
	d, day, _ := independentAI2Fixture(t)
	raw, err := os.ReadFile(d.ai2.path)
	if err != nil {
		t.Fatal(err)
	}
	var file ai2File
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	r := file.Tickers["FESH"]
	r.ForecastQuality.InputContract = ai2.SandboxHistoryContract
	r.ValidationStatus = "unvalidated"
	r.ExpectedReturn = .03
	r.Direction = -1
	r.Forecast[0].Price = 72.5
	d.ai2.chartResearch = NewAI2(filepath.Join(filepath.Dir(d.ai2.path), "predictions.sandbox.json"), 0)
	for _, tc := range []struct {
		name          string
		legacyHasPath bool
		edit          func(*AI2Rec)
		wantPrice     float64
	}{
		{"verified research point", false, func(*AI2Rec) {}, 72.5},
		{"weak horizon falls back", true, func(r *AI2Rec) { delete(r.ForecastQuality.Horizons, 1) }, 72},
		{"approved record in research file is ignored", true, func(r *AI2Rec) { r.ExecutionApproval = "approved" }, 72},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := r
			rec.ForecastQuality = ai2ForecastQualityFixture(1, 2)
			rec.ForecastQuality.InputContract = ai2.SandboxHistoryContract
			tc.edit(&rec)
			if !tc.legacyHasPath {
				var primary ai2File
				if err := json.Unmarshal(raw, &primary); err != nil {
					t.Fatal(err)
				}
				legacy := primary.Tickers["FESH"]
				legacy.ForecastQuality.Status = "no_verified_horizons"
				primary.Tickers["FESH"] = legacy
				writeAI2PublicationFixture(t, d.ai2.path, primary)
			} else if err := os.WriteFile(d.ai2.path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			file.Tickers["FESH"] = rec
			writeAI2PublicationFixture(t, d.ai2.chartResearch.path, file)
			at := day.Add(13*time.Hour + 5*time.Minute)
			w := httptest.NewRecorder()
			query := "/api/ai-strategy/forecast-at?ticker=FESH&t=13:05&day=" + day.Format(time.DateOnly)
			d.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, query, nil))
			var got aiForecastAtResp
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK ||
				len(got.Forecast2) != 2 || got.Forecast2[0].Price != tc.wantPrice {
				t.Fatalf("unexpected chart response %d: %s (%v)", w.Code, w.Body, err)
			}
			if got.AI2Rec == nil || got.AI2Rec.ExpectedReturn != .01 || got.AI2Rec.Direction != 1 {
				t.Fatal("chart replaced the primary module's direction or return", got.AI2Rec)
			}
			publication := got.AI2Rec.ForecastPublication
			if !tc.legacyHasPath {
				if publication == nil || publication.ExpectedReturn != .03 || publication.Forecast[0].Price != tc.wantPrice {
					t.Fatal("chart lost the research forecast's publication", publication)
				}
			} else if publication != nil {
				t.Fatal("primary forecast was mislabeled as a separate publication", publication)
			}
			current := d.ai2.RecommendationByTickerAt("FESH", at)
			module, forecast := ai2ResultsAt(d.ai2, "FESH", at, nil)
			if current == nil || current.ExpectedReturn != .01 || module.Signal != strategy.Hold || forecast.Signal != strategy.Hold {
				t.Fatal("research publication changed the trading input", current, module, forecast)
			}
		})
	}
}

func TestMarketAI2ResearchPathKeepsScreenedForecastSeparate(t *testing.T) {
	d, day, _ := independentAI2Fixture(t)
	raw, err := os.ReadFile(d.ai2.path)
	if err != nil {
		t.Fatal(err)
	}
	var file ai2File
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	row := file.Tickers["FESH"]
	row.ForecastQuality.InputContract = ai2.SandboxHistoryContract
	row.ForecastQuality.Status = "no_verified_horizons"
	row.ValidationStatus = "unvalidated"
	row.SourceClose = 72
	row.Forecast = nil
	file.Tickers["FESH"] = row
	d.ai2.chartResearch = NewAI2(filepath.Join(filepath.Dir(d.ai2.path), "predictions.sandbox.json"), 0)
	writeAI2PublicationFixture(t, d.ai2.chartResearch.path, file)
	raw, err = os.ReadFile(d.ai2.chartResearch.path)
	if err != nil {
		t.Fatal(err)
	}
	var publication struct {
		ai2File
		Tickers map[string]json.RawMessage `json:"tickers"`
	}
	if err := json.Unmarshal(raw, &publication); err != nil {
		t.Fatal(err)
	}
	var record map[string]json.RawMessage
	if err := json.Unmarshal(publication.Tickers["FESH"], &record); err != nil {
		t.Fatal(err)
	}
	closeAt := row.AsOf.Add(30 * time.Minute)
	points, err := json.Marshal([]AI2Point{{Time: closeAt, Price: 73}, {Time: closeAt.Add(15 * time.Minute), Price: 74}})
	if err != nil {
		t.Fatal(err)
	}
	record["market_research_path"] = points
	publication.Tickers["FESH"], err = json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	raw, err = json.Marshal(publication)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(d.ai2.chartResearch.path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	at := day.Add(13*time.Hour + 5*time.Minute)
	phase := chartTradingPhase{from: row.SourceBar, until: closeAt}
	market := d.ai2.marketResearchPath("FESH", at, phase, chartCloseSeries{row.AsOf.UnixNano(): 72})
	if len(market) != 2 || market[0].Price != 72 || market[1].Price != 73 || !market[1].Time.Equal(closeAt) {
		t.Fatalf("invalid market research path: %+v", market)
	}
	direct := newSandboxAI2(d.ai2.path, 0)
	if points := direct.marketResearchPath("FESH", at, phase, chartCloseSeries{row.AsOf.UnixNano(): 72}); len(points) != 2 || points[1] != market[1] {
		t.Fatal("the default Sandbox store did not supply its market path", points)
	}
	if expired := direct.marketResearchPath("FESH", row.ValidUntil, phase, nil); len(expired) != 0 {
		t.Fatal("the market path accepted an expired forecast", expired)
	}
	if disputed := d.ai2.marketResearchPath("FESH", at, phase, chartCloseSeries{row.AsOf.UnixNano(): 71}); len(disputed) != 0 {
		t.Fatal("market path accepted a disputed source price", disputed)
	}
	research, issue := d.ai2.chartResearch.chartRecommendation("FESH", at)
	if research == nil || issue != "" {
		t.Fatal("missing research publication", issue)
	}
	if points, issue := research.forecastAt(at); len(points) != 0 || issue != "no_verified_horizons" || research.entryEligible(at) {
		t.Fatal("market path leaked into the screened forecast", points, issue)
	}
	public, err := json.Marshal(research)
	if err != nil || strings.Contains(string(public), "market_research_path") {
		t.Fatal("market path escaped the market endpoint", err)
	}
}

func writeAI2PublicationFixture(t *testing.T, path string, file ai2File) {
	t.Helper()
	raw, err := json.Marshal(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
}

func ai2OutcomeFixture(t *testing.T) (*dashboard, time.Time) {
	t.Helper()
	d, day, _ := independentAI2Fixture(t)
	at := day.Add(13 * time.Hour)
	source, err := os.ReadFile(d.ai2.path)
	if err != nil {
		t.Fatal(err)
	}
	var file ai2File
	if err := json.Unmarshal(source, &file); err != nil {
		t.Fatal(err)
	}
	record := file.Tickers["FESH"]
	record.SourceClose, record.ExpectedHorizonMinutes = 71, 15
	file.Tickers["FESH"] = record
	writeAI2PublicationFixture(t, d.ai2.path, file)
	d.SetHistoryClient(selectedHistorySource(func(_ context.Context, ticker string, minutes int, from, _ time.Time) ([]moex.Candle, error) {
		if ticker != "FESH" || minutes != 5 || !from.Equal(day) {
			return nil, nil
		}
		return []moex.Candle{
			{Begin: at.Add(-5 * time.Minute), Open: 70, High: 72, Low: 69, Close: 71, Volume: 500},
			{Begin: at, Open: 71, High: 72, Low: 70, Close: 71.5, Volume: 500},
			{Begin: at.Add(10 * time.Minute), Open: 72, High: 75, Low: 72, Close: 74, Volume: 400},
			// Starts at the second forecast's target clock. Its close is later.
			{Begin: at.Add(30 * time.Minute), Open: 75, High: 76, Low: 74, Close: 75, Volume: 400},
		}, nil
	}))
	return d, day
}

func TestAI2OutcomesUseExactCandleCloseAndRetainForecast(t *testing.T) {
	d, day := ai2OutcomeFixture(t)
	route := "/api/ai-strategy/forecast-at?ticker=FESH&day=" + day.Format(time.DateOnly) + "&t=13:05"
	w := httptest.NewRecorder()
	d.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, route, nil))
	var result aiForecastAtResp
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || w.Code != http.StatusOK ||
		result.AI2Rec == nil || len(result.AI2Rec.Outcomes) != 2 || len(result.Forecast2) != 2 {
		t.Fatalf("unexpected response %d: %s (%v)", w.Code, w.Body, err)
	}
	first, second := result.AI2Rec.Outcomes[0], result.AI2Rec.Outcomes[1]
	module := result.AI2Rec.ModuleOutcome
	if module == nil || module.Status != "observed" || module.Minutes != 15 ||
		module.ExpectedReturnPct == nil || *module.ExpectedReturnPct != 1 ||
		module.ActualReturnPct == nil || math.Abs(*module.ActualReturnPct-(74.0/71-1)*100) > 1e-10 ||
		module.DirectionMatches == nil || !*module.DirectionMatches {
		t.Fatal("module outcome differs from the original return horizon", module)
	}
	if first.Status != "observed" || first.Price != 72 || first.Actual != 74 ||
		first.Error == nil || *first.Error != 2 || first.FlatError == nil || *first.FlatError != 3 ||
		first.FlatComparison != "lower_error" || second.FlatComparison != "" ||
		first.Inside == nil || *first.Inside || first.Minutes != 15 ||
		second.Status != "close_unavailable" || second.Error != nil || second.Actual != 0 || second.Minutes != 30 {
		t.Fatalf("forecast prices, observations or comparisons changed: %+v, %+v", first, second)
	}
}

func TestAI2ChartWithholdsPathWithRevisedSourceOnEverySurface(t *testing.T) {
	d, day := ai2OutcomeFixture(t)
	asOf := day.Add(13 * time.Hour)
	d.SetHistoryClient(selectedHistorySource(func(_ context.Context, _ string, _ int, _, _ time.Time) ([]moex.Candle, error) {
		return []moex.Candle{
			{Begin: asOf.Add(-5 * time.Minute), Open: 70, High: 73, Low: 69, Close: 72, Volume: 500},
			{Begin: asOf, Open: 72, High: 73, Low: 71, Close: 72.5, Volume: 500},
		}, nil
	}))
	read := func(route string, out any) {
		t.Helper()
		w := httptest.NewRecorder()
		d.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, route+"&day="+day.Format(time.DateOnly), nil))
		if err := json.Unmarshal(w.Body.Bytes(), out); w.Code != http.StatusOK || err != nil {
			t.Fatalf("unexpected response for %s: %d %v", route, w.Code, err)
		}
	}
	var slider aiForecastAtResp
	var report aiTickerForecast
	var market struct{ Forecasts map[string]aiTickerForecast }
	read("/api/ai-strategy/forecast-at?ticker=FESH&t=13:05", &slider)
	read("/api/ai-strategy?view=report&ticker=FESH", &report)
	read("/api/ai-strategy/forecasts?tickers=FESH&detail=FESH", &market)
	for _, view := range []aiTickerForecast{slider.aiTickerForecast, report, market.Forecasts["FESH"]} {
		if len(view.Bars) != 2 || len(view.Forecast2) != 0 || view.AI2ForecastIssue != "source_revised" {
			t.Fatalf("revised reference was still plotted or removed the actual prices: %+v", view)
		}
		rec := view.AI2Rec
		if rec == nil || rec.SourceClose != 71 || rec.ModuleOutcome == nil || rec.ModuleOutcome.Status != "source_revised" ||
			len(rec.Outcomes) != 2 || rec.Outcomes[0].Status != "source_revised" || rec.Outcomes[0].Error != nil {
			t.Fatalf("original publication or revision diagnosis lost: %+v", rec)
		}
	}
}

func TestAI2ChartPreservesEquivalentExchangePriceAcrossDecoders(t *testing.T) {
	d, day := ai2OutcomeFixture(t)
	at := day.Add(13 * time.Hour)
	bar := func(price float64) aistrat.BarRecord {
		return aistrat.BarRecord{Ticker: "FESH", Bar: aistrat.Bar{
			Time: at.Add(-5 * time.Minute), DurationMinutes: 5, Close: price, Volume: 100,
		}}
	}
	for _, tc := range []struct {
		name  string
		price float64
		issue string
	}{
		{"adjacent floating point encoding", math.Nextafter(71, 0), ""},
		{"one kopeck different", 70.99, forecastSourceCloseConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			selected := at.Add(5 * time.Minute)
			brokerOnly := mergeChartHistory(nil, []aistrat.BarRecord{bar(tc.price)}, "FESH", day.Format(time.DateOnly), selected)
			if tc.issue == "" {
				if _, points, _, issue := d.ai2ForecastForChart("FESH", selected, brokerOnly.closes, selected); issue != "" || len(points) != 2 {
					t.Fatalf("equivalent closing price lost the AI2 curve: %s %+v", issue, points)
				}
			}
			merged := mergeChartHistory([]aistrat.BarRecord{bar(71)}, []aistrat.BarRecord{bar(tc.price)},
				"FESH", day.Format(time.DateOnly), selected)
			view, points, _, issue := d.ai2ForecastForChart("FESH", selected, merged.closes, selected)
			if issue != tc.issue || view == nil || view.SourceIssue != tc.issue || (len(points) == 0) != (tc.issue != "") {
				t.Fatalf("unexpected source decision: %s %+v %+v", issue, view, points)
			}
		})
	}
}

func TestAI2ModuleOutcomeUsesArchivedHorizonWhenPricePathIsUnavailable(t *testing.T) {
	d, day := ai2OutcomeFixture(t)
	replaceIndependentPublication(t, d.ai2, day)
	at := day.Add(13 * time.Hour)
	d.SetHistoryClient(selectedHistorySource(func(_ context.Context, _ string, _ int, _, _ time.Time) ([]moex.Candle, error) {
		return []moex.Candle{
			{Begin: at.Add(-5 * time.Minute), Open: 70, High: 71, Low: 70, Close: 71, Volume: 100},
			{Begin: at.Add(10 * time.Minute), Open: 72, High: 74, Low: 72, Close: 74, Volume: 100},
		}, nil
	}))
	path := filepath.Join(filepath.Dir(d.ai2.path), "predictions.history", day.Format(time.DateOnly), "FESH", "1300.json")
	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var archived ai2ArchivedPublication
	if err := json.Unmarshal(source, &archived); err != nil {
		t.Fatal(err)
	}
	archived.Record.Forecast = nil
	archived.Record.ForecastQuality.Status = "no_verified_horizons"
	raw, err := json.Marshal(archived)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	dayStr := day.Format(time.DateOnly)
	h := d.handler()
	for name, route := range map[string]string{
		"forecast": "/api/ai-strategy/forecast-at?ticker=FESH&day=" + dayStr + "&t=13:05",
		"report":   "/api/ai-strategy?view=report&ticker=FESH&day=" + dayStr,
		"market":   "/api/ai-strategy/forecasts?tickers=FESH&detail=FESH&day=" + dayStr,
	} {
		t.Run(name, func(t *testing.T) {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, route, nil))
			var body struct {
				aiTickerForecast
				Forecasts map[string]aiTickerForecast `json:"forecasts"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != http.StatusOK {
				t.Fatalf("cannot read chart: %d %v", w.Code, err)
			}
			view := body.aiTickerForecast
			if name == "market" {
				view = body.Forecasts["FESH"]
			}
			if view.AI2Rec == nil || !view.AI2Rec.Archived || len(view.Forecast2) != 0 ||
				view.AI2ForecastIssue != "no_verified_horizons" {
				t.Fatal("archived publication or forecast status was lost", view)
			}
			if row := view.AI2Rec.ModuleOutcome; row == nil || row.Status != "observed" || row.Minutes != 15 {
				t.Fatal("archived module lost its recorded horizon or exact close", row)
			}
		})
	}
}

func TestAI2ModuleOutcomeWithholdsUnauditedResults(t *testing.T) {
	d, day := ai2OutcomeFixture(t)
	at := day.Add(13 * time.Hour)
	record, _, _, _ := d.ai2.chartForecast("FESH", at.Add(5*time.Minute))
	if record == nil {
		t.Fatal("missing fixture")
	}
	target := at.Add(30 * time.Minute)
	record.ExpectedHorizonMinutes = 30
	for _, tc := range []struct {
		name string
		edit func(*ai2ChartRecord, chartCloseSeries) time.Time
		want string
	}{
		{"legacy publication", func(r *ai2ChartRecord, _ chartCloseSeries) time.Time { r.SourceClose = 0; return target }, "metadata_unavailable"},
		{"phase limit", func(r *ai2ChartRecord, _ chartCloseSeries) time.Time {
			r.phase.until = at.Add(20 * time.Minute)
			return target
		}, "forecast_range_no_remaining_time"},
		{"late publication", func(r *ai2ChartRecord, _ chartCloseSeries) time.Time { r.publishedAt = target; return target }, "late_publication"},
		{"unclosed", func(_ *ai2ChartRecord, _ chartCloseSeries) time.Time { return target.Add(-time.Second) }, "pending"},
		{"corrected anchor", func(_ *ai2ChartRecord, closes chartCloseSeries) time.Time { closes[at.UnixNano()]++; return target }, "source_revised"},
		{"conflicting anchor", func(_ *ai2ChartRecord, closes chartCloseSeries) time.Time { closes[at.UnixNano()] = 0; return target }, "source_close_conflict"},
		{"missing interval", func(_ *ai2ChartRecord, closes chartCloseSeries) time.Time {
			delete(closes, at.Add(15*time.Minute).UnixNano())
			return target
		}, "close_unavailable"},
		{"disputed interval", func(_ *ai2ChartRecord, closes chartCloseSeries) time.Time {
			closes[at.Add(15*time.Minute).UnixNano()] = 0
			return target
		}, "outcome_close_conflict"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			copy := *record
			value := *record.AI2Rec
			copy.AI2Rec = &value
			closes := chartCloseSeries{at.UnixNano(): 71, at.Add(15 * time.Minute).UnixNano(): 72, target.UnixNano(): 73}
			now := tc.edit(&copy, closes)
			copy.setOutcomes(closes, now)
			if row := copy.ModuleOutcome; row == nil || row.Status != tc.want || row.ActualReturnPct != nil || row.DirectionMatches != nil {
				t.Fatalf("unconfirmed result returned: %+v", row)
			}
			if tc.want == "source_revised" || tc.want == "source_close_conflict" {
				if len(copy.Outcomes) != len(record.Forecast) || len(copy.Outcomes) == 0 {
					t.Fatal("missing forecast targets from original publication")
				}
				for _, row := range copy.Outcomes {
					if row.Status != tc.want || row.Actual != 0 || row.Error != nil ||
						row.Inside != nil || row.FlatError != nil || row.FlatComparison != "" || row.PublicationReference != nil {
						t.Fatalf("uncertain input received an accuracy result: %+v", row)
					}
				}
			}
		})
	}
}

func TestAI2OutcomeIgnoresFutureAndAmbiguousCloses(t *testing.T) {
	d, day, _ := independentAI2Fixture(t)
	at := day.Add(13 * time.Hour)
	record, _, _, _ := d.ai2.chartForecast("FESH", at.Add(5*time.Minute))
	if record == nil {
		t.Fatal("fixture publication missing")
	}
	bar := func(at time.Time, price float64) aistrat.BarRecord {
		return aistrat.BarRecord{Ticker: "FESH", Bar: aistrat.Bar{Time: at, DurationMinutes: 5, Close: price, Volume: 200}}
	}
	bars := []aistrat.BarRecord{bar(at.Add(-5*time.Minute), 71), bar(at.Add(10*time.Minute), 72), bar(at.Add(25*time.Minute), 73)}
	check := func(now time.Time) {
		closes := mergeChartHistory(bars, nil, "FESH", at.Format(time.DateOnly), now).closes
		record.setOutcomes(closes, now)
	}
	check(at.Add(14 * time.Minute))
	if record.Outcomes[0].Status != "pending" || record.Outcomes[0].Actual != 0 ||
		record.Outcomes[0].FlatComparison != "" || record.Outcomes[1].Status != "pending" {
		t.Fatal("future observation leaked")
	}
	bars = append(bars, bar(at.Add(10*time.Minute), 73))
	check(at.Add(30 * time.Minute))
	if first, second := record.Outcomes[0], record.Outcomes[1]; first.Status != "outcome_close_conflict" ||
		first.Actual != 0 || first.Error != nil || first.Inside != nil || first.FlatComparison != "" ||
		second.Status != "observed" || second.Error == nil || *second.Error != 0 ||
		second.Inside == nil || !*second.Inside || second.FlatComparison != "lower_error" {
		t.Fatal("conflicting closes were accepted or an exact forecast lost its zero error", first, second)
	}
	record.publishedAt = at.Add(15 * time.Minute)
	bars = bars[:3]
	check(at.Add(30 * time.Minute))
	if record.Outcomes[0].Status != "late_publication" || record.Outcomes[0].Error != nil || record.Outcomes[0].FlatComparison != "" {
		t.Fatal("late forecast received an accuracy result", record.Outcomes[0])
	}
}

func TestAI2OutcomeComparisonReflectsDisplayedErrors(t *testing.T) {
	d, day, _ := independentAI2Fixture(t)
	at := day.Add(13 * time.Hour)
	record, _, _, _ := d.ai2.chartForecast("FESH", at.Add(5*time.Minute))
	if record == nil || len(record.Forecast) == 0 {
		t.Fatal("fixture publication missing")
	}
	point := record.Forecast[0]
	closes := chartCloseSeries{point.Time.UnixNano(): 71}
	for _, tc := range []struct {
		anchor float64
		want   string
	}{{71, "higher_error"}, {70.000001, "equal_error"}, {73, "lower_error"}, {0, ""}} {
		if tc.anchor == 0 {
			delete(closes, at.UnixNano())
		} else {
			closes[at.UnixNano()] = tc.anchor
		}
		record.setOutcomes(closes, point.Time)
		if row := record.Outcomes[0]; row.Status != "observed" || row.FlatComparison != tc.want ||
			(row.FlatError != nil) != (tc.anchor > 0) {
			t.Fatalf("wrong comparison for anchor %.6f: %+v", tc.anchor, row)
		}
	}
}

func TestAI2OutcomeUsesANewerArchivedCloseAtPublication(t *testing.T) {
	d, day, _ := independentAI2Fixture(t)
	origin := day.Add(13 * time.Hour)
	record, _, _, _ := d.ai2.chartForecast("FESH", origin.Add(5*time.Minute))
	if record == nil || len(record.Forecast) == 0 {
		t.Fatal("fixture publication missing")
	}
	point := record.Forecast[0]
	publication := origin.Add(10*time.Minute + 10*time.Second)
	newer := origin.Add(10 * time.Minute)
	old := origin.Add(4 * time.Minute)
	for _, tc := range []struct {
		name       string
		newerPrice float64
		phaseFrom  time.Time
		now        time.Time
		want       bool
	}{
		{"pre-publication close", 73, origin.Add(-time.Hour), point.Time, true},
		{"conflicting latest close", 0, origin.Add(-time.Hour), point.Time, false},
		{"no recent close", -1, origin.Add(-time.Hour), point.Time, false},
		{"publication outside phase", 73, publication.Add(time.Second), point.Time, false},
		{"target has yet to close", 73, origin.Add(-time.Hour), point.Time.Add(-time.Second), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			closes := chartCloseSeries{origin.UnixNano(): 71, old.UnixNano(): 72,
				publication.Add(time.Second).UnixNano(): 100, point.Time.UnixNano(): 73}
			if tc.newerPrice >= 0 {
				closes[newer.UnixNano()] = tc.newerPrice
			}
			record.publishedAt = publication
			record.phase = chartTradingPhase{from: tc.phaseFrom, until: origin.Add(time.Hour)}
			record.setOutcomes(closes, tc.now)
			row := record.Outcomes[0]
			ref := row.PublicationReference
			if (ref != nil) != tc.want {
				t.Fatalf("unexpected historical reference: %+v", ref)
			}
			if tc.want && (!ref.ClosedAt.Equal(newer) || ref.Price != 73 || ref.Error != 0 ||
				ref.Comparison != "higher_error" || row.FlatComparison != "lower_error") {
				t.Fatalf("historical close did not change the measured comparison: %+v", row)
			}
		})
	}
}

func TestIndependentAI2Browser(t *testing.T) {
	d, day, _ := independentAI2Fixture(t)
	replaceIndependentPublication(t, d.ai2, day)
	checkAI2Browser(t, d, day, "archive")
}

func TestPricesAreIndependentOfAIModelStatusInBrowser(t *testing.T) {
	d, day, _ := independentAI2Fixture(t)
	d.ai2 = nil
	checkAI2Browser(t, d, day, "prices-only")
}

func TestAI2OutcomeBrowser(t *testing.T) {
	d, day := ai2OutcomeFixture(t)
	checkAI2Browser(t, d, day, "outcomes")
}

func TestAI2SourceConflictBrowser(t *testing.T) {
	d, day := ai2OutcomeFixture(t)
	anchor := day.Add(13 * time.Hour)
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	raw, err := cfg.Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	writeDeclaredAIForecastBars(t, raw, anchor.Add(-5*time.Minute), "FESH", []float64{71})
	d.SetAI(aistrat.NewAIStrategy(cfg, nil))
	d.aiChartResearch, err = aistrat.LoadResearchChartForecast()
	if err != nil {
		t.Fatal(err)
	}
	d.br = forecastExchangeBroker{forecastSandboxBroker{&fakeBroker{}, nil}, func(_ context.Context, _ string, _ int, _, _ time.Time) ([]moex.Candle, error) {
		return []moex.Candle{
			{Begin: anchor.Add(-5 * time.Minute), Open: 70, High: 71, Low: 70, Close: 70.5, Volume: 500},
			{Begin: anchor, Open: 71, High: 72, Low: 70, Close: 71.5, Volume: 500},
			{Begin: anchor.Add(10 * time.Minute), Open: 72, High: 75, Low: 72, Close: 74, Volume: 500},
		}, nil
	}}
	checkAI2Browser(t, d, day, "source-conflict")
}

func checkAI2Browser(t *testing.T, d *dashboard, day time.Time, mode string) {
	t.Helper()
	python := os.Getenv("TRADERTIP_CHART_BROWSER_PYTHON")
	if python == "" {
		t.Skip("requires the local Playwright Python runtime")
	}
	server := httptest.NewServer(d.handler())
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, python, "-I", "-B", "research/ai2-independent-chart-2026-11-19/browser.py",
		server.URL, day.Format(time.DateOnly), mode)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("browser verification failed: %v\n%s", err, out)
	} else {
		t.Log(string(out))
	}
}

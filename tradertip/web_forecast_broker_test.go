package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
)

type forecastSandboxBroker struct {
	*fakeBroker
	forecastTestCandleSource
}

func (forecastSandboxBroker) Live() bool { return false }

func TestAIReportUsesBrokerCandlesEvenWhenPriceRangeIsUnavailable(t *testing.T) {
	d, day, _ := independentAI2Fixture(t)
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	d.SetAI(aistrat.NewAIStrategy(cfg, func(string) {}))
	var err error
	d.aiChartResearch, err = aistrat.LoadResearchChartForecast()
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	d.br = forecastSandboxBroker{&fakeBroker{}, func(_ context.Context, ticker string, minutes int, from, to time.Time) ([]moex.Candle, error) {
		calls++
		if ticker != "FESH" || minutes != 5 || !from.Equal(day) || !to.Equal(day.AddDate(0, 0, 1)) {
			t.Fatalf("wrong chart request %s %d %s %s", ticker, minutes, from, to)
		}
		at := day.Add(13 * time.Hour)
		return []moex.Candle{
			{Begin: at.Add(-5 * time.Minute), Open: 71, High: 71, Low: 71, Close: 71, Volume: 10},
			{Begin: at, Open: 71.5, High: 71.5, Low: 71.5, Close: 71.5, Volume: 10},
		}, nil
	}}
	handler := d.handler()
	query := "ticker=FESH&day=" + day.Format(time.DateOnly)
	for _, path := range []string{"/api/ai-strategy?view=report&" + query, "/api/ai-strategy/forecast-at?" + query} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		var out struct {
			Bars                []json.RawMessage
			AI2                 *ai2ChartRecord
			AI2Issue            string
			Forecast2           []AI2Point
			ForecastAlternative *aistrat.ForecastAlternative
			ForecastSource      *aistrat.ForecastSource
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != http.StatusOK {
			t.Fatalf("%s returned %d: %s (%v)", path, w.Code, w.Body, err)
		}
		if len(out.Bars) != 2 || out.AI2 == nil || out.AI2Issue != "" || len(out.Forecast2) != 2 || out.ForecastAlternative != nil {
			t.Fatalf("%s lost independent AI2 or plotted an unsupported price range: %s", path, w.Body)
		}
		if out.ForecastSource == nil || out.ForecastSource.Issue != "forecast_range_window_unavailable" ||
			!strings.Contains(out.ForecastSource.Detail, "2 из 9") || !strings.Contains(out.ForecastSource.Detail, "13:05 МСК") {
			t.Fatalf("%s did not explain the actual broker window: %+v", path, out.ForecastSource)
		}
	}
	if calls != 1 {
		t.Fatalf("expected a single broker history request, got %d", calls)
	}
}

type forecastTestCandleSource func(context.Context, string, int, time.Time, time.Time) ([]moex.Candle, error)

func (s forecastTestCandleSource) Candles(ctx context.Context, ticker string, minutes int, from, to time.Time) ([]moex.Candle, error) {
	return s(ctx, ticker, minutes, from, to)
}

type forecastExchangeBroker struct {
	forecastSandboxBroker
	exchange forecastTestCandleSource
}

func (b forecastExchangeBroker) ExchangeCandles(ctx context.Context, ticker string, minutes int, from, to time.Time) ([]moex.Candle, error) {
	return b.exchange(ctx, ticker, minutes, from, to)
}

func TestForecastRangeKeepsBrokerHistoryAcrossRestart(t *testing.T) {
	day := behaviorMidnight(time.Now()).AddDate(0, 0, -1)
	anchor := day.Add(13 * time.Hour)
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	raw, err := cfg.Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	var brokerBars []moex.Candle
	for i := -16; i < 3; i++ {
		price := 100 + float64(i)/2
		brokerBars = append(brokerBars, moex.Candle{Begin: anchor.Add(time.Duration(i) * 5 * time.Minute),
			Open: price, High: price * 1.01, Low: price * .99, Close: price, Volume: 100, VolumeUnit: moex.VolumeLots})
	}
	var localCloses []float64
	for _, bar := range brokerBars[10:16] {
		localCloses = append(localCloses, bar.Close)
	}
	writeDeclaredAIForecastBars(t, raw, brokerBars[10].Begin, "BSPB", localCloses)
	model, err := aistrat.LoadResearchChartForecast()
	if err != nil {
		t.Fatal(err)
	}
	snapshot := filepath.Join(t.TempDir(), "snapshot.json")
	read := func(candles []moex.Candle, readErr error) aiForecastAtResp {
		t.Helper()
		var calls atomic.Int32
		source := forecastExchangeBroker{
			forecastSandboxBroker: forecastSandboxBroker{fakeBroker: &fakeBroker{}},
			exchange: func(_ context.Context, ticker string, minutes int, from, to time.Time) ([]moex.Candle, error) {
				calls.Add(1)
				return candles, readErr
			},
		}
		d := &dashboard{
			stocks: []Stock{{Ticker: "BSPB"}}, br: source, snapPath: snapshot,
			ai: aistrat.NewAIStrategy(cfg, nil), aiChartResearch: model,
		}
		w := httptest.NewRecorder()
		path := "/api/ai-strategy/forecast-at?ticker=BSPB&day=" + day.Format(time.DateOnly) + "&t=13:00"
		d.apiAIForecastAtHandler(w, httptest.NewRequest(http.MethodGet, path, nil))
		var view aiForecastAtResp
		if err := json.Unmarshal(w.Body.Bytes(), &view); err != nil || w.Code != http.StatusOK {
			t.Fatalf("read BSPB forecast: %d %v %s", w.Code, err, w.Body.String())
		}
		if calls.Load() != 1 {
			t.Fatalf("chart and forecast fetched the same history %d times", calls.Load())
		}
		return view
	}
	initial := read(brokerBars, nil)
	if initial.ForecastAlternative == nil || len(initial.ForecastAlternative.Points) != 13 || len(initial.Bars) != len(brokerBars) {
		t.Fatalf("expected full broker history and range before restart: bars=%d source=%+v", len(initial.Bars), initial.ForecastSource)
	}
	compare := func(want, got aiForecastAtResp) {
		t.Helper()
		if !reflect.DeepEqual(got.Bars, want.Bars) || !reflect.DeepEqual(got.ForecastAlternative, want.ForecastAlternative) {
			t.Fatalf("startup read replaced the available forecast: bars=%d source=%+v", len(got.Bars), got.ForecastSource)
		}
	}
	compare(initial, read(nil, context.DeadlineExceeded))
	compare(initial, read(nil, nil))
	rejected := read(nil, moex.ErrUnverifiedCandleVenue)
	if len(rejected.Bars) != len(localCloses) || rejected.ForecastSource.Scope != "research_chart_price_range_gaps" {
		t.Fatalf("a rejected source was hidden by the archive: bars=%d source=%+v", len(rejected.Bars), rejected.ForecastSource)
	}
	d := &dashboard{snapPath: snapshot}
	archive := d.brokerChartArchivePath("BSPB", day, time.Now())
	if readBrokerChartArchive(archive, "AFLT", day, day.AddDate(0, 0, 1)) != nil ||
		readBrokerChartArchive(archive, "BSPB", day.AddDate(0, 0, -1), day) != nil ||
		readBrokerChartArchive(archive, "BSPB", day, anchor) != nil {
		t.Fatal("broker chart archive supplied data for a different ticker or date, or after the read boundary")
	}
	corrected := slices.Clone(brokerBars)
	corrected[0].Low, corrected[0].Close = 91, 91.5
	current := read(corrected, nil)
	if current.Bars[0].C != corrected[0].Close {
		t.Fatal("the archive masked a corrected exchange price")
	}
	compare(current, read(nil, context.DeadlineExceeded))
}

func TestForecastAtShowsTheSameBrokerCloseInChartAndComparison(t *testing.T) {
	d, day, _ := independentAI2Fixture(t)
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	raw, err := cfg.Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	anchor := day.Add(13 * time.Hour)
	writeDeclaredAIForecastBars(t, raw, anchor.Add(-15*time.Minute), "FESH", []float64{70, 71, 72})
	d.ai = aistrat.NewAIStrategy(cfg, nil)
	d.aiChartResearch, err = aistrat.LoadResearchChartForecast()
	if err != nil {
		t.Fatal(err)
	}
	unspecified := func(_ context.Context, _ string, _ int, _, _ time.Time) ([]moex.Candle, error) {
		t.Fatal("forecast requested candles without the exchange filter")
		return nil, nil
	}
	d.br = forecastExchangeBroker{forecastSandboxBroker{&fakeBroker{}, unspecified}, func(_ context.Context, _ string, _ int, _, _ time.Time) ([]moex.Candle, error) {
		bars := make([]moex.Candle, 15)
		for i := range bars {
			close := 69 + float64(i)*.25
			bars[i] = moex.Candle{Begin: anchor.Add(time.Duration(i-9) * 5 * time.Minute),
				Open: close, High: close, Low: close, Close: close, Volume: 1000}
		}
		// The sources disagree at the anchor. The following target closes
		// appear only in the broker's history.
		return bars, nil
	}}
	req := httptest.NewRequest(http.MethodGet, "/api/ai-strategy/forecast-at?ticker=FESH&day="+day.Format(time.DateOnly)+"&t=13:05", nil)
	w := httptest.NewRecorder()
	d.apiAIForecastAtHandler(w, req)
	var resp aiForecastAtResp
	if err := json.Unmarshal(w.Body.Bytes(), &resp); w.Code != http.StatusOK || err != nil || len(resp.RangeChecks) == 0 {
		t.Fatalf("comparison not available: %d %v %s", w.Code, err, w.Body.String())
	}
	target := resp.RangeChecks[0]
	byTime := map[string]float64{}
	for _, row := range resp.Bars {
		byTime[row.T[11:16]] = row.C
	}
	if target.Time != "13:10" || target.Actual != 71.5 || byTime[target.Time] != target.Actual {
		t.Fatalf("target price not on the chart: %+v, prices=%v", target, byTime)
	}
	if resp.AI2Rec == nil || len(resp.AI2Rec.Outcomes) == 0 ||
		resp.AI2Rec.Outcomes[0].Status != "source_close_conflict" ||
		resp.AI2Rec.Outcomes[0].Error != nil || resp.AI2Rec.Outcomes[0].Inside != nil ||
		resp.AI2Rec.Outcomes[0].FlatError != nil || resp.AI2Rec.Outcomes[0].PublicationReference != nil {
		t.Fatal("AI2 scored a forecast with disputed input", resp.AI2Rec)
	}
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/ai-strategy/forecast-at?ticker=FESH&day="+day.Format(time.DateOnly)+"&t=13:00", nil)
	d.apiAIForecastAtHandler(w, req)
	var contested aiForecastAtResp
	if err := json.Unmarshal(w.Body.Bytes(), &contested); w.Code != http.StatusOK || err != nil ||
		contested.ForecastSource == nil || contested.ForecastSource.Issue != forecastSourceCloseConflict ||
		contested.ForecastAlternative != nil || len(contested.RangeChecks) != 0 {
		t.Fatalf("disputed close supplied a new price range: HTTP %d, %v, %+v", w.Code, err, contested.ForecastSource)
	}
	seenGap := false
	for _, row := range contested.Bars {
		switch row.T[11:16] {
		case "13:00":
			t.Fatal("disputed price was plotted as fact", row)
		case "13:05":
			seenGap = row.GapBefore && row.C == 71.25
		}
	}
	if !seenGap || !reflect.DeepEqual(resp.Bars, contested.Bars) {
		t.Fatal("chart must break at disputed prices and keep the same observations as the slider moves")
	}
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/ai-strategy/forecast-at?ticker=FESH&day="+day.Format(time.DateOnly)+"&t=09:30", nil)
	d.apiAIForecastAtHandler(w, req)
	var earlier aiForecastAtResp
	if err := json.Unmarshal(w.Body.Bytes(), &earlier); w.Code != http.StatusOK || err != nil ||
		len(earlier.RangeChecks) != 0 || !reflect.DeepEqual(resp.Bars, earlier.Bars) {
		t.Fatal("changing the forecast clock changed the displayed history", w.Code, err, len(earlier.Bars), len(resp.Bars))
	}
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/ai-strategy/forecasts?tickers=FESH&detail=FESH&day="+day.Format(time.DateOnly), nil)
	d.apiAIForecastsHandler(w, req)
	var expanded struct {
		Forecasts map[string]aiTickerForecast
	}
	if err := json.Unmarshal(w.Body.Bytes(), &expanded); w.Code != http.StatusOK || err != nil {
		t.Fatalf("expanded chart did not load: %d %v %s", w.Code, err, w.Body.String())
	}
	for _, row := range expanded.Forecasts["FESH"].Bars {
		if row.T[11:16] == target.Time && row.C == target.Actual {
			return
		}
	}
	t.Fatal("expanded market row did not display the same target closure")
}

func TestPriceRangeCheckComparesClosedCandlesAtTheTarget(t *testing.T) {
	anchor := time.Date(2026, 11, 19, 12, 30, 0, 0, risk.MSK)
	at := func(minutes int) string { return anchor.Add(time.Duration(minutes) * time.Minute).Format(time.RFC3339) }
	alt := &aistrat.ForecastAlternative{Method: aistrat.PriceRangeMethod, Points: []aistrat.ForecastPoint{
		{Time: at(0), Price: 40}, {Time: at(5), Lo: 39, Hi: 41}, {Time: at(30), Lo: 38, Hi: 42},
	}}
	bars := []aistrat.BarRecord{
		{Ticker: "AFLT", Bar: aistrat.Bar{Time: anchor, DurationMinutes: 5, Close: 40.5, Volume: 10}},
		{Ticker: "AFLT", Bar: aistrat.Bar{Time: anchor.Add(5 * time.Minute), DurationMinutes: 5, Close: 90, Volume: 10}},
		{Ticker: "AFLT", Bar: aistrat.Bar{Time: anchor.Add(25 * time.Minute), DurationMinutes: 5, Close: 50, Volume: 10}},
	}
	now := anchor.Add(29 * time.Minute)
	day := anchor.Format(time.DateOnly)
	closes := mergeChartHistory(bars, nil, "AFLT", day, now).closes
	checks := aiRangeChecks(alt, closes, now, "")
	if len(checks) != 2 || checks[0].Status != "observed" || checks[0].Actual != 40.5 ||
		checks[0].Inside == nil || !*checks[0].Inside || checks[0].Miss == nil || *checks[0].Miss != 0 ||
		checks[0].Comparison == nil || *checks[0].Comparison != (aiRangeIntervalComparison{ModelScoreBP: 500, LastCloseScoreBP: 500}) ||
		checks[1].Status != "pending" || checks[1].Actual != 0 || checks[1].Miss != nil || checks[1].Comparison != nil {
		t.Fatalf("matched at the wrong close or leaked a future candle: %+v", checks)
	}
	shifted := aistrat.ForecastAlternative{Method: alt.Method, Points: []aistrat.ForecastPoint{
		alt.Points[0], {Time: at(5), Lo: 41, Hi: 43},
	}}
	closeAt := anchor.Add(5 * time.Minute).UnixNano()
	for _, tc := range []struct {
		actual, model, baseline float64
	}{{42.5, 500, 4250}, {39.5, 4250, 500}} {
		row := aiRangeChecks(&shifted, chartCloseSeries{closeAt: tc.actual}, now, "")[0]
		if row.Comparison == nil || *row.Comparison != (aiRangeIntervalComparison{ModelScoreBP: tc.model, LastCloseScoreBP: tc.baseline}) {
			t.Fatalf("range and benchmark did not use the same width and target: %+v", row.Comparison)
		}
	}
	for _, tc := range []struct{ actual, miss float64 }{{42.5, 1.5}, {38.25, -.75}, {39, 0}, {41, 0}} {
		first := aiRangeChecks(alt, chartCloseSeries{anchor.Add(5 * time.Minute).UnixNano(): tc.actual}, now, "")[0]
		if first.Status != "observed" || first.Miss == nil || *first.Miss != tc.miss ||
			first.Inside == nil || *first.Inside != (tc.miss == 0) {
			t.Fatalf("wrong distance for %.2f: %+v", tc.actual, first)
		}
	}
	conflict := bars[0]
	conflict.Bar.Close = 40.6
	closes = mergeChartHistory(bars, []aistrat.BarRecord{conflict}, "AFLT", day, now).closes
	if checks := aiRangeChecks(alt, closes, now, ""); checks[0].Status != "outcome_close_conflict" ||
		checks[0].Actual != 0 || checks[0].Inside != nil || checks[0].Miss != nil || checks[0].Comparison != nil {
		t.Fatal("conflicting closes were treated as observed", checks[0])
	}
	origin := bars[0]
	origin.Bar.Time = anchor.Add(-5 * time.Minute)
	origin.Bar.Close = 40
	other := origin
	other.Bar.Close = 40.1
	closes = mergeChartHistory(append(bars, origin), []aistrat.BarRecord{other}, "AFLT", day, now).closes
	if checks := aiRangeChecks(alt, closes, now, ""); checks[0].Status != "source_close_conflict" ||
		checks[0].Actual != 0 || checks[0].Inside != nil || checks[0].Miss != nil || checks[0].Comparison != nil || checks[1].Status != "pending" {
		t.Fatal("range was scored with disputed input or future target", checks)
	}
}

func TestAIChartMarksMissingCandleAcrossSurfaces(t *testing.T) {
	d, day, _ := independentAI2Fixture(t)
	date := day.Format(time.DateOnly)
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	start := day.Add(13*time.Hour + 40*time.Minute)
	d.ai = aistrat.NewAIStrategy(cfg, nil)
	minute := aistrat.Bar{Time: start.Add(3 * time.Minute), DurationMinutes: 1,
		Open: 70, High: 70, Low: 70, Close: 70, Volume: 100}
	nextMinute := minute
	nextMinute.Time = minute.Time.Add(time.Minute)
	if n := d.ai.WriteRawBackfill("FESH", []aistrat.Bar{minute, nextMinute}, ""); n != 2 {
		t.Fatalf("wrote %d minute bars, want 2", n)
	}
	var err error
	d.aiChartResearch, err = aistrat.LoadResearchChartForecast()
	if err != nil {
		t.Fatal(err)
	}
	d.br = forecastSandboxBroker{&fakeBroker{}, func(_ context.Context, _ string, _ int, _, _ time.Time) ([]moex.Candle, error) {
		var bars []moex.Candle
		for _, offset := range []int{-5, 0, 10, 15} {
			bars = append(bars, moex.Candle{Begin: start.Add(time.Duration(offset) * time.Minute),
				Open: 70, High: 70, Low: 70, Close: 70, Volume: 1000})
		}
		return bars, nil
	}}

	type chart struct {
		Bars []struct {
			GapBefore bool      `json:"gapBefore"`
			ClosedAt  time.Time `json:"closedAt"`
			T         time.Time `json:"t"`
		} `json:"bars"`
	}
	for _, surface := range []struct {
		name, url string
		handle    http.HandlerFunc
	}{
		{"module", "/api/ai-strategy?ticker=FESH&day=" + date, d.apiAIStrategyHandler},
		{"slider", "/api/ai-strategy/forecast-at?ticker=FESH&day=" + date + "&t=13:45", d.apiAIForecastAtHandler},
		{"expanded", "/api/ai-strategy/forecasts?tickers=FESH&detail=FESH&day=" + date, d.apiAIForecastsHandler},
	} {
		t.Run(surface.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			surface.handle(w, httptest.NewRequest(http.MethodGet, surface.url, nil))
			var result struct {
				chart
				Forecasts map[string]chart `json:"forecasts"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &result); w.Code != http.StatusOK || err != nil {
				t.Fatalf("response failed: status %d, error %v", w.Code, err)
			}
			got := result.chart
			if surface.name == "expanded" {
				got = result.Forecasts["FESH"]
			}
			// The minute observation falls inside the 13:40–13:45
			// candle. Only the interval starting at 13:45 is absent.
			want := map[string]bool{"13:40": false, "13:44": false, "13:45": false, "13:55": true, "14:00": false}
			for _, row := range got.Bars {
				at := row.ClosedAt
				if at.IsZero() {
					at = row.T
				}
				stamp := at.In(risk.MSK).Format("15:04")
				if expected, ok := want[stamp]; !ok || expected != row.GapBefore {
					t.Fatalf("unexpected close %s (gap %t), remaining %v", stamp, row.GapBefore, want)
				}
				delete(want, stamp)
			}
			if len(want) != 0 {
				t.Fatalf("missing closes: %v", want)
			}
		})
	}
}

func TestExpandedMarketForecastUsesSelectedAISession(t *testing.T) {
	d, day, _ := independentAI2Fixture(t)
	date := day.Format(time.DateOnly)
	today := time.Now().In(risk.MSK).Format(time.DateOnly)
	open := day.Add(12*time.Hour - 5*time.Minute)
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	raw, err := cfg.Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	writeDeclaredAIForecastBars(t, raw, open, "FESH", []float64{70})
	d.ai = aistrat.NewAIStrategy(cfg, nil)
	d.aiChartResearch, err = aistrat.LoadResearchChartForecast()
	if err != nil {
		t.Fatal(err)
	}
	readDays := map[string]int{}
	d.br = forecastSandboxBroker{&fakeBroker{}, func(_ context.Context, ticker string, minutes int, from, _ time.Time) ([]moex.Candle, error) {
		if ticker != "FESH" || minutes != 5 {
			t.Fatalf("unexpected detail read: %s %d", ticker, minutes)
		}
		readDays[from.Format(time.DateOnly)]++
		if !from.Equal(day) {
			return nil, nil
		}
		bars := make([]moex.Candle, 14)
		for i := range bars {
			close := 70 + float64(i)*.125
			bars[i] = moex.Candle{Begin: open.Add(time.Duration(i) * 5 * time.Minute), Open: close, High: close,
				Low: close, Close: close, Volume: 100}
		}
		return bars, nil
	}}
	read := func(handler http.HandlerFunc, query string, target any) {
		t.Helper()
		w := httptest.NewRecorder()
		handler(w, httptest.NewRequest(http.MethodGet, "/?"+query, nil))
		if err := json.Unmarshal(w.Body.Bytes(), target); w.Code != http.StatusOK || err != nil {
			t.Fatalf("%s: HTTP %d %v %s", query, w.Code, err, w.Body.String())
		}
	}
	var slider aiForecastAtResp
	read(d.apiAIForecastAtHandler, "ticker=FESH&session=latest", &slider)
	if slider.Day != date || slider.MaxBar != "13:05" || len(slider.Bars) != 14 || slider.ForecastAlternative == nil || len(slider.Forecast2) != 2 {
		t.Fatal("invalid comparison fixture", slider.Day, slider.MaxBar, len(slider.Bars), slider.ForecastSource, slider.AI2Issue)
	}
	var report struct {
		Bars                []aiReportBar
		ForecastAlternative *aistrat.ForecastAlternative
		RangeChecks         []aiRangeCheck
	}
	read(d.apiAIStrategyHandler, "view=report&ticker=FESH&session=latest", &report)
	if len(report.Bars) != len(slider.Bars) || len(report.RangeChecks) == 0 ||
		!reflect.DeepEqual(report.RangeChecks, slider.RangeChecks) ||
		!reflect.DeepEqual(report.ForecastAlternative, slider.ForecastAlternative) {
		t.Fatalf("module and slider did not expose the same range and closes: %+v, %+v", report.RangeChecks, slider.RangeChecks)
	}
	for i, bar := range report.Bars {
		if !bar.ClosedAt.Equal(bar.Bar.Time.Add(5*time.Minute)) ||
			bar.ClosedAt.Format(time.RFC3339) != slider.Bars[i].T || bar.Bar.Close != slider.Bars[i].C {
			t.Fatalf("module bar %d disagrees with the slider's close clock: %+v, %+v", i, bar, slider.Bars[i])
		}
	}
	for _, query := range []string{"", "&day=" + date, "&day=" + today} {
		var expanded struct{ Forecasts map[string]aiTickerForecast }
		read(d.apiAIForecastsHandler, "tickers=FESH&detail=FESH"+query, &expanded)
		view := expanded.Forecasts["FESH"]
		if query == "&day="+today {
			if view.Day != today || view.DayShown != "" || len(view.Bars) != 0 || view.AI2Rec != nil {
				t.Fatal("explicit empty day returned another session", view.Day, view.DayShown, len(view.Bars))
			}
			continue
		}
		if query == "" && (view.Day != today || view.DayShown != date) || query != "" && (view.Day != date || view.DayShown != "") {
			t.Fatal("selected date differs from the expected session", query, view.Day, view.DayShown)
		}
		for _, pair := range []struct {
			name string
			row  any
			page any
		}{
			{"bars", view.Bars, slider.Bars}, {"range", view.ForecastAlternative, slider.ForecastAlternative},
			{"range comparison", view.RangeChecks, slider.RangeChecks},
			{"AI2 curve", view.Forecast2, slider.Forecast2}, {"AI2 publication", view.AI2Rec, slider.AI2Rec},
		} {
			if !reflect.DeepEqual(pair.row, pair.page) {
				row, _ := json.Marshal(pair.row)
				page, _ := json.Marshal(pair.page)
				t.Fatalf("%s: expanded row %s %s, forecast page %s", query, pair.name, row, page)
			}
		}
		if view.ForecastSource == nil || !view.ForecastSource.At.Equal(slider.ForecastSource.At) {
			t.Fatal("expanded row and slider used different calculation times", query, view.ForecastSource)
		}
	}
	if readDays[today] != 1 || readDays[date] != 1 || len(readDays) != 2 {
		t.Fatal("market detail did not share the selected-date candle cache", readDays)
	}
}

func TestBrokerForecastChartLoadsAndCachesTheSelectedDate(t *testing.T) {
	today := time.Date(2026, 11, 19, 0, 0, 0, 0, risk.MSK)
	yesterday := today.AddDate(0, 0, -1)
	now := today.Add(22*time.Hour + 3*time.Minute)
	calls := make(map[time.Time]int)
	source := forecastTestCandleSource(func(_ context.Context, ticker string, step int, from, to time.Time) ([]moex.Candle, error) {
		calls[from]++
		if ticker != "AFLT" || step != 5 {
			t.Fatalf("unexpected ticker or interval: %s, %d", ticker, step)
		}
		switch from {
		case yesterday:
			if !to.Equal(today) {
				t.Fatalf("archive request crossed midnight: %s", to)
			}
		case today:
			if !to.Equal(now) {
				t.Fatalf("current request has wrong observation boundary: %s", to)
			}
		default:
			t.Fatalf("request did not begin at midnight Moscow time: %s", from)
		}
		candles := make([]moex.Candle, 0, 44)
		candles = append(candles, moex.Candle{Begin: from.Add(-5 * time.Minute)})
		for i := 0; i < 42; i++ {
			candles = append(candles, moex.Candle{Begin: from.Add(7*time.Hour + time.Duration(i)*5*time.Minute), Close: float64(40 + i)})
		}
		return append(candles, moex.Candle{Begin: to.Truncate(5 * time.Minute)}), nil
	})
	d := &dashboard{}
	for _, day := range []time.Time{today, yesterday, today, yesterday} {
		bars := d.brokerChartBars(context.Background(), source, "AFLT", day, now)
		if len(bars) != 42 || !bars[0].Bar.Time.Equal(day.Add(7*time.Hour)) || bars[0].Bar.DurationMinutes != 5 {
			t.Fatalf("date %s did not return closed morning bars: got %d", day, len(bars))
		}
	}
	if calls[today] != 1 || calls[yesterday] != 1 {
		t.Fatalf("date cache fetched the same session twice: %v", calls)
	}
}

func TestBrokerForecastChartKeepsReadWhenFirstBrowserLeaves(t *testing.T) {
	day := time.Date(2026, 11, 19, 0, 0, 0, 0, risk.MSK)
	now := day.AddDate(0, 0, 1).Add(13 * time.Hour)
	lifetime, stop := context.WithCancel(context.Background())
	defer stop()
	d := &dashboard{ctx: lifetime}
	first, disconnect := context.WithCancel(lifetime)
	defer disconnect()
	started, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	source := forecastTestCandleSource(func(ctx context.Context, _ string, _ int, _, _ time.Time) ([]moex.Candle, error) {
		if calls.Add(1) == 1 {
			close(started)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-release:
			return []moex.Candle{{Begin: day.Add(10 * time.Hour), Close: 42}}, nil
		}
	})
	begin := func(ctx context.Context) <-chan []aistrat.BarRecord {
		result := make(chan []aistrat.BarRecord, 1)
		go func() { result <- d.brokerChartBars(ctx, source, "AFLT", day, now) }()
		return result
	}
	firstResult := begin(first)
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("broker read did not start")
	}
	disconnect()
	select {
	case bars := <-firstResult:
		if len(bars) != 0 {
			t.Fatal("disconnected browser received bars", bars)
		}
	case <-time.After(time.Second):
		t.Fatal("disconnected browser is still waiting")
	}
	secondResult := begin(lifetime)
	close(release)
	select {
	case bars := <-secondResult:
		if len(bars) != 1 || bars[0].Bar.Close != 42 || calls.Load() != 1 {
			t.Fatalf("second browser lost the shared history: %d bars and %d broker reads", len(bars), calls.Load())
		}
	case <-time.After(time.Second):
		t.Fatal("second browser did not receive the shared read")
	}
}

func TestBrokerForecastChartRetriesAnEmptyArchiveRead(t *testing.T) {
	day := time.Date(2026, 11, 19, 0, 0, 0, 0, risk.MSK)
	now := day.AddDate(0, 0, 1).Add(time.Hour)
	calls := 0
	source := forecastTestCandleSource(func(context.Context, string, int, time.Time, time.Time) ([]moex.Candle, error) {
		calls++
		if calls == 1 {
			return nil, nil
		}
		return []moex.Candle{{Begin: day.Add(10 * time.Hour), Close: 42}}, nil
	})
	d := &dashboard{}
	if bars := d.brokerChartBars(context.Background(), source, "AFLT", day, now); len(bars) != 0 {
		t.Fatal("empty response unexpectedly returned bars", bars)
	}
	if bars := d.brokerChartBars(context.Background(), source, "AFLT", day, now.Add(6*time.Second)); len(bars) != 1 || calls != 2 {
		t.Fatalf("archived session stayed empty after the retry interval: %d bars, %d reads", len(bars), calls)
	}
}

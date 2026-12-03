package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

func webForecastAvailabilityFixture(t *testing.T) (*dashboard, time.Time) {
	t.Helper()
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	cfg.Reversal.Enabled = false
	ai := aistrat.NewAIStrategy(cfg, func(string) {})
	now := time.Now().In(mskZone)
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, mskZone).AddDate(0, 0, -2)
	root, err := cfg.Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	prices := make([]float64, 60)
	for i := range prices {
		prices[i] = 100 + float64(i)*.001
	}
	writeDeclaredAIForecastDay(t, root, day, "SBER", prices)
	if n, err := ai.TrainForecastNet(); err != nil || n != 19 {
		t.Fatal("actual synthetic fit", n, err)
	}
	return &dashboard{ai: ai, ctx: context.Background(), stocks: []Stock{{Ticker: "SBER", Name: "Synthetic SBER"}}}, day
}

func TestAITrainingMetadataUsesFittedExamples(t *testing.T) {
	read := func(ai *aistrat.AIStrategy, route string) aistrat.ModelInfo {
		t.Helper()
		d := &dashboard{ai: ai, ctx: context.Background()}
		w := httptest.NewRecorder()
		d.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, route, nil))
		var body struct {
			Info aistrat.ModelInfo `json:"info"`
		}
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &body) != nil {
			t.Fatalf("%s failed: %d %s", route, w.Code, w.Body.String())
		}
		return body.Info
	}
	classifier, _, testDay, trainDay := enabledModulesAI(t, t.TempDir(), nil)
	result := classifier.LabelAllAndRetrain()
	if result.Error != "" || !result.ModelUpdated || result.Train <= 0 || result.Val <= 0 {
		t.Fatal(result)
	}
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	ai := aistrat.NewAIStrategy(cfg, nil)
	root, err := cfg.Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	first := time.Now().In(mskZone).AddDate(0, 0, -6)
	for offset, count := range []int{60, 64, 49} {
		prices := make([]float64, count)
		for i := range prices {
			prices[i] = 100 + float64(i)*.001
		}
		writeDeclaredAIForecastDay(t, root, first.AddDate(0, 0, offset), "TEST", prices)
	}
	if n, err := ai.TrainForecastNet(); err != nil || n != 42 {
		t.Fatalf("forecast training examples = %d, %v", n, err)
	}
	for _, route := range []string{"/api/ai-strategy?view=status", "/api/ai-strategy?view=report"} {
		diagnostics := read(classifier, route)
		fit := diagnostics.ClassifierTraining
		if fit == nil || fit.Examples != result.Train || fit.LabelsThrough != trainDay.Format(time.DateOnly) ||
			fit.From != trainDay.AddDate(0, 0, -1).Format(time.DateOnly) || fit.Through != trainDay.Format(time.DateOnly) ||
			fit.Tickers != 1 || len(fit.DatasetSHA256) != 64 {
			t.Fatalf("%s lost the actual classifier fit: %+v", route, fit)
		}
		if val := fit.Validation; val == nil || val.Examples != result.Val || val.Tickers != 2 || len(val.DatasetSHA256) != 64 ||
			val.DatasetSHA256 == fit.DatasetSHA256 || val.From != testDay.AddDate(0, 0, -1).Format(time.DateOnly) ||
			val.Through != testDay.Format(time.DateOnly) || val.LabelsThrough != testDay.Format(time.DateOnly) {
			t.Fatalf("%s lost the held-out classifier sample: %+v", route, val)
		}
		eval := diagnostics.LastEval
		if eval == nil || eval.N != result.Val || eval.ValidationSHA256 != fit.Validation.DatasetSHA256 || fit.EvaluationSource != "artifact" {
			t.Fatalf("%s did not bind the evaluation to the reported sample: %+v, %+v", route, fit, eval)
		}
		info := read(ai, route)
		if fit := info.ForecastTraining; !info.ForecastNetwork || fit == nil || fit.Examples != 42 || fit.ValidationExamples != 8 ||
			fit.From != first.Format(time.DateOnly) || fit.Through != first.AddDate(0, 0, 1).Format(time.DateOnly) {
			t.Fatalf("%s mixed the forecast selection with validation or archive coverage: %+v", route, fit)
		}
	}
}

func TestForecastAvailabilityHTTPPreservesBarsAndRefusal(t *testing.T) {
	d, day := webForecastAvailabilityFixture(t)
	r := apiForecastIntegrityRead(t, d.ai, day, "12:00")
	if len(r.Bars) != 60 || len(r.Forecast) != 0 || r.Plan == nil || r.Plan.Signal != "HOLD" || r.Plan.Issue != "forecast_inputs_after_request" || r.ForecastSource == nil || r.ForecastSource.Issue != r.Plan.Issue {
		t.Fatal("HTTP hid bars or refusal", len(r.Bars), r.Plan, r.ForecastSource)
	}
	reached := apiForecastIntegrityRead(t, d.ai, day, "15:00")
	if len(reached.Bars) != 60 || reached.ForecastSource == nil || !reached.ForecastSource.InputBoundKnown ||
		reached.ForecastSource.At.Before(reached.ForecastSource.InputsAvailableThrough) ||
		reached.ForecastSource.Issue == "forecast_inputs_after_request" {
		t.Fatal("HTTP exact bound control", reached.ForecastSource)
	}
	if len(reached.Forecast) == 0 && reached.ForecastSource.Issue != "forecast_network_saturated" {
		t.Fatal("HTTP lost forecast and diagnostic", reached.ForecastSource)
	}
}

func TestForecastAvailabilityHTTPExplainsShortNetworkWindow(t *testing.T) {
	d, training := webForecastAvailabilityFixture(t)
	day := training.AddDate(0, 0, 1)
	root, err := d.ai.Config().Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	prices := make([]float64, 40)
	for i := range prices {
		prices[i] = 100 + float64(i)*.001
	}
	writeDeclaredAIForecastDay(t, root, day, "SBER", prices)
	r := apiForecastIntegrityRead(t, d.ai, day, "13:20")
	if len(r.Bars) != 40 || len(r.Forecast) != 0 || r.ForecastSource == nil ||
		r.ForecastSource.Issue != aistrat.ForecastNetworkWindowShort || !strings.Contains(r.ForecastSource.Detail, "Доступно 40.") ||
		r.Plan == nil || r.Plan.Signal != "HOLD" || r.Plan.Issue != r.ForecastSource.Issue {
		t.Fatalf("HTTP lost observed prices or the coverage reason: bars=%d forecast=%d source=%+v plan=%+v", len(r.Bars), len(r.Forecast), r.ForecastSource, r.Plan)
	}
}

func TestForecastAvailabilityHTTPExplainsShortReversalWindow(t *testing.T) {
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	ai := aistrat.NewAIStrategy(cfg, nil)
	root, err := cfg.Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().In(mskZone)
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, mskZone).AddDate(0, 0, -2)
	writeDeclaredAIForecastDay(t, root, day, "SBER", []float64{100, 100, 100})
	r := apiForecastIntegrityRead(t, ai, day, "10:15")
	if len(r.Bars) != 3 || r.ReversalInput == nil || r.ReversalInput.Issue != aistrat.ForecastReversalWindowShort ||
		!strings.Contains(r.ReversalInput.Detail, "Доступно 3.") || r.ForecastSource == nil || r.ForecastSource.Issue != "forecast_model_unavailable" {
		t.Fatalf("HTTP hid prices or mixed source and reversal status: bars=%d source=%+v reversal=%+v", len(r.Bars), r.ForecastSource, r.ReversalInput)
	}
}

func TestForecastAvailabilitySelectedSession(t *testing.T) {
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	root, err := cfg.Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	d := &dashboard{ai: aistrat.NewAIStrategy(cfg, func(string) {}), ai2: &AI2{}, ctx: context.Background()}
	now := time.Now().In(mskZone)
	archived := now.AddDate(0, 0, -2)
	future := now.AddDate(0, 0, 1)
	writeRawDay(t, root, archived, "SBER")
	writeRawDay(t, root, archived.AddDate(0, 0, 1), "XSBER")
	empty := filepath.Join(root, archived.AddDate(0, 0, 1).Format("2006/01/02"), "SBER.txt")
	if err := os.WriteFile(empty, nil, 0600); err != nil {
		t.Fatal(err)
	}
	writeRawDay(t, root, future, "SBER")
	h := d.handler()
	type sessionResponse struct {
		aiForecastAtResp
		Bars []struct {
			T   string      `json:"t"`
			Bar aistrat.Bar `json:"bar"`
		} `json:"bars"`
	}
	read := func(path string, status int) sessionResponse {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != status {
			t.Fatalf("%s returned %d, want %d: %s", path, w.Code, status, w.Body.String())
		}
		var got sessionResponse
		if status == http.StatusOK {
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
		}
		return got
	}
	for _, route := range []string{"/api/ai-strategy?view=report&", "/api/ai-strategy/forecast-at?"} {
		path := route + "ticker=SBER&day="
		read(path+"2026-02-30", http.StatusBadRequest)
		current := read(path+now.Format(time.DateOnly), http.StatusOK)
		if current.Day != now.Format(time.DateOnly) || current.PreviousSession != archived.Format(time.DateOnly) ||
			len(current.Bars) > 0 || current.MaxBar != "" ||
			current.ForecastSource == nil || current.ForecastSource.Issue != "forecast_no_closed_input" {
			t.Fatalf("empty current session: %+v", current)
		}
		latest := read(route+"ticker=SBER&session=latest", http.StatusOK)
		if latest.Day != archived.Format(time.DateOnly) || latest.PreviousSession != "" || len(latest.Bars) < 2 {
			t.Fatalf("initial chart did not choose the recent archive: day=%s previous=%s bars=%d", latest.Day, latest.PreviousSession, len(latest.Bars))
		}
		for _, bar := range latest.Bars {
			at := bar.Bar.Time
			if bar.T != "" {
				at, _ = time.Parse(time.RFC3339Nano, bar.T)
			}
			if at.In(mskZone).Format(time.DateOnly) != latest.Day {
				t.Fatal("automatic archive returned a candle from another session", at)
			}
		}
		pinned := read(path+now.Format(time.DateOnly)+"&session=latest", http.StatusOK)
		if pinned.Day != now.Format(time.DateOnly) || len(pinned.Bars) != 0 {
			t.Fatal("automatic archive overrode the explicit date", pinned.Day)
		}
		for _, query := range []string{path + future.Format(time.DateOnly), path + future.Format(time.DateOnly) + "&t=12:00"} {
			got := read(query, http.StatusOK)
			if len(got.Bars)+len(got.Forecast)+len(got.Forecast2) > 0 || got.AI2Rec != nil ||
				got.AI2Issue != "prediction_after_current_time" ||
				got.ForecastSource == nil || got.ForecastSource.Issue != "forecast_after_current_time" {
				t.Fatalf("future session: %+v", got)
			}
		}
	}
	pinnedTime := read("/api/ai-strategy/forecast-at?ticker=SBER&session=latest&t=00:00", http.StatusOK)
	if pinnedTime.Day != now.Format(time.DateOnly) || pinnedTime.At != "00:00" || len(pinnedTime.Bars) != 0 {
		t.Fatal("automatic archive overrode the explicit time", pinnedTime.Day, pinnedTime.At)
	}
	writeDeclaredAIForecastDay(t, root, archived.AddDate(0, 0, 1), "SBER", []float64{100})
	latest := read("/api/ai-strategy/forecast-at?ticker=SBER&session=latest", http.StatusOK)
	if latest.Day != archived.Format(time.DateOnly) || len(latest.Bars) < 2 {
		t.Fatal("one candle hid the last usable session", latest.Day, len(latest.Bars))
	}
	first, current, _ := d.aiChartSession(context.Background(), archived, "SBER", archived.Add(12*time.Hour), true)
	if first.Format(time.DateOnly) != archived.Format(time.DateOnly) || len(current.bars) < 2 {
		t.Fatal("usable current prices should take priority over an archive", first, len(current.bars))
	}
	forecast := "/api/ai-strategy/forecast-at?ticker=SBER&day=" + now.Format(time.DateOnly)
	for _, clock := range []string{"24:01", "9:00", "12:59:00"} {
		read(forecast+"&t="+clock, http.StatusBadRequest)
	}
	if nextMinute := now.Truncate(time.Minute).Add(time.Minute); nextMinute.Day() == now.Day() {
		got := read(forecast+"&t="+nextMinute.Format("15:04"), http.StatusOK)
		if got.ForecastSource == nil || got.ForecastSource.Issue != "forecast_after_current_time" || got.AI2Issue != "prediction_after_current_time" {
			t.Fatalf("future time today: %+v", got)
		}
	}
	emptyPast := read("/api/ai-strategy/forecast-at?ticker=GAZP&day="+archived.Format(time.DateOnly), http.StatusOK)
	if emptyPast.AI2Issue != "prediction_observation_time_unavailable" || emptyPast.PreviousSession != "" {
		t.Fatalf("empty past session: %+v", emptyPast)
	}
}

func TestAIStrategyReportBindsTradingScoresToObservedDay(t *testing.T) {
	d, archived := webForecastAvailabilityFixture(t)
	at := time.Now().In(mskZone)
	d.quotes = []Quote{{Ticker: "SBER", Raw: strategy.Buy, Strategy: "композит", StratsMap: map[string]float64{"композит": .42},
		EntryMarket: &trades.EntryMarketData{ObservedAt: at}}}
	live := d.aiTickerConsensus("SBER", at.Format("2006-01-02"))
	if live.Strategies == nil || live.Strategies.Scores["композит"] != .42 || live.Strategies.Winner != "композит" {
		t.Fatalf("current calculation not shown: %+v", live.Strategies)
	}
	live.Strategies.Scores["композит"] = -1
	if d.quotes[0].StratsMap["композит"] != .42 {
		t.Fatal("report aliased the live calculator")
	}
	if old := d.aiTickerConsensus("SBER", archived.Format("2006-01-02")); old.Strategies != nil || old.Model != nil {
		t.Fatalf("current calculator presented as historical: %+v", old)
	}
}

func TestAIStrategyReportExplainsUnavailableTickerCalculation(t *testing.T) {
	d, _ := webForecastAvailabilityFixture(t)
	d.ai.InvalidateObservation("SBER", time.Now())
	w := httptest.NewRecorder()
	d.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/ai-strategy?view=report&ticker=SBER", nil))
	var body struct {
		Enabled         bool
		TickerAI        aiTickerConsensus
		Recommendations []aistrat.Recommendation
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != http.StatusOK {
		t.Fatalf("status %d: %v", w.Code, err)
	}
	if !body.Enabled || body.TickerAI.Model != nil || len(body.Recommendations) != 0 ||
		body.TickerAI.ModelIssue != "Источник свечей недоступен или вернул пустые данные" {
		t.Fatalf("invalid result for source failure: %+v", body)
	}
}

func TestAIStrategyReportShowsDecadeClassifierScope(t *testing.T) {
	model, err := aistrat.LoadResearchClassifier()
	if err != nil {
		t.Fatal(err)
	}
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	d := &dashboard{ai: aistrat.NewAIStrategy(cfg, nil), aiClassifierResearch: model, ctx: context.Background(), stocks: []Stock{{Ticker: "ROSN"}}}
	archivedDay := time.Now().In(mskZone).AddDate(0, 0, -2).Format(time.DateOnly)
	for _, tc := range []struct{ query, status string }{
		{"", "waiting_for_candle"},
		{"&day=" + archivedDay, "current_session_only"},
	} {
		w := httptest.NewRecorder()
		d.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/ai-strategy?view=report&ticker=ROSN"+tc.query, nil))
		var body struct {
			TickerAI aiTickerConsensus
			Info     aistrat.ModelInfo
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != http.StatusOK {
			t.Fatalf("comparison report status %d: %v", w.Code, err)
		}
		view := body.TickerAI.ClassifierResearch
		if view == nil || view.Status != tc.status || view.Training.Tickers != 110 || view.Signal != nil ||
			body.Info.Trained || body.Info.SandboxAdmission.ExecutionAuthorized {
			t.Fatalf("comparison reported a trade or a recommendation from another session: %+v", view)
		}
	}
}

func TestClassifierDisplayExplainsClosedCandleExpiry(t *testing.T) {
	cfg := aistrat.DefaultConfig()
	cfg.AnalysisIntervalMin = 5
	closed := time.Date(2026, 11, 19, 14, 25, 0, 0, mskZone)
	rec := &aistrat.Recommendation{
		Ticker: "SBER", Action: "BUY", Price: 100, Confidence: .8, Trained: true,
		BarBegin: closed.Add(-5 * time.Minute), Time: closed.Add(time.Second), DataAvailableAt: closed,
	}
	if got, issue := classifierDisplayAt(rec, cfg, closed.Add(3*time.Minute)); got == nil || issue != "" {
		t.Fatalf("fresh calculation: got %+v, issue %q", got, issue)
	}
	if got, issue := classifierDisplayAt(rec, cfg, closed.Add(5*time.Minute)); got != nil ||
		!strings.Contains(issue, "14:25 МСК") || !strings.Contains(issue, "устарел") {
		t.Fatalf("expired calculation: got %+v, issue %q", got, issue)
	}
	refusal := &aistrat.Recommendation{Ticker: "SBER", Action: "HOLD", Time: closed.Add(6 * time.Minute),
		VetoReason: "Нет свежей завершённой свечи анализа", Coverage: aistrat.BarCoverage{LatestAvailableAt: closed}}
	if got, issue := classifierDisplayAt(refusal, cfg, closed.Add(7*time.Minute)); got != nil ||
		!strings.Contains(issue, refusal.VetoReason) || !strings.Contains(issue, "14:25 МСК") {
		t.Fatalf("unavailable input: got %+v, issue %q", got, issue)
	}
}

func TestAIStrategyReportUsesCompletedCycleForSelectedTicker(t *testing.T) {
	d, archived := webForecastAvailabilityFixture(t)
	at := time.Now().In(mskZone)
	d.eng = &Engine{cycleObservation: cycleObservation{State: "blocked", Stage: "account_precheck", StartedAt: at.Add(time.Second)},
		lastCycleDecisions: &cycleDecisionReport{At: at.Add(-time.Second), CompletedAt: at,
			Observation: &cycleObservation{State: "completed", FinishedAt: at},
			Symbols: []cycleSymbolDecision{
				{Ticker: "SBER", Signal: strategy.Buy, Score: .81,
					MarketBars: []cycleMarketBar{{BarBegin: at.Add(-5 * time.Minute), ObservedAt: at.Add(-time.Second), IntervalMinutes: 5}},
					Rejections: []cycleGateRefusal{{Gate: "min-score"}}},
				{Ticker: "T", Signal: strategy.Sell, Score: -.6},
			}}}
	read := func(day time.Time) aiTickerConsensus {
		t.Helper()
		request := httptest.NewRequest(http.MethodGet, "/api/ai-strategy?ticker=SBER&day="+day.Format(time.DateOnly), nil)
		response := httptest.NewRecorder()
		d.apiAIStrategyHandler(response, request)
		var result struct{ TickerAI aiTickerConsensus }
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || response.Code != http.StatusOK {
			t.Fatalf("unexpected API response %d: %v", response.Code, err)
		}
		return result.TickerAI
	}
	current := read(at)
	if got := current.Decision; got == nil || !got.CompletedAt.Equal(at) || len(got.Symbols) != 1 ||
		got.Symbols[0].Ticker != "SBER" || got.Symbols[0].Score != .81 ||
		got.Observation == nil || got.Observation.State != "completed" || len(got.Symbols[0].MarketBars) != 1 ||
		!got.Symbols[0].MarketBars[0].ObservedAt.Equal(at.Add(-time.Second)) ||
		len(got.Symbols[0].Rejections) != 1 || got.Symbols[0].Rejections[0].Gate != "min-score" {
		t.Fatalf("completed decision missing or overwritten: %+v", got)
	}
	if current.Cycle == nil || current.Cycle.State != "blocked" || !strings.Contains(current.CycleMessage, "сверка счёта перед загрузкой котировок") {
		t.Fatal("current cycle not distinguished from the completed decision", current.Cycle, current.CycleMessage)
	}
	if got := read(archived); got.Decision != nil || got.Cycle != nil || got.CycleMessage != "" {
		t.Fatalf("current decision displayed on archived day: %+v", got)
	}
	d.eng = nil
	if got := read(at); got.Decision != nil || got.Cycle == nil || got.Cycle.State != "disabled" {
		t.Fatalf("disconnected dashboard supplied a decision: %+v", got)
	}
}

func TestForecastAvailabilityProviderBufferAndIndependentNotice(t *testing.T) {
	d, day := webForecastAvailabilityFixture(t)
	at := day.Add(12 * time.Hour)
	buf := newForecastBuffer()
	entry := aistrat.ForecastTradePoint{Time: at.Format(time.RFC3339), Price: 100, Action: "BUY", Kind: "entry"}
	exit := aistrat.ForecastTradePoint{Time: at.Add(time.Hour).Format(time.RFC3339), Price: 102, Action: "SELL", Kind: "exit"}
	buf.feedPlan("SBER", &aistrat.ForecastTradePlan{Signal: "BUY", Score: .8, Entry: entry, Exit: exit, Points: []aistrat.ForecastTradePoint{entry, exit}}, at.Add(-time.Minute))
	if _, _, _, ok := buf.offerEntry("SBER", at); !ok {
		t.Fatal("positive buffer control")
	}
	r := aiProgResultAt(d.ai, buf, "SBER", at)
	if r.Fired || r.Score != 0 || r.Signal != strategy.Hold {
		t.Fatal("buffer bypassed source refusal", r)
	}
	set := strategy.NewSet(strategy.SetConfig{})
	issues := set.ProviderIssuesFrom([]strategy.Result{r, {Name: strategy.AI2ProgName, Signal: strategy.Buy, Score: .7, Fired: true}})
	// This research-only module has no selected current Sandbox generation.
	// Its historical source diagnostics remain covered by the HTTP test above;
	// the trading adapter must refuse it before considering model/buffer data.
	if len(issues) != 1 || issues[0].Code != "provider_source_unavailable" {
		t.Fatal("refusal lost or independent provider labelled failed", issues)
	}
	if neutral := strategy.UnavailableProviderResult(strategy.AIProgName, "arbitrary_private_error"); neutral.Fired || neutral.Score != 0 || len(set.ProviderIssuesFrom([]strategy.Result{neutral})) != 0 {
		t.Fatal("untrusted issue accepted")
	}
	// Existing protective exits remain independent of the unavailable new entry.
	buf.setHeld(map[string]int{"SBER": 1})
	if got := buf.exitActions(at.Add(time.Hour), nil, nil); len(got) != 1 || got[0].IsBuy {
		t.Fatal("entry refusal disabled independent position reduction", got)
	}
}

func TestForecastAvailabilityDashboardCacheRechecksSource(t *testing.T) {
	d, day := webForecastAvailabilityFixture(t)
	key := day.Format("2006-01-02") + "|SBER"
	d.chartCache = map[string]aiTickerCacheItem{}
	d.chartRefreshing = map[string]bool{key: true} // prevent asynchronous recalculation in this controlled cache test
	d.chartCache[key] = aiTickerCacheItem{at: time.Now(), f: aiTickerForecast{Day: day.Format("2006-01-02"), Bars: []aiLeanBar{{C: 100}, {C: 101}}, Forecast: []aistrat.ForecastPoint{{Price: 999}}, Plan: &aistrat.ForecastTradePlan{Signal: "BUY"}}}
	r := d.aiTickerForecastCached(day, "SBER")
	if len(r.Bars) != 2 || len(r.Forecast) != 0 || r.Plan != nil || r.ForecastSource == nil || r.ForecastSource.Issue != "forecast_refresh_pending" {
		t.Fatal("unbound UI cache bypassed recheck", r.ForecastSource, r.Plan)
	}
	// A valid fresh current-generation entry remains visible.
	source := d.ai.ForecastSourceAt(day, "SBER", time.Time{})
	c := d.chartCache[key]
	c.f.ForecastSource = &source
	d.chartCache[key] = c
	if got := d.aiTickerForecastCached(day, "SBER"); len(got.Forecast) != 1 {
		t.Fatal("valid current cache disappeared")
	}
}

func TestForecastAvailabilityActualBrowser(t *testing.T) {
	node, script, output := os.Getenv("FA1_BROWSER_NODE"), os.Getenv("FA1_BROWSER_SCRIPT"), os.Getenv("FA1_BROWSER_OUTPUT")
	if node == "" || script == "" || output == "" {
		t.Skip("explicit isolated browser driver required")
	}
	d, day := webForecastAvailabilityFixture(t)
	now := time.Now().In(mskZone)
	root, err := d.ai.Config().Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	prices := make([]float64, 60)
	for i := range prices {
		prices[i] = 100 + float64(i)*.001
	}
	writeDeclaredAIForecastDay(t, root, now, "SBER", prices)
	d.quotes = []Quote{{Ticker: "SBER", Raw: strategy.Buy, Strategy: "композит", StratsMap: map[string]float64{"композит": .42},
		EntryMarket: &trades.EntryMarketData{ObservedAt: now}}}
	h := d.handler()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "read only test", http.StatusMethodNotAllowed)
			return
		}
		h.ServeHTTP(w, r)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, node, script, server.URL, output, day.Format("2006-01-02"))
	command.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin"}
	result, err := command.CombinedOutput()
	t.Log(string(result))
	if err != nil {
		t.Fatal("actual forecast browser", err)
	}
	raw, err := os.ReadFile(filepath.Join(output, "result.json"))
	if err != nil {
		t.Fatal(err)
	}
	var receipt struct {
		Checks []string `json:"checks"`
	}
	if json.Unmarshal(raw, &receipt) != nil || len(receipt.Checks) < 5 {
		t.Fatal("browser receipt incomplete")
	}
}

func TestForecastAvailabilitySessionBrowser(t *testing.T) {
	node := os.Getenv("TRADERTIP_AI_SESSION_NODE")
	playwright := os.Getenv("TRADERTIP_AI_SESSION_PLAYWRIGHT")
	chrome := os.Getenv("TRADERTIP_AI_SESSION_CHROME")
	if node == "" || playwright == "" || chrome == "" {
		t.Skip("isolated browser, Playwright and Node paths required")
	}
	d, archive := webForecastAvailabilityFixture(t)
	now := time.Now().In(mskZone)
	start := now.Truncate(5 * time.Minute).Add(-30 * time.Minute)
	if start.Day() != now.Day() {
		t.Skip("late-arrival fixture requires 30 minutes from Moscow midnight")
	}
	staged := t.TempDir()
	closes := []float64{100.2, 100.3, 100.4, 100.5, 100.6, 100.7}
	for _, count := range []int{4, 5, 6} {
		writeDeclaredAIForecastBars(t, filepath.Join(staged, strconv.Itoa(count)), start, "SBER", closes[:count])
	}
	raw, err := d.ai.Config().Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	rel := filepath.Join(now.Format("2006/01/02"), "SBER.txt")
	target := filepath.Join(raw, rel)
	if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		t.Fatal(err)
	}
	h := d.handler()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "read only test", http.StatusMethodNotAllowed)
			return
		}
		h.ServeHTTP(w, r)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 75*time.Second)
	defer cancel()
	driver := filepath.Join("research", "forecast-availability-2026-11-09", "session-browser.cjs")
	command := exec.CommandContext(ctx, node, driver, playwright, chrome, server.URL, now.Format(time.DateOnly),
		archive.Format(time.DateOnly), staged, rel, target, start.Add(20*time.Minute).Format("15:04"))
	command.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin", "TMPDIR=/private/tmp"}
	output, err := command.CombinedOutput()
	t.Log(string(output))
	if err != nil {
		t.Fatal("session browser check", err)
	}
}

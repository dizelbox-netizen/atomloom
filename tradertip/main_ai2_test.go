package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	ai2lib "tradertip/internal/ai2"
	"tradertip/internal/ai2runtime"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

// TestAI2Providers — стратегии «ИИ2-модуль»/«ИИ2-прогноз» из predictions.json:
// направление и уверенность мета-модели и изменение подтверждённой цены.
func TestAI2Providers(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "predictions.json")
	at := time.Date(2026, 11, 27, 16, 1, 0, 0, risk.MSK)
	now := at.Format(time.RFC3339)
	raw := map[string]any{
		"generated_at": now,
		"timeframe":    "15min",
		"horizon":      10,
		"tickers": map[string]any{
			"SBER": map[string]any{
				"direction": 1, "confidence": 0.72, "expected_return": 0.005,
				"risk_score": 0.2, "signal_agreement": true, "meta_pass": true,
				"forecast": []map[string]any{{"time": now, "price": 275.5}},
			},
			"GAZP": map[string]any{
				"direction": -1, "confidence": 0.6, "expected_return": -0.004,
				"meta_pass": true,
			},
			// Сигнал есть, но мета-модель его отбросила — стратегии молчат.
			"LKOH": map[string]any{"direction": 1, "confidence": 0.9, "expected_return": 0.01, "meta_pass": false},
		},
	}
	authorizeAI2Fixture(raw, at)
	b, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	ai2 := newSignedAI2Fixture(t, path, 0, at)

	mod := func(ticker string) strategy.Result {
		m, _ := ai2ResultsAt(ai2, ticker, at, nil)
		return m
	}
	r := mod("SBER")
	if r.Signal != strategy.Buy || !r.Fired || r.Score != 0.72 {
		t.Fatalf("ИИ2-модуль: ожидали BUY 0.72, got %+v", r)
	}
	if r2 := mod("LKOH"); r2.Fired {
		t.Fatalf("ИИ2-модуль: meta_pass=false не должен срабатывать: %+v", r2)
	}
	if r3 := mod("VTBR"); r3.Fired {
		t.Fatalf("ИИ2-модуль: нет записи тикера — не должен срабатывать: %+v", r3)
	}
	rs := mod("GAZP")
	if rs.Signal != strategy.Sell || rs.Score != -0.6 {
		t.Fatalf("ИИ2-модуль SELL: %+v", rs)
	}

	prog := func(ticker string) strategy.Result {
		_, p := ai2ResultsAt(ai2, ticker, at, nil)
		return p
	}
	p := prog("SBER")
	if p.Signal != strategy.Buy || !p.Fired {
		t.Fatalf("ИИ2-прогноз: ожидали BUY, got %+v", p)
	}
	// 0.005 / 0.012 = 0.4166… (зеркало нормировки ИИ-прогноза)
	if p.Score < 0.4166 || p.Score > 0.4167 {
		t.Fatalf("ИИ2-прогноз score: %.4f", p.Score)
	}
	if ps := prog("GAZP"); ps.Signal != strategy.Sell {
		t.Fatalf("ИИ2-прогноз SELL: %+v", ps)
	}
}

func TestAI2EntryAssessmentFollowsTheConsumedRecord(t *testing.T) {
	known := time.Date(2026, 10, 2, 10, 15, 0, 0, risk.MSK)
	published := known.Add(time.Minute)
	at := published.Add(time.Minute)
	check := ai2runtime.EntryCheck{Reason: "too_few_trades", Windows: 5, MinimumWindows: 3, Trades: 18, MinimumTrades: 100, ConfidenceThreshold: .55}
	r := AI2Rec{SchemaVersion: "causal-v2", AsOf: known, SourceBar: known.Add(-15 * time.Minute), PublishedAt: &published,
		ValidUntil: known.Add(30 * time.Minute), ValidationStatus: "complete", ExecutionApproval: "research_only", Confidence: .7,
		EntryCheck: &check, Direction: 1, ExpectedReturn: .005, PathUncertainty: .1,
		ForecastQuality: ai2ForecastQualityFixture(2), Forecast: []AI2Point{{Time: known.Add(30 * time.Minute), Price: 105, Lo: 104, Hi: 106}}}
	store := filepath.Join(t.TempDir(), "predictions.json")
	write := func(r AI2Rec) *AI2 {
		t.Helper()
		data, err := json.Marshal(ai2File{GeneratedAt: published.Format(time.RFC3339), Tickers: map[string]AI2Rec{"SBER": r}})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(store, data, 0600); err != nil {
			t.Fatal(err)
		}
		return NewAI2(store, 0)
	}
	a := write(r)
	const want = "закрытых сделок в проверке 18 при минимуме 100"
	view, points, publicationIssue, forecastIssue := a.chartForecast("SBER", at)
	if view == nil || view.EntryAssessment != want || len(points) != 1 || publicationIssue != "" || forecastIssue != "" {
		t.Fatal("entry assessment damaged independent forecast", view, points, publicationIssue, forecastIssue)
	}
	view.EntryCheck.Trades = 999
	var trace ai2ProviderTrace
	module, forecast := ai2ResultsAt(a, "SBER", at, &trace)
	if module.Fired || forecast.Fired || module.Detail != "ИИ2-модуль: "+want || forecast.Detail != "ИИ2-прогноз: "+want {
		t.Fatal("runtime did not use the same immutable entry assessment", module, forecast)
	}
	snapshot, err := ai2runtime.Parse([]byte(trace.State))
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := snapshot.At("SBER", at)
	if err != nil || replayed.Module.Detail != module.Detail || replayed.Forecast.Detail != forecast.Detail {
		t.Fatal("receipt replay lost the assessment", replayed, err)
	}
	for _, other := range []time.Time{published.Add(-time.Second), r.ValidUntil} {
		module, _ := ai2ResultsAt(a, "SBER", other, nil)
		if module.Fired || strings.Contains(module.Detail, want) {
			t.Fatal("model assessment appeared outside its observation window", module)
		}
	}
	r.MetaPass, check.Reason = true, "passed"
	check.Trades, check.CompoundedReturn = 120, .03
	accepted, _, _, _ := write(r).chartForecast("SBER", at)
	if accepted == nil || accepted.EntryAssessment != "сигнал прошёл проверку модели, для заявки нужен независимый допуск" {
		t.Fatal("model pass was conflated with execution approval", accepted)
	}
}

// TestAI2UncertaintyGate — широкий конус неопределённости (path_uncertainty
// выше --ai2-max-unc) гейтит входы обеих ИИ2-стратегий: модель «не видит» ход,
// и сигнал не должен вести в позицию.
func TestAI2UncertaintyGate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "predictions.json")
	at := time.Date(2026, 11, 27, 16, 1, 0, 0, risk.MSK)
	now := at.Format(time.RFC3339)
	raw := map[string]any{
		"generated_at": now, "timeframe": "15min", "horizon": 10,
		"tickers": map[string]any{
			"SBER": map[string]any{
				"direction": 1, "confidence": 0.9, "expected_return": 0.005,
				"meta_pass": true, "path_uncertainty": 0.15,
				"forecast": []map[string]any{{"time": now, "price": 275.5, "lo": 250, "hi": 300}},
			},
			"GAZP": map[string]any{
				"direction": 1, "confidence": 0.9, "expected_return": 0.005,
				"meta_pass": true, "path_uncertainty": 0.03,
			},
		},
	}
	authorizeAI2Fixture(raw, at)
	b, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	ai2 := newSignedAI2Fixture(t, path, 0.10, at)
	module, forecast := ai2ResultsAt(ai2, "SBER", at, nil)
	if module.Fired {
		t.Fatalf("ИИ2-модуль: конус 15%% > 10%% должен гейтить вход: %+v", module)
	}
	if forecast.Fired {
		t.Fatalf("ИИ2-прогноз: конус 15%% > 10%% должен гейтить сигнал: %+v", forecast)
	}
	module, forecast = ai2ResultsAt(ai2, "GAZP", at, nil)
	if !module.Fired || module.Signal != strategy.Buy {
		t.Fatalf("ИИ2-модуль: узкий конус 3%% не должен мешать входу: %+v", module)
	}
	if !forecast.Fired {
		t.Fatalf("ИИ2-прогноз: узкий конус не должен мешать сигналу: %+v", forecast)
	}
	// maxUnc=0 — гейт выключен, широкий конус не мешает.
	if r, _ := ai2ResultsAt(newSignedAI2Fixture(t, path, 0, at), "SBER", at, nil); !r.Fired {
		t.Fatalf("ИИ2-модуль: гейт выключен (--ai2-max-unc=0) — вход должен пройти: %+v", r)
	}
}

// TestAI2StaleFile — битый/пустой predictions.json не роняет провайдеров
// и не затирает предыдущие хорошие данные.
func TestAI2StaleFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "predictions.json")
	ai2 := NewAI2(path, 0)
	if r := ai2.RecommendationByTicker("SBER"); r != nil {
		t.Fatal("без файла прогнозов быть не должно")
	}
	// Пишем битый JSON — старые данные (их нет) не должны испортиться, паники — тоже.
	if err := os.WriteFile(path, []byte("{битый json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := ai2.RecommendationByTicker("SBER"); r != nil {
		t.Fatal("битый файл не должен давать прогнозов")
	}
	// Хороший файл — прогнозы появляются.
	good := map[string]any{
		"generated_at": time.Now().Truncate(time.Minute).Format(time.RFC3339),
		"timeframe":    "15min", "horizon": 10,
		"tickers": map[string]any{"SBER": map[string]any{
			"direction": 1, "confidence": 0.7, "expected_return": 0.005, "meta_pass": true}},
	}
	b, err := json.Marshal(good)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	if r := ai2.RecommendationByTicker("SBER"); r == nil || !r.MetaPass {
		t.Fatalf("хороший файл должен дать прогноз SBER, got %+v", r)
	}
	// Пустой «{}» (мусор прерванного прогона) — прежние прогнозы НЕ затираются.
	if err := os.WriteFile(path, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := ai2.RecommendationByTicker("SBER"); r == nil || !r.MetaPass {
		t.Fatalf("пустой predictions.json не должен затирать прежние прогнозы, got %+v", r)
	}
}

// TestAI2ExportOnce — экспорт raw-баров в M15-CSV для питон-системы.
func TestAI2ExportOnce(t *testing.T) {
	dir := t.TempDir()
	rawDir := filepath.Join(dir, "raw")
	dayDir := filepath.Join(rawDir, "2026", "10", "01")
	if err := os.MkdirAll(dayDir, 0o755); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	base := time.Date(2026, 10, 1, 10, 0, 0, 0, time.FixedZone("MSK", 3*60*60))
	for i := 0; i < 60; i++ { // час минутных баров → 4 бара M15
		ts := base.Add(time.Duration(i) * time.Minute)
		fmtTime := ts.Format(time.RFC3339)
		b.WriteString(strings.Join([]string{
			fmtTime, "100", "101", "99", "100.5", "1000",
			`@raw:{"schema":"raw_ohlcv_shares_v2","intervalMinutes":1}`,
		}, "\t") + "\n")
	}
	if err := os.WriteFile(filepath.Join(dayDir, "SBER.txt"), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	csvDir := filepath.Join(dir, "ai2", "csv")
	n := ai2lib.ExportCompleteOnce(rawDir, csvDir, 400, []string{"SBER", "GAZP"}, 0)
	if n != 1 {
		t.Fatalf("ожидали экспорт 1 тикера, got %d", n)
	}
	data, err := os.ReadFile(filepath.Join(csvDir, "SBER.csv"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if !strings.HasPrefix(lines[0], ai2lib.CompleteM15Prelude) || lines[1] != ai2lib.CSVHeader {
		t.Fatal("declared share contract/header missing")
	}
	bars, err := ai2lib.DecodeCSV(data)
	if err != nil || len(bars) != 4 {
		t.Fatal("four known synthetic M15 bars required", err, len(bars))
	}
	for _, bar := range bars {
		if bar.Volume != 15000 {
			t.Fatal("manual 15*1000 share control differs", bar)
		}
	}
}

// TestWriteAI2CSVFormat — формат строки CSV стабильный (date,OHLCV).
func TestWriteAI2CSVFormat(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "X.csv")
	c := moex.Candle{Begin: time.Date(2026, 10, 1, 10, 15, 0, 0, time.FixedZone("MSK", 3*60*60)),
		Open: 100, High: 101, Low: 99, Close: 100.5, Volume: 1234}
	if err := writeAI2CSV(path, []moex.Candle{c}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	s := string(data)
	if !strings.HasPrefix(s, ai2lib.CSVPrelude) {
		t.Fatal("declared share CSV contract missing")
	}
	bars, err := ai2lib.DecodeCSV(data)
	if err != nil || len(bars) != 1 || bars[0].Open != 100 || bars[0].High != 101 || bars[0].Low != 99 || bars[0].Close != 100.5 || bars[0].Volume != 1234 || !bars[0].Begin.Equal(c.Begin) {
		t.Fatal("exact CSV round trip differs", bars, err)
	}
}

func ai2ForecastQualityFixture(horizons ...int) *AI2ForecastQuality {
	q := &AI2ForecastQuality{Status: "passed", InputContract: ai2lib.CompleteM15Contract, IntervalMinutes: 15,
		Horizons: make(map[int]AI2ForecastHorizonQuality, len(horizons))}
	for _, h := range horizons {
		rmse := .019
		q.Horizons[h] = AI2ForecastHorizonQuality{Status: "passed", Samples: 20, Sessions: 4, FlatRMSE: .02, ModelRMSE: &rmse, Coverage: .8}
	}
	return q
}

func TestAI2HistoricalForecastPreservesEvidence(t *testing.T) {
	at := time.Date(2026, 10, 2, 12, 0, 0, 0, risk.MSK)
	rec := AI2Rec{SchemaVersion: "causal-v2", SourceBar: at.Add(-15 * time.Minute), AsOf: at, ValidUntil: at.Add(30 * time.Minute),
		Forecast:        []AI2Point{{Time: at.Add(15 * time.Minute), Price: 101, Lo: 100, Hi: 102}, {Time: at.Add(time.Hour), Price: 102, Lo: 100, Hi: 104}},
		ForecastQuality: ai2ForecastQualityFixture(1, 4)}
	if got, issue := rec.forecastAt(at.Add(time.Minute)); len(got) != 2 || got[0] != rec.Forecast[0] || issue != "" {
		t.Fatal("forecast altered", got, issue)
	}
	for _, when := range []time.Time{at.Add(-time.Minute), at.Add(time.Hour), at.AddDate(0, 0, -1), at.AddDate(0, 0, 1)} {
		if got, issue := rec.forecastAt(when); len(got) != 0 || issue != "forecast_observation_unavailable" {
			t.Fatal("unavailable forecast displayed in historical view", when, got)
		}
	}
	rec.ForecastQuality = nil
	if got, issue := rec.forecastAt(at); len(got) != 0 || issue != "forecast_evidence_missing" {
		t.Fatal("old publication without evidence provided chart points", got, issue)
	}
	rec.SchemaVersion = ""
	if got, _ := rec.forecastAt(at); len(got) != 0 {
		t.Fatal("legacy forecast without causality shown")
	}
}

func TestAI2ChartUsesInputDiagnosticsOnlyAfterObservation(t *testing.T) {
	dir := t.TempDir()
	a := NewAI2(filepath.Join(dir, "predictions.json"), 0)
	at := time.Date(2026, 11, 19, 21, 20, 0, 0, risk.MSK)
	status := ai2InputStatus{ObservedAt: at, Issues: map[string]string{
		"FESH": "prediction_input_stale", "YDEX": "unknown_issue",
	}}
	raw, err := json.Marshal(status)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "predictions.inputs.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		ticker string
		when   time.Time
		issue  string
	}{
		{"FESH", at, "prediction_input_stale"},
		{"FESH", at.Add(-time.Second), "prediction_file_missing"},
		{"FESH", at.Add(30 * time.Minute), "prediction_file_missing"},
		{"YDEX", at, "prediction_file_missing"},
	} {
		if rec, points, issue, _ := a.chartForecast(tc.ticker, tc.when); rec != nil || len(points) != 0 || issue != tc.issue {
			t.Errorf("%s at %s: %v %v %q", tc.ticker, tc.when, rec, points, issue)
		}
	}
}

func TestAI2ChartReportsResearchPublicationClockWhenPrimaryHasTooLittleHistory(t *testing.T) {
	dir := t.TempDir()
	primary := NewAI2(filepath.Join(dir, "predictions.json"), 0)
	primary.chartResearch = NewAI2(filepath.Join(dir, "predictions.sandbox.json"), 0)
	closed := time.Date(2026, 11, 20, 11, 45, 0, 0, risk.MSK)
	published := closed.Add(16 * time.Minute)
	status := ai2InputStatus{ObservedAt: closed, Issues: map[string]string{"BSPB": "prediction_insufficient_history"}}
	raw, err := json.Marshal(status)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "predictions.inputs.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if view, _, issue, _ := primary.chartForecast("BSPB", published); view != nil || issue != "prediction_insufficient_history" {
		t.Fatalf("missing chart source hid the known primary issue: %v %q", view, issue)
	}
	quality := ai2ForecastQualityFixture(2)
	quality.InputContract = ai2lib.SandboxHistoryContract
	record := AI2Rec{SchemaVersion: "causal-v2", AsOf: closed, SourceBar: closed.Add(-15 * time.Minute),
		PublishedAt: &published, ValidUntil: closed.Add(30 * time.Minute), ValidationStatus: "unvalidated",
		ExecutionApproval: "research_only", ForecastQuality: quality,
		Forecast: []AI2Point{{Time: closed.Add(30 * time.Minute), Price: 254, Lo: 253, Hi: 255}}}
	writeAI2PublicationFixture(t, primary.chartResearch.path, ai2File{
		GeneratedAt: published.Format(time.RFC3339), Tickers: map[string]AI2Rec{"BSPB": record},
	})
	for _, tc := range []struct {
		when  time.Time
		issue string
	}{
		{published.Add(-time.Minute), "prediction_after_selected_time"},
		{record.ValidUntil, "prediction_expired"},
	} {
		if view, points, issue, _ := primary.chartForecast("BSPB", tc.when); view != nil || len(points) != 0 || issue != tc.issue {
			t.Errorf("at %s: returned %v %v %q, want %q", tc.when, view, points, issue, tc.issue)
		}
	}
	view, points, issue, forecastIssue := primary.chartForecast("BSPB", published)
	if view == nil || len(points) != 1 || !view.AsOf.Equal(closed) || !view.PublishedAt.Equal(published) || issue != "" || forecastIssue != "" {
		t.Fatalf("eligible research chart publication was lost: %v %v %q %q", view, points, issue, forecastIssue)
	}
	if rec := primary.RecommendationByTickerAt("BSPB", published); rec != nil {
		t.Fatalf("chart publication reached the trading source: %+v", rec)
	}
}

func TestAI2ForecastDisplaysOnlyHorizonsWithVerifiedEvidence(t *testing.T) {
	at := time.Date(2026, 10, 2, 12, 0, 0, 0, risk.MSK)
	rec := AI2Rec{SchemaVersion: "causal-v2", SourceBar: at.Add(-15 * time.Minute), AsOf: at, ValidUntil: at.Add(30 * time.Minute),
		Forecast: []AI2Point{{Time: at.Add(30 * time.Minute), Price: 104, Lo: 100, Hi: 106}}, ForecastQuality: ai2ForecastQualityFixture(2)}
	if got, issue := rec.forecastAt(at); len(got) != 1 || got[0] != rec.Forecast[0] || issue != "" {
		t.Fatal("verified anchor not preserved", got)
	}
	rec.ForecastQuality.InputContract = "declared-share-volume-v1"
	if got, issue := rec.forecastAt(at); len(got) != 0 || issue != "input_coverage_unconfirmed" {
		t.Fatal("unconfirmed minute coverage reached the chart", got)
	}
	rec.ForecastQuality.InputContract = ai2lib.CompleteM15Contract
	rec.SourceBar = at
	if got, issue := rec.forecastAt(at); len(got) != 0 || issue != "forecast_source_clock_invalid" {
		t.Fatal("a source candle closing after the observation reached the chart", got)
	}
	rec.SourceBar = at.Add(-15 * time.Minute)
	quality := rec.ForecastQuality.Horizons[2]
	badQuality := quality
	badQuality.ModelRMSE = nil
	rec.ForecastQuality.Horizons[2] = badQuality
	if got, issue := rec.forecastAt(at); len(got) != 0 || issue != "forecast_horizon_unverified" {
		t.Fatal("missing RMSE interpreted as a perfect fit", got, issue)
	}
	zero := 0.0
	badQuality.ModelRMSE = &zero
	rec.ForecastQuality.Horizons[2] = badQuality
	if got, issue := rec.forecastAt(at); len(got) != 1 || issue != "" {
		t.Fatal("explicit zero RMSE discarded", got, issue)
	}
	badQuality = quality
	badQuality.Coverage = .5
	rec.ForecastQuality.Horizons[2] = badQuality
	if got, issue := rec.forecastAt(at); len(got) != 0 || issue != "forecast_horizon_unverified" {
		t.Fatal("unsupported verification reached the chart", got)
	}
	rec.ForecastQuality.Horizons[2] = quality
	rec.Forecast[0].Time = at.Add(45 * time.Minute)
	if got, issue := rec.forecastAt(at); len(got) != 0 || issue != "forecast_horizon_unverified" {
		t.Fatal("unverified horizon reached the chart", got)
	}
	rec.Forecast[0].Time = at.Add(30 * time.Minute)
	rec.Forecast[0].Hi = 103
	if got, issue := rec.forecastAt(at); len(got) != 0 || issue != "invalid_forecast_values" {
		t.Fatal("inverted interval reached the chart", got)
	}
}

// Producer metadata only. Positive execution tests also pin a separate signed
// synthetic review using newSignedAI2Fixture; these labels grant no authority.
func authorizeAI2Fixture(raw map[string]any, at time.Time) {
	if tickers, ok := raw["tickers"].(map[string]any); ok {
		for _, value := range tickers {
			if rec, ok := value.(map[string]any); ok {
				rec["schema_version"] = "causal-v2"
				rec["validation_status"] = "complete"
				rec["execution_approval"] = "approved"
				change, _ := rec["expected_return"].(float64)
				point := ai2PriceFixture(releaseAuthorityRecord(at), at, change)
				rec["source_bar"], rec["as_of"], rec["valid_until"] = point.SourceBar, point.AsOf, point.ValidUntil
				rec["source_close"], rec["expected_return_horizon_minutes"] = point.SourceClose, point.ExpectedHorizonMinutes
				rec["forecast"], rec["forecast_quality"] = point.Forecast, point.ForecastQuality
			}
		}
	}
}

func TestAI2RejectsStaleLegacyUnapprovedAndNoBuy(t *testing.T) {
	now := time.Now()
	r := AI2Rec{SchemaVersion: "causal-v2", ValidationStatus: "complete", ExecutionApproval: "approved", AsOf: now.Add(-time.Minute), ValidUntil: now.Add(time.Minute), Confidence: .9, MetaPass: true}
	a := signedAI2RecordsFixture(t, map[string]AI2Rec{"A": r}, now)
	if !a.RecommendationByTicker("A").entryEligible(now) {
		t.Fatal("valid fixture rejected")
	}
	for _, mutate := range []func(*AI2Rec){func(x *AI2Rec) { x.SchemaVersion = "" }, func(x *AI2Rec) { x.AsOf = now.Add(-time.Hour) }, func(x *AI2Rec) { x.AsOf = now.Add(time.Minute) }, func(x *AI2Rec) { x.ExecutionApproval = "research_only" }, func(x *AI2Rec) { x.ValidationStatus = "failed" }} {
		x := r
		mutate(&x)
		candidate := signedAI2RecordsFixture(t, map[string]AI2Rec{"A": x}, now).RecommendationByTicker("A")
		if !candidate.hasExecutionRelease(now) || candidate.entryEligible(now) {
			t.Fatal("unvalidated forecast accepted")
		}
	}
	r.NoBuy = true
	r.Direction = 1
	r.ExpectedReturn = .02
	a = signedAI2RecordsFixture(t, map[string]AI2Rec{"A": r}, now)
	if !a.RecommendationByTicker("A").entryEligible(now) {
		t.Fatal("no-buy test must have valid independent release and timing")
	}
	if ai2StrategySignal(a)("A").Fired || ai2ProgSignal(a)("A").Fired {
		t.Fatal("no-buy ignored")
	}
}

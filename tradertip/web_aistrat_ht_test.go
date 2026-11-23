package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/aistrat"
)

// These fixtures contain known five-minute source candles. Encode their
// declared interval using the recorder's existing @obs schema, including the
// preceding observation. Do not infer a bar interval from sparse timestamps.
func writeDeclaredAIForecastDay(t *testing.T, root string, date time.Time, ticker string, closes []float64) {
	t.Helper()
	zone := time.FixedZone("MSK", 3*60*60)
	start := time.Date(date.Year(), date.Month(), date.Day(), 10, 0, 0, 0, zone)
	writeDeclaredAIForecastBars(t, root, start, ticker, closes)
}

func writeDeclaredAIForecastBars(t *testing.T, root string, start time.Time, ticker string, closes []float64) {
	t.Helper()
	dir := filepath.Join(root, start.Format("2006/01/02"))
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	for i, close := range closes {
		at := start.Add(time.Duration(i*5) * time.Minute)
		ctx := aistrat.ObservationContext{Schema: aistrat.DenseFeatureSchema, IntervalMinutes: 5}
		if i > 0 {
			ctx.HasPrevious = true
			ctx.PreviousTime = at.Add(-5 * time.Minute)
			ctx.PreviousClose = closes[i-1]
			ctx.PreviousVolume = 100
		}
		raw, err := json.Marshal(ctx)
		if err != nil {
			t.Fatal(err)
		}
		columns := []string{at.Format(time.RFC3339Nano), fmt.Sprint(close), fmt.Sprint(close * 1.01), fmt.Sprint(close * .99), fmt.Sprint(close), "100", strings.TrimSuffix(strings.Repeat("0,", 14), ","), ""}
		for len(columns) < 23 {
			columns = append(columns, "0")
		}
		columns = append(columns, "@obs:"+string(raw))
		out.WriteString(strings.Join(columns, "\t") + "\n")
	}
	if err := os.WriteFile(filepath.Join(dir, ticker+".txt"), []byte(out.String()), 0600); err != nil {
		t.Fatal(err)
	}
}

// writeRawDay записывает сырой день (TSV, формат encodeLine) с 5-мин барами от 10:00.
func writeRawDay(t *testing.T, root string, date time.Time, ticker string) {
	t.Helper()
	closes := make([]float64, 107)
	for i := 0; i <= 106; i++ { // 10:00..18:50
		closes[i] = 100 * (1 + 0.0005*float64(i))
	}
	writeDeclaredAIForecastDay(t, root, date, ticker, closes)
}

// The archived chart keeps all observed bars and its slider even when no
// forecasting model has been fitted.
func TestAPIForecastAtPastDay(t *testing.T) {
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	s := aistrat.NewAIStrategy(cfg, func(string) {})
	rawRoot, err := cfg.Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	day := time.Now().AddDate(0, 0, -2)
	writeRawDay(t, rawRoot, day, "SBER")

	d := &dashboard{}
	d.SetAI(s)

	r := httptest.NewRequest(http.MethodGet,
		"/api/ai-strategy/forecast-at?ticker=SBER&day="+day.Format("2006-01-02"), nil)
	w := httptest.NewRecorder()
	d.apiAIForecastAtHandler(w, r)
	if w.Code != 200 {
		t.Fatalf("код ответа %d: %s", w.Code, w.Body.String())
	}
	var resp aiForecastAtResp
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("битый JSON: %v", err)
	}
	if !resp.Enabled {
		t.Fatal("enabled=false")
	}
	if len(resp.Bars) != 107 {
		t.Fatalf("expected the full recorded session, got %d bars", len(resp.Bars))
	}
	if resp.MaxBar != "18:55" {
		t.Fatalf("slider should reach the close of the last 5-minute candle at 18:55, got %q", resp.MaxBar)
	}
	if resp.At != resp.MaxBar {
		t.Fatalf("archived slider starts at %q, expected %q", resp.At, resp.MaxBar)
	}
	if len(resp.Forecast) != 0 || resp.ForecastSource == nil || resp.ForecastSource.Issue != "forecast_model_unavailable" {
		t.Fatalf("expected an explicit refusal for the unfitted model, got %+v", resp.ForecastSource)
	}
	// Проверяем, что бары — ВЕСЬ день (не только до начала прогноза).
	t.Logf("bars=%d forecast=%d maxBar=%s at=%s", len(resp.Bars), len(resp.Forecast), resp.MaxBar, resp.At)
}

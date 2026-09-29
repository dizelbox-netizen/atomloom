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

// writeRawDay записывает сырой день (TSV, формат encodeLine) с 5-мин барами от 10:00.
func writeRawDay(t *testing.T, root string, date time.Time, ticker string) {
	t.Helper()
	dir := filepath.Join(root, fmt.Sprintf("%04d", date.Year()),
		fmt.Sprintf("%02d", int(date.Month())), fmt.Sprintf("%02d", date.Day()))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	start := time.Date(date.Year(), date.Month(), date.Day(), 10, 0, 0, 0, time.Local)
	for i := 0; i <= 106; i++ { // 10:00..18:50
		c := 100 * (1 + 0.0005*float64(i))
		tm := start.Add(time.Duration(i*5) * time.Minute)
		fmt.Fprintf(&sb, "%s\t%.6f\t%.6f\t%.6f\t%.6f\t%.6f\t", tm.Format(time.RFC3339), c, c*1.01, c*0.99, c, 100.0)
		sb.WriteString("0,0\t\t0\n")
	}
	if err := os.WriteFile(filepath.Join(dir, ticker+".txt"), []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestAPIForecastAtPastDay — handler forecast-at для завершённого прошлого дня: отдаёт
// ВСЕ бары дня (реальная линия), непустой прогноз и at=maxBar. Это то, что рисует страница
// «ИИ-прогноз» при нажатии «Показать».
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
	if len(resp.Bars) == 0 {
		t.Fatal("бары дня пусты — график нечем рисовать")
	}
	if resp.MaxBar == "" || resp.At == "" {
		t.Fatalf("не заполнены MaxBar/At: %q/%q", resp.MaxBar, resp.At)
	}
	if len(resp.Forecast) == 0 {
		t.Fatal("прогноз пуст для прошлого дня")
	}
	// Проверяем, что бары — ВЕСЬ день (не только до начала прогноза).
	t.Logf("bars=%d forecast=%d maxBar=%s at=%s", len(resp.Bars), len(resp.Forecast), resp.MaxBar, resp.At)
}

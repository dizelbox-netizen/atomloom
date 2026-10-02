package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

// TestAI2Providers — стратегии «ИИ2-модуль»/«ИИ2-прогноз» из predictions.json:
// направление/уверенность мета-модели и нормированная ожидаемая доходность.
func TestAI2Providers(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "predictions.json")
	now := time.Now().Truncate(time.Minute).Format(time.RFC3339)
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
	b, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	ai2 := NewAI2(path, 0)

	mod := ai2StrategySignal(ai2)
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
	if rs.Signal != strategy.Sell || rs.Score != 0.6 {
		t.Fatalf("ИИ2-модуль SELL: %+v", rs)
	}

	prog := ai2ProgSignal(ai2)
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

// TestAI2UncertaintyGate — широкий конус неопределённости (path_uncertainty
// выше --ai2-max-unc) гейтит входы обеих ИИ2-стратегий: модель «не видит» ход,
// и сигнал не должен вести в позицию.
func TestAI2UncertaintyGate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "predictions.json")
	now := time.Now().Truncate(time.Minute).Format(time.RFC3339)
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
	b, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	ai2 := NewAI2(path, 0.10)
	if r := ai2StrategySignal(ai2)("SBER"); r.Fired {
		t.Fatalf("ИИ2-модуль: конус 15%% > 10%% должен гейтить вход: %+v", r)
	}
	if r := ai2ProgSignal(ai2)("SBER"); r.Fired {
		t.Fatalf("ИИ2-прогноз: конус 15%% > 10%% должен гейтить сигнал: %+v", r)
	}
	if r := ai2StrategySignal(ai2)("GAZP"); !r.Fired || r.Signal != strategy.Buy {
		t.Fatalf("ИИ2-модуль: узкий конус 3%% не должен мешать входу: %+v", r)
	}
	if r := ai2ProgSignal(ai2)("GAZP"); !r.Fired {
		t.Fatalf("ИИ2-прогноз: узкий конус не должен мешать сигналу: %+v", r)
	}
	// maxUnc=0 — гейт выключен, широкий конус не мешает.
	if r := ai2StrategySignal(NewAI2(path, 0))("SBER"); !r.Fired {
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
			"0.1,0.2", "|композит:ПОКУПАТЬ:0.3:true|", "",
		}, "\t") + "\n")
	}
	if err := os.WriteFile(filepath.Join(dayDir, "SBER.txt"), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	csvDir := filepath.Join(dir, "ai2", "csv")
	n := ai2ExportOnce(rawDir, csvDir, 400, []string{"SBER", "GAZP"}, 0)
	if n != 1 {
		t.Fatalf("ожидали экспорт 1 тикера, got %d", n)
	}
	data, err := os.ReadFile(filepath.Join(csvDir, "SBER.csv"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if lines[0] != "date,open,high,low,close,volume" {
		t.Fatalf("заголовок CSV: %s", lines[0])
	}
	if len(lines) != 5 { // заголовок + 4 пятнадцатиминутных бара
		t.Fatalf("ожидали 4 бара M15, got %d", len(lines)-1)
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
	if !strings.HasPrefix(s, "date,open,high,low,close,volume\n") {
		t.Fatalf("нет заголовка: %q", s)
	}
	if !strings.Contains(s, "2026-10-01T10:15:00+03:00,100.000000,101.000000,99.000000,100.500000,1234") {
		t.Fatalf("строка бара не совпала: %q", s)
	}
}

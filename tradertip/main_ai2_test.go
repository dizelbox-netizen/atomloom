package main

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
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

// TestAI2ForecastRebase — якорь прогона ИИ2 статичен (последний CSV-бар на момент
// прогона; полный цикл ~час, к середине дня отстаёт на часы — 02.10: якорь 10:15 при
// текущих 13:30). Путь — ОТНОСИТЕЛЬНАЯ форма (доходности от якоря): реплей на последний
// реальный бар переносит уровень на текущую ленту, сохраняя форму; конус масштабируется
// тем же множителем; прогон с чужого дня не реплеится.
func TestAI2ForecastRebase(t *testing.T) {
	base := time.Date(2026, 10, 2, 10, 15, 0, 0, risk.MSK)
	fc := []AI2Point{
		{Time: base, Price: 275.0, Lo: 270.0, Hi: 280.0},
		{Time: base.Add(30 * time.Minute), Price: 277.5, Lo: 271.0, Hi: 284.0}, // +0.91%
		{Time: base.Add(2 * time.Hour), Price: 281.5, Lo: 272.0, Hi: 291.0},    // +2.36%
	}
	// Реплей на бар 13:30 (цена 300): форма сохраняется, уровень переносится.
	anchorT := base.Add(3*time.Hour + 15*time.Minute)
	out := rebaseAI2Forecast(fc, 300.0, anchorT)
	if len(out) != len(fc) {
		t.Fatalf("реплей должен сохранить число точек, got %d", len(out))
	}
	if !out[0].Time.Equal(anchorT) || math.Abs(out[0].Price-300.0) > 1e-9 {
		t.Fatalf("первая точка должна лечь на якорь (13:30, 300.0), got %v %.3f", out[0].Time, out[0].Price)
	}
	want := 300.0 * 277.5 / 275.0
	if math.Abs(out[1].Price-want) > 1e-9 || out[1].Time.Sub(base.Add(3*time.Hour+45*time.Minute)) > time.Second {
		t.Fatalf("форма пути должна сохраниться (цена %.3f, время +30м), got %.3f %v", want, out[1].Price, out[1].Time)
	}
	if math.Abs(out[1].Hi-300.0*284.0/275.0) > 1e-9 || math.Abs(out[1].Lo-300.0*271.0/275.0) > 1e-9 {
		t.Fatalf("конус lo/hi должен масштабироваться тем же множителем, got %v..%v", out[1].Lo, out[1].Hi)
	}
	// Прогон с чужого дня (вчера) — не реплеится, возвращается как есть.
	out2 := rebaseAI2Forecast(fc, 300.0, base.AddDate(0, 0, -1))
	if len(out2) != len(fc) || !out2[0].Time.Equal(base) || out2[0].Price != 275.0 {
		t.Fatalf("чужой день не должен реплеиться, got %+v", out2[0])
	}
	// Дегенерат: нет цены якоря / нет конуса в исходнике — путь как есть / без lo-hi.
	if got := rebaseAI2Forecast(fc, 0, anchorT); len(got) != len(fc) || got[0].Price != 275.0 {
		t.Fatalf("без цены якоря путь не должен меняться, got %+v", got[0])
	}
	noCone := []AI2Point{{Time: base, Price: 275}}
	got := rebaseAI2Forecast(noCone, 300.0, anchorT)
	if got[0].Lo != 0 || got[0].Hi != 0 {
		t.Fatalf("без конуса в исходнике lo/hi должны остаться нулями, got %+v", got[0])
	}
}

// TestAI2ForecastRebaseDayClip — реплей якоря не должен переезжать за полночь:
// сдвинутые на вечерние часы точки пути выбрасываются (иначе график рисует
// розовую линию «до 23:55 и обратно в утро» — x() клампит к OPEN, ALRS 02.10).
func TestAI2ForecastRebaseDayClip(t *testing.T) {
	base := time.Date(2026, 10, 2, 10, 15, 0, 0, risk.MSK)
	fc := make([]AI2Point, 0, 40)
	for i := 0; i < 40; i++ { // 10 часов вперёд — хвост уходит за полночь
		fc = append(fc, AI2Point{Time: base.Add(time.Duration(i) * 15 * time.Minute), Price: 100 + float64(i)})
	}
	anchorT := time.Date(2026, 10, 2, 20, 0, 0, 0, risk.MSK)
	out := rebaseAI2Forecast(fc, 100.0, anchorT)
	if len(out) == 0 {
		t.Fatal("реплей не должен быть пустым")
	}
	for _, p := range out {
		if !p.Time.Before(anchorT.Truncate(24 * time.Hour).Add(24 * time.Hour)) {
			t.Fatalf("точка %v за полночь дня графика — обрезка не сработала", p.Time)
		}
	}
	if !out[0].Time.Equal(anchorT) {
		t.Fatalf("первая точка должна лечь на якорь 20:00, got %v", out[0].Time)
	}
}

// TestAI2PageReplaySpansDay — реплей пути ИИ2 для страницы /ai-forecast растягивает
// прогон фиксированной длины на весь остаток дня: розовая линия покрывает [at → 00:00],
// а не обрывается задолго до конца графика (жалоба «график не строится за весь
// промежуток времени»). Форма (относительные доходности) сохраняется; прогон,
// пересекающий полночь, честно разворачивается за неё и растягивается целиком.
func TestAI2PageReplaySpansDay(t *testing.T) {
	day := time.Date(2026, 10, 2, 0, 0, 0, 0, risk.MSK)
	// Прогон в 19:15 с путём за полночь (последняя точка 02:45 следующего дня).
	t0 := day.Add(19*time.Hour + 15*time.Minute)
	fc := []AI2Point{
		{Time: t0, Price: 100.0, Lo: 99.0, Hi: 101.0},
		{Time: t0.Add(2 * time.Hour), Price: 102.0, Lo: 100.0, Hi: 104.0},
		{Time: t0.Add(7*time.Hour + 30*time.Minute), Price: 98.0, Lo: 96.0, Hi: 100.0}, // 02:45
	}
	at := day.Add(10 * time.Hour) // ползунок 10:00 → остаток дня 14 часов
	out := pageAI2Replay(fc, 200.0, at)
	if len(out) != len(fc) {
		t.Fatalf("реплей должен сохранить число точек, got %d", len(out))
	}
	if !out[0].Time.Equal(at) || math.Abs(out[0].Price-200.0) > 1e-9 {
		t.Fatalf("первая точка должна лечь на якорь (10:00, 200.0), got %v %.2f", out[0].Time, out[0].Price)
	}
	dayEnd := day.Add(24 * time.Hour)
	if out[len(out)-1].Time.Before(dayEnd.Add(-time.Minute)) || out[len(out)-1].Time.After(dayEnd) {
		t.Fatalf("последняя точка должна дотягивать до конца дня (~00:00), got %v", out[len(out)-1].Time)
	}
	// Форма сохранена: вторая точка на том же относительном пути (+2/100 → ×1.02).
	want := 200.0 * 102.0 / 100.0
	if math.Abs(out[1].Price-want) > 1e-9 {
		t.Fatalf("относительная форма должна сохраниться: ждали %.2f, got %.2f", want, out[1].Price)
	}
	for i := 1; i < len(out); i++ {
		if out[i].Time.Before(out[i-1].Time) {
			t.Fatalf("время пути должно быть монотонным: %v после %v", out[i].Time, out[i-1].Time)
		}
	}
	// Остаток дня МЕНЬШЕ пути (ползунок 23:00) — путь без растяжения (k=1), обрезка по полночи на клиенте.
	at2 := day.Add(23 * time.Hour)
	out2 := pageAI2Replay(fc, 200.0, at2)
	if !out2[0].Time.Equal(at2) || !out2[1].Time.Equal(at2.Add(2*time.Hour)) {
		t.Fatalf("при коротком остатке дня путь не должен растягиваться: %v", out2[1].Time)
	}
	// Дегенерат: нет цены якоря / одна точка — nil.
	if got := pageAI2Replay(fc, 0, at); got != nil {
		t.Fatalf("без цены якоря реплей не строится, got %+v", got)
	}
	if got := pageAI2Replay(fc[:1], 200.0, at); got != nil {
		t.Fatalf("из одной точки путь не строится, got %+v", got)
	}
}

// TestAI2ChartForecastStaleRun — ai2ChartForecast (графики страницы ИИ и блока
// «Рынок»): свежий прогон реплеится штатно, а прогон ЧУЖОГО дня (28.10: питон
// якорился на вчерашний CSV-бар — CSV-фид стоял из-за простоя raw-записи) больше
// НЕ пропускается молча: форма переносится на последний реальный бар, розовая
// линия ложится на текущий день, и консенсус «ИИ + ИИ2» (forecast3) перестаёт
// молча исчезать с графиков. Буфер заявок по-прежнему берёт rebaseAI2Forecast.
func TestAI2ChartForecastStaleRun(t *testing.T) {
	// Прогон питона: якорь вчера 23:15, путь 15×15м пересекает полночь.
	runStart := time.Date(2026, 10, 27, 23, 15, 0, 0, risk.MSK)
	fc := make([]AI2Point, 0, 15)
	for i := 0; i < 15; i++ {
		fc = append(fc, AI2Point{
			Time:  runStart.Add(time.Duration(15*i) * time.Minute),
			Price: 100 + float64(i),
		})
	}
	// Последний реальный бар дня графика — сегодня 14:13, цена 300.
	at := time.Date(2026, 10, 28, 14, 13, 0, 0, risk.MSK)
	out := ai2ChartForecast(fc, 300.0, at)
	if len(out) == 0 {
		t.Fatal("чужой день должен реплеиться на график, а не пропускаться")
	}
	if !out[0].Time.Equal(at) || math.Abs(out[0].Price-300.0) > 1e-9 {
		t.Fatalf("первая точка должна лечь на якорь (14:13, 300.0), got %v %.2f", out[0].Time, out[0].Price)
	}
	dayEnd := at.Truncate(24 * time.Hour).Add(24 * time.Hour)
	for i, p := range out {
		if p.Time.Before(at) || p.Time.After(dayEnd) {
			t.Fatalf("точка %d (%v) вне дня графика — реплей чужого дня не сработал", i, p.Time)
		}
	}
	// Свежий прогон того же дня — точный реплей (как rebaseAI2Forecast): первая
	// точка на якоре, времена сдвинуты без растяжения.
	sameDay := make([]AI2Point, 0, 4)
	for i := 0; i < 4; i++ {
		sameDay = append(sameDay, AI2Point{
			Time:  at.Add(time.Duration(15*i)*time.Minute).AddDate(0, 0, -1), // вчера, но сдвиг даст тот же день
			Price: 100 + float64(i),
		})
	}
	// Небольшой офсет: якорь 14:13, путь от 14:13 вчера — чужой день; для ветки
	// «тот же день» строим прогон от 13:43 (за полчаса до якоря).
	sameDay = sameDay[:0]
	for i := 0; i < 4; i++ {
		sameDay = append(sameDay, AI2Point{
			Time:  at.Add(-30*time.Minute + time.Duration(15*i)*time.Minute),
			Price: 100 + float64(i),
		})
	}
	out2 := ai2ChartForecast(sameDay, 300.0, at)
	if !out2[0].Time.Equal(at) || math.Abs(out2[0].Price-300.0) > 1e-9 {
		t.Fatalf("свежий прогон должен реплеиться на якорь, got %v %.2f", out2[0].Time, out2[0].Price)
	}
	want := 300.0 * 101.0 / 100.0
	if math.Abs(out2[1].Price-want) > 1e-9 {
		t.Fatalf("форма свежего прогона должна сохраниться: ждали %.2f, got %.2f", want, out2[1].Price)
	}
	// Дегенераты: пустой путь и нулевая цена якоря — путь как есть.
	if got := ai2ChartForecast(nil, 300.0, at); got != nil {
		t.Fatalf("пустой путь не должен меняться, got %+v", got)
	}
	if got := ai2ChartForecast(fc, 0, at); len(got) != len(fc) || got[0].Price != 100 {
		t.Fatalf("без цены якоря путь не должен меняться, got %+v", got[0])
	}
	// Консенсус «ИИ + ИИ2» по реплеенному чужому дню собирается: жёлтая линия
	// от якоря до конца дня перекрывается с розовой (после реплея) полностью.
	yellow := make([]aistrat.ForecastPoint, 0, 4)
	for i := 0; i < 4; i++ {
		yellow = append(yellow, aistrat.ForecastPoint{
			Time:  at.Add(time.Duration(15*(i+1)) * time.Minute).Format(time.RFC3339),
			Price: 300 + float64(i),
		})
	}
	if c := forecastConsensus(yellow, out); c == nil || len(c.Points) == 0 {
		t.Fatalf("консенсус после реплея чужого дня должен собраться: %+v", c)
	}
}

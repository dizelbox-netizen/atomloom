package main

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/risk"
)

// mskSeries — линия прогноза: цены от anchor с шагом step за 4 точки по 15 минут.
func consensusPoints(base time.Time, anchor, step float64) []AI2Point {
	out := make([]AI2Point, 0, 4)
	for i := 0; i < 4; i++ {
		out = append(out, AI2Point{
			Time:  base.Add(time.Duration(15*i) * time.Minute),
			Price: anchor * (1 + step*float64(i)),
		})
	}
	return out
}

func consensusYellow(base time.Time, anchor, step float64) []aistrat.ForecastPoint {
	out := make([]aistrat.ForecastPoint, 0, 4)
	for i := 0; i < 4; i++ {
		out = append(out, aistrat.ForecastPoint{
			Time:  base.Add(time.Duration(15*i) * time.Minute).Format(time.RFC3339),
			Price: anchor * (1 + step*float64(i)),
		})
	}
	return out
}

// TestForecastConsensusFlatAverage — линии расходятся в разные стороны (+1% против
// −1%): консенсус — середина (≈ флэт от якоря), расхождение положительно и растёт
// к дальнему горизонту.
func TestForecastConsensusFlatAverage(t *testing.T) {
	base := time.Date(2026, 10, 12, 15, 0, 0, 0, risk.MSK)
	y := consensusYellow(base, 100, 0.01)  // +1% за 45 минут
	p := consensusPoints(base, 100, -0.01) // −1% за 45 минут
	c := forecastConsensus(y, p)
	if c == nil || len(c.Points) != 4 {
		t.Fatalf("консенсус не собрался: %+v", c)
	}
	// Равные веса (конусов нет) → середина между +1% и −1% = 0 — цена у якоря.
	last := c.Points[len(c.Points)-1]
	if math.Abs(last.Price-100) > 0.5 {
		t.Fatalf("консенсус расходящихся линий должен быть у якоря, got %.3f", last.Price)
	}
	if c.DivergencePct <= 0 {
		t.Fatalf("расхождение противоположных линий должно быть > 0: %v", c.DivergencePct)
	}
	// Согласные линии (+1% за шаг обе) — консенсус совпадает с их общей формой
	// (103 у последней точки), расхождение ≈ 0.
	c2 := forecastConsensus(y, consensusPoints(base, 100, 0.01))
	if c2 == nil || math.Abs(c2.Points[3].Price-103) > 0.01 {
		t.Fatalf("консенсус согласованных линий = их общая форма: %+v", c2)
	}
	if c2.DivergencePct > 1e-9 {
		t.Fatalf("у согласованных линий расхождение ≈ 0: %v", c2.DivergencePct)
	}
}

// TestForecastConsensusConeWeights — узкий конус = уверенная модель: при широком
// конусе ИИ2 консенсус прижимается к жёлтой линии (и наоборот), но капом 0.75/0.25
// чужой голос не замолкает целиком.
func TestForecastConsensusConeWeights(t *testing.T) {
	base := time.Date(2026, 10, 12, 15, 0, 0, 0, risk.MSK)
	y := consensusYellow(base, 100, 0.01)
	p := consensusPoints(base, 100, -0.01)
	// Жёлтый конус узкий (±0.1%), розовый широкий (±5%) → консенсус ближе к жёлтому.
	for i := range y {
		y[i].Lo, y[i].Hi = 100*(1+0.01*float64(i)-0.001), 100*(1+0.01*float64(i)+0.001)
	}
	for i := range p {
		p[i].Lo, p[i].Hi = 100*(1-0.05*float64(i+1)), 100*(1+0.05*float64(i+1))
	}
	c := forecastConsensus(y, p)
	if c == nil {
		t.Fatal("консенсус не собрался")
	}
	// Последняя точка: жёлтая цель +3% (103), розовая −3% (97). Вес жёлтой 0.75 (кап)
	// → консенсус = exp(0.75·ln1.03 + 0.25·ln0.97) ≈ 101.5: уверенная модель доминирует,
	// но чужой голос сохранён (кап не даёт замолчить её целиком).
	last := c.Points[len(c.Points)-1]
	if last.Price < 101.0 || last.Price > 101.9 {
		t.Fatalf("консенсус с доминированием уверенной модели = %.3f, ожидали ~101.5", last.Price)
	}
}

// TestForecastConsensusNoOverlap — без общего участка времени консенсуса нет
// (каждая модель продолжает свою линию), на частичном перекрытии — точки только
// в перекрытии.
func TestForecastConsensusNoOverlap(t *testing.T) {
	base := time.Date(2026, 10, 12, 15, 0, 0, 0, risk.MSK)
	y := consensusYellow(base, 100, 0.01)                 // 15:00–15:45
	p := consensusPoints(base.Add(time.Hour), 100, -0.01) // 16:00–16:45
	if c := forecastConsensus(y, p); c != nil {
		t.Fatalf("без перекрытия консенсуса быть не должно: %+v", c)
	}
	p2 := consensusPoints(base.Add(30*time.Minute), 100, -0.01) // 15:30–16:15
	c := forecastConsensus(y, p2)
	if c == nil || len(c.Points) != 2 { // общие точки 15:30 и 15:45
		t.Fatalf("на частичном перекрытии ожидали 2 точки консенсуса: %+v", c)
	}
	// Пустые входы — nil.
	if forecastConsensus(nil, p2) != nil || forecastConsensus(y, nil) != nil {
		t.Fatal("пустые линии не должны давать консенсус")
	}
}

// TestForecastConsensusJSON — поля консенсуса доходят до клиента /api/ai-strategy
// (forecast3 + forecastDivergence) вместе с forecast2.
func TestForecastConsensusJSON(t *testing.T) {
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	ai := aistrat.NewAIStrategy(cfg, func(string) {})
	rawRoot, _ := cfg.Dir("raw")
	// Фиксированный момент ВНУТРИ сессии (МСК), как у соседних тестов: реплей формы
	// ИИ2 (rebaseAI2Forecast) требует совпадения дня якоря и дня прогноза, а проверка
	// дня идёт через Truncate(24h) — т.е. по абсолютному UTC-дню. На wall clock тест
	// был нестабилен ночью (00:00–02:59 МСК = предшествующий UTC-день): реплей не
	// применялся, консенсусная линия не собиралась — «0 точек».
	now := time.Date(2026, 10, 12, 15, 0, 0, 0, risk.MSK)
	writeAIDay(t, rawRoot, now, "SBER", []float64{100, 101, 102, 103, 104})
	dir := t.TempDir()
	msk15 := func(i int) string { return now.Add(time.Duration(15*i) * time.Minute).Format(time.RFC3339) }
	raw := map[string]any{
		"generated_at": now.Format(time.RFC3339), "timeframe": "15min", "horizon": 3,
		"tickers": map[string]any{"SBER": map[string]any{
			"direction": 1, "confidence": 0.7, "expected_return": 0.005, "meta_pass": true,
			"forecast": []map[string]any{
				{"time": msk15(1), "price": 104.5},
				{"time": msk15(2), "price": 105.0},
			},
		}},
	}
	b, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	pj := dir + "/predictions.json"
	if err := os.WriteFile(pj, b, 0o644); err != nil {
		t.Fatal(err)
	}
	d := &dashboard{ai: ai, ai2: NewAI2(pj, 0)}
	w := httptest.NewRecorder()
	q := "ticker=SBER&day=" + now.Format("2006-01-02")
	r := httptest.NewRequest(http.MethodGet, "/api/ai-strategy?"+q, nil)
	d.apiAIStrategyHandler(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("code=%d body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		Forecast2          []AI2Point `json:"forecast2"`
		Forecast3          []AI2Point `json:"forecast3"`
		ForecastDivergence float64    `json:"forecastDivergence"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Forecast2) == 0 {
		t.Fatal("розовая линия пропала")
	}
	if len(resp.Forecast3) < 2 {
		t.Fatalf("консенсусная линия не пришла: %d точек", len(resp.Forecast3))
	}
	if resp.ForecastDivergence < 0 {
		t.Fatalf("отрицательное расхождение: %v", resp.ForecastDivergence)
	}
}

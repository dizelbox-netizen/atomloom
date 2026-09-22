package aistrat

import (
	"testing"
	"time"
)

// forecast_trade_test.go — тесты стратегии «ИИ-прогноз» (поиск внутридневных точек
// входа/выхода на прогнозной кривой остатка дня). Чистая логика разбита на
// forecastTradePlanFrom, чтобы проверять её без нейросети.

// mkFc строит прогнозную кривую из пар (минуты от 10:00, цена).
func mkFc(t *testing.T, base time.Time, pairs [][2]float64) []ForecastPoint {
	t.Helper()
	out := make([]ForecastPoint, 0, len(pairs))
	for _, p := range pairs {
		tt := base.Add(time.Duration(p[0]) * time.Minute)
		out = append(out, ForecastPoint{Time: tt.Format(time.RFC3339), Price: p[1]})
	}
	return out
}

// Cамый простой прибыльный BUY-сетап: явный локоальный минимум (дно) и после него
// локальный максимум (пик) выше на 1% — должны найтись вход в дне и выход на верху.
func TestForecastTradePlan_FindsBuyDip(t *testing.T) {
	base := time.Date(2026, 9, 21, 10, 0, 0, 0, time.UTC)
	// цены: плато 100 → дно 99 → рост до 100.5 → пик 101 → откат
	closes := [][2]float64{
		{0, 100}, {5, 100}, {10, 100}, {15, 99}, {20, 99.2}, {25, 99.6},
		{30, 100}, {35, 100.5}, {40, 101}, {45, 100.7}, {50, 100.4},
	}
	fc := mkFc(t, base, closes)
	p := forecastTradePlanFrom(fc)
	if p == nil {
		t.Fatal("план не найден для явного BUY-сетапа")
	}
	if p.Signal != "BUY" {
		t.Fatalf("ожидали BUY, got %s (reason=%s)", p.Signal, p.Reason)
	}
	if p.Entry.Price != 99 || p.Exit.Price != 101 {
		t.Fatalf("точки неверны: entry=%.2f exit=%.2f", p.Entry.Price, p.Exit.Price)
	}
	// ожидаемая доходность ≈ 101/99 − 1 ≈ 2.02%
	if p.ReturnPct < 1.9 || p.ReturnPct > 2.2 {
		t.Fatalf("ReturnPct=%.2f вне [1.9,2.2]", p.ReturnPct)
	}
	// точки для отрисовки содержат entry и exit выбранного сетапа
	if len(p.Points) == 0 {
		t.Fatal("нет точек для отрисовки")
	}
	if p.Points[0].Kind != "entry" || p.Points[1].Kind != "exit" {
		t.Fatalf("ожидали [entry,exit], got %s,%s", p.Points[0].Kind, p.Points[1].Kind)
	}
}

// Сетап SELL: пик раньше, дно позже (продажа на верху, выкуп в дне).
func TestForecastTradePlan_FindsSellTop(t *testing.T) {
	base := time.Date(2026, 9, 21, 10, 0, 0, 0, time.UTC)
	closes := [][2]float64{
		{0, 100}, {5, 101}, {10, 101.5}, {15, 102}, {20, 101}, {25, 100},
		{30, 99}, {35, 99.5}, {40, 100},
	}
	fc := mkFc(t, base, closes)
	p := forecastTradePlanFrom(fc)
	if p == nil || p.Signal != "SELL" {
		t.Fatalf("ожидали SELL-сетап, got %+v", p)
	}
	if p.Entry.Price != 102 || p.Exit.Price != 99 {
		t.Fatalf("точки неверны: entry=%.2f exit=%.2f", p.Entry.Price, p.Exit.Price)
	}
}

// Инвариант отрисовки: у любой найденной кругосветки «покупка» (BUY&entry или SELL&exit)
// должна быть СТРОГО НИЖЕ по цене, чем «продажа» (BUY&exit или SELL&entry). Иначе на графике
// зелёная точка оказывалась бы выше красной и выглядела как убыток.
func TestForecastTradePlan_BuyAlwaysBelowSell(t *testing.T) {
	base := time.Date(2026, 9, 21, 10, 0, 0, 0, time.UTC)
	curves := [][][2]float64{
		// явная BUY-кругосветка: дно 99 → пик 101
		{{0, 100}, {5, 100}, {10, 100}, {15, 99}, {20, 99.2}, {25, 99.6},
			{30, 100}, {35, 100.5}, {40, 101}, {45, 100.7}, {50, 100.4}},
		// явная SELL-кругосветка: пик 102 → дно 99
		{{0, 100}, {5, 101}, {10, 101.5}, {15, 102}, {20, 101}, {25, 100},
			{30, 99}, {35, 99.5}, {40, 100}},
		// волнистая кривая с несколькими парами
		{{0, 100}, {5, 99}, {10, 101}, {15, 100}, {20, 98}, {25, 102},
			{30, 101}, {35, 99.5}, {40, 100.5}, {45, 100}},
	}
	for ci, c := range curves {
		p := forecastTradePlanFrom(mkFc(t, base, c))
		if p == nil || p.Signal == "HOLD" {
			t.Fatalf("кривая %d: ожидали найденный сетап, got %+v", ci, p)
		}
		// выбранная кругоствка прибыльна в направлении сигнала: для BUY вход(покупка) ниже
		// выхода(продажа); для SELL вход(продажа) выше выхода(покупка).
		if p.Signal == "BUY" {
			if p.Entry.Price >= p.Exit.Price {
				t.Fatalf("кривая %d BUY: покупка %.2f >= продажа %.2f — убыток", ci, p.Entry.Price, p.Exit.Price)
			}
		} else if p.Exit.Price >= p.Entry.Price {
			t.Fatalf("кривая %d SELL: покупка %.2f >= продажа %.2f — убыток", ci, p.Exit.Price, p.Entry.Price)
		}
		// то же для точек отрисовки: попарно (entry, exit) покупка всегда ниже продажи.
		for k := 0; k+1 < len(p.Points); k += 2 {
			e, x := p.Points[k], p.Points[k+1]
			// для BUY entry-покупка ниже exit-продажи; для SELL entry-продажа выше exit-покупки
			if (p.Signal == "BUY" && e.Price >= x.Price) || (p.Signal == "SELL" && x.Price >= e.Price) {
				t.Fatalf("кривая %d: точка отрисовки убыточна: %s@%.2f → %s@%.2f",
					ci, e.Action, e.Price, x.Action, x.Price)
			}
		}
	}
}

// Нет прибыльной кругосветки (монотонный падающий ряд без локальных дн/вершин) — HOLD,
// без паники и без точек.
func TestForecastTradePlan_HoldsWhenNoEdge(t *testing.T) {
	base := time.Date(2026, 9, 21, 10, 0, 0, 0, time.UTC)
	// монотонный рост: локальный максимум всегда позже минимума, но разница < порога — HOLD
	closes := [][2]float64{}
	for i := 0; i < 10; i++ {
		closes = append(closes, [2]float64{float64(i * 5), 100 + float64(i)*0.03})
	}
	fc := mkFc(t, base, closes)
	p := forecastTradePlanFrom(fc)
	if p == nil {
		t.Fatal("план должен быть не nil (HOLD, а не нет прогноза)")
	}
	if p.Signal != "HOLD" {
		t.Fatalf("ожидали HOLD для слабого тренда, got %s", p.Signal)
	}
	if len(p.Points) != 0 {
		t.Fatalf("не должно быть точек при HOLD, got %d", len(p.Points))
	}
}

// Слишком короткий прогноз (<4 точек) — nil.
func TestForecastTradePlan_NilForShortForecast(t *testing.T) {
	base := time.Date(2026, 9, 21, 10, 0, 0, 0, time.UTC)
	fc := mkFc(t, base, [][2]float64{{0, 100}, {5, 101}, {10, 102}})
	if p := forecastTradePlanFrom(fc); p != nil {
		t.Fatalf("короткий прогноз должен вернуть nil, got %+v", p)
	}
	// пустой прогноз — тоже nil
	if p := forecastTradePlanFrom(nil); p != nil {
		t.Fatalf("пустой прогноз должен вернуть nil, got %+v", p)
	}
}

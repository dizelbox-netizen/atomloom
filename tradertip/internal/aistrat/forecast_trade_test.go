package aistrat

import (
	"strings"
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

// Чередующаяся цепочка пар: на волнистой кривой с несколькими минимумами/максимумами
// план должен строить СТРОГО ПО ОЧЕРЕДИ BUY(минимум)→SELL(максимум)→BUY→SELL… по времени,
// без «нескольких входов подряд» и с прибыльной продажей после каждой покупки.
func TestForecastTradePlan_FindsAlternatingPairs(t *testing.T) {
	base := time.Date(2026, 9, 21, 10, 0, 0, 0, time.UTC)
	// волнистая кривая: дно → пик → дно → пик → дно → пик (3 полные пары)
	closes := [][2]float64{
		{0, 100}, {5, 98}, {10, 103}, {15, 102}, {20, 97}, {25, 104},
		{30, 103}, {35, 96}, {40, 105}, {45, 100},
	}
	fc := mkFc(t, base, closes)
	p := forecastTradePlanFrom(fc)
	if p == nil {
		t.Fatal("план не найден для волнистой кривой")
	}
	if p.Signal != "BUY" {
		t.Fatalf("цепочка всегда начинается с покупки, got %s", p.Signal)
	}
	if len(p.Points) < 4 {
		t.Fatalf("ожидали ≥2 пар (≥4 точек), got %d", len(p.Points))
	}
	// Каждая пара: чётная точка — вход (покупка, зелёная) в минимуме, следующая — выход
	// (продажа, красная) выше ценой; маркеры различаются по Kind при едином действии BUY.
	for k := 0; k+1 < len(p.Points); k += 2 {
		e, x := p.Points[k], p.Points[k+1]
		if e.Action != "BUY" || e.Kind != "entry" {
			t.Fatalf("точка %d: ожидали BUY-entry, got %s/%s", k, e.Action, e.Kind)
		}
		if x.Action != "BUY" || x.Kind != "exit" {
			t.Fatalf("точка %d: ожидали BUY-exit, got %s/%s", k+1, x.Action, x.Kind)
		}
		if x.Price <= e.Price {
			t.Fatalf("пара %d убыточна: покупка %.2f → продажа %.2f", k, e.Price, x.Price)
		}
	}
	// Время строго возрастает (без перекрытий пар) и входы/выходы строго чередуются
	// (после каждой покупки — продажа, и наоборот) — нет «нескольких входов подряд».
	for k := 1; k < len(p.Points); k++ {
		if p.Points[k-1].Kind == p.Points[k].Kind {
			t.Fatalf("два %s подряд (@ %s)", p.Points[k].Kind, p.Points[k].Time)
		}
		if !(p.Points[k].Time > p.Points[k-1].Time) {
			t.Fatalf("выход из хронологии: %s после %s", p.Points[k].Time, p.Points[k-1].Time)
		}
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
	// монотонный рост: локальный максимум всегда позже минимума, но разница < порога — HOLD.
	// Шаг 0.01 → общий ход +0.09%: заметно ниже сниженного порога minRoundTripPct (0.25%),
	// поэтому сетап остаётся без прибыльной кругосветки.
	closes := [][2]float64{}
	for i := 0; i < 10; i++ {
		closes = append(closes, [2]float64{float64(i * 5), 100 + float64(i)*0.01})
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

// Точка покупки ставится в САМЫЙ РАННИЙ бар плоского дна: несколько баров подряд на одном
// самом низком уровне 98 (минуты 25–45) — вход должен быть на минуте 25 (начало плато), а не
// на последнем баре дна, при той же самой низкой цене 98.
func TestForecastTradePlan_EarliestFlatBottom(t *testing.T) {
	base := time.Date(2026, 9, 21, 10, 0, 0, 0, time.UTC)
	closes := [][2]float64{
		{0, 100}, {5, 100}, {10, 100}, // высокое плато
		{15, 99.5}, {20, 99}, {25, 98}, {30, 98}, {35, 98}, {40, 98.05}, {45, 98}, // плоское дно ~98
		{50, 98.8}, {55, 99.6}, {60, 100.2}, {65, 100}, {70, 99.8}, // рост и пик
	}
	fc := mkFc(t, base, closes)
	p := forecastTradePlanFrom(fc)
	if p == nil || p.Signal != "BUY" {
		t.Fatalf("ожидали BUY-план, got %+v", p)
	}
	entry, err := time.Parse(time.RFC3339, p.Entry.Time)
	if err != nil {
		t.Fatal(err)
	}
	gotMin := int(entry.Sub(base).Minutes())
	if gotMin != 25 {
		t.Fatalf("entry.minute = %d, ожидали 25 (самый ранний бар плоского дна)", gotMin)
	}
	if p.Entry.Price != 98 {
		t.Fatalf("entry.price = %.2f, ожидали 98 (уровень дна)", p.Entry.Price)
	}
	if p.Exit.Price != 100.2 {
		t.Fatalf("exit.price = %.2f, ожидали 100.2", p.Exit.Price)
	}
}

// Точка продажи ставится в САМЫЙ РАННИЙ бар плоской вершины: несколько баров на одном самом
// высоком уровне 100.2 (минуты 25–45, последний из них — формальный максимум свинга) — выход
// должен быть на минуте 25 (начало плато), а не на последнем баре пика, при той же цене 100.2.
func TestForecastTradePlan_EarliestFlatTop(t *testing.T) {
	base := time.Date(2026, 9, 21, 10, 0, 0, 0, time.UTC)
	closes := [][2]float64{
		{0, 99.5}, {5, 98}, {10, 98}, {15, 98}, {20, 98.1}, // плоское дно 98
		{25, 100.2}, {30, 100.2}, {35, 100.2}, {40, 100.15}, {45, 100.2}, // плоская вершина 100.2
		{50, 99.5}, {55, 98.8}, // откат
	}
	fc := mkFc(t, base, closes)
	p := forecastTradePlanFrom(fc)
	if p == nil || p.Signal != "BUY" {
		t.Fatalf("ожидали BUY-план, got %+v", p)
	}
	exit, err := time.Parse(time.RFC3339, p.Exit.Time)
	if err != nil {
		t.Fatal(err)
	}
	gotMin := int(exit.Sub(base).Minutes())
	if gotMin != 25 {
		t.Fatalf("exit.minute = %d, ожидали 25 (самый ранний бар плоской вершины)", gotMin)
	}
	if p.Exit.Price != 100.2 {
		t.Fatalf("exit.price = %.2f, ожидали 100.2 (уровень вершины)", p.Exit.Price)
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

// TestSelectPlanNear_ActionableEntryNearAt — рекомендуемая пара выбирается БЛИЖАЙШЕЙ к at
// (вход не раньше at), а не первой парой цепочки дня: перетаскивание ползунка не «перескакивает»
// точку покупки между парами всего дня, и у выбранного времени есть полезная рекомендация.
func TestSelectPlanNear_ActionableEntryNearAt(t *testing.T) {
	base := time.Date(2026, 9, 21, 10, 0, 0, 0, time.UTC)
	pt := func(min int, price float64) ForecastTradePoint {
		return ForecastTradePoint{Time: base.Add(time.Duration(min) * time.Minute).Format(time.RFC3339), Price: price}
	}
	// Цепочка из двух пар: [10:00→11:00] и [13:00→14:00].
	plan := &ForecastTradePlan{
		Signal: "BUY",
		Points: []ForecastTradePoint{
			pt(0, 100), pt(60, 102), // пара 1: вход 10:00, выход 11:00
			pt(180, 101), pt(240, 104), // пара 2: вход 13:00, выход 14:00
		},
	}
	// at = 12:30 → первая пара уже позади, выбираем вход 13:00 (пара 2).
	at := base.Add(150 * time.Minute)
	out := selectPlanNear(plan, at)
	if out == nil {
		t.Fatal("не должно быть nil")
	}
	if out.Entry.Time != plan.Points[2].Time {
		t.Fatalf("при at=12:30 должна выбираться пара 2 (вход 13:00), а не %s", out.Entry.Time)
	}
	// ROI по выбранной паре: 104/101-1 ≈ 2.97%.
	if out.ReturnPct < 2 || out.ReturnPct > 4 {
		t.Fatalf("ReturnPct пары 2 = %.2f, ожидали ≈2.97", out.ReturnPct)
	}
	if len(out.Points) != 2 {
		t.Fatalf("после выбора пары должно остаться 2 точки, got %d", len(out.Points))
	}

	// at = 09:00 → первая будущая пара — пара 1 (вход 10:00).
	out2 := selectPlanNear(plan, base.Add(-60*time.Minute))
	if out2.Entry.Time != plan.Points[0].Time {
		t.Fatalf("при at=09:00 должна выбираться пара 1 (вход 10:00), got %s", out2.Entry.Time)
	}

	// out = нулевой at (полный день) — план не пересобираем (обратная совместимость).
	if out3 := selectPlanNear(plan, time.Time{}); out3 != plan {
		t.Fatalf("нулевой at не должен менять план (вернуть тот же указатель)")
	}
}

// TestForecastTradePlanFromAI2 — свинг-планировщик по пути ИИ2 (python-ансамбль):
// тот же поиск пар, что у жёлтой «ИИ-прогноз», но точки помечены source="ai2"
// (отрисовка розовым ободком и различение источников в буфере заявок).
func TestForecastTradePlanFromAI2(t *testing.T) {
	base := time.Date(2026, 10, 2, 10, 0, 0, 0, time.UTC)
	closes := [][2]float64{
		{0, 100}, {5, 100}, {10, 100}, {15, 99}, {20, 99.2}, {25, 99.6},
		{30, 100}, {35, 100.5}, {40, 101}, {45, 100.7}, {50, 100.4},
	}
	fc := mkFc(t, base, closes)
	p := ForecastTradePlanFromAI2(fc)
	if p == nil || p.Signal != "BUY" {
		t.Fatalf("ожидали BUY-план по пути ИИ2, got %+v", p)
	}
	if p.Entry.Source != "ai2" || p.Exit.Source != "ai2" {
		t.Fatalf("точки entry/exit должны быть помечены source=ai2, got %q/%q", p.Entry.Source, p.Exit.Source)
	}
	for _, pt := range p.Points {
		if pt.Source != "ai2" {
			t.Fatalf("все точки плана ИИ2 должны иметь source=ai2, got %+v", pt)
		}
	}
	if !strings.HasPrefix(p.Reason, "ИИ2") {
		t.Fatalf("reason должен начинаться с «ИИ2», got %q", p.Reason)
	}
	// Плоская кривая — сетапа нет.
	flat := mkFc(t, base, [][2]float64{{0, 100}, {5, 100}, {10, 100}, {15, 100}, {20, 100}})
	if pf := ForecastTradePlanFromAI2(flat); pf == nil || pf.Signal != "HOLD" {
		t.Fatalf("на плоской кривой ожидали HOLD, got %+v", pf)
	}
}

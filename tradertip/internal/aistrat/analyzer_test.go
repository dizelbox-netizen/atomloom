package aistrat

// analyzer_test.go — юнит-тесты разметки дня (Блок 2): правило «трёх минимумов»
// для точек покупки при падающем ноже (knifeBuyOK) и свинг-разметка (pivotLabel).

import (
	"math"
	"testing"
	"time"
)

// knifeBar — сырой бар с явным минимумом (High выводится из close, как в mkBar).
func knifeBar(t time.Time, c, lo float64) BarRecord {
	b := mkBar(t, c)
	b.Bar.Low = lo
	return b
}

func knifeRevCfg() ReversalCfg {
	return ReversalCfg{
		Enabled:       true,
		DeclinePct:    0.004,
		LowWindowBars: 8,
		MinMinima:     3,
	}
}

// Одно падение к одному дну без трёх минимумов — разрешённой покупки нет (это
// «первое падение» падающего ножа, входить нельзя).
func TestKnifeBuyOKRejectsSingleMinimum(t *testing.T) {
	base := time.Date(2026, 9, 23, 12, 0, 0, 0, time.UTC)
	var bars []BarRecord
	// Плавный свал со 100 до 97 одним движением (одна впадина у последнего бара).
	for i := 0; i < 18; i++ {
		c := 100.0 - 0.17*float64(i)
		lo := c - 0.1
		if i == 0 {
			lo = c
		}
		bars = append(bars, knifeBar(base.Add(time.Duration(i)*5*time.Minute), c, lo))
	}
	// Свежий минимум — последний бар (впадина дня). Один нисходящий минимум < 3 → нет.
	i := len(bars) - 1
	if knifeBuyOK(bars, i, knifeRevCfg()) {
		t.Fatal("одна впадина (<3 минимумов) не должна давать покупку на падающем ноже")
	}
}

// Три нисходящих минимума + свежее дно без нового минимума после — покупка валидна.
func TestKnifeBuyOKThreeMinima(t *testing.T) {
	base := time.Date(2026, 9, 23, 12, 0, 0, 0, time.UTC)
	// Три ВНУТРЕННИХ впадины (99.4 → 98.9 → 98.4) с отскоками между ними, затем свежее
	// дно на баре 10 (98.0) и восстановление вверх. descendingMinima считает впадины по
	// внутренним барам (у последнего нет правого соседа), поэтому у свежего дна i=10 три
	// минимума уже позади.
	lows := []float64{100.0, 99.7, 99.4, 99.6, 99.9, 98.9, 99.2, 99.5, 98.4, 98.8,
		98.0, 98.6, 99.0, 99.2}
	closes := []float64{100.0, 99.75, 99.45, 99.6, 99.85, 98.95, 99.2, 99.5, 98.45, 98.8,
		98.05, 98.6, 99.0, 99.2}
	var bars []BarRecord
	for i := 0; i < len(lows); i++ {
		bars = append(bars, knifeBar(base.Add(time.Duration(i)*5*time.Minute), closes[i], lows[i]))
	}
	i := 10
	if !knifeBuyOK(bars, i, knifeRevCfg()) {
		t.Fatal("после трёх минимумов у свежего дна покупка должна быть валидна")
	}
}

// У «дна» ниже в ближайшие LowWindowBars формируется новый минимум — это не дно,
// входить нельзя (нож ещё падает).
func TestKnifeBuyOKRequiresFreshBottom(t *testing.T) {
	base := time.Date(2026, 9, 23, 12, 0, 0, 0, time.UTC)
	closes := []float64{100.0, 99.9, 99.75, 99.6, 99.85, 99.4, 99.55, 99.0, 99.1, 99.2, 98.6}
	var bars []BarRecord
	for i, c := range closes {
		lo := c - 0.1
		if i == 5 {
			lo = 99.2
		}
		if i == 7 {
			lo = 98.9
		}
		if i == 10 {
			lo = 98.6
		}
		bars = append(bars, knifeBar(base.Add(time.Duration(i)*5*time.Minute), c, lo))
	}
	// На баре 7 (впадина 98.9) после неё на баре 10 идёт новый минимум 98.6 — дно не созрело.
	if knifeBuyOK(bars, 7, knifeRevCfg()) {
		t.Fatal("если ниже вскоре формируется новый минимум, это не дно — покупки нет")
	}
}

// Без заметного падения (не нож) правило не применяется — обычный минимум пропускаем.
func TestKnifeBuyOKNoKnife(t *testing.T) {
	base := time.Date(2026, 9, 23, 12, 0, 0, 0, time.UTC)
	var bars []BarRecord
	// Мелкая волатильность в узком коридоре 100±0.1 (High краю — +0.1, не +1%, как mkBar).
	for i := 0; i < 18; i++ {
		c := 100.0 + 0.05*float64(i%2)
		b := knifeBar(base.Add(time.Duration(i)*5*time.Minute), c, c-0.1)
		b.Bar.High = c + 0.1 // итог: верх+низ чуть шире {50..+0.1}%, падение < 0.4%
		bars = append(bars, b)
	}
	if !knifeBuyOK(bars, len(bars)-1, knifeRevCfg()) {
		t.Fatal("без заметного падения обычный минимум не должен фильтроваться")
	}
}

// Выключенный фильтр — всё разрешено.
func TestKnifeBuyOKDisabled(t *testing.T) {
	base := time.Date(2026, 9, 23, 12, 0, 0, 0, time.UTC)
	var bars []BarRecord
	for i := 0; i < 18; i++ {
		c := 100.0 - 0.17*float64(i)
		bars = append(bars, knifeBar(base.Add(time.Duration(i)*5*time.Minute), c, c-0.1))
	}
	cfg := knifeRevCfg()
	cfg.Enabled = false
	if !knifeBuyOK(bars, len(bars)-1, cfg) {
		t.Fatal("при выключенном фильтре покупка не должна блокироваться")
	}
}

// optimalPairs — строит оптимальную цепочку строго чередующихся пар «покупка→продажа»:
// BUY, SELL, BUY, SELL… начиная с BUY, следующая пара строго после предыдущей.
func TestOptimalPairs(t *testing.T) {
	base := time.Date(2026, 9, 23, 12, 0, 0, 0, time.UTC)
	at := func(min int) time.Time { return base.Add(time.Duration(min) * time.Minute) }
	mkBuy := func(min int, price float64) LabeledBar {
		return LabeledBar{BarRecord: mkBar(at(min), price), Target: TargetBuy}
	}
	mkSell := func(min int, price float64) LabeledBar {
		return LabeledBar{BarRecord: mkBar(at(min), price), Target: TargetSell}
	}
	// Кандидаты: B0(100)@10, B1(95)@12 — дешевле; S0(110)@11, S1(120)@13.
	buys := []LabeledBar{mkBuy(10, 100), mkBuy(12, 95)}
	sells := []LabeledBar{mkSell(11, 110), mkSell(13, 120)}
	// Оптимум: пара (B0,S0)=110-100=10 и (B1,S1)=120-95=25 → итог 35; цепочка чередуется.
	got := optimalPairs(buys, sells, 10, 0)
	if len(got) != 4 {
		t.Fatalf("ожидали 4 точки (B,S,B,S), получено %d", len(got))
	}
	wantDelay := []int{10, 11, 12, 13}
	wantTarget := []int{TargetBuy, TargetSell, TargetBuy, TargetSell}
	for i, d := range wantDelay {
		if got[i].Bar.Time != at(d) {
			t.Fatalf("точка[%d] время %v, ожидали %v", i, got[i].Bar.Time, at(d))
		}
		if got[i].Target != wantTarget[i] {
			t.Fatalf("точка[%d] target=%d, ожидали %d", i, got[i].Target, wantTarget[i])
		}
	}
	// Потолок в 1 пару → самая прибыльная одиночная пара (B1,S1)=120-95=25.
	got = optimalPairs(buys, sells, 1, 0)
	if len(got) != 2 || got[0].Target != TargetBuy || got[1].Target != TargetSell {
		t.Fatalf("с потолком 1 пара ожидали [B,S], получено len=%d", len(got))
	}
	if got[1].Bar.Close != 120 || got[0].Bar.Close != 95 {
		t.Fatalf("с потолком 1 пара ожидали (95,120), получено (%.0f,%.0f)",
			got[0].Bar.Close, got[1].Bar.Close)
	}
	// Нет покупок/продаж → пусто; только продажи (не с чего начать) → пусто.
	if got = optimalPairs(nil, sells, 10, 0); len(got) != 0 {
		t.Fatalf("без покупок не должно быть пар, получено %d", len(got))
	}
	if got = optimalPairs(buys, nil, 10, 0); len(got) != 0 {
		t.Fatalf("без продаж не должно быть пар, получено %d", len(got))
	}
	// Продажа раньше любой покупки не может открыть цепочку (нужно начать с покупки).
	earlySell := LabeledBar{BarRecord: mkBar(at(5), 110), Target: TargetSell}
	if got = optimalPairs(buys, []LabeledBar{earlySell, mkSell(11, 110), mkSell(13, 120)}, 10, 0); len(got) == 0 {
		t.Fatal("ожидали цепочку с пар (B,S), но сейчас пусто")
	}
	if got[0].Target != TargetBuy {
		t.Fatal("цепочка должна начинаться с покупки (продажа @5 до покупок не используется первой)")
	}
}

// Минимальный порог прибыльности пары: пара «купил→продал» допускается, только если
// High(продажа)-Low(покупка) ≥ minPairPct% от цены покупки. Микропары (шум, не дающий
// прибыли даже до издержек) в цепочку НЕ попадают.
func TestOptimalPairsMinProfit(t *testing.T) {
	base := time.Date(2026, 9, 23, 12, 0, 0, 0, time.UTC)
	at := func(min int) time.Time { return base.Add(time.Duration(min) * time.Minute) }
	mkBuy := func(min int, price float64) LabeledBar {
		return LabeledBar{BarRecord: mkBar(at(min), price), Target: TargetBuy}
	}
	mkSell := func(min int, price float64) LabeledBar {
		return LabeledBar{BarRecord: mkBar(at(min), price), Target: TargetSell}
	}
	// Покупка 100 → Low=99. Продажа 100.2 → High=101.2. Прибыль High-Low=2.2 (≈2.2% от 99).
	buys := []LabeledBar{mkBuy(10, 100)}
	sells := []LabeledBar{mkSell(11, 100.2)}

	// Без порога пара есть.
	if got := optimalPairs(buys, sells, 10, 0); len(got) != 2 {
		t.Fatalf("без порога ожидали пару из 2 точек, получено %d", len(got))
	}
	// Потолок 4%: пара 2.2% < 99*0.04=3.96 → цепочки нет (микро-сделка не размечается).
	if got := optimalPairs(buys, sells, 10, 4); len(got) != 0 {
		t.Fatalf("пары с прибылью ниже порога быть не должно, получено %d точек", len(got))
	}
	// Порог 2%: пара 2.2% ≥ 99*0.02=1.98 → проходит.
	if got := optimalPairs(buys, sells, 10, 2); len(got) != 2 {
		t.Fatalf("пара выше порога 2%% должна пройти, получено %d точек", len(got))
	}
}

// LabelBars ограничивает точки дня: не больше MaxPointsPerDay покупок и продаж на тикер,
// оставляя самые прибыльные.
func TestLabelBarsCapsPerDay(t *testing.T) {
	base := time.Date(2026, 9, 23, 12, 0, 0, 0, time.UTC)
	var bars []BarRecord
	// Синусоида с амплитудой ~1.2% и периодом 8 баров: много впадин (покупки) и пиков
	// (продажи), движение в обе стороны ≥0.5% — по несколько циклов того и другого.
	for i := 0; i < 64; i++ {
		c := 100.0 + 1.2*math.Sin(2*math.Pi*float64(i)/8)
		b := knifeBar(base.Add(time.Duration(i)*5*time.Minute), c, c-0.2)
		b.Bar.High = c + 0.2
		bars = append(bars, b)
	}
	// Фильтр ножа/трёх минимумов выключим, чтобы проверить именно кап.
	cfg := DefaultConfig()
	cfg.Labeling.MaxPointsPerDay = 3
	cfg.Reversal.Enabled = false
	anl := NewDayAnalyzer(cfg, nil, func(string) {})
	labelled := anl.LabelBars(bars)
	buys, sells := 0, 0
	for _, l := range labelled {
		if l.Target == TargetBuy {
			buys++
		} else if l.Target == TargetSell {
			sells++
		}
	}
	if buys > 3 || sells > 3 {
		t.Fatalf("кап нарушен: buys=%d sells=%d (потолок 3 каждого)", buys, sells)
	}
	if buys == 0 || sells == 0 {
		t.Fatalf("синусоида должна давать и покупки, и продажи (buys=%d sells=%d)", buys, sells)
	}
	// Проверка невхолостую: без капа кандидатов больше 3 каждого направления.
	cfg.Labeling.MaxPointsPerDay = 0 // 0 → потолок выключен
	raw := NewDayAnalyzer(cfg, nil, func(string) {}).LabelBars(bars)
	rB, rS := 0, 0
	for _, l := range raw {
		if l.Target == TargetBuy {
			rB++
		} else if l.Target == TargetSell {
			rS++
		}
	}
	if rB <= 3 || rS <= 3 {
		t.Fatalf("серия даёт мало кандидатов (raw buys=%d sells=%d) — тест капа вхолостую", rB, rS)
	}
}

// attachExits помечает точками выхода (TakeProfits) только НАРАСТАЮЩИЕ максимумы окна:
// очередной выход строго выше предыдущего. Низшие максимумы (выход ниже уже достигнутого
// пика) в список не попадают — это гарантирует максимальную прибыль на разнице покупка-продажа.
func TestAttachExitsRisingMaxima(t *testing.T) {
	base := time.Date(2026, 9, 23, 12, 0, 0, 0, time.UTC)
	type bar struct{ high, close, low float64 }
	seq := []bar{
		{100, 100, 99}, // i=0 — точка покупки (close=100)
		{100.6, 100.4, 100.1},
		{102.0, 100.9, 100.3}, // локальный топ 102 (растущий)
		{100.9, 100.7, 100.4},
		{101.5, 99.8, 99.5}, // «низший максимум» 101.5 (<102) — должен быть отброшен
		{100.7, 100.5, 100.2},
		{103.0, 101.0, 100.6}, // топ 103 (растущий)
		{101.8, 101.5, 101.0},
		{104.0, 102.5, 101.5}, // топ 104 (растущий)
		{102.5, 102.3, 101.9},
	}
	var recs []BarRecord
	for i, s := range seq {
		b := knifeBar(base.Add(time.Duration(i)*5*time.Minute), s.close, s.low)
		b.Bar.High = s.high
		recs = append(recs, b)
	}
	// Одна покупка на баре 0 (i=0), горизонт — до конца дня.
	labeled := []LabeledBar{{BarRecord: recs[0], Target: TargetBuy, GainPct: 1.0}}
	attachExits(recs, labeled, len(recs), 0.5)
	got := labeled[0].TakeProfits
	// Ожидаем нарастающую цепочку максимумов: 102 → 103 → 104 (без «низшего» 101.5).
	if len(got) != 3 {
		t.Fatalf("ожидали 3 нарастающих выхода, получено %d: %+v", len(got), got)
	}
	want := []float64{102.0, 103.0, 104.0}
	for j, w := range want {
		if got[j].Price != w {
			t.Fatalf("выход[%d]=%.2f, ожидали %.2f", j, got[j].Price, w)
		}
	}
	// Глобальная точка выхода — высочайшая вершина 104.
	if labeled[0].ExitPrice != 104.0 {
		t.Fatalf("первичный выход=%.2f, ожидали 104.0", labeled[0].ExitPrice)
	}
}

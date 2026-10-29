package aistrat

// T320 (пункт 5, уточнение «Сделать» 29.10.2026): пер-тикерная историческая
// точность ИИ-модуля — копится на валидации с затуханием, персистентна,
// заполняется в Evaluate и доступна движку через TickerAccuracy().

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTickerAccStoreMergeDecaySaveLoad(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "models", "ticker_accuracy.json")
	ts := NewTickerAccuracyStore(p)
	if err := ts.Load(); err != nil {
		t.Fatalf("Load пустого хранилища должен быть ок: %v", err)
	}
	// Первое обучение: SBER точна, GAZP ошибается.
	ts.Merge(map[string]TickerAccStat{
		"SBER": {Hits: 8, Total: 10},
		"GAZP": {Hits: 2, Total: 10},
	}, 0.7)
	if acc, n, ok := ts.Get("SBER"); !ok || acc != 0.8 || n != 10 {
		t.Fatalf("SBER после 1-го обучения: acc=%.2f n=%d ok=%v", acc, n, ok)
	}
	// Второе обучение с затуханием 0.7: SBER 8→5.6+9=14.6→14, 10→7+10=17.
	ts.Merge(map[string]TickerAccStat{"SBER": {Hits: 9, Total: 10}}, 0.7)
	acc, n, ok := ts.Get("SBER")
	if !ok || n != 17 {
		t.Fatalf("SBER после 2-го обучения: n=%d (ожидалось 17), ok=%v", n, ok)
	}
	if acc < 0.8 || acc > 0.9 {
		t.Fatalf("SBER acc=%.2f вне разумного диапазона (затухание не работает?)", acc)
	}
	if aGazp, _, ok := ts.Get("GAZP"); !ok || acc <= aGazp {
		t.Fatalf("GAZP (%.2f) не должен быть не хуже SBER (%.2f)", aGazp, acc)
	}
	if _, _, ok := ts.Get("LKOH"); ok {
		t.Fatalf("нет данных по LKOH — ok должен быть false")
	}
	// Персистентность: round-trip через диск.
	if err := ts.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	ts2 := NewTickerAccuracyStore(p)
	if err := ts2.Load(); err != nil {
		t.Fatalf("Load после Save: %v", err)
	}
	a1, n1, _ := ts.Get("SBER")
	a2, n2, _ := ts2.Get("SBER")
	if a1 != a2 || n1 != n2 {
		t.Fatalf("round-trip разошёлся: %.3f/%d vs %.3f/%d", a1, n1, a2, n2)
	}
}

func TestEvaluatePerTickerAccuracy(t *testing.T) {
	t.Parallel()
	// Модель-константа: всегда BUY с большим отрывом (после калибровки T→min,
	// отрыв сохранится и DecisionMargin не погасит — см. тест калибровки).
	m := NewTradingModel(ModelCfg{DecisionThreshold: 0.5}, 1)
	m.buyBase = 0
	m.sellBase = 0
	m.buyTrees = []*gbNode{{Feat: 0, Thr: 0.5, Left: &gbNode{Leaf: -3}, Right: &gbNode{Leaf: 3}}}
	m.sellTrees = []*gbNode{{Leaf: -3}}
	m.trained = true

	// GT (истина): все BUY подтверждены; GM — все опровергнуты (метки hold).
	var val []LabeledBar
	for i := 0; i < 20; i++ {
		rec := BarRecord{Ticker: "GT", Bar: Bar{Close: 101, Open: 100, High: 101, Low: 100}, RangePos: 0.5, Ind: []float64{1}}
		val = append(val, LabeledBar{BarRecord: rec, Target: TargetBuy})
		rec2 := BarRecord{Ticker: "GM", Bar: Bar{Close: 101, Open: 100, High: 101, Low: 100}, RangePos: 0.5, Ind: []float64{1}}
		val = append(val, LabeledBar{BarRecord: rec2, Target: TargetHold})
	}
	res := m.Evaluate(val)
	if res == nil {
		t.Fatal("Evaluate вернул nil")
	}
	gt := res.PerTicker["GT"]
	gm := res.PerTicker["GM"]
	if gt.Total != 20 || gt.Hits != 20 {
		t.Fatalf("GT: %+v (ожидалось 20/20 — все BUY подтверждены)", gt)
	}
	if gm.Total != 20 || gm.Hits != 0 {
		t.Fatalf("GM: %+v (ожидалось 0/20 — все BUY опровергнуты)", gm)
	}
	if gt.Acc() != 1 || gm.Acc() != 0 {
		t.Fatalf("точности: GT=%.2f GM=%.2f", gt.Acc(), gm.Acc())
	}
}

func TestAIStrategyTickerAccuracyFlow(t *testing.T) {
	t.Parallel()
	cfg := DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	s := NewAIStrategy(cfg, nil)
	if _, _, ok := s.TickerAccuracy("SBER"); ok {
		t.Fatal("у новой стратегии данных о точности быть не должно")
	}
	// «Результат обучения» → вливается, доступен движку, лежит на диске.
	res := &EvalResult{N: 12, PerTicker: map[string]TickerAccStat{
		"SBER": {Hits: 9, Total: 12},
	}}
	s.ApplyTickerAccuracy(res)
	acc, n, ok := s.TickerAccuracy("SBER")
	if !ok || n != 12 || acc < 0.74 || acc > 0.76 {
		t.Fatalf("SBER после ApplyTickerAccuracy: acc=%.3f n=%d ok=%v", acc, n, ok)
	}
	// Файл появился и читается новой стратегией (рестарт движка).
	if _, err := os.Stat(filepath.Join(cfg.Storage.Path, "models", "ticker_accuracy.json")); err != nil {
		t.Fatalf("ticker_accuracy.json не сохранён: %v", err)
	}
	s2 := NewAIStrategy(cfg, nil)
	if a2, n2, ok := s2.TickerAccuracy("SBER"); !ok || n2 != 12 || a2 != acc {
		t.Fatalf("перезапуск потерял статистику: acc=%.3f n=%d ok=%v", a2, n2, ok)
	}
}

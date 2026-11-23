package aistrat

import (
	"math"
	"testing"
	"time"
)

// T320: калибровка вероятностей — рекомендации больше не бинарные 0/1.
// Модель с одним «уверенным» деревом (сырой logit BUY огромен) после калибровки
// должна давать вероятности строго внутри (0,1), а не 1.00/0.00.
func TestPredictCalibratedNotSaturated(t *testing.T) {
	t.Parallel()
	m := NewTradingModel(ModelCfg{DecisionThreshold: 0.5, Trees: 4, Depth: 1}, 1)
	m.buyBase = 0
	m.sellBase = 0
	// «Уверенное» дерево: любой x → leaf +12 (сырой logit BUY 12 → софтмакс ~1.00).
	m.buyTrees = []*gbNode{{Feat: 0, Thr: 0.5, Left: &gbNode{Leaf: -3}, Right: &gbNode{Leaf: 3}}}
	m.sellTrees = []*gbNode{{Leaf: -3}}
	m.trained = true

	p := m.Predict([]float64{1})
	if p.Probs.Buy >= 0.999 || p.Probs.Hold <= 0 || p.Probs.Sell <= 0 {
		t.Fatalf("вероятности вырождены в 0/1: %+v", p.Probs)
	}
	if p.Probs.Buy < 0.8 {
		t.Fatalf("неожиданно низкая уверенность уверенного дерева: %+v", p.Probs)
	}
	if s := p.Probs.Buy + p.Probs.Sell + p.Probs.Hold; math.Abs(s-1) > 1e-9 {
		t.Fatalf("сумма вероятностей %.6f ≠ 1", s)
	}
	// Хуже точности у модели — калибровка должна обострить, а не смягчить дальше.
	best := m.Calibrate(makeSyntheticVal(60))
	if best >= 1.0 {
		t.Fatalf("калибровка не обострила температуру идеальной модели: T=%.2f", best)
	}
	if best <= 0.05 {
		t.Fatalf("калибровка ушла в вырожденную температуру: T=%.2f (защита нижней границы)", best)
	}
	if m.temperature() != best {
		t.Fatalf("calibT не сохранён: %v ≠ %.2f", m.temperature(), best)
	}
	p2 := m.Predict([]float64{1})
	if p2.Probs.Buy <= p.Probs.Buy {
		t.Fatalf("после калибровки уверенность точной модели не выросла: %.3f → %.3f", p.Probs.Buy, p2.Probs.Buy)
	}
}

// Слишком близкий к hold сигнал гасится в HOLD (гейт DecisionMargin).
func TestPredictDecisionMargin(t *testing.T) {
	t.Parallel()
	m := NewTradingModel(ModelCfg{DecisionThreshold: 0.5, DecisionMargin: 0.10}, 1)
	m.buyBase = 0
	m.sellBase = 0
	m.buyTrees = []*gbNode{{Leaf: 0.2}} // слегка лучше hold, но отрыв < 10 п.п.
	m.sellTrees = []*gbNode{{Leaf: -0.2}}
	m.trained = true

	p := m.Predict([]float64{1})
	if p.Action != "HOLD" {
		t.Fatalf("слабый сигнал должен гаситься в HOLD, получили %s (%.2f)", p.Action, p.ActionProb)
	}
}

// Сериализация: calibT сохраняется/восстанавливается.
func TestCalibTRoundtrip(t *testing.T) {
	t.Parallel()
	m := NewTradingModel(ModelCfg{}, 1)
	m.calibT = 2.5
	path := t.TempDir() + "/model.json"
	if err := m.SaveModel(path); err != nil {
		t.Fatal(err)
	}
	m2 := NewTradingModel(ModelCfg{}, 1)
	if err := m2.LoadModel(path); err != nil {
		t.Fatal(err)
	}
	if m2.temperature() != 2.5 {
		t.Fatalf("calibT потерян после Save/Load: %v", m2.temperature())
	}
}

// makeSyntheticVal — синтетическая отложенная выборка для теста калибровки:
// признак-ключ идеально коррелирует с классом (x=1 → buy, x=0 → hold).
func makeSyntheticVal(n int) []LabeledBar {
	out := make([]LabeledBar, 0, n)
	for i := 0; i < n; i++ {
		rec := mkBar(time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC).Add(time.Duration(i)*5*time.Minute), 100)
		rec.Ticker = "T"
		rec.RangePos = .5
		if i%2 == 0 {
			rec.Ind[0] = 1
			rec.Bar.Close = 101
			out = append(out, LabeledBar{BarRecord: rec, Target: TargetBuy})
		} else {
			out = append(out, LabeledBar{BarRecord: rec, Target: TargetHold})
		}
	}
	return out
}

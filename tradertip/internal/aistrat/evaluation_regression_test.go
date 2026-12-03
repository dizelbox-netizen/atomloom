package aistrat

import (
	"testing"
	"time"
)

func TestAIEvaluationRegressionScoringDoesNotFitCalibration(t *testing.T) {
	m := NewTradingModel(ModelCfg{DecisionThreshold: .5}, 1)
	m.buyTrees = []*gbNode{{Feat: 0, Thr: .5, Left: &gbNode{Leaf: -3}, Right: &gbNode{Leaf: 3}}}
	m.sellTrees = []*gbNode{{Leaf: -3}}
	m.trained = true
	m.calibT = 3
	if m.Evaluate(makeSyntheticVal(60)) == nil {
		t.Fatal("fixture has no evaluation")
	}
	if m.temperature() != 3 {
		t.Fatal("evaluation fitted calibration to its own test labels")
	}
}

func TestAIEvaluationRegressionLabelsAreNotExecutedReturns(t *testing.T) {
	m := NewTradingModel(ModelCfg{DecisionThreshold: .5}, 1)
	m.buyTrees = []*gbNode{{Leaf: 5}}
	m.sellTrees = []*gbNode{{Leaf: -5}}
	m.trained = true
	var rows []LabeledBar
	for i := 0; i < 40; i++ {
		rows = append(rows, LabeledBar{BarRecord: BarRecord{Ticker: "A", Bar: Bar{Time: time.Date(2026, 1, 1, 10, i, 0, 0, time.UTC), Open: 100, High: 100, Low: 100, Close: 100}, Ind: []float64{1}}, Target: TargetBuy, GainPct: 2})
	}
	net := m.EvaluateNet(rows, 0)
	if net != nil && net.BuyNetPct > 0 {
		t.Fatal("flat prices earned oracle-label profit without executions")
	}
}

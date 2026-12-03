package strategy

import "testing"

type pairSetter interface {
	SetAI2Signals(func(string) (Result, Result))
}

func TestProviderPairAtomicEvaluation(t *testing.T) {
	s := NewSet(SetConfig{Enabled: map[string]bool{AI2StrategyName: true, AI2ProgName: true}})
	setter, ok := any(s).(pairSetter)
	if !ok {
		t.Fatal("AI2 module and forecast have no single-observation registration path")
	}
	calls := 0
	setter.SetAI2Signals(func(string) (Result, Result) {
		calls++
		score := .4
		if calls > 1 {
			score = .8
		}
		return Result{Name: AI2StrategyName, Signal: Buy, Score: score, Fired: true}, Result{Name: AI2ProgName, Signal: Buy, Score: score, Fired: true}
	})
	rows := s.EvaluateAllForTicker(nil, "SBER")
	if calls != 1 || len(rows) != 2 || rows[0].Score != .4 || rows[1].Score != .4 {
		t.Fatal("one evaluation mixed source observations", calls, rows)
	}
}

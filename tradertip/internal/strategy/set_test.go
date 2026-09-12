package strategy

import (
	"math"
	"testing"
)

// mkCandles строит ряд свечей из закрытий с заданным «размахом» (High/Low вокруг Close).
func mkCandlesV(closes []float64, vol float64) []Candle {
	cs := make([]Candle, len(closes))
	for i, c := range closes {
		rng := math.Abs(c - closes[maxi(i-1, 0)])
		cs[i] = Candle{High: c + 0.5, Low: c - 0.5, Close: c, Volume: vol}
		_ = rng
	}
	return cs
}

func maxi(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// mkRange — горизонтальный диапазон вокруг base со случайным (но детерминированным) шумом.
func mkRange(n int, base, noise, vol float64) []Candle {
	cs := make([]Candle, n)
	if n == 0 {
		return cs
	}
	prev := base
	for i := 0; i < n; i++ {
		c := base + math.Sin(float64(i))*noise
		hi, lo := c+noise, c-noise
		if hi < prev {
			hi = prev + noise
		}
		cs[i] = Candle{High: hi, Low: lo, Close: c, Volume: vol}
		prev = c
	}
	return cs
}

func TestSetDefaults(t *testing.T) {
	s := NewSet(SetConfig{})
	names := s.Names()
	if len(names) != len(defaultOrder) {
		t.Fatalf("ожидали %d стратегий, got %d: %v", len(defaultOrder), len(names), names)
	}
	if names[0] != "композит" {
		t.Fatalf("первая стратегия должна быть композит, got %s", names[0])
	}
	// Все Scores конечны и в [-1,1].
	cs := mkRange(60, 100, 0.5, 1e6)
	scores := s.Scores(cs)
	if len(scores) != len(names) {
		t.Fatalf("Scores длина %d != names %d", len(scores), len(names))
	}
	for i, v := range scores {
		if math.IsNaN(v) || v < -1 || v > 1 {
			t.Fatalf("балл %s=%v вне [-1,1] или NaN", names[i], v)
		}
	}
	// Компоненты композита — 14 значений.
	if comp := s.Components(cs); len(comp) != 14 {
		t.Fatalf("ожидали 14 компонентов композита, got %d", len(comp))
	}
}

func TestSetDisable(t *testing.T) {
	s := NewSet(SetConfig{Enabled: map[string]bool{"композит": true}})
	names := s.Names()
	if len(names) != 1 || names[0] != "композит" {
		t.Fatalf("ожидали только композит, got %v", names)
	}
}

// TestSetConcurrentBreakoutWindow защищает общее состояние набора при одновременной
// работе автотрейдера и дашборда: окно пробоя переключается, а стратегии читаются.
func TestSetConcurrentBreakoutWindow(t *testing.T) {
	s := NewSet(SetConfig{})
	cs := mkRange(80, 100, 0.8, 1e6)
	done := make(chan struct{})
	for i := 0; i < 4; i++ {
		go func() {
			defer func() { done <- struct{}{} }()
			for j := 0; j < 100; j++ {
				_ = s.EvaluateAll(cs)
			}
		}()
	}
	for j := 0; j < 200; j++ {
		s.SetBreakoutWindow(j%2 == 0)
	}
	for i := 0; i < 4; i++ {
		<-done
	}
}

func TestSetPureOR(t *testing.T) {
	// Набор с единственной стратегией-стабом, которая подаёт Buy — итог должен быть Buy.
	cs := mkCandlesV([]float64{10, 10, 11, 12, 11, 11, 12, 13}, 100)
	s := &Set{list: []NamedStrategy{fakeStrategy{"A", Buy, 0.5, "детали"}}}
	sig, reason := s.SignalCandles(cs)
	if sig != Buy {
		t.Fatalf("ожидали Buy при срабатывании стратегии, got %s", sig)
	}
	if reason == "" {
		t.Fatalf("ожидали причину со списком стратегий")
	}
	if sc := s.ScoreCandles(cs); math.Abs(sc-0.5) > 1e-9 {
		t.Fatalf("ожидали Score=0.5, got %v", sc)
	}
	if w := s.Winning(cs); w != "A" {
		t.Fatalf("ожидали Winning=A, got %s", w)
	}
}

func TestSetHoldWhenNoneFired(t *testing.T) {
	cs := mkCandlesV([]float64{10, 10, 11, 12}, 100)
	s := &Set{list: []NamedStrategy{fakeStrategy{"A", Hold, 0, ""}}}
	if sig, _ := s.SignalCandles(cs); sig != Hold {
		t.Fatalf("без срабатываний ожидали Hold, got %s", sig)
	}
}

// fakeStrategy — стаб стратегии для теста агрегации.
type fakeStrategy struct {
	name   string
	sig    Signal
	score  float64
	detail string
}

func (f fakeStrategy) Name() string { return f.name }
func (f fakeStrategy) Evaluate(cs []Candle) Result {
	return Result{Name: f.name, Signal: f.sig, Score: f.score, Fired: f.sig != Hold, Detail: f.detail}
}

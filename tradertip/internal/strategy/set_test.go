package strategy

import (
	"math"
	"testing"
)

func TestSelectionBindsSignalStrategyAndLevels(t *testing.T) {
	s := NewSet(SetConfig{})
	buy := Result{Name: "покупка", Signal: Buy, Score: .8, Fired: true, TP: 102, SL: 98}
	sell := Result{Name: "продажа", Signal: Sell, Score: -.8, Fired: true, TP: 96, SL: 104}
	wait := Result{Name: "наблюдение", Signal: Hold, Score: 1, TP: 900, SL: 1}
	for _, results := range [][]Result{{buy, sell, wait}, {sell, wait, buy}} {
		got := s.SelectFrom(results)
		if got.Signal != Hold || got.Score != 0 || got.Winner != "" || got.TP != 0 || got.SL != 0 {
			t.Fatalf("tie inherited an unselected strategy: %+v", got)
		}
	}
	sell.Score = -.9
	got := s.SelectFrom([]Result{buy, wait, sell})
	if got.Signal != Sell || got.Score != -.9 || got.Winner != sell.Name || got.TP != sell.TP || got.SL != sell.SL {
		t.Fatalf("outcome was assembled from different sources: %+v", got)
	}
}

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
	if names[0] != "композит" {
		t.Fatalf("первая стратегия должна быть композит, got %s", names[0])
	}
	// Конкретных (свечных) стратегий — 11; ИИ-модуль, ИИ-прогноз, ИИ2-модуль и
	// ИИ2-прогноз — 12..15-я, подставляются по тикеру при подключённых провайдерах
	// и в Names() не входят (см. EvaluateAllForTicker).
	if len(names) != len(defaultOrder)-4 {
		t.Fatalf("ожидали %d свечных стратегий, got %d: %v", len(defaultOrder)-4, len(names), names)
	}
	// Признаковый вектор набора — полной ширины NStrategies: 11 свечных + слои ИИ-стратегий.
	cs := mkRange(60, 100, 0.5, 1e6)
	scores := s.Scores(cs)
	if len(scores) != NStrategies {
		t.Fatalf("Scores длина %d != NStrategies %d", len(scores), NStrategies)
	}
	for i, v := range scores {
		if math.IsNaN(v) || v < -1 || v > 1 {
			t.Fatalf("балл [%d]=%v вне [-1,1] или NaN", i, v)
		}
	}
	// Компоненты композита — 14 значений.
	if comp := s.Components(cs); len(comp) != 14 {
		t.Fatalf("ожидали 14 компонентов композита, got %d", len(comp))
	}
}

// TestAIStrategyInSet проверяет, что 12-я стратегия «ИИ-модуль» подставляется по тикеру
// (SetAISignal), участвует в балле/карте набора и попадает в признаковый вектор
// NStrategies, не ломая путь без провайдера.
func TestAIStrategyInSet(t *testing.T) {
	cs := mkRange(60, 100, 0.5, 1e6)
	// Без провайдера — набор из 11 свечных, ИИ-модуля в результатах нет.
	s0 := NewSet(SetConfig{})
	if rs := s0.EvaluateAllForTicker(cs, "SBER"); len(rs) != 11 {
		t.Fatalf("без провайдера ожидали 11 результатов, got %d", len(rs))
	}
	// С провайдерами — 12-я «ИИ-модуль» и 13-я «ИИ-прогноз» добавляются по тикеру.
	s := NewSet(SetConfig{})
	s.SetAISignal(func(ticker string) Result {
		if ticker != "SBER" {
			return Result{Name: AIStrategyName}
		}
		return Result{Name: AIStrategyName, Signal: Sell, Score: -0.8, Fired: true, Detail: "ИИ: сильная продажа"}
	})
	s.SetAIProgSignal(func(ticker string) Result {
		if ticker != "SBER" {
			return Result{Name: AIProgName}
		}
		return Result{Name: AIProgName, Signal: Buy, Score: 0.6, Fired: true, Detail: "ИИ-прогноз: вход по прогнозу"}
	})
	rs := s.EvaluateAllForTicker(cs, "SBER")
	if len(rs) != 13 { // 11 свечных + ИИ-модуль + ИИ-прогноз (ИИ2-провайдеры не заданы)
		t.Fatalf("с провайдерами ожидали 13 результатов, got %d", len(rs))
	}
	// 12-я и 13-я позиции результата (14-я/15-я ИИ2 без провайдеров не подставляются).
	if ai := rs[len(rs)-2]; ai.Name != AIStrategyName || ai.Signal != Sell || ai.Score != -0.8 || !ai.Fired {
		t.Fatalf("ИИ-модуль не подставлен 12-м: %+v", ai)
	}
	prog := rs[len(rs)-1]
	if prog.Name != AIProgName || prog.Signal != Buy || prog.Score != 0.6 || !prog.Fired {
		t.Fatalf("ИИ-прогноз не подставлена 13-й: %+v", prog)
	}
	// Обе ИИ-стратегии попадают в карту силы и в признаковый вектор полной ширины.
	if m := s.ScoreMapFrom(rs); m[AIStrategyName] != -0.8 || m[AIProgName] != 0.6 {
		t.Fatalf("ИИ-стратегии нет в ScoreMap: %v", m)
	}
	vec := s.ScoresFrom(rs)
	if len(vec) != NStrategies || vec[NStrategies-4] != -0.8 || vec[NStrategies-3] != 0.6 {
		t.Fatalf("признаковый вектор ошибочен: len=%d ai=%v prog=%v",
			len(vec), vec[NStrategies-4], vec[NStrategies-3])
	}
	// Агрегированный сигнал учитывает обе ИИ-стратегии (SELL −0.8 сильнее BUY +0.6).
	sig, score, _ := s.AggregateFrom(rs)
	if sig != Sell || score > -0.7 {
		t.Fatalf("ИИ-стратегии не повлияли на агрегат: sig=%v score=%.2f", sig, score)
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

package model

import (
	"math"
	"sync"

	"tradertip/internal/trades"
)

// stat — накопленная статистика по сделкам (глобально или по одному тикеру).
type stat struct {
	N       int // всего сделок
	Wins    int
	WinSum  float64 // сумма прибыльных P/L (₽)
	LossSum float64 // сумма убыточных P/L (₽, ≤0 обычно)

	WinSumPct  float64 // сумма PnLPct прибыльных
	LossSumPct float64 // сумма PnLPct убыточных (≤0)
}

func (s *stat) add(t trades.Trade) {
	s.N++
	if t.Win || t.PnL >= 0 {
		s.Wins++
		s.WinSum += t.PnL
		s.WinSumPct += t.PnLPct
	} else {
		s.LossSum += t.PnL
		s.LossSumPct += t.PnLPct
	}
}

func (s *stat) winRate() float64 {
	if s.N == 0 {
		return 0.5
	}
	return float64(s.Wins) / float64(s.N)
}

// avgWinPct / avgLossPct — средние величины PnLPct сделок.
func (s *stat) avgWinPct() float64 {
	if s.Wins == 0 {
		return 0
	}
	return s.WinSumPct / float64(s.Wins)
}
func (s *stat) avgLossPct() float64 {
	w := s.N - s.Wins
	if w == 0 {
		return 0
	}
	return s.LossSumPct / float64(w)
}

// evPct — ожидаемая доходность одной сделки, в процентных пунктах.
func (s *stat) evPct() float64 {
	wr := s.winRate()
	return wr*s.avgWinPct() + (1-wr)*s.avgLossPct()
}

// evWithout — leave-one-out EV по тикеру: исключает одну сделку из оценки.
// Это нужно для честной метрики Accuracy: иначе текущий результат уже сидит
// в EV, и метрика проверяет сама себя.
func (s *stat) evWithout(t trades.Trade) float64 {
	if s.N <= 1 {
		return 0
	}
	c := *s
	if t.Win || t.PnL >= 0 {
		c.Wins--
		c.WinSum -= t.PnL
		c.WinSumPct -= t.PnLPct
	} else {
		c.LossSum -= t.PnL
		c.LossSumPct -= t.PnLPct
	}
	if c.N <= 0 {
		return 0
	}
	wr := float64(c.Wins) / float64(c.N)
	var avgWin, avgLoss float64
	if c.Wins > 0 {
		avgWin = c.WinSumPct / float64(c.Wins)
	}
	if w := c.N - c.Wins; w > 0 {
		avgLoss = c.LossSumPct / float64(w)
	}
	return wr*avgWin + (1-wr)*avgLoss
}

// confidence — уверенность в оценке (растёт с числом сделок, до 1).
func (s *stat) confidence() float64 {
	const K = 10.0
	return float64(s.N) / (float64(s.N) + K)
}

// Stats — лёгкая обучаемая статистика по тикерам и в целом.
type Stats struct {
	mu     sync.RWMutex
	global stat
	byTick map[string]*stat
}

func NewStats() *Stats {
	return &Stats{byTick: map[string]*stat{}}
}

// Learn добавляет сделку в статистику.
func (st *Stats) Learn(t trades.Trade) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.global.add(t)
	s := st.byTick[t.Ticker]
	if s == nil {
		s = &stat{}
		st.byTick[t.Ticker] = s
	}
	s.add(t)
}

// EV — ожидаемая доходность (в п.п.) для тикера и в целом.
func (st *Stats) EV(ticker string) (tickEV, globalEV float64) {
	st.mu.RLock()
	defer st.mu.RUnlock()
	if s := st.byTick[ticker]; s != nil {
		tickEV = s.evPct()
	}
	globalEV = st.global.evPct()
	return
}

// ByTickerUnlocked возвращает указатель на статистику тикера.
// Вызывается только при удержании Stats.mu или Analyzer.mu.
func (st *Stats) ByTickerUnlocked(ticker string) *stat {
	return st.byTick[ticker]
}

// WinRate возвращает win rate тикера (0.5, если нет данных).
func (st *Stats) WinRate(ticker string) float64 {
	st.mu.RLock()
	defer st.mu.RUnlock()
	if s := st.byTick[ticker]; s != nil {
		return s.winRate()
	}
	return 0.5
}

// Bias — историческое смещение рекомендации для тикера в [-1, 1]:
// положительный EV → ⟳ рекомендации вверх, отрицательный → вниз, масштабируется
// уверенностью (числом сделок).
func (st *Stats) Bias(ticker string) float64 {
	tickEV, globalEV := st.EV(ticker)
	ev := 0.7*tickEV + 0.3*globalEV
	// EV в п.п.: насыщаем около ±2% (tanh), домножая на уверенность.
	const scale = 0.02
	b := math.Tanh(ev / scale)
	st.mu.RLock()
	conf := 0.0
	if s := st.byTick[ticker]; s != nil {
		conf = s.confidence()
	} else {
		conf = st.global.confidence()
	}
	st.mu.RUnlock()
	return b * conf
}

// snapshot — копия статистики для обучения модели / сохранения.
func (st *Stats) snapshot() (global stat, byTick map[string]*stat) {
	st.mu.RLock()
	defer st.mu.RUnlock()
	byTick = make(map[string]*stat, len(st.byTick))
	for k, v := range st.byTick {
		c := *v
		byTick[k] = &c
	}
	return st.global, byTick
}

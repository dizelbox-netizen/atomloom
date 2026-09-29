package strategy

import (
	"fmt"
	"math"
)

// Файл dualmomentum.go — стратегия «Двойной моментум» (Gary Antonacci, «Dual
// Momentum Investing»). Соединяет АБСОЛЮТНЫЙ моментум (волатильность/цена
// относительно себя окно назад) с трендовым фильтром (цена над долгой SMA).
// Классика: не покупай актив, который сам по себе падает, и держись тренда.
// Это SELECTABLE-стратегия: в дефолтный набор движка не входит, подключается
// явно (относительный/кросс-секционный моментум по вселенной отдельно делает
// internal/backtest/cross.go).

// dualMomentum — абсолютный моментум с трендовым фильтром.
type dualMomentum struct {
	Lookback    int     // окно моментума в барах (по умолчанию 200 — «год» дневных)
	Slow        int     // период трендового фильтра SMA
	MinMomentum float64 // минимальный модуль абс. моментума (доля цены) для входа
}

func (s dualMomentum) Name() string { return "двойной-моментум" }

// Evaluate: покупка при положительном абс. моментуме И цене над SMA(Slow) —
// «актив растёт и в восходящем тренде»; продажа — зеркально (актив падает и под
// трендовым фильтром). Сила масштабируется величиной моментума.
func (s dualMomentum) Evaluate(cs []Candle) Result {
	r := Result{Name: s.Name(), Signal: Hold}
	n := len(cs)
	if n < s.Lookback+2 {
		return r
	}
	p := Closes(cs)
	last := p[n-1]
	base := p[n-1-s.Lookback]
	if base <= 0 {
		return r
	}
	mom := (last - base) / base
	sma := SMA(p, s.Slow)
	if math.IsNaN(sma) {
		return r
	}
	if mom >= s.MinMomentum && last > sma {
		sc := clamp(0.3+mom*8, 0, 1)
		r.Signal, r.Fired, r.Score = Buy, true, sc
		r.Detail = fmt.Sprintf("двойной-моментум: %.1f%% за %d бар, цена над SMA%d", mom*100, s.Lookback, s.Slow)
		return r
	}
	if mom <= -s.MinMomentum && last < sma {
		sc := clamp(-(0.3 - mom*8), -1, 0)
		r.Signal, r.Fired, r.Score = Sell, true, sc
		r.Detail = fmt.Sprintf("двойной-моментум: %.1f%% за %d бар, цена под SMA%d (медвежий)", mom*100, s.Lookback, s.Slow)
		return r
	}
	return r
}

// NewDualMomentum создаёт стратегию со значениями по умолчанию.
func NewDualMomentum() NamedStrategy {
	return dualMomentum{Lookback: 200, Slow: 200, MinMomentum: 0.02}
}

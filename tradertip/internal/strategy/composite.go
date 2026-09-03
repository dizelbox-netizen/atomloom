package strategy

import (
	"fmt"
	"math"
)

// Scored — стратегия, которая помимо сигнала возвращает численный балл силы
// (в диапазоне [-1, 1], где > 0 — «бычий»/покупать). Балл нужен для размера
// сделки и веса бумаги в диверсифицированной корзине.
type Scored interface {
	Indicator
	Score(prices []float64) float64
}

// VolScored — стратегия, дополнительно подтверждающая балл объёмом торгов
// («движение без объёма ненадёжно» — классика технического анализа).
type VolScored interface {
	Indicator
	ScoreVol(prices, volumes []float64) float64
}

// Composite — «сложная» стратегия: считает набор технических индикаторов,
// нормирует каждый в балл [-1, 1] и берёт их средневзвешенное значение —
// композитный балл силы бумаги. Сигнал выводится из балла порогами.
//
// Используемые индикаторы (все рассчитываемые из ряда цен закрытия):
//   - тренд — положение цены относительно медленной SMA;
//   - RSI — уровень перекупленности/перепроданности;
//   - MACD — гистограмма (быстрая/медленная EMA + сигнальная);
//   - моментум — скорость изменения цены за период (ROC);
//   - позиция цены в диапазоне high/low за период (аналог %K стохастика);
//   - полосы Боллинджера — положение цены относительно полос (возврат к среднему).
type Composite struct {
	Fast        int
	Slow        int
	RSI         int
	MACDFast    int
	MACDSlow    int
	MACDSignal  int
	Momentum    int
	RangePeriod int
	BollPeriod  int
	BollMult    float64

	// Веса компонентов для средневзвешенного.
	WtTrend    float64
	WtRSI      float64
	WtMACD     float64
	WtMomentum float64
	WtRange    float64
	WtBoll     float64

	BuyThr  float64 // балл >= BuyThr → ПОКУПАТЬ
	SellThr float64 // балл <= -SellThr → ПРОДАВАТЬ
}

// NewComposite создаёт композитную стратегию с разумными значениями по умолчанию.
func NewComposite() *Composite {
	return &Composite{
		Fast: 9, Slow: 21, RSI: 14,
		MACDFast: 12, MACDSlow: 26, MACDSignal: 9,
		Momentum: 10, RangePeriod: 14, BollPeriod: 20, BollMult: 2,
		WtTrend: 1.0, WtRSI: 0.6, WtMACD: 1.0, WtMomentum: 0.6,
		WtRange: 0.4, WtBoll: 0.4,
		// Небольшой порог: полоса Боллинджера (возврат к среднему) выступает
		// противовесом трендовым компонентам, частично гася их.
		BuyThr: 0.15, SellThr: 0.15,
	}
}

// need возвращает минимальное число свечей для расчёта всех компонентов.
func (c *Composite) need() int {
	if c.Slow < c.MACDSlow {
		return c.MACDSlow + c.MACDSignal + 2
	}
	return c.Slow + c.MACDSignal + 2
}

// Score возвращает средневзвешенный балл силы бумаги в [-1, 1].
// При недостатке данных возвращает 0 (нейтрально).
func (c *Composite) Score(prices []float64) float64 {
	n := len(prices)
	if n < c.need() {
		return 0
	}
	comp := []struct {
		w, v float64
	}{
		{c.WtTrend, trendScore(prices, c.Fast, c.Slow)},
		{c.WtRSI, rsiScore(prices, c.RSI)},
		{c.WtMACD, macdScore(prices, c.MACDFast, c.MACDSlow, c.MACDSignal)},
		{c.WtMomentum, momentumScore(prices, c.Momentum)},
		{c.WtRange, rangeScore(prices, c.RangePeriod)},
		{c.WtBoll, bollScore(prices, c.BollPeriod, c.BollMult)},
	}
	var wsum, acc float64
	for _, s := range comp {
		wsum += s.w
		acc += s.w * s.v
	}
	if wsum == 0 {
		return 0
	}
	return acc / wsum
}

// ScoreVol возвращает балл, дополнительно подтверждённый объёмом: растущий
// объём усиливает движение, спад объёма — ослабляет его (по классике теханализа).
// При отсутствии данных по объёму работает как обычный Score.
func (c *Composite) ScoreVol(prices, volumes []float64) float64 {
	base := c.Score(prices)
	if base == 0 {
		return 0
	}
	return clamp(base*volumeConfirm(volumes), -1, 1)
}

// volumeConfirm возвращает множитель [~0.85, 1.15] уверенности по объёму:
// существенный рост объёма подтверждает движение, резкий спад — ослабляет.
func volumeConfirm(volumes []float64) float64 {
	n := len(volumes)
	if n < 10 {
		return 1
	}
	k := 5
	recent := sumVol(volumes, n-k, n)
	earlier := sumVol(volumes, n-2*k, n-k)
	if earlier <= 0 {
		return 1
	}
	ratio := recent / earlier
	switch {
	case ratio >= 1.25:
		return 1.15
	case ratio <= 0.7:
		return 0.85
	default:
		return 1
	}
}

func sumVol(v []float64, a, b int) float64 {
	var s float64
	for i := a; i < b; i++ {
		s += v[i]
	}
	return s
}

// Signal выводит рекомендацию из композитного балла.
func (c *Composite) Signal(prices []float64) (Signal, string) {
	if len(prices) < c.need() {
		return Hold, fmt.Sprintf("недостаточно данных (нужно >= %d свечей, есть %d)", c.need(), len(prices))
	}
	sc := c.Score(prices)
	sig := Hold
	switch {
	case sc >= c.BuyThr:
		sig = Buy
	case sc <= -c.SellThr:
		sig = Sell
	}
	return sig, fmt.Sprintf("композит %+.2f | %s", sc, c.detail(prices))
}

func (c *Composite) detail(prices []float64) string {
	m := c.Components(prices)
	return fmt.Sprintf("тренд %+.2f RSI %+.2f MACD %+.2f мом %+.2f диапазон %+.2f бол %+.2f",
		m["тренд"], m["RSI"], m["MACD"], m["мом"], m["диапазон"], m["бол"])
}

// Components возвращает баллы отдельных индикаторов-компонентов (для подсветки).
// При недостатке данных возвращает nil.
func (c *Composite) Components(prices []float64) map[string]float64 {
	if len(prices) < c.need() {
		return nil
	}
	return map[string]float64{
		"тренд":    trendScore(prices, c.Fast, c.Slow),
		"RSI":      rsiScore(prices, c.RSI),
		"MACD":     macdScore(prices, c.MACDFast, c.MACDSlow, c.MACDSignal),
		"мом":      momentumScore(prices, c.Momentum),
		"диапазон": rangeScore(prices, c.RangePeriod),
		"бол":      bollScore(prices, c.BollPeriod, c.BollMult),
	}
}

func clamp(v, lo, hi float64) float64 {
	return math.Max(lo, math.Min(hi, v))
}

// RecentVol возвращает среднемодульное относительное изменение цены за последние
// ~14 баров — простую оценку волатильности (используется как масштаб для нормировки
// сигналов и для ориентиров stop-loss/take-profit).
func RecentVol(prices []float64) float64 {
	return recentVol(prices)
}

func recentVol(prices []float64) float64 {
	n := len(prices)
	k := 14
	if n-1 < k {
		k = n - 1
	}
	if k <= 0 {
		return 0.02
	}
	var s float64
	for i := n - k; i < n; i++ {
		if prices[i-1] > 0 {
			s += math.Abs(prices[i]-prices[i-1]) / prices[i-1]
		}
	}
	return s / float64(k)
}

// trendScore — цена относительно медленной SMA: >0 при цене выше тренда.
// Порог нормировки подстраивается под волатильность бумаги: в волатильном
// инструменте то же отклонение — это шум, а не сигнал (vol-targeting).
func trendScore(prices []float64, fast, slow int) float64 {
	s := SMA(prices, slow)
	last := prices[len(prices)-1]
	if s <= 0 {
		return 0
	}
	scale := 0.01 + 2*recentVol(prices)
	return clamp((last-s)/s/scale, -1, 1)
}

func rsiScore(prices []float64, period int) float64 {
	r := RSI(prices, period)
	if math.IsNaN(r) {
		return 0
	}
	return clamp((r-50)/35, -1, 1)
}

func macdScore(prices []float64, fast, slow, sig int) float64 {
	line := MACDLine(prices, fast, slow)
	sl := EMA(line, sig)
	last := len(prices) - 1
	hist := line[last] - sl[last]
	scale := prices[last] * 0.02
	if scale == 0 {
		return 0
	}
	return clamp(hist/scale, -1, 1)
}

func momentumScore(prices []float64, period int) float64 {
	if len(prices) < period+1 {
		return 0
	}
	prev := prices[len(prices)-1-period]
	last := prices[len(prices)-1]
	if prev <= 0 {
		return 0
	}
	scale := 0.01 + 1.5*recentVol(prices)
	return clamp((last-prev)/prev/scale, -1, 1)
}

// rangeScore — позиция последней цены внутри диапазона за период (аналог %K).
func rangeScore(prices []float64, period int) float64 {
	n := len(prices)
	if n < period+1 {
		return 0
	}
	window := prices[n-period-1 : n-1]
	lo, hi := window[0], window[0]
	for _, p := range window {
		if p < lo {
			lo = p
		}
		if p > hi {
			hi = p
		}
	}
	last := prices[n-1]
	if hi == lo {
		return 0
	}
	return clamp((last-lo)/(hi-lo)*2-1, -1, 1)
}

// bollScore — положение цены относительно полос Боллинджера (возврат к среднему):
// >0 когда цена у нижней полосы (недорого), <0 — у верхней (дорого).
func bollScore(prices []float64, period int, mult float64) float64 {
	n := len(prices)
	mid, upper, lower := BollingerBands(prices, period, mult, n-1)
	if math.IsNaN(mid) || upper == lower {
		return 0
	}
	posB := (prices[n-1] - lower) / (upper - lower)
	return clamp((0.5-posB)*2, -1, 1)
}

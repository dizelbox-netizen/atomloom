package strategy

// Candle — одна свеча ценового бара. В отличие от ряда цен закрытия (legacy
// Indicator) свечная стратегия учитывает полный диапазон бара: максимум,
// минимум, цену закрытия и объём торгов. Так работают классические индикаторы
// (ATR, StochRSI, ADX, CCI, Donchian, PSAR, Ichimoku, ...), которые опираются
// на размахи баров High-Low и подтверждение движений объёмом.
type Candle struct {
	High   float64 // максимум бара
	Low    float64 // минимум бара
	Close  float64 // цена закрытия
	Volume float64 // объём торгов в баре
}

// CandleEvaluated — оптимизированный интерфейс для наборов стратегий: сигнал,
// балл и причина вычисляются за один проход, а не повторным вызовом Signal+Score.
type CandleEvaluated interface {
	EvaluateCandles(candles []Candle) (Signal, string, float64)
}

// Closes возвращает ряд цен закрытия свечей (для legacy-индикаторов по Close).
func Closes(c []Candle) []float64 {
	out := make([]float64, len(c))
	for i := range c {
		out[i] = c[i].Close
	}
	return out
}

// Volumes возвращает ряд объёмов свечей (для legacy-индикаторов, подтверждающих
// движение объёмом).
func Volumes(c []Candle) []float64 {
	out := make([]float64, len(c))
	for i := range c {
		out[i] = c[i].Volume
	}
	return out
}

// Evaluate — единая точка вызова любой стратегии по свечам: возвращает сигнал,
// его причину и балл силы. Это основной вход для движка, дашборда и бэктеста:
// свечные стратегии (CandleScored/CandleIndicator) работают напрямую, а legacy
// (Indicator/Scored/VolScored — ряд цен закрытия) оборачиваются адаптером,
// извлекающим Close и Volume из свечей, поэтому все стратегии одинаково работают
// через одну функцию.
func Evaluate(s interface{}, candles []Candle) (Signal, string, float64) {
	if ev, ok := s.(CandleEvaluated); ok {
		return ev.EvaluateCandles(candles)
	}
	switch v := s.(type) {
	case CandleScored:
		sig, reason := v.SignalCandles(candles)
		return sig, reason, v.ScoreCandles(candles)
	case CandleIndicator:
		sig, reason := v.SignalCandles(candles)
		return sig, reason, 0
	}
	// legacy-индикаторы: работает по ряду цен закрытия.
	prices := Closes(candles)
	if vs, ok := s.(VolScored); ok {
		sig, reason := vs.Signal(prices)
		score := vs.ScoreVol(prices, Volumes(candles))
		return sig, reason, score
	}
	if sc, ok := s.(Scored); ok {
		sig, reason := sc.Signal(prices)
		return sig, reason, sc.Score(prices)
	}
	if ind, ok := s.(Indicator); ok {
		sig, reason := ind.Signal(prices)
		// Без собственного балла (не Scored/VolScored) используем знак сигнала,
		// чтобы сигнальные стратегии получали ненулевой балл для размера/корзины.
		switch sig {
		case Buy:
			return sig, reason, 1
		case Sell:
			return sig, reason, -1
		}
		return sig, reason, 0
	}
	return Hold, "стратегия не реализует ни один из интерфейсов", 0
}

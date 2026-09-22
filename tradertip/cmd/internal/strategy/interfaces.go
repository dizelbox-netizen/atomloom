package strategy

// Интерфейсы стратегий: базовый по ряду цен закрытия (Indicator), с численным
// баллом (Scored/VolScored) и свечные (CandleIndicator/CandleScored). Любая
// стратегия реализует ровно один из них; единая точка вызова — Evaluate.

// Indicator — интерфейс торговой стратегии по ряду цен закрытия.
// prices — хронологический ряд цен (от старой к новой).
type Indicator interface {
	Signal(prices []float64) (Signal, string)
}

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

// CandleIndicator — свечная стратегия по сигналу (без численного балла).
// candles — хронологический ряд свечей (от старой к новой).
type CandleIndicator interface {
	SignalCandles(candles []Candle) (Signal, string)
}

// CandleScored — свечная стратегия, которая помимо сигнала возвращает численный
// балл силы в [-1, 1] (больше нуля — «бычий»/покупать), используемый для размера
// сделки и веса бумаги в корзине.
type CandleScored interface {
	CandleIndicator
	ScoreCandles(candles []Candle) float64
}

package strategy

import (
	"fmt"
)

// RSI2 — стратегия «RSI(2) Ларри Вильямса»: агрессивный разворот на коррекции.
// Короткий 2-периодный RSI сильно колеблется в пределах широкого тренда; покупка —
// когда RSI(2) падает в глубокую перепроданность, но цена остаётся над долгой EMA
// (тренд вверх) — «подбираем откат». Продажа — зеркально под EMA при перекупленности.
type RSI2 struct {
	RSI   int     // период RSI (по умолчанию 2)
	EMA   int     // период фильтра-тренда (по умолчанию 200)
	Lower float64 // порог перепроданности (по умолчанию 10)
	Upper float64 // порог перекупленности (по умолчанию 90)
}

// NewRSI2 создаёт стратегию со значениями Ларри Вильямса по умолчанию.
func NewRSI2() *RSI2 {
	return &RSI2{RSI: 2, EMA: 200, Lower: 10, Upper: 90}
}

func (s *RSI2) need() int { return s.EMA + 1 }

func (s *RSI2) SignalCandles(candles []Candle) (Signal, string) {
	if len(candles) < s.need() {
		return Hold, fmt.Sprintf("недостаточно данных для расчёта (нужно >= %d свечей, есть %d)", s.need(), len(candles))
	}
	prices := Closes(candles)
	rsiArr := RSIArr(prices, s.RSI)
	ema := EMA(prices, s.EMA)
	last := len(prices) - 1
	prev := last - 1
	rsi := rsiArr[last]
	emaV := ema[last]
	reason := fmt.Sprintf("RSI%d %.1f | EMA%d %.2f | цена %.2f",
		s.RSI, rsi, s.EMA, emaV, prices[last])

	// Разворот: вчера RSI был глубже порога, сегодня выходит из него.
	if rsi < s.Lower && prices[last] > emaV {
		return Buy, reason + " | RSI(2) перепродан и цена над EMA (откат в тренде)"
	}
	if rsi > s.Upper && prices[last] < emaV {
		return Sell, reason + " | RSI(2) перекуплен и цена под EMA (откат вниз)"
	}
	if rsiArr[prev] < s.Lower && prices[last] > emaV && rsi > rsiArr[prev] {
		return Buy, reason + " | RSI(2) начинает выход из перепроданности над EMA"
	}
	if rsiArr[prev] > s.Upper && prices[last] < emaV && rsi < rsiArr[prev] {
		return Sell, reason + " | RSI(2) начинает уход из перекупленности под EMA"
	}
	return Hold, reason + " | нет агрессивного отката"
}

// Score возвращает балл силы для композита по правилу Ларри Вильямса для
// mean-reversion RSI(2); направленность — фильтр-тренда EMA(s.EMA):
//   - цена НАД EMA (тренд вверх) → чем глубже перепроданность RSI(2), тем сильнее
//     сигнал ПОКУПКИ отката: (50−rsi)/50, диапазон [−1, +1];
//   - цена ПОД EMA (тренд вниз) → по правилу Ларри Вильямса лонги запрещены: балл
//     не бывает положительным (композит не покупает откаты вне восходящего тренда),
//     а перекупленность RSI(2) под EMA — вершина отскока → отрицательный вклад.
func (s *RSI2) ScoreCandles(candles []Candle) float64 {
	if len(candles) < s.need() {
		return 0
	}
	prices := Closes(candles)
	rsiArr := RSIArr(prices, s.RSI)
	ema := EMA(prices, s.EMA)
	last := len(prices) - 1
	rsi := rsiArr[last]
	above := prices[last] > ema[last]
	rev := (50 - rsi) / 50
	if above {
		return clamp(rev, -1, 1)
	}
	// Под долгой EMA лонги запрещены: допускаем только неположительные значения.
	return clamp(rev, -1, 0)
}

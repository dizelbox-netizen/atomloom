package main

// Файл engine_kelly.go — «Kelly-кап» (топ-500: №406, дробный Келли Van Tharp/Торпа):
// ограничиваем риск на сделку дробной долей оптимальной доли Келли, посчитанной по
// фактическим R-мультиплям недавних сделок. Такая привязка ВСЕГДА уменьшает размер
// при слабом или отрицательном эдже и НИКОГДА не увеличивает его сверх риск-движка —
// защищает капитал от чрезмерного сайзинга в отсутствие подтверждённой прибыльности.
// Включается флагом --kelly-cap (по умолчанию выключено — поведение не меняется).

import (
	"math"

	"tradertip/internal/trades"
)

// kellySizingFactor возвращает множитель размера (0..1] по дробному Келли.
// f* = p − q/b, где p — win-rate, q = 1−p, b = средний выигрыш ÷ средний убыток
// (оба в R-единицах). Берём консервативную дробь kellyFrac (0.25×Келли) и нормируем
// к уже заложенному PerTradeRisk: если Келли разрешает риск ОБРАТНОЙ долей меньше,
// чем заложено в риск-движок, размер уменьшается кратно. Мало сделок (< kellyMinTrades)
// и отсутствие данных → 1 (не вмешиваемся). Отрицательный эдж (Kelly ≤ 0) → floor.
func kellySizingFactor(tr []trades.Trade, perTradeRisk float64) float64 {
	if math.IsNaN(perTradeRisk) || math.IsInf(perTradeRisk, 0) || perTradeRisk <= 0 || perTradeRisk > 1 {
		return 0
	}
	const (
		kellyFrac      = 0.25 // дробный Келли (консервативная «четверть»)
		kellyMinTrades = 10   // минимум сделок для надёжной оценки
		floor          = 0.2  // нижний множитель (не замораживать торговлю в ноль)
	)
	wins, losses := 0, 0
	var sumWin, sumLoss float64
	for _, t := range tr {
		r := t.RMultiple
		if math.IsNaN(r) || math.IsInf(r, 0) {
			return 0
		}
		switch {
		case r > 0:
			wins++
			sumWin += r
		case r < 0:
			losses++
			sumLoss += -r
		}
		if math.IsInf(sumWin, 0) || math.IsInf(sumLoss, 0) {
			return 0
		}
	}
	n := wins + losses
	if n < kellyMinTrades {
		return 1 // недостаточно истории — не корректируем
	}
	p := float64(wins) / float64(n)
	q := 1 - p
	b := 1.0
	if wins > 0 && losses > 0 {
		b = (sumWin / float64(wins)) / (sumLoss / float64(losses))
		if b <= 0 || math.IsNaN(b) || math.IsInf(b, 0) {
			return 0
		}
	}
	kelly := p - q/b
	if kelly <= 0 {
		return floor // отрицательный эдж — минимальный риск
	}
	f := kellyFrac * kelly / perTradeRisk
	switch {
	case f >= 1:
		return 1
	case f < floor:
		return floor
	default:
		return f
	}
}

// kellySizeFactor — метод движка: собирает недавние сделки из trades.Store и считает
// множитель дробного Келли. Отключённый cap даёт 1; недоступный обязательный
// источник или некорректная арифметика дают 0, а не полный размер.
func (e *Engine) kellySizeFactor() float64 {
	factor, _ := e.kellySizeFactorObserved(false)
	return factor
}

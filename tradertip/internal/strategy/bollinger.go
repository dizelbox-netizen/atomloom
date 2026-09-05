package strategy

import "fmt"

// Bollinger — стратегия возврата к среднему (mean-reversion) по полосам Боллинджера.
//
// Логика:
//   - ПОКУПАТЬ — цена пересекает нижнюю полосу сверху вниз (перепроданность → отскок);
//   - ПРОДАВАТЬ — цена пересекает верхнюю полосу снизу вверх (перекупленность);
//   - иначе — НЕ ТОРГОВАТЬ.
type Bollinger struct {
	Period int     // окно скользящего среднего (по умолчанию 20)
	Mult   float64 // множитель стандартного отклонения (по умолчанию 2)
}

// NewBollinger создаёт стратегию Bollinger со значениями по умолчанию (20, 2).
func NewBollinger() Indicator {
	return &Bollinger{Period: 20, Mult: 2}
}

func (b *Bollinger) Signal(prices []float64) (Signal, string) {
	n := len(prices)
	if n < b.Period+2 {
		return Hold, fmt.Sprintf("недостаточно данных для расчёта (нужно >= %d свечей, есть %d)", b.Period+2, n)
	}
	last := n - 1
	prev := n - 2
	_, uPrev, lPrev := BollingerBands(prices, b.Period, b.Mult, prev)
	mid, upper, lower := BollingerBands(prices, b.Period, b.Mult, last)
	reason := fmt.Sprintf("цена %.2f | SMA%d %.2f | верх %.2f | низ %.2f",
		prices[last], b.Period, mid, upper, lower)

	if prices[prev] > lPrev && prices[last] < lower {
		return Buy, reason + " | цена ушла ниже нижней полосы (перепроданность)"
	}
	if prices[prev] < uPrev && prices[last] > upper {
		return Sell, reason + " | цена ушла выше верхней полосы (перекупленность)"
	}
	return Hold, reason
}

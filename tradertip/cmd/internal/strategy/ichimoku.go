package strategy

import (
	"fmt"
)

// Ichimoku — стратегия на облаке Ишимоку (японский комплексный индикатор).
// Учитывает тенкан/киджун-кроссовер (быстрые/медленные линии равновесия),
// положение цены относительно облака и взаимное положение линий. Покупка —
// цена над облаком и тенкан выше киджуна; продажа — зеркально.
type Ichimoku struct {
	Tenkan int // период тенкан-сен (по умолчанию 9)
	Kijun  int // период киджун-сен (по умолчанию 26)
	Senkou int // период опережающего облака (по умолчанию 52)
}

// NewIchimoku создаёт стратегию со классическими значениями по умолчанию.
func NewIchimoku() *Ichimoku {
	return &Ichimoku{Tenkan: 9, Kijun: 26, Senkou: 52}
}

func (s *Ichimoku) need() int { return s.Senkou + 2 }

func (s *Ichimoku) SignalCandles(candles []Candle) (Signal, string) {
	if len(candles) < s.need() {
		return Hold, fmt.Sprintf("недостаточно данных для расчёта (нужно >= %d свечей, есть %d)", s.need(), len(candles))
	}
	tk, kj, spA, spB := IchimokuValues(candles, s.Tenkan, s.Kijun, s.Senkou)
	last := candles[len(candles)-1].Close
	reason := fmt.Sprintf("цена %.2f | тенкан %.2f | киджун %.2f | облако [%.2f…%.2f]",
		last, tk, kj, spB, spA)

	// Облако: верхняя граница — максимум(сенкоуA, сенкоуB).
	cloudTop, cloudBot := spA, spB
	if cloudBot > cloudTop {
		cloudTop, cloudBot = cloudBot, spA
	}
	switch {
	case tk > kj && last > cloudTop:
		return Buy, reason + " | цена над облаком, тенкан над киджуном (бычий)"
	case tk < kj && last < cloudBot:
		return Sell, reason + " | цена под облаком, тенкан под киджуном (медвежий)"
	default:
		return Hold, reason + " | тренд Ишимоку неопределён"
	}
}

// Score возвращает балл по положению цены и линий относительно облака.
func (s *Ichimoku) ScoreCandles(candles []Candle) float64 {
	if len(candles) < s.need() {
		return 0
	}
	tk, kj, spA, spB := IchimokuValues(candles, s.Tenkan, s.Kijun, s.Senkou)
	last := candles[len(candles)-1].Close
	// знак: цена над облаком и тенкан>киджун — бычий
	base := 0.0
	if last > spA && last > spB {
		base = 0.5
	} else if last < spA && last < spB {
		base = -0.5
	}
	if tk > kj {
		base += 0.5
	} else {
		base -= 0.5
	}
	return clamp(base, -1, 1)
}

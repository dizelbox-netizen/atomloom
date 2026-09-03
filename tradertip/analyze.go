package main

import (
	"math"

	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

// Quote — результат анализа одной бумаги.
type Quote struct {
	Ticker string          `json:"ticker"`
	Name   string          `json:"name"`
	Sector string          `json:"sector"`
	Price  float64         `json:"price"`
	Signal strategy.Signal `json:"signal"`
	Reason string          `json:"reason"`
	// BuyLimit / SellLimit — рекомендуемые цены лимитной заявки:
	// чуть ниже рынка для покупки и чуть выше для продажи (чтобы заявка
	// гарантированно имела приоритет исполнения и дала небольшую подушку).
	BuyLimit  float64 `json:"buyLimit"`
	SellLimit float64 `json:"sellLimit"`
	Error     string  `json:"error,omitempty"`
}

// analyze строит ряд цен закрытия и считает сигнал стратегии плюс
// рекомендуемые цены лимитных заявок по последней цене.
func analyze(ind strategy.Indicator, s Stock, candles []moex.Candle, buyBuffer, sellBuffer float64) Quote {
	q := Quote{Ticker: s.Ticker, Name: s.Name, Sector: s.Sector}
	if len(candles) == 0 {
		q.Error = "нет данных"
		return q
	}
	prices := make([]float64, len(candles))
	for i, c := range candles {
		prices[i] = c.Close
	}
	last := prices[len(prices)-1]
	q.Price = last
	q.Signal, q.Reason = ind.Signal(prices)
	q.BuyLimit = roundPrice(last * (1 - buyBuffer))
	q.SellLimit = roundPrice(last * (1 + sellBuffer))
	return q
}

// roundPrice округляет цену с точностью, зависящей от её величины: у дешёвых
// бумаг (доли рубля) нужно больше знаков после запятой, иначе буфер между ценой
// покупки и продажи стирается.
func roundPrice(v float64) float64 {
	switch {
	case v >= 10:
		return math.Round(v*100) / 100 // 2 знака
	case v >= 1:
		return math.Round(v*1000) / 1000 // 3 знака
	default:
		return math.Round(v*10000) / 10000 // 4 знака
	}
}

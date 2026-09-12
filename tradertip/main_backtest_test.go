package main

import (
	"context"
	"testing"
	"time"

	"tradertip/internal/moex"
)

// fakeLotSource отдаёт одну свечу по любому тикеру, чтобы проверить прокидывание
// реальных лотов в корзинный бэктест.
type fakeLotSource struct{}

func (fakeLotSource) Candles(context.Context, string, int, time.Time, time.Time) ([]moex.Candle, error) {
	return []moex.Candle{{Begin: time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC), Close: 1, High: 1, Low: 1, Volume: 1}}, nil
}

// TestLoadBasketStocksUsesMOEXLot проверяет, что лоты из ISS не заменяются единицей:
// для дешёвых бумаг это критично для реалистичности и пригодности стратегии.
func TestLoadBasketStocksUsesMOEXLot(t *testing.T) {
	stocks := []Stock{
		{Ticker: "TGKA", Lot: 0},
		{Ticker: "CUSTOM", Lot: 25},
	}
	got := loadBasketStocks(context.Background(), fakeLotSource{}, stocks, 60, 1, map[string]int{"TGKA": 100_000})
	if len(got) != 2 {
		t.Fatalf("ожидали 2 бумаги, got %d", len(got))
	}
	lotByTicker := map[string]int{}
	for _, st := range got {
		lotByTicker[st.Ticker] = st.Lot
	}
	if lotByTicker["TGKA"] != 100_000 {
		t.Fatalf("лот TGKA = %d, ожидали 100000", lotByTicker["TGKA"])
	}
	if lotByTicker["CUSTOM"] != 25 {
		t.Fatalf("явный лот CUSTOM = %d, ожидали 25", lotByTicker["CUSTOM"])
	}
}

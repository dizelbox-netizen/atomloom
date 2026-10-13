package main

import (
	"os"
	"testing"
)

// TestAllSharesStocksLive — живой смоук get списка АКЦИЙ с MOEX: только акции
// (обыкновенные/привилегированные, без ETF/ПИФов), отсортированы по обороту ₽
// (в топе — ликвидность типа LKOH/SBER, а не алфавит ABIO). Ходит в сеть,
// поэтому по умолчанию скипается (тесты проекта не ходят в сеть); запуск вручную:
// LIVE=1 go test -run TestAllSharesStocksLive -v .
func TestAllSharesStocksLive(t *testing.T) {
	if os.Getenv("LIVE") != "1" {
		t.Skip("живой тест: нужен LIVE=1, чтобы ходить в сеть MOEX")
	}
	stocks, err := allSharesStocks()
	if err != nil {
		t.Fatalf("allSharesStocks: %v", err)
	}
	if len(stocks) < 112 {
		t.Fatalf("подозрительно мало бумаг: %d (ожидали >= 112 акций с биржи)", len(stocks))
	}
	// В топе по обороту должны быть реальные лидеры ликвидности, а не алфавитный ABIO.
	liquidTop := map[string]bool{"LKOH": false, "SBER": false, "GAZP": false}
	for _, s := range stocks[:30] {
		if _, ok := liquidTop[s.Ticker]; ok {
			liquidTop[s.Ticker] = true
		}
	}
	for tick, found := range liquidTop {
		if !found {
			t.Errorf("%s не попал в топ-30 по обороту", tick)
		}
	}
	for _, s := range stocks[:3] {
		t.Logf("топ-3 по обороту: %s (%s)", s.Ticker, s.Name)
	}
	t.Logf("всего бумаг: %d (первый из них берётся --minutes-top=N)", len(stocks))
}

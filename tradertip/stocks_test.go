package main

import "testing"

func TestDefaultStocksCount(t *testing.T) {
	if len(defaultStocks) != 100 {
		t.Fatalf("ожидали ровно 100 бумаг в списке, got %d", len(defaultStocks))
	}
}

func TestDefaultStocksUnique(t *testing.T) {
	seen := map[string]struct{}{}
	for _, s := range defaultStocks {
		if s.Ticker == "" {
			t.Fatalf("бумага без тикера: %+v", s)
		}
		if _, ok := seen[s.Ticker]; ok {
			t.Fatalf("дубль тикера %s", s.Ticker)
		}
		seen[s.Ticker] = struct{}{}
	}
}

func TestEachStockHasNameAndSector(t *testing.T) {
	for _, s := range defaultStocks {
		if s.Name == "" || s.Sector == "" {
			t.Fatalf("у бумаги %s пустое имя или сектор: %+v", s.Ticker, s)
		}
	}
}

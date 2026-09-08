package main

import "testing"

func TestDefaultStocksCount(t *testing.T) {
	if len(defaultStocks) != 112 {
		t.Fatalf("ожидали ровно 112 бумаг в списке, got %d", len(defaultStocks))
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

// TestBlueChipsMarkedPriority — признак «голубая фишка» проставляется встроенным
// справочником (SBER — да, обычная бумага — нет), а явное поле конфига имеет приоритет.
func TestBlueChipsMarkedPriority(t *testing.T) {
	stocks := applyPriority([]Stock{
		{Ticker: "SBER"},                 // голубая фишка по справочнику
		{Ticker: "GAZP", Priority: true}, // явно задана в конфиге
		{Ticker: "SGZH"},                 // обычная бумага
	})
	by := map[string]bool{}
	for _, s := range stocks {
		by[s.Ticker] = s.Priority
	}
	if !by["SBER"] {
		t.Fatal("SBER должна быть помечена голубой фишкой (справочник blueChips)")
	}
	if !by["GAZP"] {
		t.Fatal("GAZP должна сохранить явный признак Priority из конфига")
	}
	if by["SGZH"] {
		t.Fatal("SGZH не голубая фишка — Priority должен быть false")
	}
}

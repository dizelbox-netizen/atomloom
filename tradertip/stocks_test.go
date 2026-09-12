package main

import (
	"os"
	"path/filepath"
	"testing"
)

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

// TestLoadStocksSupportsJSONArray проверяет формат из документации: config.json
// может быть простым массивом записей Ticker/Name/Sector, а не только объектом
// с полем stocks.
func TestLoadStocksSupportsTickerArray(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`[" sber ", "gazp"]`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := loadStocks(path)
	if err != nil {
		t.Fatalf("loadStocks: %v", err)
	}
	if len(got) != 2 || got[0].Ticker != "SBER" || got[1].Ticker != "GAZP" {
		t.Fatalf("краткий массив тикеров не распознан: %+v", got)
	}
}

func TestLoadStocksSupportsTickerArrayInObject(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`{"stocks":["SBER","GAZP"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := loadStocks(path)
	if err != nil {
		t.Fatalf("loadStocks: %v", err)
	}
	if len(got) != 2 || got[0].Ticker != "SBER" || got[1].Ticker != "GAZP" {
		t.Fatalf("краткий список внутри объекта не распознан: %+v", got)
	}
}

func TestLoadStocksSupportsJSONArray(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	data := []byte(`[{"ticker":"SBER","name":"Сбербанк","sector":"Финансы","priority":true}]`)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := loadStocks(path)
	if err != nil {
		t.Fatalf("loadStocks: %v", err)
	}
	if len(got) != 1 || got[0].Ticker != "SBER" || got[0].Name != "Сбербанк" || !got[0].Priority {
		t.Fatalf("неожиданный конфиг из массива: %+v", got)
	}
}

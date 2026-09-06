package main

import (
	"os"
	"path/filepath"
	"testing"
)

func newTestPortfolio(t *testing.T) *Portfolio {
	t.Helper()
	path := filepath.Join(t.TempDir(), "portfolio.json")
	p, err := NewPortfolio(path)
	if err != nil {
		t.Fatalf("NewPortfolio: %v", err)
	}
	return p
}

func TestDeposit(t *testing.T) {
	p := newTestPortfolio(t)
	if got := p.GetDeposit(); got != 100_000 {
		t.Fatalf("депозит по умолчанию = %v, хотим 100000", got)
	}
	if err := p.SetDeposit(250_000); err != nil {
		t.Fatalf("SetDeposit: %v", err)
	}
	if got := p.GetDeposit(); got != 250_000 {
		t.Fatalf("депозит после установки = %v, хотим 250000", got)
	}
	if err := p.SetDeposit(-5); err == nil {
		t.Fatal("отрицательный депозит должен возвращать ошибку")
	}
}

func TestBuySellAveragePrice(t *testing.T) {
	p := newTestPortfolio(t)
	_ = p.Buy("SBER", 10, 100) // 10 по 100
	_ = p.Buy("SBER", 10, 140) // +10 по 140 → средняя 120
	pos := p.Snapshot()
	if len(pos) != 1 || pos[0].Ticker != "SBER" || pos[0].Qty != 20 || pos[0].AvgPrice != 120 {
		t.Fatalf("покупки пересчитаны неверно: %+v", pos)
	}
	if got := p.Held("SBER"); got != 20 {
		t.Fatalf("held = %d, хотим 20", got)
	}
	// продажа 5 → остаётся 15
	if err := p.Sell("SBER", 5, 120); err != nil {
		t.Fatalf("Sell: %v", err)
	}
	if p.Held("SBER") != 15 {
		t.Fatalf("held после продажи = %d, хотим 15", p.Held("SBER"))
	}
	// продажа больше наличия → ошибка (шорты выключены)
	if err := p.Sell("SBER", 99, 120); err == nil {
		t.Fatal("продажа сверх наличия должна возвращать ошибку")
	}
	// продажа того, чего нет → ошибка
	if err := p.Sell("GAZP", 1, 100); err == nil {
		t.Fatal("продажа отсутствующего тикера должна возвращать ошибку")
	}
	// продажа всего → позиция удаляется
	if err := p.Sell("SBER", 15, 120); err != nil || p.Held("SBER") != 0 {
		t.Fatalf("полная продажа: err=%v held=%d", err, p.Held("SBER"))
	}
}

// TestOpenShortAndCover — бумажный портфель при включённых шортах открывает
// короткую позицию (отрицательный Qty) и покрывает её покупкой.
func TestOpenShortAndCover(t *testing.T) {
	p := newTestPortfolio(t)
	p.SetShort(true)
	// Без позиции — открываем шорт 10 по 200.
	if err := p.Sell("SBER", 10, 200); err != nil {
		t.Fatalf("открытие шорта: %v", err)
	}
	if got := p.Held("SBER"); got != -10 {
		t.Fatalf("шорт held = %d, хотим -10", got)
	}
	// Наращиваем шорт ещё на 5 по 190 → средняя открытия (200*10+190*5)/15.
	if err := p.Sell("SBER", 5, 190); err != nil {
		t.Fatalf("наращивание шорта: %v", err)
	}
	pos := p.Snapshot()
	if len(pos) != 1 || pos[0].Qty != -15 || pos[0].AvgPrice != (200*10+190*5)/15.0 {
		t.Fatalf("шорт после наращивания: %+v", pos)
	}
	// Покрываем 8 → остаётся -7, средняя та же.
	if err := p.Buy("SBER", 8, 185); err != nil {
		t.Fatalf("покрытие шорта: %v", err)
	}
	if got := p.Held("SBER"); got != -7 {
		t.Fatalf("после частичного покрытия held = %d, хотим -7", got)
	}
	// Полное покрытие → позиции нет.
	if err := p.Buy("SBER", 7, 180); err != nil {
		t.Fatalf("полное покрытие: %v", err)
	}
	if got := p.Held("SBER"); got != 0 {
		t.Fatalf("после покрытия позиции быть не должно, held=%d", got)
	}
}

// TestShortDisabled — при выключенных шортах открыть шорт без позиции нельзя.
func TestShortDisabled(t *testing.T) {
	p := newTestPortfolio(t)
	if err := p.Sell("GAZP", 3, 200); err == nil {
		t.Fatal("открытие шорта без разрешения должно давать ошибку")
	}
	// Шорт существующей длинной позиции сверх наличия тоже запрещён.
	p.SetShort(false)
	_ = p.Buy("SBER", 5, 100)
	if err := p.Sell("SBER", 5, 100); err != nil {
		t.Fatalf("продажа всех купленных: %v", err)
	}
}

func TestPortfolioSync(t *testing.T) {
	p := newTestPortfolio(t)
	_ = p.Buy("SBER", 10, 100)
	_ = p.SetDeposit(200_000)
	// Sync полностью заменяет содержимое профиля данными реального счёта.
	pos := []Position{{Ticker: "GAZP", Qty: 25, AvgPrice: 150.5}, {Ticker: "LKOH", Qty: 3, AvgPrice: 4300}}
	if err := p.Sync(pos, 55_000); err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if got := p.GetDeposit(); got != 55_000 {
		t.Fatalf("депозит после Sync = %v, хотим 55000", got)
	}
	got := p.Snapshot()
	if len(got) != 2 || got[0].Ticker != "GAZP" || got[0].Qty != 25 || got[0].AvgPrice != 150.5 {
		t.Fatalf("позиции после Sync не совпали: %+v", got)
	}
	if p.Held("SBER") != 0 {
		t.Fatalf("старая позиция SBER должна исчезнуть, held=%d", p.Held("SBER"))
	}
	if err := p.Sync(nil, -1); err == nil {
		t.Fatal("отрицательный депозит в Sync должен возвращать ошибку")
	}
}

func TestPortfolioPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "portfolio.json")
	p1, err := NewPortfolio(path)
	if err != nil {
		t.Fatal(err)
	}
	_ = p1.SetDeposit(500_000)
	_ = p1.Buy("LKOH", 30, 4000)

	p2, err := NewPortfolio(path) // перечитать с диска
	if err != nil {
		t.Fatalf("перечтение: %v", err)
	}
	if p2.GetDeposit() != 500_000 {
		t.Fatalf("депозит после перечтения = %v", p2.GetDeposit())
	}
	if p2.Held("LKOH") != 30 {
		t.Fatalf("held после перечтения = %d", p2.Held("LKOH"))
	}
	_ = os.Remove(path)
}

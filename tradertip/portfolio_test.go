package main

import (
	"math"
	"os"
	"path/filepath"

	"testing"
	"tradertip/internal/broker"
	"tradertip/internal/execution"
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

// TestPortfolioRealizedPnL проверяет, что бумажный капитал меняется только на
// реализованный P/L, а не на номинал покупки/продажи.
func TestPortfolioRealizedPnL(t *testing.T) {
	p := newTestPortfolio(t)
	if err := p.Buy("SBER", 10, 100); err != nil {
		t.Fatal(err)
	}
	if err := p.Sell("SBER", 10, 110); err != nil {
		t.Fatal(err)
	}
	if got := p.GetDeposit(); got != 100_100 {
		t.Fatalf("после лонг-прибыли депозит = %.2f, ожидали 100100", got)
	}

	if err := p.SetDeposit(100_000); err != nil {
		t.Fatal(err)
	}
	p.SetShort(true)
	if err := p.Sell("GAZP", 10, 200); err != nil {
		t.Fatal(err)
	}
	if got := p.GetDeposit(); got != 100_000 {
		t.Fatalf("открытие шорта не должно реализовывать P/L, deposit=%.2f", got)
	}
	if err := p.Buy("GAZP", 10, 180); err != nil {
		t.Fatal(err)
	}
	if got := p.GetDeposit(); got != 100_200 {
		t.Fatalf("после шорт-прибыли депозит = %.2f, ожидали 100200", got)
	}
}

// TestPortfolioFailedOversellLeavesDeposit проверяет, что запрещённая продажа
// сверх позиции не меняет капитал до выброса ошибки.
func TestPortfolioFailedOversellLeavesDeposit(t *testing.T) {
	p := newTestPortfolio(t)
	if err := p.Buy("SBER", 10, 100); err != nil {
		t.Fatal(err)
	}
	// Deposit — общий капитал, а не свободные деньги; фиксируем его перед ошибкой.
	if err := p.SetDeposit(100_000); err != nil {
		t.Fatal(err)
	}
	if err := p.Sell("SBER", 11, 110); err == nil {
		t.Fatal("продажа сверх позиции без шортов должна возвращать ошибку")
	}
	if got := p.GetDeposit(); got != 100_000 {
		t.Fatalf("депозит не должен измениться при ошибке, got %.2f", got)
	}
}

// TestSyncPortfolioStoresEquity проверяет, что при синхронизации живого счета
// в Portfolio попадает общий капитал, а не только cash: иначе finalize вычтет
// стоимость позиций второй раз.
func TestSyncPortfolioStoresEquity(t *testing.T) {
	fb := &fakeBroker{
		positions: []broker.Position{{Ticker: "SBER", Qty: 10, AvgPrice: 100}},
		balance:   50_000,
	}
	pf := newTestPortfolio(t)
	if err := syncPortfolioFromBroker(pf, fb); err != nil {
		t.Fatal(err)
	}
	if got := pf.GetDeposit(); got != 51_000 {
		t.Fatalf("Portfolio.Deposit = %.2f, ожидали 51000", got)
	}
	if pf.Held("SBER") != 10 {
		t.Fatalf("позиция не синхронизирована: held=%d", pf.Held("SBER"))
	}
}

// TestPaperBrokerSellLongIntoShortUsesProceeds проверяет, что при перевороте из
// лонга в шорт выручка от продажи длинной части доступна под маржу.
func TestPaperBrokerSellLongIntoShortUsesProceeds(t *testing.T) {
	pf := newTestPortfolio(t)
	pf.SetShort(true)
	if err := pf.SetDeposit(1_000); err != nil {
		t.Fatal(err)
	}
	if err := pf.Buy("SBER", 1000, 100); err != nil {
		t.Fatal(err)
	}
	pb := &paperBroker{pf: pf}
	pb.SetLeverage(1)
	if _, err := pb.Sell("SBER", 1100, 100); err != nil {
		t.Fatalf("переворот с использованием выручки должен проходить: %v", err)
	}
	if got := pf.Held("SBER"); got != -100 {
		t.Fatalf("после переворота ожидали шорт 100 шт, got %d", got)
	}
}

// TestPaperBrokerRejectsUncoveredShort проверяет, что paper-шорт занимает маржу:
// продажи proceeds не могут использоваться для бесконечного наращивания позиции.
func TestPaperBrokerRejectsUncoveredShort(t *testing.T) {
	pf := newTestPortfolio(t)
	pf.SetShort(true)
	pb := &paperBroker{pf: pf}
	pb.SetLeverage(1)
	if _, err := pb.Sell("SBER", 1001, 100); err == nil {
		t.Fatal("шорт сверх маржи должен отклоняться")
	}
	if pf.Held("SBER") != 0 {
		t.Fatalf("отклоненный шорт не должен менять портфель, held=%d", pf.Held("SBER"))
	}
}

// TestPaperBrokerShortTopUpUsesOnlyNewMargin проверяет, что при наращивании
// уже открытого шорта в проверку маржи не попадает отрицательная «закрываемая
// длинная часть». Это делало лимит маржи слишком мягким.
func TestPaperBrokerShortTopUpUsesOnlyNewMargin(t *testing.T) {
	pf := newTestPortfolio(t)
	pf.SetShort(true)
	pb := &paperBroker{pf: pf}
	pb.SetLeverage(1)
	pb.SetCost(execution.CostModel{CommissionPct: 0.01})
	if _, err := pb.Sell("SBER", 985, 100); err != nil {
		t.Fatal(err)
	}
	// Свободной маржи меньше 100 ₽. Наращивание на 1 шт должно проверяться
	// как новый шорт, а не с fictive «закрытой длинной частью».
	if _, err := pb.Sell("SBER", 1, 100); err != nil {
		t.Fatalf("наращивание в пределах свободной маржи должно проходить: %v", err)
	}
	if _, err := pb.Sell("SBER", 6, 100); err == nil {
		t.Fatal("наращивание сверх свободной маржи должно отклоняться")
	}
}

// TestPaperBrokerRejectsOverbuy проверяет, что paper-брокер не позволяет купить
// больше, чем позволяет свободный капитал с учетом комиссии.
func TestPaperBrokerRejectsOverbuy(t *testing.T) {
	pf := newTestPortfolio(t)
	pb := &paperBroker{pf: pf}
	if _, err := pb.Buy("SBER", 1001, 100); err == nil {
		t.Fatal("покупка сверх свободного капитала должна отклоняться")
	}
	if len(pf.Snapshot()) != 0 {
		t.Fatalf("отклоненная покупка не должна менять портфель: %+v", pf.Snapshot())
	}
}

// TestPaperBrokerAppliesExecutionCost проверяет, что paper-исполнение использует
// fill-цену и комиссию, а не идеальный лимит без издержек.
func TestPaperBrokerAppliesExecutionCost(t *testing.T) {
	pf := newTestPortfolio(t)
	pb := &paperBroker{pf: pf}
	pb.SetCost(execution.CostModel{CommissionPct: 0.01, SpreadPct: 0.01, SlippagePct: 0.01})
	order, err := pb.Buy("SBER", 10, 100)
	if err != nil {
		t.Fatal(err)
	}
	if order.Price != 102 {
		t.Fatalf("fill покупки = %.2f, ожидали 102", order.Price)
	}
	pos := pf.Snapshot()[0]
	if pos.AvgPrice != 102 {
		t.Fatalf("средняя позиции = %.2f, ожидали 102", pos.AvgPrice)
	}
	// Депозит 100000 - 1020 (позиция) - 10.20 (комиссия) = 98969.80.
	if got, _ := pb.Balance(); math.Abs(got-98_969.80) > 1e-9 {
		t.Fatalf("баланс с издержками = %.2f, ожидали 98969.80", got)
	}
}

// TestPaperBrokerBalanceIsFreeCapital проверяет, что paper-брокер отдает свободные
// средства, а не общий депозит: иначе движок считал позиции второй раз.
func TestPaperBrokerBalanceIsFreeCapital(t *testing.T) {
	pf := newTestPortfolio(t)
	pb := &paperBroker{pf: pf}
	if got, _ := pb.Balance(); got != 100_000 {
		t.Fatalf("начальный баланс = %.2f, ожидали 100000", got)
	}
	if err := pf.Buy("SBER", 10, 100); err != nil {
		t.Fatal(err)
	}
	if got, _ := pb.Balance(); got != 99_000 {
		t.Fatalf("после покупки баланс = %.2f, ожидали 99000", got)
	}
	pf.SetShort(true)
	if err := pf.Sell("GAZP", 10, 200); err != nil {
		t.Fatal(err)
	}
	// Общий капитал 99000; поступление от шорта 2000 временно в балансе.
	if got, _ := pb.Balance(); got != 101_000 {
		t.Fatalf("после открытия шорта баланс = %.2f, ожидали 101000", got)
	}
}

// TestPaperBrokerLots проверяет, что бумажный портфель использует справочник
// реальных MOEX-лотов, а при отсутствии тикера безопасно возвращает 1.
func TestPaperBrokerLots(t *testing.T) {
	pb := &paperBroker{}
	pb.SetLots(map[string]int{"TGKA": 100_000, "SBER": 1})
	if got := pb.Lot("TGKA"); got != 100_000 {
		t.Fatalf("лот TGKA = %d, ожидали 100000", got)
	}
	if got := pb.Lot("UNKNOWN"); got != 1 {
		t.Fatalf("лот без справочника = %d, ожидали 1", got)
	}
}

// TestPaperBrokerShortEquityIsNotZeroed проверяет связку paper-брокера и движка:
// баланс с выручкой шорта минус стоимость короткой позиции должен давать депозит,
// иначе риск-движок видит почти нулевой капитал и блокирует торговлю.
func TestPaperBrokerShortEquityIsNotZeroed(t *testing.T) {
	pf := newTestPortfolio(t)
	pf.SetShort(true)
	pb := &paperBroker{pf: pf, leverage: 1}
	if err := pf.SetDeposit(100_000); err != nil {
		t.Fatal(err)
	}
	if _, err := pb.Sell("SBER", 1000, 100); err != nil {
		t.Fatal(err)
	}
	bal, err := pb.Balance()
	if err != nil {
		t.Fatal(err)
	}
	equity := bal - 1000*100 // движок добавляет отрицательную позицию к балансу
	if math.Abs(equity-100_000) > 1e-9 {
		t.Fatalf("equity шорта = %.2f, ожидали 100000", equity)
	}
}

// TestSyncPortfolioSubtractsShortLiability проверяет, что при синхронизации живого
// счета выручка шорта не превращается в фиктивный депозит.
func TestSyncPortfolioSubtractsShortLiability(t *testing.T) {
	pf := newTestPortfolio(t)
	fb := &fakeBroker{balance: 200_000, positions: []broker.Position{
		{Ticker: "SBER", Qty: -1000, AvgPrice: 100},
	}}
	if err := syncPortfolioFromBroker(pf, fb); err != nil {
		t.Fatal(err)
	}
	if got := pf.GetDeposit(); math.Abs(got-100_000) > 1e-9 {
		t.Fatalf("депозит с шортом = %.2f, ожидали 100000", got)
	}
}

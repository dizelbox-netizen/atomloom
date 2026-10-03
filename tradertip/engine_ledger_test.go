package main

import (
	"context"
	"math"
	"path/filepath"
	"testing"
	"time"
	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/trades"
)

func TestLedgerPnl(t *testing.T) {
	storeDir := filepath.Join(t.TempDir(), "data")
	st, err := trades.NewStore(storeDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.SetTrades(st)

	// Покупка 10 @100 и 10 @120 → средняя 110.
	eng.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, Reason: "покупка"}, nil)
	eng.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 120, Reason: "усреднение"}, nil)
	// Продажа 15 @130 → P/L (130-110)*15 = 300, остаётся 5 шт.
	eng.place(context.Background(), Action{Ticker: "SBER", IsBuy: false, Shares: 15, Price: 130, Reason: "частичная"}, nil)
	if ti, _ := st.All(); len(ti) != 0 {
		t.Fatalf("до закрытия позиции сделки быть не должно, got %d", len(ti))
	}
	// Закрытие остатка 5 @140 → +150, итого по позиции 450.
	eng.place(context.Background(), Action{Ticker: "SBER", IsBuy: false, Shares: 5, Price: 140, Reason: "закрытие"}, nil)

	ti, err := st.All()
	if err != nil {
		t.Fatalf("All: %v", err)
	}
	if len(ti) != 1 {
		t.Fatalf("ожидали 1 закрытую сделку, got %d: %+v", len(ti), ti)
	}
	tr := ti[0]
	if tr.Ticker != "SBER" || tr.Qty != 20 || tr.Win != true {
		t.Fatalf("сделка неверна: %+v", tr)
	}
	if tr.PnL < 449.9 || tr.PnL > 450.1 {
		t.Fatalf("P/L = %.2f, ожидали 450", tr.PnL)
	}
	if tr.EntryPrice != 110 || tr.ExitPrice != 140 {
		t.Fatalf("цены входа/выхода неверны: entry=%.2f exit=%.2f", tr.EntryPrice, tr.ExitPrice)
	}
}

// TestLedgerShortPnl — шорт: продажа 10 @100 (открытие), затем покрытие 10 @80.
// Прибыль шорта (100-80)*10=200, сделка помечена IsShort.

func TestLedgerShortPnl(t *testing.T) {
	storeDir := filepath.Join(t.TempDir(), "data")
	st, err := trades.NewStore(storeDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.SetTrades(st)

	// Открытие шорта: продажа без позиции.
	eng.place(context.Background(), Action{Ticker: "SBER", IsBuy: false, Short: true, Shares: 10, Price: 100, Reason: "открытие шорта"}, nil)
	if ti, _ := st.All(); len(ti) != 0 {
		t.Fatalf("до покрытия сделки быть не должно, got %d", len(ti))
	}
	// Покрытие шорта: покупка 10 @80.
	eng.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 80, Reason: "покрытие шорта"}, nil)

	ti, err := st.All()
	if err != nil {
		t.Fatalf("All: %v", err)
	}
	if len(ti) != 1 {
		t.Fatalf("ожидали 1 закрытую сделку, got %d: %+v", len(ti), ti)
	}
	tr := ti[0]
	if !tr.IsShort {
		t.Fatalf("сделка должна быть помечена как шорт: %+v", tr)
	}
	if tr.PnL < 199.9 || tr.PnL > 202.1 {
		t.Fatalf("P/L шорта = %.2f, ожидали ≈200", tr.PnL)
	}
	if tr.EntryPrice != 100 || tr.ExitPrice != 80 {
		t.Fatalf("цены входа/выхода шорта неверны: entry=%.2f exit=%.2f", tr.EntryPrice, tr.ExitPrice)
	}
}

// TestLedgerShortLosing — шорт в убыток: продали @100, цена выросла, покрыли @120.

func TestLedgerShortLosing(t *testing.T) {
	storeDir := filepath.Join(t.TempDir(), "data")
	st, err := trades.NewStore(storeDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.SetTrades(st)
	eng.place(context.Background(), Action{Ticker: "SBER", IsBuy: false, Short: true, Shares: 10, Price: 100, Reason: "открытие шорта"}, nil)
	eng.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 120, Reason: "покрытие шорта"}, nil)
	ti, _ := st.All()
	if len(ti) != 1 || !ti[0].IsShort || ti[0].PnL >= 0 {
		t.Fatalf("шорт в убыток должен дать P/L<0 и IsShort, got %+v", ti)
	}
}

// TestEODExitClosesShortHard — при наступлении жёсткого реза короткая позиция
// принудительно покрывается покупкой.

func TestLedgerNoPnlWithoutStore(t *testing.T) {
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	// Без SetTrades — сделки никуда не пишутся, ошибок нет.
	eng.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, Reason: "покупка"}, nil)
	eng.place(context.Background(), Action{Ticker: "SBER", IsBuy: false, Shares: 10, Price: 110, Reason: "закрытие"}, nil)
}

// addWorking добавляет в движок заявку «в работе» с биржевым OrderID (как после
// SyncingWorking/размещения) для тестов дедупликации.

func TestEntryIndicatorsInTrade(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	sts, err := trades.NewStore(dir)
	if err != nil {
		t.Fatalf("trades.NewStore: %v", err)
	}
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.SetTrades(sts)

	// Цикл до покупки: признаки бумаги «вошли» в предыдущий цикл, включая фильтры входа.
	eng.mu.Lock()
	eng.prevRegime["SBER"] = "тренд"
	eng.prevInd["SBER"] = fillVec(0.62)
	eng.prevVol["SBER"] = 1.7
	eng.prevRvol["SBER"] = 2.5
	eng.prevDrop["SBER"] = -1.2
	eng.prevTrendOK["SBER"] = true
	eng.prevHTFOK["SBER"] = true
	eng.prevHTFDown["SBER"] = false
	eng.mu.Unlock()
	eng.applyFill("SBER", true, 10, 100, 1, "сигнал покупки", "", nil, time.Now(), false)

	// К моменту закрытия рынок изменился — но в сделке должны остаться входные признаки.
	eng.mu.Lock()
	eng.prevRegime["SBER"] = "боковик"
	eng.prevInd["SBER"] = fillVec(-0.3)
	eng.prevVol["SBER"] = 0.9
	eng.prevRvol["SBER"] = 0.4
	eng.prevDrop["SBER"] = -9.9
	eng.prevTrendOK["SBER"] = false
	eng.prevHTFOK["SBER"] = false
	eng.prevHTFDown["SBER"] = true
	eng.mu.Unlock()
	eng.applyFill("SBER", false, 10, 110, 1, "тейк-профит", "", nil, time.Now(), false)

	all, err := sts.All()
	if err != nil {
		t.Fatalf("sts.All: %v", err)
	}
	if len(all) != 1 {
		t.Fatalf("ожидали 1 сделку, got %d", len(all))
	}
	tr := all[0]
	if len(tr.Ind) != 14 || tr.Ind[0] != 0.62 || tr.Ind[7] != 0.62 {
		t.Fatalf("в сделке должен быть входной вектор из 14 индикаторов = 0.62, got %v", tr.Ind)
	}
	if tr.Score != 0.62 || tr.Vol != 1.7 || tr.Regime != "тренд" {
		t.Fatalf("в сделке должны быть индикаторы ВХОДА (score=0.62, vol=1.7, regime=тренд), got %+v", tr)
	}
	// Фильтры входа фиксируются при открытии, а не на момент закрытия.
	if tr.EntryRvol != 2.5 || tr.EntryDrop != -1.2 || !tr.EntryTrendOK || !tr.EntryHTFOK || tr.EntryHTFDown {
		t.Fatalf("в сделке должны быть фильтры ВХОДА (rvol=2.5, drop=-1.2, trendOK, htfOK, !htfDown), got %+v", tr)
	}
}

// fillVec возвращает вектор из 14 индикаторов со значением v.

// TestClosedTradeIncludesAllCommissions проверяет, что при записи закрытой сделки
// учитываются комиссии и входа, и выхода. Раньше модель видела завышенный P/L,
// потому что списывалась только комиссия закрывающего филла.
func TestClosedTradeIncludesAllCommissions(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	sts, err := trades.NewStore(dir)
	if err != nil {
		t.Fatalf("trades.NewStore: %v", err)
	}
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.SetTrades(sts)
	eng.applyFill("SBER", true, 10, 100, 1, "вход", "", nil, time.Now(), false)
	eng.applyFill("SBER", false, 10, 110, 1, "выход", "", nil, time.Now(), false)

	all, err := sts.All()
	if err != nil {
		t.Fatalf("sts.All: %v", err)
	}
	if len(all) != 1 {
		t.Fatalf("ожидали одну сделку, got %d", len(all))
	}
	if got := all[0].PnL; got != 98 {
		t.Fatalf("чистый P/L = %.2f, ожидали 98 (гросс 100 − комиссии 2)", got)
	}
	if got := all[0].PnLPct; math.Abs(got-9.8) > 1e-9 {
		t.Fatalf("чистая доходность = %.4f%%, ожидали 9.8%%", got)
	}
	if all[0].Commission != 2 {
		t.Fatalf("комиссия сделки = %.2f, ожидали 2", all[0].Commission)
	}
}

// TestClosedShortPnLPctUsesMargin проверяет, что при плече доходность шорта
// считается на маржу: PnLPct — это результат на капитал, а не на номинал.
func TestClosedShortPnLPctUsesMargin(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	sts, err := trades.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	eng := NewEngine(EngineConfig{Leverage: 2}, &fakeBroker{}, broker.NewJournal(""),
		nil, execution.CostModel{}, false)
	eng.SetTrades(sts)
	eng.applyFill("SBER", false, 10, 100, 0, "шорт", "", nil, time.Now(), false)
	eng.applyFill("SBER", true, 10, 90, 0, "покрытие", "", nil, time.Now(), false)
	all, err := sts.All()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 || !all[0].IsShort {
		t.Fatalf("ожидали одну короткую сделку, got %+v", all)
	}
	if math.Abs(all[0].PnLPct-20) > 1e-9 {
		t.Fatalf("PnLPct = %.2f%%, ожидали 20%% (P/L 100 на маржу 500)", all[0].PnLPct)
	}
}

// TestShortReversalResetsEntryStop проверяет, что после покрытия шорта с излишком
// старая стоп-дистанция шорта не используется для новой длинной позиции.
func TestShortReversalResetsEntryStop(t *testing.T) {
	eng := NewEngine(EngineConfig{Leverage: 2}, &fakeBroker{}, broker.NewJournal(""),
		nil, execution.CostModel{}, false)
	eng.entryStops["SBER"] = 0.10
	eng.applyFill("SBER", false, 5, 100, 0, "шорт", "", nil, time.Now(), false)
	eng.applyFill("SBER", true, 7, 90, 0, "разворот", "", nil, time.Now(), false)
	if eng.ledger["SBER"].qty != 2 {
		t.Fatalf("после разворота ожидали лонг 2 шт, got %+v", eng.ledger["SBER"])
	}
	if v, ok := eng.entryStops["SBER"]; ok {
		t.Fatalf("старая entryStops шорта не должна остаться, got %.2f", v)
	}
	if _, ok := eng.shortStops["SBER"]; ok {
		t.Fatal("старый стоп шорта не должен остаться")
	}
}

// TestReconcileCreatesMissingLongPosition проверяет, что существующая брокерская
// позиция без леджера не превращает выход в открытие шорта.
func TestReconcileCreatesMissingLongPosition(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	sts, err := trades.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.SetTrades(sts)
	eng.reconcile([]broker.Position{{Ticker: "SBER", Qty: 10, AvgPrice: 100}})
	eng.applyFill("SBER", false, 10, 110, 0, "выход", "", nil, time.Now(), false)
	all, err := sts.All()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 || all[0].IsShort || all[0].EntryPrice != 100 {
		t.Fatalf("ожидали выход из лонга, got %+v", all)
	}
}

// TestReconcileAdoptedPositionBackfillsEntryData проверяет, что позиция, принятая от
// брокера через reconcile (без фиксации признаков входа), при закрытии ВСЁ РАВНО даёт
// сделку с полным набором данных (regime/score/vol/ind и фильтров), а не схлопывает
// JSON в минимальный формат: нейросеть и UI всегда получают полную карточку признаков.
func TestReconcileAdoptedPositionBackfillsEntryData(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	sts, err := trades.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.SetTrades(sts)

	// Состояние последнего цикла по тикеру — источник до-заполнения признаков входа.
	eng.prevInd["SBER"] = []float64{0.1, -0.2, 0.3, 0.4, -0.5, 0.6, 0.7, 0.8, 0.9, 1.0, -1.0, 0.11, 0.22, 0.33}
	eng.prevStrats["SBER"] = []float64{0.5, -0.5, 0.5, 0.5, -0.5, 0.5, 0.5, 0.5, -0.5, 0.5, 0.5}
	eng.prevStrat["SBER"] = "отскок-уровень"
	eng.prevVol["SBER"] = 1.7
	eng.prevRegime["SBER"] = "волатильность"
	eng.prevRvol["SBER"] = 1.4
	eng.prevDrop["SBER"] = -0.3
	eng.prevTrendOK["SBER"] = true
	eng.prevHTFOK["SBER"] = true

	// Позиция принята от брокера: признаков входа у неё НЕТ (setEntry не вызывался).
	eng.reconcile([]broker.Position{{Ticker: "SBER", Qty: 10, AvgPrice: 100}})
	if len(eng.ledger["SBER"].entryInd) != 0 {
		t.Fatal("ожидали, что принятая позиция не имеет признаков входа")
	}

	// Закрываем и проверяем, что запись сделки получила ПОЛНЫЙ набор данных.
	eng.applyFill("SBER", false, 10, 110, 0, "выход", "", nil, time.Now(), false)
	all, err := sts.All()
	if err != nil || len(all) != 1 {
		t.Fatalf("ожидали одну закрытую сделку, got %v (%v)", all, err)
	}
	tr := all[0]
	if len(tr.Ind) != len(eng.prevInd["SBER"]) || len(tr.EntryStrats) != len(eng.prevStrats["SBER"]) {
		t.Fatalf("признаки входа не до-заполнены: Ind=%v Strats=%v", tr.Ind, tr.EntryStrats)
	}
	if tr.Regime != "волатильность" || tr.Vol != 1.7 || tr.Score == 0 {
		t.Fatalf("контекстные поля не до-заполнены: %+v", tr)
	}
	if !tr.EntryTrendOK || !tr.EntryHTFOK || tr.EntryRvol != 1.4 || tr.EntryDrop != -0.3 {
		t.Fatalf("показатели-фильтры не до-заполнены: %+v", tr)
	}
}

// TestReconcileRecoversEntryTimeFromJournal проверяет, что принятая от брокера позиция
// (entryTime пуст) восстанавливает реальное время входа из журнала покупок (lastTrade)
// за тот же день. Регрессия на инцидент 29.09: после рестарта reconcile оставлял entryTime
// пустым, и ВСЕ закрытые сделки получали фиктивное «открытие 10:00» (makeClosedTrade),
// хотя реальные входы шли ~11:30 и 16:20.
func TestReconcileRecoversEntryTimeFromJournal(t *testing.T) {
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)

	// Позиция открыта процессом сегодня в 11:22 и зафиксирована в журнале покупок.
	now := time.Now()
	entry := time.Date(now.Year(), now.Month(), now.Day(), 11, 22, 0, 0, time.Local)
	eng.mu.Lock()
	eng.lastTrade["SBER"] = entry
	eng.mu.Unlock()

	// Брокер сообщает ту же открытую лонг-позицию, но в леджере её нет — принята через
	// reconcile. entryTime у неё пуст → должен восстановиться из lastTrade (тот же день).
	eng.reconcile([]broker.Position{{Ticker: "SBER", Qty: 10, AvgPrice: 100}})
	eng.mu.Lock()
	got := eng.ledger["SBER"].entryTime
	eng.mu.Unlock()
	if !got.Equal(entry) {
		t.Fatalf("ожидали восстановленное время входа %v, got %v", entry, got)
	}

	// Позиция, открытая В ПРОШЛЫЙ день (лонг через ночь): lastTrade вчерашней давности
	// сам по себе время входа не подставляет. Но если в ЖУРНАЛЕ есть исполненная
	// покупка (реальный филл) — время входа восстанавливается из него (см. ниже).
	eng2 := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng2.mu.Lock()
	eng2.lastTrade["GAZP"] = time.Date(2026, 9, 28, 15, 0, 0, 0, time.Local)
	eng2.mu.Unlock()
	eng2.reconcile([]broker.Position{{Ticker: "GAZP", Qty: 5, AvgPrice: 200}})
	eng2.mu.Lock()
	got2 := eng2.ledger["GAZP"].entryTime
	eng2.mu.Unlock()
	if !got2.IsZero() {
		t.Fatalf("lastTrade прошлых дней без журнала не должен фабриковать время входа, got %v", got2)
	}

	// Уже установленное временем движение не перезаписывается (позиция открыта движком).
	eng3 := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng3.mu.Lock()
	eng3.ledger["LKOH"] = &ledgerPos{qty: 3, opened: 3, avg: 100, entryTime: time.Date(2026, 9, 29, 9, 5, 0, 0, time.Local)}
	eng3.lastTrade["LKOH"] = time.Date(2026, 9, 29, 11, 0, 0, 0, time.Local)
	eng3.mu.Unlock()
	eng3.reconcile([]broker.Position{{Ticker: "LKOH", Qty: 3, AvgPrice: 100}})
	eng3.mu.Lock()
	got3 := eng3.ledger["LKOH"].entryTime
	eng3.mu.Unlock()
	if got3.Hour() != 9 || got3.Minute() != 5 {
		t.Fatalf("существующее время входа не должно перезаписываться, got %v", got3)
	}
}

// TestProtectSellDoesNotOpenShortOnClosedPosition проверяет, что висящая защитная
// (или выходная) продажа, исполнившаяся уже после закрытия позиции, НЕ разворачивает
// в шорт: случайный шорт открывает только явный вход с Short. Регрессия на NMTP-шорт
// 19:11 (старая защита сработала по закрытому лонгу и открыла шорт 2400).
func TestProtectSellDoesNotOpenShortOnClosedPosition(t *testing.T) {
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	// Лонг открыт и полностью закрыт.
	eng.applyFill("SBER", true, 10, 100, 0, "вход", "", nil, time.Now(), false)
	eng.applyFill("SBER", false, 10, 110, 0, "выход", "", nil, time.Now(), false)
	if lp := eng.ledger["SBER"]; lp != nil && lp.qty != 0 {
		t.Fatalf("после закрытия позиция должна быть нулевой, got qty=%d", lp.qty)
	}
	// Висящая защитная продажа исполнилась по уже закрытой позиции (noShortOpen=true).
	eng.applyFill("SBER", false, 10, 115, 0, "защитный тейк-профит +1.5%", "", nil, time.Now(), true)
	if lp := eng.ledger["SBER"]; lp != nil && lp.qty < 0 {
		t.Fatalf("защитная продажа без позиции не должна открывать шорт, got qty=%d", lp.qty)
	}
}

// TestReconcileSanitizesImpossibleCommission проверяет, что reconcile сбрасывает
// «комиссию», заметно превышающую номинал позиции (артефакт повторно применённых филлов
// висящей защиты — как шорты NMTP/AFLT с commission 19 644 и 11 747 ₽). Иначе такая
// битая комиссия искажала бы P/L и самообучение модели.
func TestReconcileSanitizesImpossibleCommission(t *testing.T) {
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	// Номинал позиции 2400×6.825 ≈ 16 380 ₽; «комиссия» 19 644 ₽ — это ~120% (невозможно).
	eng.ledger["SBER"] = &ledgerPos{qty: -2400, opened: 2400, avg: 6.825, entryTime: time.Now(), commission: 19644.6}
	eng.reconcile([]broker.Position{{Ticker: "SBER", Qty: -2400, AvgPrice: 6.825}})
	if got := eng.ledger["SBER"].commission; got != 0 {
		t.Fatalf("нереальная комиссия должна быть сброшена, got %.2f", got)
	}
}

// TestExplicitShortEntryStillOpensShort проверяет, что ЯВНЫЙ вход в шорт (noShortOpen=false)
// по-прежнему открывает короткую позицию — защита от переворота не ломает обычные шорты.
func TestExplicitShortEntryStillOpensShort(t *testing.T) {
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.applyFill("SBER", false, 10, 100, 0, "шорт", "", nil, time.Now(), false)
	if lp := eng.ledger["SBER"]; lp == nil || lp.qty != -10 {
		t.Fatalf("явный шорт должен открыться, got %+v", lp)
	}
}

// TestReconcileUpdatesAvgAtSameQty проверяет, что средняя цена берется у брокера
// даже если количество не изменилось: иначе P/L выхода считался по устаревшей avg.
func TestReconcileUpdatesAvgAtSameQty(t *testing.T) {
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""),
		nil, execution.CostModel{}, false)
	eng.ledger["SBER"] = &ledgerPos{qty: 10, opened: 10, avg: 90, entryTime: time.Now()}
	eng.reconcile([]broker.Position{{Ticker: "SBER", Qty: 10, AvgPrice: 105}})
	if got := eng.ledger["SBER"].avg; got != 105 {
		t.Fatalf("avg после reconcile = %.2f, ожидали 105", got)
	}
}

// TestReconcileResetsLedgerOnReversal проверяет, что при смене знака позиции
// брокера старые P/L и комиссии не попадают в новую сторону сделки.
func TestReconcileResetsLedgerOnReversal(t *testing.T) {
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.ledger["SBER"] = &ledgerPos{qty: 10, opened: 10, avg: 100, realized: 120, commission: 3,
		entryTime: time.Now(), entryStrat: "старый"}
	eng.stops["SBER"] = 90
	eng.entryStops["SBER"] = 0.02

	eng.reconcile([]broker.Position{{Ticker: "SBER", Qty: -5, AvgPrice: 110}})
	lp := eng.ledger["SBER"]
	if lp == nil || lp.qty != -5 || lp.opened != 5 || lp.avg != 110 {
		t.Fatalf("позиция после разворота должна быть шортом 5 шт по 110, got %+v", lp)
	}
	if lp.realized != 0 || lp.commission != 0 || lp.entryStrat != "" {
		t.Fatalf("старая торговая метрика не сброшена: %+v", lp)
	}
	if _, ok := eng.stops["SBER"]; ok {
		t.Fatal("старый лонг-стоп должен быть удален после разворота")
	}
}

// TestClosedTradeScalesCommissionOnOversell проверяет, что при попытке продать
// больше, чем есть в леджере, комиссия относится только к фактическому объему.
func TestClosedTradeScalesCommissionOnOversell(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "trades")
	store, err := trades.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	cost := execution.CostModel{CommissionPct: 0.001}
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, cost, false)
	eng.SetTrades(store)

	now := time.Now()
	eng.applyFill("SBER", true, 10, 100, cost.Commission(100*10), "вход", "", nil, now, false)
	// Комиссию передают по исходной заявке 15 шт, но позиция позволяет продать 10.
	oversellCommission := cost.Commission(110 * 15)
	eng.applyFill("SBER", false, 15, 110, oversellCommission, "выход", "", nil, now, false)

	all, err := store.All()
	if err != nil || len(all) != 1 {
		t.Fatalf("ожидали одну закрытую сделку, got %v (%v)", all, err)
	}
	want := cost.Commission(100*10) + cost.Commission(110*10)
	if got := all[0].Commission; math.Abs(got-want) > 1e-9 {
		t.Fatalf("комиссия сделки = %.6f, ожидали %.6f", got, want)
	}
}

// TestLedgerSellLongIntoShortOpensShort проверяет обработку одного филла,
// закрывающего лонг и открывающего шорт: излишек не теряется, комиссии делятся.
func TestLedgerSellLongIntoShortOpensShort(t *testing.T) {
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil,
		execution.CostModel{}, false)
	now := time.Now()
	eng.applyFill("SBER", true, 10, 100, 0, "вход", "", nil, now, false)
	eng.applyFill("SBER", false, 15, 110, 0.15, "разворот", "", nil, now, false)

	eng.mu.Lock()
	lp := eng.ledger["SBER"]
	qty, opened, avg, comm := 0, 0, 0.0, 0.0
	if lp != nil {
		qty, opened, avg, comm = lp.qty, lp.opened, lp.avg, lp.commission
	}
	eng.mu.Unlock()
	if qty != -5 || opened != 5 || avg != 110 {
		t.Fatalf("после разворота ожидали шорт 5 шт по 110, got qty=%d opened=%d avg=%.2f", qty, opened, avg)
	}
	if math.Abs(comm-0.05) > 1e-9 {
		t.Fatalf("комиссия новой шорт-части = %.6f, ожидали 0.050000", comm)
	}
}

// TestShortReversalToLongResetsWinnerControls проверяет, что при покрытии шорта
// с разворотом в лонг состояние каскадного тейка старого шорта не наследуется.
func TestShortReversalToLongResetsWinnerControls(t *testing.T) {
	eng := NewEngine(EngineConfig{TakeProfit: true, ScaleOut: true, ManageWinners: true},
		&fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.applyFill("SBER", false, 10, 110, 0, "шорт", "", nil, time.Now(), false)
	eng.scaled["SBER"] = true
	eng.winPeak["SBER"] = 90

	eng.applyFill("SBER", true, 15, 100, 0, "разворот", "", nil, time.Now(), false)
	if got := eng.ledger["SBER"].qty; got != 5 {
		t.Fatalf("после разворота ожидали лонг 5 шт, got %d", got)
	}
	if eng.scaled["SBER"] {
		t.Fatal("новый лонг не должен наследовать scaled=true от закрытого шорта")
	}
	if eng.winPeak["SBER"] != 0 {
		t.Fatalf("новый лонг не должен наследовать winPeak шорта, got %.2f", eng.winPeak["SBER"])
	}
}

// TestReconcilePreservesAvgWhenBrokerOmitsIt защищает P/L от обнуления, если
// брокер вернул количество, но не среднюю цену позиции.
func TestReconcilePreservesAvgWhenBrokerOmitsIt(t *testing.T) {
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.ledger["SBER"] = &ledgerPos{qty: 5, opened: 5, avg: 100, entryTime: time.Now()}
	eng.reconcile([]broker.Position{{Ticker: "SBER", Qty: 10, AvgPrice: 0}})
	lp := eng.ledger["SBER"]
	if lp == nil || lp.qty != 10 || lp.avg != 100 {
		t.Fatalf("avg должна сохраняться при нулевой брокерской цене: %+v", lp)
	}
}

// TestFillPriceSanity — защита от битой цены исполнения (инцидент 15.09: брокер/
// конвертация вернула fill ≈ 0.01 при рыночной цене 10–1716). Если цена исполнения
// аномально далека от последней известной котировки тикера (prevPrice), используем
// котировку вместо случайного fill — чтобы не испортить среднюю входа и P/L сделки.
func TestFillPriceSanity(t *testing.T) {
	storeDir := filepath.Join(t.TempDir(), "data")
	st, err := trades.NewStore(storeDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.SetTrades(st)
	eng.prevPrice = map[string]float64{"SBER": 100}

	// Битый fill покупки: fill 0.01 при котировке 100 → берём котировку (100).
	eng.applyFill("SBER", true, 10, 0.01, 0, "вход", "", nil, time.Now(), false)
	// Корректный выход по 110.
	eng.applyFill("SBER", false, 10, 110, 0, "выход", "", nil, time.Now(), false)

	ti, err := st.All()
	if err != nil {
		t.Fatalf("All: %v", err)
	}
	if len(ti) != 1 {
		t.Fatalf("ожидали 1 закрытую сделку, got %d: %+v", len(ti), ti)
	}
	tr := ti[0]
	if math.Abs(tr.EntryPrice-100) > 0.01 {
		t.Fatalf("EntryPrice = %.2f, ожидали 100 (средняя из санитизированного fill)", tr.EntryPrice)
	}
	if math.Abs(tr.ExitPrice-110) > 0.01 {
		t.Fatalf("ExitPrice = %.2f, ожидали 110", tr.ExitPrice)
	}
	if tr.PnL < 99.9 || tr.PnL > 100.1 {
		t.Fatalf("P/L = %.2f, ожидали 100", tr.PnL)
	}
}

// TestReconcileRecoversEntryTimeFromJournalFills — время входа позиции, открытой в
// ПРОШЛЫЙ день и принятой через reconcile после рестарта, восстанавливается из журнала
// автоторговли (реальный момент филла), а не из фиктивного «10:00» фолбэка. Аналитика
// показывает фактические даты/время покупки (AKRN 30.09: вход 11:14, после рестарта
// 01.10 в отчёте был «вход 10:00» дня закрытия).
func TestReconcileRecoversEntryTimeFromJournalFills(t *testing.T) {
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)

	yesterday := time.Now().AddDate(0, 0, -1)
	// Исполненная покупка AKRN вчера в 11:14 (реальный филл из журнала)…
	eng.jn.Add(broker.Entry{Time: yesterday, Ticker: "AKRN", IsBuy: true, Shares: 4,
		Price: 17420, Status: statusFilled})
	// …и чужие записи: покупка другого тикера и продажа — не должны мешать.
	eng.jn.Add(broker.Entry{Time: yesterday.Add(time.Minute), Ticker: "GAZP", IsBuy: true,
		Shares: 10, Price: 200, Status: statusFilled})
	eng.jn.Add(broker.Entry{Time: yesterday.Add(2 * time.Minute), Ticker: "SBER", IsBuy: false,
		Shares: 10, Price: 274, Status: statusFilled})

	// Позиция AKRN принята от брокера (entryTime пуст) → восстанавливается из журнала.
	eng.reconcile([]broker.Position{{Ticker: "AKRN", Qty: 4, AvgPrice: 17420}})
	eng.mu.Lock()
	got := eng.ledger["AKRN"].entryTime
	eng.mu.Unlock()
	if !got.Equal(yesterday) {
		t.Fatalf("ожидали реальное время филла из журнала %v, got %v", yesterday, got)
	}

	// Покупка с ценой, не согласной со средней позиции (другая нога/усреднение за
	// пределами допуска), временем входа не считается — остаётся честный фолбэк.
	eng2 := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng2.jn.Add(broker.Entry{Time: yesterday, Ticker: "SBER", IsBuy: true, Shares: 10,
		Price: 250, Status: statusFilled})
	eng2.reconcile([]broker.Position{{Ticker: "SBER", Qty: 10, AvgPrice: 274}})
	eng2.mu.Lock()
	got2 := eng2.ledger["SBER"].entryTime
	eng2.mu.Unlock()
	if !got2.IsZero() {
		t.Fatalf("покупка с чужой ценой не должна подставлять время входа, got %v", got2)
	}

	// Незаполненная заявка («в работе») временем входа не считается.
	eng3 := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng3.jn.Add(broker.Entry{Time: yesterday, Ticker: "MOEX", IsBuy: true, Shares: 100,
		Price: 210, Status: statusWorking})
	eng3.reconcile([]broker.Position{{Ticker: "MOEX", Qty: 100, AvgPrice: 210}})
	eng3.mu.Lock()
	got3 := eng3.ledger["MOEX"].entryTime
	eng3.mu.Unlock()
	if !got3.IsZero() {
		t.Fatalf("незаполненная покупка не должна подставлять время входа, got %v", got3)
	}
}

// TestReconcileDoesNotFabricateEntryTime проверяет, что позиция, принятая от брокера
// через reconcile (реальное время входа неизвестно), НЕ получает фиктивное «время
// открытия» равное моменту reconcile (регрессия на одинаковых датах открытия сделок
// после рестарта). При закрытии сделка получает валидную дату входа-фолбэка (не 0001).
func TestReconcileDoesNotFabricateEntryTime(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	sts, err := trades.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.SetTrades(sts)

	// Позиция принята от брокера: признаков/времени входа у неё нет.
	eng.reconcile([]broker.Position{{Ticker: "SBER", Qty: 10, AvgPrice: 100}})
	if !eng.ledger["SBER"].entryTime.IsZero() {
		t.Fatalf("принятая через reconcile позиция не должна фабриковать время входа, got %v",
			eng.ledger["SBER"].entryTime)
	}

	// Закрываем до reconcile (время закрытия) — сделка обязана получить валидную дату входа.
	closeAt := time.Date(2026, 9, 22, 22, 26, 0, 0, time.UTC)
	eng.applyFill("SBER", false, 10, 110, 0, "выход", "", nil, closeAt, false)

	all, err := sts.All()
	if err != nil || len(all) != 1 {
		t.Fatalf("ожидали одну закрытую сделку, got %v (%v)", all, err)
	}
	entry, err := time.Parse(time.RFC3339, all[0].EntryTime)
	if err != nil {
		t.Fatalf("EntryTime %q не парсится: %v", all[0].EntryTime, err)
	}
	if entry.Year() < 2000 {
		t.Fatalf("EntryTime = %v — нулевой год (фолбэк времени входа не сработал)", entry)
	}
	// Принятая позиция не знает точного времени входа — ставим НАЧАЛО того же торгового
	// дня (10:00), а НЕ момент закрытия, чтобы в UI не читалось «открыл и сразу закрыл
	// в 22:XX» (инцидент SBER 24.09).
	want := time.Date(2026, 9, 22, 10, 0, 0, 0, time.UTC)
	if !entry.Equal(want) {
		t.Fatalf("EntryTime = %v, ожидали начало того же дня %v", entry, want)
	}
}

// TestPhantomPnlMagnitudeGuard — страховка (п.3): даже если битая цена филла
// (ровно ПОЛОВИНА лимита/котировки) проскользнула мимо коридорных sanity-проверок
// (корректный коридор [0.49×, 2.04×] такую цену пропускает), реализованный P/L
// −50% — физически невозможная за день величина для ликвидной бумаги. Финальный
// guard возвращает цену выхода к котировке и пересчитывает P/L к нулю, чтобы
// фантом не ушёл в историю сделок и не обучил модель.
func TestPhantomPnlMagnitudeGuard(t *testing.T) {
	storeDir := filepath.Join(t.TempDir(), "data")
	st, err := trades.NewStore(storeDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.SetTrades(st)
	eng.prevPrice = map[string]float64{"SBER": 100}

	// Вход по 100, выход по 50 — ровно в половину котировки. Коридорную sanity
	// (50 в [49, 204]) проходит, но magnitude |P/L|=-50% ловит финальная страховка.
	eng.applyFill("SBER", true, 10, 100, 0, "вход", "", nil, time.Now(), false)
	eng.applyFill("SBER", false, 10, 50, 0, "выход", "", nil, time.Now(), false)

	ti, err := st.All()
	if err != nil {
		t.Fatalf("All: %v", err)
	}
	if len(ti) != 1 {
		t.Fatalf("ожидали 1 закрытую сделку, got %d: %+v", len(ti), ti)
	}
	tr := ti[0]
	if math.Abs(tr.ExitPrice-100) > 0.01 {
		t.Fatalf("ExitPrice = %.2f, ожидали 100 (цена возвращена к котировке)", tr.ExitPrice)
	}
	if math.Abs(tr.PnL) > 0.01 {
		t.Fatalf("P/L = %.2f, ожидали ≈0 после коррекции фантомного −50%%", tr.PnL)
	}
	if math.Abs(tr.PnLPct) > 0.01 {
		t.Fatalf("P/L%% = %.2f, ожидали ≈0 после коррекции", tr.PnLPct)
	}
}

func TestOpenPositions(t *testing.T) {
	st, err := trades.NewStore(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.SetTrades(st)

	now := time.Now()

	// Пусто — открытых позиций нет.
	if got := eng.OpenPositions(); len(got) != 0 {
		t.Fatalf("в начале открытых позиций быть не должно, got %d", len(got))
	}

	// Лонг SBER 10 @100 с известным временем входа.
	eng.applyFill("SBER", true, 10, 100, 0, "вход", "", nil, now, false)
	// Шорт GAZP −5 @200.
	eng.applyFill("GAZP", false, 5, 200, 0, "вход", "", nil, now, false)

	ops := eng.OpenPositions()
	if len(ops) != 2 {
		t.Fatalf("ожидали 2 открытые позиции, got %d: %+v", len(ops), ops)
	}
	byT := map[string]OpenPosition{}
	for _, op := range ops {
		byT[op.Ticker] = op
	}
	if s, ok := byT["SBER"]; !ok || s.Qty != 10 || s.AvgPrice != 100 || !s.EntryTime.Equal(now) {
		t.Fatalf("позиция SBER неверна: %+v", byT["SBER"])
	}
	if g, ok := byT["GAZP"]; !ok || g.Qty != -5 || g.AvgPrice != 200 {
		t.Fatalf("позиция GAZP (шорт) неверна: %+v", byT["GAZP"])
	}

	// Закрыли лонг полностью — из открытых он исчезает.
	eng.applyFill("SBER", false, 10, 110, 0, "выход", "", nil, now, false)
	ops = eng.OpenPositions()
	if len(ops) != 1 || ops[0].Ticker != "GAZP" {
		t.Fatalf("после закрытия SBER остался только GAZP, got %+v", ops)
	}
}

// makeClosedTrade для позиции, принятой от брокера (entryTime пуст), ставит время входа
// на НАЧАЛО того же торгового дня (10:00 МСК), а не на момент закрытия. Раньше фолбэк
// делал «вход == выход» (напр. оба 22:42), что в UI выглядело как открытие позиции под
// самый жёсткий рез (инцидент SBER 24.09).
func TestClosedTradeUnknownEntryUsesDayStart(t *testing.T) {
	fb := &fakeBroker{}
	eng := NewEngine(EngineConfig{}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	msk := time.FixedZone("MSK", 3*3600)
	exitAt := time.Date(2026, 9, 24, 22, 42, 38, 0, msk)
	lp := &ledgerPos{qty: 69, opened: 69, avg: 280.2, realized: -56.55, commission: 9.6}

	tr := makeClosedTrade(eng, "SBER", lp, 279.61, true, "выход до закрытия дня (жёсткий рез, шорт)", exitAt, 5.0)
	et, err := time.Parse(time.RFC3339, tr.EntryTime)
	if err != nil {
		t.Fatalf("не удалось прочитать EntryTime %q: %v", tr.EntryTime, err)
	}
	want := time.Date(2026, 9, 24, 10, 0, 0, 0, msk)
	if !et.Equal(want) {
		t.Fatalf("EntryTime = %v, ожидали начало дня %v (а не момент закрытия)", et, want)
	}
	if tr.ExitTime != exitAt.Format(time.RFC3339) {
		t.Fatalf("ExitTime = %v, ожидали момент закрытия", tr.ExitTime)
	}
}

// TestRMultiple — результат в единицах начального риска R (Van Tharp). Сделка на
// стопе даёт R=+1 (убыток = начальному риску), победа в 3×R — R=+3, убыток в
// половину риска — R=+0.5. Без дистанции стопа/цены/объёма — R не определён (0).
func TestRMultiple(t *testing.T) {
	// Сработал ровно на стопе: убыток = начальному риску → исход −1R.
	// entryPct=0.02, цена 100, qty 10 → R = 0.02*100*10 = 20; pnl=-20 → −1.
	if got := rMultiple(-20, 0.02, 100, 10); got != -1 {
		t.Fatalf("rMultiple(стоп) = %.2f, ожидали -1", got)
	}
	// Победа в 3×R: pnl=+60 при том же риске 20 → R=+3.
	if got := rMultiple(60, 0.02, 100, 10); got != 3 {
		t.Fatalf("rMultiple(3R) = %.2f, ожидали 3", got)
	}
	// Убыток в половину R: pnl=-10 → R=−0.5.
	if got := rMultiple(-10, 0.02, 100, 10); got != -0.5 {
		t.Fatalf("rMultiple(0.5R) = %.2f, ожидали -0.5", got)
	}
	// Без дистанции стопа / цены / объёма — R не определён.
	if got := rMultiple(-20, 0, 100, 10); got != 0 {
		t.Fatalf("без стопа ожидали 0, получили %v", got)
	}
	if got := rMultiple(-20, 0.02, 0, 10); got != 0 {
		t.Fatalf("без цены ожидали 0, получили %v", got)
	}
	if got := rMultiple(-20, 0.02, 100, 0); got != 0 {
		t.Fatalf("без объёма ожидали 0, получили %v", got)
	}
}

// TestEntryGateContextCaptured — контекст защитных отклонений на входе фиксируется
// в позиции и уходит в сделку (признаки самообучаемой модели).
func TestEntryGateContextCaptured(t *testing.T) {
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	now := time.Now()
	eng.gateCtx["IRKT"] = &gateCounts{peak: 3, knife: 1, wall: 2, last: now}
	eng.applyFill("IRKT", true, 100, 20.0, 0, "вход", "", nil, now, true) // сам берёт e.mu
	eng.mu.Lock()
	lp := eng.ledger["IRKT"]
	tr := makeClosedTrade(eng, "IRKT", lp, 20.1, false, "тест", now.Add(time.Minute), 1)
	eng.mu.Unlock()
	if lp.entryGatePeak != 3 || lp.entryGateKnife != 1 || lp.entryGateWall != 2 {
		t.Fatalf("контекст должен фиксироваться на входе, получили peak=%d knife=%d wall=%d", lp.entryGatePeak, lp.entryGateKnife, lp.entryGateWall)
	}
	if tr.EntryGatePeak != 3 || tr.EntryGateKnife != 1 || tr.EntryGateWall != 2 {
		t.Fatalf("контекст должен уходить в сделку, получили peak=%d knife=%d wall=%d", tr.EntryGatePeak, tr.EntryGateKnife, tr.EntryGateWall)
	}
}

// TestEntryGateContextStaleZeroed — снимок контекста в сделку уважает окно
// (--ai-gate-veto-window): отклонения старше окна пишутся НУЛЯМИ, как их видит
// вето gateHot. Раньше setEntry снимал счётчики без проверки свежести, и сделка
// выглядела «горячей» задним числом (SIBN 02.10: entryGatePeak=3 при холодном
// контексте), а модель училась на ложном признаке.
func TestEntryGateContextStaleZeroed(t *testing.T) {
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	now := time.Now()
	// Контекст 12-минутной давности — за пределами дефолтного окна 10 минут.
	eng.gateCtx["SIBN"] = &gateCounts{peak: 3, knife: 1, wall: 2, last: now.Add(-12 * time.Minute)}

	eng.applyFill("SIBN", true, 100, 562.45, 0, "вход", "", nil, now, true)
	eng.mu.Lock()
	lp := eng.ledger["SIBN"]
	eng.mu.Unlock()
	if lp.entryGatePeak != 0 || lp.entryGateKnife != 0 || lp.entryGateWall != 0 {
		t.Fatalf("протухший контекст должен писаться нулями, получили peak=%d knife=%d wall=%d",
			lp.entryGatePeak, lp.entryGateKnife, lp.entryGateWall)
	}

	// Расширенное окно 15 минут — те же 12 минут уже свежие, счётчики фиксируются.
	eng2 := NewEngine(EngineConfig{GateVetoWindow: 15 * time.Minute}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng2.gateCtx["SIBN"] = &gateCounts{peak: 3, last: now.Add(-12 * time.Minute)}
	eng2.applyFill("SIBN", true, 100, 562.45, 0, "вход", "", nil, now, true)
	eng2.mu.Lock()
	lp2 := eng2.ledger["SIBN"]
	eng2.mu.Unlock()
	if lp2.entryGatePeak != 3 {
		t.Fatalf("при окне 15м контекст 12-минутной давности должен фиксироваться, получили peak=%d", lp2.entryGatePeak)
	}
}

// TestSeedAIEntryStop — с --ai-entry-stop собственный стоп ИИ-модуля становится
// первичным якорем трейлинга, если он не мельче min-stop-pct от входа (IRKT:
// ИИ-стоп −0.25% при минимуме 1% должен игнорироваться).
func TestSeedAIEntryStop(t *testing.T) {
	eng := NewEngine(EngineConfig{AIEntryStop: true, MinStopPct: 0.01}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)

	// Глубокий ИИ-стоп (−3% при минимуме 1%) — сеется как первичный якорь.
	eng.mu.Lock()
	eng.seedAIEntryStop(Action{Ticker: "SBER", IsBuy: true, AIDriven: true, Price: 100, AIStop: 97})
	eng.mu.Unlock()
	if v := eng.stops["SBER"]; v != 97 {
		t.Fatalf("глубокий ИИ-стоп должен сеяться, got %v", v)
	}

	// Мелкий ИИ-стоп (−0.25%) — мельче min-stop-pct, не сеется.
	eng.mu.Lock()
	eng.seedAIEntryStop(Action{Ticker: "GAZP", IsBuy: true, AIDriven: true, Price: 100, AIStop: 99.75})
	eng.mu.Unlock()
	if v := eng.stops["GAZP"]; v != 0 {
		t.Fatalf("ИИ-стоп мельче min-stop-pct не должен сеяться, got %v", v)
	}

	// Поверх живого стопа не пишем.
	eng.mu.Lock()
	eng.seedAIEntryStop(Action{Ticker: "SBER", IsBuy: true, AIDriven: true, Price: 100, AIStop: 98})
	eng.mu.Unlock()
	if v := eng.stops["SBER"]; v != 97 {
		t.Fatalf("существующий стоп не должен перезаписываться, got %v", v)
	}

	// Флаг выключен — ничего не сеем.
	eng2 := NewEngine(EngineConfig{AIEntryStop: false, MinStopPct: 0.01}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng2.mu.Lock()
	eng2.seedAIEntryStop(Action{Ticker: "LKOH", IsBuy: true, AIDriven: true, Price: 100, AIStop: 97})
	eng2.mu.Unlock()
	if v := eng2.stops["LKOH"]; v != 0 {
		t.Fatalf("без --ai-entry-stop стоп ИИ не сеется, got %v", v)
	}
}

// TestReconcileEntryTimeTakesFirstJournalBuy — время входа принятой после рестарта
// позиции восстанавливается по ПЕРВОЙ исполненной покупке (открытие), а не по
// последней (докупке): VSEH 01.10 — вход 14:19 записывался как 14:29.
func TestReconcileEntryTimeTakesFirstJournalBuy(t *testing.T) {
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)

	base := time.Now().Truncate(time.Minute)
	open := base.Add(-time.Hour)         // 14:19 — открытие
	addOn := base.Add(-50 * time.Minute) // 14:29 — докупка
	eng.jn.Add(broker.Entry{Time: open, Ticker: "VSEH", IsBuy: true, Shares: 978, Price: 71.50, Status: statusFilled})
	eng.jn.Add(broker.Entry{Time: addOn, Ticker: "VSEH", IsBuy: true, Shares: 1043, Price: 71.16, Status: statusFilled})

	// Позиция принята от брокера после рестарта: средняя усредняет обе покупки.
	eng.reconcile([]broker.Position{{Ticker: "VSEH", Qty: 2021, AvgPrice: 71.325}})
	eng.mu.Lock()
	got := eng.ledger["VSEH"].entryTime
	eng.mu.Unlock()
	if !got.Equal(open) {
		t.Fatalf("время входа должно браться по ПЕРВОЙ покупке (%v), got %v", open, got)
	}
}

// TestEntryMarketContextSnapshot — снимок контекста рынка на входе (атрибуция,
// этап самонастройки): оборот ленты и широта рынка фиксируются в сделке из
// состояния цикла НА МОМЕНТ ОТКРЫТИЯ, а не закрытия; источник снимка — "snapshot".

func TestEntryMarketContextSnapshot(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	sts, err := trades.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.SetTrades(sts)

	// Цикл покупки: широта 62% (посчитана), оборот SBER 350k ₽/мин.
	eng.mu.Lock()
	eng.prevBreadth, eng.prevBreadthOK = 0.62, true
	eng.prevTurnover["SBER"] = 350000
	eng.mu.Unlock()
	eng.applyFill("SBER", true, 10, 100, 1, "сигнал покупки", "", nil, time.Now(), false)

	// К закрытию рынок изменился — в сделке должен остаться входной контекст.
	eng.mu.Lock()
	eng.prevBreadth, eng.prevBreadthOK = 0.1, true
	eng.prevTurnover["SBER"] = 1000
	eng.mu.Unlock()
	eng.applyFill("SBER", false, 10, 110, 1, "тейк-профит", "", nil, time.Now(), false)

	all, err := sts.All()
	if err != nil || len(all) != 1 {
		t.Fatalf("ожидали одну сделку, got %v (%v)", all, err)
	}
	tr := all[0]
	if tr.EntryTurnover != 350000 {
		t.Fatalf("EntryTurnover = %v, ожидали 350000 (снимок ВХОДА)", tr.EntryTurnover)
	}
	if tr.EntryBreadth != 0.62 {
		t.Fatalf("EntryBreadth = %v, ожидали 0.62 (снимок ВХОДА)", tr.EntryBreadth)
	}
	if tr.ContextSource != "snapshot" {
		t.Fatalf("ContextSource = %q, ожидали \"snapshot\"", tr.ContextSource)
	}
}

// TestReconcileTradeHasNoContext — позиция, принятая от брокера (setEntry не
// вызывался), НЕ получает оборот/широту последнего цикла: это состояние
// ЗАКРЫТИЯ, а не входа — такие сделки честно остаются без контекста
// (ContextSource "") и в обучение самонастройки не идут.

func TestReconcileTradeHasNoContext(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	sts, err := trades.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.SetTrades(sts)
	eng.mu.Lock()
	eng.prevBreadth, eng.prevBreadthOK = 0.9, true
	eng.prevTurnover["SBER"] = 500000
	eng.mu.Unlock()

	eng.reconcile([]broker.Position{{Ticker: "SBER", Qty: 10, AvgPrice: 100}})
	eng.applyFill("SBER", false, 10, 110, 0, "выход", "", nil, time.Now(), false)
	all, err := sts.All()
	if err != nil || len(all) != 1 {
		t.Fatalf("ожидали одну сделку, got %v (%v)", all, err)
	}
	tr := all[0]
	if tr.ContextSource != "" || tr.EntryTurnover != 0 || tr.EntryBreadth != 0 {
		t.Fatalf("принятая позиция не должна иметь контекста входа: source=%q turn=%v br=%v",
			tr.ContextSource, tr.EntryTurnover, tr.EntryBreadth)
	}
}

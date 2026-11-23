package main

import (
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"tradertip/internal/risk"
	"tradertip/internal/trades"
)

func TestAdaptiveScaleSeries(t *testing.T) {
	a := NewAdaptive(adaptiveConfig{Streak: 3, Scale: 0.5, BlockWR: 0.35, MinTrades: 3})
	if !a.Enabled() {
		t.Fatal("контур должен быть включён при Streak>0")
	}
	if got := a.scale(); got != 1 {
		t.Fatalf("до убытков масштаб = %v, ждали 1", got)
	}
	// Две убыточные подряд — ещё не порог.
	a.account(trustedAdaptiveFixture(trades.Trade{Ticker: "SBER", PnL: -10}))
	a.account(trustedAdaptiveFixture(trades.Trade{Ticker: "GAZP", PnL: -20}))
	if got := a.scale(); got != 1 {
		t.Fatalf("после 2 убытков масштаб = %v, ждали 1 (порог 3)", got)
	}
	// Третья подряд — порог достигнут → входим мельче.
	a.account(trustedAdaptiveFixture(trades.Trade{Ticker: "NLMK", PnL: -5}))
	if got := a.scale(); got != 0.5 {
		t.Fatalf("после 3 убытков масштаб = %v, ждали 0.5", got)
	}
	// Прибыльная сделка сбрасывает серию.
	a.account(trustedAdaptiveFixture(trades.Trade{Ticker: "MTLR", PnL: 30}))
	if got := a.scale(); got != 1 {
		t.Fatalf("после прибыли масштаб = %v, ждали 1 (серия сброшена)", got)
	}
}

func TestAdaptiveScaleDisabled(t *testing.T) {
	// Без порога серии масштабирование не активно (только блокировка может быть).
	a := NewAdaptive(adaptiveConfig{Streak: 0, Scale: 0.3, BlockWR: 0.1, MinTrades: 2})
	a.account(trustedAdaptiveFixture(trades.Trade{Ticker: "SBER", PnL: -10}))
	a.account(trustedAdaptiveFixture(trades.Trade{Ticker: "GAZP", PnL: -20}))
	a.account(trustedAdaptiveFixture(trades.Trade{Ticker: "NLMK", PnL: -5}))
	if got := a.scale(); got != 1 {
		t.Fatalf("Streak=0 → масштаб всегда 1, получили %v", got)
	}
	if !a.Enabled() {
		t.Fatal("контур должен считаться включённым при BlockWR>0")
	}
}

func TestAdaptiveBlockedTicker(t *testing.T) {
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: 0.5, BlockWR: 0.35, MinTrades: 3})
	// Три убыточные сделки по GAZP → Win Rate 0, P/L<0, сделок >=3 → заблокирован.
	for i := 0; i < 3; i++ {
		a.account(trustedAdaptiveFixture(trades.Trade{Ticker: "GAZP", PnL: -10}))
	}
	if !a.blocked("GAZP") {
		t.Fatal("GAZP с 3 убытками и WinRate 0 должен быть заблокирован")
	}
	// Тикер без сделок — не блокируется.
	if a.blocked("SBER") {
		t.Fatal("тикер без накопленной статистики не должен блокироваться")
	}
	// Прибыльная бумага даже с малым числом сделок не блокируется.
	a.account(trustedAdaptiveFixture(trades.Trade{Ticker: "NLMK", PnL: 50}))
	if a.blocked("NLMK") {
		t.Fatal("прибыльный тикер не должен блокироваться")
	}
}

// Порог блокировки — по числу УБЫТОЧНЫХ сделок (MinTrades), а не по общему числу
// сделок. 2 слива + 1 прибыль (WinRate 0.33 < 0.35, P/L<0) — убытков ещё 2<3, поэтому
// НЕ блокируем; после третьего слива — блокируем.
func TestAdaptiveBlockedByLossCount(t *testing.T) {
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: 0.5, BlockWR: 0.35, MinTrades: 3})
	// 2 убыточные + 1 прибыльная: общ. сделок 3 >= 3 (по-старому заблокировали бы),
	// но убыточных 2 < 3 — блокировки не должно быть.
	a.account(trustedAdaptiveFixture(trades.Trade{Ticker: "GAZP", PnL: -10}))
	a.account(trustedAdaptiveFixture(trades.Trade{Ticker: "GAZP", PnL: -10}))
	a.account(trustedAdaptiveFixture(trades.Trade{Ticker: "GAZP", PnL: 12}))
	if a.blocked("GAZP") {
		t.Fatal("2 убыточные сделки при лимите 3 ещё не должны блокировать тикер")
	}
	// Третий слив — вот теперь лимит убыточных достигнут → блокируем.
	a.account(trustedAdaptiveFixture(trades.Trade{Ticker: "GAZP", PnL: -5}))
	if !a.blocked("GAZP") {
		t.Fatal("после 3 убыточных сделок тикер должен блокироваться")
	}
}

func TestAdaptiveBlockDisabled(t *testing.T) {
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: 0.5, BlockWR: 0, MinTrades: 3})
	for i := 0; i < 3; i++ {
		a.account(trustedAdaptiveFixture(trades.Trade{Ticker: "GAZP", PnL: -10}))
	}
	if a.blocked("GAZP") {
		t.Fatal("BlockWR=0 → блокировка должна быть выключена")
	}
}

func TestAdaptiveStatus(t *testing.T) {
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: 0.5, BlockWR: 0.35, MinTrades: 3})
	a.account(trustedAdaptiveFixture(trades.Trade{Ticker: "GAZP", PnL: -10}))
	a.account(trustedAdaptiveFixture(trades.Trade{Ticker: "GAZP", PnL: -10}))
	// Две убыточные — серия достигла порога 2.
	s := a.status()
	if s.LossStreak != 2 || s.Losses != 2 {
		t.Fatalf("неверный статус: streak=%d losses=%d", s.LossStreak, s.Losses)
	}
	if s.Scale != 0.5 {
		t.Fatalf("неверный Scale в статусе: %v", s.Scale)
	}
	if !s.Enabled {
		t.Fatal("статус должен отмечать контур как включённый")
	}
}

// TestAdaptiveTickerTable — детальная статистика по тикерам для блока
// «Адаптивная обратная связь»: заблокированные бумаги идут первыми, убыточные —
// перед прибыльными.
func TestAdaptiveTickerTable(t *testing.T) {
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: 0.5, BlockWR: 0.35, MinTrades: 3})
	a.account(trustedAdaptiveFixture(trades.Trade{Ticker: "ASTR", PnL: -10})) // 1/1 убыточная — не хватает MinTrades для блокировки
	a.account(trustedAdaptiveFixture(trades.Trade{Ticker: "ASTR", PnL: -10}))
	a.account(trustedAdaptiveFixture(trades.Trade{Ticker: "ASTR", PnL: -10})) // 3 сделки, P/L<0, WR=0 → заблокирована
	a.account(trustedAdaptiveFixture(trades.Trade{Ticker: "SBER", PnL: 5}))
	a.account(trustedAdaptiveFixture(trades.Trade{Ticker: "SBER", PnL: 5}))
	a.account(trustedAdaptiveFixture(trades.Trade{Ticker: "GAZP", PnL: -3}))
	a.account(trustedAdaptiveFixture(trades.Trade{Ticker: "GAZP", PnL: 2}))

	tt := a.tickerTable()
	if len(tt) != 3 {
		t.Fatalf("ожидали 3 тикера в таблице, получили %d", len(tt))
	}
	// Заблокированный тикер — первым в отсортированной таблице.
	if !tt[0].Blocked || tt[0].Ticker != "ASTR" {
		t.Fatalf("первым должен идти заблокированный ASTR: %+v", tt[0])
	}
	if tt[0].N != 3 || tt[0].Wins != 0 || tt[0].WinRate != 0 || tt[0].Pnl != -30 {
		t.Fatalf("неверная статистика ASTR: %+v", tt[0])
	}
	// Среди незаблокированных самая убыточная (GAZP) идёт перед прибыльной (SBER).
	if tt[1].Ticker != "GAZP" || tt[2].Ticker != "SBER" {
		t.Fatalf("порядок: ожидали GAZP затем SBER, получили %s, %s", tt[1].Ticker, tt[2].Ticker)
	}
}

// Серия убытков «висит» только в пределах торгового дня: в новый календарный день
// (МСК) анти-мартингейл сбрасывается — scale возвращается к 1, но статистика тикеров
// (блокировка устойчиво убыточных) сохраняется.
func TestAdaptiveResetsStreakOnDay(t *testing.T) {
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: 0.5, BlockWR: 0.35, MinTrades: 3})
	d1 := time.Date(2026, 9, 3, 12, 0, 0, 0, risk.MSK)
	// Фиксируем первый день (как Cycle в начале цикла), затем копим серию убытков.
	a.onDayStart(d1)
	for i := 0; i < 3; i++ {
		a.account(trustedAdaptiveFixture(trades.Trade{Ticker: "GAZP", PnL: -10, ExitTime: d1.Add(time.Duration(i) * time.Minute).Format(time.RFC3339Nano)}))
	}
	if got := a.scale(); got != 0.5 {
		t.Fatalf("в первый день после серии масштаб = %v, ждали 0.5", got)
	}
	// Новый календарный день (МСК) → серия обнулена, входим полным размером.
	d2 := time.Date(2026, 9, 4, 10, 0, 0, 0, risk.MSK)
	a.onDayStart(d2)
	if got := a.scale(); got != 1 {
		t.Fatalf("в новый день масштаб = %v, ждали 1 (серия сброшена)", got)
	}
	// Блокировка устойчиво убыточного тикера переживает смену дня.
	if !a.blocked("GAZP") {
		t.Fatal("GAZP с 3 убытками и WinRate 0 должен оставаться заблокированным и в новый день")
	}
	// Тот же день повторно не сбрасывает серию (no-op).
	a.account(trustedAdaptiveFixture(trades.Trade{Ticker: "NLMK", PnL: -5, ExitTime: d2.Add(-time.Minute).Format(time.RFC3339Nano)}))
	a.account(trustedAdaptiveFixture(trades.Trade{Ticker: "NLMK", PnL: -5, ExitTime: d2.Format(time.RFC3339Nano)}))
	a.onDayStart(d2)
	if got := a.scale(); got != 0.5 {
		t.Fatalf("в рамках того же дня серия не должна сбрасываться повторно, масштаб = %v (ждали 0.5)", got)
	}
}

// TestAdaptiveLoadRecentDeduplicatesByID проверяет, что повторные исторические
// записи не удваивают серию убытков и статистику тикера.
func TestAdaptiveLoadRecentDeduplicatesByID(t *testing.T) {
	dir := t.TempDir()
	store, err := trades.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 9, 12, 12, 0, 0, 0, risk.MSK)
	tr := trustedAdaptiveFixture(trades.Trade{ID: "same", Ticker: "GAZP", PnL: -10, ExitTime: now.Format(time.RFC3339)})
	for i := 0; i < 3; i++ {
		if err := store.Add(tr); err != nil {
			t.Fatal(err)
		}
	}
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: 0.5, BlockWR: 0.35, MinTrades: 3})
	a.loadRecent(store, now.Add(-time.Hour))
	st := a.status()
	if st.Losses != 1 || st.LossStreak != 1 {
		t.Fatalf("дубликаты не должны удваивать серию: %+v", st)
	}
	if got := a.tickers["GAZP"]; got == nil || got.n != 1 || got.pnl != -10 {
		t.Fatalf("статистика тикера должна учитывать сделку один раз: %+v", got)
	}
}

// TestAdaptiveStateKeepsDay проверяет, что серия убытков после рестарта не
// сбрасывается раньше времени: день состояния тоже должен восстанавливаться.
func TestAdaptiveStateKeepsDay(t *testing.T) {
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: 0.5, BlockWR: 0, MinTrades: 3})
	day := time.Date(2026, 9, 12, 0, 0, 0, 0, risk.MSK)
	a.onDayStart(day)
	a.account(trustedAdaptiveFixture(trades.Trade{Ticker: "GAZP", PnL: -10, ExitTime: day.Add(time.Hour).Format(time.RFC3339Nano)}))
	a.account(trustedAdaptiveFixture(trades.Trade{Ticker: "GAZP", PnL: -10, ExitTime: day.Add(2 * time.Hour).Format(time.RFC3339Nano)}))

	restored := NewAdaptive(adaptiveConfig{Streak: 2, Scale: 0.5, BlockWR: 0, MinTrades: 3})
	restored.restore(a.stateJSON())
	if restored.status().NeedsRebuild || !restored.day.Equal(day) {
		t.Fatal("valid source roundtrip must restore the actual day without quarantine", restored.status())
	}
	restored.onDayStart(day)
	if got := restored.scale(); got != 0.5 {
		t.Fatalf("серия в том же дне не должна сбрасываться, scale=%v", got)
	}
}

// TestAdaptiveLoadRecentKeepsSameDayStreak проверяет, что после восстановления
// статистики первый Cycle не сбрасывает серию убытков текущего дня.
func TestAdaptiveLoadRecentKeepsSameDayStreak(t *testing.T) {
	dir := t.TempDir()
	store, err := trades.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 9, 12, 12, 0, 0, 0, risk.MSK)
	for i, id := range []string{"loss-1", "loss-2"} {
		tr := trustedAdaptiveFixture(trades.Trade{ID: id, Ticker: "GAZP", PnL: -10,
			ExitTime: now.Add(time.Duration(i) * time.Minute).Format(time.RFC3339)})
		if err := store.Add(tr); err != nil {
			t.Fatal(err)
		}
	}
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: 0.5, BlockWR: 0, MinTrades: 3})
	a.loadRecent(store, now.Add(-time.Hour))
	a.onDayStart(now)
	if got := a.scale(); got != 0.5 {
		t.Fatalf("серия текущего дня не должна сбрасываться, scale=%v", got)
	}
}

var adaptiveFixtureID atomic.Int64

func trustedAdaptiveFixture(tr trades.Trade) trades.Trade {
	if tr.ID == "" {
		tr.ID = fmt.Sprintf("adaptive-fixture-%d", adaptiveFixtureID.Add(1))
	}
	if tr.ExitTime == "" {
		tr.ExitTime = time.Now().Add(-time.Second).Format(time.RFC3339Nano)
	}
	if tr.EntryTime == "" {
		at, _ := time.Parse(time.RFC3339Nano, tr.ExitTime)
		tr.EntryTime = at.Add(-time.Hour).Format(time.RFC3339Nano)
	}
	tr.Qty = 10
	tr.EntryPrice = 100
	tr.ExitPrice = 100 + tr.PnL/10
	tr.CommissionSource = "broker"
	tr.PnLPct = tr.PnL / 10
	tr.Win = tr.PnL > 0
	return syntheticOutcomeCash(tr)
}

package main

import (
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/intraday"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

func mq(ticker string, sig strategy.Signal, score float64) Quote {
	return Quote{Ticker: ticker, Name: ticker, Price: 100, Score: score, Signal: sig,
		Volatility: 2.5, Regime: "тренд", BuyBudget: 5000, Reason: "тест"}
}

func TestMarketSummaryBullish(t *testing.T) {
	quotes := []Quote{mq("SBER", strategy.Buy, 0.8), mq("GAZP", strategy.Buy, 0.6), mq("LKOH", strategy.Hold, 0.1)}
	m := marketSummary(quotes, 100_000, nil)
	if m.Mood != "бычий" {
		t.Fatalf("ожидали «бычий» рынок, got %q (score %.2f)", m.Mood, m.MoodScore)
	}
	if m.Breadth.Buy != 2 || m.Breadth.Hold != 1 || m.Breadth.Total != 3 {
		t.Fatalf("широта посчитана неверно: %+v", m.Breadth)
	}
	if m.TopBuy != "SBER" {
		t.Fatalf("лидер покупок должен быть SBER, got %q", m.TopBuy)
	}
	if m.Vol.Avg != 2.5 {
		t.Fatalf("средняя волатильность должна быть 2.5, got %.2f", m.Vol.Avg)
	}
	if m.Vol.MostVol != "SBER" {
		t.Fatalf("самая волатильная должна быть SBER, got %q", m.Vol.MostVol)
	}
}

func TestMarketSummaryBearish(t *testing.T) {
	quotes := []Quote{mq("SBER", strategy.Sell, -0.7), mq("GAZP", strategy.Sell, -0.5)}
	m := marketSummary(quotes, 100_000, nil)
	if m.Mood != "медвежий" {
		t.Fatalf("ожидали «медвежий» рынок, got %q (score %.2f)", m.Mood, m.MoodScore)
	}
	if m.TopSell != "SBER" {
		t.Fatalf("лидер продаж должен быть SBER, got %q", m.TopSell)
	}
}

func TestMarketSummaryNeutral(t *testing.T) {
	quotes := []Quote{mq("SBER", strategy.Buy, 0.1), mq("GAZP", strategy.Sell, -0.1)}
	m := marketSummary(quotes, 100_000, nil)
	if m.Mood != "нейтральный" {
		t.Fatalf("ожидали «нейтральный» рынок, got %q", m.Mood)
	}
}

func TestTradeStatus(t *testing.T) {
	// Без движка (нет --trade) — статус подсказывает про --trade.
	if s := tradeStatus(nil, true); !strings.Contains(s, "--trade") {
		t.Fatalf("без движка должен быть намёк на --trade, got %q", s)
	}
	// Ручной режим.
	man := NewEngine(EngineConfig{Manual: true}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	if s := tradeStatus(man, true); !strings.Contains(s, "вручную") {
		t.Fatalf("ручной режим должен сообщаться, got %q", s)
	}
	// Закрытый рынок — приоритетнее ручного режима.
	if s := tradeStatus(man, false); !strings.Contains(s, "рынок закрыт") {
		t.Fatalf("закрытый рынок должен сообщаться, got %q", s)
	}
	// Авто-режим готов.
	auto := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	if s := tradeStatus(auto, true); !strings.Contains(s, "готова") {
		t.Fatalf("авто-режим должен быть «готова», got %q", s)
	}
}

func TestMarketSummarySkipsErrors(t *testing.T) {
	good := mq("SBER", strategy.Buy, 0.9)
	bad := mq("GAZP", strategy.Sell, -0.9)
	bad.Error = "нет данных"
	m := marketSummary([]Quote{good, bad}, 100_000, nil)
	if m.Breadth.Total != 1 || m.TopBuy != "SBER" {
		t.Fatalf("котировка с ошибкой не должна учитываться: %+v", m.Breadth)
	}
}

func TestPrepListReadyBuy(t *testing.T) {
	q := mq("SBER", strategy.Buy, 0.8)
	prep := prepList([]Quote{q}, 100_000, nil)
	if len(prep) != 1 {
		t.Fatalf("ожидали одну строку подготовки, got %d", len(prep))
	}
	p := prep[0]
	if p.Action != "купить" || !p.Ready || p.Stage != "готова" {
		t.Fatalf("покупка с капиталом должна быть готова, got %+v", p)
	}
}

func TestPrepListBuyNoCapital(t *testing.T) {
	q := mq("SBER", strategy.Buy, 0.8)
	q.BuyBudget = 0
	p := prepList([]Quote{q}, 0, nil)[0]
	if p.Ready || p.Stage != "нет свободного капитала" {
		t.Fatalf("без капитала покупка не готова, got %+v", p)
	}
}

func TestPrepListBuyHeldAndSell(t *testing.T) {
	buy := mq("SBER", strategy.Buy, 0.8)
	buy.Held = 10 // уже есть в портфеле — повторно не покупаем
	sell := mq("GAZP", strategy.Sell, -0.6)
	sell.Held = 3
	prep := prepList([]Quote{buy, sell}, 100_000, nil)
	if prep[0].Stage != "уже в портфеле" {
		t.Fatalf("покупка уже-в-портфеле не готовится, got %+v", prep[0])
	}
	if prep[1].Action != "продать" || !prep[1].Ready || prep[1].Stage != "готова" {
		t.Fatalf("продажа по позиции должна быть готова, got %+v", prep[1])
	}
}

func TestPrepListSellNotHeld(t *testing.T) {
	q := mq("LKOH", strategy.Sell, -0.5) // позиции нет
	p := prepList([]Quote{q}, 100_000, nil)[0]
	if p.Ready || p.Stage != "не в портфеле" {
		t.Fatalf("продажа без позиции не готова, got %+v", p)
	}
}

func TestPrepListHoldObserves(t *testing.T) {
	q := mq("LKOH", strategy.Hold, 0.1)
	p := prepList([]Quote{q}, 100_000, nil)[0]
	if p.Action != "держать" || p.Stage != "наблюдение" {
		t.Fatalf("должно быть наблюдение, got %+v", p)
	}
}

// TestPrepListRiskHalt — рисковый стоп движка ставит все покупки «на паузу».
func TestPrepListRiskHalt(t *testing.T) {
	rk := risk.New(risk.Config{PerTradeRisk: 0.01, MaxPosShare: 0.2, UseVolStop: true,
		StopPct: 0.05, TakePct: 0.15, MaxDailyLoss: 0.03})
	// Утро — капитал в норме; днём — просадка 20% (> 3%) → робот остановлен.
	now := time.Date(2026, 9, 3, 10, 0, 0, 0, risk.MSK)
	rk.Update(100_000, now)
	rk.Update(80_000, now)
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), rk, execution.CostModel{}, false)

	q := mq("SBER", strategy.Buy, 0.8)
	p := prepList([]Quote{q}, 100_000, eng)[0]
	if p.Ready || !strings.HasPrefix(p.Stage, "пауза по риску") {
		t.Fatalf("при остановке по риску покупка на паузе, got %+v", p)
	}
}

// TestPrepListIntradayEntryBlocked — внутридневной режим закрывает входы в зоне
// перед закрытием → покупка не готова с причиной.
func TestPrepListIntradayEntryBlocked(t *testing.T) {
	iday := intraday.New(intraday.DefaultConfig()) // входы запрещены с 18:20
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.SetIntraday(iday)

	// 18:25 МСК в торговый день — вход уже в зоне запрета внутреннего режима.
	q := mq("SBER", strategy.Buy, 0.8)
	p := prepList([]Quote{q}, 100_000, eng)[0]
	if p.Ready || p.Stage == "" || p.Stage == "готова" {
		t.Fatalf("в зоне запрета внутридневного входа покупка не готова, got %+v", p)
	}
}

package risk

import (
	"math"
	"testing"
	"time"
)

func at(h, m int) time.Time { return time.Date(2026, 9, 3, h, m, 0, 0, MSK) } // четверг

func approx(a, b float64) bool { d := a - b; return d < 1e-6 && d > -1e-6 }

func TestStopsVol(t *testing.T) {
	cfg := DefaultConfig()
	cfg.UseVolStop = true
	stop, take := stops(cfg, 100, 0.02)
	if !approx(stop, 96) || !approx(take, 106) {
		t.Fatalf("стоп/тейк из волатильности неверны: stop=%.2f take=%.2f", stop, take)
	}
	// Фиксированные проценты.
	cfg.UseVolStop = false
	cfg.StopPct = 0.05
	cfg.TakePct = 0.10
	stop, take = stops(cfg, 200, 0.02)
	if !approx(stop, 190) || !approx(take, 220) {
		t.Fatalf("фиксированные стоп/тейк неверны: stop=%.2f take=%.2f", stop, take)
	}
}

func TestPositionSize(t *testing.T) {
	cfg := DefaultConfig()
	cfg.PerTradeRisk = 0.01
	cfg.MaxPosShare = 0.05
	free := 100_000.0
	deposit := 100_000.0
	price := 100.0
	stopDist := 0.05 // стоп 5%
	// Риск = 1000₽; 1000/(100*0.05)=200 шт. Лимит = 0.05*100000/100=50 → режем до 50.
	shares, _ := positionSize(cfg, price, stopDist, free, deposit)
	if shares != 50 {
		t.Fatalf("ожидали 50 шт (лимит 5%% депозита), получили %d", shares)
	}

	// Риск считаем от общего капитала: депозит 1м, риск 1% → 10_000₽,
	// 10_000/(100*0.05)=2000 шт. Поднимем лимит, чтобы он не связывал.
	cfg.MaxPosShare = 1
	deposit = 1_000_000.0
	shares, _ = positionSize(cfg, price, stopDist, free, deposit)
	if shares != 2000 {
		t.Fatalf("риск-ориентированный размер должен быть 2000 шт, получили %d", shares)
	}

	// Если риск дает больше лимита — режем до лимита 100% депозита.
	cfg.PerTradeRisk = 0.05 // риск 50_000 → 10_000 шт, лимит = 1e6/100 = 10_000
	shares, _ = positionSize(cfg, price, stopDist, free, deposit)
	if shares != 10_000 {
		t.Fatalf("лимит депозита не применён: %d", shares)
	}

	// Маленький депозит → ноль.
	if shares, _ := positionSize(cfg, price, stopDist, free, 0); shares != 0 {
		t.Fatalf("при deposit=0 должны быть 0 шт, получили %d", shares)
	}
}

func TestMarketOpen(t *testing.T) {
	if !MarketOpen(at(11, 0)) {
		t.Fatal("середина торгового дня должна считаться открытой")
	}
	if MarketOpen(at(23, 0)) || MarketOpen(at(9, 30)) {
		t.Fatal("вне торговых часов рынок должен быть закрыт")
	}
	if !MarketOpen(at(20, 0)) {
		t.Fatal("вечерняя сессия (до 22:45) должна считаться открытой")
	}
	sun := time.Date(2026, 9, 6, 12, 0, 0, 0, MSK) // воскресенье
	if MarketOpen(sun) {
		t.Fatal("в выходной рынок должен быть закрыт")
	}
}

func TestCanEnterGating(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Blackouts = []string{"2026-09-15"}
	e := New(cfg)
	// Вне торговых часов (ночь, после рубежа 22:45) — вход запрещён.
	if r := e.CanEnter(at(23, 0)); r.Allow {
		t.Fatal("вход вне торговых часов должен быть запрещён, got:", r.Reason)
	}
	// Чёрная дата (вторник 2026-09-15) — даже днём вход запрещён.
	black := time.Date(2026, 9, 15, 12, 0, 0, 0, MSK)
	if r := e.CanEnter(black); r.Allow {
		t.Fatal("вход в чёрную дату должен быть запрещён, got:", r.Reason)
	}
	// Нормальный день — вход разрешён.
	cfg.Blackouts = nil
	e = New(cfg)
	if r := e.CanEnter(at(12, 0)); !r.Allow {
		t.Fatalf("вход в обычный день должен быть разрешён, got: %s", r.Reason)
	}
}

func TestDayCircuitBreaker(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MaxDailyLoss = 0.03
	e := New(cfg)
	day := at(10, 5)
	e.Update(100_000, day)
	// Падение на 2% — ещё не триггер.
	st := e.Update(98_000, at(13, 0))
	if st.Halted {
		t.Fatal("просадка 2% не должна останавливать робота")
	}
	// Падение на 4% — триггер circuit breaker.
	st = e.Update(96_000, at(14, 0))
	if !st.Halted {
		t.Fatal("просадка 4% должна остановить робота на день")
	}
	if r := e.CanEnter(at(14, 5)); r.Allow {
		t.Fatal("после circuit breaker вход должен быть запрещён, got:", r.Reason)
	}
	// Новый день — счётчик сброшен.
	e.Update(96_000, time.Date(2026, 9, 4, 11, 0, 0, 0, MSK))
	if st := e.State(); st.Halted {
		t.Fatal("в новый день робот должен возобновить торговлю")
	}
}

func TestDayCircuitBreakerRemainsLatched(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MaxDailyLoss = 0.03
	e := New(cfg)
	e.Update(100_000, at(10, 5))
	// Просадка 4% — circuit breaker включился.
	st := e.Update(96_000, at(14, 0))
	if !st.Halted {
		t.Fatal("просадка 4% должна остановить робота")
	}
	if r := e.CanEnter(at(14, 5)); r.Allow {
		t.Fatal("вход должен быть запрещён во время просадки, got:", r.Reason)
	}
	// Капитал восстановился до просадки 1% (ниже порога) — робот размораживается.
	st = e.Update(99_000, at(14, 30))
	if !st.Halted {
		t.Fatal("daily halt must survive an equity recovery")
	}
	if r := e.CanEnter(at(14, 35)); r.Allow {
		t.Fatal("daily halt must block new entries after recovery")
	}
	// Снова ушли в просадку 4% — робот опять остановлен.
	if st := e.Update(96_000, at(15, 0)); !st.Halted {
		t.Fatal("вторичная просадка должна снова остановить робота")
	}
}

func TestShortSizeUsesMarginAndShortShare(t *testing.T) {
	cfg := DefaultConfig()
	cfg.PerTradeRisk = 0.01
	cfg.MaxShortShare = 0.05
	cfg.ShortLeverage = 2

	// Риск даёт 100 шт, но концентрация шорта ограничена 5% депозита.
	shares, _ := shortSize(cfg, 100, 0.10, 100_000, 100_000)
	if shares != 50 {
		t.Fatalf("лимит MaxShortShare должен дать 50 шт, получили %d", shares)
	}

	// MaxShortShare=0 отключает лимит концентрации, но маржевой предел по-прежнему
	// не позволяет увеличенный риск превысить доступное обеспечение.
	cfg.MaxShortShare = 0
	shares, _ = shortSize(cfg, 100, 0.10, 100_000, 100_000)
	if shares != 100 {
		t.Fatalf("риск-размер шорта должен остаться 100 шт, получили %d", shares)
	}
}

func TestShortSizeNeverUsesLeverageBelowOne(t *testing.T) {
	cfg := DefaultConfig()
	cfg.PerTradeRisk = 0.01
	cfg.MaxShortShare = 0
	cfg.ShortLeverage = 0.5 // ошибочная настройка < 1 должна считаться 1×
	shares, _ := shortSize(cfg, 100, 0.10, 100_000, 100_000)
	if shares != 100 {
		t.Fatalf("плечо < 1 не должно увеличивать шорт, получили %d шт", shares)
	}
}

func TestPositionSizeZeroShareLimitIsDisabled(t *testing.T) {
	cfg := DefaultConfig()
	cfg.PerTradeRisk = 0.01
	cfg.MaxPosShare = 0 // 0 означает «без лимита концентрации», а не запрет сделок
	shares, _ := positionSize(cfg, 100, 0.10, 100_000, 100_000)
	if shares != 100 {
		t.Fatalf("риск-размер должен остаться 100 шт, получили %d", shares)
	}
}

func TestSetStateRestoresSameDayBaseline(t *testing.T) {
	e := New(DefaultConfig())
	day := time.Date(2026, 9, 11, 0, 0, 0, 0, MSK)
	saved := State{Day: day, DayStart: 100_000, DayPnL: -0.01}
	e.SetState(saved)

	// Рестарт в тот же день не должен принять текущий капитал за старт дня,
	// иначе уже понесенная просадка исчезает и circuit breaker не сработает.
	st := e.Update(96_000, day.Add(3*time.Hour))
	if st.DayStart != 100_000 {
		t.Fatalf("DayStart после рестарта = %.2f, ожидали 100000", st.DayStart)
	}
	if !st.Halted {
		t.Fatalf("просадка 4%% после рестарта должна остановить робота: %+v", st)
	}
}

func TestZeroEquityHaltsTrading(t *testing.T) {
	e := New(DefaultConfig())
	st := e.Update(0, at(12, 0))
	if !st.Halted {
		t.Fatal("нулевой капитал должен останавливать робота")
	}
	if r := e.CanEnter(at(12, 5)); r.Allow {
		t.Fatal("вход при нулевом капитале должен быть запрещен")
	}
	// Восстановление положительного капитала снимает запретительный стоп и
	// начинает дневную базу с фактического капитала.
	st = e.Update(50_000, at(12, 10))
	if !st.Halted || st.DayStart != 50_000 {
		t.Fatalf("после восстановления капитала ожидали торговлю с DayStart=50000, got %+v", st)
	}
}

func TestPositionSizeUsesEquityNotFreeCash(t *testing.T) {
	cfg := DefaultConfig()
	cfg.PerTradeRisk = 0.01
	cfg.MaxPosShare = 1
	// Портфель уже вложен: свободно только 10%, но риск/сделку нужно считать
	// от полного капитала, иначе фактический риск зависит от заполненности.
	shares, _ := positionSize(cfg, 100, 0.05, 10_000, 100_000)
	if shares != 200 {
		t.Fatalf("риск от equity должен дать 200 шт, получили %d", shares)
	}
}

func TestRiskRejectsNonFiniteEquityAcrossRestart(t *testing.T) {
	e := New(DefaultConfig())
	e.Update(100000, at(10, 0))
	e.Update(math.NaN(), at(11, 0))
	r := New(DefaultConfig())
	r.SetState(e.State())
	r.Update(100000, at(12, 0))
	if r.CanEnter(at(12, 1)).Allow {
		t.Fatal("invalid equity halt forgotten on restart")
	}
}

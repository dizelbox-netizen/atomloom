package main

import (
	"strings"
	"testing"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/strategy"
)

// engine_guard_test.go — тесты защитных механик по результатам разбора сделок
// сентября 2026 (791 сделка, −164k₽): панический стоп, гард фантомных котировок,
// утренний гейт входов и фильтр копеечных бумаг.

func mskTime(h, m int) time.Time {
	return time.Date(2026, 9, 30, h, m, 0, 0, time.FixedZone("MSK", 3*60*60))
}

// «Панический стоп» лонга: убыток −2.5% превысил порог 2% — немедленная рыночная
// продажа ВСЕЙ позиции, даже когда обычный стоп ещё далеко и сигнала продажи нет.
func TestPanicStopLong(t *testing.T) {
	cfg := EngineConfig{MaxShare: 0.2, PanicStopPct: 0.02}
	// вход по 100, стоп далеко (90 = −10%), цена упала до 97.5 (−2.5%)
	q := mkQuote("SBER", 97.5, 90, 0, strategy.Hold)
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": 10}, 10000, 10000, constLot(""),
		nil, mskTime(14, 0), map[string]float64{"SBER": 100}, nil, 0, nil, nil, nil)
	if len(acts) != 1 || acts[0].IsBuy || acts[0].Shares != 10 {
		t.Fatalf("панический стоп должен продать всю позицию, получили %+v", acts)
	}
	if acts[0].Price != 0 || !strings.Contains(acts[0].Reason, "панический") {
		t.Fatalf("ожидали рыночную продажу с причиной «панический», получили %+v", acts[0])
	}
}

// «Панический стоп» шорта: цена ушла вверх на 2.5% — немедленный рыночный выкуп.
func TestPanicStopShort(t *testing.T) {
	cfg := EngineConfig{MaxShare: 0.2, PanicStopPct: 0.02}
	q := mkSellQuote("SBER", 102.5) // вход шорта по 100, цена 102.5 (+2.5%)
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": -5}, 10000, 10000, constLot(""),
		nil, mskTime(14, 0), map[string]float64{"SBER": 100}, nil, 0, nil, nil, nil)
	if len(acts) != 1 || !acts[0].IsBuy || !acts[0].Cover || acts[0].Shares != 5 {
		t.Fatalf("панический стоп шорта должен выкупить позицию, получили %+v", acts)
	}
	if !strings.Contains(acts[0].Reason, "панический") {
		t.Fatalf("ожидали причину «панический», получили %+v", acts[0])
	}
}

// Порог не достигнут — панический стоп молчит (обычная механика не меняется).
func TestPanicStopNotTriggeredWithinBand(t *testing.T) {
	cfg := EngineConfig{MaxShare: 0.2, PanicStopPct: 0.02}
	q := mkQuote("SBER", 99, 90, 0, strategy.Hold) // −1% — внутри полосы
	if acts := decide(cfg, []Quote{q}, map[string]int{"SBER": 10}, 10000, 10000, constLot(""),
		nil, mskTime(14, 0), map[string]float64{"SBER": 100}, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("убыток в пределах полосы не должен триггерить панический стоп, получили %+v", acts)
	}
}

// Утренний гейт: в первые 60 минут сессии новые входы не открываются (лонг и шорт),
// в 11:05 — открываются.
func TestMorningGateBlocksEntries(t *testing.T) {
	cfg := EngineConfig{MaxShare: 0.2, NoEntryFirstMin: 60}
	buy := mkQuote("SBER", 100, 95, 110, strategy.Buy)

	if acts := decide(cfg, []Quote{buy}, map[string]int{}, 10000, 10000, constLot(""),
		nil, mskTime(10, 15), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("вход в 10:15 должен быть заблокирован утренним гейтом, получили %+v", acts)
	}
	if acts := decide(cfg, []Quote{buy}, map[string]int{}, 10000, 10000, constLot(""),
		nil, mskTime(11, 5), nil, nil, 0, nil, nil, nil); len(acts) != 1 || !acts[0].IsBuy {
		t.Fatalf("вход в 11:05 должен пройти, получили %+v", acts)
	}
	// шорт тоже гейтится
	sell := mkSellQuote("SBER", 100)
	if acts := decide(cfg, []Quote{sell}, map[string]int{}, 10000, 10000, constLot(""),
		nil, mskTime(10, 15), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("шорт в 10:15 должен быть заблокирован утренним гейтом, получили %+v", acts)
	}
}

// Фильтр копеечных бумаг: вход в бумагу дешевле MinEntryPrice не открывается.
func TestMinEntryPriceBlocksPennyEntries(t *testing.T) {
	cfg := EngineConfig{MaxShare: 0.2, MinEntryPrice: 1.0}
	penny := mkQuote("TGKA", 0.005, 0.0045, 0.006, strategy.Buy)
	if acts := decide(cfg, []Quote{penny}, map[string]int{}, 10000, 10000, constLot(""),
		nil, mskTime(14, 0), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("вход в копеечную бумагу должен быть заблокирован, получили %+v", acts)
	}
	normal := mkQuote("SBER", 100, 95, 110, strategy.Buy)
	if acts := decide(cfg, []Quote{normal}, map[string]int{}, 10000, 10000, constLot(""),
		nil, mskTime(14, 0), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("вход в обычную бумагу должен пройти, получили %+v", acts)
	}
}

// Фантомная котировка: новые входы по тикеру с SanityBad не открываются.
func TestSanityBadBlocksEntries(t *testing.T) {
	cfg := EngineConfig{MaxShare: 0.2}
	buy := mkQuote("KMAZ", 0.1, 0.05, 0.12, strategy.Buy)
	buy.SanityBad = true
	if acts := decide(cfg, []Quote{buy}, map[string]int{}, 10000, 10000, constLot(""),
		nil, mskTime(14, 0), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("вход по фантомной котировке должен быть заблокирован, получили %+v", acts)
	}
}

// Гард котировок: цена с гэпом > порога подменяется последней валидной, входы
// блокируются; после N циклов подряд новый уровень принимается (сплит/гэп).
func TestSanityQuotesGuardAndAdapt(t *testing.T) {
	e := NewEngine(EngineConfig{QuoteJumpPct: 0.3}, &fakeBroker{}, nil, nil, execution.CostModel{}, false)
	e.prevPrice["KMAZ"] = 53.5

	run := func(price float64) Quote {
		qs := []Quote{{Ticker: "KMAZ", Price: price}}
		e.sanityQuotes(qs)
		return qs[0]
	}
	// гэп −99.8% → фантом, цена подменена последней валидной
	q := run(0.1)
	if !q.SanityBad || q.Price != 53.5 {
		t.Fatalf("фантомная котировка должна подменяться валидной: %+v", q)
	}
	// ещё два цикла фантома — по-прежнему блок (адаптация после 3)
	for i := 0; i < 2; i++ {
		if q = run(0.1); !q.SanityBad {
			t.Fatalf("на %d-м цикле фантом ещё должен блокироваться", i+2)
		}
	}
	// четвёртый цикл: устойчивый новый уровень принимается (сплит/гэп)
	q = run(0.1)
	if q.SanityBad {
		t.Fatal("после 3 циклов подряд новый уровень должен быть принят")
	}
	if e.prevPrice["KMAZ"] != 53.5 {
		t.Fatal("prevPrice не должен меняться внутри sanityQuotes (обновит Cycle)")
	}
	// возврат цены к валидной сбрасывает счётчик
	e.sanityFails["SBER"] = 2
	e.prevPrice["SBER"] = 100
	qs := []Quote{{Ticker: "SBER", Price: 101}}
	e.sanityQuotes(qs)
	if qs[0].SanityBad {
		t.Fatal("нормальная цена не должна помечаться фантомной")
	}
	if e.sanityFails["SBER"] != 0 {
		t.Fatalf("счётчик фантомных циклов должен сбрасываться, получил %d", e.sanityFails["SBER"])
	}
}

// Валидная цена внутри порога не трогается, prevPrice не пишется для фантома
// (обновление делает Cycle — регрессия на потерю «последней валидной» цены).
func TestSanityQuotesKeepsValidPrices(t *testing.T) {
	e := NewEngine(EngineConfig{QuoteJumpPct: 0.3}, &fakeBroker{}, nil, nil, execution.CostModel{}, false)
	e.prevPrice["SBER"] = 280
	qs := []Quote{{Ticker: "SBER", Price: 281}}
	e.sanityQuotes(qs)
	if qs[0].SanityBad || qs[0].Price != 281 {
		t.Fatalf("обычное движение ±0.4%% не должно помечаться фантомным: %+v", qs[0])
	}
}

// Дневной лимит новых входов: пока счётчик меньше лимита — входы разрешены,
// при достижении — блокированы; на смене дня (МСК) счётчик сбрасывается;
// выключенный лимит (0) не блокирует никогда.
func TestEntryQuotaDaily(t *testing.T) {
	e := NewEngine(EngineConfig{MaxEntriesDay: 2}, &fakeBroker{}, nil, nil, execution.CostModel{}, false)
	morning := mskTime(10, 5)
	if e.entryQuotaExhausted(morning) {
		t.Fatal("лимит 2 при нуле размещённых входов не должен быть исчерпан")
	}
	e.entryCount = 2
	if !e.entryQuotaExhausted(mskTime(12, 0)) {
		t.Fatal("после 2 размещённых входов лимит 2 должен быть исчерпан")
	}
	// смена дня — счётчик сбрасывается
	if e.entryQuotaExhausted(mskTime(12, 0).Add(24 * time.Hour)) {
		t.Fatal("на следующий день лимит должен сбрасываться")
	}
	if e.entryCountDay == "" || e.entryCount != 0 {
		t.Fatalf("счётчик дня должен быть сброшен: day=%q count=%d", e.entryCountDay, e.entryCount)
	}
	// выключенный лимит
	e2 := NewEngine(EngineConfig{}, &fakeBroker{}, nil, nil, execution.CostModel{}, false)
	e2.entryCount = 99
	if e2.entryQuotaExhausted(morning) {
		t.Fatal("выключенный лимит (0) не должен блокировать входы")
	}
}

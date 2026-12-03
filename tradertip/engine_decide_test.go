package main

import (
	"strings"
	"testing"
	"time"
	"tradertip/internal/strategy"
)

func TestDecideBuysWithLotRounding(t *testing.T) {
	cfg := EngineConfig{MaxShare: 0.2}
	quotes := []Quote{mkQuote("SBER", 100, 0, 0, strategy.Buy)}
	// бюджет = 10 000 * 0.2 = 2 000 → при цене 100 и лоте 10: 2 лота = 20 шт.
	lot := func(string) int { return 10 }
	acts := decide(cfg, quotes, map[string]int{}, 10000, 10000, lot, nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 {
		t.Fatalf("ожидали одну покупку, получили %d", len(acts))
	}
	a := acts[0]
	if !a.IsBuy || a.Shares != 20 {
		t.Fatalf("ожидали покупку 20 шт, получили %+v", a)
	}
}
func TestDecideNoBuyWithoutFreeCapital(t *testing.T) {
	cfg := EngineConfig{MaxShare: 0.2}
	quotes := []Quote{mkQuote("SBER", 100, 0, 0, strategy.Buy)}
	if acts := decide(cfg, quotes, map[string]int{}, 0, 0, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("без свободных денег не должно быть покупок, получили %+v", acts)
	}
}

// Не входить в «боковике»: при режиме рынка «боковик» и включённом AvoidSideways
// новые лонг и шорт не открываются; при выключенном флаге — открываются.
func TestDecideAvoidSideways(t *testing.T) {
	sideways := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	sideways.Regime = "боковик"
	trend := mkQuote("GAZP", 200, 0, 0, strategy.Buy)
	trend.Regime = "тренд"

	// Боковик + AvoidSideways=true (по умолчанию) → лонг не открываем.
	if acts := decide(EngineConfig{MaxShare: 0.2, AvoidSideways: true}, []Quote{sideways}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("в боковике с AvoidSideways лонг не должен открываться, получили %+v", acts)
	}
	// Тренд + AvoidSideways=true → лонг открываем.
	if acts := decide(EngineConfig{MaxShare: 0.2, AvoidSideways: true}, []Quote{trend}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("в тренде с AvoidSideways ожидали покупку, получили %d", len(acts))
	}
	// Боковик + AvoidSideways=false → лонг открываем (гейт выключен).
	if acts := decide(EngineConfig{MaxShare: 0.2}, []Quote{sideways}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("в боковике с AvoidSideways=false ожидали покупку, получили %d", len(acts))
	}
}

// То же для шорта: в «боковике» новый шорт не открывается при AvoidSideways=true.
func TestDecideAvoidSidewaysShort(t *testing.T) {
	sideways := mkSellQuote("SBER", 100)
	sideways.Regime = "боковик"
	cfg := EngineConfig{MaxShare: 0.2, Short: true, AvoidSideways: true}
	if acts := decide(cfg, []Quote{sideways}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("в боковике шорт не должен открываться, получили %+v", acts)
	}
	cfg.AvoidSideways = false
	if acts := decide(cfg, []Quote{sideways}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("в боковике с AvoidSideways=false ожидали шорт, получили %d", len(acts))
	}
}

func TestDecideTrendFilterBlocksBuyBelowSMA(t *testing.T) {
	// Фильтр включён (TrendBars>0) и тренд «вниз» (TrendOK=false) → покупка заблокирована.
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.TrendOK = false
	cfg := EngineConfig{MaxShare: 0.2, TrendBars: 100}
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("при TrendOK=false покупка не должна пройти, получили %+v", acts)
	}
	// При TrendOK=true — проходит.
	q.TrendOK = true
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("при TrendOK=true ожидали покупку, получили %d", len(acts))
	}
	// Фильтр выключен (TrendBars==0) — покупка идёт независимо от TrendOK.
	q2 := mkQuote("GAZP", 200, 0, 0, strategy.Buy)
	q2.TrendOK = false
	if acts := decide(EngineConfig{MaxShare: 0.2}, []Quote{q2}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("при TrendBars==0 фильтр не применять, получили %d", len(acts))
	}
}
func TestDecideMomentumGateBlocksUnconfirmedTrend(t *testing.T) {
	// Гейт включён, бычья структура моментума отсутствует (MomUp=false) → лонг другой
	// стратегии заблокирован.
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.MomUp = false
	q.Strategy = "композит"
	cfg := EngineConfig{MaxShare: 0.2, MomentumGate: true}
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("при MomUp=false лонг не должен пройти, получили %+v", acts)
	}
	// При MomUp=true — проходит.
	q.MomUp = true
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("при MomUp=true ожидали покупку, получили %d", len(acts))
	}
	// Сама стратегия «моментум» не ограничена гейтом даже при MomUp=false.
	q2 := mkQuote("GAZP", 200, 0, 0, strategy.Buy)
	q2.MomUp = false
	q2.Strategy = "моментум"
	if acts := decide(cfg, []Quote{q2}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("лонг самой «моментум» не гейтируется, получили %d", len(acts))
	}
	// Гейт выключен (MomentumGate=false) — лонг идёт при любом MomUp.
	q3 := mkQuote("T", 300, 0, 0, strategy.Buy)
	q3.MomUp = false
	if acts := decide(EngineConfig{MaxShare: 0.2}, []Quote{q3}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("при MomentumGate=false гейт не применять, получили %d", len(acts))
	}
}

func TestDecideBreadthGateRiskOff(t *testing.T) {
	withInd := func(q Quote) Quote {
		q.Indicators = make([]float64, 14)
		return q
	}
	buy := withInd(mkQuote("SBER", 100, 0, 0, strategy.Buy)) // лонг-кандидат (сам не считаем в широту отдельно)
	tr := withInd(mkQuote("GAZP", 200, 0, 0, strategy.Hold))
	tr.TrendOK = true
	tr.TrendDown = false
	dn := withInd(mkQuote("LKOH", 300, 0, 0, strategy.Hold))
	dn.TrendOK = false
	dn.TrendDown = true
	dn2 := withInd(mkQuote("NLMK", 300, 0, 0, strategy.Hold))
	dn2.TrendOK = false
	dn2.TrendDown = true
	cfg := EngineConfig{MaxShare: 0.2, BreadthMin: 0.5}
	quotes := []Quote{buy, tr, dn, dn2}
	// risk-off: выше тренда 1 из 4 = 25% < 50% → лонг заблокирован.
	if acts := decide(cfg, quotes, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("при широте 25 процентов ниже порога лонг не должен пройти, получили %+v", acts)
	}
	// risk-on: выше тренда 2 из 4 = 50% ≥ 50% → покупка проходит.
	dn2.TrendOK = true
	dn2.TrendDown = false
	if acts := decide(cfg, []Quote{buy, tr, dn, dn2}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("при широте половины корзины и пороге 0.5 ожидали покупку, получили %d", len(acts))
	}
	// BreadthMin=0 — фильтр выключен, лонг идёт даже при слабой широте.
	dn2.TrendOK = false
	dn2.TrendDown = true
	if acts := decide(EngineConfig{MaxShare: 0.2}, []Quote{buy, tr, dn, dn2}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("при BreadthMin=0 гейт не применять, получили %d", len(acts))
	}
}

func TestDecideMinEntryScoreBlocksWeak(t *testing.T) {
	cfg := EngineConfig{MaxShare: 0.2, MinEntryScore: 0.25}

	// Лонг со слабым баллом (< порога) — не входим.
	qWeak := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	qWeak.Score = 0.2
	if acts := decide(cfg, []Quote{qWeak}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("при score<порога покупка не должна пройти, получили %+v", acts)
	}
	// Лонг с сильным баллом — проходим.
	qStrong := mkQuote("SBER", 100, 0, 0, strategy.Buy) // Score=0.5
	if acts := decide(cfg, []Quote{qStrong}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("при score>=порога ожидали покупку, получили %d", len(acts))
	}

	// Шорт: балл отрицательный, сила = |Score|. Слабый (< порога, по модулю) — не открываем.
	shCfg := EngineConfig{MaxShare: 0.2, MinEntryScore: 0.25, Short: true}
	qShWeak := mkQuote("GAZP", 200, 0, 0, strategy.Sell)
	qShWeak.Score = -0.2
	if acts := decide(shCfg, []Quote{qShWeak}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("при |score|<порога шорт не должен открываться, получили %+v", acts)
	}
	// Шорт с сильным (по модулю) баллом — открываем.
	qShStrong := mkQuote("GAZP", 200, 0, 0, strategy.Sell)
	qShStrong.Score = -0.5
	acts := decide(shCfg, []Quote{qShStrong}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 || !acts[0].Short {
		t.Fatalf("при |score|>=порога ожидали открытие шорта, получили %+v", acts)
	}

	// Порог 0 — фильтр выключен: слабый вход проходит (поведение по умолчанию не меняется).
	offCfg := EngineConfig{MaxShare: 0.2} // MinEntryScore=0
	if acts := decide(offCfg, []Quote{qWeak}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("при MinEntryScore=0 фильтр не применяется, получили %d", len(acts))
	}
}

// TestDecideConflictVeto — «конфликт-вето»: новый вход блокируется, если хоть одна
// стратегия набора даёт ПРОТИВОПОЛОЖНЫЙ сигнал силы ≥ ContradictThr. Без противоположного
// сигнала вход проходит; при ContradictThr=0 фильтр выключен.
func TestDecideConflictVeto(t *testing.T) {
	// Лонг с сильной медвежьей стратегией набора (отскок-уровень −0.46) — блокируем.
	cvc := EngineConfig{MaxShare: 0.2, ContradictThr: 0.35}
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.StratsMap = map[string]float64{"канал": 0.4, "отскок-уровень": -0.46}
	if acts := decide(cvc, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("лонг с противоположным сигналом ≥ порога не должен открываться, получили %+v", acts)
	}
	// Тот же сетап, но без противоположных стратегий — вход проходит.
	ok := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	ok.StratsMap = map[string]float64{"канал": 0.4, "отскок-уровень": 0.3}
	if acts := decide(cvc, []Quote{ok}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("лонг без противоположного сигнала должен открываться, получили %d", len(acts))
	}
	// Слабая противоположная стратегия (< порога) — не мешает.
	weak := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	weak.StratsMap = map[string]float64{"канал": 0.4, "отскок-уровень": -0.2}
	if acts := decide(cvc, []Quote{weak}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("слабый противоположный сигнал не должен блокировать вход, получили %d", len(acts))
	}
	// Шорт с сильной бычьей стратегией набора — блокируем (зеркало).
	scfg := EngineConfig{MaxShare: 0.2, ContradictThr: 0.35, Short: true}
	sq := mkQuote("GAZP", 200, 0, 0, strategy.Sell)
	sq.Score = -0.5
	sq.StratsMap = map[string]float64{"канал": -0.4, "отскок-уровень": 0.46}
	if acts := decide(scfg, []Quote{sq}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("шорт с противоположным сигналом ≥ порога не должен открываться, получили %+v", acts)
	}
	// ContradictThr=0 — фильтр выключен: лонг с противоположным сигналом проходит.
	off := EngineConfig{MaxShare: 0.2} // ContradictThr=0
	qq := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	qq.StratsMap = map[string]float64{"канал": 0.4, "отскок-уровень": -0.46}
	if acts := decide(off, []Quote{qq}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("при ContradictThr=0 veto не применяется, получили %d", len(acts))
	}
}
func TestDecideConflictVetoMaster(t *testing.T) {
	// САМА стратегия-победитель — уверенный SELL при попытке лонга: «покупка против
	// мастера». Раньше strongestOpposite исключал q.Strategy, и такой вход проходил.
	cvc := EngineConfig{MaxShare: 0.2, ContradictThr: 0.35}
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.Strategy = "ИИ-модуль"
	q.StratsMap = map[string]float64{"ИИ-модуль": -1.0, "канал": 0.4}
	if acts := decide(cvc, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("лонг ПРОТИВ уверенного SELL мастера должен блокироваться, получили %+v", acts)
	}
	// Мастер бычий при лонге — не мешает.
	ok := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	ok.Strategy = "ИИ-модуль"
	ok.StratsMap = map[string]float64{"ИИ-модуль": 0.9, "канал": 0.4}
	if acts := decide(cvc, []Quote{ok}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("бычий мастер не должен блокировать лонг, получили %d", len(acts))
	}
	// Зеркало для шорта: мастер-победитель — уверенный BUY при попытке шорта.
	scfg := EngineConfig{MaxShare: 0.2, ContradictThr: 0.35, Short: true}
	sq := mkQuote("GAZP", 200, 0, 0, strategy.Sell)
	sq.Score = -0.5
	sq.Strategy = "паттерны"
	sq.StratsMap = map[string]float64{"паттерны": 0.9, "канал": -0.4}
	if acts := decide(scfg, []Quote{sq}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("шорт ПРОТИВ убеждённого BUY мастера должен блокироваться, получили %+v", acts)
	}
}

func TestDecideExplainsOppositionAndCompositeRejections(t *testing.T) {
	for _, tc := range []struct {
		name, selected, gate, reason string
		short                        bool
		contradict, composite        float64
		scores                       map[string]float64
		fired                        map[string]bool
	}{
		{name: "fired opposition with tied scores", selected: "объёмы", gate: "конфликт", contradict: .35,
			reason: "«композит» даёт сигнал на продажу. Сила 0.46 при пороге 0.35",
			scores: map[string]float64{"объёмы": .8, "фибоначчи": -.46, "композит": -.46, "паттерны": -1},
			fired:  map[string]bool{"объёмы": true, "фибоначчи": true, "композит": true}},
		{name: "selected strategy opposed", selected: "объёмы", gate: "конфликт", short: true, contradict: .35,
			reason: "«объёмы» даёт сигнал на покупку. Сила 0.55 при пороге 0.35",
			scores: map[string]float64{"объёмы": .55, "паттерны": .9}, fired: map[string]bool{}},
		{name: "technical score for buy", gate: "композит-гейт", composite: .15,
			reason: "Технический балл -0.25 при пороге для покупки -0.15", scores: map[string]float64{"композит": -.25}},
		{name: "technical score for short", gate: "композит-гейт", short: true, composite: .15,
			reason: "Технический балл +0.25 при пороге для шорта +0.15", scores: map[string]float64{"композит": .25}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			signal, score, direction := strategy.Buy, .6, "лонг"
			if tc.short {
				signal, score, direction = strategy.Sell, -.6, "шорт"
			}
			q := mkQuote("SBER", 100, 0, 0, signal)
			q.Raw, q.Score, q.Strategy, q.StratsMap, q.StratsFired = signal, score, tc.selected, tc.scores, tc.fired
			at := behNow()
			quotes := []Quote{q}
			decisions := newCycleDecisionBuilder(quotes, at)
			cfg := EngineConfig{MaxShare: .2, Short: tc.short, ContradictThr: tc.contradict, CompositeGate: tc.composite, NoteReject: decisions.reject}
			deps := decisionDependencies{Candidate: func(q *Quote, side, gate string, _ time.Time) {
				decisions.candidate(q, side, gate)
			}}
			actions := decideWithDependencies(cfg, quotes, map[string]int{}, 10_000, 10_000, constLot(""), nil, at, nil, nil, 1.003, nil, nil, deps)
			want := cycleGateRefusal{Direction: direction, Gate: tc.gate, Reason: tc.reason}
			got := decisions.symbol("SBER").Rejections
			if len(actions) != 0 || len(got) != 1 || got[0] != want {
				t.Fatalf("actions=%+v rejections=%+v, want only %+v", actions, got, want)
			}
		})
	}
}

func TestDecideReportsMarketContextRefusals(t *testing.T) {
	for _, tc := range []struct {
		name, gate, reason string
		short              bool
		setup              func(*EngineConfig, *Quote)
	}{
		{"sideways", "режим", "Фильтр боковика закрыл вход", false, func(cfg *EngineConfig, q *Quote) {
			cfg.AvoidSideways, q.Regime = true, "боковик"
		}},
		{"sideways short score", "режим", "Боковик. Сила сигнала 0.60 при повышенном пороге 0.75", true, func(cfg *EngineConfig, q *Quote) {
			cfg.RangeGuard, cfg.RangeMinScore, q.Regime = true, .75, "боковик"
		}},
		{"breadth", "широта", "Условие тренда для покупки прошли 0 из 1 бумаг (0.0%) при минимуме 25.0%", false, func(cfg *EngineConfig, q *Quote) {
			cfg.BreadthMin, q.Indicators, q.TrendOK = .25, []float64{1}, false
		}},
		{"breadth unavailable", "широта", "Для расчёта широты рынка нет бумаг с индикаторами", false, func(cfg *EngineConfig, q *Quote) {
			cfg.BreadthMin, q.Indicators = .25, nil
		}},
		{"volume against buying", "rvol-композит", "Относительный объём 4.00× при пороге 3.00×. Технический балл -0.15 при пороге +0.00", false, func(cfg *EngineConfig, q *Quote) {
			cfg.RvolCompGate, cfg.RvolCompRvol, q.RVOL = true, 3, 4
			q.StratsMap = map[string]float64{"композит": -.15}
		}},
		{"volume against shorting", "rvol-композит", "Относительный объём 4.00× при пороге 3.00×. Технический балл +0.15 при пороге +0.00", true, func(cfg *EngineConfig, q *Quote) {
			cfg.RvolCompGate, cfg.RvolCompRvol, q.RVOL = true, 3, 4
			q.StratsMap = map[string]float64{"композит": .15}
		}},
		{"trend", "фильтр-тренд", "Цена ниже или равна средней за 30 свечей", false, func(cfg *EngineConfig, q *Quote) {
			cfg.TrendBars, q.TrendOK = 30, false
		}},
		{"trend short", "фильтр-тренд", "Цена выше или равна средней за 30 свечей", true, func(cfg *EngineConfig, q *Quote) {
			cfg.TrendBars, q.TrendDown = 30, false
		}},
		{"turnover", "обороты", "Медианный оборот 15000 ₽/мин при минимуме 25000 ₽/мин", false, func(cfg *EngineConfig, q *Quote) {
			cfg.MinTurnover, q.TurnoverPM = 25_000, 15_000
		}},
		{"buy strength", "min-score", "Сила сигнала 0.600 при минимуме 0.800", false, func(cfg *EngineConfig, q *Quote) {
			cfg.MinEntryScore = .8
		}},
		{"short strength", "min-score", "Сила сигнала 0.600 при минимуме 0.800", true, func(cfg *EngineConfig, q *Quote) {
			cfg.MinEntryScore = .8
		}},
		{"relative volume buy", "RVOL", "Относительный объём 0.735× при минимуме 0.900×", false, func(cfg *EngineConfig, q *Quote) {
			cfg.RVOLMin, q.RVOL = .9, .735
		}},
		{"relative volume short", "RVOL", "Относительный объём 0.735× при минимуме 0.900×", true, func(cfg *EngineConfig, q *Quote) {
			cfg.RVOLMin, q.RVOL = .9, .735
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			signal, score, side := strategy.Buy, .6, "лонг"
			if tc.short {
				signal, score, side = strategy.Sell, -.6, "шорт"
			}
			q := mkQuote("BSPB", 100, 0, 0, signal)
			q.Raw, q.Score = signal, score
			cfg := EngineConfig{MaxShare: .2, Short: tc.short}
			tc.setup(&cfg, &q)
			at := behNow()
			quotes := []Quote{q}
			decisions := newCycleDecisionBuilder(quotes, at)
			cfg.NoteReject = decisions.reject
			deps := decisionDependencies{Candidate: func(q *Quote, side, gate string, _ time.Time) {
				decisions.candidate(q, side, gate)
			}}
			actions := decideWithDependencies(cfg, quotes, map[string]int{}, 10_000, 10_000, constLot(""), nil, at, nil, nil, 1.003, nil, nil, deps)
			got := decisions.symbol(q.Ticker).Rejections
			want := cycleGateRefusal{Direction: side, Gate: tc.gate, Reason: tc.reason}
			if len(actions) != 0 || len(got) != 1 || got[0] != want {
				t.Fatalf("actions=%+v rejections=%+v, want only %+v", actions, got, want)
			}
		})
	}
}

func TestDecideReportsTheSpecificEntrySessionRefusal(t *testing.T) {
	at := behNow()
	for _, short := range []bool{false, true} {
		signal, score, direction := strategy.Buy, .6, "лонг"
		if short {
			signal, score, direction = strategy.Sell, -.6, "шорт"
		}
		t.Run(direction, func(t *testing.T) {
			quote := mkQuote("TGKA", .004918, 0, 0, signal)
			quote.Raw, quote.Score = signal, score
			quotes := []Quote{quote}
			decisions := newCycleDecisionBuilder(quotes, at)
			cfg := EngineConfig{MaxShare: .2, Short: short, MinEntryPrice: 1, NoteReject: decisions.reject}
			deps := decisionDependencies{Candidate: func(q *Quote, side, gate string, _ time.Time) {
				decisions.candidate(q, side, gate)
			}}
			actions := decideWithDependencies(cfg, quotes, map[string]int{}, 10_000, 10_000, constLot(""), nil, at, nil, nil, 1.003, nil, nil, deps)
			want := cycleGateRefusal{Direction: direction, Gate: "гейт", Reason: "цена 0.004918 ₽ ниже порога 1 ₽"}
			got := decisions.symbol(quote.Ticker).Rejections
			if len(actions) != 0 || len(got) != 1 || got[0] != want {
				t.Fatalf("actions=%+v rejections=%+v, want only %+v", actions, got, want)
			}
		})
	}
}

func TestDecideCompositeGateBlocksContraTrend(t *testing.T) {
	// «Композит-гейт»: лонг блокируется, если технический композит заметно медвежий
	// (≤ −порога) — «покупка против технофона» по сильному, но нестабильному сигналу
	// ИИ-модуля (напр. MOEX 23.09: лонг по ИИ BUY 100% при композите −0.17). При
	// нейтральном композите или выключенном фильтре (CompositeGate=0) — проходит.
	cfg := EngineConfig{MaxShare: 0.2, CompositeGate: 0.15}

	// Композит = −0.2 ≤ −0.15 → лонг отклонён.
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.StratsMap = map[string]float64{"композит": -0.2, "ИИ-модуль": 1.0}
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("лонг против медвежьего композита должен блокироваться, получили %+v", acts)
	}
	// Композит = −0.1 > −0.15 → лонг проходит.
	q2 := mkQuote("GAZP", 200, 0, 0, strategy.Buy)
	q2.StratsMap = map[string]float64{"композит": -0.1, "ИИ-модуль": 1.0}
	if acts := decide(cfg, []Quote{q2}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("лонг при нейтральном композите должен пройти, получили %d", len(acts))
	}
	// Фильтр выключен (CompositeGate=0) — лонг проходит при любом композите.
	q3 := mkQuote("LKOH", 300, 0, 0, strategy.Buy)
	q3.StratsMap = map[string]float64{"композит": -0.9, "ИИ-модуль": 1.0}
	if acts := decide(EngineConfig{MaxShare: 0.2}, []Quote{q3}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("при CompositeGate=0 фильтр не применяется, получили %d", len(acts))
	}

	// Зеркало для шорта: композит = +0.2 ≥ +0.15 → шорт отклонён.
	scfg := EngineConfig{MaxShare: 0.2, Short: true, CompositeGate: 0.15}
	sq := mkQuote("NVTK", 500, 0, 0, strategy.Sell)
	sq.Score = -0.5
	sq.StratsMap = map[string]float64{"композит": 0.2, "ИИ-модуль": -1.0}
	if acts := decide(scfg, []Quote{sq}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("шорт против бычьего композита должен блокироваться, получили %+v", acts)
	}
	// Шорт при композите +0.1 < +0.15 — проходит.
	sq2 := mkQuote("RTKM", 600, 0, 0, strategy.Sell)
	sq2.Score = -0.5
	sq2.StratsMap = map[string]float64{"композит": 0.1, "ИИ-модуль": -1.0}
	if acts := decide(scfg, []Quote{sq2}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("шорт при нейтральном композите должен пройти, получили %d", len(acts))
	}
}

// TestDecideCompositeGateAppliesToStrongAIBuy — сильный BUY ИИ (AIStrongBuy) больше НЕ
// обходит композит-гейт: вход против явно медвежьего технофона по «сильному ИИ»
// систематически убыточен (SBER 28.09, SMLT 29.09 при композите −0.42 → −3.7% до реза).
// Регрессия: раньше такой вход шёл в обход композита по «выбору пользователя».
func TestDecideCompositeGateAppliesToStrongAIBuy(t *testing.T) {
	cfg := EngineConfig{MaxShare: 0.2, CompositeGate: 0.15}

	// Сильный BUY ИИ при заметно медвежьем композите (−0.42 ≤ −0.15) → лонг отклонён.
	q := mkQuote("SMLT", 250, 0, 0, strategy.Buy)
	q.StratsMap = map[string]float64{"композит": -0.42, "ИИ-модуль": 1.0}
	q.AIStrongBuy = true
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("сильный BUY ИИ против медвежьего композита должен блокироваться, получили %+v", acts)
	}

	// С неотрицательным композитом сильный BUY ИИ по-прежнему проходит.
	q2 := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q2.StratsMap = map[string]float64{"композит": 0.1, "ИИ-модуль": 1.0}
	q2.AIStrongBuy = true
	if acts := decide(cfg, []Quote{q2}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("сильный BUY ИИ при нейтральном композите должен пройти, получили %d", len(acts))
	}
}

// TestDecideAIMinGatewayFilters — усиленные фильтры входов ПО СТРАТЕГИИ «ИИ-модуль»
// (AIMinComposite/AIMinRvol/AIMaxVol): слабый технофон + сильный ИИ систематически
// убыточен (SMLT 30.09: ИИ BUY при техкомпозите +0.064, RVOL 0.39, волатильности ~23%
// → полный стоп −1.93%). Фильтры действуют ТОЛЬКО на выходы по ИИ-модуль и не режут
// прочие стратегии.
func TestDecideAIMinGatewayFilters(t *testing.T) {
	const ai = strategy.AIStrategyName
	// Вспомогательная проверка: лонг по ИИ-модуль, проходящий все остальные гейты.
	okActs := func(ticker string, comp, rvol, vol float64) int {
		q := mkQuote(ticker, 100, 0, 0, strategy.Buy)
		q.StratsMap = map[string]float64{"композит": comp, ai: 1.0}
		q.Strategy = ai // победитель набора — ИИ-модуль (в цикле выставляется analyze)
		q.RVOL = rvol
		q.Volatility = vol
		acts := decide(EngineConfig{MaxShare: 0.2, AIMinComposite: 0.1, AIMinRvol: 1.2, AIMaxVol: 0.15},
			[]Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
		return len(acts)
	}
	// Базовый ИИ-вход со «здоровым» фоном проходит.
	if n := okActs("BASE", 0.2, 1.5, 10); n != 1 {
		t.Fatalf("ИИ-вход с крепким фоном должен пройти, получили %d", n)
	}
	// Слабый техкомпозит (+0.05 < 0.1) — блок.
	if n := okActs("SMLT", 0.05, 1.5, 10); n != 0 {
		t.Fatalf("ИИ-вход при слабом техкомпозите должен блокироваться, получили %d", n)
	}
	// Сухой объём (RVOL 0.39 < 1.2) — блок.
	if n := okActs("DRYV", 0.2, 0.39, 10); n != 0 {
		t.Fatalf("ИИ-вход без подтверждения объёмом должен блокироваться, получили %d", n)
	}
	// Взвинченный тикер (волатильность 23% > 15%) — блок.
	if n := okActs("VOLA", 0.2, 1.5, 23); n != 0 {
		t.Fatalf("ИИ-вход во взвинченный тикер должен блокироваться, получили %d", n)
	}

	// Фильтры НЕ действуют на вход по другой стратегии: тот же «слабый» сетап, но
	// победитель набора — не ИИ-модуль → проходит (проверка, что не режем чужие входы).
	q := mkQuote("ABC", 100, 0, 0, strategy.Buy)
	q.StratsMap = map[string]float64{"композит": 0.05, ai: 0.3, "канал": 0.9}
	q.Strategy = "канал"
	q.RVOL = 0.39
	q.Volatility = 23
	if acts := decide(EngineConfig{MaxShare: 0.2, AIMinComposite: 0.1, AIMinRvol: 1.2, AIMaxVol: 0.15},
		[]Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("усиленные AI-фильтры не должны влиять на вход не-ИИ стратегии, получили %d", len(acts))
	}

	// Фильтры выключены (AIMin*=0) — слабый ИИ-вход проходит (поведение прежнее).
	q0 := mkQuote("OFF0", 100, 0, 0, strategy.Buy)
	q0.StratsMap = map[string]float64{"композит": 0.05, ai: 1.0}
	q0.Strategy = ai
	q0.RVOL = 0.1
	q0.Volatility = 30
	if acts := decide(EngineConfig{MaxShare: 0.2}, []Quote{q0}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("при AIMin*=0 фильтры не применяются, получили %d", len(acts))
	}
}

// TestDecideAIEarlyEntry — «ранний вход перед ростом» (--ai-early-entry): сильный BUY
// ИИ-модуля (AIStrongBuy — обученная модель, уверенность ≥0.9) проходит гейты
// боковика и конфликт-вето, вход помечается Action.AIEarly (далее applyRiskToBuy
// урезает размер). Без режима или без сильного ИИ-сигнала — прежнее поведение.
// Сетап — реальный случай SBER 01.10 10:57: боковик, ИИ BUY 100% при 273.89 против
// медвежьего паттерна −0.75; к 11:59 цена +1.1%, движок не вошёл.
func TestDecideAIEarlyEntry(t *testing.T) {
	const ai = strategy.AIStrategyName
	setup := func() Quote {
		q := mkQuote("SBER", 273.89, 0, 0, strategy.Buy)
		q.Regime = "боковик"
		q.Strategy = ai
		q.AIStrongBuy = true
		q.StratsMap = map[string]float64{ai: 1.0, "паттерны": -0.75, "композит": -0.04}
		return q
	}
	cfg := EngineConfig{MaxShare: 0.2, AvoidSideways: true, ContradictThr: 0.35}

	// Без режима раннего входа — блок (боковик-запрет, поведение прежнее).
	if acts := decide(cfg, []Quote{setup()}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("без --ai-early-entry боковик должен блокировать вход, получили %+v", acts)
	}
	early := cfg
	early.AIEarlyEntry = 0.5
	// С режимом: боковик и конфликт пропущены, вход открывается с признаком AIEarly.
	acts := decide(early, []Quote{setup()}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 || !acts[0].IsBuy || !acts[0].AIEarly {
		t.Fatalf("ожидали ранний вход по ИИ (AIEarly=true), получили %+v", acts)
	}
	// Не-сильный ИИ-сигнал (уверенность <0.9) байпас не включает — блок остаётся.
	weak := setup()
	weak.AIStrongBuy = false
	if acts := decide(early, []Quote{weak}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("ранний вход без сильного ИИ-сигнала не должен открываться, получили %+v", acts)
	}
	// Победитель набора — не ИИ-модуль: байпас не применяется даже при сильном BUY ИИ.
	other := setup()
	other.Strategy = "канал"
	other.StratsMap = map[string]float64{"канал": 0.9, ai: 1.0, "паттерны": -0.75}
	if acts := decide(early, []Quote{other}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("ранний вход применяется только к стратегии «ИИ-модуль», получили %+v", acts)
	}
}

// TestDecideAIEarlyRevVeto — вето «не покупать против разворота ИИ-прогноза»
// (--ai-early-rev-veto): когда shape-прогноз дня уже сигнализирует откат от пика
// (ИИ-прогноз ≤ −порога), ранний вход по ИИ блокируется, хотя конфликт-вето он
// обходит (ALRS 01.10: докупки 14:14/14:24 шли при реверсе −0.36 после пика 18.54).
func TestDecideAIEarlyRevVeto(t *testing.T) {
	const ai = strategy.AIStrategyName
	setup := func(rev float64) Quote {
		q := mkQuote("ALRS", 18.42, 0, 0, strategy.Buy)
		q.Regime = "боковик"
		q.Strategy = ai
		q.AIStrongBuy = true
		q.StratsMap = map[string]float64{ai: 1.0, strategy.AIProgName: rev, "композит": 0.1}
		return q
	}
	cfg := EngineConfig{MaxShare: 0.2, AvoidSideways: true, AIEarlyEntry: 0.5, AIEarlyRevVeto: 0.35}

	// Реверс ИИ-прогноза сильнее порога — ранний вход блокируется.
	if acts := decide(cfg, []Quote{setup(-0.36)}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("ai-early при реверсе ИИ-прогноза −0.36 должен блокироваться, получили %+v", acts)
	}
	// Слабый реверс (−0.1) вето не поднимает — ранний вход проходит (признак AIEarly).
	acts := decide(cfg, []Quote{setup(-0.1)}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 || !acts[0].IsBuy || !acts[0].AIEarly {
		t.Fatalf("ai-early при слабом реверсе −0.1 должен пройти, получили %+v", acts)
	}
	// Вето выключено (0) — ранний вход проходит и при сильном реверсе.
	off := cfg
	off.AIEarlyRevVeto = 0
	acts = decide(off, []Quote{setup(-0.36)}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 || !acts[0].AIEarly {
		t.Fatalf("при AIEarlyRevVeto=0 вето не должно применяться, получили %+v", acts)
	}
}

// TestDecideAIEarlyMinRvol — минимальный RVOL для раннего входа по ИИ
// (--ai-early-min-rvol): ai-early снимает RVOLMin, но вход вовсе без объёма
// (RVOL < AIEarlyMinRvol) блокируется (VSEH 01.10: докупка при RVOL 0.73 → −0.6%).
func TestDecideAIEarlyMinRvol(t *testing.T) {
	const ai = strategy.AIStrategyName
	setup := func(rvol float64) Quote {
		q := mkQuote("VSEH", 70.85, 0, 0, strategy.Buy)
		q.Regime = "боковик"
		q.Strategy = ai
		q.AIStrongBuy = true
		q.RVOL = rvol
		// ИИ-прогноз нейтрален (0): иначе quote считается реверс-входом (revL),
		// для которого RVOL-гейт снят целиком — проверяем именно ai-early путь.
		q.StratsMap = map[string]float64{ai: 1.0, strategy.AIProgName: 0, "композит": 0.1}
		return q
	}
	cfg := EngineConfig{MaxShare: 0.2, AvoidSideways: true, RVOLMin: 0.9, AIEarlyEntry: 0.5, AIEarlyMinRvol: 0.8}

	// «Сухой» вход (RVOL 0.73 < 0.8) блокируется даже через ai-early.
	if acts := decide(cfg, []Quote{setup(0.73)}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("ai-early при RVOL 0.73 < минимального 0.8 должен блокироваться, получили %+v", acts)
	}
	// RVOL 0.85 — выше минимума для ai-early, ниже общего 0.9: ранний вход проходит.
	acts := decide(cfg, []Quote{setup(0.85)}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 || !acts[0].IsBuy || !acts[0].AIEarly {
		t.Fatalf("ai-early при RVOL 0.85 должен пройти, получили %+v", acts)
	}
	// AIEarlyMinRvol=0 — прежнее поведение (полное снятие требования объёма).
	off := cfg
	off.AIEarlyMinRvol = 0
	acts = decide(off, []Quote{setup(0.73)}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 || !acts[0].AIEarly {
		t.Fatalf("при AIEarlyMinRvol=0 требование объёма снято полностью, получили %+v", acts)
	}
	// Обычный вход (не ai-early) при том же RVOL — блок общим гейтом 0.9.
	plain := cfg
	plain.AIEarlyEntry = 0
	plainQ := setup(0.73)
	plainQ.AIStrongBuy = false
	plainQ.Regime = "тренд"
	if acts := decide(plain, []Quote{plainQ}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("обычный вход при RVOL 0.73 < 0.9 должен блокироваться, получили %+v", acts)
	}
}

// TestDecideAIEarlyNoAddOns — докупки через ai-early запрещены: байпас гейтов
// действует только на НОВЫЙ вход (held == 0). В существующую позицию (VSEH 01.10:
// докупка через ai-early в боковике при RVOL 0.73, срезанная ребалансом через
// минуту) обычные гейты применяются — в боковике докупка блокируется.
func TestDecideAIEarlyNoAddOns(t *testing.T) {
	const ai = strategy.AIStrategyName
	setup := func() Quote {
		q := mkQuote("VSEH", 70.85, 0, 0, strategy.Buy)
		q.Regime = "боковик"
		q.Strategy = ai
		q.AIStrongBuy = true
		q.RVOL = 1.2 // объём есть — проверяем именно запрет докупок, не RVOL-гейт
		q.StratsMap = map[string]float64{ai: 1.0, strategy.AIProgName: 0.9, "композит": 0.1}
		return q
	}
	cfg := EngineConfig{MaxShare: 0.2, AvoidSideways: true, AIEarlyEntry: 0.5}

	// Новый вход (held == 0) — ai-early байпасит боковик, вход открывается.
	acts := decide(cfg, []Quote{setup()}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 || !acts[0].AIEarly {
		t.Fatalf("новый вход через ai-early должен открываться в боковике, получили %+v", acts)
	}
	// Докупка (held > 0) — байпас выключен: боковик-запрет режет её как обычный вход.
	if acts := decide(cfg, []Quote{setup()}, map[string]int{"VSEH": 978}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("докупка через ai-early должна быть заблокирована гейтами (боковик), получили %+v", acts)
	}
}

// TestDecideAIEarlyKeepsHardGates — жёсткие защиты НЕ снимаются ранним входом по ИИ:
// композит-гейт (вход против явно медвежьего технофона — SBER/SMLT 28–30.09) и
// страж «пика» (покупка вершины разогретого имнульса).
func TestDecideAIEarlyKeepsHardGates(t *testing.T) {
	const ai = strategy.AIStrategyName
	early := EngineConfig{MaxShare: 0.2, CompositeGate: 0.15, PeakPct: 0.12, AIEarlyEntry: 0.5}

	// Медвежий техкомпозит −0.42 ≤ −0.15 → блок даже при сильном BUY ИИ.
	q := mkQuote("SMLT", 250, 0, 0, strategy.Buy)
	q.Strategy = ai
	q.AIStrongBuy = true
	q.StratsMap = map[string]float64{ai: 1.0, "композит": -0.42}
	if acts := decide(early, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("ранний вход не должен обходить композит-гейт, получили %+v", acts)
	}
	// Свежий имнульс +13% ≥ порога 12% → блок (покупка вершины).
	q2 := mkQuote("SBER", 276.18, 0, 0, strategy.Buy)
	q2.Strategy = ai
	q2.AIStrongBuy = true
	q2.DropPct = 13
	if acts := decide(early, []Quote{q2}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("ранний вход не должен обходить страж пика, получили %+v", acts)
	}
}

// TestDecideAIEarlyEntryMorningGate — ранний вход по ИИ собирает обычные мягкие гейты,
// но УТРЕННИЙ ГЕЙТ не обходит (07.10.2026, RAGR 10:03:20 — ai-early «сухим» контрагентом
// в первые минуты, −192 ₽): до 10:00+N не входит ничто, после окна ai-early работает,
// проверки качества бумаги (копеечные бумаги) остаются заблокированы, на обычные
// стратегии гейт действует как раньше.
func TestDecideAIEarlyEntryMorningGate(t *testing.T) {
	const ai = strategy.AIStrategyName
	early := EngineConfig{MaxShare: 0.2, NoEntryFirstMin: 60, AIEarlyEntry: 0.5}
	morning := time.Date(2026, 10, 1, 10, 57, 0, 0, mskZone)
	after := time.Date(2026, 10, 1, 11, 5, 0, 0, mskZone)
	aiQuote := func(price float64) Quote {
		q := mkQuote("SBER", price, 0, 0, strategy.Buy)
		q.Strategy = ai
		q.AIStrongBuy = true
		return q
	}
	// Утренний гейт блокирует И ai-early (решение 07.10.2026: RAGR 10:03:20, −192 ₽).
	if acts := decide(early, []Quote{aiQuote(100)}, map[string]int{}, 10000, 10000, constLot(""), nil, morning, nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("утренний гейт должен блокировать и ранний вход по ИИ, получили %d", len(acts))
	}
	// После окна ai-early работает (SBER 01.10 10:57 при гейте 5 минут — вне окна).
	short := early
	short.NoEntryFirstMin = 5
	if acts := decide(short, []Quote{aiQuote(100)}, map[string]int{}, 10000, 10000, constLot(""), nil, morning, nil, nil, 0, nil, nil, nil); len(acts) != 1 || !acts[0].AIEarly {
		t.Fatalf("после утреннего окна ранний вход по ИИ должен работать, получили %+v", acts)
	}
	// Обычная (не ИИ) стратегия в то же время блокируется как раньше.
	q2 := mkQuote("GAZP", 200, 0, 0, strategy.Buy)
	if acts := decide(short, []Quote{q2}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Date(2026, 10, 1, 10, 2, 0, 0, mskZone), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("утренний гейт должен блокировать обычный вход, получили %+v", acts)
	}
	// Копеечная бумага при раннем входе по-прежнему заблокирована (MinEntryPrice).
	cheapCfg := early
	cheapCfg.MinEntryPrice = 1.0
	if acts := decide(cheapCfg, []Quote{aiQuote(0.5)}, map[string]int{}, 10000, 10000, constLot(""), nil, after, nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("ранний вход не должен обходить минимальную цену бумаги, получили %+v", acts)
	}
}

func TestDecideHotKnifeBlocksRagingLong(t *testing.T) {
	// «Разогретый нож»: лонг в волатильной бумаге с огромным RVOL сразу после свежего
	// падения (пример ROSN 22.09: RVOL 5.7, vol 17%, −1.1% → ещё −1.7%) — блокируем.
	cfg := EngineConfig{MaxShare: 0.2, HotKnifeRvol: 3.0, HotKnifeDropPct: 1.0, HotKnifeVolPct: 10.0}
	q := mkQuote("ROSN", 100, 0, 0, strategy.Buy)
	q.RVOL = 5.7
	q.Volatility = 17
	q.Regime = "волатильность"
	q.DropPct = -1.1
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("«разогретый нож» должен блокировать лонг, получили %+v", acts)
	}
	// RVOL ниже порога — защита не вступает, лонг разрешён.
	calm := mkQuote("ROSN", 100, 0, 0, strategy.Buy)
	calm.RVOL = 2.0
	calm.Volatility = 17
	calm.Regime = "волатильность"
	calm.DropPct = -1.1
	if acts := decide(cfg, []Quote{calm}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("без высокого RVOL защита не должна блокировать, получили %d", len(acts))
	}
	// HotKnifeRvol=0 — фильтр выключен.
	off := EngineConfig{MaxShare: 0.2} // HotKnifeRvol=0
	qq := mkQuote("ROSN", 100, 0, 0, strategy.Buy)
	qq.RVOL = 5.7
	qq.Volatility = 17
	qq.Regime = "волатильность"
	qq.DropPct = -1.1
	if acts := decide(off, []Quote{qq}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("при HotKnifeRvol=0 защита не применяется, получили %d", len(acts))
	}
	// Зеркало для шорта: не шортиро разогретый РОСТ.
	scfg := EngineConfig{MaxShare: 0.2, HotKnifeRvol: 3.0, HotKnifeDropPct: 1.0, HotKnifeVolPct: 10.0, Short: true}
	sq := mkQuote("GAZP", 200, 0, 0, strategy.Sell)
	sq.Score = -0.5
	sq.RVOL = 5.7
	sq.Volatility = 17
	sq.Regime = "волатильность"
	sq.DropPct = 1.1 // свежий резкий РОСТ
	if acts := decide(scfg, []Quote{sq}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("«разогретый нож» должен блокировать шорт, получили %+v", acts)
	}
}

func TestNoReBuyWhenHeld(t *testing.T) {
	cfg := EngineConfig{MaxShare: 0.2}
	quotes := []Quote{mkQuote("SBER", 100, 0, 0, strategy.Buy)}
	// Позиция уже открыта (5 шт по 100 = 500 ₽). Новое поведение — ДОКУПКА: лимит на бумагу
	// 20% от депозита (2000 ₽) минус вложенные 500 ₽ = 1500 ₽ → 15 шт (лот 1). Проверяем,
	// что докупка формируется, а не игнорируется (как было раньше: «уже в портфеле»).
	acts := decide(cfg, quotes, map[string]int{"SBER": 5}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) == 0 {
		t.Fatal("докупка существующей позиции должна формироваться")
	}
	if !acts[0].IsBuy || acts[0].Shares <= 0 {
		t.Fatalf("ожидали BUY-докупку бóльшего нуля, получили %+v", acts)
	}
}
func TestDecideSellOnlyWhenHeld(t *testing.T) {
	cfg := EngineConfig{MaxShare: 0.2}
	q := mkQuote("SBER", 100, 0, 0, strategy.Sell)
	q.Score = -0.5
	// нет позиции → ничего не продаём
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("без позиции не продаём, получили %+v", acts)
	}
	// есть позиция → продаём всю
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": 3}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 || acts[0].IsBuy || acts[0].Shares != 3 {
		t.Fatalf("ожидали продажу 3 шт, получили %+v", acts)
	}
}
func TestDecideStopLoss(t *testing.T) {
	cfg := EngineConfig{MaxShare: 0.2}
	// сигнал Buy, но цена пробила стоп → всё равно продаём (защита).
	q := mkQuote("SBER", 90, 95, 0, strategy.Buy)
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": 7}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 || acts[0].IsBuy || acts[0].Shares != 7 {
		t.Fatalf("стоп-лосс должен продать всю позицию, получили %+v", acts)
	}
}
func TestDecideTakeProfit(t *testing.T) {
	cfg := EngineConfig{MaxShare: 0.2, TakeProfit: true}
	q := mkQuote("SBER", 130, 90, 120, strategy.Hold)
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": 4}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 || acts[0].IsBuy || acts[0].Shares != 4 {
		t.Fatalf("тейк-профит должен продать позицию, получили %+v", acts)
	}
}
func TestDecideManageWinnersHoldsAboveTarget(t *testing.T) {
	// При «контроле прибыли» достижение тейка НЕ продаёт: позиция берётся на контроль
	// и пик запоминается, даже если пришёл сигнал продажи.
	cfg := EngineConfig{TakeProfit: true, ManageWinners: true}
	q := mkQuote("SBER", 130, 90, 120, strategy.Sell)
	wp := map[string]float64{}
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": 4}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, wp, nil, nil)
	if len(acts) != 0 {
		t.Fatalf("на тейке с контролем прибыли не продаём, получили %+v", acts)
	}
	if wp["SBER"] != 130 {
		t.Fatalf("ожидали пик 130 на контроле, получили %v", wp["SBER"])
	}
}
func TestDecideManageWinnersIgnoresSellSignalWhileGrowing(t *testing.T) {
	cfg := EngineConfig{TakeProfit: true, ManageWinners: true, ManageWinPct: 0.02}
	// Позиция уже на контроле (пик 130), цена растёт до 135 → держим, игнорируем Sell.
	q := mkQuote("SBER", 135, 90, 120, strategy.Sell)
	wp := map[string]float64{"SBER": 130}
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": 4}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, wp, nil, nil)
	if len(acts) != 0 {
		t.Fatalf("растущую позицию на контроле не продаём по сигналу, получили %+v", acts)
	}
	if wp["SBER"] != 135 {
		t.Fatalf("пик должен подняться до 135, получили %v", wp["SBER"])
	}
}
func TestDecideManageWinnersSellsOnPullback(t *testing.T) {
	cfg := EngineConfig{TakeProfit: true, ManageWinners: true, ManageWinPct: 0.02}
	// Пик 130, цена откатилась до 125 (ниже 130*0.98=127.4) → рост завершён, продаём.
	q := mkQuote("SBER", 125, 90, 120, strategy.Hold)
	wp := map[string]float64{"SBER": 130}
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": 4}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, wp, nil, nil)
	if len(acts) != 1 || acts[0].IsBuy || acts[0].Shares != 4 {
		t.Fatalf("при завершении роста нужно продать 4 шт, получили %+v", acts)
	}
	if len(wp) != 0 {
		t.Fatalf("контроль должен сброситься после выхода, получили %v", wp)
	}
}

// «Контроль прибыли» не должен продавать в УБЫТОК по откату от пика: если откат уже
// свалил цену ниже средней входа (avgp) — это провал, а не завершение роста. Контроль
// снимается без продажи, и позиция передаётся обычной механике (стоп/ранний выход/сигнал).
// Лечит случай 30.09: SMLT — пик от входа всего +0.33% при допустимом откате 0.9%, из-за
// чего трейлинг по пику закрывал позицию ниже цены покупки.
func TestDecideManageWinnersDoesNotSellBelowEntryOnPullback(t *testing.T) {
	cfg := EngineConfig{TakeProfit: true, ManageWinners: true, ManageWinPct: 0.02}
	// Вход (avgp) 120, пик 130, цена откатилась до 118 — ниже и порога отката (130*0.98=127.4),
	// и цены входа (120): по-старому контроль продал бы в убыток.
	q := mkQuote("SBER", 118, 90, 999, strategy.Hold)
	wp := map[string]float64{"SBER": 130}
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": 4}, 10000, 10000,
		constLot(""), nil, time.Now(), map[string]float64{"SBER": 120}, nil, 0, wp, nil, nil)
	if len(acts) != 0 {
		t.Fatalf("при откате ниже входа контроль не должен продавать в убыток, получили %+v", acts)
	}
	if len(wp) != 0 {
		t.Fatalf("контроль должен сняться (позиция передаётся стопу/сигналу), получили %v", wp)
	}
}

func TestDecideManageWinnersReleasesLossWithinConfiguredTrail(t *testing.T) {
	for _, tc := range []struct {
		name        string
		held        int
		price, peak float64
	}{
		{"long", 30, 164.17, 164.73},
		{"short", -30, 164.63, 164.07},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := EngineConfig{Short: true, TakeProfit: true, ManageWinners: true, ManageWinPct: .009}
			quote := mkQuote("MOEX", tc.price, 160, 170, strategy.Hold)
			peak := map[string]float64{"MOEX": tc.peak}
			actions := decide(cfg, []Quote{quote}, map[string]int{"MOEX": tc.held}, 100000, 100000,
				constLot(""), nil, time.Now(), map[string]float64{"MOEX": 164.40}, nil, 1.003, peak, nil, nil)
			if _, stillTrusted := peak["MOEX"]; stillTrusted || len(actions) != 0 {
				t.Fatalf("a losing position should return to ordinary exit rules: peak=%v actions=%+v", peak, actions)
			}
		})
	}
}

// Реверс-байпас «против-ножа» гейтов НЕ действует на входы по «ИИ-модулю»:
// у ИИ-входов собственные усиленные фильтры (ai-min-composite/ai-min-rvol) и
// собственный ранний режим (ai-early с полом RVOL). Раньше revL включал ЛЮБОЙ
// положительный балл «ИИ-прогноза» (прогноз видит рост — обычное состояние) и
// снимал гейты у ИИ-входов: MDMG 02.10 — вход «ИИ-модуля» BUY 100% при композите
// −0.09 и RVOL 0.72 прошёл мимо ai-min-composite и ai-early-min-rvol 0.8.
func TestDecideReversalBypassSkipsAIStrategy(t *testing.T) {
	mk := func(winner string, strong bool) Quote {
		q := mkQuote("MDMG", 100, 0, 0, strategy.Buy)
		q.Score = 0.6
		q.Indicators = make([]float64, 14)
		q.StratsMap = map[string]float64{
			"композит":              -0.09, // слабо-медвежий фон
			strategy.AIStrategyName: 1.0,   // ИИ-модуль BUY (сила = уверенность)
			strategy.AIProgName:     0.29,  // прогноз видит рост — раньше включал реверс-байпас
		}
		q.AIStrongBuy = strong
		q.RVOL = 0.72 // «сухой» вход: ниже RVOLMin 0.9 и ai-early-min-rvol 0.8
		q.Strategy = strategy.AIStrategyName
		if !strong {
			q.Strategy = winner
		}
		return q
	}
	cfg := EngineConfig{MaxShare: 0.2, RVOLMin: 0.9, RevMinRvol: 0.5,
		AIMinComposite: 0.1, AIEarlyEntry: 0.5, AIEarlyMinRvol: 0.8, MinEntryScore: 0.5,
		CompositeGate: 0.15}
	// ИИ-вход без сильного BUY (не ai-early): ai-min-composite −0.09 < 0.1 блокирует —
	// revL-байпас больше не снимает ИИ-фильтры.
	if acts := decide(cfg, []Quote{mk(strategy.AIStrategyName, false)}, map[string]int{}, 10000, 10000,
		constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("ИИ-вход при композите −0.09 и RVOL 0.72 должен блокироваться (реверс-байпас не для ИИ-модуля), получили %+v", acts)
	}
	// Точный кейс MDMG: ai-early (сильный BUY 100%) при RVOL 0.72 < ai-early-min-rvol 0.8 —
	// «сухой» ранний вход блокируется полом объёма независимо от revL.
	if acts := decide(cfg, []Quote{mk(strategy.AIStrategyName, true)}, map[string]int{}, 10000, 10000,
		constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("ai-early при RVOL 0.72 < 0.8 должен блокироваться полом объёма, получили %+v", acts)
	}
	// Реверс-вход по «ИИ-прогноз» — байпас работает: RVOL-гейт снят реверсом,
	// рев-минимум 0.72 ≥ 0.5 пройден.
	q := mk(strategy.AIProgName, false)
	q.Strategy = strategy.AIProgName
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000,
		constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("реверс-вход по «ИИ-прогноз» должен пройти, получили %+v", acts)
	}
}

// Динамический допуск контроля прибыли: не отдавать назад больше ПОЛОВИНЫ пика над
// входом. Раньше пик меньше manage-win-pct не фиксировался никогда: триггер отката
// (пик×(1−допуск)) всегда лежал ниже входа, контроль снимался без продажи, и позиция
// доезжала до реза в ноль (SVCB 01.10: пик +0.42%, откат −0.74% < допуска 0.8%).
func TestDecideManageWinnersCapsTrailByProfit(t *testing.T) {
	cfg := EngineConfig{TakeProfit: true, ManageWinners: true, ManageWinPct: 0.008}
	// Пик 100.4 (+0.4% над входом 100) → допуск 0.2% → порог 100.4*0.998=100.199.
	// Цена 100.1 ниже порога и выше входа → фиксируем +0.1% (по-старому держали бы:
	// порог 0.8% = 99.597 не пробит).
	q := mkQuote("SBER", 100.1, 90, 120, strategy.Hold)
	wp := map[string]float64{"SBER": 100.4}
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": 4}, 10000, 10000,
		constLot(""), nil, time.Now(), map[string]float64{"SBER": 100}, nil, 0, wp, nil, nil)
	if len(acts) != 1 || acts[0].IsBuy {
		t.Fatalf("половина пика +0.4%% должна фиксироваться при откате к 100.1, получили %+v", acts)
	}
	if len(wp) != 0 {
		t.Fatalf("контроль должен сброситься после выхода, получили %v", wp)
	}

	// Микропик +0.3%: половина (0.15%) ниже анти-churn пола 0.2% — допуск не режем,
	// колебание в пределах 0.8% держим (защита от однотикового churn).
	q2 := mkQuote("SBER", 100.05, 90, 120, strategy.Hold)
	wp2 := map[string]float64{"SBER": 100.3}
	acts2 := decide(cfg, []Quote{q2}, map[string]int{"SBER": 4}, 10000, 10000,
		constLot(""), nil, time.Now(), map[string]float64{"SBER": 100}, nil, 0, wp2, nil, nil)
	if len(acts2) != 0 || wp2["SBER"] != 100.3 {
		t.Fatalf("микропик +0.3%% держим как прежде, получили %+v, пик %v", acts2, wp2["SBER"])
	}

	// Крупный пик +2%: половина (1%) больше manage-win-pct — поведение прежнее.
	q3 := mkQuote("SBER", 101.5, 90, 120, strategy.Hold)
	wp3 := map[string]float64{"SBER": 102}
	acts3 := decide(cfg, []Quote{q3}, map[string]int{"SBER": 4}, 10000, 10000,
		constLot(""), nil, time.Now(), map[string]float64{"SBER": 100}, nil, 0, wp3, nil, nil)
	if len(acts3) != 0 {
		t.Fatalf("крупный пик — прежний допуск 0.8%%: держим, получили %+v", acts3)
	}
}

// Зеркало для шорта: отскок от дна не должен съедать больше половины накопленной
// прибыли — мелкое «дно» фиксируется раньше, крупное — как прежде.
func TestDecideManageWinnersShortCapsTrailByProfit(t *testing.T) {
	cfg := EngineConfig{Short: true, TakeProfit: true, ManageWinners: true, ManageWinPct: 0.008}
	// Дно 99.6 (−0.4% под входом 100) → допуск 0.2% → порог 99.6*1.002=99.799.
	// Цена 99.9 выше порога (но ниже входа — шорт в плюсе) → покрываем.
	q := mkQuote("SBER", 99.9, 90, 120, strategy.Buy)
	wp := map[string]float64{"SBER": 99.6}
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": -4}, 10000, 10000,
		constLot(""), nil, time.Now(), map[string]float64{"SBER": 100}, nil, 0, wp, nil, nil)
	if len(acts) != 1 || !acts[0].IsBuy || acts[0].Shares != 4 {
		t.Fatalf("половина плюса шорта −0.4%% должна фиксироваться при отскоке к 99.9, получили %+v", acts)
	}
	if len(wp) != 0 {
		t.Fatalf("контроль шорта должен сброситься, получили %v", wp)
	}

	// Крупное дно −2%: половина (1%) больше manage-win-pct — поведение прежнее.
	q2 := mkQuote("SBER", 98.5, 90, 120, strategy.Buy)
	wp2 := map[string]float64{"SBER": 98}
	acts2 := decide(cfg, []Quote{q2}, map[string]int{"SBER": -4}, 10000, 10000,
		constLot(""), nil, time.Now(), map[string]float64{"SBER": 100}, nil, 0, wp2, nil, nil)
	if len(acts2) != 0 {
		t.Fatalf("крупный плюс шорта — прежний допуск: держим, получили %+v", acts2)
	}
}

func TestDecideManageWinnersDefaultTrailUsesVolatility(t *testing.T) {
	cfg := EngineConfig{TakeProfit: true, ManageWinners: true} // ManageWinPct=0 → 2×волатильности
	q := mkQuote("SBER", 97, 90, 90, strategy.Hold)
	q.Volatility = 1.0 // 1% → трейл 2% → порог 100*0.98=98; цена 97 пробила → выход
	wp := map[string]float64{"SBER": 100}
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": 4}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, wp, nil, nil)
	if len(acts) != 1 || acts[0].IsBuy || acts[0].Shares != 4 {
		t.Fatalf("откат по умолчан. волатильности должен продать, получили %+v", acts)
	}
}
func TestDecideManageWinnersShort(t *testing.T) {
	cfg := EngineConfig{Short: true, TakeProfit: true, ManageWinners: true, ManageWinPct: 0.02}
	// Шорт на контроле (дно 60), цена отскочила до 65 (выше 60*1.02=61.2) → падение
	// завершено, покрываем 4 шт.
	q := mkQuote("SBER", 65, 70, 0, strategy.Buy)
	wp := map[string]float64{"SBER": 60}
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": -4}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, wp, nil, nil)
	if len(acts) != 1 || !acts[0].IsBuy || acts[0].Shares != 4 {
		t.Fatalf("при завершении падения шорта нужно покрыть 4 шт, получили %+v", acts)
	}
	if len(wp) != 0 {
		t.Fatalf("контроль шорта должен сброситься, получили %v", wp)
	}
}
func TestDecideProfitLockActivatesAfterEveningHour(t *testing.T) {
	// «Прибыль-фиксатор»: вечером (≥ ProfitLockAfterHour, МСК) прибыльная позиция,
	// даже БЕЗ достигнутого тейк-профита, берётся на контроль по скользящему пику.
	cfg := EngineConfig{TakeProfit: true, ManageWinners: true, ManageWinPct: 0.02,
		ProfitLockAfterHour: 19}
	// Тейк-профит котировки далеко (999) — обычный контроль не сработает; сработает
	// только вечерний прибыль-фиксатор при цене 130 > среднего входа 120 → в прибыли.
	q := mkQuote("SBER", 130, 90, 999, strategy.Hold)
	wp := map[string]float64{}
	now := time.Date(2026, 9, 29, 20, 0, 0, 0, time.FixedZone("MSK", 3*60*60))
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": 4}, 10000, 10000,
		constLot(""), nil, now, map[string]float64{"SBER": 120}, nil, 0, wp, nil, nil)
	if len(acts) != 0 {
		t.Fatalf("на активации контроля вечером не продаём, получили %+v", acts)
	}
	if wp["SBER"] != 130 {
		t.Fatalf("ожидали пик 130 на вечернем контроле, получили %v", wp["SBER"])
	}
}
func TestDecideProfitLockInactiveBeforeHour(t *testing.T) {
	// Днём (раньше ProfitLockAfterHour) контроль не включается: пик не сеется.
	cfg := EngineConfig{TakeProfit: true, ManageWinners: true, ManageWinPct: 0.02,
		ProfitLockAfterHour: 19}
	// Тейк далеко (999): даже прибыльная позиция не берётся на контроль до вечернего часа.
	q := mkQuote("SBER", 130, 90, 999, strategy.Hold)
	wp := map[string]float64{}
	now := time.Date(2026, 9, 29, 14, 0, 0, 0, time.FixedZone("MSK", 3*60*60))
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": 4}, 10000, 10000,
		constLot(""), nil, now, map[string]float64{"SBER": 120}, nil, 0, wp, nil, nil)
	if len(acts) != 0 {
		t.Fatalf("днём не должно быть действий, получили %+v", acts)
	}
	if len(wp) != 0 {
		t.Fatalf("до вечернего часа контроль не должен включаться, получили %v", wp)
	}
}
func TestDecideProfitLockSellsOnEveningPullback(t *testing.T) {
	// После вечернего включения контроля откат от пика фиксирует прибыль.
	cfg := EngineConfig{TakeProfit: true, ManageWinners: true, ManageWinPct: 0.02,
		ProfitLockAfterHour: 19}
	q := mkQuote("SBER", 125, 90, 120, strategy.Hold) // откат 130→125 ниже 130*0.98=127.4
	wp := map[string]float64{"SBER": 130}             // вечерний пик уже зафиксирован
	now := time.Date(2026, 9, 29, 21, 0, 0, 0, time.FixedZone("MSK", 3*60*60))
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": 4}, 10000, 10000,
		constLot(""), nil, now, map[string]float64{"SBER": 120}, nil, 0, wp, nil, nil)
	if len(acts) != 1 || acts[0].IsBuy || acts[0].Shares != 4 {
		t.Fatalf("при вечернем откате должны продать 4 шт, получили %+v", acts)
	}
	if len(wp) != 0 {
		t.Fatalf("контроль должен сброситься после вечернего выхода, получили %v", wp)
	}
}
func TestDecideKnifeBlocksFallingLong(t *testing.T) {
	// Свежее резкое падение (имнульс −5% < порога 2%) → лонг не открываем («нож»).
	cfg := EngineConfig{MaxShare: 0.2, KnifePct: 0.02}
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.DropPct = -5
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("резкое падение должно заблокировать лонг, получили %+v", acts)
	}
}
func TestDecideKnifeAllowsSteadyLong(t *testing.T) {
	// Умеренный имнульс (−0.5% < порога 2%) — падающий нож не засчитан, покупаем.
	cfg := EngineConfig{MaxShare: 0.2, KnifePct: 0.02}
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.DropPct = -0.5
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("умеренное падение не должно блокировать покупку, получили %+v", acts)
	}
}
func TestDecideKnifeDisabled(t *testing.T) {
	// Порог 0 → страж выключен: даже при резком падении покупаем как раньше.
	cfg := EngineConfig{MaxShare: 0.2} // KnifePct=0
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.DropPct = -5
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("при KnifePct=0 фильтр не применяется, получили %+v", acts)
	}
}
func TestDecideKnifeShortBlocksRising(t *testing.T) {
	// Резкий рост (имнульс +5% > порога 2%) → шорт не открываем.
	cfg := EngineConfig{MaxShare: 0.2, Short: true, KnifePct: 0.02}
	q := mkQuote("SBER", 200, 0, 0, strategy.Sell)
	q.Score = -0.5 // шорт открывается по отрицательному баллу
	q.DropPct = 5
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("резкий рост должен заблокировать шорт, получили %+v", acts)
	}
}

// «Пик»-страж (зеркало ножа для лонга): не покупаем вершину резкого РОСТА.
func TestDecidePeakBlocksRisingLong(t *testing.T) {
	// Свежий резкий рост (имнульс +5% > порога 3%) → лонг не открываем («покупка вершины»).
	cfg := EngineConfig{MaxShare: 0.2, PeakPct: 0.03}
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.DropPct = 5
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("резкий рост должен заблокировать лонг (вершина), получили %+v", acts)
	}
}
func TestDecidePeakAllowsSteadyLong(t *testing.T) {
	// Умеренный рост (+0.5% < порога 3%) — не вершина, покупаем.
	cfg := EngineConfig{MaxShare: 0.2, PeakPct: 0.03}
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.DropPct = 0.5
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("умеренный рост не должен блокировать покупку, получили %+v", acts)
	}
}
func TestDecidePeakDisabled(t *testing.T) {
	// Порог 0 → страж выключен: даже при резком росте покупаем как раньше.
	cfg := EngineConfig{MaxShare: 0.2} // PeakPct=0
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.DropPct = 5
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("при PeakPct=0 фильтр не применяется, получили %+v", acts)
	}
}

// Кап волатильности: блок при волатильности выше порога (q.Volatility — уже в %).
func TestDecideMaxVolBlocksHotTicker(t *testing.T) {
	// Волатильность 30% > порога 0.2 (20%) → не входим во «взвинченный» тикер.
	cfg := EngineConfig{MaxShare: 0.2, MaxVol: 0.2}
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.Volatility = 30 // percentage
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("волатильность выше порога должна заблокировать лонг, получили %+v", acts)
	}
}
func TestDecideMaxVolAllowsCalm(t *testing.T) {
	// Волатильность 10% < порога 20% — входим.
	cfg := EngineConfig{MaxShare: 0.2, MaxVol: 0.2}
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.Volatility = 10
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("волатильность ниже порога не должна блокировать, получили %+v", acts)
	}
}
func TestDecideCooldownBlocksRebuy(t *testing.T) {
	cfg := EngineConfig{MaxShare: 0.2, Cooldown: 10 * time.Minute}
	quotes := []Quote{mkQuote("SBER", 100, 0, 0, strategy.Buy)}
	last := map[string]time.Time{"SBER": time.Now().Add(-1 * time.Minute)}
	if acts := decide(cfg, quotes, map[string]int{}, 10000, 10000, constLot(""), last, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("cooldown должен заблокировать повторную покупку, получили %+v", acts)
	}
	// если cooldown истёк — покупаем
	last = map[string]time.Time{"SBER": time.Now().Add(-20 * time.Minute)}
	if acts := decide(cfg, quotes, map[string]int{}, 10000, 10000, constLot(""), last, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("после cooldown покупка должна пройти, получили %+v", acts)
	}
}
func TestDecideSkipsQuotesWithError(t *testing.T) {
	cfg := EngineConfig{MaxShare: 0.2}
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.Error = "нет данных"
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("котировка с ошибкой не торгуется, получили %+v", acts)
	}
}

// fakeBroker — минимальный брокер для тестов ручного режима движка.

func TestDecideBuyFromRawSignal(t *testing.T) {
	q := Quote{Ticker: "SBER", Price: 100, Raw: strategy.Buy, Score: 0.8, BuyLimit: 99.5}
	cfg := EngineConfig{MaxShare: 0.2}
	acts := decide(cfg, []Quote{q}, map[string]int{}, 10_000, 10_000, func(string) int { return 1 }, nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 || !acts[0].IsBuy || acts[0].Ticker != "SBER" {
		t.Fatalf("ожидали авто-заявку на покупку по Raw-сигналу, получили %+v", acts)
	}
	// Без сигнала (ни Raw, ни Signal) покупка не создаётся.
	noSig := Quote{Ticker: "GAZP", Price: 100, Score: 0.8, BuyLimit: 99.5}
	if acts2 := decide(cfg, []Quote{noSig}, map[string]int{}, 10_000, 10_000, func(string) int { return 1 }, nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts2) != 0 {
		t.Fatalf("без сигнала покупка не должна создаваться, получили %+v", acts2)
	}
}

// lotBroker — брокер с лотом 10 для проверки кратности количества в applyRiskToBuy.

func TestDecideOpensShort(t *testing.T) {
	q := mkSellQuote("SBER", 100)
	q.TrendDown = true
	cfg := EngineConfig{Short: true, Leverage: 1}
	acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 {
		t.Fatalf("ожидали открытие шорта, получили %d действий", len(acts))
	}
	a := acts[0]
	if a.IsBuy || !a.Short {
		t.Fatalf("ожидали шорт (IsBuy=false, Short=true), получили %+v", a)
	}
	if a.Shares <= 0 {
		t.Fatalf("шорт должен иметь положительный размер, получили %d", a.Shares)
	}
}

// TestDecideShortDisabled — при выключенных шортах рекомендация продажи без позиции
// не превращается в действие.

func TestDecideShortDisabled(t *testing.T) {
	q := mkSellQuote("GAZP", 200)
	q.TrendDown = true
	cfg := EngineConfig{Short: false, Leverage: 1}
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("шорты выключены — действий быть не должно, got %+v", acts)
	}
}

// TestDecideNoShortWhenHeld — при наличии позиции рекомендация продажи только продаёт
// имеющееся, новый шорт не открывается.

func TestDecideNoShortWhenHeld(t *testing.T) {
	q := mkSellQuote("SBER", 100)
	cfg := EngineConfig{Short: true}
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": 5}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 {
		t.Fatalf("ожидали продажу 5 шт из наличия, получили %d", len(acts))
	}
	if acts[0].IsBuy || acts[0].Short {
		t.Fatalf("продажа наличия — не шорт, got %+v", acts[0])
	}
}

// TestDecideShortCoverOnBuy — при короткой позиции (held<0) сигнал покупки должен
// породить покрытие (покупку) всего объёма шорта.

func TestDecideShortCoverOnBuy(t *testing.T) {
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.Score = 0.5
	cfg := EngineConfig{Short: true}
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": -7}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 {
		t.Fatalf("ожидали покрытие шорта, получили %d", len(acts))
	}
	a := acts[0]
	if !a.IsBuy || a.Shares != 7 {
		t.Fatalf("ожидали покупку 7 шт (покрытие), got %+v", a)
	}
}

// TestDecideShortStopLoss — при росте цены выше стопа шорта (ShortStop) короткая
// позиция покрывается (стоп-лосс шорта инвертирован: срабатывает при росте).

func TestDecideShortStopLoss(t *testing.T) {
	q := mkQuote("SBER", 105, 0, 0, strategy.Hold) // сигнал нейтральный
	q.ShortStop = 104                              // цена 105 ≥ стоп 104 → стоп шорта
	q.Score = 0
	cfg := EngineConfig{Short: true}
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": -5}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 {
		t.Fatalf("ожидали срабатывание стоп-лосса шорта, получили %d", len(acts))
	}
	if !acts[0].IsBuy || acts[0].Shares != 5 {
		t.Fatalf("стоп шорта = покрытие 5 шт, got %+v", acts[0])
	}
}

// TestDecideExistingShortStopWithoutShortFlag проверяет, что отключение шортов
// запрещает только новые входы: существующий шорт продолжает защищаться стопом.
func TestDecideExistingShortStopWithoutShortFlag(t *testing.T) {
	q := mkQuote("SBER", 105, 0, 0, strategy.Hold)
	q.ShortStop = 104
	q.Score = 0
	cfg := EngineConfig{Short: false}
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": -5}, 10_000, 10_000,
		constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 {
		t.Fatalf("существующий шорт должен покрываться по стопу, got %+v", acts)
	}
	if !acts[0].IsBuy || acts[0].Shares != 5 {
		t.Fatalf("ожидали покрытие 5 шт, got %+v", acts[0])
	}
}

// TestDecideShortNoOpenWhenUptrend — шорт не открывается, если тренд не нисходящий.

func TestDecideShortNoOpenWhenUptrend(t *testing.T) {
	q := mkSellQuote("SBER", 100)
	q.TrendDown = false // тренд вверх — шорт запрещён фильтром
	cfg := EngineConfig{Short: true, TrendBars: 100}
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("при нисходящего тренде шорт не открывается, got %+v", acts)
	}
}

// TestLivePriceLiftFill — живая котировка L1 «дотаскивает» лимитную цену до
// лучшей биржевой, если расчётный прогноз не пересекает спред; не трогает цену,
// если котировка недоступна/рыночная заявка/уже выгоднее.

func TestDecideExitBandLong(t *testing.T) {
	hurl := 1.001
	mk := func(price float64) Quote {
		return Quote{Ticker: "SBER", Price: price, Score: 0.5, Raw: strategy.Sell,
			Signal: strategy.Sell, StopLoss: 0, BuyLimit: price * 0.995, SellLimit: price * 1.005}
	}
	// «Полоса» выхода по разворотному сигналу: [−EarlyExitLoss, +MinExitProfit].
	cfg := EngineConfig{MinExitProfit: 0.01, EarlyExitLoss: 0.01}
	// Убыток превысил порог (−10% < −1%) → ранний выход, не дожидаясь полного стопа.
	acts := decide(cfg, []Quote{mk(90)}, map[string]int{"SBER": 10}, 10000, 10000, constLot(""), nil, time.Now(), map[string]float64{"SBER": 100}, nil, hurl, nil, nil, nil)
	if len(acts) != 1 || acts[0].IsBuy {
		t.Fatalf("убыток сверх EarlyExitLoss должен резаться рано, получили %+v", acts)
	}
	// Малый плюс (+0.5% < MinExitProfit, не убыток) → в мёртвой зоне: победителя не режем.
	if acts := decide(cfg, []Quote{mk(100.5)}, map[string]int{"SBER": 10}, 10000, 10000, constLot(""), nil, time.Now(), map[string]float64{"SBER": 100}, nil, hurl, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("маленький плюс не должен резаться по сигналу, получили %+v", acts)
	}
	// Мелкий убыток (−0.5%) → тоже мёртвая зона: доживаем до стопа.
	if acts := decide(cfg, []Quote{mk(99.5)}, map[string]int{"SBER": 10}, 10000, 10000, constLot(""), nil, time.Now(), map[string]float64{"SBER": 100}, nil, hurl, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("мелкий убыток в мёртвой зоне не должен выводиться, получили %+v", acts)
	}
	// Созревшая победа (+2% ≥ MinExitProfit) → фиксируем по сигналу.
	if acts := decide(cfg, []Quote{mk(102)}, map[string]int{"SBER": 10}, 10000, 10000, constLot(""), nil, time.Now(), map[string]float64{"SBER": 100}, nil, hurl, nil, nil, nil); len(acts) != 1 || acts[0].IsBuy {
		t.Fatalf("прибыль ≥ MinExitProfit должна фиксироваться по сигналу, получили %+v", acts)
	}
	// Полоса выключена (0) — прежнее поведение: выход по любому Sell-сигналу.
	if acts := decide(EngineConfig{}, []Quote{mk(90)}, map[string]int{"SBER": 10}, 10000, 10000, constLot(""), nil, time.Now(), map[string]float64{"SBER": 100}, nil, hurl, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("без полосы убыточный лонг выходит по сигналу, получили %+v", acts)
	}
}
func TestDecideGuardExitProfitStillStops(t *testing.T) {
	// Даже при включённой защите стоп-лосс убыток режет безусловно.
	q := Quote{Ticker: "SBER", Price: 88, Score: 0.5, Raw: strategy.Sell, Signal: strategy.Sell,
		StopLoss: 90, BuyLimit: 90 * 0.995, SellLimit: 91 * 1.005}
	acts := decide(EngineConfig{GuardExitProfit: true}, []Quote{q}, map[string]int{"SBER": 10}, 10000, 10000, constLot(""), nil, time.Now(), map[string]float64{"SBER": 100}, nil, 1.001, nil, nil, nil)
	if len(acts) != 1 || acts[0].IsBuy {
		t.Fatalf("стоп-лосс должен сработать несмотря на защиту, получили %+v", acts)
	}
}
func TestDecideGuardExitProfitShort(t *testing.T) {
	hurl := 1.001
	mk := func(price float64) Quote {
		return Quote{Ticker: "SBER", Price: price, Score: -0.5, Raw: strategy.Buy,
			Signal: strategy.Buy, ShortStop: 0, BuyLimit: price * 0.995, SellLimit: price * 1.005}
	}
	// «Полоса» выхода для шорта зеркальна лонгу.
	cfg := EngineConfig{Short: true, MinExitProfit: 0.01, EarlyExitLoss: 0.01}
	// Шорт в убытке (цена 102: ret = 100/102−1 ≈ −2% < −1%) → раннее покрытие.
	if acts := decide(cfg, []Quote{mk(102)}, map[string]int{"SBER": -10}, 10000, 10000, constLot(""), nil, time.Now(), map[string]float64{"SBER": 100}, nil, hurl, nil, nil, nil); len(acts) != 1 || !acts[0].IsBuy {
		t.Fatalf("убыток шорта сверх порога должен покрываться рано, получили %+v", acts)
	}
	// Шорт в мелком убытке (цена 100.5: ret ≈ −0.5%) → мёртвая зона, держим.
	if acts := decide(cfg, []Quote{mk(100.5)}, map[string]int{"SBER": -10}, 10000, 10000, constLot(""), nil, time.Now(), map[string]float64{"SBER": 100}, nil, hurl, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("мелкий убыток шорта не должен покрываться, получили %+v", acts)
	}
	// Шорт в прибыли (цена 98: ret ≈ +2% ≥ MinExitProfit) → закрытие разрешено.
	if acts := decide(cfg, []Quote{mk(98)}, map[string]int{"SBER": -10}, 10000, 10000, constLot(""), nil, time.Now(), map[string]float64{"SBER": 100}, nil, hurl, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("прибыльный шорт должен закрываться по Buy-сигналу, получили %+v", acts)
	}
}

// ————— Каскадный тейк-профит, выход частями (StockHero TTP) —————
func TestDecideScaleOutPartialThenFull(t *testing.T) {
	cfg := EngineConfig{TakeProfit: true, ScaleOut: true, ScaleFirst: 0.5, MaxShare: 0.2}
	q := Quote{Ticker: "SBER", Price: 102, Score: 0.5, Raw: strategy.Hold, Signal: strategy.Hold,
		StopLoss: 0, TakeProfit: 101, BuyLimit: 100, SellLimit: 104}
	scaled := map[string]bool{}
	// Первый тейк: фиксируем часть (50 из 100) и помечаем масштаб.
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": 100}, 10000, 10000, constLot(""), nil, time.Now(), map[string]float64{"SBER": 100}, scaled, 1.001, nil, nil, nil)
	if len(acts) != 1 || acts[0].IsBuy || acts[0].Shares != 50 {
		t.Fatalf("ожидали частичную продажу 50, получили %+v", acts)
	}
	if !scaled["SBER"] {
		t.Fatalf("первая фиксация должна пометить масштабирование")
	}
	// Повторный цикл (остаток 50, scaled уже true) → полный выход остатка.
	acts = decide(cfg, []Quote{q}, map[string]int{"SBER": 50}, 10000, 10000, constLot(""), nil, time.Now(), map[string]float64{"SBER": 100}, scaled, 1.001, nil, nil, nil)
	if len(acts) != 1 || acts[0].Shares != 50 {
		t.Fatalf("ожидали продажу остатка 50, получили %+v", acts)
	}
}
func TestDecideScaleOutOffSellsAll(t *testing.T) {
	cfg := EngineConfig{TakeProfit: true, ScaleOut: false, MaxShare: 0.2}
	q := Quote{Ticker: "SBER", Price: 102, Score: 0.5, Raw: strategy.Hold, Signal: strategy.Hold,
		StopLoss: 0, TakeProfit: 101, BuyLimit: 100, SellLimit: 104}
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": 100}, 10000, 10000, constLot(""), nil, time.Now(), map[string]float64{"SBER": 100}, nil, 1.001, nil, nil, nil)
	if len(acts) != 1 || acts[0].Shares != 100 {
		t.Fatalf("без ScaleOut тейк продаёт всю позицию, получили %+v", acts)
	}
}

// ————— Старший таймфрейм (MTF, TrendSpider) —————

func TestDecideHTFFilterBlocksEntry(t *testing.T) {
	buy := Quote{Ticker: "SBER", Price: 100, Score: 0.5, Raw: strategy.Buy, Signal: strategy.Buy,
		StopLoss: 0, TakeProfit: 0, BuyLimit: 99.5, SellLimit: 100.5}
	buy.TrendOK = true
	sell := Quote{Ticker: "SBER", Price: 100, Score: -0.5, Raw: strategy.Sell, Signal: strategy.Sell,
		StopLoss: 0, TakeProfit: 0, BuyLimit: 99.5, SellLimit: 100.5}
	sell.TrendDown = true
	cfg := EngineConfig{MaxShare: 0.2, HTFBars: 50, Short: true}
	// Лонг при нисходящем старшем ТФ — заблокирован.
	buyDel := buy
	buyDel.HTFOK = false
	if acts := decide(cfg, []Quote{buyDel}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("при HTFOK=false лонг не должен проходить, получили %+v", acts)
	}
	// Шорт при восходящем старшем ТФ — заблокирован.
	sellDel := sell
	sellDel.HTFDown = false
	if acts := decide(cfg, []Quote{sellDel}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("при HTFDown=false шорт не должен проходить, получили %+v", acts)
	}
	// htfBars==0 → фильтр не влияет, даже если HTFOK=false.
	if acts := decide(EngineConfig{MaxShare: 0.2, Short: true}, []Quote{buyDel}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("при HTFBars==0 фильтр не применять, получили %d", len(acts))
	}
}

// Топ-N ротация (Trade Ideas): при достигнутом лимите одновременных длинных позиций
// новый лонг не открывается.

func TestDecideMaxPositions(t *testing.T) {
	a := mkQuote("A", 100, 0, 0, strategy.Buy)
	b := mkQuote("B", 100, 0, 0, strategy.Buy)
	pos := map[string]int{"A": 5} // уже одна длинная позиция (A)

	// Лимит 1: длинных уже 1 → новый вход B и ДОКУПКА A не предлагаются (слот единственен).
	acts := decide(EngineConfig{MaxShare: 0.2, MaxPositions: 1}, []Quote{a, b}, pos, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 0 {
		t.Fatalf("при достигнутом лимите длинных позиций входа/докупки быть не должно, got %+v", acts)
	}
	// Лимит 2: слоты свободны (1 занят) → и докупка A, и покупка B предлагаются.
	acts = decide(EngineConfig{MaxShare: 0.2, MaxPositions: 2}, []Quote{a, b}, pos, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	byT := map[string]bool{}
	for _, x := range acts {
		if x.IsBuy {
			byT[x.Ticker] = true
		}
	}
	if !byT["A"] || !byT["B"] {
		t.Fatalf("при свободном лимите ожидали и докупку A, и покупку B, got %+v", acts)
	}
	// Лимит выключен (0) — докупку A и покупку B предлагаем (оба лонга).
	acts = decide(EngineConfig{MaxShare: 0.2}, []Quote{a, b}, pos, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 2 {
		t.Fatalf("при MaxPositions==0 лимит не действует — ждали докупку A и покупку B, got %+v", acts)
	}
}

// Ребаланс-тримм (Composer): перевес позиции режется частичной продажей к целевому весу.

func TestDecideRebalanceTrimsOverweight(t *testing.T) {
	// Позиция A: 100 шт по 100 ₽ = 10 000 ₽. Депозит = free 100 000 + 10 000 = 110 000.
	// Целевой вес одной бумаги = 5% × TrimThresh 1.5 = 7.5% → 8 250 ₽. Перевес 1 750 ₽
	// при цене 100 и лоте 1 → продажа 17 шт.
	q := mkQuote("A", 100, 0, 0, strategy.Hold)
	acts := decide(EngineConfig{MaxShare: 0.2, Rebalance: true, TrimThresh: 1.5}, []Quote{q}, map[string]int{"A": 100}, 100_000, 100_000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 {
		t.Fatalf("ожидали одно действие ребаланса, got %+v", acts)
	}
	a := acts[0]
	if a.IsBuy || a.Shares != 17 {
		t.Fatalf("ожидали частичную продажу 17 шт, got %+v", a)
	}
	// Без перевеса (позиция в пределах целевого веса) — действий нет.
	small := mkQuote("A", 100, 0, 0, strategy.Hold)
	acts = decide(EngineConfig{MaxShare: 0.2, Rebalance: true, TrimThresh: 1.5}, []Quote{small}, map[string]int{"A": 10}, 100_000, 100_000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 0 {
		t.Fatalf("без перевеса ребаланс не должен торговать, got %+v", acts)
	}
	// Ребаланс выключен — никакого тримминга.
	acts = decide(EngineConfig{MaxShare: 0.2, TrimThresh: 1.5}, []Quote{q}, map[string]int{"A": 100}, 100_000, 100_000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 0 {
		t.Fatalf("при Rebalance=false тримминг не действует, got %+v", acts)
	}
}

// TestDecideTopNCountsActiveOrders проверяет, что unfilled заявки занимают слоты
// топ-N; иначе несколько лимитных заявок могли обойти лимит позиций.
func TestDecideTopNCountsActiveOrders(t *testing.T) {
	a := mkQuote("A", 100, 0, 0, strategy.Buy)
	b := mkQuote("B", 100, 0, 0, strategy.Buy)
	cfg := EngineConfig{MaxShare: 0.2, MaxPositions: 1, ActiveLongOrders: 1}
	if acts := decide(cfg, []Quote{a, b}, map[string]int{}, 10_000, 10_000,
		constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("активная заявка должна занимать слот лонга, got %+v", acts)
	}

	sa := mkSellQuote("SA", 100)
	sb := mkSellQuote("SB", 100)
	scfg := EngineConfig{MaxShare: 0.2, Short: true, MaxShorts: 1, ActiveShortOrders: 1}
	if acts := decide(scfg, []Quote{sa, sb}, map[string]int{}, 10_000, 10_000,
		constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("активная заявка должна занимать слот шорта, got %+v", acts)
	}
}

// TestDecideRebalanceUsesMaxShare проверяет, что пользовательский MaxShare .01
// делает порог ребаланса жестче базового 5% лимита.
func TestDecideRebalanceUsesTightMaxShare(t *testing.T) {
	q := mkQuote("A", 100, 0, 0, strategy.Hold)
	acts := decide(EngineConfig{MaxShare: 0.01, Rebalance: true, TrimThresh: 1.5},
		[]Quote{q}, map[string]int{"A": 100}, 100_000, 100_000,
		constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 || acts[0].IsBuy || acts[0].Shares != 83 {
		t.Fatalf("ожидали тримминг 83 шт по лимиту 1%%, got %+v", acts)
	}
}

// TestDecideRebalanceShortUsesMargin проверяет, что при оценке депозита шорт
// занимает маржу (номинал / плечо), а не полный номинал займа.
func TestDecideRebalanceShortUsesMargin(t *testing.T) {
	q := mkQuote("A", 100, 0, 0, strategy.Hold)
	acts := decide(EngineConfig{Rebalance: true, TrimThresh: 1.5, Leverage: 2},
		[]Quote{q}, map[string]int{"A": -100}, 95_000, 100_000,
		constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 || !acts[0].IsBuy || acts[0].Shares != 25 {
		t.Fatalf("ожидали частичное покрытие шорта 25 шт, got %+v", acts)
	}
}

// TestDecideRebalanceDoesNotDelayStop — ребаланс-трим не должен откладывать защитный
// стоп/панический стоп в том же цикле (Фаза 3 аудита): раньше тикер, пробивший стоп,
// помечался rebalanced и его рыночный стоп замещался лимитным тримом избытка.
// Позиция A: 1000 шт по 100 ₽ = 100 000 ₽, free 100 000 → dep 200 000; цел. вес
// 0.2×1.5 = 30% → 60 000 ₽ — перевес в 40 000 ₽, но цена 100 ≤ стоп 110 → стоп
// (рыночная продажа ВСЕГО), а не трим 400 шт лимиткой.
func TestDecideRebalanceDoesNotDelayStop(t *testing.T) {
	// (а) Стоп лонга превосходит трим.
	q := mkQuote("A", 100, 110, 0, strategy.Hold) // цена ≤ стоп 110
	acts := decide(EngineConfig{MaxShare: 0.2, Rebalance: true, TrimThresh: 1.5},
		[]Quote{q}, map[string]int{"A": 1000}, 100_000, 100_000,
		constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 {
		t.Fatalf("стоп-лонг при перевесе: ожидали ОДНО действие (рыночный стоп), got %+v", acts)
	}
	if a := acts[0]; a.IsBuy || a.Shares != 1000 || a.Price != 0 || !strings.Contains(a.Reason, "стоп-лосс") {
		t.Fatalf("ожидали рыночный стоп всей позиции, got %+v", a)
	}
	// (б) Панический стоп лонга превосходит трим (avgp выше на 50%).
	q2 := mkQuote("A", 100, 90, 0, strategy.Hold) // обычный стоп не пробит
	avgp := map[string]float64{"A": 150}
	acts = decide(EngineConfig{MaxShare: 0.2, Rebalance: true, TrimThresh: 1.5, PanicStopPct: 0.02},
		[]Quote{q2}, map[string]int{"A": 1000}, 100_000, 100_000,
		constLot(""), nil, time.Now(), avgp, nil, 0, nil, nil, nil)
	if len(acts) != 1 {
		t.Fatalf("паника при перевесе: ожидали ОДНО действие, got %+v", acts)
	}
	if a := acts[0]; !a.IsBuy && (a.Shares != 1000 || a.Price != 0 || !strings.Contains(a.Reason, "панический")) {
		t.Fatalf("ожидали рыночный панический стоп, got %+v", a)
	}
	// (в) Без пробития стопа — обычный трим работает (контроль, не задет).
	q3 := mkQuote("A", 100, 10, 0, strategy.Hold)
	acts = decide(EngineConfig{MaxShare: 0.2, Rebalance: true, TrimThresh: 1.5},
		[]Quote{q3}, map[string]int{"A": 1000}, 100_000, 100_000,
		constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 || acts[0].IsBuy || acts[0].Price <= 0 || acts[0].Shares >= 1000 {
		t.Fatalf("без пробития стопа ожидали лимитный трим части позиции, got %+v", acts)
	}
}

// TestDecideRebalanceDoesNotDelayShortStop — зеркало для шорта: ребаланс-покрытие
// избытка не должно откладывать стоп шорта (ShortStop пробит вверх).
func TestDecideRebalanceDoesNotDelayShortStop(t *testing.T) {
	q := mkQuote("A", 100, 0, 0, strategy.Hold)
	q.ShortStop = 90 // цена 100 ≥ стоп шорта 90 — пробит
	acts := decide(EngineConfig{MaxShare: 0.2, Rebalance: true, TrimThresh: 1.5, Leverage: 2},
		[]Quote{q}, map[string]int{"A": -1000}, 100_000, 100_000,
		constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 {
		t.Fatalf("стоп-шорт при перевесе: ожидали ОДНО действие, got %+v", acts)
	}
	if a := acts[0]; !a.IsBuy || !a.Cover || a.Shares != 1000 || a.Price != 0 || !strings.Contains(a.Reason, "шорта") {
		t.Fatalf("ожидали рыночный стоп шорта всей позиции, got %+v", a)
	}
}

// RVOL-подтверждение (Scanz/TrendSpider): вход только при относительном объёме >= порога.

func TestDecideRVOLConfirmsEntry(t *testing.T) {
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.RVOL = 1.2
	// Порог выше RVOL → вход заблокирован.
	if acts := decide(EngineConfig{MaxShare: 0.2, RVOLMin: 2}, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("RVOL ниже порога не должен давать вход, got %+v", acts)
	}
	// RVOL достиг порога → вход разрешён.
	q.RVOL = 2.5
	if acts := decide(EngineConfig{MaxShare: 0.2, RVOLMin: 2}, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("RVOL выше порога ожидали вход, got %+v", acts)
	}
	// Порог выключен (0) — входим независимо от RVOL.
	q.RVOL = 0.1
	if acts := decide(EngineConfig{MaxShare: 0.2}, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("при RVOLMin==0 подтверждение не требуется, got %+v", acts)
	}
}

// TestDecideWeakEntryBlocksDryContra — комбинированный гейт «слабый объём И противный фон»
// (WeakRvol/WeakComposite): не открываем НОВЫЙ лонг, когда ОДНОВРЕМЕННО нет ни подтверждения
// объёмом (RVOL < порога), ни положительного техкомпозита (< порога). Такой вход — «сухой
// сигнал против фона» (30.09: ALRS — RVOL 0.37 при композите −0.43, покупка по сильному ИИ
// → убыток −1.77%). Наличие хотя бы одного признака (объём ИЛИ фон) — вход разрешён.
func TestDecideWeakEntryBlocksDryContra(t *testing.T) {
	cfg := EngineConfig{MaxShare: 0.2, WeakRvol: 1.0, WeakComposite: 0}

	// Слабый объём И отрицательный композит → блок.
	q := mkQuote("ALRS", 100, 0, 0, strategy.Buy)
	q.RVOL = 0.37
	q.StratsMap = map[string]float64{"композит": -0.43, "ИИ-модуль": 1.0}
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("сухой вход против фона должен блокироваться, got %+v", acts)
	}
	// Объём есть (RVOL 1.5 ≥ порог) при том же противном фоне — вход разрешён (не повод
	// резать подтверждённый объёмом отскок).
	q2 := mkQuote("GAZP", 200, 0, 0, strategy.Buy)
	q2.RVOL = 1.5
	q2.StratsMap = map[string]float64{"композит": -0.43, "ИИ-модуль": 1.0}
	if acts := decide(cfg, []Quote{q2}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("объёмный вход при противном фоне должен пройти, got %+v", acts)
	}
	// Фон нормальный (композит +0.2) при слабом объёме — вход разрешён.
	q3 := mkQuote("LKOH", 300, 0, 0, strategy.Buy)
	q3.RVOL = 0.37
	q3.StratsMap = map[string]float64{"композит": 0.2, "ИИ-модуль": 1.0}
	if acts := decide(cfg, []Quote{q3}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("слабый объём при нормальном фоне должен пройти, got %+v", acts)
	}
	// Гейт выключен (WeakRvol=0) — сухой вход против фона разрешён, как раньше.
	q4 := mkQuote("SBER", 150, 0, 0, strategy.Buy)
	q4.RVOL = 0.37
	q4.StratsMap = map[string]float64{"композит": -0.43, "ИИ-модуль": 1.0}
	if acts := decide(EngineConfig{MaxShare: 0.2}, []Quote{q4}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("при WeakRvol==0 гейт не применяется, got %+v", acts)
	}
}

// TestDecidePriorityFlag — признак «голубая фишка» (Priority) проставляется каждому
// решению по своей котировке: приоритетная бумага → приоритетное действие, остальная — нет.
func TestDecidePriorityFlag(t *testing.T) {
	blue := Quote{Ticker: "SBER", Price: 100, Raw: strategy.Buy, Score: 0.8, BuyLimit: 99.5, Priority: true}
	ordin := Quote{Ticker: "GAZP", Price: 100, Raw: strategy.Buy, Score: 0.8, BuyLimit: 99.5, Priority: false}
	cfg := EngineConfig{MaxShare: 0.2}
	acts := decide(cfg, []Quote{blue, ordin}, map[string]int{}, 10_000, 10_000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 2 {
		t.Fatalf("ожидали 2 покупки, got %d: %+v", len(acts), acts)
	}
	gotBlue, gotOrd := map[bool]bool{}, map[bool]bool{}
	for _, a := range acts {
		if a.Ticker == "SBER" {
			gotBlue[a.Priority] = true
		}
		if a.Ticker == "GAZP" {
			gotOrd[a.Priority] = true
		}
	}
	if !gotBlue[true] {
		t.Fatalf("действие по голубой фишке SBER должно иметь Priority=true, got %+v", acts)
	}
	if !gotOrd[false] {
		t.Fatalf("действие по обычной GAZP должно иметь Priority=false, got %+v", acts)
	}
}

func TestDecideMaxVolAndAfterLoss(t *testing.T) {
	free := 10000.0
	lot := constLot("")

	// Кап волатильности: бумага с волатильностью выше порога не открывается в лонг.
	hot := mkQuote("SBER", 100, 90, 130, strategy.Buy)
	hot.Score = 0.9
	hot.Volatility = 60 // 60% > 20% порога
	calm := mkQuote("GAZP", 100, 90, 130, strategy.Buy)
	calm.Score = 0.9
	calm.Volatility = 10

	cfg := EngineConfig{MaxShare: 0.01, MaxVol: 0.2}
	acts := decide(cfg, []Quote{hot, calm}, map[string]int{}, free, free, lot, nil, time.Now(), nil, nil, 0, nil, nil, nil)
	for _, a := range acts {
		if a.Ticker == "SBER" {
			t.Fatalf("вход в бумагу с волатильностью выше капа: %s", a.Ticker)
		}
		if a.Ticker == "GAZP" {
			return // калм-бумага вошла — счёт открыт
		}
	}
	t.Fatalf("ожидался вход только в спокойную бумагу, получили %d действий", len(acts))
}

// Кап волатильности выключен (MaxVol=0) — вход разрешён даже в «взвинченную» бумагу.
func TestDecideMaxVolDisabled(t *testing.T) {
	hot := mkQuote("SBER", 100, 90, 130, strategy.Buy)
	hot.Score = 0.9
	hot.Volatility = 90
	acts := decide(EngineConfig{MaxShare: 0.01, MaxVol: 0}, []Quote{hot}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) == 0 {
		t.Fatalf("при выключенном капе волатильности вход должен быть разрешён")
	}
}

func TestQuoteTraceDesc(t *testing.T) {
	// Детальный лог рекомендации показывает цепочку «индикаторы → нейросеть →
	// адаптация → итог» с вкладом каждого этапа.
	q := Quote{
		Ticker: "SBER", Price: 200, Score: 0.50, Raw: strategy.Buy, Signal: strategy.Buy,
		traceSignal: strategy.Buy, traceScore: 0.50, traceModel: 0.10,
	}
	s := q.traceDesc(strategy.Buy)
	for _, want := range []string{
		"1)стратегии", "2)нейросеть сделок",
		"3)адаптация", "итог: ПОКУПАТЬ",
	} {
		if !strings.Contains(s, want) {
			t.Fatalf("traceDesc не содержит %q: %s", want, s)
		}
	}
	// Адаптация, заблокировавшая тикер, помечается в логе.
	q2 := q
	q2.traceBlocked = true
	if !strings.Contains(q2.traceDesc(strategy.Buy), "БЛОКИРОВАН") {
		t.Fatalf("при traceBlocked=true лог должен отмечать блокировку: %s", q2.traceDesc(strategy.Buy))
	}
	// Без трассировки (тесты/бэктест) — пусто: ничего не логгируем.
	if got := (Quote{Ticker: "A", Signal: strategy.Buy}).traceDesc(strategy.Buy); got != "" {
		t.Fatalf("без traceSignal traceDesc должен быть пустым, получено: %q", got)
	}
}

// Мягкий режим-фильтр «боковика» (RangeGuard): когда входы в боковике разрешены
// (AvoidSideways=false), в режиме «боковик» требуем повышенный балл RangeMinScore.
// Слабый вход (Score<RangeMinScore) не открываем, сильный — открываем; вне боковика
// порог не применяется; RangeGuard=false — гейт выключен.
func TestDecideRangeGuardMinScore(t *testing.T) {
	base := mkQuote("SBER", 100, 0, 0, strategy.Buy) // Score=0.5
	lo := base
	lo.Regime = "боковик" // Score 0.5 < RangeMinScore 0.65
	hi := base
	hi.Regime = "боковик"
	hi.Score = 0.8 // >= порога
	trend := base
	trend.Regime = "тренд"

	cfg := EngineConfig{MaxShare: 0.2, AvoidSideways: false, RangeGuard: true, RangeMinScore: 0.65}
	if acts := decide(cfg, []Quote{lo}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("в боковике слабый вход (0.5 < 0.65) не должен проходить, получили %+v", acts)
	}
	if acts := decide(cfg, []Quote{hi}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("в боковике сильный вход (0.8 >= 0.65) должен проходить, получили %d", len(acts))
	}
	if acts := decide(cfg, []Quote{trend}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("в тренде порог боковика не должен применяться, получили %d", len(acts))
	}
	// RangeGuard=false → гейт выключен, слабый балл проходит.
	if acts := decide(EngineConfig{MaxShare: 0.2, RangeGuard: false, RangeMinScore: 0.65}, []Quote{lo}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("без RangeGuard слабый вход не должен блокироваться, получили %d", len(acts))
	}
}

// TestConflictVetoIgnoresUnfiredScores проверяет, что конфликт-вето сравнивает
// только реально сработавшие противоположные стратегии. Hold может иметь
// ненулевой медвежий балл, но это не сигнал и не повод блокировать лонг.
func TestConflictVetoIgnoresUnfiredScores(t *testing.T) {
	mk := func(fired map[string]bool) Quote {
		q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
		q.Raw, q.Score, q.Strategy = strategy.Buy, 0.6, "композит"
		q.StratsMap = map[string]float64{"композит": 0.6, "отскок-уровень": -0.5}
		q.StratsFired = fired
		return q
	}

	notFired := mk(map[string]bool{"композит": true, "отскок-уровень": false})
	if acts := decide(EngineConfig{MaxShare: 0.2, ContradictThr: 0.35}, []Quote{notFired}, map[string]int{}, 10_000, 10_000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("Hold с отрицательным баллом не должен блокировать вход: %+v", acts)
	}

	fired := mk(map[string]bool{"композит": true, "отскок-уровень": true})
	if acts := decide(EngineConfig{MaxShare: 0.2, ContradictThr: 0.35}, []Quote{fired}, map[string]int{}, 10_000, 10_000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("сработавшая противоположная стратегия должна блокировать вход: %+v", acts)
	}
}

// TestDecideBounceRelaxCompositeGate — условное смягчение композит-гейта ДЛЯ ОТСКОКОВ
// (EngineConfig.BounceRelaxGate, флаг --bounce-relax): НОВЫЙ лонг по «отскок-уровень»/
// «ложный-пробой» при жёстком подтверждении отскока (RVOL ≥ 1.2 И RSI(2) < 15 И HTFOK)
// допускается при техкомпозите до −BounceRelaxGate (вместо −CompositeGate). Без любого из
// подтверждений, при неработавшей отскоковой стратегии или при слишком сильном медвежьем
// фоне действует обычный (более строгий) гейт.
func TestDecideBounceRelaxCompositeGate(t *testing.T) {
	base := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	base.StratsMap = map[string]float64{"композит": -0.20, "отскок-уровень": 0.55}
	base.StratsFired = map[string]bool{"композит": true, "отскок-уровень": true}
	base.RVOL = 1.5 // объёмное подтверждение отскока
	base.RSI2 = 10  // «дно паники» RSI(2) < 15
	base.HTFOK = true

	// Без смягчения композит −0.20 ≤ −0.15 → гейт блокирует.
	cfg := EngineConfig{MaxShare: 0.2, CompositeGate: 0.15}
	if acts := decide(cfg, []Quote{base}, map[string]int{}, 10_000, 10_000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("обычный гейт 0.15 должен блокировать отскок при композите -0.20, получено %+v", acts)
	}

	// Со смягчением (до 0.30): подтверждённый отскок при −0.20 > −0.30 проходит.
	cfgRelax := EngineConfig{MaxShare: 0.2, CompositeGate: 0.15, BounceRelaxGate: 0.30}
	if acts := decide(cfgRelax, []Quote{base}, map[string]int{}, 10_000, 10_000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("подтверждённый отскок при композите -0.20 должен проходить при смягчении гейта, получено %+v", acts)
	}

	// Каждое подтверждение по отдельности обязательно.
	noVol := base
	noVol.RVOL = 0.9
	if acts := decide(cfgRelax, []Quote{noVol}, map[string]int{}, 10_000, 10_000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("без объёмного подтверждения (RVOL 0.9) смягчение не должно срабатывать: %+v", acts)
	}
	noPanic := base
	noPanic.RSI2 = 40
	if acts := decide(cfgRelax, []Quote{noPanic}, map[string]int{}, 10_000, 10_000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("без «дна паники» (RSI2 40) смягчение не должно срабатывать: %+v", acts)
	}
	noHTF := base
	noHTF.HTFOK = false
	if acts := decide(cfgRelax, []Quote{noHTF}, map[string]int{}, 10_000, 10_000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("при медвежьем старшем ТФ смягчение не должно срабатывать: %+v", acts)
	}
	notBounce := base
	notBounce.StratsFired = map[string]bool{"композит": true}
	if acts := decide(cfgRelax, []Quote{notBounce}, map[string]int{}, 10_000, 10_000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("смягчение допускает только отскоковые стратегии, получено %+v", acts)
	}

	// Слишком сильный медвежий технофон не спасает даже подтверждённый отскок.
	dark := base
	dark.StratsMap = map[string]float64{"композит": -0.40, "отскок-уровень": 0.55}
	if acts := decide(cfgRelax, []Quote{dark}, map[string]int{}, 10_000, 10_000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("при композите -0.40 ≤ -0.30 гейт должен блокировать и подтверждённый отскок: %+v", acts)
	}

	// Fallsback: при nil StratsFired сработавшую отскоковую стратегию определяем по StratsMap.
	fb := base
	fb.StratsFired = nil
	if acts := decide(cfgRelax, []Quote{fb}, map[string]int{}, 10_000, 10_000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("без StratsFired смягчение должно работать по StratsMap, получено %+v", acts)
	}

	// BounceRelaxGate ≤ CompositeGate — не смягчает (только ужесточал бы, что не логично).
	same := EngineConfig{MaxShare: 0.2, CompositeGate: 0.15, BounceRelaxGate: 0.10}
	if acts := decide(same, []Quote{base}, map[string]int{}, 10_000, 10_000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("BounceRelaxGate ≤ CompositeGate не должен смягчать гейт: %+v", acts)
	}
}

// TestDecideTopNRanksByScore проверяет, что топ-N выбирает самые сильные сигналы,
// а не первые по порядку тикеров. Это важно при равном доступном капитале и
// одновременных сигналах по нескольким бумагам.
func TestDecideTopNRanksByScore(t *testing.T) {
	weak := mkQuote("WEAK", 100, 0, 0, strategy.Buy)
	weak.Score = 0.60
	strong := mkQuote("STRONG", 100, 0, 0, strategy.Buy)
	strong.Score = 0.90
	// Слабый тикер идёт первым: старая логика «первые N» выбрала бы его.
	acts := decide(EngineConfig{MaxShare: 0.2, MaxPositions: 1},
		[]Quote{weak, strong}, map[string]int{}, 10_000, 10_000,
		constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 || acts[0].Ticker != "STRONG" {
		t.Fatalf("топ-N должен выбрать сильнейший сигнал, got %+v", acts)
	}

	acts = decide(EngineConfig{MaxShare: 0.2}, []Quote{weak, strong},
		map[string]int{}, 10_000, 10_000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 2 {
		t.Fatalf("без топ-N должны проходить оба сигнала, got %+v", acts)
	}
}

// SidewaysTrendVeto: в режиме «боковик» трендовые стратегии (моментум/объёмы/фибоначчи…)
// не должны давать вход, а контртрендовые (паттерны и пр.) — должны.
func TestDecideSidewaysTrendVeto(t *testing.T) {
	lot := constLot("")
	// Трендовая стратегия в боковике → вход заблокирован.
	tr := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	tr.Regime = "боковик"
	tr.Strategy = "моментум"
	cfg := EngineConfig{MaxShare: 0.2, SidewaysTrendVeto: true}
	if acts := decide(cfg, []Quote{tr}, map[string]int{}, 10000, 10000, lot, nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("трендовая стратегия в боковике не должна входить, got %+v", acts)
	}
	// Контртрендовая стратегия в боковике → вход разрешён.
	ct := mkQuote("GAZP", 200, 0, 0, strategy.Buy)
	ct.Regime = "боковик"
	ct.Strategy = "паттерны"
	if acts := decide(cfg, []Quote{ct}, map[string]int{}, 10000, 10000, lot, nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("контртрендовая стратегия в боковике должна входить, got %d", len(acts))
	}
	// В режиме «тренд» трендовая стратегия входит нормально.
	tr.Regime = "тренд"
	if acts := decide(cfg, []Quote{tr}, map[string]int{}, 10000, 10000, lot, nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("в тренде трендовая стратегия должна входить, got %d", len(acts))
	}
}

// LastEntryMinute: после дедлайна (минуты от 0:00 МСК) новые входы не открываются.
func TestDecideLastEntryDeadline(t *testing.T) {
	lot := constLot("")
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.Regime = "тренд"
	cfg := EngineConfig{MaxShare: 0.2, LastEntryMinute: 930} // 15:30 МСК
	msk := time.FixedZone("MSK", 3*60*60)

	// До дедлайна (14:00 МСК) — вход разрешён.
	early := time.Date(2026, 9, 15, 14, 0, 0, 0, msk)
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, lot, nil, early, nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("до дедлайна вход должен быть, got %d", len(acts))
	}
	// После дедлайна (16:00 МСК) — вход заблокирован.
	late := time.Date(2026, 9, 15, 16, 0, 0, 0, msk)
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, lot, nil, late, nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("после дедлайна вход не должен быть, got %+v", acts)
	}
}

// Реверс-вход «ИИ-прогноз» минует защитные «против-ножа» фильтры (тренд, нож, min-score,
// моментум-гейт), а обычный лонг при том же медвежьем фоне — блокируется. Однако
// «композит-гейт» применяется и к реверсам: реверс при заметно медвежьем технофоне
// (−0.5 ≤ −0.15) — это «ловля падающего ножа» (SBER 28.09), а не осознанный отскок от дна.
func TestDecideReversalLongBypassesGuards(t *testing.T) {
	mk := func(rev bool, composite float64) Quote {
		q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
		q.Score = 0.3 // слабее MinEntryScore 0.4 — обычный вход не прошёл бы
		q.Indicators = make([]float64, 14)
		q.StratsMap = map[string]float64{"композит": composite}
		q.TrendOK = false // цена ниже SMA — «падающий нож»
		q.DropPct = -8    // свежий импульс вниз
		q.MomUp = false
		q.Strategy = "ИИ-прогноз"
		if rev {
			q.StratsMap[strategy.AIProgName] = 0.5 // реверс-фильтр даёт BUY
		}
		return q
	}
	cfg := EngineConfig{MaxShare: 0.2, CompositeGate: 0.15, TrendBars: 100,
		KnifePct: 0.05, MinEntryScore: 0.4, MomentumGate: true}
	// Обычный лонг (реверса нет) — должен быть заблокирован всеми воротами.
	if acts := decide(cfg, []Quote{mk(false, -0.05)}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("обычный лонг при медвежьем фоне должен быть заблокирован, получили %+v", acts)
	}
	// Реверс-вход с УМЕРЕННО медвежьим композитом (−0.05 > −0.15): проходит сквозь снятые
	// тренд/нож/min-score/моментум-гейт — композит-гейт при таком фоне не мешает.
	if acts := decide(cfg, []Quote{mk(true, -0.05)}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("реверс-вход при умеренно медвежьем композите должен пройти, получили %+v", acts)
	}
	// Реверс-вход с ЯВНО медвежьим композитом (−0.5 ≤ −0.15): композит-гейт применяется
	// и к реверсам — «ловля падающего ножа» блокируется (SBER 28.09).
	if acts := decide(cfg, []Quote{mk(true, -0.5)}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("реверс-вход при заметно медвежьем композите должен блокироваться композит-гейтом, получили %+v", acts)
	}
}

// То же для шорта: реверс-шорт «ИИ-прогноз» минует ворота, обычный шорт — нет, но
// композит-гейт применяется и к реверсам (шорт при заметно бычьем фоне блокируется).
func TestDecideReversalShortBypassesGuards(t *testing.T) {
	mk := func(rev bool, composite float64) Quote {
		q := mkQuote("SBER", 100, 0, 0, strategy.Sell)
		q.Score = -0.3
		q.Indicators = make([]float64, 14)
		q.StratsMap = map[string]float64{"композит": composite}
		q.TrendDown = false // тренд не нисходящий
		q.TrendOK = true
		q.DropPct = 8 // свежий резкий рост
		q.Strategy = "ИИ-прогноз"
		if rev {
			q.StratsMap[strategy.AIProgName] = -0.5 // реверс-фильтр даёт SELL
		}
		return q
	}
	cfg := EngineConfig{MaxShare: 0.2, CompositeGate: 0.15, TrendBars: 100,
		KnifePct: 0.05, MinEntryScore: 0.4, Short: true}
	if acts := decide(cfg, []Quote{mk(false, 0.05)}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("обычный шорт при бычьем фоне должен быть заблокирован, получили %+v", acts)
	}
	// Реверс-шорт при УМЕРЕННО бычьем композите (+0.05 < +0.15) — проходит сквозь снятые ворота.
	if acts := decide(cfg, []Quote{mk(true, 0.05)}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("реверс-шорт при умеренно бычьем композите должен пройти, got %+v", acts)
	}
	// Реверс-шорт при ЯВНО бычьем композите (+0.5 ≥ +0.15) — блокируется композит-гейтом.
	if acts := decide(cfg, []Quote{mk(true, 0.5)}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("реверс-шорт при заметно бычьем композите должен блокироваться, got %+v", acts)
	}
}

// TestDecideRvolCompGate — «объёмный всплеск против слабого композита»: блокирует НОВый
// лонг при аномально высоком RVOL (≥ RvolCompRvol) и НЕположительном техническом композите
// (≤ RvolCompComp). Профиль AFLT 28.09: RVOL 3.35 при композите −0.10 → откат −1.5%.
// По умолчанию выключен (поведение не меняется); низкий RVOL и положительный композит не блокируются.
func TestDecideRvolCompGate(t *testing.T) {
	// Гейт выключен по умолчанию: объёмный всплеск со слабым композитом проходит.
	base := EngineConfig{MaxShare: 0.2}
	q := mkQuote("AFLT", 32, 0, 0, strategy.Buy)
	q.RVOL = 3.35
	q.StratsMap = map[string]float64{"композит": -0.10, "объёмы": 1.0, "ИИ-модуль": 1.0}
	if acts := decide(base, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("при выключенном гейте вход должен проходить, got %d", len(acts))
	}

	// Гейт включён: RVOL 3.35 при композите −0.10 → блокируем (профиль AFLT 28.09).
	on := EngineConfig{MaxShare: 0.2, RvolCompGate: true, RvolCompRvol: 3.0, RvolCompComp: 0.0}
	if acts := decide(on, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("объёмный всплеск при слабом композите должен блокироваться, got %+v", acts)
	}

	// Тот же сетап, но композит положительный — вход проходит.
	ok := mkQuote("AFLT", 32, 0, 0, strategy.Buy)
	ok.RVOL = 3.4
	ok.StratsMap = map[string]float64{"композит": 0.2, "объёмы": 1.0}
	if acts := decide(on, []Quote{ok}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("объёмный всплеск при положительном композите должен проходить, got %d", len(acts))
	}

	// Низкий RVOL при слабом композите — гейт не мешает.
	low := mkQuote("AFLT", 32, 0, 0, strategy.Buy)
	low.RVOL = 1.5
	low.StratsMap = map[string]float64{"композит": -0.10, "объёмы": 1.0}
	if acts := decide(on, []Quote{low}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("низкий RVOL при слабом композите не должен блокироваться, got %d", len(acts))
	}
}

// TestDecideGateContextRecords — контекст защитных отклонений пишется в карту
// gateCtx: стражи «пика»/«ножа» и прочие гейты увеличивают свои счётчики по тикеру.
func TestDecideGateContextRecords(t *testing.T) {
	cfg := EngineConfig{MaxShare: 0.2, PeakPct: 0.03}
	now := time.Now()
	ctx := map[string]*gateCounts{}
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.DropPct = 5 // резкий рост — [фильтр-пик] отклоняет
	for i := 0; i < 3; i++ {
		decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, now, nil, nil, 0, nil, ctx, nil)
	}
	c := ctx["SBER"]
	if c == nil || c.peak != 3 || c.last.IsZero() {
		t.Fatalf("3 отклонения фильтра-пика должны записаться в контекст, получили %+v", c)
	}
	if _, hot := gateHot(ctx, "SBER", now, 3, gateCtxWindow); !hot {
		t.Fatal("3 отклонения подряд должны делать контекст «горячим» при пороге 3")
	}
}

// TestDecideAIGateVeto — вето «горячего защитного контекста» (--ai-gate-veto):
// вход по ИИ-модулю при ≥N защитных отклонений за окно игнорируется, даже если
// сигнал сильный (IRKT 01.10: 3 цикла [фильтр-пик] подряд → вход → стоп −1.3%).
func TestDecideAIGateVeto(t *testing.T) {
	const ai = strategy.AIStrategyName
	setup := func() Quote {
		q := mkQuote("IRKT", 20.02, 0, 0, strategy.Buy)
		q.Strategy = ai
		q.AIStrongBuy = true
		q.RVOL = 1.2
		q.StratsMap = map[string]float64{ai: 1.0, "композит": 0.2}
		return q
	}
	cfg := EngineConfig{MaxShare: 0.2, AIGateVeto: 3}
	now := time.Now()

	// Холодный контекст — ИИ-вход проходит.
	acts := decide(cfg, []Quote{setup()}, map[string]int{}, 10000, 10000, constLot(""), nil, now, nil, nil, 0, nil, map[string]*gateCounts{}, nil)
	if len(acts) != 1 || !acts[0].IsBuy {
		t.Fatalf("при холодном контексте ИИ-вход должен пройти, получили %+v", acts)
	}
	// Горячий контекст (3 отклонения стены) — ИИ-вход блокируется.
	hot := map[string]*gateCounts{"IRKT": {peak: 2, wall: 1, last: now}}
	if acts := decide(cfg, []Quote{setup()}, map[string]int{}, 10000, 10000, constLot(""), nil, now, nil, nil, 0, nil, hot, nil); len(acts) != 0 {
		t.Fatalf("ИИ-вход при 3 отклонениях за окно должен блокироваться, получили %+v", acts)
	}
	// Ниже порога (2 отклонения) — проходит.
	warm := map[string]*gateCounts{"IRKT": {peak: 2, last: now}}
	if acts := decide(cfg, []Quote{setup()}, map[string]int{}, 10000, 10000, constLot(""), nil, now, nil, nil, 0, nil, warm, nil); len(acts) != 1 {
		t.Fatalf("ИИ-вход при 2 отклонениях (< порога 3) должен пройти, получили %+v", acts)
	}
	// Устаревший контекст (последнее отклонение за окном) — не вето.
	old := map[string]*gateCounts{"IRKT": {peak: 5, last: now.Add(-2 * gateCtxWindow)}}
	if acts := decide(cfg, []Quote{setup()}, map[string]int{}, 10000, 10000, constLot(""), nil, now, nil, nil, 0, nil, old, nil); len(acts) != 1 {
		t.Fatalf("устаревший контекст (за окном) не должен ветировать, получили %+v", acts)
	}
	// Вето выключено (0) — вход проходит даже при горячем контексте.
	off := cfg
	off.AIGateVeto = 0
	if acts := decide(off, []Quote{setup()}, map[string]int{}, 10000, 10000, constLot(""), nil, now, nil, nil, 0, nil, hot, nil); len(acts) != 1 {
		t.Fatalf("при AIGateVeto=0 вето не должно применяться, получили %+v", acts)
	}
}

// TestDecideAIGateVetoWindow — настраиваемое окно контекста (--ai-gate-veto-window):
// отклонение «пика» 12-минутной давности при дефолтном окне 10м считается протухшим
// (вход проходит), а при окне 15м — горячим (вход по ИИ блокируется). Регрессия на
// SIBN 02.10: затухший импульс обостыл за окном, ИИ-вход против композита −0.215 прошёл.
func TestDecideAIGateVetoWindow(t *testing.T) {
	const ai = strategy.AIStrategyName
	setup := func() Quote {
		q := mkQuote("SIBN", 562.45, 0, 0, strategy.Buy)
		q.Strategy = ai
		q.AIStrongBuy = true
		q.RVOL = 1.2
		q.StratsMap = map[string]float64{ai: 1.0, "композит": 0.2}
		return q
	}
	cfg := EngineConfig{MaxShare: 0.2, AIGateVeto: 3}
	now := time.Now()
	// Последнее отклонение «пика» было 12 минут назад — вне дефолтного окна 10м.
	cooling := map[string]*gateCounts{"SIBN": {peak: 3, last: now.Add(-12 * time.Minute)}}

	if acts := decide(cfg, []Quote{setup()}, map[string]int{}, 10000, 10000, constLot(""), nil, now, nil, nil, 0, nil, cooling, nil); len(acts) != 1 {
		t.Fatalf("при дефолтном окне 10м протухший контекст не должен ветировать, получили %+v", acts)
	}
	// Окно 15 минут — те же 12 минут уже «горячие»: ИИ-вход блокируется.
	wide := cfg
	wide.GateVetoWindow = 15 * time.Minute
	if acts := decide(wide, []Quote{setup()}, map[string]int{}, 10000, 10000, constLot(""), nil, now, nil, nil, 0, nil, cooling, nil); len(acts) != 0 {
		t.Fatalf("при окне 15м контекст 12-минутной давности должен ветировать, получили %+v", acts)
	}
	// Но и у широкого окна есть предел: отклонение 20-минутной давности — протухло.
	old := map[string]*gateCounts{"SIBN": {peak: 3, last: now.Add(-20 * time.Minute)}}
	if acts := decide(wide, []Quote{setup()}, map[string]int{}, 10000, 10000, constLot(""), nil, now, nil, nil, 0, nil, old, nil); len(acts) != 1 {
		t.Fatalf("даже окно 15м не должно ветировать отклонение 20-минутной давности, получили %+v", acts)
	}
}

// TestDecideRevMinRvol — реверс-входы «ИИ-прогноз» больше не входят на «сухом дне»:
// revL снимает общий RVOL-гейт, но при --rev-min-rvol вход требует RVOL ≥ порога
// (IRKT 01.10: реверс-вход при RVOL 0.17 → стоп −1.3% за 11 минут).
func TestDecideRevMinRvol(t *testing.T) {
	setup := func(rvol float64) Quote {
		q := mkQuote("IRKT", 100, 0, 0, strategy.Buy)
		q.Regime = "тренд"
		// Победитель — не ИИ-модуль (иначе это ai-early, другой путь), но
		// «ИИ-прогноз» положителен → quote считается реверс-входом (revL).
		q.Strategy = "отскок-уровень"
		q.RVOL = rvol
		q.StratsMap = map[string]float64{"отскок-уровень": 0.7, strategy.AIProgName: 0.9}
		return q
	}
	cfg := EngineConfig{MaxShare: 0.2, RVOLMin: 0.9, RevMinRvol: 0.5}

	// RVOL 0.3 < 0.5 — «сухое дно», реверс-вход блокируется даже с байпасом RVOL-гейта.
	if acts := decide(cfg, []Quote{setup(0.3)}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("реверс-вход при RVOL 0.3 < rev-min-rvol 0.5 должен блокироваться, получили %+v", acts)
	}
	// RVOL 0.7: общий RVOL-гейт (0.9) по-прежнему снят реверсом, а рев-минимум пройден.
	acts := decide(cfg, []Quote{setup(0.7)}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 || !acts[0].IsBuy || !acts[0].Rev {
		t.Fatalf("реверс-вход при RVOL 0.7 должен пройти с меткой Rev, получили %+v", acts)
	}
	// RevMinRvol=0 — прежнее поведение (реверс не ограничен по объёму).
	off := cfg
	off.RevMinRvol = 0
	if acts := decide(off, []Quote{setup(0.3)}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("при RevMinRvol=0 реверс-вход не ограничен по RVOL, получили %+v", acts)
	}
}

// TestDecideRevMinComp — фон-гейт реверс-входов: «ИИ-прогноз» покупает при
// медвежьем технофоне глубже −порога (TRMK/BELU 14.10: композит −0.17…−0.19,
// «падающая звезда» −0.75 — конфликт-вето снято реверсом, композит-гейт 0.25
// молчал) — гейт блокирует; на умеренном фоне и при выключенном пороге — вход.
func TestDecideRevMinComp(t *testing.T) {
	setup := func(comp float64) Quote {
		q := mkQuote("TRMK", 65, 0, 0, strategy.Buy)
		q.Regime = "волатильность"
		// Победитель — не ИИ-модуль, «ИИ-прогноз» положителен → реверс-вход (revL):
		// конфликт-вето и RVOL-гейт сняты, композит-гейт 0.25 не задет.
		q.Strategy = "отскок-уровень"
		q.RVOL = 1.3
		q.StratsMap = map[string]float64{"отскок-уровень": 0.7, "композит": comp, strategy.AIProgName: 0.9, "паттерны": -0.75}
		return q
	}
	cfg := EngineConfig{MaxShare: 0.2, RVOLMin: 0.9, RevMinComp: 0.15}

	// Композит −0.17 (TRMK 14.10) глубже −0.15 — реверс против медвежьего фона заблокирован.
	if acts := decide(cfg, []Quote{setup(-0.17)}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("реверс-вход при композите −0.17 < −0.15 должен блокироваться, получили %+v", acts)
	}
	// Композит −0.10 (умеренный фон) — порог пройден, вход с меткой Rev.
	acts := decide(cfg, []Quote{setup(-0.10)}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 || !acts[0].IsBuy || !acts[0].Rev {
		t.Fatalf("реверс-вход при композите −0.10 должен пройти с меткой Rev, получили %+v", acts)
	}
	// RevMinComp=0 — прежнее поведение (гейт снят, TRMK-сетап проходит).
	off := cfg
	off.RevMinComp = 0
	if acts := decide(off, []Quote{setup(-0.17)}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("при RevMinComp=0 гейт снят и вход должен пройти, получили %+v", acts)
	}
	// Зеркало шорта: реверс-шорт при бычьем композите +0.20 > +0.15 блокируется.
	short := mkSellQuote("TRMK", 65)
	short.Regime = "волатильность"
	short.Strategy = "отскок-тренд"
	short.RVOL = 1.3
	short.StratsMap = map[string]float64{"отскок-тренд": -0.7, "композит": 0.20, strategy.AIProgName: -0.9, "паттерны": 0.75}
	if acts := decide(cfg, []Quote{short}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("реверс-шорт при композите +0.20 > +0.15 должен блокироваться, получили %+v", acts)
	}
}

// TestDecideRevMinCompPosBias — [rev-фон+] и [rev-bias] (15.10.2026, разбор
// PHOR/VSEH/RNFT 14.10): реверс «ИИ-прогноз» требует ПОДДЕРЖИВАЮЩЕГО фона
// (композит ≥ +порога, не просто «не медвежий») и не идёт против bias нейросети.
func TestDecideRevMinCompPosBias(t *testing.T) {
	setup := func(comp, bias float64) Quote {
		q := mkQuote("VSEH", 83, 0, 0, strategy.Buy)
		q.Regime = "боковик"
		q.Strategy = "отскок-уровень"
		q.RVOL = 1.3
		q.StratsMap = map[string]float64{"отскок-уровень": 0.7, "композит": comp, strategy.AIProgName: 0.9}
		q.traceModel = bias
		return q
	}
	cfg := EngineConfig{MaxShare: 0.2, RVOLMin: 0.9, RevMinComp: 0.15, RevMinCompPos: 0.10, RevMinBias: -0.35}

	// VSEH 14.10: композит +0.06 (нейтральный) при bias −0.38 — оба гейта режут;
	// первым срабатывает [rev-фон+] (композит < +0.10).
	if acts := decide(cfg, []Quote{setup(0.06, -0.38)}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("реверс при нейтральном композите +0.06 < +0.10 должен блокироваться [rev-фон+], получили %+v", acts)
	}
	// RNFT 14.10: композит +0.18 проходит [rev-фон+], но bias −0.43 ≤ −0.35 — [rev-bias] режет.
	if acts := decide(cfg, []Quote{setup(0.18, -0.43)}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("реверс при bias −0.43 ≤ −0.35 должен блокироваться [rev-bias], получили %+v", acts)
	}
	// Поддерживающий фон + положительный bias — вход проходит с меткой Rev.
	acts := decide(cfg, []Quote{setup(0.25, 0.1)}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 || !acts[0].Rev {
		t.Fatalf("реверс при композите +0.25 и bias +0.1 должен пройти, получили %+v", acts)
	}
	// Модель не обучена (bias 0) — [rev-bias] молчит, работает только фон.
	if acts := decide(cfg, []Quote{setup(0.25, 0)}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("bias 0 (модель не обучена) не должен блокировать, получили %+v", acts)
	}
	// Оба гейта выключены порогами — прежнее поведение (нейтральный реверс проходит).
	off := cfg
	off.RevMinCompPos, off.RevMinBias = 0, 0
	if acts := decide(off, []Quote{setup(0.06, -0.43)}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("при выключенных гейтах нейтральный реверс должен проходить, получили %+v", acts)
	}
	// Зеркало шорта: реверс-шорт при бычьем композите +0.20 > +0.10 — блок [rev-фон+];
	// при bias +0.40 ≥ +0.35 — блок [rev-bias].
	mkShort := func(comp, bias float64) Quote {
		q := mkSellQuote("TRMK", 91)
		q.Regime = "боковик"
		q.Strategy = "отскок-тренд"
		q.RVOL = 1.3
		q.StratsMap = map[string]float64{"отскок-тренд": -0.7, "композит": comp, strategy.AIProgName: -0.9}
		q.traceModel = bias
		return q
	}
	if acts := decide(cfg, []Quote{mkShort(0.20, 0.1)}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("реверс-шорт при бычьем фоне +0.20 должен блокироваться, получили %+v", acts)
	}
	if acts := decide(cfg, []Quote{mkShort(-0.20, 0.40)}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("реверс-шорт при bias +0.40 должен блокироваться [rev-bias], получили %+v", acts)
	}
}

// TestDecideH1Filter — часовой таймфрейм (MTF-H1): против «чёткого нисходящего»
// часового тренда лонги не открываются (даже ai-early), шорты — против «восходящего».
// Мягкий режим «подтверждение» пропускает вход с RVOL ≥ порога, но с пониженным
// приоритетом в ротации.
func TestDecideH1Filter(t *testing.T) {
	setup := func() Quote {
		q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
		q.Regime = "тренд"
		q.Strategy = "отскок-уровень"
		q.RVOL = 1.5
		q.StratsMap = map[string]float64{"отскок-уровень": 0.7, strategy.AIProgName: 0}
		return q
	}
	cfg := EngineConfig{MaxShare: 0.2, H1Bars: 200, H1ConfirmRvol: 1.2}

	// Блок: H1 нисходящий — лонг отклоняется несмотря на объём.
	bear := setup()
	bear.H1Down = true
	if acts := decide(cfg, []Quote{bear}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("лонг против нисходящего H1 должен блокироваться, получили %+v", acts)
	}
	// ai-early НЕ обходит h1-фильтр: «индикаторы кричат покупай» — и есть ловля ножа.
	aiBear := bear
	aiBear.Strategy = strategy.AIStrategyName
	aiBear.AIStrongBuy = true
	aiBear.StratsMap[strategy.AIStrategyName] = 1.0
	aiCfg := cfg
	aiCfg.AIEarlyEntry = 0.5
	if acts := decide(aiCfg, []Quote{aiBear}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("ai-early не должен обходить h1-фильтр, получили %+v", acts)
	}

	// Мягкий режим: без объёмного подтверждения — блок, с ним — пропуск.
	soft := cfg
	soft.H1Mode = "подтверждение"
	bear.RVOL = 0.9
	if acts := decide(soft, []Quote{bear}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("мягкий режим: RVOL 0.9 < 1.2 — вход против H1 должен блокироваться, получили %+v", acts)
	}
	bear.RVOL = 1.5
	acts := decide(soft, []Quote{bear}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(acts) != 1 || !acts[0].IsBuy {
		t.Fatalf("мягкий режим: вход с RVOL 1.5 должен пройти, получили %+v", acts)
	}

	// Пониженный приоритет: против-H1 кандидат (0.70) проигрывает по тренду (0.65)
	// при лимите в одну новую позицию.
	better := setup()
	better.Ticker = "GAZP"
	better.Score = 0.65
	bear.Score = 0.70
	bear.RVOL = 1.5
	prioCfg := soft
	prioCfg.MaxPositions = 1
	sel := decide(prioCfg, []Quote{bear, better}, map[string]int{}, 100000, 100000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	if len(sel) < 1 || sel[0].Ticker != "GAZP" {
		t.Fatalf("кандидат по тренду должен иметь приоритет над против-H1 (0.70−0.1=0.60 < 0.65), получили %+v", sel)
	}

	// Шорт: H1 восходящий — шорт блокируется (зеркало).
	neutral := setup()
	if acts := decide(cfg, []Quote{neutral}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) == 0 {
		// санити: без H1-фильтров лонг проходит
	}
	shortQ := mkQuote("SBER", 100, 0, 0, strategy.Sell)
	shortQ.Regime = "тренд"
	shortQ.Score = -0.65
	shortQ.Strategy = "ложный-пробой"
	shortQ.RVOL = 1.5
	shortQ.TrendDown = true
	shortQ.HTFDown = true
	shortQ.H1OK = true
	shortQ.StratsMap = map[string]float64{"ложный-пробой": 0.7}
	shortCfg := cfg
	shortCfg.MaxShare = 0.2
	shortCfg.Short = true
	if acts := decide(shortCfg, []Quote{shortQ}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("шорт против восходящего H1 должен блокироваться, получили %+v", acts)
	}
	// Нейтральный H1 не мешает.
	shortQ.H1OK = false
	if acts := decide(shortCfg, []Quote{shortQ}, map[string]int{}, 10000, 10000, constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("шорт при нейтральном H1 должен пройти, получили %+v", acts)
	}
}

// Реверс-байпас «против-ножа» гейтов действует только для входов ПО «ИИ-прогнозу».
// Раньше revL включал ЛЮБОЙ положительный балл «ИИ-прогноза» (прогноз видит рост —
// обычное состояние), и байпас снимал защитные гейты у входов чужих стратегий:
// MDMG 02.10 — вход «ИИ-модуля» BUY 100% при композите −0.09, RVOL 0.72, боковике
// и утреннем часе (revL +0.29 снял ai-min-composite/ai-min-rvol и RVOL-гейт).
func TestDecideReversalBypassOnlyForAIProgWinner(t *testing.T) {
	mk := func(winner string) Quote {
		q := mkQuote("MDMG", 100, 0, 0, strategy.Buy)
		q.Score = 0.6
		q.Indicators = make([]float64, 14)
		q.StratsMap = map[string]float64{
			"композит":              -0.09, // слабо-медвежий фон
			strategy.AIStrategyName: 1.0,   // ИИ-модуль BUY 100%
			strategy.AIProgName:     0.29,  // прогноз видит рост — раньше включал реверс-байпас
		}
		q.RVOL = 0.72 // «сухой» вход: ниже RVOLMin 0.9 и ai-min-rvol 1.2
		q.Strategy = winner
		return q
	}
	cfg := EngineConfig{MaxShare: 0.2, RVOLMin: 0.9, RevMinRvol: 0.5,
		AIMinComposite: 0.1, MinEntryScore: 0.5, CompositeGate: 0.15}
	// Победитель «ИИ-модуль»: реверс-байпас НЕ действует — ИИ-вход при слабом фоне
	// и без объёма блокируется.
	if acts := decide(cfg, []Quote{mk(strategy.AIStrategyName)}, map[string]int{}, 10000, 10000,
		constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatalf("ИИ-вход при композите −0.09 и RVOL 0.72 должен блокироваться (реверс-байпас не для чужих стратегий), получили %+v", acts)
	}
	// Победитель «ИИ-прогноз» — сам реверс-вход: гейты сняты, рев-мин-RVOL 0.72 ≥ 0.5 пройден.
	if acts := decide(cfg, []Quote{mk(strategy.AIProgName)}, map[string]int{}, 10000, 10000,
		constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("реверс-вход по «ИИ-прогноз» должен пройти, получили %+v", acts)
	}
}

// TestDecideMinTurnover — пол абсолютной ликвидности ленты (NKNC 02.10): фантомный
// RVOL «+22×» от базы 1-10 акций не должен вести к входу — медианный оборот ₽/мин
// ниже --min-turnover блокирует новые лонг/шорт; гейт безусловный (реверсы/ai-early
// не байпасят — это вопрос исполнения, не фона). 0 — гейт выключен.
func TestDecideMinTurnover(t *testing.T) {
	mk := func(pm float64) Quote {
		q := mkQuote("NKNC", 45.0, 0, 0, strategy.Buy)
		q.Score = 0.6
		q.RVOL = 22.4     // «всплеск» от нулевой базы
		q.TurnoverPM = pm // медианный оборот ₽/мин
		return q
	}
	decideFn := func(cfg EngineConfig, q Quote) []Action {
		return decide(cfg, []Quote{q}, map[string]int{}, 100_000, 100_000,
			constLot(""), nil, time.Now(), nil, nil, 0, nil, nil, nil)
	}
	cfg := EngineConfig{MaxShare: 0.2, MinTurnover: 20000}
	// Мёртвая лента 30 ₽/мин (NKNC 02.10) — вход блокируется, несмотря на RVOL 22×.
	if acts := decideFn(cfg, mk(30)); len(acts) != 0 {
		t.Fatalf("вход при обороте 30 ₽/мин (< порога 20000) должен блокироваться, получили %+v", acts)
	}
	// Ликвидная бумага 300k ₽/мин — вход проходит.
	if acts := decideFn(cfg, mk(300_000)); len(acts) == 0 {
		t.Fatalf("вход при обороте 300k ₽/мин (≥ порога) не должен блокироваться")
	}
	// Гейт выключен — вход проходит как раньше.
	if acts := decideFn(EngineConfig{MaxShare: 0.2}, mk(30)); len(acts) == 0 {
		t.Fatalf("--min-turnover=0 выключен — вход не должен блокироваться")
	}
	// Реверс-вход (revL) тоже не байпасит пол оборота: вопрос исполнения.
	qRev := mk(30)
	qRev.Score = -0.6
	qRev.StratsMap = map[string]float64{strategy.AIProgName: -0.5}
	if acts := decideFn(cfg, qRev); len(acts) != 0 {
		t.Fatalf("реверс-вход на пустой ленте должен блокироваться полом оборота, получили %+v", acts)
	}
}

// TestDecideGrindExit — «медленное сползание» в контроле прибыли: второй признак
// завершения роста наряду с откатом от вершины. Позиция под доведением ещё в
// прибыли, откат от пика в пределах допуска, но цена УСТОЙЧИВО падает
// ≥ --grind-pct за --grind-mins минут — фиксируем остаток. Шорт — зеркально
// (устойчивый медленный рост). 0 — выключено.
func TestDecideGrindExit(t *testing.T) {
	cfg := EngineConfig{TakeProfit: true, ManageWinners: true, ManageWinPct: 0.008,
		GrindPct: 0.003, GrindMins: 30}
	// Пик далеко (+2%), откат к 101.9 в пределах допуска 0.8% — прежде держали бы.
	// Но за 30 минут цена упала 100.8 → 101.0 (−0.5% ≥ 0.3%) — медленное сползание:
	// фиксируем остаток, не дожидаясь съедания навара.
	q := mkQuote("SBER", 101.0, 90, 120, strategy.Hold)
	q.GrindDrop = -0.005
	wp := map[string]float64{"SBER": 102.0}
	acts := decide(cfg, []Quote{q}, map[string]int{"SBER": 4}, 10000, 10000,
		constLot(""), nil, time.Now(), map[string]float64{"SBER": 100}, nil, 0, wp, nil, nil)
	if len(acts) != 1 || acts[0].IsBuy {
		t.Fatalf("медленное сползание −0.5%%/30м должно фиксировать остаток, получили %+v", acts)
	}
	if len(wp) != 0 {
		t.Fatalf("контроль должен сброситься после выхода по сползанию, получили %v", wp)
	}
	// Сползание есть, но слабее порога (−0.1% < 0.3%): откат от пика (102→101.2,
	// 0.78%) в пределах допуска 0.8% — держим как прежде.
	q2 := mkQuote("SBER", 101.2, 90, 120, strategy.Hold)
	q2.GrindDrop = -0.001
	wp2 := map[string]float64{"SBER": 102.0}
	acts2 := decide(cfg, []Quote{q2}, map[string]int{"SBER": 4}, 10000, 10000,
		constLot(""), nil, time.Now(), map[string]float64{"SBER": 100}, nil, 0, wp2, nil, nil)
	if len(acts2) != 0 || wp2["SBER"] != 102 {
		t.Fatalf("сползание слабее порога должно держаться, получили %+v, пик %v", acts2, wp2)
	}
	// Позиция уже НЕ в прибыли (цена ниже входа) — сползание не триггер: контроль
	// передаётся обычной механике (стоп/тайм-стоп), не продавая в убыток от пика.
	q3 := mkQuote("SBER", 99.9, 90, 120, strategy.Hold)
	q3.GrindDrop = -0.005
	wp3 := map[string]float64{"SBER": 102}
	acts3 := decide(cfg, []Quote{q3}, map[string]int{"SBER": 4}, 10000, 10000,
		constLot(""), nil, time.Now(), map[string]float64{"SBER": 100}, nil, 0, wp3, nil, nil)
	if len(acts3) != 0 || wp3["SBER"] != 0 {
		t.Fatalf("сползание ниже входа не должно продавать от пика (обычная механика), получили %+v пик %v", acts3, wp3)
	}
	// Выключено (GrindPct=0): сползание −0.5%/30м есть, но откат от пика в допуске —
	// держим как прежде (триггер выключен).
	cfgOff := cfg
	cfgOff.GrindPct = 0
	q4 := mkQuote("SBER", 101.2, 90, 120, strategy.Hold)
	q4.GrindDrop = -0.005
	wp4 := map[string]float64{"SBER": 102.0}
	acts4 := decide(cfgOff, []Quote{q4}, map[string]int{"SBER": 4}, 10000, 10000,
		constLot(""), nil, time.Now(), map[string]float64{"SBER": 100}, nil, 0, wp4, nil, nil)
	if len(acts4) != 0 {
		t.Fatalf("--grind-pct=0 выключен — держим как прежде, получили %+v", acts4)
	}

	// ШОРТ-зеркало: под контролем (дно 98), в прибыли, но цена медленно растёт
	// +0.5% за период — покрываем остаток.
	cfgS := cfg
	cfgS.Short = true
	qs := mkSellQuote("SBER", 98.5)
	qs.Signal = strategy.Hold
	qs.GrindDrop = 0.005
	wps := map[string]float64{"SBER": 98.0}
	actsS := decide(cfgS, []Quote{qs}, map[string]int{"SBER": -4}, 10000, 10000,
		constLot(""), nil, time.Now(), map[string]float64{"SBER": 100}, nil, 0, wps, nil, nil)
	if len(actsS) != 1 || !actsS[0].IsBuy || !actsS[0].Cover {
		t.Fatalf("медленный рост против шорта должен покрывать остаток, получили %+v", actsS)
	}
}

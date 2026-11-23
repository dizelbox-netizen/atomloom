package edge

// Файл exit.go — Фаза 8.3 аудита: движок симуляции ПРАВИЛ ВЫХОДА для точек
// срабатываний на старших ТФ (60м/1440м). Задача: проверить, конвертируется ли
// чистый эдж входа (фаза 8.2) в прибыльную торговлю доступными правилами
// выхода при ЗАМОРОЖЕННЫХ входах. Вход — по закрытию сигнального бара (как в
// 8.2), дальше сделка ведётся по барам того же ТФ: стоп, цель, трейлинг или
// удержание до конца горизонта. Бар-внутренний порядок консервативен: при
// касании в одном баре и стопа, и цели — ХУДШИЙ исход (стоп); при гэпе мимо
// стопа/цели исполнение — по цене открытия бара.
//
// Сетки стоп/цель/трейлинг перебираются ЭТАПАМИ (не полным кроссом): A — стоп
// (база + 4 множителя ATR + 3 фикс-процента), B — цель на лучшем стопе, C —
// трейлинг на лучшем (стоп, цель). Метод и фактическое число проверенных
// конфигураций фиксируются в отчёте (поправка Бонферрони по ним).

import (
	"math"
	"sort"
	"time"

	"tradertip/internal/moex"
)

// Причины выхода из сделки. Трейл-стоп выделен ОТДЕЛЬНО от исходного стопа
// (требование ТЗ 8.3 п.5: доли выходов по стопу/цели/горизонту/трейлингу).
const (
	ExitReasonStop    = 0 // исходный стоп (не подтянут трейлом)
	ExitReasonTrail   = 1 // трейлинг-стоп (подтянут за ходом после активации)
	ExitReasonTake    = 2 // цель (по множителю R)
	ExitReasonHorizon = 3 // дожили до закрытия последнего бара горизонта
)

// ExitCfg — одно правило выхода: стоп + цель + трейлинг + горизонт удержания.
// Семантика: R (риск сделки) = ширина стопа в долях цены.
type ExitCfg struct {
	Name string // человекочитаемое имя конфигурации (для отчёта)
	// Стоп: ИЛИ множитель ATR(20) на баре входа, ИЛИ фикс-процент цены
	// (StopPct > 0 имеет приоритет). 0/0 — стопа нет (чистое удержание).
	StopATR float64
	StopPct float64
	// Цель: TakeR × R от цены входа. 0 — цели нет.
	TakeR float64
	// Трейлинг: TrailATR × ATR(20) подтягивает стоп за ценой после достижения
	// TrailAfterR × R (по закрытиям). 0 — трейлинга нет.
	TrailATR    float64
	TrailAfterR float64
	// HoldDays — горизонт в ТОРГОВЫХ днях (как в паре фазы 8.2).
	HoldDays int
}

// Exited — результат симуляции одной сделки.
type Exited struct {
	Price  float64 // цена выхода
	Reason int     // ExitReason*
	Bar    int     // индекс бара выхода (вход — бар i; Bar > i)
	Ret    float64 // брутто-доходность, % со знаком направления
}

// stopConfigs — значение `base` для этапа A: база (без стопа + цели) + стопы.
// Возвращаются конфигурации стопов для заданного имени пары и горизонта.
func stopConfigs(name string, hold int) []ExitCfg {
	cs := make([]ExitCfg, 0, 1+4+3)
	// База: удержание до конца горизонта без стопа/цели/трейла.
	cs = append(cs, ExitCfg{Name: "удержание", HoldDays: hold})
	for _, a := range []float64{0.5, 1.0, 1.5, 2.0} {
		nm := "стоп 0.5×ATR"
		if a != 0.5 {
			nm = "стоп " + oneFloat(a) + "×ATR"
		}
		cs = append(cs, ExitCfg{Name: name + " " + nm, StopATR: a, HoldDays: hold})
	}
	for _, p := range []float64{0.03, 0.05, 0.08} {
		cs = append(cs, ExitCfg{Name: name + " стоп " + oneFloat(p*100) + "%", StopPct: p, HoldDays: hold})
	}
	return cs
}

// takeConfigs — этап B: цель на заданном (выбранном в этапе A) стопе.
func takeConfigs(base ExitCfg) []ExitCfg {
	out := make([]ExitCfg, 0, 4)
	for _, r := range []float64{1.0, 1.5, 2.0, 3.0} {
		c := base
		c.TakeR = r
		c.Name = base.Name + ", цель " + oneFloat(r) + "R"
		out = append(out, c)
	}
	return out
}

// trailConfigs — этап C: трейлинг на заданном (выбранном в этапе B) стопе+цели.
func trailConfigs(base ExitCfg) []ExitCfg {
	out := make([]ExitCfg, 0, 3)
	for _, t := range []float64{0.5, 1.0, 2.0} {
		c := base
		c.TrailATR = t
		c.TrailAfterR = 1
		c.Name = base.Name + ", трейл " + oneFloat(t) + "×ATR"
		out = append(out, c)
	}
	return out
}

// oneFloat — формат вещественного «0.5»/«1.5» без лишних нулей.
func oneFloat(v float64) string {
	if v == float64(int(v)) {
		return itoa(int(v))
	}
	neg := v < 0
	if neg {
		v = -v
	}
	whole := int(v)
	frac := int(math.Round((v - float64(whole)) * 10))
	s := itoa(whole) + "." + string(byte('0'+frac))
	if neg {
		s = "-" + s
	}
	return s
}

// atrOf — ATR на баре i по последним period барам (в абсолютной цене; формула
// пакета strategy.ATR: простая средняя TrueRange последних period баров, не
// сглаживание Уайлдера — формула пакета задокументирована и заморожена).
func atrOf(cs []moex.Candle, i, period int) float64 {
	if period <= 0 || i < period || i >= len(cs) {
		return math.NaN()
	}
	sum := 0.0
	for k := i - period + 1; k <= i; k++ {
		tr := trueRange(cs, k)
		if math.IsNaN(tr) {
			return math.NaN()
		}
		sum += tr
	}
	return sum / float64(period)
}

// trueRange — истинный диапазон бара k (High−Low и |High/Low − prevClose|).
func trueRange(cs []moex.Candle, k int) float64 {
	if k < 0 || k >= len(cs) {
		return math.NaN()
	}
	prevClose := cs[k].Close
	if k > 0 {
		prevClose = cs[k-1].Close
	}
	hl := cs[k].High - cs[k].Low
	hc := math.Abs(cs[k].High - prevClose)
	lc := math.Abs(cs[k].Low - prevClose)
	m := hl
	if hc > m {
		m = hc
	}
	if lc > m {
		m = lc
	}
	return m
}

// SimulateExit — сделка по одной точке: вход по закрытию бара i (направление
// dir), выход по правилу cfg на барах (i, lastBar] того же ТФ. Возвращает
// Exited и flag ok=false, если данных на горизонт не хватает или бар битый.
//
// Порядок в баре консервативен (ТЗ): сначала стоп (в т.ч. трейлинг-стоп),
// потом цель — одновременное касание в одном баре = ХУДШИЙ исход (стоп). Трейл
// активируется по close ≥ TrailAfterR×R и подтягивает стоп за максимумом
// закрытий (− TrailATR×ATR). При гэпе мимо стопа/цели исполнение — по open.
func SimulateExit(cs []moex.Candle, dx dayIndexer, i, dir int, cfg ExitCfg) (Exited, bool) {
	var e Exited
	if i < 0 || i+1 >= len(cs) {
		return e, false
	}
	return simulateExitAt(cs, dx, i, dir, cfg, cs[i].Close, i+1)
}

// SimulateExitOpenNext — Фаза 8.4: сделка с РЕАЛЬНЫМ таймингом входа. Сигнал по
// закрытию бара i (день D) формируется уже ПОСЛЕ торгов, поэтому позиция
// открывается только на следующей сессии — по цене ОТКРЫТИЯ бара i+1 (день
// D+1). Допущение 8.3 «вход по close сигнального бара» не платит гэпы D→D+1;
// здесь вход — open следующего бара, и стоп/цель считаются от этой реальной
// цены. Бар i+1 сканируется с момента входа (касание стоп/цели в день
// открытия учитывается — консервативно, как в остальном симуляторе).
func SimulateExitOpenNext(cs []moex.Candle, dx dayIndexer, i, dir int, cfg ExitCfg) (Exited, bool) {
	var e Exited
	if i < 0 || i+1 >= len(cs) {
		return e, false
	}
	return simulateExitAt(cs, dx, i, dir, cfg, cs[i+1].Open, i+1)
}

// simulateExitAt — общий движок сделки по одной точке: вход по цене entry
// (направление dir), выход по правилу cfg на барах [scanFrom, lastBar] того же
// ТФ. Используется входом «по закрытию сигнального бара» (SimulateExit,
// допущение 8.3) и входом «по открытию следующей сессии» (SimulateExitOpenNext).
func simulateExitAt(cs []moex.Candle, dx dayIndexer, i, dir int, cfg ExitCfg, entry float64, scanFrom int) (Exited, bool) {
	var e Exited
	if i < 0 || i+1 >= len(cs) || cfg.HoldDays <= 0 {
		return e, false
	}
	if entry <= 0 || math.IsNaN(entry) {
		return e, false
	}
	if i < 0 || i >= len(dx.dayByBar) {
		return e, false
	}
	b := i + 1
	if scanFrom > b {
		b = scanFrom
	}
	// Горизонт: последний бар торгового дня day(i)+HoldDays.
	target := dx.dayByBar[i] + cfg.HoldDays
	if target >= dx.nDays {
		return e, false
	}
	last := dx.lastOf[target]
	if last < 0 || last >= len(cs) {
		return e, false
	}

	// Ширина стопа в долях цены (R).
	stopWidth := 0.0
	if cfg.StopPct > 0 {
		stopWidth = cfg.StopPct
	} else if cfg.StopATR > 0 {
		a := atrOf(cs, i, 20)
		if math.IsNaN(a) || a <= 0 {
			return e, false
		}
		stopWidth = a / entry * cfg.StopATR
	}
	if stopWidth > 0.90 {
		stopWidth = 0.90
	}

	var initStop, take float64
	if stopWidth > 0 {
		initStop = entry * (1 - float64(dir)*stopWidth)
		if cfg.TakeR > 0 {
			if dir > 0 {
				take = entry * (1 + cfg.TakeR*stopWidth)
			} else {
				take = entry * (1 - cfg.TakeR*stopWidth)
			}
		}
	}

	// Трейлинг.
	trailWidth := 0.0
	trailTrigger := math.NaN()
	if cfg.TrailATR > 0 {
		a := atrOf(cs, i, 20)
		if !math.IsNaN(a) && a > 0 {
			trailWidth = cfg.TrailATR * a
		}
		if stopWidth > 0 && trailWidth > 0 {
			after := cfg.TrailAfterR
			if after <= 0 {
				after = 1
			}
			if dir > 0 {
				trailTrigger = entry * (1 + after*stopWidth)
			} else {
				trailTrigger = entry * (1 - after*stopWidth)
			}
		}
	}
	peak := entry
	trailOn := false

	for ; b <= last; b++ {
		c := cs[b]
		if c.High < c.Low || c.Close <= 0 || math.IsNaN(c.Close) {
			continue
		}
		// Экстремум по закрытиям; активация трейла по закрытию за триггером.
		if dir > 0 {
			if c.Close > peak {
				peak = c.Close
			}
			if !math.IsNaN(trailTrigger) && c.Close >= trailTrigger {
				trailOn = true
			}
		} else {
			if c.Close < peak {
				peak = c.Close
			}
			if !math.IsNaN(trailTrigger) && c.Close <= trailTrigger {
				trailOn = true
			}
		}

		// Активный стоп: исходный или подтянутый трейлом.
		effStop := initStop
		if trailOn && trailWidth > 0 {
			if dir > 0 {
				if ts := peak - trailWidth; ts > effStop {
					effStop = ts
				}
			} else if ts := peak + trailWidth; ts < effStop {
				effStop = ts
			}
		}

		// Эпсилон касаний: R в долях/цене вычисляется арифметикой с плавающей
		// точкой (напр. 2×0.05×100 = 110.00000000000001), бар «ровно на уровне»
		// не должен разминаться с триггером.
		eps := math.Abs(entry) * 1e-9

		// 1) Стоп — проверен раньше цели (худший исход при касании обоих).
		// Причина выхода: ТРЕЙЛ, если стоп уже подтянут трейлингом выше исходного
		// (см. TestExitTrailingPullsStopAfter1R); иначе — исходный стоп.
		if stopWidth > 0 && effStop > 0 {
			reason := ExitReasonStop
			if trailOn && effStop > initStop {
				reason = ExitReasonTrail
			}
			if dir > 0 && c.Low <= effStop+eps {
				e.Price, e.Reason, e.Bar = c.Open, reason, b
				if c.Open > effStop {
					e.Price = effStop
				}
				e.Ret = (e.Price/entry - 1) * 100
				return e, true
			}
			if dir < 0 && c.High >= effStop-eps {
				e.Price, e.Reason, e.Bar = c.Open, reason, b
				if c.Open < effStop {
					e.Price = effStop
				}
				e.Ret = (1 - e.Price/entry) * 100
				return e, true
			}
		}
		// 2) Цель.
		if cfg.TakeR > 0 && stopWidth > 0 {
			if dir > 0 && c.High >= take-eps {
				e.Price, e.Reason, e.Bar = c.Open, ExitReasonTake, b
				if c.Open < take {
					e.Price = take
				}
				e.Ret = (e.Price/entry - 1) * 100
				return e, true
			}
			if dir < 0 && c.Low <= take+eps {
				e.Price, e.Reason, e.Bar = c.Open, ExitReasonTake, b
				if c.Open > take {
					e.Price = take
				}
				e.Ret = (1 - e.Price/entry) * 100
				return e, true
			}
		}
	}
	// Дожили до горизонта: выход по закрытию последнего бара.
	e.Price, e.Reason, e.Bar = cs[last].Close, ExitReasonHorizon, last
	if e.Price > 0 {
		if dir > 0 {
			e.Ret = (e.Price/entry - 1) * 100
		} else {
			e.Ret = (1 - e.Price/entry) * 100
		}
	}
	return e, true
}

// ExitStats — статистика серии сделок по одному правилу выхода.
type ExitStats struct {
	Config  ExitCfg   `json:"config"`
	N       int       `json:"n"`
	MeanBru float64   `json:"meanBru"` // % на сделку, брутто
	MeanNet float64   `json:"meanNet"` // % на сделку после издержек (агрессивный круг)
	MeanPsv float64   `json:"meanPsv"` // % после пассивного входа (полспреда, 0.15%)
	TNet    float64   `json:"tNet"`    // t-статистика net
	Median  float64   `json:"median"`
	WinRate float64   `json:"winRate"` // доля положительных, %
	PF      float64   `json:"pf"`      // profit factor (сумма побед / |сумма поражений|)
	AvgWin  float64   `json:"avgWin"`
	AvgLoss float64   `json:"avgLoss"`
	MaxDD   float64   `json:"maxDD"` // макс. просадка серии (кумулятивная ∑ net), %
	ByStop  int       `json:"byStop"`
	ByTake  int       `json:"byTake"`
	ByHor   int       `json:"byHorizon"`
	ByTrail int       `json:"byTrail"`
	HoldMed float64   `json:"holdMed"` // медиана удержания, торговые дни
	Rets    []float64 `json:"-"`       // net-доходности (для годов/месяцев/WF)
	Days    []string  `json:"-"`       // дата входа по сделке (для разбивок)
}

// winSet — результат серии, отсечённый по году/месяцу (для устойчивости).
type winSet struct {
	label string
	n     int
	mean  float64
	sign  float64 // t-статистика
}

// SimulateSeries — симулирует все точки одним правилом выхода при издержках
// roundTrip % на круг. Точка, у которой горизонт за историей, в выборку НЕ
// входит (как NaN-форварды 8.2). t статистика — mean / (std/√n).
//
// Допущение о тайминге входа выбирается функцией sim: SimulateExit (вход по
// закрытию сигнального бара — методика 8.3) либо SimulateExitOpenNext (вход по
// открытию следующей сессии — реальный тайминг фазы 8.4).
func SimulateSeries(csMap map[string][]moex.Candle, dxMap map[string]dayIndexer, pts []TFLongPoint, cfg ExitCfg, roundTrip, passive float64) *ExitStats {
	return simulateSeries(csMap, dxMap, pts, cfg, roundTrip, passive, SimulateExit, true)
}

// SimulateSeriesOpenNext — Фаза 8.4: как SimulateSeries, но входить по РЕАЛЬНОМУ
// таймингу (SimulateExitOpenNext) — цене открытия следующего торгового дня. Те же
// издержки и горизонт — разница против 8.3 даёт «цену допущения»: 8.3 считала
// вход по закрытию сигнального бара и не платила гэпы D→D+1.
func SimulateSeriesOpenNext(csMap map[string][]moex.Candle, dxMap map[string]dayIndexer, pts []TFLongPoint, cfg ExitCfg, roundTrip, passive float64) *ExitStats {
	return simulateSeries(csMap, dxMap, pts, cfg, roundTrip, passive, SimulateExitOpenNext, true)
}

// SimulateSeriesFor — SimulateSeries над свечами как есть: индекс торговых дней
// строится внутри (обёртка для внешних CLI фазы 8.4 — им не нужен внутренний
// тип dayIndexer).
func SimulateSeriesFor(candles map[string][]moex.Candle, pts []TFLongPoint, cfg ExitCfg, roundTrip, passive float64) *ExitStats {
	return simulateSeries(candles, indexAllDays(candles), pts, cfg, roundTrip, passive, SimulateExit, true)
}

// SimulateSeriesOpenNextFor — SimulateSeriesOpenNext над свечами как есть (см.
// SimulateSeriesFor): вход по открытию следующего торгового дня.
func SimulateSeriesOpenNextFor(candles map[string][]moex.Candle, pts []TFLongPoint, cfg ExitCfg, roundTrip, passive float64) *ExitStats {
	return simulateSeries(candles, indexAllDays(candles), pts, cfg, roundTrip, passive, SimulateExitOpenNext, true)
}

// SimulateSeriesDirFor — SimulateSeriesFor по ОДНОМУ направлению (фаза 8.4,
// шаг 4): свинг-профиль длинный (лонги), а 8.3 замеряла пары по обеим сторонам
// (dir=−1 — шорты смешивались в статистику). dir = +1 — только лонги, −1 — только
// шорты. Эталон для сравнения с корзинной корзиной обязан быть на той же стороне.
func SimulateSeriesDirFor(candles map[string][]moex.Candle, pts []TFLongPoint, cfg ExitCfg, roundTrip, passive float64, dir int) *ExitStats {
	var sel []TFLongPoint
	for _, p := range pts {
		if p.Dir == dir {
			sel = append(sel, p)
		}
	}
	return simulateSeries(candles, indexAllDays(candles), sel, cfg, roundTrip, passive, SimulateExit, true)
}

// SimulateSeriesDirOpenNextFor — длинная версия SimulateSeriesDirFor с РЕАЛЬНЫМ
// таймингом входа (SimulateExitOpenNext) — для пар шага 3.
func SimulateSeriesDirOpenNextFor(candles map[string][]moex.Candle, pts []TFLongPoint, cfg ExitCfg, roundTrip, passive float64, dir int) *ExitStats {
	var sel []TFLongPoint
	for _, p := range pts {
		if p.Dir == dir {
			sel = append(sel, p)
		}
	}
	return simulateSeries(candles, indexAllDays(candles), sel, cfg, roundTrip, passive, SimulateExitOpenNext, true)
}

// ExitTrade — одна сделка направления с длительностью удержания (фаза 8.5, шаг 3):
// для расчёта платы за перенос шорт-позиции (маржинальная ставка на занятый объём)
// нужен срок позиции в ТОРГОВЫХ днях, привязанный к исходной точке. Ret — БРУТТО
// доходность (% со знаком направления, без издержек): плата за перенос вычитается
// отдельно, чтобы не смешивать базу (обе меры % от notional, плечо 1).
type ExitTrade struct {
	EntryDay     string  `json:"entry_day"`
	ExitDay      string  `json:"exit_day"`
	CalendarDays int     `json:"calendar_days"`
	Ticker       string  `json:"ticker"`
	Day          string  `json:"day"`    // дата сигнального бара (входа по close / open D+1)
	Dir          int     `json:"dir"`    // +1 лонг, −1 шорт
	Hold         int     `json:"hold"`   // удержание в торговых днях: e.Bar − p.Bar (1440: бар = день)
	Ret          float64 `json:"ret"`    // брутто-доходность, % на notional
	Reason       int     `json:"reason"` // ExitReason* (стоп/цель/горизонт/трейл)
}

// SimulateSeriesDirTradesFor — сделки одного направления ПОШТУЧНО с длительностью
// удержания (фаза 8.5): то же выделение dir, что SimulateSeriesDirFor/OpenNext, но
// возвращает список ExitTrade вместо агрегата, чтобы внешний клиент мог вычесть
// пер-сделочную плату за перенос шорта. openNext=true — вход по открытию следующего
// торгового дня (реальный тайминг 8.4), false — по закрытию сигнального бара (8.3).
// Несделанные (битые бары/нехватка горизонта) пропускаются, как в simulateSeries.
func SimulateSeriesDirTradesFor(candles map[string][]moex.Candle, pts []TFLongPoint, cfg ExitCfg, roundTrip, passive float64, dir int, openNext bool) []ExitTrade {
	out := make([]ExitTrade, 0, len(pts)/4)
	dxMap := indexAllDays(candles)
	for _, p := range pts {
		if p.Dir != dir {
			continue
		}
		cs := candles[p.Ticker]
		if len(cs) == 0 {
			continue
		}
		dx, ok := dxMap[p.Ticker]
		if !ok {
			dx = indexDays(cs)
			dxMap[p.Ticker] = dx
		}
		var e Exited
		if openNext {
			var ok2 bool
			e, ok2 = SimulateExitOpenNext(cs, dx, p.Bar, p.Dir, cfg)
			if !ok2 || math.IsNaN(e.Ret) {
				continue
			}
		} else {
			var ok2 bool
			e, ok2 = SimulateExit(cs, dx, p.Bar, p.Dir, cfg)
			if !ok2 || math.IsNaN(e.Ret) {
				continue
			}
		}
		// Удержание в ТОРГОВЫХ днях: вход — день D+1 (бар i+1), выход — день
		// dayByBar[e.Bar]. Разность ДНЕЙ (а не баров): на многобаровом ТФ внутри дня
		// баров можно накопить больше, чем дней позиции. На 1440 1 бар = 1 день.
		hold := dx.dayByBar[e.Bar] - dx.dayByBar[p.Bar]
		if hold < 1 {
			hold = 1 // позиция хотя бы день (вход D+1) даже при выходе в тот же день
		}
		entryBar := p.Bar
		if openNext {
			entryBar++
		}
		entryDay, exitDay := cs[entryBar].Begin.Format("2006-01-02"), cs[e.Bar].Begin.Format("2006-01-02")
		start, _ := time.Parse("2006-01-02", entryDay)
		end, _ := time.Parse("2006-01-02", exitDay)
		calendarDays := int(end.Sub(start).Hours() / 24)
		out = append(out, ExitTrade{Ticker: p.Ticker, Day: p.Day, Dir: p.Dir, Hold: hold, Ret: e.Ret, Reason: e.Reason,
			EntryDay: entryDay, ExitDay: exitDay, CalendarDays: calendarDays})
	}
	return out
}

// SimulatePassiveFillFor — SimulatePassiveFill над свечами как есть: индекс дней
// строится внутри (обёртка для внешних CLI).
func SimulatePassiveFillFor(candles map[string][]moex.Candle, pts []TFLongPoint, cfg ExitCfg, passive float64) (filled int, rate float64, stat *ExitStats) {
	return SimulatePassiveFill(candles, indexAllDays(candles), pts, cfg, passive)
}

// indexAllDays — индекс торговых дней всех бумаг карты (день = дата МСК).
func indexAllDays(candles map[string][]moex.Candle) map[string]dayIndexer {
	out := make(map[string]dayIndexer, len(candles))
	for tk, cs := range candles {
		out[tk] = indexDays(cs)
	}
	return out
}

func simulateSeries(csMap map[string][]moex.Candle, dxMap map[string]dayIndexer, pts []TFLongPoint, cfg ExitCfg, roundTrip, passive float64, sim func(cs []moex.Candle, dx dayIndexer, i, dir int, cfg ExitCfg) (Exited, bool), holdMedian bool) *ExitStats {
	st := &ExitStats{Config: cfg}
	nets := make([]float64, 0, len(pts)/8)
	brus := make([]float64, 0, len(pts)/8)
	for _, p := range pts {
		cs := csMap[p.Ticker]
		if len(cs) == 0 {
			continue
		}
		dx, ok := dxMap[p.Ticker]
		if !ok {
			dx = indexDays(cs)
			dxMap[p.Ticker] = dx
		}
		e, ok := sim(cs, dx, p.Bar, p.Dir, cfg)
		if !ok || math.IsNaN(e.Ret) {
			continue
		}
		brus = append(brus, e.Ret)
		net := e.Ret - roundTrip
		nets = append(nets, net)
		st.Rets = append(st.Rets, net)
		st.Days = append(st.Days, p.Day)
		st.N++
		switch e.Reason {
		case ExitReasonTrail:
			st.ByTrail++
		case ExitReasonStop:
			st.ByStop++
		case ExitReasonTake:
			st.ByTake++
		default:
			st.ByHor++
		}
	}
	if st.N == 0 {
		return st
	}
	stats := tfStatOf(brus)
	st.MeanBru = stats.Mean
	st.MeanNet = meanOf(nets)
	st.TNet = tOf(nets)
	st.MeanPsv = st.MeanBru - passive
	srt := make([]float64, len(nets))
	copy(srt, nets)
	sort.Float64s(srt)
	st.Median = srt[len(srt)/2]
	wins, losses := 0, 0.0
	sumWin, sumLoss := 0.0, 0.0
	for _, v := range nets {
		if v > 0 {
			wins++
			sumWin += v
		} else if v < 0 {
			losses++
			sumLoss -= v
		}
	}
	st.WinRate = float64(wins) / float64(st.N) * 100
	if wins > 0 {
		st.AvgWin = sumWin / float64(wins)
	}
	if losses > 0 {
		st.AvgLoss = -sumLoss / float64(losses)
	}
	if sumLoss > 0 {
		st.PF = sumWin / sumLoss
	}
	// Макс. просадка серии: излом от пика кумулятивной суммы net (равновесные).
	peak, cum, maxDD := 0.0, 0.0, 0.0
	for _, v := range nets {
		cum += v
		if cum > peak {
			peak = cum
		}
		if peak-cum > maxDD {
			maxDD = peak - cum
		}
	}
	st.MaxDD = maxDD
	if holdMedian {
		st.HoldMed = medianHoldSim(csMap, dxMap, pts, cfg, sim)
	}
	return st
}

func meanOf(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := 0.0
	for _, x := range v {
		s += x
	}
	return s / float64(len(v))
}

// tOf — t-статистика среднего (mean / (std/√n)); std — по выборке (ddof=1).
func tOf(v []float64) float64 {
	if len(v) < 2 {
		return 0
	}
	m := meanOf(v)
	sumSq := 0.0
	for _, x := range v {
		sumSq += (x - m) * (x - m)
	}
	variance := sumSq / float64(len(v)-1)
	if variance <= 0 {
		return 0
	}
	return m / math.Sqrt(variance/float64(len(v)))
}

// SimulatePassiveFill — пассивный вход лимиткой: сделка засчитывается только
// если бар i+1 коснулся цены входа (лонг: low ≤ entry; шорт: high ≥ entry),
// иначе «нет сделки» (эдж не засчитывается). Возвращает число исполненных и
// долю исполнения. Сама сделка дальше симулируется обычным правилом cfg с
// издержками passive % на круг (вход по лимитке entry).
func SimulatePassiveFill(csMap map[string][]moex.Candle, dxMap map[string]dayIndexer, pts []TFLongPoint, cfg ExitCfg, passive float64) (filled int, rate float64, stat *ExitStats) {
	stat = &ExitStats{Config: cfg}
	net := 0.0
	var nets []float64
	total := 0
	for _, p := range pts {
		cs := csMap[p.Ticker]
		if len(cs) == 0 {
			continue
		}
		dx := dxMap[p.Ticker]
		if p.Bar < 0 || p.Bar+1 >= len(cs) {
			continue
		}
		total++
		entry := cs[p.Bar].Close
		if entry <= 0 {
			continue
		}
		next := cs[p.Bar+1]
		// Касание лимитки на баре i+1.
		hit := (p.Dir > 0 && next.Low <= entry) || (p.Dir < 0 && next.High >= entry)
		if !hit {
			continue // нет сделки — не исполнена
		}
		e, ok := SimulateExit(cs, dx, p.Bar, p.Dir, cfg)
		if !ok {
			continue
		}
		_ = e
		nets = append(nets, e.Ret-passive)
		net += e.Ret - passive
	}
	filled = len(nets)
	if total > 0 {
		rate = float64(filled) / float64(total)
	}
	if len(nets) == 0 {
		stat.MeanNet = 0
		return filled, rate, stat
	}
	stats := tfStatOf(nets)
	stat.N = len(nets)
	stat.MeanNet = stats.Mean
	stat.TNet = tOf(nets)
	// Минимальная сводка (PF/медиана) для отчёта о пассивном входе.
	srt := make([]float64, len(nets))
	copy(srt, nets)
	sort.Float64s(srt)
	stat.Median = srt[len(srt)/2]
	wins, sumWin, sumLoss := 0, 0.0, 0.0
	for _, v := range nets {
		if v > 0 {
			wins++
			sumWin += v
		} else if v < 0 {
			sumLoss -= v
		}
	}
	if wins > 0 && len(nets) > 0 {
		stat.WinRate = float64(wins) / float64(len(nets)) * 100
	}
	if sumLoss > 0 {
		stat.PF = sumWin / sumLoss
	}
	return filled, rate, stat
}

// medianHoldSim — медианное время удержания в ТОРГОВЫХ днях: по ВСЕМ
// исполнившимся сделкам тем же правилом выхода (выход стопом/целью/горизонтом —
// как фактически), без точек с нехваткой данных. Тайминг входа — функцией sim
// (та же, что в симуляции серии), чтобы удержание соответствовало способу входа.
func medianHoldSim(csMap map[string][]moex.Candle, dxMap map[string]dayIndexer, pts []TFLongPoint, cfg ExitCfg, sim func(cs []moex.Candle, dx dayIndexer, i, dir int, cfg ExitCfg) (Exited, bool)) float64 {
	var holds []float64
	for _, p := range pts {
		cs := csMap[p.Ticker]
		if len(cs) == 0 {
			continue
		}
		dx := dxMap[p.Ticker]
		e, ok := sim(cs, dx, p.Bar, p.Dir, cfg)
		if !ok {
			continue
		}
		if e.Bar >= 0 && e.Bar < len(dx.dayByBar) {
			holds = append(holds, float64(dx.dayByBar[e.Bar]-dx.dayByBar[p.Bar]))
		}
	}
	if len(holds) == 0 {
		return 0
	}
	sort.Float64s(holds)
	return holds[len(holds)/2]
}

// breakdownExit — среднее net по ключу (год/месяц/тикер/направление).
type breakdownExit struct {
	Key   string  `json:"key"`
	N     int     `json:"n"`
	MeanN float64 `json:"meanNet"`
	T     float64 `json:"t"`
}

// BreakdownExit — expectancy net по ключу для серии сделок правила cfg.
func BreakdownExit(pts []TFLongPoint, nets []float64, days []string, key func(p TFLongPoint) string) []breakdownExit {
	agg := map[string][]float64{}
	for i, p := range pts {
		if i >= len(nets) || i >= len(days) {
			break
		}
		k := key(p)
		agg[k] = append(agg[k], nets[i])
	}
	var out []breakdownExit
	for k, vals := range agg {
		st := tfStatOf(vals)
		out = append(out, breakdownExit{Key: k, N: st.N, MeanN: st.Mean, T: st.T})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].MeanN > out[j].MeanN })
	return out
}

// configsChecked — фактическое число проверенных конфигураций (15 на пару:
// база + 7 стопов + 4 цели + 3 трейла) — для поправки Бонферрони.
const ConfigsPerPair = 15

// MinExitN — минимум сделок на комбинацию для вердикта (дисциплина фазы).
const MinExitN = 30

// Файл tune_grid_web.go — фоновый грид-перебор параметров торговли по накопленным
// live-данным (кнопка «Подобрать сейчас» на /auto-tune). По запросу пользователя
// (05.10.2026):
//   - эмуляция корзинной торговли (RunBasket) на локальных 1-минутных raw-барах,
//     накопленных live-сбором, с реплеем ТЕКУЩЕЙ нейросети «ИИ-модуль» (internal/
//     aistrat — та же модель, что обучается в реальном времени; ИИ2-прогноз питона
//     статичен и в историческую симуляцию честно не включается);
//   - перебор ВСЕХ комбинаций параметров: числовые с шагом 0.1, флаговые true/false;
//     после поиска наилучшей — уточнение вокруг выбранной с шагом 0.01 в ±0.05;
//   - портфель симуляции 10 000 000 ₽;
//   - «умная» настройка: после лучшей глобальной комбинации — пер-ячеечный
//     контрфакт (тикер × час × режим) по сделкам лучшего прогона: для каждой ячейки
//     подбирается свой min-score (порог балла входа), а агрегаты фиксируются по
//     осям «тикер …» и ячейкам контекста живого провайдера самонастройки;
//   - прогресс: всего комбинаций / выполнено / оценка оставшегося времени; отмена;
//   - динамический отчёт в стиле страницы «Аналитика» (метрики, кривая по дням,
//     топ комбинаций, пер-тикерная таблица) и кнопка «Закрепить как автонастроенную».
//
// Инварианты системы самонастройки соблюдены: применение — только ужесточение
// против флаговых дефолтов (ослабляющие рекомендации отчёта помечаются честно),
// каждая корректировка пишется в param_journal.jsonl с причиной.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/backtest"
	"tradertip/internal/moex"
	"tradertip/internal/regime"
	"tradertip/internal/strategy"
	"tradertip/internal/tune"
)

// gridPortfolio — номинал портфеля симуляции (решение пользователя 05.10.2026).
const gridPortfolio = 10_000_000.0

// gridAxisDef — ось перебора: числа (шаг 0.1 или осмысленный), флаги (true/false),
// целые. Core — участвует в картезианском переборе этапа 1; остальные — в
// координатных раундах вокруг лучшей (этап 2). RefineSpan/RefineStep — уточнение
// этапа 3 (±span шагом step; 0 — не уточняется).
type gridAxisDef struct {
	Name       string
	Core       bool
	Floats     []float64
	Bools      []bool
	Ints       []int
	Get        func(c gridCombo) float64
	SetF       func(c *gridCombo, v float64)
	SetB       func(c *gridCombo, v bool)
	SetI       func(c *gridCombo, v int)
	RefineSpan float64
	RefineStep float64
	Format     func(v float64) string // для человекочитаемой строки (доли → %)
}

func gridPct(v float64) string { return fmt.Sprintf("%.1f%%", v*100) }

// gridAxesAll — ВСЕ настраиваемые оси (значения охватывают живые дефолты движка).
// full=false — «быстрый» режим: ядро 5 осей (864 комбинации), остальные —
// координатными раундами. full=true — «полный»: ядро 10 осей (62 208 комбинаций,
// десятки тысяч по запросу пользователя), остальное — координатными раундами.
// ПОЛНАЯ декартова решётка всех 47 осей ≈ 10^11 комбинаций — неосуществима ни при
// каком железе; координатные раунды покрывают каждую ось целиком против лучшей.
func gridAxesAll(full bool) []gridAxisDef {
	f := func(lo, hi, step float64) []float64 {
		var out []float64
		for v := lo; v <= hi+1e-9; v += step {
			out = append(out, math.Round(v*1000)/1000)
		}
		return out
	}
	return []gridAxisDef{
		// ── Ядро (картезианский перебор) ──
		{Name: "min-score", Core: true, Floats: f(0.5, 1.0, 0.1),
			Get: func(c gridCombo) float64 { return c.MinScore }, SetF: func(c *gridCombo, v float64) { c.MinScore = v },
			RefineSpan: 0.05, RefineStep: 0.01},
		{Name: "rvol", Core: true, Floats: f(0.5, 1.3, 0.1),
			Get: func(c gridCombo) float64 { return c.RVOLMin }, SetF: func(c *gridCombo, v float64) { c.RVOLMin = v },
			RefineSpan: 0.05, RefineStep: 0.01},
		{Name: "композит-гейт", Core: true, Floats: f(0.0, 0.3, 0.1),
			Get: func(c gridCombo) float64 { return c.CompGate }, SetF: func(c *gridCombo, v float64) { c.CompGate = v },
			RefineSpan: 0.05, RefineStep: 0.01},
		{Name: "контроль прибыли", Core: true, Bools: []bool{true, false},
			SetB: func(c *gridCombo, v bool) { c.ManageWinners = v }},
		{Name: "каскадный тейк", Core: true, Bools: []bool{true, false},
			SetB: func(c *gridCombo, v bool) { c.ScaleOut = v }},
		// ── Выходы и удержание ──
		// В полном режиме «тейк-профит/скользящий стоп/мин-стоп/тренд/макс-позиций»
		// входят в картезианское ядро (62 208 комбинаций); в быстром — координатно.
		{Name: "тейк-профит", Core: full, Bools: []bool{true, false}, SetB: func(c *gridCombo, v bool) { c.TakeProfit = v }},
		{Name: "скользящий стоп", Core: full, Bools: []bool{true, false}, SetB: func(c *gridCombo, v bool) { c.Trailing = v }},
		{Name: "мин-стоп", Core: full, Floats: []float64{0.008, 0.01, 0.015},
			Get: func(c gridCombo) float64 { return c.MinStopPct }, SetF: func(c *gridCombo, v float64) { c.MinStopPct = v },
			RefineSpan: 0.002, RefineStep: 0.001, Format: gridPct},
		{Name: "стоп ×ATR", Floats: []float64{0, 0.5, 1.0, 2.0, 3.0}, Get: func(c gridCombo) float64 { return c.ATRStopK }, SetF: func(c *gridCombo, v float64) { c.ATRStopK = v }},
		{Name: "тейк ×ATR", Floats: []float64{0, 1.0, 2.0, 3.0, 4.0, 6.0}, Get: func(c gridCombo) float64 { return c.ATRTakeK }, SetF: func(c *gridCombo, v float64) { c.ATRTakeK = v }},
		{Name: "трейл ×ATR", Floats: []float64{0, 1.0, 2.0, 3.0}, Get: func(c gridCombo) float64 { return c.ATRTrailK }, SetF: func(c *gridCombo, v float64) { c.ATRTrailK = v }},
		// Гейт режима рынка по бенчмарку (ТЗ п.6): 0 — выкл, 1 — только тренд вверх, 2 — любой тренд.
		{Name: "гейт режима рынка", Ints: []int{0, 1, 2}, Get: func(c gridCombo) float64 { return float64(c.MarketRegimeGate) }, SetI: func(c *gridCombo, v int) { c.MarketRegimeGate = v }},
		// Ранний выход по сильному единичному сигналу против (SMLT 06.10: канал −1.0 на пике).
		{Name: "выход по сильному сигналу", Floats: []float64{0, 0.9, 1.0},
			Get: func(c gridCombo) float64 { return c.ExitSignalStrong }, SetF: func(c *gridCombo, v float64) { c.ExitSignalStrong = v }},
		{Name: "порог прибыли вых-сигнала", Floats: []float64{0.005, 0.01, 0.02},
			Get: func(c gridCombo) float64 { return c.ExitSignalProfit }, SetF: func(c *gridCombo, v float64) { c.ExitSignalProfit = v }},
		{Name: "допуск контроля прибыли", Floats: []float64{0.004, 0.008, 0.016},
			Get: func(c gridCombo) float64 { return c.ManageWinPct }, SetF: func(c *gridCombo, v float64) { c.ManageWinPct = v },
			RefineSpan: 0.004, RefineStep: 0.002, Format: gridPct},
		{Name: "первый тейк", Floats: []float64{0.3, 0.5, 0.7},
			Get: func(c gridCombo) float64 { return c.ScaleFirst }, SetF: func(c *gridCombo, v float64) { c.ScaleFirst = v },
			RefineSpan: 0.1, RefineStep: 0.05, Format: gridPct},
		{Name: "сползание", Floats: []float64{0, 0.003, 0.005},
			Get: func(c gridCombo) float64 { return c.GrindPct }, SetF: func(c *gridCombo, v float64) { c.GrindPct = v },
			RefineSpan: 0.002, RefineStep: 0.001, Format: gridPct},
		{Name: "окно сползания, мин", Ints: []int{15, 30, 60},
			SetI: func(c *gridCombo, v int) { c.GrindMins = v }},
		{Name: "мин-прибыль выхода", Floats: []float64{0.005, 0.01, 0.02},
			Get: func(c gridCombo) float64 { return c.MinExitProfit }, SetF: func(c *gridCombo, v float64) { c.MinExitProfit = v },
			RefineSpan: 0.005, RefineStep: 0.002, Format: gridPct},
		{Name: "ранний убыток выхода", Floats: []float64{0.005, 0.01, 0.02},
			Get: func(c gridCombo) float64 { return c.EarlyExitLoss }, SetF: func(c *gridCombo, v float64) { c.EarlyExitLoss = v },
			RefineSpan: 0.005, RefineStep: 0.002, Format: gridPct},
		{Name: "кулдаун после убытка, баров", Ints: []int{6, 12, 24},
			SetI: func(c *gridCombo, v int) { c.LossCooldown = v }},
		{Name: "кулдаун между входами, баров", Ints: []int{1, 2, 4},
			SetI: func(c *gridCombo, v int) { c.Cooldown = v }},
		{Name: "совет при стопе", Floats: []float64{0, 0.3},
			Get: func(c gridCombo) float64 { return c.StopVetoComp }, SetF: func(c *gridCombo, v float64) { c.StopVetoComp = v }},
		// ── Гейты входа ──
		{Name: "тренд-фильтр SMA", Core: full, Ints: []int{20, 60},
			SetI: func(c *gridCombo, v int) { c.TrendBars = v }},
		{Name: "ширина рынка", Floats: []float64{0.25, 0.35, 0.45},
			Get: func(c gridCombo) float64 { return c.BreadthMin }, SetF: func(c *gridCombo, v float64) { c.BreadthMin = v },
			RefineSpan: 0.05, RefineStep: 0.05},
		{Name: "кап волатильности", Floats: []float64{0.15, 0.2, 0.25},
			Get: func(c gridCombo) float64 { return c.MaxVol }, SetF: func(c *gridCombo, v float64) { c.MaxVol = v },
			RefineSpan: 0.02, RefineStep: 0.02, Format: gridPct},
		{Name: "пик", Floats: []float64{0.08, 0.12, 0.16},
			Get: func(c gridCombo) float64 { return c.PeakPct }, SetF: func(c *gridCombo, v float64) { c.PeakPct = v },
			RefineSpan: 0.02, RefineStep: 0.02, Format: gridPct},
		{Name: "нож", Floats: []float64{0.03, 0.05, 0.08},
			Get: func(c gridCombo) float64 { return c.KnifePct }, SetF: func(c *gridCombo, v float64) { c.KnifePct = v },
			RefineSpan: 0.01, RefineStep: 0.01, Format: gridPct},
		{Name: "конфликт-вето", Floats: []float64{0.25, 0.35, 0.45},
			Get: func(c gridCombo) float64 { return c.ContradictThr }, SetF: func(c *gridCombo, v float64) { c.ContradictThr = v },
			RefineSpan: 0.05, RefineStep: 0.05},
		{Name: "мин-обороты", Floats: []float64{0, 20000, 100000},
			Get: func(c gridCombo) float64 { return c.MinTurnover }, SetF: func(c *gridCombo, v float64) { c.MinTurnover = v }},
		{Name: "без входов первых, мин", Ints: []int{30, 60, 90},
			SetI: func(c *gridCombo, v int) { c.NoEntryFirstMin = v }},
		{Name: "дедлайн входов, мин", Ints: []int{1020, 1080, 1140},
			SetI: func(c *gridCombo, v int) { c.LastEntryMinute = v }},
		{Name: "мин-цена", Floats: []float64{1, 2.5},
			Get: func(c gridCombo) float64 { return c.MinEntryPrice }, SetF: func(c *gridCombo, v float64) { c.MinEntryPrice = v }},
		{Name: "моментум-гейт", Bools: []bool{false, true}, SetB: func(c *gridCombo, v bool) { c.MomentumGate = v }},
		{Name: "vwap-фильтр", Bools: []bool{false, true}, SetB: func(c *gridCombo, v bool) { c.VWAPFilter = v }},
		{Name: "rvol-против-композита", Bools: []bool{true, false}, SetB: func(c *gridCombo, v bool) { c.RvolCompGate = v }},
		// ── Портфель ──
		{Name: "макс-позиций", Core: full, Ints: []int{3, 5, 8},
			SetI: func(c *gridCombo, v int) { c.MaxPositions = v }},
		{Name: "ребаланс", Bools: []bool{true, false}, SetB: func(c *gridCombo, v bool) { c.Rebalance = v }},
		// ── Риск-блок (перебор по явному решению пользователя 05.10.2026) ──
		{Name: "риск на сделку", Floats: []float64{0.004, 0.008, 0.012},
			Get: func(c gridCombo) float64 { return c.PerTradeRisk }, SetF: func(c *gridCombo, v float64) { c.PerTradeRisk = v },
			RefineSpan: 0.002, RefineStep: 0.001, Format: gridPct},
		{Name: "дневной лимит убытка", Floats: []float64{0.01, 0.02, 0.03},
			Get: func(c gridCombo) float64 { return c.MaxDailyLoss }, SetF: func(c *gridCombo, v float64) { c.MaxDailyLoss = v },
			RefineSpan: 0.005, RefineStep: 0.005, Format: gridPct},
		{Name: "кап позиции от капитала", Floats: []float64{0.03, 0.05, 0.08},
			Get: func(c gridCombo) float64 { return c.MaxPosShare }, SetF: func(c *gridCombo, v float64) { c.MaxPosShare = v },
			RefineSpan: 0.01, RefineStep: 0.01, Format: gridPct},
		{Name: "панический стоп", Floats: []float64{0.015, 0.02, 0.03},
			Get: func(c gridCombo) float64 { return c.PanicStopPct }, SetF: func(c *gridCombo, v float64) { c.PanicStopPct = v },
			RefineSpan: 0.005, RefineStep: 0.005, Format: gridPct},
		{Name: "вол-стоп", Bools: []bool{true, false}, SetB: func(c *gridCombo, v bool) { c.UseVolStop = v }},
		// ── Блок адаптации (зеркало live в симуляции) ──
		{Name: "адаптация: серия убытков", Ints: []int{1, 2, 3},
			SetI: func(c *gridCombo, v int) { c.AdvStreak = v }},
		{Name: "адаптация: масштаб серии", Floats: []float64{0.5, 0.7, 1.0},
			Get: func(c gridCombo) float64 { return c.AdvScale }, SetF: func(c *gridCombo, v float64) { c.AdvScale = v }},
		{Name: "адаптация: порог WR блока", Floats: []float64{0, 0.25, 0.35},
			Get: func(c gridCombo) float64 { return c.AdvBlockWR }, SetF: func(c *gridCombo, v float64) { c.AdvBlockWR = v }},
		{Name: "адаптация: мин. сливов", Ints: []int{3, 5, 7},
			SetI: func(c *gridCombo, v int) { c.AdvMinTrades = v }},
		{Name: "адаптация: пробный вход", Floats: []float64{0, 0.8},
			Get: func(c gridCombo) float64 { return c.AdvTrialScore }, SetF: func(c *gridCombo, v float64) { c.AdvTrialScore = v }},
		{Name: "адаптация: размер пробного", Floats: []float64{0.25, 0.5},
			Get: func(c gridCombo) float64 { return c.AdvTrialSize }, SetF: func(c *gridCombo, v float64) { c.AdvTrialSize = v }},
		// ── Фильтры ИИ-входов (GAZP 06.10: RVOL 0.82 при минимуме 0.8 → стоп) ──
		{Name: "ИИ: мин. rvol", Floats: []float64{0.8, 1.0, 1.2},
			Get: func(c gridCombo) float64 { return c.AIMinRvol }, SetF: func(c *gridCombo, v float64) { c.AIMinRvol = v },
			RefineSpan: 0.1, RefineStep: 0.1},
		{Name: "ИИ-early: мин. rvol", Floats: []float64{0.8, 1.0, 1.2},
			Get: func(c gridCombo) float64 { return c.AIMinRvolEarly }, SetF: func(c *gridCombo, v float64) { c.AIMinRvolEarly = v },
			RefineSpan: 0.1, RefineStep: 0.1},
		// ── Внутридневная торговля ──
		{Name: "внутридневной режим", Bools: []bool{true, false}, SetB: func(c *gridCombo, v bool) { c.Intraday = v }},
		{Name: "запрет входов до закрытия, мин", Ints: []int{15, 30, 45},
			SetI: func(c *gridCombo, v int) { c.IntradayCutoffMin = v }},
		{Name: "фиксация прибыли до закрытия, мин", Ints: []int{15, 20, 40},
			SetI: func(c *gridCombo, v int) { c.IntradayProfitMin = v }},
		{Name: "жёсткий выход до закрытия, мин", Ints: []int{5, 10, 20},
			SetI: func(c *gridCombo, v int) { c.IntradayExitMin = v }},
	}
}

// gridBaseCombo — живые дефолты движка (база перебора; 05.10.2026).
func gridBaseCombo() gridCombo {
	return gridCombo{
		MinScore: 0.65, RVOLMin: 0.7, CompGate: 0.25, TrendBars: 20, BreadthMin: 0.35,
		MaxVol: 0.2, PeakPct: 0.12, KnifePct: 0.05, ContradictThr: 0.35,
		MinTurnover: 20000, NoEntryFirstMin: 60, LastEntryMinute: 1080, MinEntryPrice: 1.0,
		TakeProfit: true, Trailing: true, MinStopPct: 0.01, ManageWinners: true, ManageWinPct: 0.008,
		ScaleOut: true, ScaleFirst: 0.5, GrindPct: 0.003, GrindMins: 30,
		MinExitProfit: 0.01, EarlyExitLoss: 0.01, LossCooldown: 12, Cooldown: 2,
		StopVetoComp: 0.3, MaxPositions: 5, Rebalance: true,
		PerTradeRisk: 0.008, MaxDailyLoss: 0.02, MaxPosShare: 0.05, PanicStopPct: 0.02, UseVolStop: true,
		AdvStreak: 2, AdvScale: 0.7, AdvBlockWR: 0, AdvMinTrades: 7, AdvTrialScore: 0, AdvTrialSize: 0.25,
		AIMinRvol: 1.2, AIMinRvolEarly: 1.0,
		AIEarlyRelaxSize: 0.5,
		ExitSignalStrong: 1.0,
		ExitSignalProfit: 0.01,
		Intraday:         true, IntradayCutoffMin: 0, IntradayProfitMin: 0, IntradayExitMin: 0,
	}
}

// gridCoreCombos — картезианский перебор ядерных осей (этап 1).
func gridCoreCombos(defs []gridAxisDef) []gridCombo {
	var core []gridAxisDef
	for _, d := range defs {
		if d.Core {
			core = append(core, d)
		}
	}
	// Порядок ядра фиксирован: min-score → rvol → гейт → флаги.
	base := gridBaseCombo()
	var out []gridCombo
	var build func(i int, c gridCombo)
	build = func(i int, c gridCombo) {
		if i == len(core) {
			out = append(out, c)
			return
		}
		d := core[i]
		switch {
		case d.Floats != nil:
			for _, v := range d.Floats {
				cc := c
				d.SetF(&cc, v)
				build(i+1, cc)
			}
		case d.Bools != nil:
			for _, v := range d.Bools {
				cc := c
				d.SetB(&cc, v)
				build(i+1, cc)
			}
		case d.Ints != nil:
			for _, v := range d.Ints {
				cc := c
				d.SetI(&cc, v)
				build(i+1, cc)
			}
		}
	}
	build(0, base)
	return out
}

// gridCoordCombos — координатный раунд: вокруг best каждая неядерная ось
// прогоняется по всем своим значениям (по одной оси за раз).
func gridCoordCombos(best gridCombo, defs []gridAxisDef, seen map[gridCombo]bool) []gridCombo {
	var out []gridCombo
	add := func(c gridCombo) {
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	for _, d := range defs {
		if d.Core {
			continue
		}
		switch {
		case d.Floats != nil:
			for _, v := range d.Floats {
				cc := best
				if d.Get(cc) == v {
					continue
				}
				d.SetF(&cc, v)
				add(cc)
			}
		case d.Bools != nil:
			for _, v := range d.Bools {
				cc := best
				d.SetB(&cc, v)
				add(cc)
			}
		case d.Ints != nil:
			for _, v := range d.Ints {
				cc := best
				d.SetI(&cc, v)
				add(cc)
			}
		}
	}
	return out
}

// gridCombo — одна комбинация параметров (ВСЕ настраиваемые оси корзины:
// входы, выходы/удержание, портфель; риск-инварианты ТЗ — max-daily-loss,
// max-pos-share, плечо — не перебираются принципиально).
type gridCombo struct {
	// Входы
	MinScore        float64 `json:"minScore"`
	RVOLMin         float64 `json:"rvolMin"`
	CompGate        float64 `json:"compGate"`
	TrendBars       int     `json:"trendBars"`
	BreadthMin      float64 `json:"breadthMin"`
	MaxVol          float64 `json:"maxVol"`
	PeakPct         float64 `json:"peakPct"`
	KnifePct        float64 `json:"knifePct"`
	ContradictThr   float64 `json:"contradictThr"`
	MinTurnover     float64 `json:"minTurnover"`
	NoEntryFirstMin int     `json:"noEntryFirstMin"`
	LastEntryMinute int     `json:"lastEntryMinute"`
	MinEntryPrice   float64 `json:"minEntryPrice"`
	MomentumGate    bool    `json:"momentumGate"`
	VWAPFilter      bool    `json:"vwapFilter"`
	RvolCompGate    bool    `json:"rvolCompGate"`
	// Выходы и удержание
	TakeProfit    bool    `json:"takeProfit"`
	Trailing      bool    `json:"trailing"`
	MinStopPct    float64 `json:"minStopPct"`
	ManageWinners bool    `json:"manageWinners"`
	ManageWinPct  float64 `json:"manageWinPct"`
	ScaleOut      bool    `json:"scaleOut"`
	ScaleFirst    float64 `json:"scaleFirst"`
	GrindPct      float64 `json:"grindPct"`
	GrindMins     int     `json:"grindMins"`
	MinExitProfit float64 `json:"minExitProfit"`
	EarlyExitLoss float64 `json:"earlyExitLoss"`
	LossCooldown  int     `json:"lossCooldown"` // баров (5м) после убытка
	Cooldown      int     `json:"cooldown"`     // баров (5м) между входами
	StopVetoComp  float64 `json:"stopVetoComp"`
	// Портфель
	MaxPositions int  `json:"maxPositions"`
	Rebalance    bool `json:"rebalance"`
	// Риск-блок (перебор по явному решению пользователя 05.10.2026; было заморожено)
	PerTradeRisk float64 `json:"perTradeRisk"`
	MaxDailyLoss float64 `json:"maxDailyLoss"`
	MaxPosShare  float64 `json:"maxPosShare"`
	PanicStopPct float64 `json:"panicStopPct"`
	UseVolStop   bool    `json:"useVolStop"`
	// Блок адаптации (анти-мартингейл + блокировка убыточных тикеров + пробный вход)
	AdvStreak     int     `json:"advStreak"`
	AdvScale      float64 `json:"advScale"`
	AdvBlockWR    float64 `json:"advBlockWR"`
	AdvMinTrades  int     `json:"advMinTrades"`
	AdvTrialScore float64 `json:"advTrialScore"`
	AdvTrialSize  float64 `json:"advTrialSize"`
	// Фильтры ИИ-входов (зеркало live --ai-min-rvol/--ai-early-min-rvol)
	AIMinRvol      float64 `json:"aiMinRvol"`
	AIMinRvolEarly float64 `json:"aiMinRvolEarly"`
	// ATR-нормализация выходов (ТЗ п.2): множители ATR(14); 0 — прежнее поведение
	// (стоп 2×ATR, цель 2× стопа, трейл 2× волы). Гейт режима рынка по бенчмарку.
	ATRStopK         float64 `json:"atrStopK"`
	ATRTakeK         float64 `json:"atrTakeK"`
	ATRTrailK        float64 `json:"atrTrailK"`
	MarketRegimeGate int     `json:"marketRegimeGate"`
	// Противофоновые входы по ИИ (06.10.2026, OZON 10:25): доля размера
	// прохода сквозь гейты фона; 0 — выкл.
	AIEarlyRelaxSize float64 `json:"aiEarlyRelaxSize"`
	// Ранний выход по сильному единичному сигналу против позиции (SMLT 06.10):
	// порог |балла|; 0 — выкл.
	ExitSignalStrong float64 `json:"exitSignalStrong"`
	// Минимальная нереализованная прибыль для такого выхода (0.01 = 1%).
	ExitSignalProfit float64 `json:"exitSignalProfit"`
	// Внутридневная торговля (минуты до закрытия сессии; 0 — дефолт движка)
	Intraday          bool `json:"intraday"`
	IntradayCutoffMin int  `json:"intradayCutoffMin"`
	IntradayProfitMin int  `json:"intradayProfitMin"`
	IntradayExitMin   int  `json:"intradayExitMin"`
}

// gridComboRes — результат прогона одной комбинации.
type gridComboRes struct {
	Cfg        gridCombo        `json:"cfg"`
	Desc       string           `json:"desc"` // человекочитаемая конфигурация
	TrainN     int              `json:"trainN"`
	TrainPnL   float64          `json:"trainPnl"`
	TrainPF    float64          `json:"trainPf"`
	TestN      int              `json:"testN"`
	TestPnL    float64          `json:"testPnl"`
	TestPF     float64          `json:"testPf"`
	N          int              `json:"n"`
	PnL        float64          `json:"pnl"` // NET P/L всего окна, ₽ (портфель 10М)
	PF         float64          `json:"pf"`
	WinPct     float64          `json:"winPct"`
	MaxDD      float64          `json:"maxDD"` // ₽
	FinalEq    float64          `json:"finalEq"`
	AIEntries  int              `json:"aiEntries"` // сделок по сигналам нейросети
	Daily      []float64        `json:"dailyPnl,omitempty"`
	DailyDays  []string         `json:"dailyDays,omitempty"`
	Secs       float64          `json:"secs"`
	Trades     []backtest.Trade `json:"-"` // для пер-ячеечного контрфакта (только у лидера)
	barT       []time.Time
	closesByTk map[string][]float64
	idxByTk    map[string]map[int64]int
}

// gridCell — пер-ячеечная рекомендация «умной» настройки.
type gridCell struct {
	Key     string  `json:"key"` // «SBER 12ч боковик»
	Ticker  string  `json:"ticker"`
	Hour    int     `json:"hour"`
	Regime  string  `json:"regime"`
	N       int     `json:"n"`       // сделок ячейки в лучшем прогоне
	PnL     float64 `json:"pnl"`     // текущий P/L ячейки
	BestTh  float64 `json:"bestTh"`  // подобранный порог балла входа
	KeptN   int     `json:"keptN"`   // сколько сделок остаётся при пороге
	KeptPnL float64 `json:"keptPnl"` // P/L остатка
	Apply   bool    `json:"apply"`   // достаточная выборка и прирост
}

// gridState — публичное состояние фонового задания (для UI/API).
type gridState struct {
	Running   bool           `json:"running"`
	Phase     string         `json:"phase"`               // загрузка данных / нейросеть / перебор / уточнение / ячейки / готово / отменено / ошибка
	PhaseNote string         `json:"phaseNote,omitempty"` // деталь фазы: «тикер SBER (5/100)», «комбинация №123/864…»
	Total     int            `json:"total"`
	Done      int            `json:"done"`
	Pct       float64        `json:"pct"`
	EtaSec    float64        `json:"etaSec"`
	AvgSec    float64        `json:"avgSec"`             // среднее время одной комбинации, с
	Current   string         `json:"current,omitempty"`  // выполняемая комбинация прямо сейчас
	LastDone  string         `json:"lastDone,omitempty"` // последняя завершённая (с её P/L)
	Started   string         `json:"started,omitempty"`
	Elapsed   float64        `json:"elapsed"`
	Days      int            `json:"days"`
	Top       int            `json:"top"`
	Workers   int            `json:"workers"`
	AIEnabled bool           `json:"aiEnabled"` // нейросеть участвует в симуляции
	Error     string         `json:"error,omitempty"`
	Cancelled bool           `json:"cancelled,omitempty"`
	Best      *gridComboRes  `json:"best,omitempty"`
	Combos    []gridComboRes `json:"combos,omitempty"` // топ-20 (для отчёта)
	Cells     []gridCell     `json:"cells,omitempty"`
	BuiltAt   string         `json:"builtAt,omitempty"`
	// ApplyBlocked — непусто, когда закреплять нечего (лучший конфиг не сильнее
	// базы и применимых ячеек нет): кнопка «Закрепить» скрывается с причиной.
	ApplyBlocked string `json:"applyBlocked,omitempty"`
	// ApplyFlags — готовая строка флагов запуска для применения этой
	// конфигурации через рестарт (путь для ослабляющих конфигураций).
	ApplyFlags string `json:"applyFlags,omitempty"`
	// AppliedFor — время закрепления, если ЭТОТ отчёт (по BuiltAt) уже закреплён.
	AppliedFor string `json:"appliedFor,omitempty"`
	// Base — текущая применённая база (флаги + самонастройка) для таблицы
	// «Параметр | найдено | сейчас» — чем найденная комбинация отличается.
	Base *gridCombo `json:"base,omitempty"`
}

// gridJob — фоновое задание грида (одно на дашборд).
type gridJob struct {
	mu      sync.Mutex
	running bool
	cancel  context.CancelFunc
	st      gridState
}

// grid job storage на дашборде.
func (d *dashboard) gridJobP() *gridJob {
	if d.grid == nil {
		d.grid = &gridJob{}
	}
	return d.grid
}

// snapshot — копия состояния под мьютексом.
func (g *gridJob) snapshot() gridState {
	g.mu.Lock()
	defer g.mu.Unlock()
	st := g.st
	return st
}

func (g *gridJob) setPhase(phase string) {
	g.mu.Lock()
	g.st.Phase = phase
	g.mu.Unlock()
}

func (g *gridJob) setProgress(total, done int, start time.Time) {
	g.mu.Lock()
	g.st.Total = total
	g.st.Done = done
	if total > 0 {
		g.st.Pct = 100 * float64(done) / float64(total)
	}
	if done > 0 {
		avg := time.Since(start).Seconds() / float64(done)
		g.st.AvgSec = avg
		// Прогоны параллельны: среднее время комбинации — на воркер.
		w := g.st.Workers
		if w < 1 {
			w = 1
		}
		g.st.EtaSec = avg * float64(total-done) / float64(w)
	}
	g.st.Elapsed = time.Since(start).Seconds()
	g.mu.Unlock()
}

func (g *gridJob) fail(err string) {
	g.mu.Lock()
	g.st.Running = false
	g.st.Phase = "ошибка"
	g.st.Error = err
	g.st.Elapsed = 0
	g.mu.Unlock()
	log.Printf("[tune-grid] ошибка: %s", err)
}

// describeCfg — человекочитаемая строка полной конфигурации (для прогресса и отчёта).
func atrK(v float64) string {
	if v <= 0 {
		return "—"
	}
	return fmt.Sprintf("%.1f", v)
}

func describeCfg(c gridCombo) string {
	w := map[bool]string{true: "вкл", false: "выкл"}
	return fmt.Sprintf("min-score %.2f, rvol %.2f, гейт %.2f, тренд SMA%d, широта %.2f, max-vol %.2f, пик %.2f, нож %.2f, конфликт %.2f, обороты %.0f, утро %dм, дедлайн %dм, мин-цена %.1f, моментум %s, vwap %s, rvol-композит %s | тейк %s, трейл %s, мин-стоп %.3f, контроль %s (%.3f), каскад %s/%.0f%%, сползание %.3f/%dм, выход ≥%.3f/−%.3f, кулдауны %d/%d, стоп-вето %.2f, поз. %d, ребаланс %s | риск: на сделку %.3f, дневной лимит %.2f, кап %.2f, паника %.3f, вол-стоп %s | адаптация: серия %d×%.1f, блок WR %.2f/%d, пробный %.2f×%.2f | внутридень %s (%d/%d/%dм), ИИ-rvol %.1f/%.1f, ATR %s/%s/%s, рынок-гейт %d, против-фон %s, вых-сигнал %s/%s",
		c.MinScore, c.RVOLMin, c.CompGate, c.TrendBars, c.BreadthMin, c.MaxVol, c.PeakPct, c.KnifePct,
		c.ContradictThr, c.MinTurnover, c.NoEntryFirstMin, c.LastEntryMinute, c.MinEntryPrice,
		w[c.MomentumGate], w[c.VWAPFilter], w[c.RvolCompGate],
		w[c.TakeProfit], w[c.Trailing], c.MinStopPct, w[c.ManageWinners], c.ManageWinPct,
		w[c.ScaleOut], c.ScaleFirst*100, c.GrindPct, c.GrindMins, c.MinExitProfit, c.EarlyExitLoss,
		c.LossCooldown, c.Cooldown, c.StopVetoComp, c.MaxPositions, w[c.Rebalance],
		c.PerTradeRisk, c.MaxDailyLoss, c.MaxPosShare, c.PanicStopPct, w[c.UseVolStop],
		c.AdvStreak, c.AdvScale, c.AdvBlockWR, c.AdvMinTrades, c.AdvTrialScore, c.AdvTrialSize,
		w[c.Intraday], c.IntradayCutoffMin, c.IntradayProfitMin, c.IntradayExitMin,
		c.AIMinRvol, c.AIMinRvolEarly, atrK(c.ATRStopK), atrK(c.ATRTakeK), atrK(c.ATRTrailK), c.MarketRegimeGate,
		atrK(c.AIEarlyRelaxSize), atrK(c.ExitSignalStrong), atrK(c.ExitSignalProfit))
}

// describeCombo — строка комбинации для прогресса.
func describeCombo(idx, total int, c gridCombo) string {
	return fmt.Sprintf("№ %d/%d: %s", idx, total, describeCfg(c))
}

// gridRefineCombos — уточнение этапа 3: вокруг best каждая числовая ось со
// span/step прогоняется по значениям [best−span … best+span] шагом step
// (для ядра — шаг 0.01 в ±0.05 по решению пользователя; флаги дискретны).
func gridRefineCombos(best gridCombo, defs []gridAxisDef, seen map[gridCombo]bool) []gridCombo {
	var out []gridCombo
	add := func(c gridCombo) {
		c.MinScore = math.Round(c.MinScore*100) / 100
		c.RVOLMin = math.Round(c.RVOLMin*100) / 100
		c.CompGate = math.Round(c.CompGate*100) / 100
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	for _, d := range defs {
		if d.RefineSpan <= 0 || d.RefineStep <= 0 || d.SetF == nil {
			continue
		}
		base := d.Get(best)
		for v := base - d.RefineSpan; v <= base+d.RefineSpan+1e-9; v += d.RefineStep {
			if math.Abs(v-base) < 1e-9 {
				continue // центр уже есть
			}
			cc := best
			d.SetF(&cc, math.Round(v*1000)/1000)
			add(cc)
		}
	}
	return out
}

// better — ранжирование комбинаций: главный критерий пользователя — прибыль
// (NET P/L всего окна), тай-брейки PF, затем число сделок.
func better(a, b *gridComboRes) bool {
	if a.PnL != b.PnL {
		return a.PnL > b.PnL
	}
	if a.PF != b.PF {
		return a.PF > b.PF
	}
	return a.N > b.N
}

// startGrid — запуск фонового перебора (POST /api/tune/grid). days — глубина
// истории по raw-барам, top — размер вселенной (топ по обороту), workers —
// параллельных прогонов.
func (d *dashboard) startGrid(days, top, workers int, full bool) error {
	g := d.gridJobP()
	g.mu.Lock()
	if g.running {
		g.mu.Unlock()
		return fmt.Errorf("перебор уже идёт (фаза %q) — сначала отмените или дождитесь завершения", g.st.Phase)
	}
	if days < 5 {
		days = 30
	}
	if top <= 0 {
		top = 20
	}
	if workers <= 0 {
		workers = 2 // по умолчанию щадяще: грид живёт в одном процессе с торговым циклом
	}
	// Наблюдательный watchdog убивает процесс, если торговый цикл не уложился в
	// 5 минут (инцидент 23:32 05.10.2026: грид занял все ядра). С живым движком
	// ограничиваем параллелизм и оставляем ядра циклу.
	if d.eng != nil {
		if workers > 4 {
			log.Printf("[tune-grid] воркеров %d > 4 при живой торговле — ограничено до 4 (watchdog цикла)", workers)
			workers = 4
		}
		if workers < 1 {
			workers = 1
		}
	} else if workers > 8 {
		workers = 8
	}
	ctx, cancel := context.WithCancel(context.Background())
	g.running = true
	g.cancel = cancel
	g.st = gridState{Running: true, Phase: "подготовка", Days: days, Top: top, Workers: workers,
		Started: time.Now().Format(time.RFC3339)}
	g.mu.Unlock()
	go g.run(ctx, d, days, top, workers, full)
	return nil
}

// cancelGrid — отмена фонового перебора.
func (g *gridJob) cancelGrid() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.running || g.cancel == nil {
		return false
	}
	g.cancel()
	return true
}

// run — тело фонового задания.
func (g *gridJob) run(ctx context.Context, d *dashboard, days, top, workers int, fullMode bool) {
	defer func() {
		if r := recover(); r != nil {
			g.fail(fmt.Sprintf("паника перебора: %v", r))
		}
	}()
	g.mu.Lock()
	g.st.Phase = "загрузка данных"
	// Нейросеть для реплея: ИИ-модуль дашборда или движка (nil — симуляция по технабору).
	ai := d.ai
	if ai == nil && d.eng != nil {
		ai = d.eng.ai
	}
	g.st.AIEnabled = ai != nil
	g.mu.Unlock()

	cb, _ := os.ReadFile("config.json")
	var stocks []struct {
		Ticker string `json:"ticker"`
	}
	if err := json.Unmarshal(cb, &stocks); err != nil || len(stocks) == 0 {
		g.fail("config.json не читается или пуст")
		return
	}
	lots := map[string]int{}
	if b, err := os.ReadFile(filepath.Join(d.tuneDataDir, "fa5065a8-9abe-466c-95a0-4eed6043bc44", "figi_cache.json")); err == nil {
		var lm map[string]struct {
			Lot int `json:"lot"`
		}
		_ = json.Unmarshal(b, &lm)
		for tk, m := range lm {
			lots[tk] = m.Lot
		}
	}

	// Загрузка (raw 1-мин → 5-мин свечи + минутки для нейросети) — параллельный
	// пул; 3 дня прогрева достаточно (SMA20/стратегиям нужно ~120 баров ≈ 2 дня).
	type loaded struct {
		ticker  string
		lot     int
		candles []moex.Candle
		minutes []aistrat.Bar
		volume  float64
	}
	g.mu.Lock()
	g.st.Phase, g.st.PhaseNote = "загрузка данных", ""
	g.st.Total, g.st.Done, g.st.Pct = len(stocks), 0, 0
	g.mu.Unlock()
	var uni []loaded
	loadDone := int32(0)
	var uniMu sync.Mutex
	var wgLoad sync.WaitGroup
	loadWorkers := workers
	if loadWorkers > 2 {
		loadWorkers = 2 // дисковый парсинг щадяще: I/O-гонка с live-циклом недопустима
	}
	loadSem := make(chan struct{}, loadWorkers)
	for _, s := range stocks {
		if ctx.Err() != nil {
			break
		}
		wgLoad.Add(1)
		go func(tk string) {
			defer wgLoad.Done()
			loadSem <- struct{}{}
			defer func() { <-loadSem }()
			if ctx.Err() != nil {
				return
			}
			minutes := parseRawMinutesCtx(ctx, tk, days+3) // прерывается между днями
			candles := aggregate5mBars(minutes)
			if len(candles) < 500 {
				atomic.AddInt32(&loadDone, 1)
				return
			}
			vol := 0.0
			for _, c := range candles {
				vol += float64(c.Volume) * c.Close // оборот в ₽ (не акции) — против копеечных бумаг в топе
			}
			uniMu.Lock()
			uni = append(uni, loaded{tk, lots[tk], candles, minutes, vol})
			uniMu.Unlock()
			time.Sleep(5 * time.Millisecond) // пауза: не душим диск/CPU live-цикла
			done := int(atomic.AddInt32(&loadDone, 1))
			g.mu.Lock()
			g.st.Done = done
			g.st.Pct = 100 * float64(done) / float64(len(stocks))
			g.st.PhaseNote = fmt.Sprintf("тикер %s (%d из %d)", tk, done, len(stocks))
			g.mu.Unlock()
		}(s.Ticker)
	}
	wgLoad.Wait()
	if ctx.Err() != nil {
		g.mu.Lock()
		g.st.Running, g.st.Cancelled, g.st.Phase = false, true, "отменено"
		g.mu.Unlock()
		return
	}
	if len(uni) == 0 {
		g.fail("нет данных raw за выбранный период (ai_strategy_data/raw)")
		return
	}
	sort.Slice(uni, func(i, j int) bool { return uni[i].volume > uni[j].volume })
	if len(uni) > top {
		uni = uni[:top]
	}

	bsp := make([]backtest.BasketStock, 0, len(uni))
	for _, u := range uni {
		bsp = append(bsp, backtest.BasketStock{Ticker: u.ticker, Lot: u.lot, Candles: u.candles, WarmupBars: 240})
	}

	// Общая шкала времени (для train/test-сплита и дат кривой).
	barT := make([]time.Time, 0, 1<<20)
	for _, u := range uni {
		for _, c := range u.candles {
			barT = append(barT, c.Begin)
		}
	}
	sort.Slice(barT, func(i, j int) bool { return barT[i].Before(barT[j]) })
	daySet := map[string]bool{}
	var dayList []string
	for _, t := range barT {
		dd := t.Format("2006-01-02")
		if !daySet[dd] {
			daySet[dd] = true
			dayList = append(dayList, dd)
		}
	}
	sort.Strings(dayList)
	const testDays = 7 // последних торговых дней — тестовое окно (вердикт устойчивости)
	cutIdx := len(dayList) - testDays
	if cutIdx < 1 {
		cutIdx = 1
	}
	cutDay := dayList[cutIdx]

	// Реплей нейросети: по каждому тикеру — массив сигналов, выравненный по свечам.
	// Параллельный пул по тикерам; живой путь инференса (analyze → Predict).
	aiArrays := map[string][]float64{}
	if ai != nil {
		g.mu.Lock()
		g.st.Phase, g.st.PhaseNote = "нейросеть: реплей сигналов", ""
		g.st.Total, g.st.Done, g.st.Pct = len(uni), 0, 0
		g.mu.Unlock()
		aiDone := int32(0)
		var wgAI sync.WaitGroup
		aiWorkers := workers
		if aiWorkers > 2 {
			aiWorkers = 2 // реплей модели CPU-тяжёлый — щадяще против live-цикла
		}
		aiSem := make(chan struct{}, aiWorkers)
		var aiMu sync.Mutex
		for _, u := range uni {
			if ctx.Err() != nil {
				break
			}
			wgAI.Add(1)
			go func(tk string, minutes []aistrat.Bar, candles []moex.Candle) {
				defer wgAI.Done()
				aiSem <- struct{}{}
				defer func() { <-aiSem }()
				if ctx.Err() != nil {
					return
				}
				arr := aiSignalsFromMinutes(ai, tk, minutes, candles)
				aiMu.Lock()
				aiArrays[tk] = arr
				aiMu.Unlock()
				time.Sleep(5 * time.Millisecond)
				done := int(atomic.AddInt32(&aiDone, 1))
				g.mu.Lock()
				g.st.Done = done
				g.st.Pct = 100 * float64(done) / float64(len(uni))
				g.st.PhaseNote = fmt.Sprintf("тикер %s (%d из %d)", tk, done, len(uni))
				g.mu.Unlock()
			}(u.ticker, u.minutes, u.candles)
		}
		wgAI.Wait()
		if ctx.Err() != nil {
			g.mu.Lock()
			g.st.Running, g.st.Cancelled, g.st.Phase = false, true, "отменено"
			g.mu.Unlock()
			return
		}
	}
	for i := range bsp {
		bsp[i].AI = aiArrays[bsp[i].Ticker]
	}

	// Перебор: этап 1 — картезианское ядро (в быстром режиме 5 осей = 864, в полном
	// 10 осей = 62 208 комбинаций), этап 2 — координатные раунды по ВСЕМ остальным
	// осям (каждая ось целиком против лучшей), этап 3 — уточнение ±span шагом step
	// вокруг финальной лучшей, этап 4 — пер-ячеечный контрфакт.
	defs := gridAxesAll(fullMode)
	combos := gridCoreCombos(defs)
	seen := map[gridCombo]bool{}
	for _, c := range combos {
		seen[c] = true
	}
	total := len(combos)
	log.Printf("[tune-grid] старт: бумаг %d, дней %d (тест %d с %s), осей %d (ядро %d комб.), воркеров %d, ИИ %v",
		len(uni), days, testDays, cutDay, len(defs), total, workers, ai != nil)

	// База параметров корзины = выбранная комбинация (все оси) + фиксированные
	// риск-инварианты ТЗ + портфель 10М (пакетная функция gridParamsOf —
	// используется и слоёным оптимизатором).
	baseParams := gridParamsOf

	// Кэш сигналов набора: стратегии оцениваются ОДИН раз по всем барам всех бумаг
	// (сигналы не зависят от перебираемых порогов) — каждая комбинация гоняет
	// только механику исполнения. Ускорение на порядки; комбинация после кэша
	// считается доли секунды — отмена срабатывает мгновенно.
	sigInd := strategy.NewSet(strategy.SetConfig{Enabled: nil})
	sigCache := backtest.PrecomputeSignals(sigInd, bsp, baseParams(gridBaseCombo()))
	log.Printf("[tune-grid] кэш сигналов: %d бумаг", len(sigCache.ByTk))

	type jobRes struct {
		idx int
		res gridComboRes
	}
	runOne := func(c gridCombo) gridComboRes {
		t0 := time.Now()
		p := baseParams(c)
		p.Signals = sigCache // готовые сигналы набора (кэш грида)
		ind := strategy.NewSet(strategy.SetConfig{Enabled: nil})
		r := backtest.RunBasket(ind, bsp, p)
		out := gridComboRes{Cfg: c, Desc: describeCfg(c), Secs: time.Since(t0).Seconds()}
		out.N = len(r.Trades)
		out.FinalEq = r.Full.Capital
		out.MaxDD = r.Full.MaxDrawdown * gridPortfolio
		var pnls []float64
		aiEntries := 0
		for _, tr := range r.Trades {
			pnl := tr.ReturnPct * tr.Margin / 100
			pnls = append(pnls, pnl)
			if tr.AIStrat {
				aiEntries++
			}
		}
		m := gridMetricsOf(pnls)
		out.PnL, out.PF, out.WinPct = m.PnL, m.PF, m.WinPct
		tr, te := splitOf(r.Trades, barT, cutDay)
		out.TrainN, out.TrainPnL, out.TrainPF = tr.N, tr.PnL, tr.PF
		out.TestN, out.TestPnL, out.TestPF = te.N, te.PnL, te.PF
		out.Trades = r.Trades
		out.barT = barT
		out.AIEntries = aiEntries
		// Кривая по дням (для графика отчёта).
		byDay := map[string]float64{}
		for _, tr := range r.Trades {
			idx := tr.EntryTime
			if idx < 0 || idx >= len(barT) {
				continue
			}
			byDay[barT[idx].Format("2006-01-02")] += tr.ReturnPct * tr.Margin / 100
		}
		for _, dd := range dayList {
			out.DailyDays = append(out.DailyDays, dd)
			out.Daily = append(out.Daily, byDay[dd])
		}
		return out
	}

	g.mu.Lock()
	g.st.Phase, g.st.PhaseNote = "перебор (шаг 0.1)", ""
	g.st.Total, g.st.Done, g.st.Pct, g.st.EtaSec, g.st.AvgSec = total, 0, 0, 0, 0
	g.mu.Unlock()
	jobs := make(chan int)
	var resMu sync.Mutex
	var bestPtr atomic.Pointer[gridComboRes]
	results := make([]*gridComboRes, total)
	var wg sync.WaitGroup
	start := time.Now()
	doneCount := 0
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ci := range jobs {
				c := combos[ci]
				g.mu.Lock()
				g.st.Current = describeCombo(ci+1, total, c)
				g.mu.Unlock()
				r := runOne(c)
				resMu.Lock()
				rc := r
				rc.Trades = nil // память: сделки храним только у кандидата в лучшие
				results[ci] = &rc
				if b := bestPtr.Load(); b == nil || better(&r, b) {
					bestPtr.Store(&r)
				}
				doneCount++
				dc := doneCount
				resMu.Unlock()
				g.mu.Lock()
				g.st.LastDone = fmt.Sprintf("%s → P/L %+.0f ₽, PF %.2f, сделок %d",
					describeCombo(ci+1, total, c), r.PnL, r.PF, r.N)
				g.mu.Unlock()
				time.Sleep(2 * time.Millisecond) // уступаем ядро торговому циклу
				g.setProgress(total, dc, start)
			}
		}()
	}
loop:
	for i := range combos {
		select {
		case jobs <- i:
		case <-ctx.Done():
			break loop
		}
	}
	close(jobs)
	wg.Wait()
	if ctx.Err() != nil {
		g.mu.Lock()
		g.st.Running, g.st.Cancelled, g.st.Phase = false, true, "отменено"
		g.mu.Unlock()
		return
	}

	best := bestPtr.Load()
	if best == nil {
		g.fail("перебор не дал ни одного результата")
		return
	}

	// Этап 2: координатные раунды по всем остальным осям (выходы/удержание,
	// гейты входа, портфель) — каждая ось по всем значениям вокруг лучшей.
	runStage := func(items []gridCombo, phase string, doneBase int) {
		if len(items) == 0 {
			return
		}
		g.mu.Lock()
		g.st.Phase, g.st.Current, g.st.LastDone = phase, "", ""
		g.st.Total, g.st.Done = doneBase+len(items), doneBase
		g.st.Pct = 100 * float64(doneBase) / float64(doneBase+len(items))
		g.st.EtaSec = 0
		g.mu.Unlock()
		stageStart := time.Now()
		stageDone := 0
		jobsS := make(chan gridCombo)
		var wgS sync.WaitGroup
		var muS sync.Mutex
		for w := 0; w < workers; w++ {
			wgS.Add(1)
			go func() {
				defer wgS.Done()
				for c := range jobsS {
					g.mu.Lock()
					g.st.Current = describeCombo(stageDone+1, len(items), c)
					g.mu.Unlock()
					r := runOne(c)
					muS.Lock()
					if b := bestPtr.Load(); b == nil || better(&r, b) {
						bestPtr.Store(&r)
					}
					rc := r
					rc.Trades = nil
					results = append(results, &rc)
					stageDone++
					dc := stageDone
					muS.Unlock()
					g.mu.Lock()
					g.st.LastDone = fmt.Sprintf("%s → P/L %+.0f ₽, PF %.2f, сделок %d",
						describeCombo(dc, len(items), c), r.PnL, r.PF, r.N)
					g.mu.Unlock()
					g.setProgress(doneBase+len(items), doneBase+dc, stageStart)
				}
			}()
		}
		for _, c := range items {
			select {
			case jobsS <- c:
			case <-ctx.Done():
			}
			if ctx.Err() != nil {
				break
			}
		}
		close(jobsS)
		wgS.Wait()
		if ctx.Err() != nil {
			g.mu.Lock()
			g.st.Running, g.st.Cancelled, g.st.Phase = false, true, "отменено"
			g.mu.Unlock()
		}
	}
	totalDone := total
	for round := 1; round <= 2; round++ {
		best = bestPtr.Load()
		if best == nil || ctx.Err() != nil {
			break
		}
		coord := gridCoordCombos(best.Cfg, defs, seen)
		runStage(coord, fmt.Sprintf("перебор: координатный раунд %d (все оси)", round), totalDone)
		if ctx.Err() != nil {
			return
		}
		totalDone += len(coord)
	}

	// Этап 3: уточнение вокруг финальной лучшей — числовые оси со span/step.
	best = bestPtr.Load()
	if best == nil {
		g.fail("перебор не дал ни одного результата")
		return
	}
	refine := gridRefineCombos(best.Cfg, defs, seen)
	runStage(refine, "уточнение (шаг 0.01 и мельче)", totalDone)
	if ctx.Err() != nil {
		return
	}
	totalDone += len(refine)

	best = bestPtr.Load()

	// Ряды закрытий и индексы времени тикеров	best = bestPtr.Load()

	// Ряды закрытий и индексы времени тикеров — для режима в пер-ячеечном контрфакте.
	closesByTk := map[string][]float64{}
	idxByTk := map[string]map[int64]int{}
	for _, u := range uni {
		cl := make([]float64, len(u.candles))
		m := map[int64]int{}
		for j, c := range u.candles {
			cl[j] = c.Close
			m[c.Begin.Unix()] = j
		}
		closesByTk[u.ticker] = cl
		idxByTk[u.ticker] = m
	}
	best.closesByTk, best.idxByTk = closesByTk, idxByTk

	// «Умная» настройка: пер-ячеечный контрфакт по сделкам лучшего прогона
	// (тикер × час × режим): для каждой ячейки подбираем порог балла входа,
	// максимизирующий P/L ячейки (минимум 3 сделки для решения).
	g.setPhase("ячейки (тикер × час × режим)")
	cells := gridCellSearch(best)
	g.mu.Lock()
	g.st.Cells = cells
	g.mu.Unlock()

	// Итоговое состояние + сохранение отчёта.
	g.mu.Lock()
	topN := make([]*gridComboRes, 0, len(results))
	topN = append(topN, results...)
	sort.SliceStable(topN, func(i, j int) bool { return better(topN[i], topN[j]) })
	st := gridState{Running: false, Phase: "готово", Total: total + len(refine), Done: total + len(refine), Pct: 100,
		Days: days, Top: top, Workers: workers, AIEnabled: ai != nil, BuiltAt: time.Now().Format(time.RFC3339)}
	st.Elapsed = time.Since(start).Seconds()
	bcopy := *best
	bcopy.Trades = nil
	st.Best = &bcopy
	for i, r := range topN {
		if i >= 20 {
			break
		}
		c := *r
		c.Trades = nil
		st.Combos = append(st.Combos, c)
	}
	st.Cells = cells
	g.st = st
	g.mu.Unlock()
	saveGridLiveReport(d.tuneDataDir, &st, cutDay)
	log.Printf("[tune-grid] готово: лучший min-score %.2f rvol %.2f гейт %.2f mw %v so %v | P/L %+.0f₽ PF %.2f сделок %d (ИИ %d)",
		best.Cfg.MinScore, best.Cfg.RVOLMin, best.Cfg.CompGate, best.Cfg.ManageWinners, best.Cfg.ScaleOut,
		best.PnL, best.PF, best.N, best.AIEntries)
}

// parseRawMinutes — 1-минутные бары тикера из raw-файлов за последние N дней
// (единый парсер для свечей симуляции и реплея нейросети; раньше файлы читались
// и разбирались дважды — в simDayCandles и в реплее).
func parseRawMinutes(ticker string, days int) []aistrat.Bar {
	return parseRawMinutesCtx(context.Background(), ticker, days)
}

// parseRawMinutesCtx — то же, но прерывается отменой задания между днями:
// «Отменить» в UI не ждёт остатка загрузки (05.10.2026, жалоба пользователя).
func parseRawMinutesCtx(ctx context.Context, ticker string, days int) []aistrat.Bar {
	base, _ := time.Parse("2006-01-02", time.Now().AddDate(0, 0, -days).Format("2006-01-02"))
	var all []aistrat.Bar
	for d := base; !d.After(time.Now()); d = d.AddDate(0, 0, 1) {
		if ctx.Err() != nil {
			return all
		}
		p := filepath.Join(simRawRoot, d.Format("2006/01/02"), ticker+".txt")
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			f := strings.Split(line, "\t")
			if len(f) < 6 {
				continue
			}
			tm, err := time.Parse(time.RFC3339, f[0])
			if err != nil {
				continue
			}
			var m aistrat.Bar
			m.Time = tm
			fmt.Sscanf(f[1], "%f", &m.Open)
			fmt.Sscanf(f[2], "%f", &m.High)
			fmt.Sscanf(f[3], "%f", &m.Low)
			fmt.Sscanf(f[4], "%f", &m.Close)
			// Объём в raw — ЦЕЛОЕ, но поле Bar.Volume дробное: парсить только %f
			// (Sscanf "%d" в *float64 молча оставляет нуль — все объёмы нулевые,
			// RVOL-гейт блокирует каждый вход; найдено диагностикой 05.10.2026).
			var vol float64
			fmt.Sscanf(f[5], "%f", &vol)
			m.Volume = vol
			all = append(all, m)
		}
	}
	return all
}

// aggregate5mBars — 1-минутные бары → 5-минутные свечи (та же логика, что была
// в simDayCandles; она теперь строится на parseRawMinutes + эта функция).
func aggregate5mBars(all []aistrat.Bar) []moex.Candle {
	bucket := map[time.Time]*moex.Candle{}
	var keys []time.Time
	for _, m := range all {
		k := m.Time.Truncate(5 * time.Minute)
		bk, ok := bucket[k]
		if !ok {
			bucket[k] = &moex.Candle{Open: m.Open, Close: m.Close, High: m.High, Low: m.Low, Volume: int(m.Volume), Begin: k}
			keys = append(keys, k)
			continue
		}
		bk.Close = m.Close
		if m.High > bk.High {
			bk.High = m.High
		}
		if m.Low < bk.Low {
			bk.Low = m.Low
		}
		bk.Volume += int(m.Volume)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].Before(keys[j]) })
	out := make([]moex.Candle, 0, len(keys))
	for _, k := range keys {
		out = append(out, *bucket[k])
	}
	return out
}

// aiSignalsFromMinutes — реплей нейросети по минуткам тикера (живой путь
// инференса: aistrat.ReplayBars агрегирует до интервала анализа и прогоняет
// модель как в реальном времени) с выравниванием сигналов на 5-минутные свечи:
// для каждой свечи — последний сигнал ≤ времени свечи (ас-оф, без заглядывания)
// ТОГО ЖЕ дня и не старше 15 минут (иначе сигнал прошлой сессии «протекает»).
func aiSignalsFromMinutes(ai *aistrat.AIStrategy, ticker string, minutes []aistrat.Bar, candles []moex.Candle) []float64 {
	if len(minutes) == 0 || len(candles) == 0 {
		return nil
	}
	sigs := ai.ReplayBars(ticker, minutes)
	out := make([]float64, len(candles))
	if len(sigs) == 0 {
		return out
	}
	sigIdx := 0
	var best aistrat.DaySignal
	for i, c := range candles {
		for sigIdx < len(sigs) && !sigs[sigIdx].T.After(c.Begin) {
			best = sigs[sigIdx]
			sigIdx++
		}
		// Свежесть: тот же день и не старше 15 минут (интервал анализа).
		if best.Prob >= 0.6 && best.Dir != 0 &&
			best.T.In(time.FixedZone("MSK", 3*60*60)).Format("2006-01-02") == c.Begin.In(time.FixedZone("MSK", 3*60*60)).Format("2006-01-02") &&
			c.Begin.Sub(best.T) <= 15*time.Minute {
			out[i] = best.Prob * float64(best.Dir)
		}
	}
	return out
}

// gridMetricsOf — P/L/PF/win по списку сделок.
func gridMetricsOf(pnls []float64) (m struct{ PnL, PF, WinPct float64 }) {
	gw, gl := 0.0, 0.0
	wins := 0
	for _, v := range pnls {
		m.PnL += v
		if v >= 0 {
			gw += v
			wins++
		} else {
			gl -= v
		}
	}
	if gl > 0 {
		m.PF = gw / gl
	}
	if len(pnls) > 0 {
		m.WinPct = 100 * float64(wins) / float64(len(pnls))
	}
	return m
}

// splitOf — train/test-сплит сделок по границе дня (для столбцов отчёта).
func splitOf(list []backtest.Trade, barT []time.Time, cutDay string) (train, test struct {
	N       int
	PnL, PF float64
}) {
	var tr, te []float64
	for _, t := range list {
		if t.EntryTime < 0 || t.EntryTime >= len(barT) {
			continue
		}
		day := barT[t.EntryTime].Format("2006-01-02")
		pnl := t.ReturnPct * t.Margin / 100
		if day < cutDay {
			tr = append(tr, pnl)
		} else {
			te = append(te, pnl)
		}
	}
	m1 := gridMetricsOf(tr)
	train.N, train.PnL, train.PF = len(tr), m1.PnL, m1.PF
	m2 := gridMetricsOf(te)
	test.N, test.PnL, test.PF = len(te), m2.PnL, m2.PF
	return train, test
}

// gridCellInfo — контекст сделки для пер-ячеечного контрфакта: режим рынка
// считается по свечам тикера до момента входа (тот же regime.Detect, что в live).
func gridCellInfo(tr backtest.Trade, barT []time.Time, closesByTk map[string][]float64, idxByTk map[string]map[int64]int) (key string, hour int) {
	if tr.EntryTime < 0 || tr.EntryTime >= len(barT) {
		return "", 0
	}
	t := barT[tr.EntryTime].In(time.FixedZone("MSK", 3*60*60))
	hour = t.Hour()
	regimeStr := "н/д"
	if closes := closesByTk[tr.Ticker]; len(closes) > 30 {
		if idx, ok := idxByTk[tr.Ticker][barT[tr.EntryTime].Unix()]; ok && idx < len(closes) {
			if rg := regime.Detect(closes[:idx+1]); rg.Mode != regime.Unknown {
				regimeStr = rg.Mode.String()
			}
		}
	}
	return fmt.Sprintf("%s %02dч %s", tr.Ticker, hour, regimeStr), hour
}

// gridCellSearchT — поиск пер-ячеечных порогов по сделкам лучшего прогона.
// Для ячейки с ≥3 сделками перебираем пороги балла входа (шаг 0.05 от 0.4 до 1.0):
// контрфакт «пропустить только сделки с |баллом| ≥ порога» — свойство подмножества
// для гейтов входа, поэтому честно без повторной симуляции.
func gridCellSearch(best *gridComboRes) []gridCell {
	if best == nil || len(best.Trades) == 0 {
		return nil
	}
	type cellAgg struct {
		ticker string
		hour   int
		regime string
		n      int
		pnl    float64
		wins   int
		pnls   []float64
		scores []float64
	}
	agg := map[string]*cellAgg{}
	for _, tr := range best.Trades {
		key, hour := gridCellInfo(tr, best.barT, best.closesByTk, best.idxByTk)
		if key == "" {
			continue
		}
		ticker := tr.Ticker
		regimeStr := ""
		if i := strings.Index(key, " "); i >= 0 {
			if parts := strings.SplitN(key, " ", 3); len(parts) == 3 {
				regimeStr = parts[2]
			}
		}
		a := agg[key]
		if a == nil {
			a = &cellAgg{ticker: ticker, hour: hour, regime: regimeStr}
			agg[key] = a
		}
		pnl := tr.ReturnPct * tr.Margin / 100
		a.n++
		a.pnl += pnl
		if pnl >= 0 {
			a.wins++
		}
		a.pnls = append(a.pnls, pnl)
		a.scores = append(a.scores, math.Abs(tr.Score))
	}
	out := make([]gridCell, 0, len(agg))
	for key, a := range agg {
		c := gridCell{Key: key, Ticker: a.ticker, Hour: a.hour, Regime: a.regime, N: a.n, PnL: a.pnl}
		if a.n >= 3 {
			bestTh, bestKeptN, bestKeptPnL := 0.0, a.n, a.pnl
			for th := 0.4; th <= 1.0001; th += 0.05 {
				keptN, keptPnL := 0, 0.0
				for i, s := range a.scores {
					if s >= th-1e-9 {
						keptN++
						keptPnL += a.pnls[i]
					}
				}
				if keptN >= 2 && keptPnL > bestKeptPnL+1e-9 {
					bestTh, bestKeptN, bestKeptPnL = math.Round(th*100)/100, keptN, keptPnL
				}
			}
			c.BestTh, c.KeptN, c.KeptPnL = bestTh, bestKeptN, bestKeptPnL
			// Применяем только осмысленные улучшения: прирост есть и порог не
			// выкидывает почти всё (остаток ≥ половины ячейки).
			c.Apply = bestTh > 0 && bestKeptPnL > a.pnl+1 && bestKeptN >= a.n/2
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].PnL != out[j].PnL {
			return out[i].PnL < out[j].PnL // проблемные ячейки сверху
		}
		return out[i].Key < out[j].Key
	})
	return out
}

// saveGridLiveReport — отчёт на диск (переживает рестарт; показывает UI).
func saveGridLiveReport(dataDir string, st *gridState, cutDay string) {
	if dataDir == "" {
		return
	}
	path := filepath.Join(dataDir, "tune", "grid-live-report.json")
	rep := map[string]any{
		"builtAt": st.BuiltAt, "cutDay": cutDay, "days": st.Days, "top": st.Top,
		"aiEnabled": st.AIEnabled, "best": st.Best, "combos": st.Combos, "cells": st.Cells,
	}
	b, err := json.MarshalIndent(rep, "", "  ")
	if err == nil {
		tmp := path + ".tmp"
		if os.WriteFile(tmp, b, 0o644) == nil {
			_ = os.Rename(tmp, path)
		}
	}
}

// loadGridLiveReport — последний сохранённый отчёт (если задания в памяти нет).
func loadGridLiveReport(dataDir string) *gridState {
	if dataDir == "" {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(dataDir, "tune", "grid-live-report.json"))
	if err != nil {
		return nil
	}
	var rep struct {
		BuiltAt   string         `json:"builtAt"`
		Days      int            `json:"days"`
		Top       int            `json:"top"`
		AIEnabled bool           `json:"aiEnabled"`
		Best      *gridComboRes  `json:"best"`
		Combos    []gridComboRes `json:"combos"`
		Cells     []gridCell     `json:"cells"`
	}
	if json.Unmarshal(b, &rep) != nil || rep.Best == nil {
		return nil
	}
	return &gridState{Phase: "готово", BuiltAt: rep.BuiltAt, Days: rep.Days, Top: rep.Top,
		AIEnabled: rep.AIEnabled, Best: rep.Best, Combos: rep.Combos, Cells: rep.Cells}
}

// gridAppliedInfo — маркер «этот отчёт уже закреплён»: переживает рестарт
// (данные грида перечитываются с диска), чтобы статус в UI был постоянным.
type gridAppliedInfo struct {
	BuiltAt string `json:"builtAt"`
	At      string `json:"at"`
}

func gridAppliedPath(dataDir string) string {
	return filepath.Join(dataDir, "tune", "grid-applied.json")
}

func saveGridAppliedInfo(dataDir, builtAt, at string) {
	if dataDir == "" || builtAt == "" {
		return
	}
	os.MkdirAll(filepath.Join(dataDir, "tune"), 0o755)
	b, _ := json.Marshal(gridAppliedInfo{BuiltAt: builtAt, At: at})
	tmp := gridAppliedPath(dataDir) + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		_ = os.Rename(tmp, gridAppliedPath(dataDir))
	}
}

func loadGridAppliedInfo(dataDir string) gridAppliedInfo {
	var out gridAppliedInfo
	if b, err := os.ReadFile(gridAppliedPath(dataDir)); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

// applyGrid — «закрепить как автонастроенную»: лучшие параметры становятся базой
// живого провайдера самонастройки (SetBases), осмысленные пер-ячеечные пороги
// min-score записываются в tune-live.json (оси «тикер …» и ячейки контекста),
// каждая корректировка — в журнал параметров. Ослабляющие значения против
// флагов НЕ применяются (инвариант «провайдер только ужесточает»), но показываются
// в отчёте как рекомендация к смене флага запуска.
func (d *dashboard) applyGrid() (string, error) {
	g := d.gridJobP()
	st := g.snapshot()
	// После рестарта задание в памяти пусто, а отчёт на диске есть (его и
	// показывает UI): закрепляем по нему, иначе кнопка «Закрепить» всегда
	// падала с «нет завершённого перебора» при видимом отчёте.
	if st.Best == nil && !st.Running {
		if last := loadGridLiveReport(d.tuneDataDir); last != nil {
			last.Running = false
			st = *last
		}
	}
	if st.Best == nil {
		return "", fmt.Errorf("нет завершённого перебора — сначала запустите «Подобрать сейчас»")
	}
	if d.tune == nil {
		return "", fmt.Errorf("провайдер самонастройки не подключён (запустите движок)")
	}
	best := st.Best
	var applied []string
	// База: min-score и rvol применяются только НЕ слабее флаговых дефолтов
	// (сравнение с фактической базой провайдера: она может быть выше флаговой
	// из-за предыдущего закрепления).
	bases := d.providerBases()
	newBases := bases
	if v := best.Cfg.MinScore; v > bases.MinScore+1e-9 {
		newBases.MinScore = v
		applied = append(applied, fmt.Sprintf("min-score %.2f → %.2f", bases.MinScore, v))
	}
	if v := best.Cfg.RVOLMin; v > bases.RVOLMin+1e-9 {
		newBases.RVOLMin = v
		applied = append(applied, fmt.Sprintf("rvol %.2f → %.2f", bases.RVOLMin, v))
	}
	if len(applied) > 0 {
		// PinBases (а не SetBases): закрепление persists в tune-bases.json
		// и переживает рестарт, пока флаги запуска не изменились.
		d.tune.PinBases(newBases)
	}
	// Пер-ячеечные пороги (тикер × час × режим): оси «тикер X» и «NNч режим».
	var rules []tune.GridCellRule
	for _, c := range st.Cells {
		if !c.Apply {
			continue
		}
		rules = append(rules, tune.GridCellRule{Key: c.Key, Ticker: c.Ticker, Hour: c.Hour,
			Regime: c.Regime, BestTh: c.BestTh, KeptN: c.KeptN})
	}
	cellApplied := 0
	if len(rules) > 0 {
		cellApplied = d.tune.ApplyGridCells(rules, d.tuneBases, time.Now())
	}
	// База дашборда синхронизируется с применённой: следующий опрос состояния
	// не должен снова предлагать тот же конфиг как «более сильный». Маркер
	// «этот отчёт закреплён» — для постоянного статуса в UI. Оба пишутся ТОЛЬКО
	// при фактическом применении (база сдвинута или ячейки закреплены): no-op
	// из-за инварианта «только ужесточение» не должен помечать отчёт
	// как закреплённый.
	if len(applied) > 0 || cellApplied > 0 {
		d.tuneBases = newBases
		saveGridAppliedInfo(d.tuneDataDir, st.BuiltAt, time.Now().Format("02.01 15:04"))
	}
	// Рекомендации по остальным осям: лучшие значения против живых дефолтов флагов
	// (меняются рестартом — инвариант «провайдер только ужесточает»).
	recs := gridFlagRecommendations(best.Cfg)
	msg := "Закреплено: " + strings.Join(applied, "; ")
	if len(applied) == 0 {
		msg = fmt.Sprintf("База не менялась: лучшая конфигурация перебора (min-score %.2f, rvol %.2f) не сильнее текущей базы (%.2f/%.2f) — закрепляется только ужесточение",
			best.Cfg.MinScore, best.Cfg.RVOLMin, bases.MinScore, bases.RVOLMin)
	}
	if cellApplied > 0 {
		msg += fmt.Sprintf("; пер-ячеечных порогов min-score: %d", cellApplied)
	}
	if len(recs) > 0 {
		msg += fmt.Sprintf(". Рекомендации к флагам запуска (меняются рестартом): %s", strings.Join(recs, "; "))
	}
	log.Printf("[tune-grid] применение: %s", msg)
	return msg, nil
}

// gridFlagArgs — готовая строка флагов запуска для применения конфигурации c:
// зеркало gridFlagRecommendations в машиночитаемом виде (--флаг=значение),
// включая min-score/rvol/мин-обороты относительно ТЕКУЩЕЙ базы. Нужна, когда
// конфигурация ОСЛАБЛЯЕТ базу и закрепление провайдером невозможно (инвариант
// «только ужесточение»): путь применения — флаги запуска + рестарт.
func gridFlagArgs(c gridCombo, bases tune.Bases) string {
	var out []string
	addF := func(flag string, a, b float64, fmtv func(float64) string) {
		if math.Abs(a-b) > 1e-9 {
			out = append(out, fmt.Sprintf("--%s=%s", flag, fmtv(b)))
		}
	}
	addB := func(flag string, a, b bool) {
		if a != b {
			out = append(out, fmt.Sprintf("--%s=%t", flag, b))
		}
	}
	addI := func(flag string, a, b int) {
		if a != b {
			out = append(out, fmt.Sprintf("--%s=%d", flag, b))
		}
	}
	f2 := func(v float64) string { return fmt.Sprintf("%.2f", v) }
	f3 := func(v float64) string { return fmt.Sprintf("%.3f", v) }
	// Базовая тройка — относительно ТЕКУЩИХ флагов запуска (баз провайдера).
	addF("min-score", bases.MinScore, c.MinScore, f2)
	addF("rvol", bases.RVOLMin, c.RVOLMin, f2)
	addF("min-turnover", bases.MinTurnover, c.MinTurnover, func(v float64) string { return fmt.Sprintf("%.0f", v) })
	base := gridBaseCombo()
	addF("composite-gate", base.CompGate, c.CompGate, f2)
	addI("trend-filter", base.TrendBars, c.TrendBars)
	addF("breadth-min", base.BreadthMin, c.BreadthMin, f2)
	addF("max-vol", base.MaxVol, c.MaxVol, f2)
	addF("peak-pct", base.PeakPct, c.PeakPct, f2)
	addF("knife-pct", base.KnifePct, c.KnifePct, f2)
	addF("conflict-thr", base.ContradictThr, c.ContradictThr, f2)
	addI("no-entry-first", base.NoEntryFirstMin, c.NoEntryFirstMin)
	addI("last-entry", base.LastEntryMinute, c.LastEntryMinute)
	addF("min-price", base.MinEntryPrice, c.MinEntryPrice, f2)
	addB("momentum-gate", base.MomentumGate, c.MomentumGate)
	addB("vwap-filter", base.VWAPFilter, c.VWAPFilter)
	addB("rvol-comp-gate", base.RvolCompGate, c.RvolCompGate)
	addB("takeprofit", base.TakeProfit, c.TakeProfit)
	addB("trailing", base.Trailing, c.Trailing)
	addF("min-stop-pct", base.MinStopPct, c.MinStopPct, f3)
	addB("manage-winners", base.ManageWinners, c.ManageWinners)
	addF("manage-win-pct", base.ManageWinPct, c.ManageWinPct, f3)
	addB("scale-out", base.ScaleOut, c.ScaleOut)
	addF("scale-first", base.ScaleFirst, c.ScaleFirst, f2)
	addF("grind-pct", base.GrindPct, c.GrindPct, f3)
	addI("grind-mins", base.GrindMins, c.GrindMins)
	addF("min-exit-profit", base.MinExitProfit, c.MinExitProfit, f3)
	addF("early-exit-loss", base.EarlyExitLoss, c.EarlyExitLoss, f3)
	addI("after-loss-cooldown", base.LossCooldown*5, c.LossCooldown*5)
	addF("stop-veto-comp", base.StopVetoComp, c.StopVetoComp, f2)
	addI("max-positions", base.MaxPositions, c.MaxPositions)
	addB("rebalance", base.Rebalance, c.Rebalance)
	addF("risk-per-trade", base.PerTradeRisk, c.PerTradeRisk, f3)
	addF("risk-max-daily-loss", base.MaxDailyLoss, c.MaxDailyLoss, f3)
	addF("risk-max-pos-share", base.MaxPosShare, c.MaxPosShare, f2)
	addF("panic-stop", base.PanicStopPct, c.PanicStopPct, f3)
	addB("use-vol-stop", base.UseVolStop, c.UseVolStop)
	addI("adv-streak", base.AdvStreak, c.AdvStreak)
	addF("adv-scale", base.AdvScale, c.AdvScale, f2)
	addF("adv-block-wr", base.AdvBlockWR, c.AdvBlockWR, f2)
	addI("adv-min-trades", base.AdvMinTrades, c.AdvMinTrades)
	addF("adv-trial-score", base.AdvTrialScore, c.AdvTrialScore, f2)
	addF("adv-trial-size", base.AdvTrialSize, c.AdvTrialSize, f2)
	addB("intraday", base.Intraday, c.Intraday)
	addF("ai-min-rvol", base.AIMinRvol, c.AIMinRvol, f2)
	addF("ai-early-relax-gate", base.AIEarlyRelaxSize, c.AIEarlyRelaxSize, f2)
	addF("ai-early-min-rvol", base.AIMinRvolEarly, c.AIMinRvolEarly, f2)
	return strings.Join(out, " ")
}

// gridFlagRecommendations — отличия лучшей комбинации от живых дефолтов флагов
// (05.10.2026): список «--флаг: было → стало» для закрепления рестартом.
func gridFlagRecommendations(c gridCombo) []string {
	base := gridBaseCombo()
	var out []string
	addF := func(flag string, a, b float64, fmtv func(float64) string) {
		if math.Abs(a-b) > 1e-9 {
			out = append(out, fmt.Sprintf("--%s: %s → %s", flag, fmtv(a), fmtv(b)))
		}
	}
	addB := func(flag string, a, b bool) {
		if a != b {
			out = append(out, fmt.Sprintf("--%s: %t → %t", flag, a, b))
		}
	}
	addI := func(flag string, a, b int) {
		if a != b {
			out = append(out, fmt.Sprintf("--%s: %d → %d", flag, a, b))
		}
	}
	f2 := func(v float64) string { return fmt.Sprintf("%.2f", v) }
	f3 := func(v float64) string { return fmt.Sprintf("%.3f", v) }
	addF("composite-gate", base.CompGate, c.CompGate, f2)
	addI("trend-filter", base.TrendBars, c.TrendBars)
	addF("breadth-min", base.BreadthMin, c.BreadthMin, f2)
	addF("max-vol", base.MaxVol, c.MaxVol, f2)
	addF("peak-pct", base.PeakPct, c.PeakPct, f2)
	addF("knife-pct", base.KnifePct, c.KnifePct, f2)
	addF("conflict-thr", base.ContradictThr, c.ContradictThr, f2)
	addF("min-turnover", base.MinTurnover, c.MinTurnover, func(v float64) string { return fmt.Sprintf("%.0f", v) })
	addI("no-entry-first", base.NoEntryFirstMin, c.NoEntryFirstMin)
	addI("last-entry", base.LastEntryMinute, c.LastEntryMinute)
	addF("min-price", base.MinEntryPrice, c.MinEntryPrice, f2)
	addB("momentum-gate", base.MomentumGate, c.MomentumGate)
	addB("vwap-filter", base.VWAPFilter, c.VWAPFilter)
	addB("rvol-comp-gate", base.RvolCompGate, c.RvolCompGate)
	addB("takeprofit", base.TakeProfit, c.TakeProfit)
	addB("trailing", base.Trailing, c.Trailing)
	addF("min-stop-pct", base.MinStopPct, c.MinStopPct, f3)
	addB("manage-winners", base.ManageWinners, c.ManageWinners)
	addF("manage-win-pct", base.ManageWinPct, c.ManageWinPct, f3)
	addB("scale-out", base.ScaleOut, c.ScaleOut)
	addF("scale-first", base.ScaleFirst, c.ScaleFirst, f2)
	addF("grind-pct", base.GrindPct, c.GrindPct, f3)
	addI("grind-mins", base.GrindMins, c.GrindMins)
	addF("min-exit-profit", base.MinExitProfit, c.MinExitProfit, f3)
	addF("early-exit-loss", base.EarlyExitLoss, c.EarlyExitLoss, f3)
	// Кулдауны в корзине — в барах по 5 мин; живые флаги — в минутах.
	addI("after-loss-cooldown", base.LossCooldown*5, c.LossCooldown*5)
	addF("stop-veto-comp", base.StopVetoComp, c.StopVetoComp, f2)
	addI("max-positions", base.MaxPositions, c.MaxPositions)
	addB("rebalance", base.Rebalance, c.Rebalance)
	// Риск-блок, адаптация, внутридневка (перебираются гридом с 05.10.2026).
	addF("risk-per-trade", base.PerTradeRisk, c.PerTradeRisk, f3)
	addF("risk-max-daily-loss", base.MaxDailyLoss, c.MaxDailyLoss, f3)
	addF("risk-max-pos-share", base.MaxPosShare, c.MaxPosShare, f2)
	addF("panic-stop", base.PanicStopPct, c.PanicStopPct, f3)
	addB("use-vol-stop", base.UseVolStop, c.UseVolStop)
	addI("adv-streak", base.AdvStreak, c.AdvStreak)
	addF("adv-scale", base.AdvScale, c.AdvScale, f2)
	addF("adv-block-wr", base.AdvBlockWR, c.AdvBlockWR, f2)
	addI("adv-min-trades", base.AdvMinTrades, c.AdvMinTrades)
	addF("adv-trial-score", base.AdvTrialScore, c.AdvTrialScore, f2)
	addF("adv-trial-size", base.AdvTrialSize, c.AdvTrialSize, f2)
	addB("intraday", base.Intraday, c.Intraday)
	addF("ai-min-rvol", base.AIMinRvol, c.AIMinRvol, f2)
	addF("ai-early-relax-gate", base.AIEarlyRelaxSize, c.AIEarlyRelaxSize, f2)
	addF("ai-early-min-rvol", base.AIMinRvolEarly, c.AIMinRvolEarly, f2)
	return out
}

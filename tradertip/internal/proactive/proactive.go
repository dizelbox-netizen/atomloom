// Package proactive — проактивный контур «план сессии + обогащение решений»
// (ТЗ Часть B, шаг 4: только статические правила B1/B2, без вероятностей и Монте-Карло).
//
// Архитектурные ограничения (B0, НЕ ОТСТУПАТЬ):
//   - контур НЕ генерирует сделок: сигнал на вход даёт ТОЛЬКО стратегия;
//   - контур может ЗАПРЕТИТЬ вход (filter_by_plan) и ПОДСТРОИТЬ размер;
//   - открытая через ветку позиция управляется планом выхода ветки (ExitPlan),
//     прописанным ДО входа; без ветки — fallback на прежнее поведение.
package proactive

import (
	"slices"
	"time"
)

// Cfg — конфигурация контура (все пороги — в конфиг с дефолтами, ТЗ «Техтребования»).
type Cfg struct {
	Enabled bool `json:"enabled"`

	// B2: не более BranchCap активных веток на бумагу (включая «ничего не делать»).
	// v2: разворотные ветки на каждый уровень плана (VWAP, узлы объёма,
	// вчерашние экстремумы) — до 6 активных + «ничего не делать».
	BranchCap int `json:"branch_cap"`
	// T удержания пробоя, баров 5-м (HoldBars=2 → 10 минут).
	HoldBars int `json:"hold_bars"`
	// Объём бара пробоя ≥ VolMult × медианного объёма бара этой бумаги.
	VolMult float64 `json:"vol_mult"`
	// Вход не дальше MaxDistATR × ATR от уровня (дальше — ситуация не та).
	MaxDistATR float64 `json:"max_dist_atr"`

	// Мягкий режим (бэклог шага 4): сигнал вне веток плана НЕ отклоняется, а
	// торгуется урезанным размером SoftSizeMul. Контур из фильтра превращается
	// в подстройку размера — «резать прибыль» больше не может; жёсткими
	// остаются только структурные отказы (окна, бюджет, вето ИИ).
	SoftMode    bool    `json:"soft_mode"`
	SoftSizeMul float64 `json:"soft_size_mul"`
	// Ветки продолжения (пробой уровня с объёмом) на 5-минутном рынке
	// анти-отбирают входы (A/B 06.10: одобренные пробои хуже среднего во всех
	// трёх окнах) — торгуются урезанным размером. Разворотные ветки (откат к
	// уровню) — полный размер.
	BreakoutSizeMul float64 `json:"breakout_size_mul"`
	// Подтверждение ИИ-модулем (бэклог «подтверждение ИИ», мягкое): aiScore×dir
	// ≤ −AIConfirm — нейросеть против направления, вход платит размером
	// (×AIAgainstMul), но не отменяется: решение остаётся за стратегией.
	AIConfirm float64 `json:"ai_confirm"`
	// Множитель размера при «ИИ против» (см. AIConfirm). 0 — вето выключено.
	AIAgainstMul float64 `json:"ai_against_mul"`

	// Разворотная ветка (откат к уровню): за последние PullLook баров цена
	// отходила от уровня не меньше чем на PullMinATR×ATR (был ход — есть к чему
	// возвращаться) и держится по нужную сторону уровня HoldBars баров.
	PullLook   int     `json:"pull_look_bars"`
	PullMinATR float64 `json:"pull_min_atr"`

	// Кластеры объёма (уровни плана v2): бин цены собирает ≥ NodeMult × среднего
	// объёма бина — уровень-«магнит» поддержки/сопротивления; NodeBins бинов на день.
	NodeBins int     `json:"node_bins"`
	NodeMult float64 `json:"node_mult"`

	// B5 — Монте-Карло при входе (после filter_by_plan, до исполнения):
	// MCSim траекторий (исторический bootstrap приращений бумаги);
	// P(стоп раньше тейка) > MCMaxPStop — кандидат отклоняется (ветка не
	// торгуется), иначе при MCScale размер ×(1−P) с полом 0.5.
	// 0 — выключено (дефолт: вклад B5 оценивается A/B-рогом C).
	MCSim      int     `json:"mc_sim"`
	MCMaxPStop float64 `json:"mc_max_pstop"`
	MCScale    bool    `json:"mc_scale"`

	// План выхода ветки (B2), ×ATR(14) 5-м баров от цены входа.
	StopATR  float64 `json:"stop_atr"`
	TakeATR  float64 `json:"take_atr"`
	TrailATR float64 `json:"trail_atr"`
	// «Цель достигнута → стоп в безубыток»: доля пути к тейку (1.0 = весь путь).
	BreakEvenFrac float64 `json:"break_even_frac"`
	// Флет-выход: минут без прогресса (ret < половины стопа) → выход.
	FlatMins int `json:"flat_mins"`
	// Всплеск объёма против позиции: объём бара ≥ VolSpikeMult × медианы при ret<0 → выход.
	VolSpikeMult float64 `json:"vol_spike_mult"`

	// Риск-бюджет дня (B1): максимум сделок; дневной лимит убытка наследуется
	// из риск-конфига корзины (SetBudget).
	MaxTradesPerDay int `json:"max_trades_per_day"`

	// Суженный режим дня: после убыточного дня (P/L ≤ −NarrowLossPct×капитал)
	// размер ×NarrowSizeMul и только топ-N бумаг по приоритету.
	NarrowLossPct float64 `json:"narrow_loss_pct"`
	NarrowSizeMul float64 `json:"narrow_size_mul"`
	NarrowTopN    int     `json:"narrow_top_n"`

	// Запрещённые окна (минуты от 10:00 МСК, полуинтервал [From,To)) и причины.
	Forbidden []ForbiddenWin `json:"forbidden"`

	// Деактивация ветки: нет срабатываний BranchIdleSessions сессий подряд.
	BranchIdleSessions int    `json:"branch_idle_sessions"`
	RegistryPath       string `json:"registry_path"`
}

// Clone detaches the only reference-valued parameter. Runtime plans, budgets
// and registry state belong to Controller and are not configuration fields.
func (c Cfg) Clone() Cfg {
	c.Forbidden = slices.Clone(c.Forbidden)
	return c
}

// ForbiddenWin — запрещённое окно входов (B1): аукцион/первый всплеск/обед/закрытие.
type ForbiddenWin struct {
	From, To int    // минуты от 10:00 МСК
	Reason   string `json:",omitempty"`
}

func defaultForbiddenWindows(reviewedSchedule bool) []ForbiddenWin {
	windows := []ForbiddenWin{{From: 0, To: 15, Reason: "первый установочный всплеск"}}
	if !reviewedSchedule {
		windows = append(windows, ForbiddenWin{From: 235, To: 250, Reason: "дневной аукцион/обед"})
	}
	return append(windows, ForbiddenWin{From: 500, To: 530, Reason: "предзакрытие"})
}

// DefaultCfg — встроенные дефолты (перед применением грузится из
// data/tune/proactive.json при наличии).
func DefaultCfg() Cfg {
	return Cfg{
		Enabled:         true,
		BranchCap:       7,
		HoldBars:        2,
		VolMult:         1.0,
		MaxDistATR:      1.0,
		SoftMode:        true,
		SoftSizeMul:     0.75,
		BreakoutSizeMul: 0.5,
		AIConfirm:       0.5,
		AIAgainstMul:    0.5,
		PullLook:        12,
		PullMinATR:      0.5,
		NodeBins:        24,
		NodeMult:        1.5,
		MCSim:           0,
		MCMaxPStop:      0.62,
		MCScale:         true,
		StopATR:         2.0,
		TakeATR:         3.0,
		TrailATR:        2.0,
		BreakEvenFrac:   1.0,
		FlatMins:        30,
		VolSpikeMult:    3.0,
		MaxTradesPerDay: 8,
		NarrowLossPct:   0.005,
		NarrowSizeMul:   0.5,
		NarrowTopN:      5,

		Forbidden:          defaultForbiddenWindows(false),
		BranchIdleSessions: 5,
		RegistryPath:       "data/proactive/branches.jsonl",
	}
}

// Level — уровень из плана сессии (B1): вчерашние экстремумы, VWAP
// и кластеры объёма предыдущего дня (узлы «аномального» объёма).
type Level struct {
	Kind  string `json:"kind"` // prevHigh | prevLow | prevVWAP | node
	Price float64
}

// ExitPlan — план выхода, прописанный ДО входа (B2).
type ExitPlan struct {
	StopATR, TakeATR, TrailATR float64
	BreakEvenFrac              float64
	FlatMins                   int
	VolSpikeMult               float64
}

// BranchStats — статистика ветки (срабатывания/исходы накапливаются).
type BranchStats struct {
	Fires    int     `json:"fires"`
	Trades   int     `json:"trades"`
	PnL      float64 `json:"pnl"`
	LastFire string  `json:"last_fire"` // дата последнего срабатывания
}

// Branch — ветка сценария уровня (B2). Ветка «ничего не делать» — Kind "none",
// Dir 0: она не открывает позиций, её смысл — валидный исход «сигнал вне
// уровней плана → отказ» (в мягком режиме — торгуется с SoftSizeMul).
type Branch struct {
	ID     string      `json:"id"`
	Ticker string      `json:"ticker"`
	Kind   string      `json:"kind"` // breakoutHigh | breakoutLow | pullbackLevel | none
	Dir    int         `json:"dir"`  // +1 лонг, -1 шорт, 0 ничего
	Level  Level       `json:"level"`
	Exit   ExitPlan    `json:"exit"`
	Stats  BranchStats `json:"stats"`
	Active bool        `json:"active"`
	// SizeMul — множитель размера входа через ветку: разворотные (откат к
	// уровню) — 1.0, продолжения (пробой) — cfg.BreakoutSizeMul.
	SizeMul float64 `json:"size_mul,omitempty"`

	// Рантайм-кэши контекста бумаги (не персистятся): ATR и медианный объём
	// бара предыдущего дня — для предиката пробоя.
	atr       float64 `json:"-"`
	medianVol float64 `json:"-"`
}

// DayAgg — агрегаты предыдущего дня по бумаге (для построения плана нового дня).
type DayAgg struct {
	High, Low, VWAP, ATR, MedianVol, Close float64
	// Nodes — кластеры объёма дня (B1 v2): цены бинов с аномальным объёмом,
	// по возрастанию цены; «магниты» поддержки/сопротивления.
	Nodes []float64 `json:"nodes,omitempty"`
}

// PlanDay — план одной сессии по одной бумаге (B1+B2).
type PlanDay struct {
	PreviousDate string `json:"previousDate,omitempty"`
	Date         string
	Ticker       string
	Mode         string // обычный | суженный
	Priority     float64
	Levels       []Level
	Branches     []*Branch
	DayAgg
}

// msk — часовой пояс сессии (совпадает с корзинным бэктестом).
var msk = time.FixedZone("MSK", 3*60*60)

// sessionOpen — 10:00 МСК, от него считаются минуты запрета.
func minutesOfDay(t time.Time) int {
	lt := t.In(msk)
	return lt.Hour()*60 + lt.Minute() - 600
}

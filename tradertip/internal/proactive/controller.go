package proactive

import (
	"sort"
	"sync"
	"time"
)

// barCtx — бар тикера, скормленный контуру корзиной (для предикатов удержания,
// всплеска объёма и флета).
type barCtx struct {
	t time.Time
	c float64 // close
	v float64 // volume
}

const invalidPlanHistory = "предыстория плана не подтверждена"

// RejectEvent — запись журнала решений: сигнал → вердикт фильтра с причиной
// (ТЗ «Логи по каждому решению»); контрфактический P/L добавляет корзина.
type RejectEvent struct {
	Date   string  `json:"date"`
	Ticker string  `json:"ticker"`
	Time   string  `json:"time"`
	Reason string  `json:"reason"`
	PL     float64 `json:"pl,omitempty"` // контрфактический исход (постфактум)
}

// Stats — метрики A/B проактивного контура (ТЗ Часть C).
type Stats struct {
	DayPnL         float64        `json:"day_pnl"`
	Approved       int            `json:"approved"`      // кандидатов, разрешённых контуром
	ApprovedPL     float64        `json:"approved_pl"`   // суммарный P/L разрешённых сделок
	ApprovedSoft   int            `json:"approved_soft"` // из них разрешённых мягким режимом (вне веток)
	FullN, SoftN   int            `json:"-"`             // сделок полным размером / с множителем контура
	FullPL, SoftPL float64        `json:"-"`             // их суммарный P/L (дискриминация размера)
	MCRun          int            `json:"-"`             // B5: кандидатов оценено Монте-Карло
	MCRejected     int            `json:"-"`             // B5: отклонено по P(стоп раньше тейка)
	MCPStopSum     float64        `json:"-"`             // B5: сумма P(стоп) по оценённым (среднее = /MCRun)
	Rejected       int            `json:"rejected"`      // отклонённых кандидатов
	RejectedPL     float64        `json:"rejected_pl"`   // контрфактический суммарный P/L отклонённых
	RejectedWins   int            `json:"rejected_wins"` // из них контрфактически прибыльных
	Reasons        map[string]int `json:"reasons"`       // отказы по причинам
	BranchFires    map[string]int `json:"branch_fires"`  // срабатывания веток по типам
}

// Controller — дневной контролёр (B4 в объёме шага 4: filter_by_plan + учёт).
// ЗАПРЕЩЁН открывать позиции: только разрешать/запрещать сигналы стратегий.
type Controller struct {
	cfg Cfg
	mu  sync.Mutex

	plans   map[string]*PlanDay // тикер → план текущего дня
	recent  map[string][]barCtx // хвост баров тикера
	curDate string

	dayTrades     int
	dayPnL        float64
	dayEquity     float64
	prevDayPnL    float64
	lossLimitFrac float64 // дневной лимит убытка (наследует Risk.MaxDailyLoss)
	budgetUnknown bool    // incomplete execution-budget evidence; never permits entries

	priority map[string]float64
	stats    Stats
	rejects  []RejectEvent
	regPath  string
	noPrev   int               // отладка: сколько раз не нашёлся предыдущий день
	issues   map[string]string // rejected/malformed current-session observations
	registry registryWriter    // filesystem diagnostics only; excluded from execution replay
}

// regLine — строка персистентного реестра веток (JSONL): срабатывания и исходы
// сделок, проведённых через ветку (для статистики и деактивации, ТЗ B2).
type regLine struct {
	Date   string  `json:"date"`
	Ticker string  `json:"ticker"`
	Branch string  `json:"branch"`
	Kind   string  `json:"kind"`
	Dir    int     `json:"dir"`
	PnL    float64 `json:"pnl"`
}

// New — контролёр с конфигурацией (пороги по умолчанию — DefaultCfg).
func New(cfg Cfg) *Controller {
	return newController(cfg, true)
}

// NewIsolated owns its state and never reads or appends the caller's registry.
// Live callers continue to use New and retain their existing persistence.
func NewIsolated(cfg Cfg) *Controller { return newController(cfg, false) }

func newController(cfg Cfg, persistent bool) *Controller {
	cfg = cfg.Clone()
	if cfg.BranchCap <= 0 {
		cfg.BranchCap = 4
	}
	if cfg.HoldBars < 1 {
		cfg.HoldBars = 1
	}
	if !persistent {
		cfg.RegistryPath = ""
	} else if cfg.RegistryPath == "" {
		cfg.RegistryPath = "data/proactive/branches.jsonl"
	}
	return &Controller{
		cfg:      cfg,
		plans:    map[string]*PlanDay{},
		recent:   map[string][]barCtx{},
		priority: map[string]float64{},
		stats: Stats{
			Reasons:     map[string]int{},
			BranchFires: map[string]int{},
		},
		regPath: cfg.RegistryPath,
		issues:  map[string]string{},
	}
}

// Config returns the normalized, owned configuration. It never returns the
// controller's plans, day counters or a shared Forbidden slice.
func (c *Controller) Config() Cfg { return c.cfg.Clone() }

// SetBudget — риск-бюджет дня: дневной лимит убытка (доля капитала) и капитал.
func (c *Controller) SetBudget(lossLimitFrac, equity float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lossLimitFrac = lossLimitFrac
	c.dayEquity = equity
}

// RollDay — стык торгового дня: P/L вчерашнего дня становится фактором
// суженного режима, счётчики дня обнуляются.
func (c *Controller) RollDay(prevDayPnL float64) {
	c.mu.Lock()
	c.prevDayPnL = prevDayPnL
	c.dayPnL = 0
	c.dayTrades = 0
	c.mu.Unlock()
}

// BeginDay must run before opening executions; the first subsequent Feed must
// not erase their entry count or realized cash-budget changes.
func (c *Controller) BeginDay(date string) { c.mu.Lock(); defer c.mu.Unlock(); c.beginDayLocked(date) }

// EffectiveEntryLimit combines the separate daily caps enforced at submission.
// A disabled cap does not reduce a positive cap from the other component.
func EffectiveEntryLimit(engine int, planEnabled bool, plan int) int {
	if planEnabled && plan > 0 && (engine <= 0 || plan < engine) {
		return plan
	}
	return engine
}

func (c *Controller) beginDayLocked(date string) {
	if !validRuntimeDate(date) || c.curDate != "" && date < c.curDate {
		return
	}
	if c.curDate != date {
		c.curDate = date
		c.dayTrades = 0
		c.dayPnL = 0
		c.budgetUnknown = false
		c.recent = map[string][]barCtx{}
		c.issues = map[string]string{}
	}
}

func (c *Controller) budgetReasonLocked(newAdmission bool) string {
	if c.budgetUnknown {
		return "история бюджета дня не подтверждена"
	}
	if !runtimeFinite(c.dayPnL) || !runtimeFinite(c.prevDayPnL) || !runtimeFinite(c.dayEquity) || !runtimeFinite(c.lossLimitFrac) || c.dayEquity < 0 || c.lossLimitFrac < 0 || c.lossLimitFrac > 1 || c.dayTrades < 0 {
		return "данные бюджета дня не подтверждены"
	}
	if c.lossLimitFrac > 0 && c.dayEquity == 0 {
		return "нет подтверждённой оценки капитала для дневного лимита убытка"
	}
	if newAdmission && c.cfg.MaxTradesPerDay > 0 && c.dayTrades >= c.cfg.MaxTradesPerDay {
		return "лимит сделок дня"
	}
	if c.lossLimitFrac > 0 && c.dayEquity > 0 && c.dayPnL <= -c.lossLimitFrac*c.dayEquity {
		return "бюджет дня исчерпан"
	}
	return ""
}

// EntryBudgetAllowed rechecks budget at execution, without firing branches or
// repeating signal statistics.
func (c *Controller) EntryBudgetAllowed() (bool, string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	reason := c.budgetReasonLocked(true)
	return reason == "", reason
}

// WorkingEntryRiskReason applies the loss limit to an admitted order. Its
// admission already consumed quota, so a full quota does not cancel it.
func (c *Controller) WorkingEntryRiskReason() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.budgetReasonLocked(false)
}

func (c *Controller) OnRealized(pnl float64) { c.mu.Lock(); c.dayPnL += pnl; c.mu.Unlock() }

// SetPriorities — приоритеты бумаг (оборот × стабильность) для суженного режима.
func (c *Controller) SetPriorities(m map[string]float64) {
	c.mu.Lock()
	c.priority = make(map[string]float64, len(m))
	for k, v := range m {
		c.priority[k] = v
	}
	c.mu.Unlock()
}

// (c *Controller) rankOf — место бумаги по приоритету (0 = самая приоритетная).
func (c *Controller) rankOf(ticker string) int {
	type pr struct {
		tk string
		v  float64
	}
	arr := make([]pr, 0, len(c.priority))
	for tk, v := range c.priority {
		arr = append(arr, pr{tk, v})
	}
	sort.Slice(arr, func(i, j int) bool {
		if arr[i].v == arr[j].v {
			return arr[i].tk < arr[j].tk
		}
		return arr[i].v > arr[j].v
	})
	for i, p := range arr {
		if p.tk == ticker {
			return i
		}
	}
	return 1 << 30
}

// NeedsPlan reports whether this session is still waiting for usable history.
func (c *Controller) NeedsPlan(ticker, date string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.needsPlanLocked(ticker, date)
}

func (c *Controller) needsPlanLocked(ticker, date string) bool {
	p := c.plans[ticker]
	return p == nil || p.Date != date || p.Mode == "вне плана" && p.PreviousDate == ""
}

// Feed adds a closed bar and builds the session plan from the previous day.
// An identical repeat of the latest bar can supply missing history.
func (c *Controller) Feed(ticker, date string, t time.Time, close, volume float64, aggs map[string]DayAgg) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !validRuntimeDate(date) || t.IsZero() || t.In(msk).Format("2006-01-02") != date || c.curDate != "" && date < c.curDate {
		return
	}
	c.beginDayLocked(date)
	if !runtimeFinite(close) || close <= 0 || !runtimeFinite(volume) || volume < 0 {
		c.issues[ticker] = "данные плана не подтверждены"
		return
	}
	rc := c.recent[ticker]
	if len(rc) > 0 && !t.After(rc[len(rc)-1].t) {
		last := rc[len(rc)-1]
		if t.Before(last.t) {
			return
		}
		if close != last.c || volume != last.v {
			c.issues[ticker] = "данные плана не подтверждены"
			return
		}
	} else {
		rc = append(rc, barCtx{t: t, c: close, v: volume})
		if n := 32; len(rc) > n {
			rc = rc[len(rc)-n:]
		}
		c.recent[ticker] = rc
	}

	if !c.needsPlanLocked(ticker, date) {
		return
	}
	var prev DayAgg
	prevDate := ""
	for d, agg := range aggs {
		if d < date && d > prevDate {
			prevDate, prev = d, agg
		}
	}
	if prevDate == "" {
		if p := c.plans[ticker]; p == nil || p.Date != date {
			c.noPrev++
			c.plans[ticker] = &PlanDay{Date: date, Ticker: ticker, Mode: "вне плана"}
		}
		return
	}
	if !validRuntimeDate(prevDate) || !validRuntimeAggregate(prev) {
		if c.issues[ticker] == "" {
			c.issues[ticker] = invalidPlanHistory
		}
		return
	}
	if c.issues[ticker] == invalidPlanHistory {
		delete(c.issues, ticker)
	}
	pl := BuildDay(c.cfg, ticker, date, prev, c.rankOf(ticker), c.prevDayPnL, c.dayEquity)
	if pl == nil {
		pl = &PlanDay{Date: date, Ticker: ticker, Mode: "вне плана"}
	}
	for _, br := range pl.Branches {
		br.atr = prev.ATR
		br.medianVol = prev.MedianVol
	}
	pl.PreviousDate = prevDate
	c.plans[ticker] = pl
}

// Filter — filter_by_plan(signal, ticker, now) из ТЗ B0/B4: разрешить или
// запретить вход, сгенерированный стратегией. Возвращает (ok, причина, ветка,
// множитель размера). aiScore — сила сигнала ИИ-модуля на баре (0 — нет
// данных), используется для вето «нейросеть против направления». Отказ —
// всегда с причиной в журнале решений.
func (c *Controller) Filter(ticker, date string, t time.Time, price float64, dir int, aiScore float64) (bool, string, *Branch, float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if reason := c.runtimeEntryIssueLocked(ticker, date, t, price, dir, aiScore); reason != "" {
		return c.reject(ticker, date, t, reason), reason, nil, 1
	}
	// Запрещённые окна (B1): аукцион/первый всплеск/обед/предзакрытие.
	m := minutesOfDay(t)
	for _, w := range c.cfg.Forbidden {
		if m >= w.From && m < w.To {
			return c.reject(ticker, date, t, "окно запрещено: "+w.Reason), "окно запрещено: " + w.Reason, nil, 1
		}
	}
	// Риск-бюджет дня (B1/B4): лимит сделок и дневной лимит убытка. При
	// исчерпании бюджета прекращается ПОИСК (отказ всем кандидатам), открытые
	// позиции продолжают управляться своими exit-планами.
	if reason := c.budgetReasonLocked(true); reason != "" {
		return c.reject(ticker, date, t, reason), reason, nil, 1
	}
	pl := c.plans[ticker]
	if pl == nil || pl.Mode == "вне плана" {
		return c.reject(ticker, date, t, "бумага вне плана дня"), "бумага вне плана дня", nil, 1
	}
	if pl.Date != date {
		reason := "план другой торговой сессии"
		return c.reject(ticker, date, t, reason), reason, nil, 1
	}
	mul := 1.0
	if pl.Mode == "суженный" {
		mul = c.cfg.NarrowSizeMul
	}
	// Подтверждение ИИ-модулем (мягкое, бэклог шага 4): нейросеть против
	// направления — вход платит размером, но не отменяется (решение остаётся
	// за стратегией; жёсткое вето в A/B 06.10 срезало прибыльных кандидатов).
	if c.cfg.AIConfirm > 0 && c.cfg.AIAgainstMul > 0 && aiScore*float64(dir) <= -c.cfg.AIConfirm {
		mul *= c.cfg.AIAgainstMul
	}
	// Совпадение сигнала с активной веткой (B2): контур НЕ генерирует сигнал,
	// только проверяет наличие прописанной до входа ветки. Разворотные ветки
	// (откат к уровню) приоритетнее пробойных — первые торгуются полным
	// размером, вторые урезанным (данные A/B: пробои анти-отбирают входы).
	var pull, brk *Branch
	for _, br := range pl.Branches {
		if br.Dir != dir || !br.Active || br.Kind == "none" {
			continue
		}
		if ok, _ := br.TriggerOK(c.cfg, c.recent[ticker]); ok {
			if br.Kind == "pullbackLevel" {
				if pull == nil {
					pull = br
				}
			} else if brk == nil {
				brk = br
			}
		}
	}
	if pull != nil {
		c.stats.BranchFires[pull.Kind]++
		pull.Stats.Fires++
		pull.Stats.LastFire = date
		return true, "", cloneRuntimeBranch(pull), mul * pull.SizeMul
	}
	if brk != nil {
		c.stats.BranchFires[brk.Kind]++
		brk.Stats.Fires++
		brk.Stats.LastFire = date
		return true, "", cloneRuntimeBranch(brk), mul * brk.SizeMul
	}
	// Мягкий режим (бэклог): сигнал вне веток плана не отклоняется, а торгуется
	// урезанным размером — открытая позиция без ветки ведёт обычная механика
	// стратегии (fallback, ТЗ B4).
	if c.cfg.SoftMode && c.cfg.SoftSizeMul > 0 {
		c.stats.ApprovedSoft++
		return true, "", nil, mul * c.cfg.SoftSizeMul
	}
	// Ветка «ничего не делать» — валидный исход: сигнал вне уровней плана.
	return c.reject(ticker, date, t, "ветка: ничего не делать (сигнал вне уровней плана)"),
		"ветка: ничего не делать (сигнал вне уровней плана)", nil, 1
}

// reject — фиксация отказа с причиной в журнал решений.
func (c *Controller) reject(ticker, date string, t time.Time, reason string) bool {
	c.stats.Reasons[reason]++
	c.stats.Rejected++
	c.rejects = append(c.rejects, RejectEvent{Date: date, Ticker: ticker,
		Time: t.In(msk).Format("15:04"), Reason: reason})
	return false
}

// SetRejectPL — контрфактический исход последнего неотслеженного отклонённого
// кандидата тикера (заполняется корзиной по мере виртуального трекинга).
func (c *Controller) SetRejectPL(ticker string, pl float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stats.RejectedPL += pl
	if pl > 0 {
		c.stats.RejectedWins++
	}
	for i := len(c.rejects) - 1; i >= 0; i-- {
		if c.rejects[i].Ticker == ticker && c.rejects[i].PL == 0 {
			c.rejects[i].PL = pl
			break
		}
	}
}

// ResistAbove — ближайший уровень сопротивления ВЫШЕ цены из плана сессии
// (вчерашний хай prevHigh, узлы объёма, prevVWAP; T320, 29.10.2026: гейт
// «дистанция до сопротивления» обходных входов). 0 — плана нет («вне плана»)
// или уровней выше цены нет (цена уже выше всех уровней — сопротивления нет).
func (c *Controller) ResistAbove(ticker string, price float64) float64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	pl := c.plans[ticker]
	if pl == nil || pl.Mode == "вне плана" {
		return 0
	}
	best := 0.0
	for _, lv := range pl.Levels {
		if lv.Price > price && (best == 0 || lv.Price < best) {
			best = lv.Price
		}
	}
	return best
}

// PlanATR — ATR предыдущего дня из плана сессии (для гейта «дистанция до
// сопротивления» в ATR, T320). 0 — плана нет или ATR не посчитан.
func (c *Controller) PlanATR(ticker string) float64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	pl := c.plans[ticker]
	if pl == nil || pl.Mode == "вне плана" {
		return 0
	}
	return pl.DayAgg.ATR
}

// OnEntry — учёт разрешённого входа (бюджет дня, статистика ветки).
func (c *Controller) OnEntry(ticker string, br *Branch) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.dayTrades++
	c.onEntryStatsLocked(ticker, br)
}

func (c *Controller) onEntryStatsLocked(ticker string, br *Branch) {
	c.stats.Approved++
	if br != nil {
		br.Stats.Trades++
		if owned := c.ownedBranchLocked(ticker, br.ID); owned != nil && owned != br {
			owned.Stats.Trades++
		}
	}
}

// NoteMC — учёт прогонов Монте-Карло при входе (B5): сколько кандидатов
// оценено и сколько отклонено по P(стоп раньше тейка).
func (c *Controller) NoteMC(pStop float64, rejected bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stats.MCRun++
	c.stats.MCPStopSum += pStop
	if rejected {
		c.stats.MCRejected++
	}
}

func (c *Controller) NoteMCRefusal(ticker string, at time.Time, reason string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.reject(ticker, at.In(msk).Format("2006-01-02"), at, "MC: "+MCExplanation(reason))
}

// OnClose — учёт закрытия сделки (дневной P/L, статистика ветки и класса
// размера, реестр JSONL). mul — итоговый множитель размера контура на входе:
// mul ≥ 1 — полноразмерная сделка, mul < 1 — контур платил размером.
func (c *Controller) OnClose(ticker, date string, pnl float64, br *Branch, mul float64) {
	c.OnCloseSettled(ticker, date, pnl, pnl, br, mul)
}

// OnCloseSettled separates a completed lifecycle outcome from this execution's
// day-budget contribution. Partial cash effects have already been observed.
func (c *Controller) OnCloseSettled(ticker, date string, pnl, dayDelta float64, br *Branch, mul float64) {
	c.onCloseSettled(ticker, date, pnl, dayDelta, br, mul, nil)
}

// OnCloseOriginal retains original attribution even when today's plan is absent
// or reused the same branch ID. It never credits cash a second time.
func (c *Controller) OnCloseOriginal(ticker, date string, pnl float64, p *EntryExit, mul float64) {
	if p == nil || p.Validate() != nil || p.Ticker != ticker {
		return
	}
	c.onCloseSettled(ticker, date, pnl, 0, p.Branch(), mul, p)
}

func (c *Controller) onCloseSettled(ticker, date string, pnl, dayDelta float64, br *Branch, mul float64, original *EntryExit) {
	c.mu.Lock()
	c.dayPnL += dayDelta
	c.stats.ApprovedPL += pnl
	if mul >= 1 {
		c.stats.FullN++
		c.stats.FullPL += pnl
	} else {
		c.stats.SoftN++
		c.stats.SoftPL += pnl
	}
	if br != nil {
		br.Stats.PnL += pnl
		current := original == nil
		if original != nil {
			current = c.currentEntryExitBranchLocked(ticker, original) != nil
		}
		if owned := c.ownedBranchLocked(ticker, br.ID); current && owned != nil && owned != br {
			owned.Stats.PnL += pnl
		}
	}
	c.mu.Unlock()
	if br == nil {
		return
	}
	c.appendRegistry(regLine{Date: date, Ticker: ticker, Branch: br.ID,
		Kind: br.Kind, Dir: br.Dir, PnL: pnl})
}

// ExitCheck — правила веток выхода поверх стопа/тейка (B2): флет-выход
// («время без прогресса → выход») и всплеск объёма против позиции.
func (c *Controller) ExitCheck(br *Branch, price, avg float64, long bool, barsHeld, stepMins int, volume float64) (bool, string) {
	if br == nil || br.Kind == "none" || avg <= 0 || price <= 0 {
		return false, ""
	}
	var ret float64
	if long {
		ret = price/avg - 1
	} else {
		ret = avg/price - 1
	}
	atrFrac := br.atr / avg
	noProgress := 0.5 * br.Exit.StopATR * atrFrac // меньше половины стопа — прогресса нет
	// Флет-выход: FlatMins минут без прогресса → выход.
	if br.Exit.FlatMins > 0 && stepMins > 0 {
		need := br.Exit.FlatMins / stepMins
		if need < 1 {
			need = 1
		}
		if barsHeld >= need && ret < noProgress {
			return true, "флет-выход ветки (время без прогресса)"
		}
	}
	// Всплеск объёма против позиции: объём бара ≥ VolSpikeMult × медианы при убытке.
	if br.Exit.VolSpikeMult > 0 && br.medianVol > 0 && ret < 0 && volume >= br.Exit.VolSpikeMult*br.medianVol {
		return true, "всплеск объёма против позиции"
	}
	return false, ""
}

// Stats — снимок статистики (для отчёта A/B).
func (c *Controller) Stats() Stats {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := c.stats
	out.DayPnL = c.dayPnL
	out.Reasons = map[string]int{}
	for k, v := range c.stats.Reasons {
		out.Reasons[k] = v
	}
	out.BranchFires = map[string]int{}
	for k, v := range c.stats.BranchFires {
		out.BranchFires[k] = v
	}
	return out
}

// DebugPlans — отладка: режимы планов по дням (тикер|дата → режим).
func (c *Controller) DebugPlans() map[string]string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := map[string]string{}
	for tk, pl := range c.plans {
		out[tk+"|"+pl.Date] = pl.Mode
	}
	return out
}

// DebugNoPrev — отладка построения планов: сколько раз не нашёлся предыдущий день.
func (c *Controller) DebugNoPrev() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.noPrev
}

// Rejects — журнал отказов (для отчёта).
func (c *Controller) Rejects() []RejectEvent {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]RejectEvent, len(c.rejects))
	copy(out, c.rejects)
	return out
}

// LoadRegistry validates the persisted outcome history. History is read on
// demand by RegistryHistory and never imported into today's branch counters,
// budget or strategy admission. Loading before Feed therefore loses no history.
func (c *Controller) LoadRegistry() error {
	_, err := c.RegistryHistory()
	return err
}

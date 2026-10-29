package proactive

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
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

	priority map[string]float64
	stats    Stats
	rejects  []RejectEvent
	regPath  string
	noPrev   int // отладка: сколько раз не нашёлся предыдущий день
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
	if cfg.BranchCap <= 0 {
		cfg.BranchCap = 4
	}
	if cfg.HoldBars < 1 {
		cfg.HoldBars = 1
	}
	if cfg.RegistryPath == "" {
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
	}
}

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

// SetPriorities — приоритеты бумаг (оборот × стабильность) для суженного режима.
func (c *Controller) SetPriorities(m map[string]float64) {
	c.mu.Lock()
	c.priority = m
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
	sort.Slice(arr, func(i, j int) bool { return arr[i].v > arr[j].v })
	for i, p := range arr {
		if p.tk == ticker {
			return i
		}
	}
	return 1 << 30
}

// Feed — корзина скармливает каждый бар тикера. При смене дня план сессии
// строится из агрегатов ПРЕДЫДУЩЕГО торгового дня (aggs от корзины).
func (c *Controller) Feed(ticker, date string, t time.Time, close, volume float64, aggs map[string]DayAgg) {
	c.mu.Lock()
	rc := c.recent[ticker]
	rc = append(rc, barCtx{t: t, c: close, v: volume})
	if n := 32; len(rc) > n {
		rc = rc[len(rc)-n:]
	}
	c.recent[ticker] = rc

	if c.curDate != date {
		c.curDate = date
		c.dayTrades = 0
		c.dayPnL = 0
	}
	// План сессии строится на КАЖДЫЙ день (из агрегатов предыдущего торгового
	// дня); план старого дня не переиспользуется.
	if cur, ok := c.plans[ticker]; ok && cur.Date == date {
		c.mu.Unlock()
		return
	}
	// План дня: агрегаты предыдущего торгового дня этой бумаги.
	var prev DayAgg
	prevDate := ""
	dates := make([]string, 0, len(aggs))
	for d := range aggs {
		dates = append(dates, d)
	}
	sort.Strings(dates)
	for _, d := range dates {
		if d < date {
			prevDate, prev = d, aggs[d] // последний отсортированный < date
		}
	}
	c.mu.Unlock()
	if prevDate == "" {
		c.mu.Lock()
		c.noPrev++
		c.plans[ticker] = &PlanDay{Date: date, Ticker: ticker, Mode: "вне плана"}
		c.mu.Unlock()
		return
	}
	c.mu.Lock()
	agg := prev
	pl := BuildDay(c.cfg, ticker, date, prev, c.rankOf(ticker), c.prevDayPnL, c.dayEquity)
	if pl == nil {
		c.plans[ticker] = &PlanDay{Date: date, Ticker: ticker, Mode: "вне плана"}
		c.mu.Unlock()
		return
	}
	for _, br := range pl.Branches {
		br.atr = agg.ATR
		br.medianVol = agg.MedianVol
	}
	c.plans[ticker] = pl
	c.mu.Unlock()
}

// Filter — filter_by_plan(signal, ticker, now) из ТЗ B0/B4: разрешить или
// запретить вход, сгенерированный стратегией. Возвращает (ok, причина, ветка,
// множитель размера). aiScore — сила сигнала ИИ-модуля на баре (0 — нет
// данных), используется для вето «нейросеть против направления». Отказ —
// всегда с причиной в журнале решений.
func (c *Controller) Filter(ticker, date string, t time.Time, price float64, dir int, aiScore float64) (bool, string, *Branch, float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	pl := c.plans[ticker]
	if pl == nil || pl.Mode == "вне плана" {
		return c.reject(ticker, date, t, "бумага вне плана дня"), "бумага вне плана дня", nil, 1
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
	if c.cfg.MaxTradesPerDay > 0 && c.dayTrades >= c.cfg.MaxTradesPerDay {
		return c.reject(ticker, date, t, "лимит сделок дня"), "лимит сделок дня", nil, 1
	}
	if c.lossLimitFrac > 0 && c.dayEquity > 0 && c.dayPnL <= -c.lossLimitFrac*c.dayEquity {
		return c.reject(ticker, date, t, "бюджет дня исчерпан"), "бюджет дня исчерпан", nil, 1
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
		return true, "", pull, mul * pull.SizeMul
	}
	if brk != nil {
		c.stats.BranchFires[brk.Kind]++
		brk.Stats.Fires++
		brk.Stats.LastFire = date
		return true, "", brk, mul * brk.SizeMul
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
	c.stats.Approved++
	if br != nil {
		br.Stats.Trades++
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

// OnClose — учёт закрытия сделки (дневной P/L, статистика ветки и класса
// размера, реестр JSONL). mul — итоговый множитель размера контура на входе:
// mul ≥ 1 — полноразмерная сделка, mul < 1 — контур платил размером.
func (c *Controller) OnClose(ticker, date string, pnl float64, br *Branch, mul float64) {
	c.mu.Lock()
	c.dayPnL += pnl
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

// appendRegistry — дописать строку в персистентный реестр веток (JSONL).
// Пустой путь — изолированный режим (A/B-прогоны не пишут в production-реестр).
func (c *Controller) appendRegistry(l regLine) {
	if c.regPath == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(c.regPath), 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(c.regPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	b, _ := json.Marshal(l)
	f.Write(append(b, '\n'))
}

// LoadRegistry — восстановить статистику веток из реестра (постфактум-анализ
// и деактивация «спящих» веток при построении планов).
func (c *Controller) LoadRegistry() error {
	f, err := os.Open(c.regPath)
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	stats := map[string]*BranchStats{}
	for sc.Scan() {
		var l regLine
		if json.Unmarshal(sc.Bytes(), &l) != nil {
			continue
		}
		key := l.Ticker + "|" + l.Kind
		s := stats[key]
		if s == nil {
			s = &BranchStats{}
			stats[key] = s
		}
		s.Trades++
		s.PnL += l.PnL
		if l.Date > s.LastFire {
			s.LastFire = l.Date
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, pl := range c.plans {
		for _, br := range pl.Branches {
			if s, ok := stats[br.Ticker+"|"+br.Kind]; ok {
				br.Stats = *s
			}
		}
	}
	return nil
}

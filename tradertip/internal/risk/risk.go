// Пакет risk — блок управления рисками (самый важный). Предоставляет чистую
// логику и потокобезопасный движок состояния, чтобы робот не «разорился» даже
// при прибыльной стратегии:
//
//   - правила стоп-лосс и тейк-профит с риском гэпа на каждую сделку;
//   - лимит размера позиции (% капитала на 1 сделку + риск на сделку);
//   - дневной circuit breaker — стоп всего робота при просадке за день;
//   - запрет входа, когда рынок закрыт или на «чёрной» дате (отсечки, ЦБ).
package risk

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"time"
)

// MSK — часовой пояс торгов Московской биржи.
var MSK = time.FixedZone("MSK", 3*60*60)

// Config — настройки рискового движка.
type Config struct {
	MaxPosShare  float64  // верхний лимит суммы сделки по акции, доля общего депозита (0..1)
	PerTradeRisk float64  // риск на сделку, доля капитала (0.01 => 1% теряем при стопе)
	UseVolStop   bool     // считать стоп/тейк из волатильности (вместо фиксированных %)
	StopPct      float64  // стоп в долях цены, если UseVolStop=false (0.05 => 5%)
	TakePct      float64  // тейк в долях цены, если UseVolStop=false
	MaxDailyLoss float64  // дневная просадка, при которой робот останавливается (0..1)
	MaxDrawdown  float64  // peak-to-current equity drawdown; 0 disables, never a LIVE default
	TradeOnGap   bool     // разрешить вход, когда рынок формально закрыт (по умолч. false)
	Blackouts    []string // «чёрные» даты YYYY-MM-DD: не открывать новые позиции
	// Параметры МАРЖИНАЛЬНОЙ торговли / шортов.
	MaxShortShare float64 // верхний лимит суммы шорт-позиции на бумагу, доля депозита (0.05 = 5%)
	ShortLeverage float64 // плечо при открытии шорта: маржа = notional/leverage (1.0 = без плеча)
}

// DefaultConfig — безопасные значения по умолчанию.
func DefaultConfig() Config {
	return Config{
		MaxPosShare:   0.05, // не более 5% общего депозита в одной бумаге
		PerTradeRisk:  0.01, // рискуем 1% капитала на сделку
		UseVolStop:    true,
		StopPct:       0.05,
		TakePct:       0.15,
		MaxDailyLoss:  0.03, // просадка -3% за день => стоп всего робота
		MaxShortShare: 0.05, // не более 5% депозита в одной шорт-позиции
		ShortLeverage: 1.0,  // шорты без плеча по умолчанию
	}
}

// State — текущее состояние рискового движка (меняется со временем).
type State struct {
	DrawdownVersion int
	PeakEquity      float64
	Drawdown        float64 // nonnegative fraction from the persisted peak
	DrawdownHalted  bool    // survives rollover/recovery; never cleared by a model or new day
	DrawdownReason  string
	Day             time.Time // дата (по МСК), к которой относятся показатели дня
	DayStart        float64   // капитал на старте дня
	DayPnL          float64   // дневная просадка/прибыль, доля от DayStart
	Halted          bool      // дневной запрет входов; сохраняется до следующей сессии
	HaltReason      string
	OpenPositions   int // число открытых позиций (контроль лимита портфеля)
}

// EntryResult — результат проверки разрешённости входа.
type EntryResult struct {
	Allow  bool
	Reason string // причина отказа (пусто, если разрешено)
}

// EntryRestriction is the stable reason for the local risk decision.
type EntryRestriction string

const (
	EntryHalted       EntryRestriction = "RISK_ENTRY_HALTED"
	EntryMarketClosed EntryRestriction = "RISK_MARKET_CLOSED"
	EntryBlackout     EntryRestriction = "RISK_BLACKOUT_DATE"
)

// Engine — потокобезопасный рисковый движок с конфигом и состоянием.
type Engine struct {
	mu  sync.Mutex
	cfg Config
	st  State
}

// New создаёт рисковый движок с конфигом.
func New(cfg Config) *Engine {
	cfg.Blackouts = append([]string(nil), cfg.Blackouts...)
	return &Engine{cfg: cfg}
}

// Config возвращает копию конфига.
func (e *Engine) Config() Config {
	e.mu.Lock()
	defer e.mu.Unlock()
	cfg := e.cfg
	cfg.Blackouts = append([]string(nil), cfg.Blackouts...)
	return cfg
}

// State возвращает копию состояния.
func (e *Engine) State() State {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.st
}

// SetState восстанавливает сохранённое состояние риска. Новый день сбрасывает
// только дневной circuit breaker; общий лимит просадки остаётся заблокированным.
func (e *Engine) SetState(st State) {
	e.mu.Lock()
	defer e.mu.Unlock()
	// A wholly fresh state may acquire its first daily baseline. Recorded
	// history or restrictions without their date require review instead.
	// Ignore the representation/location of a semantically zero time here.
	history := st
	history.Day = time.Time{}
	undatedHold := st.Day.IsZero() && (st.Halted || st.DrawdownHalted || (e.cfg.MaxDailyLoss > 0 && history != (State{})))
	if st.Day.IsZero() && !st.DrawdownHalted && !undatedHold && e.cfg.MaxDrawdown <= 0 {
		return
	}
	e.st = st
	if e.cfg.MaxDrawdown > 0 && (st.DrawdownVersion != 1 || st.PeakEquity <= 0 || math.IsNaN(st.PeakEquity) || math.IsInf(st.PeakEquity, 0) || st.Drawdown < 0 || math.IsNaN(st.Drawdown) || math.IsInf(st.Drawdown, 0)) {
		e.st.PeakEquity, e.st.Drawdown = 0, 0
		e.latchDrawdownLocked("история максимума капитала недостоверна; требуется сверка")
	} else if e.cfg.MaxDrawdown > 0 && st.Drawdown >= e.cfg.MaxDrawdown {
		// A recorded crossing remains evidence even when redundant halt bits
		// are absent or inconsistent. Later equity recovery/new-day rollover
		// must not erase that permanent gate before the first fresh update.
		e.latchDrawdownLocked(fmt.Sprintf("лимит общей просадки: %.2f%% (порог %.2f%%)", st.Drawdown*100, e.cfg.MaxDrawdown*100))
	}
	if undatedHold {
		// Preserve finite evidence, but keep the restriction serializable when
		// a direct state caller supplied nonfinite values. Zero sentinels do
		// not establish a date, capital baseline or permission to trade.
		for _, value := range []*float64{&e.st.DayStart, &e.st.DayPnL, &e.st.PeakEquity, &e.st.Drawdown} {
			if math.IsNaN(*value) || math.IsInf(*value, 0) {
				*value = 0
			}
		}
		reason := "дата сохранённого состояния риска отсутствует; требуется сверка"
		if st.HaltReason != "" {
			reason += ": " + st.HaltReason
		}
		e.latchDrawdownLocked(reason)
		if e.st.DrawdownReason == "" {
			e.st.DrawdownReason = reason
		}
	}
	// A retained day is different from a fresh engine. Replacing an unknown
	// baseline with current equity would erase any losses before the restart.
	if !st.Day.IsZero() && e.cfg.MaxDailyLoss > 0 {
		if st.DayStart <= 0 || math.IsNaN(st.DayStart) || math.IsInf(st.DayStart, 0) || math.IsNaN(st.DayPnL) || math.IsInf(st.DayPnL, 0) {
			// Keep the checkpoint serializable without inventing an equity basis.
			if math.IsNaN(e.st.DayStart) || math.IsInf(e.st.DayStart, 0) {
				e.st.DayStart = 0
			}
			if math.IsNaN(e.st.DayPnL) || math.IsInf(e.st.DayPnL, 0) {
				e.st.DayPnL = 0
			}
			e.latchDrawdownLocked("сохранённая дневная база риска недостоверна; требуется сверка")
		} else if st.DayPnL <= -e.cfg.MaxDailyLoss {
			// Restore an already crossed gate even if its redundant Halted bit
			// is absent/inconsistent. Later recovery cannot clear a daily halt.
			e.st.Halted = true
			if e.st.HaltReason == "" {
				e.st.HaltReason = fmt.Sprintf("дневной лимит просадки: %.2f%% (порог -%.0f%%)",
					st.DayPnL*100, e.cfg.MaxDailyLoss*100)
			}
		}
	}
	if e.st.DrawdownHalted {
		e.st.Halted, e.st.HaltReason = true, e.st.DrawdownReason
	}
}

// Update обновляет состояние на основе текущего капитала. Следит за сменой дня,
// считает дневную просадку и включает circuit breaker при превышении MaxDailyLoss.
func (e *Engine) Update(equity float64, now time.Time) State {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.updateLocked(equity, now)
}

// Caller owns e.mu; shared by the actual update and its opt-in observation.
func (e *Engine) updateLocked(equity float64, now time.Time) State {
	day := now.In(MSK)
	dayStart := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, MSK)
	if !e.st.Day.IsZero() && dayStart.Before(e.st.Day) {
		e.latchDrawdownLocked("время оценки капитала предшествует сохранённому дню")
		return e.st
	}

	if e.st.Day.IsZero() || !e.st.Day.Equal(dayStart) {
		// Новый день: сбрасываем дневной счётчик.
		e.st.Day, e.st.DayStart, e.st.DayPnL = dayStart, equity, 0
		e.st.Halted, e.st.HaltReason = e.st.DrawdownHalted, e.st.DrawdownReason
	}
	if !validOptionalLossLimit(e.cfg.MaxDailyLoss) || !validOptionalLossLimit(e.cfg.MaxDrawdown) {
		e.latchDrawdownLocked("некорректный лимит риска")
		return e.st
	}
	if math.IsNaN(equity) || math.IsInf(equity, 0) {
		e.st.Halted = true
		e.st.HaltReason = "неопределённая оценка капитала"
		if math.IsNaN(e.st.DayStart) || math.IsInf(e.st.DayStart, 0) {
			e.st.DayStart = 0
		}
		return e.st
	}
	// Нулевой или отрицательный капитал — запретительный стоп. Не считаем
	// процентную просадку от отрицательной базы и не даем открыть новые сделки.
	if equity <= 0 {
		e.st.Day = dayStart
		if e.st.DayStart > 0 {
			e.st.DayPnL = -1
		} else {
			e.st.DayStart = equity
			e.st.DayPnL = 0
		}
		e.st.Halted = true
		e.st.HaltReason = "капитал <= 0"
		if e.cfg.MaxDrawdown > 0 {
			e.latchDrawdownLocked("капитал <= 0")
		}
		return e.st
	}
	if e.st.DrawdownVersion == 0 {
		e.st.DrawdownVersion = 1
	}
	if equity > e.st.PeakEquity {
		e.st.PeakEquity = equity
	}
	e.st.Drawdown = math.Max(0, (e.st.PeakEquity-equity)/e.st.PeakEquity)
	if e.cfg.MaxDrawdown > 0 && e.st.Drawdown >= e.cfg.MaxDrawdown {
		e.latchDrawdownLocked(fmt.Sprintf("лимит общей просадки: %.2f%% (порог %.2f%%)", e.st.Drawdown*100, e.cfg.MaxDrawdown*100))
	}
	if e.st.DayStart <= 0 {
		// Recover the valuation basis; the daily entry halt stays latched.
		e.st.DayStart = equity
		e.st.DayPnL = 0
	}
	e.st.Day = dayStart
	e.st.DayPnL = (equity - e.st.DayStart) / e.st.DayStart
	if e.cfg.MaxDailyLoss > 0 && e.st.DayPnL <= -e.cfg.MaxDailyLoss {
		e.st.Halted = true
		e.st.HaltReason = fmt.Sprintf("дневной лимит просадки: %.2f%% (порог -%.0f%%)",
			e.st.DayPnL*100, e.cfg.MaxDailyLoss*100)
	}
	if e.st.DrawdownHalted {
		e.st.Halted, e.st.HaltReason = true, e.st.DrawdownReason
	}

	return e.st
}

func validOptionalLossLimit(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 && v <= 1
}

// Caller holds e.mu. No automatic reset or configuration mutation is provided.
func (e *Engine) latchDrawdownLocked(reason string) {
	if !e.st.DrawdownHalted {
		e.st.DrawdownReason = reason
	}
	e.st.DrawdownHalted = true
	e.st.Halted, e.st.HaltReason = true, e.st.DrawdownReason
}

// CanEnter проверяет, разрешён ли вход в новый рынок сейчас.
func (e *Engine) CanEnter(now time.Time) EntryResult {
	return e.CanEnterWithSession(now, false)
}

// CanEnterWithSession accepts an additional opening confirmed by the caller's
// exchange calendar. Stop and blackout checks still apply to that session.
func (e *Engine) CanEnterWithSession(now time.Time, reviewedOpen bool) EntryResult {
	result, _, _ := e.CheckEntry(now, reviewedOpen)
	return result
}

// CheckEntry observes the same local decision as CanEnterWithSession without
// changing the risk state or refreshing the daily equity baseline.
func (e *Engine) CheckEntry(now time.Time, reviewedOpen bool) (EntryResult, EntryRestriction, State) {
	e.mu.Lock()
	cfg, state := e.cfg, e.st
	e.mu.Unlock()
	result, restriction := canEnterInSession(cfg, state, now, reviewedOpen)
	return result, restriction, state
}

func canEnterInSession(cfg Config, state State, now time.Time, reviewedOpen bool) (EntryResult, EntryRestriction) {
	if state.Halted {
		return EntryResult{false, "робот остановлен: " + state.HaltReason}, EntryHalted
	}
	if !cfg.TradeOnGap && !reviewedOpen && !MarketOpen(now) {
		return EntryResult{false, "рынок закрыт (вход только в торговые часы МСК 10:00–22:45)"}, EntryMarketClosed
	}
	if b := blackoutOn(cfg.Blackouts, now); b != "" {
		return EntryResult{false, "чёрная дата: " + b}, EntryBlackout
	}
	return EntryResult{true, ""}, ""
}

// PositionSize считает размер позиции: риск-ориентированный (теряем PerTradeRisk
// капитала при срабатывании стопа на stopDist) и ограниченный сверху MaxPosShare
// общего депозита (free+holdings) на одну бумагу. Возвращает число акций и
// человекочитаемое обоснование.
func (e *Engine) PositionSize(price, stopDist, free, deposit float64) (int, string) {
	e.mu.Lock()
	cfg := e.cfg
	e.mu.Unlock()
	return positionSize(cfg, price, stopDist, free, deposit)
}

// positionSize — чистая версия расчёта размера позиции.
func positionSize(cfg Config, price, stopDist, free, deposit float64) (int, string) {
	if math.IsNaN(price+free+deposit+stopDist) || math.IsInf(price+free+deposit+stopDist, 0) || price <= 0 || free <= 0 || deposit <= 0 || stopDist <= 0 {
		return 0, "недостаточно данных для расчёта размера"
	}
	// Риск-ориентированный размер считаем от общего капитала (deposit), а не от
	// свободного остатка: иначе при заполненном портфеле риск на сделку незаметно
	// падает и механика перестает соответствовать заданному % риска.
	riskAmount := deposit * cfg.PerTradeRisk
	shares := int(riskAmount / (price * stopDist))
	// Ограничение сверху: сумма сделки по акции — не более MaxPosShare от общего депозита.
	// Нулевое значение означает отключение лимита, а не запрет всех сделок.
	if cfg.MaxPosShare > 0 {
		maxShares := int(deposit * cfg.MaxPosShare / price)
		if shares > maxShares {
			shares = maxShares
		}
	}
	if shares <= 0 {
		return 0, "размер позиции меньше одной акции"
	}
	reason := fmt.Sprintf("риск %.0f%% кап. на сделку, стоп %.1f%% → %d шт (лимит %.0f%%/депозит)",
		cfg.PerTradeRisk*100, stopDist*100, shares, cfg.MaxPosShare*100)
	return shares, reason
}

// ShortSize считает размер ШОРТ-позиции (зеркало PositionSize для маржинальной
// продажи): риск-ориентированный размер по риску на сделку, ограниченный сверху и
// маржинальным плечом (маржа = notional/ShortLeverage ≤ free), и долей депозита на
// бумагу MaxShortShare. Возвращает число акций для продажи без позиции.
func (e *Engine) ShortSize(price, stopDist, free, deposit float64) (int, string) {
	e.mu.Lock()
	cfg := e.cfg
	e.mu.Unlock()
	return shortSize(cfg, price, stopDist, free, deposit)
}

// shortSize — чистая версия расчёта размера шорта.
func shortSize(cfg Config, price, stopDist, free, deposit float64) (int, string) {
	if price <= 0 || free <= 0 || deposit <= 0 || stopDist <= 0 {
		return 0, "недостаточно данных для расчёта размера шорта"
	}
	// Плечо меньше единицы сделало бы маржу больше номинала; считаем это без плеча.
	lev := cfg.ShortLeverage
	if lev < 1 {
		lev = 1
	}
	// Риск шорта тоже считаем от общего капитала; доступность ограничивается
	// отдельным маржевым лимитом ниже.
	riskAmount := deposit * cfg.PerTradeRisk
	shares := int(riskAmount / (price * stopDist))
	// Плечо: маржа (замороженные средства) = notional/lev, не больше свободных денег.
	if levShares := int(free * lev / price); shares > levShares {
		shares = levShares
	}
	// Диверсификация: сумма шорт-позиции не более MaxShortShare от депозита.
	// Нулевое значение означает отключение лимита концентрации; маржевой предел
	// продолжает работать.
	if cfg.MaxShortShare > 0 {
		maxShares := int(deposit * cfg.MaxShortShare / price)
		if shares > maxShares {
			shares = maxShares
		}
	}
	if shares <= 0 {
		return 0, "размер шорта меньше одной акции"
	}
	reason := fmt.Sprintf("шорт: риск %.0f%% кап., плечо %.1f×, стоп %.1f%% → %d шт (лимит %.0f%%/депозит)",
		cfg.PerTradeRisk*100, lev, stopDist*100, shares, cfg.MaxShortShare*100)
	return shares, reason
}

// Stops возвращает правила стоп-лосс и тейк-профит с риском гэпа для сделки по цене
// price. Если UseVolStop и задана волатильность v>0 — из неё (2×/3×), иначе из
// фиксированных процентов.
func (e *Engine) Stops(price, vol float64) (stop, take float64) {
	e.mu.Lock()
	cfg := e.cfg
	e.mu.Unlock()
	return stops(cfg, price, vol)
}

func stops(cfg Config, price, vol float64) (stop, take float64) {
	var stopPct, takePct float64
	if cfg.UseVolStop && vol > 0 {
		stopPct, takePct = 2*vol, 3*vol
	} else {
		stopPct, takePct = cfg.StopPct, cfg.TakePct
	}
	if stopPct <= 0 {
		stopPct = 0.05
	}
	if takePct <= 0 {
		takePct = 0.15
	}
	return price * (1 - stopPct), price * (1 + takePct)
}

// MarketOpen возвращает true, если биржа MOEX сейчас в торговые часы:
// пн–пт, 10:00–22:45 по МСК (включает вечернюю сессию MOEX, продлено с 18:50).
func MarketOpen(t time.Time) bool {
	msk := t.In(MSK)
	wd := msk.Weekday()
	if wd == time.Saturday || wd == time.Sunday {
		return false
	}
	minutes := msk.Hour()*60 + msk.Minute()
	const openMin, closeMin = 10 * 60, 22*60 + 45
	return minutes >= openMin && minutes <= closeMin
}

// blackoutOn возвращает «чёрную» дату из списка, совпадающую с t (пусто — нет).
func blackoutOn(dates []string, t time.Time) string {
	key := t.In(MSK).Format("2006-01-02")
	for _, d := range dates {
		if strings.TrimSpace(d) == key {
			return key
		}
	}
	return ""
}

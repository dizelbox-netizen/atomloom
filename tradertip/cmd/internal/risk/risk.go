// Пакет risk — блок управления рисками (самый важный). Предоставляет чистую
// логику и потокобезопасный движок состояния, чтобы робот не «разорился» даже
// при прибыльной стратегии:
//
//   - гарантированные стоп-лосс и тейк-профит на каждую сделку;
//   - лимит размера позиции (% капитала на 1 сделку + риск на сделку);
//   - дневной circuit breaker — стоп всего робота при просадке за день;
//   - запрет входа, когда рынок закрыт или на «чёрной» дате (отсечки, ЦБ).
package risk

import (
	"fmt"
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
	Day           time.Time // дата (по МСК), к которой относятся показатели дня
	DayStart      float64   // капитал на старте дня
	DayPnL        float64   // дневная просадка/прибыль, доля от DayStart
	Halted        bool      // робот остановлен; снимается, когда капитал снова выше порога
	HaltReason    string
	OpenPositions int // число открытых позиций (контроль лимита портфеля)
}

// EntryResult — результат проверки разрешённости входа.
type EntryResult struct {
	Allow  bool
	Reason string // причина отказа (пусто, если разрешено)
}

// Engine — потокобезопасный рисковый движок с конфигом и состоянием.
type Engine struct {
	mu  sync.Mutex
	cfg Config
	st  State
}

// New создаёт рисковый движок с конфигом.
func New(cfg Config) *Engine { return &Engine{cfg: cfg} }

// Config возвращает копию конфига.
func (e *Engine) Config() Config {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cfg
}

// State возвращает копию состояния.
func (e *Engine) State() State {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.st
}

// SetState восстанавливает сохраненное дневное состояние (например после рестарта).
// Update() дальше сам решает: если наступил новый день, состояние сбросится; если
// капитал вернулся выше порога, circuit breaker разблокируется.
func (e *Engine) SetState(st State) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if st.Day.IsZero() {
		return
	}
	e.st = st
}

// Update обновляет состояние на основе текущего капитала. Следит за сменой дня,
// считает дневную просадку и включает circuit breaker при превышении MaxDailyLoss.
func (e *Engine) Update(equity float64, now time.Time) State {
	e.mu.Lock()
	defer e.mu.Unlock()
	day := now.In(MSK)
	dayStart := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, MSK)

	if e.st.Day.IsZero() || !e.st.Day.Equal(dayStart) {
		// Новый день: сбрасываем дневной счётчик.
		e.st = State{Day: dayStart, DayStart: equity, OpenPositions: e.st.OpenPositions}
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
		return e.st
	}
	if e.st.DayStart <= 0 {
		// Восстановление после нулевого/отрицательного капитала: начинаем день
		// с фактического положительного капитала и снимаем запретительный стоп.
		e.st.DayStart = equity
		e.st.DayPnL = 0
		e.st.Halted = false
		e.st.HaltReason = ""
	}
	e.st.Day = dayStart
	e.st.DayPnL = (equity - e.st.DayStart) / e.st.DayStart
	if e.cfg.MaxDailyLoss > 0 && e.st.DayPnL <= -e.cfg.MaxDailyLoss {
		e.st.Halted = true
		e.st.HaltReason = fmt.Sprintf("дневной лимит просадки: %.2f%% (порог -%.0f%%)",
			e.st.DayPnL*100, e.cfg.MaxDailyLoss*100)
	} else if e.st.Halted {
		// Капитал вернулся выше порога — размораживаем робота. Circuit breaker
		// самовосстанавливается по ходу дня, а не лачится до конца дня из-за одного
		// провала (например, транзиентного искажения оценки капитала).
		e.st.Halted = false
		e.st.HaltReason = ""
	}
	return e.st
}

// CanEnter проверяет, разрешён ли вход в новый рынок сейчас.
func (e *Engine) CanEnter(now time.Time) EntryResult {
	e.mu.Lock()
	halted, reason := e.st.Halted, e.st.HaltReason
	tradeOnGap := e.cfg.TradeOnGap
	blackouts := e.cfg.Blackouts
	e.mu.Unlock()

	if halted {
		return EntryResult{false, "робот остановлен: " + reason}
	}
	if !tradeOnGap && !MarketOpen(now) {
		return EntryResult{false, "рынок закрыт (вход только в торговые часы МСК 10:00–22:45)"}
	}
	if b := blackoutOn(blackouts, now); b != "" {
		return EntryResult{false, "чёрная дата: " + b}
	}
	return EntryResult{true, ""}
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
	if price <= 0 || free <= 0 || deposit <= 0 || stopDist <= 0 {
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

// Stops возвращает гарантированные стоп-лосс и тейк-профит для сделки по цене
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

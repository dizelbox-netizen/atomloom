// Пакет intraday — блок внутридневной торговли: работает оптимально в рамках
// дня и максимально выводит средства из сделок до закрытия торгового дня,
// чтобы не тащить большинство позиций через ночь.
//
//   - новые входы прекращаются за EntryCutoff до закрытия MOEX (по умолч. 30 мин);
//   - за ProfitExitBefore до закрытия начинаем «сметать» ПРИБЫЛЬНЫЕ внутридневные
//     позиции (по умолч. 20 мин) — фиксируем прибыль, убыточным пока даём шанс;
//   - жёсткий принудительный выход ВСЕХ «внутридневных» позиций — в последние
//     ExitBefore минут (по умолч. 5 мин), чтобы гарантированно выйти к рубежу
//     закрытия (22:45 МСК) и не тащить убыток через ночь;
//   - отдельные тикеры (HoldOvernight) можно держать через ночь.
package intraday

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"tradertip/internal/risk"
)

// DefaultCloseMinutes — время окончания торгового цикла программы (22:45 МСК):
// включает вечернюю сессию MOEX (осн. сессия до 18:50, вечерняя 19:00–23:50), которую
// программа ведёт до нашего рабочего рубежа 22:45. Используется как точка отсчёта
// всех внутридневных сдвигов (запрет входов, фикс прибыли, жёсткий выход всех).
//
// Продлено по запросу с базовой сессии (закрытие 18:50) до вечера (22:45).
const DefaultCloseMinutes = 22*60 + 45

// DefaultEntryCutoff — запрет новых входов за 30 минут до закрытия.
const DefaultEntryCutoff = 30 * time.Minute

// DefaultProfitExitBefore — за 20 минут до закрытия начинаем фиксировать прибыль
// (сметаем прибыльные позиции, убыточным даём время до жёсткого реза).
const DefaultProfitExitBefore = 20 * time.Minute

// DefaultExitBefore — жёсткий принудительный выход ВСЕХ позиций за 5 минут до закрытия.
const DefaultExitBefore = 5 * time.Minute

// Config — настройки внутридневного режима.
type Config struct {
	Enabled          bool          // включает ли внутридневной режим
	EntryCutoff      time.Duration // запрет новых входов за N до закрытия
	ProfitExitBefore time.Duration // за N до закрытия фиксируем прибыльные позиции
	ExitBefore       time.Duration // жёсткий выход всех позиций за N до закрытия
	HoldOvernight    []string      // тикеры, разрешённые держать через ночь
}

// DefaultConfig — разумные умолчания.
func DefaultConfig() Config {
	return Config{Enabled: true, EntryCutoff: DefaultEntryCutoff,
		ProfitExitBefore: DefaultProfitExitBefore, ExitBefore: DefaultExitBefore}
}

// Session — внутридневная логика (без состояния, конфиг неизменяем).
type Session struct {
	cfg   Config
	holds map[string]bool
}

// New создаёт сессию внутридневного режима по конфигу.
func New(cfg Config) *Session {
	cfg.HoldOvernight = slices.Clone(cfg.HoldOvernight)
	s := &Session{cfg: cfg, holds: map[string]bool{}}
	for _, h := range cfg.HoldOvernight {
		s.holds[strings.ToUpper(strings.TrimSpace(h))] = true
	}
	return s
}

// Config возвращает копию конфига.
func (s *Session) Config() Config {
	cfg := s.cfg
	cfg.HoldOvernight = slices.Clone(cfg.HoldOvernight)
	return cfg
}

// HoldOvernight — держать ли тикер через ночь (исключён из принудительного выхода).
func (s *Session) HoldOvernight(ticker string) bool { return s.holds[strings.ToUpper(ticker)] }

// ReviewedOpening supplies the start of a confirmed phase for extended hours.
// The weekday main phase can begin before 10:00 and continue past that time.
func ReviewedOpening(phaseFrom, at time.Time) time.Time {
	if phaseFrom.IsZero() {
		return time.Time{}
	}
	local := at.In(risk.MSK)
	weekday := local.Weekday() != time.Saturday && local.Weekday() != time.Sunday
	if weekday && (phaseFrom.In(risk.MSK).Hour() >= 10 || local.Hour() >= 10 && !risk.MarketOpen(at)) {
		return time.Time{}
	}
	return phaseFrom
}

// MissedExit detects a position that survived its Moscow trading date while
// the process was down, even when the current session permits entries again.
func (s *Session) MissedExit(ticker string, openedAt, now time.Time) bool {
	if s == nil || !s.cfg.Enabled || openedAt.IsZero() || s.HoldOvernight(ticker) {
		return false
	}
	year, month, day := now.In(risk.MSK).Date()
	return openedAt.Before(time.Date(year, month, day, 0, 0, 0, 0, risk.MSK))
}

// EntryAllowed проверяет, можно ли открывать новую позицию сейчас. Внутридневной
// режим не даёт входить и когда рынок закрыт, и в зоне перед закрытием (EntryCutoff).
func (s *Session) EntryAllowed(now time.Time) (bool, string) {
	if s == nil || !s.cfg.Enabled {
		return true, ""
	}
	if !risk.MarketOpen(now) {
		return false, "рынок закрыт (вход только в торговые часы МСК 10:00–22:45)"
	}
	msk := now.In(risk.MSK)
	mins := msk.Hour()*60 + msk.Minute()
	if cutoff := DefaultCloseMinutes - int(s.cfg.EntryCutoff.Minutes()); mins >= cutoff {
		return false, fmt.Sprintf("внутридневной режим: новые входы до %02d:%02d",
			cutoff/60, cutoff%60)
	}
	return true, ""
}

// ProfitExitZone — пора ли «сметать» прибыльные внутридневные позиции (за
// ProfitExitBefore до закрытия, в торговый день): фиксируем прибыль, пока не
// наступил жёсткий рез. Убыточные в этой зоне не трогаем.
func (s *Session) ProfitExitZone(now time.Time) bool {
	if s == nil || !s.cfg.Enabled {
		return false
	}
	if !risk.MarketOpen(now) {
		return false
	}
	msk := now.In(risk.MSK)
	mins := msk.Hour()*60 + msk.Minute()
	return mins >= DefaultCloseMinutes-int(s.cfg.ProfitExitBefore.Minutes())
}

// HardExitAt is the configured Moscow cutoff before exchange phase adjustments.
func (s *Session) HardExitAt(now time.Time) time.Time {
	if s == nil || !s.cfg.Enabled {
		return time.Time{}
	}
	year, month, day := now.In(risk.MSK).Date()
	minute := DefaultCloseMinutes - int(s.cfg.ExitBefore/time.Minute)
	return time.Date(year, month, day, 0, minute, 0, 0, risk.MSK)
}

// ExitZone — пора ли принудительно закрывать ВСЕ внутридневные позиции (жёсткий
// рез за ExitBefore до закрытия, в торговый день), чтобы не тащить через ночь.
func (s *Session) ExitZone(now time.Time) bool {
	cutoff := s.HardExitAt(now)
	return !cutoff.IsZero() && risk.MarketOpen(now) && !now.Before(cutoff)
}

// ExitOverdue — пора ли принудительно закрыть все внутридневные позиции, и уже
// НЕЗАВИСИМО от того, открыт ли сейчас рынок. Возвращает true после старта жёсткого
// реза (ExitBefore до закрытия) и в любой момент вне торговой сессии (после закрытия
// или при ночном рестарте) — чтобы невыкупленные вовремя позиции были гарантированно
// проданы, а не ушли через ночь. В отличие от ExitZone, не требует MarketOpen.
func (s *Session) ExitOverdue(now time.Time) bool {
	cutoff := s.HardExitAt(now)
	return !cutoff.IsZero() && (!now.Before(cutoff) || !risk.MarketOpen(now))
}

// Summary — человекочитаемая строка режима для карточки «Риски».
func (s *Session) Summary() string {
	if s == nil || !s.cfg.Enabled {
		return "внутридневной режим выключен"
	}
	cut := DefaultCloseMinutes - int(s.cfg.EntryCutoff.Minutes())
	px := DefaultCloseMinutes - int(s.cfg.ProfitExitBefore.Minutes())
	ex := DefaultCloseMinutes - int(s.cfg.ExitBefore.Minutes())
	holds := ""
	if len(s.cfg.HoldOvernight) > 0 {
		h := make([]string, 0, len(s.cfg.HoldOvernight))
		for _, t := range s.cfg.HoldOvernight {
			h = append(h, strings.ToUpper(t))
		}
		sort.Strings(h)
		holds = " · ночь держим: " + strings.Join(h, ", ")
	}
	return fmt.Sprintf("внутридневной режим: входы до %02d:%02d, фикс прибыли с %02d:%02d, выход всех (кроме удержания) с %02d:%02d%s",
		cut/60, cut%60, px/60, px%60, ex/60, ex%60, holds)
}

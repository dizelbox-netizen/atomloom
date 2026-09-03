// Пакет intraday — блок внутридневной торговли: работает оптимально в рамках
// дня и максимально выводит средства из сделок до закрытия торгового дня,
// чтобы не тащить большинство позиций через ночь.
//
//   - новые входы прекращаются за EntryCutoff до закрытия MOEX (по умолч. 30 мин);
//   - принудительный выход всех «внутридневных» позиций — за ExitBefore до закрытия
//     (по умолч. 10 мин); торги MOEX закрываются в 18:50 МСК;
//   - отдельные тикеры (HoldOvernight) можно держать через ночь.
package intraday

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"tradertip/internal/risk"
)

// DefaultCloseMinutes — время закрытия торгов MOEX (18:50 МСК).
const DefaultCloseMinutes = 18*60 + 50

// DefaultEntryCutoff — запрет новых входов за 30 минут до закрытия.
const DefaultEntryCutoff = 30 * time.Minute

// DefaultExitBefore — принудительный выход за 10 минут до закрытия.
const DefaultExitBefore = 10 * time.Minute

// Config — настройки внутридневного режима.
type Config struct {
	Enabled       bool          // включает ли внутридневной режим
	EntryCutoff   time.Duration // запрет новых входов за N до закрытия
	ExitBefore    time.Duration // принудительный выход за N до закрытия
	HoldOvernight []string      // тикеры, разрешённые держать через ночь
}

// DefaultConfig — разумные умолчания.
func DefaultConfig() Config {
	return Config{Enabled: true, EntryCutoff: DefaultEntryCutoff, ExitBefore: DefaultExitBefore}
}

// Session — внутридневная логика (без состояния, конфиг неизменяем).
type Session struct {
	cfg   Config
	holds map[string]bool
}

// New создаёт сессию внутридневного режима по конфигу.
func New(cfg Config) *Session {
	s := &Session{cfg: cfg, holds: map[string]bool{}}
	for _, h := range cfg.HoldOvernight {
		s.holds[strings.ToUpper(strings.TrimSpace(h))] = true
	}
	return s
}

// Config возвращает копию конфига.
func (s *Session) Config() Config { return s.cfg }

// HoldOvernight — держать ли тикер через ночь (исключён из принудительного выхода).
func (s *Session) HoldOvernight(ticker string) bool { return s.holds[strings.ToUpper(ticker)] }

// EntryAllowed проверяет, можно ли открывать новую позицию сейчас. Внутридневной
// режим не даёт входить и когда рынок закрыт, и в зоне перед закрытием (EntryCutoff).
func (s *Session) EntryAllowed(now time.Time) (bool, string) {
	if s == nil || !s.cfg.Enabled {
		return true, ""
	}
	if !risk.MarketOpen(now) {
		return false, "рынок закрыт (вход только в торговые часы МСК 10:00–18:50)"
	}
	msk := now.In(risk.MSK)
	mins := msk.Hour()*60 + msk.Minute()
	if cutoff := DefaultCloseMinutes - int(s.cfg.EntryCutoff.Minutes()); mins >= cutoff {
		return false, fmt.Sprintf("внутридневной режим: новые входы до %02d:%02d",
			cutoff/60, cutoff%60)
	}
	return true, ""
}

// ExitZone — пора ли принудительно закрывать внутридневные позиции (за ExitBefore
// до закрытия, в торговый день).
func (s *Session) ExitZone(now time.Time) bool {
	if s == nil || !s.cfg.Enabled {
		return false
	}
	if !risk.MarketOpen(now) {
		return false
	}
	msk := now.In(risk.MSK)
	mins := msk.Hour()*60 + msk.Minute()
	return mins >= DefaultCloseMinutes-int(s.cfg.ExitBefore.Minutes())
}

// Summary — человекочитаемая строка режима для карточки «Риски».
func (s *Session) Summary() string {
	if s == nil || !s.cfg.Enabled {
		return "внутридневной режим выключен"
	}
	cut := DefaultCloseMinutes - int(s.cfg.EntryCutoff.Minutes())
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
	return fmt.Sprintf("внутридневной режим: входы до %02d:%02d, выход всех (кроме удержания) с %02d:%02d%s",
		cut/60, cut%60, ex/60, ex%60, holds)
}

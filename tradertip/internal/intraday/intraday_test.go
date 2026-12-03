package intraday

import (
	"testing"
	"time"

	"tradertip/internal/risk"
)

// thu — четверг 2026-09-03 в МСК (торговый день).
func thu(h, m int) time.Time { return time.Date(2026, 9, 3, h, m, 0, 0, risk.MSK) }

func defaultSess(hold ...string) *Session {
	cfg := DefaultConfig()
	cfg.HoldOvernight = hold
	return New(cfg)
}

func TestEntryAllowed(t *testing.T) {
	s := defaultSess()
	if ok, _ := s.EntryAllowed(thu(12, 0)); !ok {
		t.Fatal("в середине дня вход разрешён")
	}
	// 22:10 ещё до cutoff 22:15 → разрешено (вечерняя сессия).
	if ok, _ := s.EntryAllowed(thu(22, 10)); !ok {
		t.Fatal("до cutoff вход разрешён")
	}
	// 22:20 уже в зоне запрета входа.
	if ok, r := s.EntryAllowed(thu(22, 20)); ok {
		t.Fatalf("в зоне cutoff вход запрещён, got allow; reason=%q", r)
	}
	// Рынок закрыт в 23:00 → вход запрещён (после рубежа 22:45).
	if ok, _ := s.EntryAllowed(thu(23, 0)); ok {
		t.Fatal("вход при закрытом рынке запрещён")
	}
	// При выключенном режиме — всегда разрешено.
	off := New(Config{Enabled: false})
	if ok, _ := off.EntryAllowed(thu(22, 45)); !ok {
		t.Fatal("выключенный внутридневной режим не ограничивает вход")
	}
}

func TestExitZone(t *testing.T) {
	s := defaultSess()
	if s.ExitZone(thu(22, 20)) {
		t.Fatal("за 25 мин до закрытия жёсткий рез ещё не запускается")
	}
	if s.ExitZone(thu(22, 38)) {
		t.Fatal("за 7 мин до закрытия жёсткий рез ещё не запускается (дефолт — 5 мин)")
	}
	if !s.ExitZone(thu(22, 42)) {
		t.Fatal("за 3 мин до закрытия должен запускаться жёсткий рез всех позиций")
	}
	sun := time.Date(2026, 9, 6, 22, 42, 0, 0, risk.MSK) // воскресенье
	if s.ExitZone(sun) {
		t.Fatal("в выходной выход не запускается")
	}
	if New(Config{Enabled: false}).ExitZone(thu(22, 42)) {
		t.Fatal("выключенный режим не запускает выход")
	}
}

func TestExitOverdue(t *testing.T) {
	s := defaultSess()
	// Днём (рынок открыт, не рез) — ещё рано.
	if s.ExitOverdue(thu(14, 0)) {
		t.Fatal("в середине дня выход не «просрочен»")
	}
	// В окне жёсткого реза (22:40+, рынок открыт) — уже пора.
	if !s.ExitOverdue(thu(22, 42)) {
		t.Fatal("в зоне жёсткого реза выход должен быть «просрочен»")
	}
	// После закрытия сессии (23:00, рынок закрыт) — тоже пора: ключевое для
	// невыкупленных позиций и рестарта.
	if !s.ExitOverdue(thu(23, 0)) {
		t.Fatal("после закрытия выход должен быть «просрочен» независимо от MarketOpen")
	}
	if !s.ExitOverdue(thu(23, 45)) {
		t.Fatal("поздним вечером выход должен быть «просрочен»")
	}
	// Утром до открытия с невыкупленной позицией — тоже пора (позиция-остаток).
	if !s.ExitOverdue(thu(9, 0)) {
		t.Fatal("до открытия невыкупленные позиции должны считаться «просроченными»")
	}
	if New(Config{Enabled: false}).ExitOverdue(thu(23, 0)) {
		t.Fatal("выключенный режим не форсирует выход")
	}
}

func TestMissedExitUsesMoscowDateAndOvernightPolicy(t *testing.T) {
	now := thu(1, 0).UTC()
	yesterday := thu(23, 30).AddDate(0, 0, -1).UTC()
	today := thu(0, 30).UTC()
	s := defaultSess("SBER")
	if !s.MissedExit("GAZP", yesterday, now) {
		t.Fatal("an intraday position crossed midnight in Moscow")
	}
	if s.MissedExit("GAZP", today, now) || s.MissedExit("GAZP", time.Time{}, now) ||
		s.MissedExit("sber", yesterday, now) || New(Config{}).MissedExit("GAZP", yesterday, now) {
		t.Fatal("a same-day, undated or permitted overnight position was marked overdue")
	}
}

func TestProfitExitZone(t *testing.T) {
	s := defaultSess()
	// До зоны прибыли (22:25) — не сметаем (вечерняя сессия).
	for _, tt := range []struct {
		h, m int
		want bool
	}{
		{22, 20, false}, // до 22:25 — ещё рано
		{22, 28, true},  // 22:25–22:40 — зона фиксации прибыли
		{22, 40, true},  // граница с жёстким резом — тоже «сметаем»
		{12, 0, false},  // середина дня — нет
	} {
		if got := s.ProfitExitZone(thu(tt.h, tt.m)); got != tt.want {
			t.Errorf("ProfitExitZone(%02d:%02d)=%v, want %v", tt.h, tt.m, got, tt.want)
		}
	}
	if New(Config{Enabled: false}).ProfitExitZone(thu(22, 28)) {
		t.Fatal("выключенный режим не сметает прибыль")
	}
}

func TestHoldOvernight(t *testing.T) {
	s := defaultSess("sber", "GAZP")
	if !s.HoldOvernight("SBER") || !s.HoldOvernight("sber") {
		t.Fatal("hold-тикер распознаётся без учёта регистра")
	}
	if !s.HoldOvernight("gazp") {
		t.Fatal("GAZP должен держаться через ночь")
	}
	if s.HoldOvernight("LKOH") {
		t.Fatal("не указанный тикер не держится через ночь")
	}
}

func TestSummary(t *testing.T) {
	s := defaultSess("SBER")
	sum := s.Summary()
	if sum == "" || !contains(sum, "внутридневной") || !contains(sum, "SBER") {
		t.Fatalf("странная строка режима: %q", sum)
	}
	if New(Config{Enabled: false}).Summary() == "" {
		t.Fatal("строка выключенного режима не пустая")
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (func() bool {
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
		return false
	})()
}

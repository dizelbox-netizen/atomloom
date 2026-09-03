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
	// 18:17 ещё до cutoff 18:20 → разрешено.
	if ok, _ := s.EntryAllowed(thu(18, 17)); !ok {
		t.Fatal("до cutoff вход разрешён")
	}
	// 18:25 уже в зоне запрета входа.
	if ok, r := s.EntryAllowed(thu(18, 25)); ok {
		t.Fatalf("в зоне cutoff вход запрещён, got allow; reason=%q", r)
	}
	// Рынок закрыт в 21:00 → вход запрещён.
	if ok, _ := s.EntryAllowed(thu(21, 0)); ok {
		t.Fatal("вход при закрытом рынке запрещён")
	}
	// При выключенном режиме — всегда разрешено.
	off := New(Config{Enabled: false})
	if ok, _ := off.EntryAllowed(thu(18, 45)); !ok {
		t.Fatal("выключенный внутридневной режим не ограничивает вход")
	}
}

func TestExitZone(t *testing.T) {
	s := defaultSess()
	if s.ExitZone(thu(18, 20)) {
		t.Fatal("за 30 мин до закрытия выход ещё не запускается")
	}
	if !s.ExitZone(thu(18, 42)) {
		t.Fatal("за 8 мин до закрытия должен запускаться принудительный выход")
	}
	sun := time.Date(2026, 9, 6, 18, 45, 0, 0, risk.MSK) // воскресенье
	if s.ExitZone(sun) {
		t.Fatal("в выходной выход не запускается")
	}
	if New(Config{Enabled: false}).ExitZone(thu(18, 45)) {
		t.Fatal("выключенный режим не запускает выход")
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

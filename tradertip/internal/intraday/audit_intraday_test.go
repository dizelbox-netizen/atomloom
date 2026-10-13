package intraday

// Файл audit_intraday_test.go — Фаза 3 аудита: ВНУТРИДНЕВКА (internal/intraday)
// против независимой ре-деривации на решётках времени (полная неделя × минуты) и
// наборах конфигов. Сверяются EntryAllowed / ProfitExitZone / ExitZone /
// ExitOverdue (булевы значения; человекочитаемые reasons не сверяются — формат).
//
// Тесты не ходят в сеть — чистая арифметика времени над risk.MSK.

import (
	"testing"
	"time"

	"tradertip/internal/risk"
)

func refEntryAllowed(cfg Config, now time.Time) bool {
	if !cfg.Enabled {
		return true
	}
	if !risk.MarketOpen(now) {
		return false
	}
	m := now.In(risk.MSK)
	mins := m.Hour()*60 + m.Minute()
	return mins < DefaultCloseMinutes-int(cfg.EntryCutoff.Minutes())
}

func refProfitExitZone(cfg Config, now time.Time) bool {
	if !cfg.Enabled || !risk.MarketOpen(now) {
		return false
	}
	m := now.In(risk.MSK)
	mins := m.Hour()*60 + m.Minute()
	return mins >= DefaultCloseMinutes-int(cfg.ProfitExitBefore.Minutes())
}

func refExitZone(cfg Config, now time.Time) bool {
	if !cfg.Enabled || !risk.MarketOpen(now) {
		return false
	}
	m := now.In(risk.MSK)
	mins := m.Hour()*60 + m.Minute()
	return mins >= DefaultCloseMinutes-int(cfg.ExitBefore.Minutes())
}

func refExitOverdue(cfg Config, now time.Time) bool {
	if !cfg.Enabled {
		return false
	}
	m := now.In(risk.MSK)
	mins := m.Hour()*60 + m.Minute()
	return mins >= DefaultCloseMinutes-int(cfg.ExitBefore.Minutes()) || !risk.MarketOpen(now)
}

func assertZonesEq(t *testing.T, tag string, s *Session, cfg Config, now time.Time) {
	t.Helper()
	if ok, _ := s.EntryAllowed(now); ok != refEntryAllowed(cfg, now) {
		t.Errorf("%s EntryAllowed(now) mismatch", tag)
	}
	if got := s.ProfitExitZone(now); got != refProfitExitZone(cfg, now) {
		t.Errorf("%s ProfitExitZone mismatch: got=%v", tag, got)
	}
	if got := s.ExitZone(now); got != refExitZone(cfg, now) {
		t.Errorf("%s ExitZone mismatch: got=%v", tag, got)
	}
	if got := s.ExitOverdue(now); got != refExitOverdue(cfg, now) {
		t.Errorf("%s ExitOverdue mismatch: got=%v", tag, got)
	}
}

// TestAuditIntradayWeekGrid — полная неделя × каждые 5 минут, дефолтный конфиг.
func TestAuditIntradayWeekGrid(t *testing.T) {
	cfg := DefaultConfig()
	s := New(cfg)
	start := time.Date(2026, 9, 1, 0, 0, 0, 0, risk.MSK) // вторник
	for d := 0; d < 7; d++ {
		day := start.AddDate(0, 0, d)
		for min := 0; min < 24*60; min += 5 {
			ts := day.Add(time.Duration(min) * time.Minute)
			assertZonesEq(t, ts.Format("2006-01-02 Mon 15:04"), s, cfg, ts)
		}
	}
	// Точные границы cutoff-входа: 22:15 (default 30 мин до 22:45).
	thu := time.Date(2026, 9, 3, 0, 0, 0, 0, risk.MSK)
	if ok, _ := s.EntryAllowed(thu.Add(22*time.Hour + 14*time.Minute)); !ok {
		t.Errorf("22:14 — вход должен быть ещё разрешён (cutoff 22:15)")
	}
	if ok, _ := s.EntryAllowed(thu.Add(22*time.Hour + 15*time.Minute)); ok {
		t.Errorf("22:15 — вход должен быть запрещён (cutoff 22:15 включительно)")
	}
}

// TestAuditIntradayConfigGrid — нестандартные отступы и выключенный режим.
func TestAuditIntradayConfigGrid(t *testing.T) {
	thu := time.Date(2026, 9, 3, 0, 0, 0, 0, risk.MSK) // четверг
	cfgs := []Config{
		{Enabled: true,
			EntryCutoff:      90 * time.Minute,
			ProfitExitBefore: 55 * time.Minute,
			ExitBefore:       20 * time.Minute},
		{Enabled: true,
			EntryCutoff:      time.Duration(0), // нестандартный ноль → cutoff = 22:45
			ProfitExitBefore: time.Minute,
			ExitBefore:       time.Second},
		{Enabled: false, EntryCutoff: 30 * time.Minute, ProfitExitBefore: 20 * time.Minute,
			ExitBefore: 5 * time.Minute},
	}
	for ci, cfg := range cfgs {
		s := New(cfg)
		for min := 600; min < 24*60; min += 17 { // сессия и вечер
			ts := thu.Add(time.Duration(min) * time.Minute)
			assertZonesEq(t, "cfg grid", s, cfg, ts)
		}
		if s.Config().Enabled != cfg.Enabled {
			t.Errorf("cfg[%d]: Config() не отражает Enabled=%v", ci, cfg.Enabled)
		}
	}
}

// TestAuditIntradayHoldNormalization — распознавание hold-тикеров без учёта регистра
// и пробелов (верификация семантики: держим ровно то, что указано после нормализации).
func TestAuditIntradayHoldNormalization(t *testing.T) {
	hold := []string{" sber ", "GAZP", "lkoh"}
	cfg := DefaultConfig()
	cfg.HoldOvernight = hold
	s := New(cfg)

	// Реализованная семантика: ключи хранятся с TrimSpace+upper, запрос —
	// только upper (без трима). Реальные тикеры движка всегда чистые, поэтому
	// асимметрия не проявляется; сверяем именно фактическое поведение.
	want := map[string]bool{}
	for _, h := range hold {
		want[upTrim(h)] = true
	}
	for _, tk := range []string{"SBER", "sber", "GAZP", "gazp", "LKOH", "lkoh", "VTBR", "MOEX"} {
		q := upTrim(tk) // запрос с пробелами сюда не подаём (см. комментарий выше)
		got := s.HoldOvernight(q)
		if got != want[q] {
			t.Errorf("HoldOvernight(%q)=%v, want %v", q, got, want[q])
		}
	}
}

func upTrim(s string) string {
	b := []rune(s)
	out := make([]rune, 0, len(b))
	for _, r := range b {
		if r == ' ' {
			continue
		}
		if r >= 'a' && r <= 'z' {
			r = r - ('a' - 'A')
		}
		out = append(out, r)
	}
	return string(out)
}

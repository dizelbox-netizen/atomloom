package model

// Файл regime_bias_test.go — тесты затухающего по времени и режимного смещения
// (RegimeBias, 24.10.2026, разбор дня 23.10: «негативный опыт придерживает
// покупку» копился без полураспада и без учёта режима рынка).

import (
	"testing"
	"time"

	"tradertip/internal/trades"
)

func tRFC(t *testing.T, ts time.Time) string {
	t.Helper()
	return ts.UTC().Format(time.RFC3339)
}

// TestRegimeBiasDecay — свежий убыток давит bias сильнее недельного: вес сделки
// 0.5^(возраст/полураспад). Ловит отсутствие затухания (прежде bias был lifetime).
func TestRegimeBiasDecay(t *testing.T) {
	t.Parallel()
	now := time.Now()
	mk := func(ageDays float64) trades.Trade {
		ts := now.Add(-time.Duration(ageDays * 24 * float64(time.Hour)))
		return trades.Trade{Ticker: "REF", Win: false, PnL: -100, PnLPct: -2,
			EntryTime: tRFC(t, ts), ExitTime: tRFC(t, ts), Regime: "тренд"}
	}
	st := NewStats()
	// 20 свежих убытков (уверенность заметная) и 20 полугодовых: затухание должно
	// весить свежие почти полностью.
	for i := 0; i < 20; i++ {
		st.Learn(mk(0.01))
		st.Learn(mk(180))
	}
	fresh := st.RegimeBias("REF", "тренд", now)
	// Только старые сделки: почти нейтрально.
	stOld := NewStats()
	for i := 0; i < 20; i++ {
		stOld.Learn(mk(180))
	}
	old := stOld.RegimeBias("REF", "тренд", now)
	if fresh >= -0.3 {
		t.Fatalf("свежий убыток должен заметно давить bias, got %v", fresh)
	}
	if old < -0.15 {
		t.Fatalf("полугодовой убыток должен почти затухнуть, got %v", old)
	}
	if fresh >= old {
		t.Fatalf("свежий убыток (%v) должен давить сильнее старого (%v)", fresh, old)
	}
}

// TestRegimeBiasSplitsByRegime — убытки боковика не тащатся в трендовый день:
// при достаточном режименом опыте bias по «тренд» строится только из трендовых
// сделок (кейс 23.10: −0.5…−0.77 bias из боковых сливов душил сетапы).
func TestRegimeBiasSplitsByRegime(t *testing.T) {
	t.Parallel()
	now := time.Now()
	mk := func(regime string, pct float64) trades.Trade {
		return trades.Trade{Ticker: "REF", Win: pct >= 0, PnL: pct * 100, PnLPct: pct,
			EntryTime: tRFC(t, now), ExitTime: tRFC(t, now), Regime: regime}
	}
	st := NewStats()
	// 20 убыточных сделок в боковике (достаточно режима-объёма) + 10 прибыльных в тренде.
	for i := 0; i < 20; i++ {
		st.Learn(mk("боковик", -2))
	}
	for i := 0; i < 10; i++ {
		st.Learn(mk("тренд", 2))
	}
	trend := st.RegimeBias("REF", "тренд", now)
	sideways := st.RegimeBias("REF", "боковик", now)
	if trend <= 0 {
		t.Fatalf("в трендовом режиме bias должен быть положительным (опыт трендовых сделок), got %v", trend)
	}
	if sideways >= 0 {
		t.Fatalf("в боковике bias должен быть отрицательным, got %v", sideways)
	}
}

// TestRegimeBiasFallsBackToAllRegimes — редкий режим тикера не теряет полезный
// общий опыт: при малом режименом объёме (< regimeMinWeight) используется опыт
// тикера по всем режимам.
func TestRegimeBiasFallsBackToAll(t *testing.T) {
	t.Parallel()
	now := time.Now()
	mk := func(regime string, pct float64) trades.Trade {
		return trades.Trade{Ticker: "REF", Win: pct >= 0, PnLPct: pct,
			EntryTime: tRFC(t, now), ExitTime: tRFC(t, now), Regime: regime}
	}
	st := NewStats()
	// Одна сделка «волатильность» — режимного объёма (≥5) нет; остальные — «тренд».
	for i := 0; i < 12; i++ {
		st.Learn(mk("тренд", 2))
	}
	oneVol := st.RegimeBias("REF", "волатильность", now)
	// Если бы режимная ветка работала при малом объёме, bias по «волатильность»
	// был бы ≈0 (одна сделка, уверенность ~0.09 против 12 по общему опыту).
	if oneVol <= 0.2 {
		t.Fatalf("при малом режименом опыте ожидается фолбэк на общий опыт тикера, got %v", oneVol)
	}
}

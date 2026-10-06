package main

import (
	"path/filepath"
	"testing"
	"time"
)

// forward-метрики качества сигналов: достижение цели → хит, стоп/горизонт → мисс,
// метрики точности и средних доходностей считаются корректно.
func TestSignalTrackerSettles(t *testing.T) {
	tr := NewSignalTracker("")
	tr.TPPct = 0.02
	tr.SLPct = 0.02
	now := time.Now()

	// Длинный сигнал: цена позже доходит до цели → хит.
	tr.Open("long", "SBER", 100, 0.5, now)
	// Длинный сигнал: цена уходит к стопу → мисс.
	tr.Open("long", "GAZP", 100, 0.5, now)
	// Длинный сигнал: никто не проснулся в течение горизонта → мисс (без движения).
	tr.Open("long", "LKOH", 100, 0.5, now)
	// Короткий сигнал: цена падает к цели → хит.
	tr.Open("short", "MGNT", 100, -0.5, now)
	// Короткий сигнал: цена растёт к стопу → мисс.
	tr.Open("short", "NVTK", 100, -0.5, now)

	// Обрабатываем цены с шагом времени вокруг горизонта.
	tick := now
	mkPrice := map[string]float64{
		"SBER": 102.0, // >= 102 → хит
		"GAZP": 98.0,  // <= 98  → мисс
		"MGNT": 98.0,  // <= 98  → хит
		"NVTK": 102.0, // >= 102 → мисс
		"LKOH": 100.0, // без движения — ждём горизонта
	}
	// Не хватает до горизонта: LKOH остаётся открытым.
	tr.Refresh(mkPrice, tick.Add(3*time.Hour))

	m := tr.Metrics()
	if m.Settled != 4 {
		t.Fatalf("ожидали 4 закрытых сигнала, получили %+v", m)
	}
	if m.Hits != 2 || m.Misses != 2 {
		t.Fatalf("ожидали 2 хита и 2 мисса, получили %+v", m)
	}
	if m.Open != 1 {
		t.Fatalf("ожидали 1 открытый сигнал (горизонт ещё не истёк), получили %+v", m)
	}
	if m.HitRate != 0.5 {
		t.Fatalf("ожидали точность 0.5, получили %v", m.HitRate)
	}

	// Дотягиваем до горизонта: LKOH закрывается как мисс по фактической доходности (≈0%).
	tick2 := now.Add(7 * time.Hour)
	tr.Refresh(mkPrice, tick2)

	m = tr.Metrics()
	if m.Settled != 5 || m.Misses != 3 || m.Open != 0 {
		t.Fatalf("после горизонта LKOH должен быть миссом, получили %+v", m)
	}
	// Средние доходности: хиты ≈ +2%, миссы ≤ 0.
	if m.AvgGainPct <= 1.5 || m.AvgGainPct >= 2.5 {
		t.Fatalf("ожидали AvgGainPct≈2%%, получили %v", m.AvgGainPct)
	}
	if m.AvgLossPct > -1e-6 {
		t.Fatalf("ожидали отрицательный AvgLossPct, получили %v", m.AvgLossPct)
	}
}

// Невалидные входы (не long/short, нулевая цена) не создают записей.
func TestSignalTrackerIgnoresBadOpen(t *testing.T) {
	tr := NewSignalTracker("")
	now := time.Now()
	tr.Open("sideways", "SBER", 100, 0, now)
	tr.Open("long", "SBER", 0, 0, now)
	if m := tr.Metrics(); m.Total != 0 {
		t.Fatalf("невалидные входы не учитывать, получили %+v", m)
	}
}

// Peek возвращает последние записи (новые последними).
func TestSignalTrackerPeek(t *testing.T) {
	tr := NewSignalTracker("")
	tr.Open("long", "SBER", 100, 0, time.Now())
	tr.Open("long", "GAZP", 100, 0, time.Now())
	recs := tr.Peek(1)
	if len(recs) != 1 || recs[0].Ticker != "GAZP" {
		t.Fatalf("Peek должен вернуть последнюю запись, получили %+v", recs)
	}
}

// TestSignalTrackerRestoresHistory проверяет восстановление метрик после рестарта:
// без загрузки JSON-lines файл оставался, а статистика в UI начиналась с нуля.
func TestSignalTrackerRestoresHistory(t *testing.T) {
	file := filepath.Join(t.TempDir(), "signals.json")
	first := NewSignalTracker(file)
	first.TPPct, first.SLPct = 0.02, 0.02
	first.Open("long", "SBER", 100, 0.8, time.Now())
	first.Refresh(map[string]float64{"SBER": 102}, time.Now().Add(time.Hour))

	second := NewSignalTracker(file)
	m := second.Metrics()
	if m.Total != 1 || m.Settled != 1 || m.Hits != 1 {
		t.Fatalf("история сигналов не восстановлена: %+v", m)
	}
}

// TestSignalTrackerRevMetrics — реверс-входы «ИИ-прогноз» считаются отдельно:
// общий HitRate не смешивается с точностью реверсов, а Strat сохраняет
// стратегию-победителя на входе (IRKT 01.10: реверс дал стоп −1.3% за 11 минут —
// нужна честная статистика таких входов).
func TestSignalTrackerRevMetrics(t *testing.T) {
	tr := NewSignalTracker("")
	tr.TPPct = 0.02
	tr.SLPct = 0.02
	now := time.Now()

	// Обычный вход (не реверс) → хит.
	tr.OpenMeta("long", "SBER", 100, 0.5, "моментум", false, now)
	// Реверс-вход → мисс (как IRKT 01.10).
	tr.OpenMeta("long", "IRKT", 100, 0.7, "ИИ-модуль", true, now)
	// Реверс-вход → хит.
	tr.OpenMeta("long", "VSEH", 100, 0.4, "отскок-уровень", true, now)

	prices := map[string]float64{"SBER": 102.0, "IRKT": 98.0, "VSEH": 102.0}
	tr.Refresh(prices, now.Add(time.Hour))

	m := tr.Metrics()
	if m.Total != 3 || m.Settled != 3 || m.Hits != 2 || m.Misses != 1 {
		t.Fatalf("общие метрики неверны: %+v", m)
	}
	if m.RevTotal != 2 || m.RevSettled != 2 || m.RevHits != 1 || m.RevMisses != 1 {
		t.Fatalf("метрики реверсов неверны: %+v", m)
	}
	if m.RevHitRate != 0.5 {
		t.Fatalf("ожидали точность реверсов 0.5, получили %v", m.RevHitRate)
	}
	// Strat фиксируется в записи (через Peek — копию последних записей).
	recs := tr.Peek(3)
	if len(recs) != 3 {
		t.Fatalf("ожидали 3 записи, получили %d", len(recs))
	}
	byTicker := map[string]SignalRecord{}
	for _, r := range recs {
		byTicker[r.Ticker] = r
	}
	if r := byTicker["IRKT"]; !r.Rev || r.Strat != "ИИ-модуль" {
		t.Fatalf("реверс-метка/стратегия IRKT потерялись: %+v", r)
	}
	if r := byTicker["SBER"]; r.Rev {
		t.Fatalf("обычный вход не должен помечаться реверсом: %+v", r)
	}
}

// TestSignalFileCompactsWhenHuge — файл сигналов не растёт бесконечно: при превышении
// порога переписывается до последних версий записей, метрики не теряются.
func TestSignalFileCompactsWhenHuge(t *testing.T) {
	file := filepath.Join(t.TempDir(), "signals.json")
	tr := NewSignalTracker(file)
	now := time.Now()
	for i := 0; i < 400; i++ {
		tr.OpenMeta("long", "SBER", 100, 0.5, "моментум", false, now.Add(time.Duration(i)*time.Minute))
	}
	tr.fileMu.Lock()
	size := tr.size
	tr.fileMu.Unlock()
	if size > signalCompactBytes*2 {
		t.Fatalf("файл сигналов не был ужат: %d байт", size)
	}
	if m := tr.Metrics(); m.Total != 400 {
		t.Fatalf("метрики потеряли сигналы: total=%d", m.Total)
	}
}

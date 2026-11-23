package tune

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/trades"
)

// metaDay — сделка дня d, час h МСК, с исходом и снимком.
func metaDay(d, h int, pnl, score, rvol float64, turnover float64, regime string) trades.Trade {
	at := base.Add(time.Duration(d) * 24 * time.Hour)
	at = time.Date(at.Year(), at.Month(), at.Day(), h, 0, 0, 0, time.FixedZone("MSK", 3*3600))
	return trades.Trade{ID: "t", Ticker: "SBER", PnL: pnl, Score: score, EntryRvol: rvol,
		EntryTurnover: turnover, Vol: 1.0, Regime: regime,
		EntryTime: at.Format(time.RFC3339), ExitTime: at.Add(time.Hour).Format(time.RFC3339)}
}

// TestMetaCellMoves — сводка помечает улучшившиеся/ухудшевшиеся ячейки:
// час 13: неделя 1 — убыточная, неделя 2 — прибыльная (улучшилась);
// час 15: наоборот (ухудшилась). Слабые ячейки (N<10) не сравниваются.

func TestMetaCellMoves(t *testing.T) {
	var all []trades.Trade
	// Неделя 1 (дни 0-6): час 13 — 9 лузов/1 вин; час 15 — 9 винос/1 луз.
	for d := 0; d < 7; d++ {
		for i := 0; i < 9; i++ {
			all = append(all, metaDay(d, 13, -100, 0.95, 1.0, 500000, "боковик"))
		}
		all = append(all, metaDay(d, 13, 100, 0.95, 1.0, 500000, "боковик"))
		for i := 0; i < 9; i++ {
			all = append(all, metaDay(d, 15, 100, 0.95, 1.0, 900000, "тренд"))
		}
		all = append(all, metaDay(d, 15, -100, 0.95, 1.0, 900000, "тренд"))
	}
	// Неделя 2 (дни 7-13): наоборот.
	for d := 7; d < 14; d++ {
		for i := 0; i < 9; i++ {
			all = append(all, metaDay(d, 13, 100, 0.95, 1.0, 500000, "боковик"))
		}
		all = append(all, metaDay(d, 13, -100, 0.95, 1.0, 500000, "боковик"))
		for i := 0; i < 9; i++ {
			all = append(all, metaDay(d, 15, -100, 0.95, 1.0, 900000, "тренд"))
		}
		all = append(all, metaDay(d, 15, 100, 0.95, 1.0, 900000, "тренд"))
	}
	rep := MetaObserve(all, sweepBases, &LiveTable{}, "", base.Add(15*24*time.Hour))
	if len(rep.Improved) == 0 || len(rep.Worsened) == 0 {
		t.Fatalf("ожидались и улучшения, и ухудшения: improved=%v worsened=%v", rep.Improved, rep.Worsened)
	}
	hasHour13Up, hasHour15Down := false, false
	for _, m := range rep.Improved {
		if m.Key == "час 13" {
			hasHour13Up = true
		}
	}
	for _, m := range rep.Worsened {
		if m.Key == "час 15" {
			hasHour15Down = true
		}
	}
	if !hasHour13Up || !hasHour15Down {
		t.Fatalf("час 13 должен улучшиться, час 15 — ухудшиться: up=%v down=%v", rep.Improved, rep.Worsened)
	}
	// Вердикт: изменений не было (журнал пуст) — окупаемость не применима.
	if !strings.Contains(rep.Verdict, "не было") {
		t.Fatalf("вердикт должен быть «изменений не было», got %q", rep.Verdict)
	}
}

// TestMetaJournalChanges — сводка читает param_journal.jsonl: применённые
// изменения и откаты за неделю попадают в отчёт, старые записи — нет.

func TestMetaJournalChanges(t *testing.T) {
	dir := t.TempDir()
	jpath := filepath.Join(dir, "param_journal.jsonl")
	now := base.Add(10 * 24 * time.Hour)
	entries := []JournalEntry{
		{Ts: now.Add(-24 * time.Hour).Format(time.RFC3339), Param: "min-score-add", New: 0.05, Cell: "час 13", Source: "бандит", Version: 3, Status: "applied"},
		{Ts: now.Add(-48 * time.Hour).Format(time.RFC3339), Param: "rvol-add", New: 0.1, Cell: "час 21", Source: "бандит", Version: 4, Status: "rolled-back"},
		{Ts: now.Add(-40 * 24 * time.Hour).Format(time.RFC3339), Param: "минус-старое", Status: "applied"}, // вне недели
	}
	var lines []byte
	for _, e := range entries {
		lines = append(lines, []byte(mustJSON(t, e))...)
	}
	if err := os.WriteFile(jpath, lines, 0o644); err != nil {
		t.Fatal(err)
	}
	var all []trades.Trade
	for d := 0; d < 15; d++ {
		all = append(all, metaDay(d, 13, 100, 0.95, 1.0, 500000, "боковик"))
	}
	rep := MetaObserve(all, sweepBases, &LiveTable{}, jpath, now)
	if len(rep.Changes) != 2 {
		t.Fatalf("ожидали 2 изменения недели, got %d: %+v", len(rep.Changes), rep.Changes)
	}
	if rep.RolledBack != 1 {
		t.Fatalf("ожидали 1 откат, got %d", rep.RolledBack)
	}
}

// TestMetaVerdictPayback — вердикт «окупились ли изменения» по вкладу экономики:
// полезный профиль (блокирует убыточных) → окупаются; вредный → не окупаются.

func TestMetaVerdictPayback(t *testing.T) {
	var all []trades.Trade
	// 21 день: в день 9 прибыльных сделок score 0.6 и 1 убыточная score 0.6.
	for d := 0; d < 21; d++ {
		for i := 0; i < 9; i++ {
			all = append(all, metaDay(d, 13, 100, 0.6, 1.0, 500000, "боковик"))
		}
		all = append(all, metaDay(d, 13, -300, 0.6, 1.0, 500000, "боковик"))
	}
	// +0.05 keeps every score 0.6 above base 0.5 + correction: exact zero delta.
	all = completeSyntheticHistory(all)
	good := &LiveTable{Global: &CellState{MinScoreSteps: 1}}
	rep := MetaObserve(all, sweepBases, good, "", base.Add(22*24*time.Hour))
	if len(rep.Economics) != 2 || !rep.Economics[0].ContributionKnown || rep.Economics[0].Contribution != 0 || strings.Contains(rep.Verdict, "окупаются") || !strings.Contains(rep.Verdict, "диагностическая разница") {
		t.Fatalf("neutral recorded-trade projection is not evidence of payback: %q %+v", rep.Verdict, rep.Economics)
	}
	// Вредная коррекция: коррекция «наоборот» невозможна добавками (только
	// ужесточение), поэтому вредный случай — блокировка прибыльных сделок:
	// глобальный запрет ячейки → вклад отрицателен.
	bad := &LiveTable{Global: &CellState{Forbidden: true}}
	rep2 := MetaObserve(all, sweepBases, bad, "", base.Add(22*24*time.Hour))
	if len(rep2.Economics) != 2 || !rep2.Economics[0].ContributionKnown || rep2.Economics[0].Contribution != -3000 || !strings.Contains(rep2.Verdict, "отрицательная диагностическая разница") {
		t.Fatalf("five days of 600 RUB blocked profit should produce -3000 RUB diagnostic delta: %q %+v", rep2.Verdict, rep2.Economics)
	}
	// С применённым изменением в журнале пусто — но вердикт всё равно считается
	// по вкладу (изменения применены раньше недели).
	if !strings.Contains(rep2.Verdict, "автоматического отката нет") {
		t.Fatalf("diagnostic must not promise an automatic policy change: %q", rep2.Verdict)
	}
}

// TestMetaTooFewDays — при недостатке истории сводка не формируется честно.

func TestMetaTooFewDays(t *testing.T) {
	var all []trades.Trade
	for d := 0; d < 5; d++ {
		all = append(all, metaDay(d, 13, 100, 0.95, 1.0, 500000, "боковик"))
	}
	rep := MetaObserve(all, sweepBases, &LiveTable{}, "", base.Add(6*24*time.Hour))
	if !strings.Contains(rep.Verdict, "истории мало") {
		t.Fatalf("ожидали честный отказ, got %q", rep.Verdict)
	}
}

// mustJSON — сериализация записи журнала в jsonl-строку.
func mustJSON(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data) + "\n"
}

// TestEvidenceStatusInMeta — фаза 5: метанаблюдатель показывает статус каждого
// правила с точки зрения моратория (принято на ≥50 / до-мораторий / нет данных).
func TestEvidenceStatusInMeta(t *testing.T) {
	if n := extractEvidenceN("N=23 WR=40% UCB=0.30 < бенчмарк 55%"); n != 23 {
		t.Fatalf("extractEvidenceN = %d, хочу 23", n)
	}
	if n := extractEvidenceN("правило bootstrap (N=120, WR=51%)"); n != 120 {
		t.Fatalf("extractEvidenceN = %d, хочу 120", n)
	}
	if n := extractEvidenceN("правило без выборки"); n != 0 {
		t.Fatalf("extractEvidenceN = %d, хочу 0", n)
	}
	var b strings.Builder
	PrintMeta(&MetaReport{Changes: []JournalEntry{
		{Ts: "2026-10-05T10:00:00Z", Status: "applied", Param: "мин-оценка", Cell: "час 13", Version: 3, Reason: "N=30 WR=40% UCB=0.29 < бенчмарк 52%"},
		{Ts: "2026-10-05T10:10:00Z", Status: "applied", Param: "мин-оценка", Cell: "час 16", Version: 4, Reason: "N=80 WR=41% UCB=0.30 < бенчмарк 52%"},
	}}, &b)
	out := b.String()
	if !strings.Contains(out, "мораторий фазы 5") || !strings.Contains(out, "до-мораторий (N=30 < 50)") {
		t.Fatalf("статус до-моратория не показан:\n%s", out)
	}
	if !strings.Contains(out, "принято (агрегат)") || !strings.Contains(out, "N=80") {
		t.Fatalf("принятое правило не показано:\n%s", out)
	}
}

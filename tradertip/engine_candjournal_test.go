package main

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/strategy"
)

// TestCandJournalWriteThrottle — журнал пишет одну строку на (тикер, направление,
// причина) в окне троттлинга; разные причины — отдельные строки.
func TestCandJournalWriteThrottle(t *testing.T) {
	dir := t.TempDir()
	setCandJournalPath(filepath.Join(dir, "engine_state.json"))
	t.Cleanup(func() { setCandJournalPath("") })
	now := time.Now()
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.Score = 0.5
	candJournalWrite(&q, "long", "RVOL", now)
	candJournalWrite(&q, "long", "RVOL", now.Add(time.Minute)) // в окне — дубль
	q2 := mkQuote("GAZP", 100, 0, 0, strategy.Buy)
	q2.Score = 0.5
	candJournalWrite(&q2, "long", "RVOL", now)
	candJournal.mu.Lock()
	f := candJournal.f
	candJournal.mu.Unlock()
	if f == nil {
		t.Fatal("файл журнала не открыт")
	}
	_ = f.Sync()
	path := filepath.Join(dir, "candidates", now.Format("2006/01"), now.Format("2006-01-02")+".jsonl")
	lines := readLines(t, path)
	if len(lines) != 2 {
		t.Fatalf("ожидались 2 строки (троттлинг + другой тикер), получено %d", len(lines))
	}
	var rec candRecord
	if err := json.Unmarshal([]byte(lines[0]), &rec); err != nil {
		t.Fatal(err)
	}
	if rec.Ticker != "SBER" || rec.Dir != "long" || rec.Reason != "RVOL" || rec.Price != 100 {
		t.Fatalf("запись неполная: %+v", rec)
	}
	if rec.Hour == 0 && rec.Minute == 0 {
		t.Fatalf("время МСК не заполнено: %+v", rec)
	}
}

// TestDecideLogsCandidate — отклонение фильтром min-score попадает в журнал
// с причиной; включение через SetStatePath движка (этап 0 ТЗ).
func TestDecideLogsCandidateJournal(t *testing.T) {
	dir := t.TempDir()
	setCandJournalPath(filepath.Join(dir, "engine_state.json"))
	t.Cleanup(func() { setCandJournalPath("") })
	cfg := EngineConfig{MaxShare: 0.2, MinEntryScore: 0.6}
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.Score = 0.2 // ниже порога
	decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, func(string) int { return 10 }, nil, time.Now(), nil, nil, 0, nil, nil, nil)
	now := time.Now()
	path := filepath.Join(dir, "candidates", now.Format("2006/01"), now.Format("2006-01-02")+".jsonl")
	lines := readLines(t, path)
	if len(lines) == 0 {
		t.Fatal("журнал пуст: отклонение min-score не записано")
	}
	var rec candRecord
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &rec); err != nil {
		t.Fatal(err)
	}
	if rec.Reason != "min-score" {
		t.Fatalf("причина отказа не min-score: %+v", rec)
	}
}

func readLines(t *testing.T, path string) []string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if strings.TrimSpace(sc.Text()) != "" {
			out = append(out, sc.Text())
		}
	}
	return out
}

package broker

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestJournalRestoresHistory проверяет, что JSON-lines журнал дописывается между
// запусками, а память восстанавливается: без этого лента заявок после рестарта пуста.
func TestJournalRestoresHistory(t *testing.T) {
	file := filepath.Join(t.TempDir(), "journal.json")
	first := NewJournal(file)
	first.Add(Entry{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, Status: "исполнена", Time: time.Now()})
	first.Add(Entry{Ticker: "GAZP", IsBuy: false, Shares: 5, Price: 200, Status: "в работе", Time: time.Now()})

	second := NewJournal(file)
	snap := second.Snapshot()
	if len(snap) != 2 {
		t.Fatalf("ожидали 2 восстановленных события, got %d", len(snap))
	}
	if snap[0].Ticker != "SBER" || snap[1].Ticker != "GAZP" {
		t.Fatalf("порядок журнала не восстановлен: %+v", snap)
	}

	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	lines := 0
	start := 0
	for i, b := range data {
		if b != '\n' {
			continue
		}
		line := data[start:i]
		start = i + 1
		if len(line) == 0 {
			continue
		}
		var e Entry
		if err := json.Unmarshal(line, &e); err != nil {
			t.Fatalf("строка журнала не JSON: %v", err)
		}
		lines++
	}
	if start < len(data) {
		var e Entry
		if err := json.Unmarshal(data[start:], &e); err != nil {
			t.Fatal(err)
		}
		lines++
	}
	if lines != 2 {
		t.Fatalf("ожидали 2 JSON-lines, got %d", lines)
	}
}

// TestJournalCompactsWhenHuge — файл журнала не растёт бесконечно: при превышении
// порога он переписывается до последних Max записей, история в памяти сохраняется.
func TestJournalCompactsWhenHuge(t *testing.T) {
	file := filepath.Join(t.TempDir(), "journal.json")
	j := NewJournal(file)
	for i := 0; i < 600; i++ {
		j.Add(Entry{Ticker: "SBER", IsBuy: true, Shares: i, Price: 100,
			Message: "наполнитель для объёма — ------------------------------------", Time: time.Now()})
	}
	st, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if st.Size() > journalCompactBytes*2 {
		t.Fatalf("журнал не был ужат: %d байт", st.Size())
	}
	snap := j.Snapshot()
	if len(snap) != j.Max {
		t.Fatalf("в памяти ожидалось %d записей, got %d", j.Max, len(snap))
	}
	// После компакции файл содержит последние Max записей и читается заново.
	j2 := NewJournal(file)
	if got := len(j2.Snapshot()); got != j.Max {
		t.Fatalf("после компакции восстановлено %d записей, ожидалось %d", got, j.Max)
	}
}

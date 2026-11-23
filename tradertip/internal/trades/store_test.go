package trades

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// TestAddDeduplicatesByID защищает от дублирования сделок: один и тот же Trade.ID
// может появиться при ретраях/повторном импорте, но храниться должен один раз.
func TestAddDeduplicatesByID(t *testing.T) {
	s := tmpStore(t)
	tr := mkTrade("SBER", 2, 200, true, "2026-09-03T12:00:00+03:00")
	for i := 0; i < 2; i++ {
		if err := s.Add(tr); err != nil {
			t.Fatalf("Add #%d: %v", i+1, err)
		}
	}
	all, err := s.All()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 {
		t.Fatalf("ожидали одну сделку после дедупликации, got %d: %+v", len(all), all)
	}
	data, err := os.ReadFile(filepath.Join(s.dir, "2026", "09", "03.json"))
	if err != nil {
		t.Fatal(err)
	}
	var day []Trade
	if err := json.Unmarshal(data, &day); err != nil {
		t.Fatal(err)
	}
	if len(day) != 1 {
		t.Fatalf("в файле дня должна быть одна сделка, got %d", len(day))
	}
}

func TestAddRejectsConflictingReplay(t *testing.T) {
	s := tmpStore(t)
	tr := mkTrade("SBER", 2, 200, true, "2026-09-03T12:00:00+03:00")
	if err := s.Add(tr); err != nil {
		t.Fatal(err)
	}
	changed := tr
	changed.PnL--
	if err := s.Add(changed); err == nil {
		t.Fatal("different amounts silently accepted for same ID")
	}
	all, err := s.All()
	if err != nil || len(all) != 1 || all[0].PnL != tr.PnL {
		t.Fatal("original evidence changed", all, err)
	}
}

// TestAllDoesNotDropNonDayFiles проверяет, что сторонние JSON-файлы (например
// model.json) не ломают загрузку истории сделок.
func TestAllDoesNotDropNonDayFiles(t *testing.T) {
	s := tmpStore(t)
	if err := s.Add(mkTrade("SBER", 1, 100, true, "2026-09-03T12:00:00+03:00")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.dir, "model.json"), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	all, err := s.All()
	if err != nil {
		t.Fatalf("All с посторонним json: %v", err)
	}
	if len(all) != 1 {
		t.Fatalf("ожидали одну сделку, got %d", len(all))
	}
}

// TestAllSortsRFC3339AcrossTimezones проверяет, что сделки с одинаковым моментом,
// но разными часовыми поясами, сортируются по времени, а не лексикографически.
func TestAllSortsRFC3339AcrossTimezones(t *testing.T) {
	s := tmpStore(t)
	earlierUTC := mkTrade("A", 1, 100, true, "2026-09-03T09:00:00Z")    // 12:00 МСК
	laterMSK := mkTrade("B", 1, 100, true, "2026-09-03T13:00:00+03:00") // 13:00 МСК
	if err := s.Add(laterMSK); err != nil {
		t.Fatal(err)
	}
	if err := s.Add(earlierUTC); err != nil {
		t.Fatal(err)
	}
	all, err := s.All()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || all[0].Ticker != "B" || all[1].Ticker != "A" {
		t.Fatalf("ожидали новые по времени первыми, got %+v", all)
	}
}

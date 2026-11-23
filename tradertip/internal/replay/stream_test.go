package replay

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWriterReadRoundtrip(t *testing.T) {
	dir := t.TempDir()
	w := NewWriter(dir)
	ts := time.Date(2026, 10, 1, 10, 0, 0, 0, time.Local)
	c := CycleSnap{
		Ts: ts, Total: 1_000_000, Free: 500_000, Hurdle: 1.001, Breadth: 0.6,
		CfgF: map[string]float64{"MinEntryScore": 0.75},
		CfgB: map[string]bool{"Trailing": true},
		CfgS: map[string]string{"H1Mode": "блок"},
		Ticks: []TickSnap{
			{Ticker: "SBER", Price: 273.5, Score: 0.4, Signal: "Buy", Strats: []float64{0.1, -0.2},
				StratsMap: map[string]float64{"композит": 0.4}, Held: 10, AvgCost: 270, Action: "BUY", Qty: 10},
			{Ticker: "GAZP", Price: 130, Signal: "Hold"},
		},
	}
	if err := w.Write(c); err != nil {
		t.Fatalf("запись: %v", err)
	}
	// Второй цикл того же дня + цикл следующего дня (ротация).
	c2 := c
	c2.Ts = ts.Add(time.Minute)
	c2.Ticks = c.Ticks[:1]
	if err := w.Write(c2); err != nil {
		t.Fatalf("запись 2: %v", err)
	}
	c3 := c
	c3.Ts = ts.AddDate(0, 0, 1)
	if err := w.Write(c3); err != nil {
		t.Fatalf("запись 3: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("закрытие: %v", err)
	}

	got, err := ReadDay(dir, "2026-10-01")
	if err != nil {
		t.Fatalf("чтение дня: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("ожидались 2 цикла дня, got %d", len(got))
	}
	if got[0].Ticks[0].Ticker != "SBER" || got[0].Ticks[0].Action != "BUY" || got[0].Ticks[0].Held != 10 {
		t.Fatalf("снимок тикера не совпал: %+v", got[0].Ticks[0])
	}
	if got[0].CfgF["MinEntryScore"] != 0.75 || !got[0].CfgB["Trailing"] || got[0].CfgS["H1Mode"] != "блок" {
		t.Fatalf("конфигурация не совпала: %+v", got[0])
	}
	if _, err := ReadDay(dir, "2026-10-02"); err != nil {
		t.Fatalf("день 2: %v", err)
	}
	if days := ListDays(dir); len(days) != 2 || days[0] != "2026-10-01" || days[1] != "2026-10-02" {
		t.Fatalf("ListDays: %v", days)
	}
}

func TestCoverageOf(t *testing.T) {
	want := map[string]bool{"SBER": true, "GAZP": true}
	snaps := []CycleSnap{
		{Ts: time.Now(), Ticks: []TickSnap{{Ticker: "SBER"}, {Ticker: "GAZP"}}},
		{Ts: time.Now(), Ticks: []TickSnap{{Ticker: "SBER"}}}, // GAZP отсутствует
	}
	cov := CoverageOf(snaps, want)
	if cov.Cycles != 2 || cov.AvgTicks != 1.5 || cov.FullPct != 50 {
		t.Fatalf("полнота посчитана неверно: %+v", cov)
	}
}

func TestArchiveCopyDedupByHash(t *testing.T) {
	src := filepath.Join(t.TempDir(), "model.json")
	arc := filepath.Join(t.TempDir(), "archive")
	if err := os.WriteFile(src, []byte(`{"n":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	ok1, err := ArchiveCopy(src, arc)
	if err != nil || !ok1 {
		t.Fatalf("первое архивирование должно создать копию: ok=%v err=%v", ok1, err)
	}
	ok2, err := ArchiveCopy(src, arc)
	if err != nil || ok2 {
		t.Fatalf("без изменений копия не нужна: ok=%v err=%v", ok2, err)
	}
	if err := os.WriteFile(src, []byte(`{"n":2}`), 0o644); err != nil {
		t.Fatal(err)
	}
	ok3, err := ArchiveCopy(src, arc)
	if err != nil || !ok3 {
		t.Fatalf("изменённый файл должен архивироваться: ok=%v err=%v", ok3, err)
	}
	entries, _ := os.ReadDir(arc)
	if len(entries) != 2 {
		t.Fatalf("в архиве ожидалось 2 файла, got %d", len(entries))
	}
}

func TestReadDayBrokenLine(t *testing.T) {
	dir := t.TempDir()
	w := NewWriter(dir)
	_ = w.Write(CycleSnap{Ts: time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC), Ticks: []TickSnap{{Ticker: "SBER"}}})
	_ = w.Close()
	// Допишем битую строку в файл вручную.
	path := filepath.Join(dir, "2026", "10", "2026-10-01.jsonl.gz")
	b, _ := os.ReadFile(path)
	_ = os.WriteFile(path, append(b, []byte("{битая json строка}\n")...), 0o644)
	got, err := ReadDay(dir, "2026-10-01")
	if err == nil {
		t.Fatal("повреждённый gzip должен прерывать чтение")
	}
	if got != nil {
		t.Fatalf("частичный префикс нельзя возвращать как свидетельство: got %d", len(got))
	}
}

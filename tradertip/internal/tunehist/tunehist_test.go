package tunehist

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/trades"
)

// writeRaw пишет raw-файл тикера за день: минутные бары «время RFC3339, O, H, L, C, V».
func writeRaw(t *testing.T, root, dayKey, ticker string, n int, start time.Time, basePrice float64, up bool) {
	t.Helper()
	dir := filepath.Join(root, filepath.FromSlash(dayKey))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var lines []byte
	for i := 0; i < n; i++ {
		price := basePrice - float64(i)*0.01
		if up { // восходящая серия: цена выше SMA20 к концу
			price = basePrice + float64(i)*0.01
		}
		ts := start.Add(time.Duration(i) * time.Minute).Format(time.RFC3339)
		lines = append(lines, []byte(fmt.Sprintf("%s\t%.2f\t%.2f\t%.2f\t%.2f\t%d\n",
			ts, price, price+0.01, price-0.01, price, 1000))...)
	}
	if err := os.WriteFile(filepath.Join(dir, ticker+".txt"), lines, 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestEnrichRestoresContextFromRaw — сквозной сценарий этапа 1: старая сделка без
// снимка получает контекст из raw-баров (ContextSource "raw-replay"), сделка без
// raw-данных остаётся «без контекста», живой снимок не трогается, исходные файлы
// не изменяются, обогащённый архив пишется отдельно.

func TestEnrichRestoresContextFromRaw(t *testing.T) {
	root := t.TempDir()
	dataRoot := filepath.Join(root, "data")
	rawRoot := filepath.Join(root, "raw")

	day := "2026/09/15"
	dayStart := time.Date(2026, 9, 15, 10, 0, 0, 0, time.FixedZone("MSK", 3*3600))
	writeRaw(t, rawRoot, day, "SBER", 60, dayStart, 100, true)   // восходящий день
	writeRaw(t, rawRoot, day, "LKOH", 60, dayStart, 7000, false) // нисходящий день

	// Дневной файл сделок: одна старая сделка (вход 10:30 МСК, есть raw) и одна
	// сделка по тикеру без raw-файла.
	old := []trades.Trade{
		{ID: "t1", Ticker: "SBER", EntryTime: dayStart.Add(30 * time.Minute).Format(time.RFC3339),
			ExitTime: dayStart.Add(60 * time.Minute).Format(time.RFC3339), PnL: 100},
		{ID: "t2", Ticker: "NOCHECK", EntryTime: dayStart.Add(30 * time.Minute).Format(time.RFC3339),
			ExitTime: dayStart.Add(60 * time.Minute).Format(time.RFC3339), PnL: -50},
	}
	origPath := filepath.Join(dataRoot, "fa50", day+".json")
	if err := os.MkdirAll(filepath.Dir(origPath), 0o755); err != nil {
		t.Fatal(err)
	}
	origJSON, _ := json.MarshalIndent(old, "", "  ")
	if err := os.WriteFile(origPath, origJSON, 0o644); err != nil {
		t.Fatal(err)
	}

	st, err := Enrich(dataRoot, rawRoot, nil)
	if err != nil {
		t.Fatalf("Enrich: %v", err)
	}
	if st.Trades != 2 || st.Restored != 1 || st.NoContext != 1 || st.Snapshotted != 0 {
		t.Fatalf("статистика неверна: %+v", st)
	}

	// Исходник не изменён.
	after, err := os.ReadFile(origPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(origJSON) {
		t.Fatal("исходный файл сделок был изменён — так нельзя")
	}

	// Обогащённый архив: путь data/tune/enriched/<аккаунт>/день.json.
	var enriched []trades.Trade
	enchPath := filepath.Join(dataRoot, "tune", "enriched", "fa50", day+".json")
	data, err := os.ReadFile(enchPath)
	if err != nil {
		t.Fatalf("нет обогащённого архива %s: %v", enchPath, err)
	}
	if err := json.Unmarshal(data, &enriched); err != nil {
		t.Fatal(err)
	}
	if len(enriched) != 2 {
		t.Fatalf("в архиве %d сделок, ожидали 2", len(enriched))
	}
	byID := map[string]trades.Trade{}
	for _, tr := range enriched {
		byID[tr.ID] = tr
	}
	// t1: контекст восстановлен — оборот ~100₽×1000шт ≈ 100000 ₽/мин (медиана
	// одинаковых баров), широта: SBER выше SMA20 (рост), LKOH ниже (падение) → 0.5.
	t1 := byID["t1"]
	if t1.ContextSource != "raw-replay" {
		t.Fatalf("t1: ContextSource = %q, ожидали \"raw-replay\"", t1.ContextSource)
	}
	if t1.EntryTurnover < 98000 || t1.EntryTurnover > 102000 {
		t.Fatalf("t1: EntryTurnover = %v, ожидали ~100000", t1.EntryTurnover)
	}
	if t1.EntryBreadth < 0.49 || t1.EntryBreadth > 0.51 {
		t.Fatalf("t1: EntryBreadth = %v, ожидали ~0.5 (один выше SMA, один ниже)", t1.EntryBreadth)
	}
	// t2: raw-данных нет — честно «без контекста», нули не выдумываются.
	t2 := byID["t2"]
	if t2.ContextSource != "" || t2.EntryTurnover != 0 || t2.EntryBreadth != 0 {
		t.Fatalf("t2: ожидали сделку без контекста, got source=%q turn=%v br=%v",
			t2.ContextSource, t2.EntryTurnover, t2.EntryBreadth)
	}
}

// TestEnrichSkipsSnapshotted — сделки с живым снимком ("snapshot") не трогаются:
// контекст входа от движка приоритетнее любой реконструкции.

func TestEnrichSkipsSnapshotted(t *testing.T) {
	root := t.TempDir()
	dataRoot := filepath.Join(root, "data")
	day := "2026/09/16"
	tr := trades.Trade{ID: "t1", Ticker: "SBER",
		EntryTime:     time.Date(2026, 9, 16, 11, 0, 0, 0, time.UTC).Format(time.RFC3339),
		ExitTime:      time.Date(2026, 9, 16, 12, 0, 0, 0, time.UTC).Format(time.RFC3339),
		ContextSource: "snapshot", EntryTurnover: 123456}
	path := filepath.Join(dataRoot, day+".json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal([]trades.Trade{tr})
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	rawDir := filepath.Join(root, "raw")
	if err := os.MkdirAll(rawDir, 0o755); err != nil {
		t.Fatal(err)
	}
	st, err := Enrich(dataRoot, rawDir, nil)
	if err != nil {
		t.Fatalf("Enrich: %v", err) // пустой raw-каталог не мешает: снимки не требуют raw
	}
	if st.Snapshotted != 1 || st.Restored != 0 || st.NoContext != 0 {
		t.Fatalf("статистика неверна: %+v", st)
	}
	var out []trades.Trade
	data, _ := os.ReadFile(filepath.Join(dataRoot, "tune", "enriched", day+".json"))
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	if out[0].EntryTurnover != 123456 || out[0].ContextSource != "snapshot" {
		t.Fatalf("снимок искажён: %+v", out[0])
	}
}

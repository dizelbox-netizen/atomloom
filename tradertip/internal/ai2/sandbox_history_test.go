package ai2

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tradertip/internal/candlevolume"
	"tradertip/internal/moex"
)

func TestRestoreSandboxDayKeepsCurrentCandlesAndRecoversOnlyMissingRows(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "FESH.csv")
	current := filepath.Join(t.TempDir(), "FESH.csv")
	day := time.Date(2026, 11, 20, 0, 0, 0, 0, issHistoryZone)
	next := day.AddDate(0, 0, 1)
	morning, evening := day.Add(10*time.Hour), day.Add(19*time.Hour)
	bar := func(at time.Time, close float64) moex.Candle {
		return moex.Candle{Begin: at, Open: 100, Low: 99, High: 105, Close: close, Volume: 200}
	}
	for path, bars := range map[string][]moex.Candle{
		source:  {bar(day.Add(-sandboxM15), 100), bar(morning, 101), bar(evening, 102), bar(evening.Add(sandboxM15), 103), bar(next, 104)},
		current: {bar(evening, 105), bar(evening.Add(sandboxM15), 103), bar(next.Add(sandboxM15), 104)},
	} {
		if err := writeCSVWithPrelude(path, bars, SandboxHistoryPrelude); err != nil {
			t.Fatal(err)
		}
	}
	initial, err := os.ReadFile(current)
	if err != nil {
		t.Fatal(err)
	}
	now := next.Add(time.Hour)
	want := SandboxHistoryRestore{Added: 1, Matched: 1, Conflicts: 1}
	if got, err := RestoreSandboxDay(source, current, day, now, false); err != nil || got != want {
		t.Fatalf("dry run: %+v (%v)", got, err)
	}
	if got, err := os.ReadFile(current); err != nil || !bytes.Equal(got, initial) {
		t.Fatal("dry run wrote the destination", err)
	}
	unlock, err := csvExportLock(filepath.Dir(current))
	if err != nil {
		t.Fatal(err)
	}
	_, busyErr := RestoreSandboxDay(source, current, day, now, true)
	unlock()
	if busyErr == nil {
		t.Fatal("restoration wrote while the exporter held the lock")
	}
	if got, err := RestoreSandboxDay(source, current, day, now, true); err != nil || got != want {
		t.Fatalf("restore: %+v (%v)", got, err)
	}
	bars, err := ReadCSV(current)
	if err != nil || len(bars) != 4 || !bars[0].Begin.Equal(morning) || bars[0].Close != 101 || bars[1].Close != 105 ||
		!bars[3].Begin.Equal(next.Add(sandboxM15)) {
		t.Fatalf("combined candles: %v (%v)", bars, err)
	}
	if got, err := RestoreSandboxDay(source, current, day, now, true); err != nil || got.Added != 0 || got.Conflicts != 1 {
		t.Fatalf("repeat: %+v (%v)", got, err)
	}
	if _, err := RestoreSandboxDay(source, current, next, now, true); err == nil {
		t.Fatal("restored candles for a day still in progress")
	}
}

func TestSandboxHistoryJoinsClosedDaysAndRetainsThePublishedPrefix(t *testing.T) {
	root := t.TempDir()
	archive := filepath.Join(root, "history", "AFLT.csv")
	output := filepath.Join(root, "joined", "AFLT.csv")
	date := time.Date(2026, 11, 20, 0, 0, 0, 0, issHistoryZone)
	yesterday := date.AddDate(0, 0, -1)
	bar := func(at time.Time) moex.Candle {
		return moex.Candle{Begin: at, Open: 100, Low: 99, High: 101, Close: 101, Volume: 200}
	}
	if _, err := publishISSHistoryCSV(archive, []moex.Candle{bar(yesterday.Add(10 * time.Hour))}, yesterday, yesterday); err != nil {
		t.Fatal(err)
	}
	start := date.Add(10 * time.Hour)
	id := strings.Repeat("a", 64)
	batch := candlevolume.Batch{Schema: "sandbox-candle-volume-batch-v1", Environment: "SANDBOX",
		ReceiptID: id, CodeID: id, PolicyID: id}
	add := func(through time.Time, candles ...moex.Candle) {
		t.Helper()
		batch.ObservedAt, batch.Candles = through.Add(time.Minute), candles
		if err := PublishSandboxHistory(archive, output, batch, through, through.Add(2*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	add(start.Add(15*time.Minute), bar(start))
	add(start.Add(30*time.Minute), bar(start.Add(15*time.Minute)))
	next := start.AddDate(0, 0, 1)
	add(next.Add(15*time.Minute), bar(next))
	got, err := ReadCSV(output)
	if err != nil || len(got) != 4 || !got[1].Begin.Equal(start) || !got[2].Begin.Equal(start.Add(15*time.Minute)) || !got[3].Begin.Equal(next) {
		t.Fatal("joined day or retained history missing", got, err)
	}
	if _, err := readCSV(output, true); err == nil {
		t.Fatal("Sandbox research dataset was accepted as the original input")
	}
	before, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		edit  func(*candlevolume.Batch)
		clock time.Time
	}{
		{"stale", func(*candlevolume.Batch) {}, next.Add(46 * time.Minute)},
		{"missing receipt", func(b *candlevolume.Batch) { b.ReceiptID = "" }, next.Add(17 * time.Minute)},
		{"forming candle", func(b *candlevolume.Batch) { b.Candles = []moex.Candle{bar(next.Add(15 * time.Minute))} }, next.Add(17 * time.Minute)},
		{"lot volume", func(b *candlevolume.Batch) { b.Candles[0].VolumeUnit = moex.VolumeLots }, next.Add(17 * time.Minute)},
		{"duplicate", func(b *candlevolume.Batch) { b.Candles = append(b.Candles, b.Candles[0]) }, next.Add(17 * time.Minute)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := batch
			bad.Candles = slices.Clone(batch.Candles)
			tc.edit(&bad)
			if err := PublishSandboxHistory(archive, output, bad, next.Add(15*time.Minute), tc.clock); err == nil {
				t.Fatal("unverified batch was published")
			}
			after, err := os.ReadFile(output)
			if err != nil || !slices.Equal(before, after) {
				t.Fatal("rejected batch changed the published file", err)
			}
		})
	}
	add(next.Add(30*time.Minute), bar(next.Add(15*time.Minute)))
	batch.ObservedAt = next.Add(32 * time.Minute)
	batch.Candles = []moex.Candle{bar(next)}
	if err := PublishSandboxHistory(archive, output, batch, next.Add(15*time.Minute), next.Add(32*time.Minute)); err == nil {
		t.Fatal("older Sandbox batch replaced a newer publication")
	}
}

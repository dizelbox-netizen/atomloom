package ai2

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"tradertip/internal/moex"
)

func TestISSReconciliationUsesTradeMinutesOnlyOnVerifiedDays(t *testing.T) {
	from := time.Date(2026, 11, 17, 0, 0, 0, 0, issHistoryZone)
	through := from.AddDate(0, 0, 2)
	minutes := []moex.Candle{
		{Begin: from.Add(6*time.Hour + 59*time.Minute), Open: 100, High: 102, Low: 100, Close: 102, Volume: 8},
		{Begin: from.Add(7 * time.Hour), Open: 101, High: 101, Low: 99, Close: 99, Volume: 21},
		{Begin: from.Add(7*time.Hour + 11*time.Minute), Open: 100, High: 104, Low: 98, Close: 102, Volume: 12},
		{Begin: through.Add(23*time.Hour + 59*time.Minute), Open: 105, High: 106, Low: 105, Close: 106, Volume: 17},
	}
	daily := []moex.Candle{
		{Begin: from, Open: 100, High: 104, Low: 98, Close: 102, Volume: 41},
		{Begin: through, Open: 105, High: 106, Low: 105, Close: 106, Volume: 17},
	}
	bars, err := reconcileISSDays(minutes, daily, from, through)
	if err != nil || len(bars) != 3 || !bars[0].Begin.Equal(from.Add(6*time.Hour+45*time.Minute)) ||
		!bars[1].Begin.Equal(from.Add(7*time.Hour)) || bars[1].Volume != 33 || bars[1].Open != 101 || bars[1].Close != 102 ||
		!bars[2].Begin.Equal(through.Add(23*time.Hour+45*time.Minute)) {
		t.Fatalf("unexpected sparse aggregation: %+v, %v", bars, err)
	}
	for _, tc := range []struct {
		name    string
		minutes []moex.Candle
		daily   []moex.Candle
	}{
		{"lost trade minute", minutes[1:], daily},
		{"missing daily observation", minutes, daily[:1]},
		{"missing minute day", minutes[:3], daily},
		{"duplicate minute", append([]moex.Candle{minutes[0]}, minutes...), daily},
		{"different daily volume", minutes, []moex.Candle{{Begin: from, Open: 100, High: 104, Low: 98, Close: 102, Volume: 42}, daily[1]}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := reconcileISSDays(tc.minutes, tc.daily, from, through); err == nil || len(got) != 0 {
				t.Fatalf("unverified ticker produced a series: %+v, %v", got, err)
			}
		})
	}
	if err := validateISSHistoryWindow(from, through, through.Add(23*time.Hour)); err == nil {
		t.Fatal("ongoing day admitted to the historical export")
	}
}

func TestISSHistoryPublicationPreservesEarlierArtifact(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "BSPB.csv")
	bar := moex.Candle{Begin: time.Date(2026, 11, 19, 10, 0, 0, 0, issHistoryZone), Open: 100, High: 101, Low: 99, Close: 101, Volume: 100}
	day := issHistoryDay(bar.Begin)
	bars := []moex.Candle{bar}
	id, err := publishISSHistoryCSV(path, bars, day, day)
	if err != nil || id == "" {
		t.Fatal(id, err)
	}
	if idAgain, err := publishISSHistoryCSV(path, bars, day, day); err != nil || idAgain != id {
		t.Fatal("same history must be idempotent", idAgain, err)
	}
	if independent, err := ReadCSV(path); err != nil || len(independent) != 1 || !independent[0].Begin.Equal(bar.Begin) || independent[0].Volume != bar.Volume {
		t.Fatal("reader did not recognize reconciled history", independent, err)
	}
	if _, err := readCSV(path, true); err == nil {
		t.Fatal("reconciled historical input was silently treated as a live series")
	}
	older := bar
	older.Begin = bar.Begin.AddDate(0, 0, -1)
	if _, err := publishISSHistoryCSV(path, []moex.Candle{older, bar}, issHistoryDay(older.Begin), day); err != nil {
		t.Fatal("could not expand the series across adjacent days", err)
	}
	if got, err := ReadCSV(path); err != nil || len(got) != 2 || !got[0].Begin.Equal(older.Begin) {
		t.Fatal("expanded series lost the adjacent day", got, err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	bar.Volume++
	if _, err := publishISSHistoryCSV(path, []moex.Candle{bar}, day, day); err == nil {
		t.Fatal("different CSV silently accepted")
	}
	after, err := os.ReadFile(path)
	if err != nil || !slices.Equal(before, after) {
		t.Fatal("previous dataset changed", err)
	}
}

func TestISSCaptureReplayKeepsVerifiedDaysAroundMissingAndMismatchedDays(t *testing.T) {
	start := time.Date(2026, 11, 10, 0, 0, 0, 0, issHistoryZone)
	bar := func(day, hour, volume int) moex.Candle {
		return moex.Candle{Begin: start.AddDate(0, 0, day).Add(time.Duration(hour) * time.Hour),
			Open: 100, High: 101, Low: 99, Close: 100, Volume: volume}
	}
	minutes := []moex.Candle{bar(-1, 10, 7), bar(0, 10, 10), bar(1, 10, 12), bar(4, 10, 20), bar(5, 10, 25)}
	daily := []moex.Candle{bar(-1, 0, 7), bar(0, 0, 10), bar(1, 0, 13), bar(2, 0, 14), bar(4, 0, 20), bar(5, 0, 25)}
	got, count, refused := reconcileCapturedISSDays(minutes, daily, start, start.AddDate(0, 0, 4))
	if count != 2 || len(got) != 2 || len(refused) != 2 ||
		!got[0].Begin.Equal(minutes[1].Begin) || !got[1].Begin.Equal(minutes[3].Begin) ||
		refused["2026-11-11"] == "" || refused["2026-11-12"] == "" {
		t.Fatalf("reconciled bars or refused dates differ: %+v %d %v", got, count, refused)
	}
}

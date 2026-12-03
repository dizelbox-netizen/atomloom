package aistrat

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestShapeHistoryExcludesFutureAndKeepsWholeBoundaryDate(t *testing.T) {
	for _, scenario := range []string{"future", "boundary"} {
		t.Run(scenario, func(t *testing.T) {
			root, day := t.TempDir(), forecastTrainingDay()
			var want time.Time
			if scenario == "future" {
				for _, offset := range []int{-1, 0, 1} {
					forecastTrainingFile(t, root, day.AddDate(0, 0, offset), "SBER", 5, -1)
				}
				want = day.AddDate(0, 0, -1)
			} else {
				want = day.AddDate(0, 0, -5)
				forecastTrainingFile(t, root, want, "SBER", 5, -1)
			}
			days := collectShapeDays(root, 5, 5, day.Add(12*time.Hour))
			if len(days) != 1 || !days[0].date.Equal(want) {
				t.Fatalf("wrong temporal boundary: series=%d want=%s", len(days), want.Format("2006-01-02"))
			}
		})
	}
}

func TestShapeHistoryRejectsMalformedOHLCDateDuplicateAndOrder(t *testing.T) {
	for _, kind := range []string{"malformed", "nan", "ohlc", "date", "duplicate", "order"} {
		t.Run(kind, func(t *testing.T) {
			root, day := t.TempDir(), forecastTrainingDay().AddDate(0, 0, -1)
			path := forecastTrainingFile(t, root, day, "SBER", 5, -1)
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
			switch kind {
			case "malformed":
				raw = append(raw, []byte("broken\n")...)
			case "nan", "ohlc":
				parts := strings.Split(lines[0], "\t")
				if kind == "nan" {
					parts[4] = "NaN"
				} else {
					parts[2] = "1" // high below the positive open/close
				}
				lines[0] = strings.Join(parts, "\t")
				raw = []byte(strings.Join(lines, "\n") + "\n")
			case "date":
				raw = bytes.ReplaceAll(raw, []byte(day.Format("2006-01-02")), []byte(day.AddDate(0, 0, -1).Format("2006-01-02")))
			case "duplicate":
				raw = append(raw, []byte(lines[len(lines)-1]+"\n")...)
			case "order":
				lines[0], lines[1] = lines[1], lines[0]
				raw = []byte(strings.Join(lines, "\n") + "\n")
			}
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			if got := collectShapeDays(root, 5, 10, forecastTrainingDay()); len(got) != 0 {
				t.Fatalf("invalid %s data accepted into shape history", kind)
			}
		})
	}
}

func TestShapeHistoryDoesNotInventMissingMinute(t *testing.T) {
	root, day := t.TempDir(), forecastTrainingDay().AddDate(0, 0, -1)
	forecastTrainingFile(t, root, day, "SBER", 1, 30*5+4)
	if got := collectShapeDays(root, 5, 10, forecastTrainingDay()); len(got) != 0 {
		t.Fatal("incomplete day was imputed into a full historical shape")
	}
}

func TestShapeHistoryRefreshRejectsCorruptInputAndInvalidatesSnapshot(t *testing.T) {
	cfg := trainingTestConfig(t)
	cfg.Shape.PathEnabled = false
	s := NewAIStrategy(cfg, nil)
	root, day := filepath.Join(cfg.BaseDir(), "raw"), forecastTrainingDay().AddDate(0, 0, -1)
	path := forecastTrainingFile(t, root, day, "SBER", 5, -1)
	raw, _ := os.ReadFile(path)
	if err := os.WriteFile(path, append(raw, []byte("broken\n")...), 0600); err != nil {
		t.Fatal(err)
	}
	s.refreshShapes()
	if s.shape("SBER") != nil {
		t.Fatal("partial shape profile published after malformed history")
	}
	if _, err := s.SnapshotParameters(); err == nil {
		t.Fatal("failed historical refresh was represented as complete captured AI parameters")
	}
}

func TestShapeHistoryRefreshUsesConfiguredNumberOfDates(t *testing.T) {
	cfg := trainingTestConfig(t)
	cfg.Shape.Days, cfg.Shape.MinDays, cfg.Shape.PathEnabled = 3, 2, false
	s := NewAIStrategy(cfg, nil)
	root, today := filepath.Join(cfg.BaseDir(), "raw"), forecastTrainingDay()
	for offset := 1; offset <= 8; offset++ {
		forecastTrainingFile(t, root, today.AddDate(0, 0, -offset), "SBER", 5, -1)
	}
	s.refreshShapes()
	sp := s.shape("SBER")
	if sp == nil || sp.nDays != 3 || !sp.days[0].date.Equal(today.AddDate(0, 0, -3)) {
		t.Fatal("configured three dates became a truncated calendar window")
	}
}

func TestShapeHistoryWalkForwardErrorDoesNotReplaceCalibration(t *testing.T) {
	cfg := trainingTestConfig(t)
	cfg.Shape.Days, cfg.Shape.MinDays, cfg.Shape.PathEnabled = 5, 2, false
	s := NewAIStrategy(cfg, nil)
	before := forecastStoreCommit(t, s, 1)
	root, day := t.TempDir(), forecastTrainingDay()
	for offset := 1; offset <= 12; offset++ {
		path := forecastTrainingFile(t, root, day.AddDate(0, 0, -offset), "SBER", 5, -1)
		if offset == 2 {
			raw, _ := os.ReadFile(path)
			if err := os.WriteFile(path, append(raw, []byte("broken\n")...), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := s.WalkForwardShape(root, 5, 2); err == nil {
		t.Fatal("corrupt shape experiment published a new calibration")
	}
	after, err := readForecastSnapshot(cfg)
	if err != nil || after.id != before.id {
		t.Fatal("failed shape experiment replaced the prior complete parameter set", err)
	}
}

func TestShapeHistoryCloseDecoderRejectsNaNAndInvalidOHLC(t *testing.T) {
	day := forecastTrainingDay()
	r := BarRecord{Ticker: "SBER", Bar: Bar{Time: day.Add(10 * time.Hour), Open: 100, High: 101, Low: 99, Close: 100, Volume: 100}, Ind: make([]float64, indicatorCount())}
	for _, kind := range []string{"nan", "ohlc"} {
		parts := strings.Split(strings.TrimSpace(encodeLine(r)), "\t")
		if kind == "nan" {
			parts[4] = "NaN"
		} else {
			parts[2] = "1"
		}
		if _, _, ok := decodeLineClose(strings.Join(parts, "\t")); ok {
			t.Fatal("close-only parser accepted", kind)
		}
	}
}

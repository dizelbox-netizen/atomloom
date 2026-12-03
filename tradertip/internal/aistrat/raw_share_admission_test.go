package aistrat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRawShareAdmissionTrainingAndReceipts(t *testing.T) {
	day := forecastTrainingDay().AddDate(0, 0, -1)
	row := rawCaptureRows(day, 1, 1)[0]
	line := encodeLine(row)
	for _, kind := range []string{"control", "legacy-raw", "legacy-dense", "fractional", "unitless"} {
		t.Run(kind, func(t *testing.T) {
			raw := line
			switch kind {
			case "legacy-raw":
				raw = strings.Replace(raw, RawOHLCVSchema, "raw_ohlcv_v1", 1)
			case "legacy-dense":
				raw = strings.Split(raw, "\t@raw:")[0] + "\t0\t|\n"
			case "fractional":
				raw = strings.Replace(raw, "\t100\t@raw:", "\t100.5\t@raw:", 1)
			case "unitless":
				raw = strings.Split(raw, "\t@raw:")[0] + "\n"
			}
			root := t.TempDir()
			path := filepath.Join(root, day.Format("2006/01/02"), "SYNTH.txt")
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
				t.Fatal(err)
			}
			_, report, err := readHistoricalDays(root, 1, day, day.AddDate(0, 0, 1))
			if kind == "control" {
				if err != nil || len(report.Files) != 1 || report.Files[0].VolumeUnit != "shares" {
					t.Fatal(report, err)
				}
			} else if err == nil || len(report.Files) != 0 {
				t.Fatal("history admitted unverified units", report, err)
			}
			after, _ := os.ReadFile(path)
			if string(after) != raw {
				t.Fatal("history relabeled source")
			}
		})
	}
}

func TestRawShareAdmissionMixedFileDoesNotLeakVerifiedSubset(t *testing.T) {
	root := t.TempDir()
	day := forecastTrainingDay()
	rows := rawCaptureRows(day, 2, 1)
	raw := encodeLine(rows[0]) + strings.Replace(encodeLine(rows[1]), RawOHLCVSchema, "raw_ohlcv_v1", 1)
	path := filepath.Join(root, day.Format("2006/01/02"), "SYNTH.txt")
	os.MkdirAll(filepath.Dir(path), 0700)
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	r := NewDataRecorder(Config{}, nil)
	r.dir = root
	if out, err := r.getDayData(day); err == nil || out != nil {
		t.Fatal("day reader returned a trusted subset of a mixed file", out, err)
	}
	if out := r.getTickerDayData(day, "SYNTH"); len(out) != 0 {
		t.Fatal("ticker cache returned a trusted subset", out)
	}
	if err := os.WriteFile(path, []byte(encodeLine(rows[0])), 0600); err != nil {
		t.Fatal(err)
	}
	if out := r.getTickerDayData(day, "SYNTH"); len(out) != 1 {
		t.Fatal("cache failed to recover on valid replacement")
	}
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	f.WriteString(strings.Replace(encodeLine(rows[1]), RawOHLCVSchema, "raw_ohlcv_v1", 1))
	f.Close()
	if out := r.getTickerDayData(day, "SYNTH"); len(out) != 0 {
		t.Fatal("invalid appended units retained an earlier accepted prefix")
	}
}

func TestRawShareAdmissionOldDenseSchemaIsNotCurrentFeatureContract(t *testing.T) {
	row := BarRecord{Ticker: "A", Bar: Bar{Time: time.Date(2024, 1, 2, 10, 0, 0, 0, mskZone), Open: 100, High: 101, Low: 99, Close: 100, Volume: 10}, Ind: make([]float64, indicatorCount()), Observation: ObservationContext{Schema: "dense_observation_v2", IntervalMinutes: 1}}
	if _, err := BuildFeaturesChecked(DefaultConfig(), row); err == nil {
		t.Fatal("old unitless feature semantics accepted as current")
	}
}

func TestRawShareAdmissionTrainingSingleRecordFraming(t *testing.T) {
	day := forecastTrainingDay().AddDate(0, 0, -1)
	line := encodeLine(rawCaptureRows(day, 1, 1)[0])
	for _, record := range []string{strings.TrimSuffix(line, "\n"), line, strings.TrimSuffix(line, "\n") + "\r\n"} {
		if _, err := trainingRaw("SYNTH", record, day); err != nil {
			t.Fatal("single line framing changed source contract", err)
		}
	}
	for _, record := range []string{line + "\n", strings.TrimSuffix(line, "\n") + " \n", line + "bad"} {
		if _, err := trainingRaw("SYNTH", record, day); err == nil {
			t.Fatal("metadata whitespace or multiple records silently normalized")
		}
	}
}

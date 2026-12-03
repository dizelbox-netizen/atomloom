package aistrat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func historicalStreamPrior(t *testing.T, cfg Config, bars []Bar, close float64) {
	t.Helper()
	day := forecastDate(bars[0].Time).AddDate(0, 0, -1)
	b := Bar{Time: day.Add(18 * time.Hour), Open: close, High: close + .5, Low: close - .5, Close: close, Volume: 1000, DurationMinutes: 1}
	rows := rawObservations("SBER", []Bar{b})
	path := filepath.Join(cfg.BaseDir(), "raw", day.Format("2006/01/02"), "SBER.txt")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(encodeLine(rows[0])), 0600); err != nil {
		t.Fatal(err)
	}
}

func historicalStreamRows(t *testing.T, s *AIStrategy) []LabeledBar {
	t.Helper()
	rows, err := s.LoadDatasetFromDisk(time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) == 0 {
		t.Fatal("synthetic numerical control contains no labels")
	}
	return rows
}

func TestHistoricalStreamSuppliedSourceDoesNotDependOnUnrelatedRaw(t *testing.T) {
	var controls [][]LabeledBar
	for _, prior := range []float64{0, 80} {
		s, cfg, bars, at := importReceiptFixture(t, 3)
		s.cfg.CatchUpWork.MaxDays = 10
		if prior > 0 {
			historicalStreamPrior(t, cfg, bars, prior)
		}
		out, err := s.BackfillTickerAtContext(context.Background(), "SBER", bars, 1, at)
		if err != nil || out.ReceiptID == "" {
			t.Fatal(out, err)
		}
		controls = append(controls, historicalStreamRows(t, s))
	}
	a, _ := json.Marshal(controls[0])
	b, _ := json.Marshal(controls[1])
	if !bytes.Equal(a, b) {
		t.Fatalf("same supplied observations produced different labels due to unrelated raw: first gap/day=%g/%g versus %g/%g", controls[0][0].GapPct, controls[0][0].RetDayPct, controls[1][0].GapPct, controls[1][0].RetDayPct)
	}
}

func TestHistoricalStreamRestartHasSameLabelsAsSingleInvocation(t *testing.T) {
	var controls [][]LabeledBar
	for _, restart := range []bool{false, true} {
		s, cfg, bars, at := importReceiptFixture(t, 3)
		if !restart {
			cfg.CatchUpWork.MaxDays = 10
			s.cfg.CatchUpWork = cfg.CatchUpWork
		}
		after := ""
		for call := 0; call < 4; call++ {
			out, err := s.BackfillTickerRangeContext(context.Background(), "SBER", bars, 1, at, after)
			if err != nil && !errors.Is(err, ErrWorkBudget) {
				t.Fatal(out, err)
			}
			if out.NextAfterDay <= after {
				t.Fatal("no acknowledged progress", out, err)
			}
			after = out.NextAfterDay
			if err == nil {
				break
			}
			s = NewAIStrategy(cfg, nil)
		}
		controls = append(controls, historicalStreamRows(t, s))
	}
	a, _ := json.Marshal(controls[0])
	b, _ := json.Marshal(controls[1])
	if !bytes.Equal(a, b) {
		for i := range controls[0] {
			if i >= len(controls[1]) || canonicalTrainingRow(controls[0][i]) != canonicalTrainingRow(controls[1][i]) {
				t.Fatalf("restart changed fixed-source row %d: uninterrupted=%d restarted=%d; day/week=%g/%g vs %g/%g", i, len(controls[0]), len(controls[1]), controls[0][i].RetDayPct, controls[0][i].RetWeekPct, controls[1][i].RetDayPct, controls[1][i].RetWeekPct)
			}
		}
		t.Fatal("restart changed label length")
	}
}

func TestHistoricalStreamWholeInputBudgetRefusesWithoutTruncation(t *testing.T) {
	s, _, bars, at := importReceiptFixture(t, 1)
	s.cfg.CatchUpWork.MaxRows = 100
	out, err := s.BackfillTickerAtContext(context.Background(), "SBER", bars, 1, at)
	if !errors.Is(err, ErrWorkBudget) || out.Labeled != 0 || out.Committed || out.ReceiptID != "" || s.DatasetSize() != 0 {
		t.Fatal("partial source became training input", out, err)
	}
}

func TestHistoricalStreamOldSingleDayNumericalControl(t *testing.T) {
	s, _, bars, at := importReceiptFixture(t, 1)
	for i := range bars {
		bars[i].Open = 100
		bars[i].Close = 100
		bars[i].High = 100.01
		bars[i].Low = 99.99
	}
	out, err := s.BackfillTickerAtContext(context.Background(), "SBER", bars, 1, at)
	if err != nil {
		t.Fatal(out, err)
	}
	rows := historicalStreamRows(t, s)
	raw, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	// Compare the preserved old numerical/ordering bytes while accounting only
	// for the explicit transport schema rename; never rewrite stored records.
	currentSchema := []byte(`"schema":"` + DenseFeatureSchema + `"`)
	if bytes.Count(raw, currentSchema) != len(rows) {
		t.Fatal("share schema missing in current control")
	}
	raw = bytes.ReplaceAll(raw, currentSchema, []byte(`"schema":"dense_observation_v2"`))
	t.Logf("HSI1_OLD_SINGLE_DAY rows=%d sha256=%s bytes=%d", len(rows), trainingHash(raw), len(raw))
	if len(rows) != 529 || len(raw) != 960224 || trainingHash(raw) != "1387a14ce67141fdd65219fd7f63f4ca07d97fb768cfc379803732c1a358d05f" {
		t.Fatal("independently pinned pre-change numerical control differs")
	}
}

func TestHistoricalStreamSessionStateIncludesIndicatorWarmup(t *testing.T) {
	s, _, bars, at := importReceiptFixture(t, 1)
	for i := range bars {
		bars[i].Open = 100
		bars[i].Close = 100
		bars[i].High = 100.01
		bars[i].Low = 99.99
	}
	bars[0].High = 110
	bars[0].Low = 99
	out, err := s.BackfillTickerAtContext(context.Background(), "SBER", bars, 1, at)
	if err != nil {
		t.Fatal(out, err)
	}
	rows := historicalStreamRows(t, s)
	for _, row := range rows {
		if math.Abs(row.PosDay-1./11.) > 1e-12 {
			t.Fatalf("indicator warmup discarded the real session extremes: PosDay=%g want=%g", row.PosDay, 1./11.)
		}
	}
	live := s.AnalyzeBars("SBER", bars)
	if len(live) == 0 || math.Abs(live[len(live)-1].PosDay-1./11.) > 1e-12 {
		t.Fatal("ordinary analysis discarded initial session extremes")
	}
}

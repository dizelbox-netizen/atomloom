package aistrat

import (
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func denseRegressionBars() []Bar {
	var bars []Bar
	base := time.Date(2018, 1, 10, 10, 0, 0, 0, time.UTC)
	for i := 0; i < 150; i++ {
		p := 100.123456789 + float64(i)*.0123456789 + math.Sin(float64(i))*.2
		bars = append(bars, Bar{Time: base.Add(time.Duration(i) * time.Minute), Open: p, High: p + .3, Low: p - .3, Close: p + .05, Volume: 1000.123456789 + float64(i)*3.123456789})
	}
	return bars
}

func regressionRecords(t *testing.T) (*AIStrategy, []BarRecord) {
	t.Helper()
	cfg := DefaultConfig()
	cfg.AnalysisIntervalMin = 1
	cfg.Storage.Path = t.TempDir()
	s := NewAIStrategy(cfg, nil)
	recs := s.AnalyzeBars("A", denseRegressionBars())
	if len(recs) < 3 {
		t.Fatal("fixture did not produce dense features")
	}
	return s, recs
}

// Uses only APIs present in source-before so each defect can be reproduced.
func TestCausalFeatureRegressionLabelSelectionCannotChangeFeatures(t *testing.T) {
	s, recs := regressionRecords(t)
	n := len(recs)
	rows := []LabeledBar{{BarRecord: recs[n-3], Target: TargetBuy}, {BarRecord: recs[n-2], Target: TargetHold}, {BarRecord: recs[n-1], Target: TargetSell}}
	full, _ := s.mdl.samplesFor(rows)
	thin, _ := s.mdl.samplesFor([]LabeledBar{rows[0], rows[2]})
	if !reflect.DeepEqual(full[2].x, thin[1].x) {
		t.Fatal("selecting other labels changed the same observation's features")
	}
}

func TestCausalFeatureRegressionPersistenceIsExact(t *testing.T) {
	s, recs := regressionRecords(t)
	n := len(recs)
	decoded, ok := decodeLine("A", encodeLine(recs[n-1]))
	if !ok {
		t.Fatal("cannot decode fixture")
	}
	if !reflect.DeepEqual(BuildFeatures(s.cfg, recs[n-1], &recs[n-2]), BuildFeatures(s.cfg, decoded, &recs[n-2])) {
		t.Fatal("stored features differ from observed features")
	}
}

func TestCausalFeatureRegressionVolumeUsesDensePredecessor(t *testing.T) {
	s, recs := regressionRecords(t)
	n := len(recs)
	x := BuildFeatures(s.cfg, recs[n-1], &recs[n-2])
	offset := indicatorCount() + len(s.cfg.StrategyNames) + 4
	want := recs[n-1].Bar.Volume / recs[n-2].Bar.Volume
	if math.Abs(x[offset]-want) > 1e-12 {
		t.Fatal("volume normalized by a stub instead of the dense predecessor", x[offset], want)
	}
}

func TestCausalFeatureRegressionDatasetRetainsMaturityAndNoBuy(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	s := NewAIStrategy(cfg, nil)
	rec := mkBar(time.Date(2018, 1, 10, 10, 0, 0, 0, time.UTC), 100)
	known := rec.Bar.Time.Add(time.Hour)
	if err := s.anl.AppendToDataset([]LabeledBar{{BarRecord: rec, Target: TargetHold, NoBuy: true, LabelKnownAt: known}}); err != nil {
		t.Fatal(err)
	}
	rows, err := s.LoadDatasetFromDisk(time.Time{})
	if err != nil || len(rows) != 1 {
		t.Fatal("dataset fixture unavailable", err)
	}
	if !rows[0].NoBuy || !rows[0].LabelKnownAt.Equal(known) {
		t.Fatal("disk discarded label availability and NO_BUY provenance")
	}
}

func TestCausalFeatureRegressionSplitPurgesOverlappingTarget(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Model.ValDays = 1
	s := &AIStrategy{cfg: cfg}
	asOf := time.Date(2018, 1, 12, 0, 0, 0, 0, mskZone)
	cut := asOf.AddDate(0, 0, -1)
	row := LabeledBar{BarRecord: mkBar(cut.Add(-time.Minute), 100), Target: TargetBuy, LabelKnownAt: cut.Add(time.Hour)}
	train, val := s.splitVal([]LabeledBar{row}, asOf)
	if len(train) != 0 || len(val) != 0 {
		t.Fatal("training target overlaps the validation interval")
	}
}

func TestCausalFeatureRegressionReplayDoesNotMutateActiveModel(t *testing.T) {
	cfg := DefaultConfig()
	cfg.AnalysisIntervalMin = 1
	cfg.StrategyNames = []string{"custom"}
	cfg.Storage.Path = t.TempDir()
	s := NewAIStrategy(cfg, nil)
	s.mdl.trained = true
	before := s.mdl.strategyNames()
	s.ReplayBars("A", denseRegressionBars())
	if !reflect.DeepEqual(before, s.mdl.strategyNames()) {
		t.Fatal("isolated replay changed active feature order")
	}
}

func TestCausalFeatureRegressionPriorSessionsAreChronological(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	s := NewAIStrategy(cfg, nil)
	day := time.Date(2018, 1, 12, 10, 0, 0, 0, mskZone)
	for back := 1; back <= 2; back++ {
		at := day.AddDate(0, 0, -back)
		dir := filepath.Join(cfg.BaseDir(), "raw", at.Format("2006/01/02"))
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "A.txt"), []byte(encodeLine(mkBar(at, 100))), 0600); err != nil {
			t.Fatal(err)
		}
	}
	bars := s.ctxSessionsRaw("A", day)
	if len(bars) != 2 || !bars[1].Time.After(bars[0].Time) {
		t.Fatal("warmup sessions are joined in reverse chronological order")
	}
}

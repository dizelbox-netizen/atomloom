package aistrat

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func importReceiptFixture(t *testing.T, days int) (*AIStrategy, Config, []Bar, time.Time) {
	t.Helper()
	cfg := trainingTestConfig(t)
	cfg.AnalysisIntervalMin = 1
	cfg.CatchUpWork.MaxDays = 1
	cfg.Model.ValDays = 0
	var bars []Bar
	for d := 0; d < days; d++ {
		for i := 0; i < 600; i++ {
			p := 100 + .02*float64(i) + math.Sin(float64(i))*.2
			at := time.Date(2018, 1, 10+d, 10, 0, 0, 0, mskZone).Add(time.Duration(i) * time.Minute)
			bars = append(bars, Bar{Time: at, Open: p, High: p + .3, Low: p - .3, Close: p + .05, Volume: 1000 + float64(i)})
		}
	}
	return NewAIStrategy(cfg, nil), cfg, bars, bars[len(bars)-1].Time.Add(time.Minute)
}

func TestImportReceiptAcknowledgesExactSourceAndPartitions(t *testing.T) {
	s, cfg, bars, at := importReceiptFixture(t, 3)
	after := ""
	var ids []string
	source, err := BackfillSourceID("SBER", bars, 1, at)
	if err != nil {
		t.Fatal(err)
	}
	for call := 0; call < 3; call++ {
		out, cause := s.BackfillTickerRangeContext(context.Background(), "SBER", bars, 1, at, after)
		if call < 2 && !errors.Is(cause, ErrWorkBudget) || call == 2 && cause != nil {
			t.Fatal(out, cause)
		}
		if out.ReceiptID == "" {
			t.Fatal("no durable import receipt", out)
		}
		v, err := s.VerifyBackfillProgressContext(context.Background(), out.ReceiptID)
		if err != nil || !v.ProgressVerified || v.Progress.SourceID != source || v.Progress.AfterDay != after || v.Progress.NextAfterDay != out.NextAfterDay || v.Progress.RemainingDays != out.RemainingDays || v.InvocationCompleted != (call == 2) || v.OriginalSuccessInferred || v.ExecutionAuthorized {
			t.Fatal(v, err)
		}
		ids = append(ids, out.ReceiptID)
		after = out.NextAfterDay
	}
	for _, id := range ids {
		if _, err := s.VerifyBackfillProgressContext(context.Background(), id); err != nil {
			t.Fatal("later day invalidated earlier partition", err)
		}
	}
	restarted := NewAIStrategy(cfg, nil)
	view := catchUpView(t, cfg)
	if _, err := restarted.ReloadResearchTrainingContext(context.Background(), view.id); err != nil {
		t.Fatal(err)
	}
	rows, err := restarted.LoadDatasetFromDisk(time.Time{})
	if err != nil || restarted.DatasetSize() != len(rows) {
		t.Fatal("full snapshot not loaded", err)
	}
	terminal := maintenanceTerminal(t, cfg)
	if terminal.last.End.WorkerMode != "research_reload" || terminal.last.End.ModelTrained || terminal.last.End.Published {
		t.Fatal("reload became training", terminal.last.End)
	}
	fit, err := restarted.RetrainImportedStoreContext(context.Background(), view.id, at, []string{"SBER"})
	if err != nil || !fit.Published || fit.Train == 0 {
		t.Fatal(fit, err)
	}
}

func TestImportReceiptRefusesChangedRawConfigAndMissingCopy(t *testing.T) {
	for _, kind := range []string{"raw", "config", "copy", "receipt", "labels"} {
		t.Run(kind, func(t *testing.T) {
			s, cfg, bars, at := importReceiptFixture(t, 1)
			if kind == "labels" {
				row := trainingTestRow(0)
				row.Bar.Time = bars[0].Time.Add(-time.Hour)
				row.LabelKnownAt = bars[0].Time
				if err := datasetFixtureAppend(cfg, []LabeledBar{row}); err != nil {
					t.Fatal(err)
				}
			}
			out, err := s.BackfillTickerAtContext(context.Background(), "SBER", bars, 1, at)
			if err != nil {
				t.Fatal(err)
			}
			v, err := s.VerifyBackfillProgressContext(context.Background(), out.ReceiptID)
			if err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "raw":
				for key := range v.Progress.RawOutputs {
					if err := os.WriteFile(filepath.Join(cfg.BaseDir(), filepath.FromSlash(key)), []byte("changed"), 0600); err != nil {
						t.Fatal(err)
					}
				}
			case "config":
				s.cfg.Model.DecisionThreshold += .01
			case "copy":
				if err := os.Remove(researchInputObject(cfg, out.ReceiptID)); err != nil {
					t.Fatal(err)
				}
			case "receipt":
				if err := os.WriteFile(filepath.Join(cfg.BaseDir(), "models", "research-snapshots", out.ReceiptID+".json"), []byte("{}"), 0600); err != nil {
					t.Fatal(err)
				}
			case "labels":
				if _, err := NewDayAnalyzer(cfg, nil, nil).WriteAllToDatasetContext(context.Background(), nil); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := s.VerifyBackfillProgressContext(context.Background(), out.ReceiptID); err == nil {
				t.Fatal("changed receipt/output accepted", kind)
			}
		})
	}
}

func TestImportReceiptMetadataCompletionAfterCommittedLastDay(t *testing.T) {
	s, _, bars, at := importReceiptFixture(t, 1)
	out, err := s.BackfillTickerAtContext(context.Background(), "SBER", bars, 1, at)
	if err != nil {
		t.Fatal(err)
	}
	next, err := s.BackfillTickerRangeContext(context.Background(), "SBER", bars, 1, at, out.NextAfterDay)
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.VerifyBackfillProgressContext(context.Background(), next.ReceiptID)
	if err != nil || !v.InvocationCompleted || v.Progress.RemainingDays != 0 || len(v.Progress.RawOutputs) != 0 || next.Labeled != 0 {
		t.Fatal(v, err)
	}
}

func TestResearchReloadNeverColdFitsOrChangesSelectedGeneration(t *testing.T) {
	s := statusTestModel(t)
	cfg := s.cfg
	selected := sandboxTestBind(t, s)
	version := catchUpView(t, cfg).id
	selection := retirementFiles(t, filepath.Join(cfg.BaseDir(), "model-admissions"))
	if _, err := s.ReloadResearchTrainingContext(context.Background(), version); err != nil {
		t.Fatal(err)
	}
	if status := s.SandboxAdmissionStatus(); status.CandidateID != selected.CandidateID || status.State != "bound_for_sandbox_observation" {
		t.Fatal(status)
	}
	if len(selection) == 0 || !reflect.DeepEqual(retirementFiles(t, filepath.Join(cfg.BaseDir(), "model-admissions")), selection) {
		t.Fatal("selection control lost")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.ReloadResearchTrainingContext(ctx, version); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := s.ReloadResearchTrainingContext(context.Background(), "../invalid"); err == nil {
		t.Fatal("invalid version accepted")
	}
}

func TestImportedTrainingUsesFixedAsOfUniverseAndVersion(t *testing.T) {
	cfg := trainingTestConfig(t)
	cfg.Model.ValDays = 0
	rows := []LabeledBar{trainingTestRow(0), trainingTestRow(1), trainingTestRow(2), trainingTestRow(3)}
	asOf := rows[0].Bar.Time.Add(3 * time.Hour)
	rows[2].LabelKnownAt = asOf.Add(time.Hour)
	rows[3].Ticker = "GAZP"
	if err := datasetFixtureAppend(cfg, rows); err != nil {
		t.Fatal(err)
	}
	s := NewAIStrategy(cfg, nil)
	version := catchUpView(t, cfg).id
	if _, err := s.ReloadResearchTrainingContext(context.Background(), version); err != nil {
		t.Fatal(err)
	}
	out, err := s.RetrainImportedStoreContext(context.Background(), version, asOf, []string{"SBER"})
	if err != nil || !out.Published || out.Train != 2 || s.DatasetSize() != 2 {
		t.Fatal("future labels/unrequested ticker entered fit", out, err)
	}
	all, err := s.LoadDatasetFromDisk(time.Time{})
	if err != nil || len(all) != 4 {
		t.Fatal("selection deleted historical rows", len(all), err)
	}
	current := catchUpView(t, cfg).id
	if _, err := s.ReloadResearchTrainingContext(context.Background(), current); err != nil {
		t.Fatal(err)
	}
	if err := datasetFixtureAppend(cfg, []LabeledBar{trainingTestRow(4)}); err != nil {
		t.Fatal(err)
	}
	if out, err := s.RetrainImportedStoreContext(context.Background(), current, asOf, []string{"SBER"}); err == nil || out.Published {
		t.Fatal("stale imported version accepted", out, err)
	}
}

package aistrat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Calendar coverage is a software boundary, not a market-data or capacity claim.
// Ten old synthetic sessions plus the four reference days must all survive;
// only the configured recent fitting window is materialized for model training.
func TestLabelingWorkerStagingRetainsSparseElevenYearCatalog(t *testing.T) {
	s, cfg := labelingWorkerFixture(t)
	rawGolden, err := os.ReadFile("testdata/lwb1-calendar-golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var golden struct {
		Schema                                                   string
		Days, Points, Train, Val, FittingDays, RetrainWindowDays int
		DatasetSHA256                                            string
	}
	if err := json.Unmarshal(rawGolden, &golden); err != nil || golden.Schema != "lwb1-calendar-old-control-v1" || golden.RetrainWindowDays != cfg.Model.RetrainWindowDays {
		t.Fatal("independent old control/config unavailable", err)
	}
	root := filepath.Join(cfg.BaseDir(), "raw")
	fixture, err := os.ReadFile(filepath.Join(root, "2026/10/03/SBER.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for year := 2016; year <= 2025; year++ {
		folder := filepath.Join(root, fmt.Sprintf("%04d/10/03", year))
		if err := os.MkdirAll(folder, 0700); err != nil {
			t.Fatal(err)
		}
		raw := strings.ReplaceAll(string(fixture), "2026-10-03", fmt.Sprintf("%04d-10-03", year))
		if err := os.WriteFile(filepath.Join(folder, "SBER.txt"), []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
	}
	before := catchUpView(t, cfg).id
	first, err := s.LabelAllAndRetrainContext(context.Background())
	if !errors.Is(err, ErrWorkBudget) || first.Days != 14 || first.ProcessedDays != 7 || first.RemainingDays != 7 || first.DatasetUpdated || catchUpView(t, cfg).id != before {
		t.Fatal("first bounded history batch", first, err)
	}
	s = NewAIStrategy(cfg, nil)
	result, err := s.LabelAllAndRetrainContext(context.Background())
	if err != nil || !result.Resumed || !result.DatasetUpdated || !result.ModelUpdated || result.Days != 14 || result.ProcessedDays != 14 || result.RemainingDays != 0 || result.Train != golden.Train || result.Val != golden.Val || result.Points != golden.Points {
		t.Fatal("second bounded history batch", result, err)
	}
	rows, err := s.LoadDatasetFromDisk(time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	years := map[int]bool{}
	for _, row := range rows {
		years[row.Bar.Time.Year()] = true
	}
	if len(years) != 11 || !years[2016] || !years[2026] || len(rows) != golden.Points {
		t.Fatal("old history discarded", len(rows), years)
	}
	persisted, _ := json.Marshal(rows)
	if labelingContextControlHash(t, persisted, "calendar") != golden.DatasetSHA256 {
		t.Fatal("calendar labels diverged from unchanged old code", trainingHash(persisted))
	}
	raw, err := trainingBlobContext(context.Background(), cfg, result.StageID)
	if err != nil {
		t.Fatal(err)
	}
	var stage fullRelabelStage
	if err := json.Unmarshal(raw, &stage); err != nil || len(stage.FitRows) != golden.FittingDays {
		t.Fatal("fitting window expanded to full history", len(stage.FitRows), err)
	}
	if stage.Schema != fullRelabelMonthlyStage || stage.Catalog != nil || !trainingDigest(stage.CatalogID) || stage.Inputs != nil || stage.Files != nil {
		t.Fatal("stage must reference its immutable catalog without copying it")
	}
	firstStage, err := loadRelabelStageContext(context.Background(), cfg, first.StageID)
	if err != nil || firstStage.CatalogID != stage.CatalogID || len(firstStage.Catalog) != golden.Days {
		t.Fatal("catalog reference changed across the restart", err)
	}
	cutoff := time.Date(2026, 10, 18, 0, 0, 0, 0, mskZone).AddDate(0, 0, -cfg.Model.RetrainWindowDays)
	for day := range stage.FitRows {
		date, err := time.ParseInLocation("2006-01-02", day, mskZone)
		if err != nil || date.Before(cutoff) {
			t.Fatal("rows outside the configured fitting window loaded", day, err)
		}
	}
	fit := s.mdl.fit
	historical := "raw/2016/10/03/SBER.txt"
	month, err := newRelabelHistory(cfg, &stage).readMonth(context.Background(), "2016/10")
	if err != nil || !trainingDigest(month.Inputs[historical]) || fit == nil || fit.validate() != nil {
		t.Fatal("missing historical or model provenance")
	}
	if _, exists := fit.RawInputs[historical]; exists || !trainingDigest(fit.RawInputs["raw/2026/10/03/SBER.txt"]) {
		t.Fatal("model provenance differs from its fitting window")
	}
	if end := workerView(t, cfg).last.End; fit.RawInputsSHA256 != end.After.ClassifierRaw {
		t.Fatal("model receipt differs from the publication journal")
	}
	t.Logf("synthetic calendar boundary: days=%d calendarYears=%d persistedRows=%d fittingDays=%d train=%d val=%d", result.Days, len(years), len(rows), len(stage.FitRows), result.Train, result.Val)
}

func TestLabelingWorkerStagingProcessHelper(t *testing.T) {
	path := os.Getenv("TRADERTIP_LABELING_CRASH_CONFIG")
	if path == "" {
		t.Skip("actual isolated process helper")
	}
	raw, err := os.ReadFile(path)
	var cfg Config
	if err != nil || json.Unmarshal(raw, &cfg) != nil {
		t.Fatal(err)
	}
	s := NewAIStrategy(cfg, func(line string) {
		if strings.Contains(line, "full relabel staged day") {
			os.Exit(73)
		}
	})
	_, _ = s.LabelAllAndRetrainContext(context.Background())
	t.Fatal("durable staging process-death boundary not reached")
}

func TestLabelingWorkerStagingProcessDeathNeedsReviewThenResumes(t *testing.T) {
	_, cfg := labelingWorkerFixture(t)
	cfg.CatchUpWork.MaxDays = 1
	before := catchUpView(t, cfg).id
	path := filepath.Join(t.TempDir(), "config.json")
	raw, _ := json.Marshal(cfg)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestLabelingWorkerStagingProcessHelper$", "-test.count=1")
	cmd.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin", "TMPDIR=/private/tmp", "TRADERTIP_LABELING_CRASH_CONFIG=" + path}
	output, err := cmd.CombinedOutput()
	var exited *exec.ExitError
	if !errors.As(err, &exited) || exited.ExitCode() != 73 {
		t.Fatalf("actual process did not reach staging ack: %v %s", err, output)
	}
	s := NewAIStrategy(cfg, nil)
	refused, err := s.LabelAllAndRetrainContext(context.Background())
	if !errors.Is(err, ErrDailyResearchReview) || refused.ModelUpdated || refused.DatasetUpdated || catchUpView(t, cfg).id != before {
		t.Fatal("process death bypassed journal review", refused, err)
	}
	proposal := mustResearchReview(t, s)
	if proposal.Evidence.CheckpointSealed {
		t.Fatal("process death fabricated terminal checkpoint")
	}
	if _, err := s.AbandonResearchReviewContext(context.Background(), proposal.ID, "explicit synthetic full relabel process-death review"); err != nil {
		t.Fatal(err)
	}
	for completed := 2; completed <= 4; completed++ {
		s = NewAIStrategy(cfg, nil)
		result, err := s.LabelAllAndRetrainContext(context.Background())
		if !result.Resumed || result.ProcessedDays != completed {
			t.Fatal("review lost staged prefix", result, err)
		}
		if completed < 4 {
			if !errors.Is(err, ErrWorkBudget) || result.DatasetUpdated || catchUpView(t, cfg).id != before {
				t.Fatal(result, err)
			}
		} else if err != nil || !result.WorkflowComplete || !result.ModelUpdated || result.Points != 168 {
			t.Fatal(result, err)
		}
	}
}

func TestLabelingWorkerStagingKeepsFrozenSandboxGeneration(t *testing.T) {
	s, _ := labelingWorkerFixture(t)
	s.cfg.Model.ValDays = 0
	s.dataset = []LabeledBar{trainingTestRow(0), trainingTestRow(1)}
	trained, err := s.TrainBackfillContext(context.Background())
	if err != nil || !trained.Published {
		t.Fatal("selection fixture", trained, err)
	}
	selected := sandboxTestBind(t, s)
	s.cfg.CatchUpWork.MaxDays = 1
	for i := 0; i < 4; i++ {
		result, err := s.LabelAllAndRetrainContext(context.Background())
		if i < 3 && !errors.Is(err, ErrWorkBudget) || i == 3 && (err != nil || !result.ModelUpdated) {
			t.Fatal(i, result, err)
		}
		status := s.SandboxAdmissionStatus()
		if status.CandidateID != selected.CandidateID || status.State != "bound_for_sandbox_observation" {
			t.Fatal("research changed selected generation", status)
		}
	}
}

func TestLabelingWorkerStagingDatasetOnlyCommitCanStartNewResearch(t *testing.T) {
	s, _ := labelingWorkerFixture(t)
	s.cfg.Model.ValDays = 30
	for i := 0; i < 2; i++ {
		result, err := s.LabelAllAndRetrainContext(context.Background())
		if err != nil || !result.WorkflowComplete || !result.DatasetUpdated || result.ModelUpdated || result.Train != 0 || result.Resumed {
			t.Fatal("dataset-only completion blocked/mislabeled new research", i, result, err)
		}
	}
}

func TestLabelingWorkerStagingResumesFullArchiveAcrossRestart(t *testing.T) {
	s, cfg := labelingWorkerFixture(t)
	cfg.CatchUpWork.MaxDays = 1
	before := catchUpView(t, cfg).id
	previousStage := ""
	for i := 0; i < 4; i++ {
		s = NewAIStrategy(cfg, nil) // metadata-only process reconstruction, no weights fabricated
		result, err := s.LabelAllAndRetrainContext(context.Background())
		if result.ProcessedDays != i+1 || result.RemainingDays != 3-i || result.Days != 4 || !result.StagingSaved || !trainingDigest(result.StageID) || result.StageID == previousStage || result.Resumed != (i > 0) {
			t.Fatal("cursor did not advance", i, result, err)
		}
		previousStage = result.StageID
		if i < 3 {
			if !errors.Is(err, ErrWorkBudget) || !result.ResourceDeferred || result.ModelUpdated || result.DatasetUpdated || result.WorkflowComplete || catchUpView(t, cfg).id != before {
				t.Fatal("partial rebuild published or was lost", i, result, err)
			}
		} else {
			if err != nil || !result.ModelUpdated || !result.DatasetUpdated || !result.WorkflowComplete || result.Points != 168 || result.Train != 47 || result.Val != 121 || catchUpView(t, cfg).id == before {
				t.Fatal("final full commit", result, err)
			}
			rows, err := s.LoadDatasetFromDisk(time.Time{})
			if err != nil {
				t.Fatal(err)
			}
			raw, _ := json.Marshal(rows)
			if labelingContextControlHash(t, raw, "base") != "2bdd228aeb27067198d13510ff82a27aa6b8a35d4b3ff6949b380e08dc042f25" {
				t.Fatal("resume changed original full-history labels")
			}
		}
		view := workerView(t, cfg)
		if view.last.End.RelabelStageID != result.StageID || view.last.End.RelabelCompletedDays != i+1 || view.last.End.RelabelTotalDays != 4 {
			t.Fatal("journal lost saved progress", view.last.End)
		}
		receipt, err := readResearchReceipt(context.Background(), cfg, view.last.End.InputsSHA256)
		if err != nil {
			t.Fatal(err)
		}
		rawRootReads := 0
		for _, entry := range receipt.Entries {
			if entry.Path == "raw" && entry.Kind == "directory" {
				for _, version := range entry.Versions {
					rawRootReads += version.Reads
				}
			}
		}
		wantRootReads := 0
		if i == 0 || i == 3 {
			wantRootReads = 1
		}
		if rawRootReads != wantRootReads {
			t.Fatalf("attempt %d scanned raw root %d times, expected %d", i+1, rawRootReads, wantRootReads)
		}
	}
}

func TestLabelingWorkerStagingCancellationKeepsAcknowledgedDay(t *testing.T) {
	s, cfg := labelingWorkerFixture(t)
	before := catchUpView(t, cfg).id
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.log = func(line string) {
		if strings.Contains(line, "full relabel staged day") {
			cancel()
		}
	}
	first, err := s.LabelAllAndRetrainContext(ctx)
	if !errors.Is(err, context.Canceled) || first.ProcessedDays != 1 || !first.StagingSaved || first.ModelUpdated || first.DatasetUpdated || catchUpView(t, cfg).id != before {
		t.Fatal(first, err)
	}
	s = NewAIStrategy(cfg, nil)
	result, err := s.LabelAllAndRetrainContext(context.Background())
	if err != nil || !result.Resumed || !result.WorkflowComplete || !result.ModelUpdated || result.ProcessedDays != 4 || result.Points != 168 {
		t.Fatal("restart repeated/lost acknowledged prefix", result, err)
	}
}

func TestLabelingWorkerStagingRefusesNewWarmupDay(t *testing.T) {
	_, cfg := labelingWorkerFixture(t)
	cfg.CatchUpWork.MaxDays = 2
	before := catchUpView(t, cfg).id
	first, err := NewAIStrategy(cfg, nil).LabelAllAndRetrainContext(context.Background())
	if !errors.Is(err, ErrWorkBudget) || first.ProcessedDays != 2 || !first.StagingSaved {
		t.Fatal("expected the two SBER days to be staged", first, err)
	}
	root := filepath.Join(cfg.BaseDir(), "raw")
	from, err := os.ReadFile(filepath.Join(root, "2026/10/17/GAZP.txt"))
	if err != nil {
		t.Fatal(err)
	}
	unlisted := filepath.Join(root, "2026/10/16")
	if err := os.MkdirAll(unlisted, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(unlisted, "GAZP.txt"), []byte(strings.ReplaceAll(string(from), "2026-10-17", "2026-10-16")), 0600); err != nil {
		t.Fatal(err)
	}
	result, err := NewAIStrategy(cfg, nil).LabelAllAndRetrainContext(context.Background())
	if err == nil || !strings.Contains(err.Error(), "source differs from raw catalog") || !result.Resumed ||
		result.ProcessedFiles != first.ProcessedFiles || result.DatasetUpdated || catchUpView(t, cfg).id != before {
		t.Fatal("resume accepted a warmup file absent from the frozen inventory", result, err)
	}
}

func TestLabelingWorkerStagingRejectsChangedSourcesConfigAndBaseline(t *testing.T) {
	for _, fault := range []string{"raw", "current_day", "config", "baseline", "missing_head", "corrupt_stage", "corrupt_catalog", "corrupt_history", "forged_cursor"} {
		t.Run(fault, func(t *testing.T) {
			s, cfg := labelingWorkerFixture(t)
			cfg.CatchUpWork.MaxDays = 1
			s = NewAIStrategy(cfg, nil)
			first, err := s.LabelAllAndRetrainContext(context.Background())
			if !errors.Is(err, ErrWorkBudget) || !first.StagingSaved {
				t.Fatal(first, err)
			}
			before := catchUpView(t, cfg).id
			path := filepath.Join(relabelStageRoot(cfg), "current.json")
			prior, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			switch fault {
			case "raw":
				path := filepath.Join(cfg.BaseDir(), "raw/2026/10/03/SBER.txt")
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, append(raw, '\n'), 0600); err != nil {
					t.Fatal(err)
				}
			case "current_day":
				path := filepath.Join(cfg.BaseDir(), "raw/2026/10/04/GAZP.txt")
				if err := os.WriteFile(path, nil, 0600); err != nil {
					t.Fatal(err)
				}
			case "config":
				cfg.Labeling.LookaheadBars++
			case "baseline":
				if err := NewDayAnalyzer(cfg, nil, nil).AppendToDataset([]LabeledBar{trainingTestRow(1)}); err != nil {
					t.Fatal(err)
				}
				before = catchUpView(t, cfg).id
			case "missing_head":
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			case "corrupt_stage":
				if err := os.WriteFile(trainingObject(cfg, first.StageID), []byte("corrupt stage"), 0600); err != nil {
					t.Fatal(err)
				}
			case "corrupt_catalog":
				stage, err := loadRelabelStageContext(context.Background(), cfg, first.StageID)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(trainingObject(cfg, stage.CatalogID), []byte("{}"), 0600); err != nil {
					t.Fatal(err)
				}
			case "corrupt_history":
				stage, err := loadRelabelStageContext(context.Background(), cfg, first.StageID)
				if err != nil {
					t.Fatal(err)
				}
				id := stage.History["2026/10"]
				if !trainingDigest(id) {
					t.Fatal("missing staged month", stage.History)
				}
				if err := os.WriteFile(trainingObject(cfg, id), []byte("{}"), 0600); err != nil {
					t.Fatal(err)
				}
			case "forged_cursor":
				raw, err := os.ReadFile(trainingObject(cfg, first.StageID))
				if err != nil {
					t.Fatal(err)
				}
				var stage fullRelabelStage
				if err := json.Unmarshal(raw, &stage); err != nil {
					t.Fatal(err)
				}
				stage.Done = len(stage.Days)
				raw, _ = json.Marshal(stage)
				id, err := putTrainingBlobContext(context.Background(), cfg, raw)
				if err != nil {
					t.Fatal(err)
				}
				var head relabelStageHead
				if err := json.Unmarshal(prior, &head); err != nil {
					t.Fatal(err)
				}
				head.Stage = id
				raw, _ = json.Marshal(head)
				if err := os.WriteFile(path, raw, 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(relabelIndexPath(relabelStageRoot(cfg), head), raw, 0600); err != nil {
					t.Fatal(err)
				}
			}
			s = NewAIStrategy(cfg, nil)
			result, err := s.LabelAllAndRetrainContext(context.Background())
			if err == nil || result.DatasetUpdated || result.ModelUpdated || catchUpView(t, cfg).id != before {
				t.Fatal("changed/forged stage was reused", fault, result, err)
			}
			if fault == "raw" || fault == "current_day" || fault == "config" || fault == "baseline" || fault == "corrupt_catalog" || fault == "corrupt_history" {
				after, err := os.ReadFile(path)
				if err != nil || string(after) != string(prior) {
					t.Fatal("refusal destroyed previous cursor", err)
				}
			}
		})
	}
}

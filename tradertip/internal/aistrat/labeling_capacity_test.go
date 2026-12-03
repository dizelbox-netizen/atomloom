package aistrat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLabelingHistoryArchiveCapacity(t *testing.T) {
	ctx := context.Background()
	cfg := trainingTestConfig(t)
	digest := trainingHash([]byte("synthetic historical input"))
	label, err := putTrainingBlobContext(ctx, cfg, []byte("synthetic label reference"))
	if err != nil {
		t.Fatal(err)
	}
	stage := &fullRelabelStage{
		Schema: fullRelabelMonthlyStage, IntentVersion: 1, Storage: rawStorageID(cfg), Base: digest, Config: digest, Binary: digest,
		AsOf: time.Date(2026, 11, 11, 23, 0, 0, 0, mskZone), Catalog: map[string][]string{},
		FitRows: map[string]string{}, History: map[string]string{},
	}
	history := newRelabelHistory(cfg, stage)
	const days, count = 2053, 112
	names := make([]string, count)
	for i := range names {
		names[i] = fmt.Sprintf("SHARE%03d.txt", i)
	}
	start := time.Date(2016, 11, 18, 0, 0, 0, 0, mskZone)
	end := time.Date(2026, 11, 11, 0, 0, 0, 0, mskZone)
	span := int(end.Sub(start) / (24 * time.Hour))
	for i := 0; i < days; i++ {
		day := start.AddDate(0, 0, i*span/(days-1))
		key, month := day.Format(time.DateOnly), day.Format("2006/01")
		stage.Days = append(stage.Days, key)
		stage.Catalog[key] = names
		part, err := history.loadMonth(ctx, month)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range names {
			file := day.Format("2006/01/02/") + name
			part.Files[file] = label
			part.Inputs["raw/"+file] = digest
		}
		history.dirty[month] = true
	}
	if err := history.flush(ctx); err != nil {
		t.Fatal(err)
	}
	stage.Done, stage.Points = days, days*count
	catalog, err := json.Marshal(stage.Catalog)
	if err != nil {
		t.Fatal(err)
	}
	stage.CatalogID, err = putTrainingBlobContext(ctx, cfg, catalog)
	if err != nil {
		t.Fatal(err)
	}
	stage.Catalog = nil
	raw, err := json.Marshal(stage)
	if err != nil {
		t.Fatal(err)
	}
	id, err := putTrainingBlobContext(ctx, cfg, raw)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := loadRelabelStageContext(ctx, cfg, id)
	if err != nil {
		t.Fatal(err)
	}
	history = newRelabelHistory(cfg, reopened)
	last := end.Format("2006/01/02")
	files, allInputs, err := history.collect(ctx, "")
	if err != nil || len(files) != days*count || len(allInputs) != days*count {
		t.Fatal("month indexes lost archive coverage", len(files), len(allInputs), err)
	}
	if _, recent, err := history.collect(ctx, last); err != nil || len(recent) != count {
		t.Fatal("month indexes expanded fitting scope", len(recent), err)
	}
	old := "raw/2016/11/18/" + names[0]
	oldMonth, err := history.readMonth(ctx, "2016/11")
	if err != nil || oldMonth.Inputs[old] != digest {
		t.Fatal("old raw receipt lost after restart", err)
	}
	changed := filepath.Join(cfg.BaseDir(), "raw", filepath.FromSlash(last), names[0])
	prior := reopened.History[last[:len("2006/01")]]
	if err := history.recordInputs(ctx, map[string]string{changed: ""}); err == nil || len(history.dirty) != 0 {
		t.Fatal("reopened month accepted a change from present raw bytes to absence")
	}
	if prior != reopened.History[last[:len("2006/01")]] {
		t.Fatal("rejected version changed the committed month reference")
	}
	if err := os.WriteFile(trainingObject(cfg, reopened.History["2016/11"]), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if files, inputs, err := history.collect(ctx, last); err == nil || files != nil || inputs != nil {
		t.Fatal("dataset assembly ignored a damaged historical partition")
	}
	t.Logf("label references=%d raw references=%d months=%d stage bytes=%d", len(files), len(allInputs), len(reopened.History), len(raw))
}

func TestLabelingCapacityTickerCheckpointBeforeWholeDay(t *testing.T) {
	s, cfg := labelingWorkerFixture(t)
	root := filepath.Join(cfg.BaseDir(), "raw/2026/10/03")
	raw, err := os.ReadFile(filepath.Join(root, "SBER.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "GAZP.txt"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	before := catchUpView(t, cfg).id
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.log = func(line string) {
		if strings.Contains(line, "full relabel staged ticker") {
			cancel()
		}
	}
	first, err := s.LabelAllAndRetrainContext(ctx)
	if !errors.Is(err, context.Canceled) || !first.StagingSaved || first.ProcessedDays != 0 || first.ProcessedFiles != 1 || first.TotalFiles != 7 || first.DatasetUpdated || catchUpView(t, cfg).id != before {
		t.Fatal("partial day was not durably saved", first, err)
	}
	view := workerView(t, cfg)
	if view.last.End.RelabelCompletedDays != 0 || view.last.End.RelabelCompletedFiles != 1 || view.last.End.RelabelTotalFiles != 7 {
		t.Fatal("journal concealed intra-day progress", view.last.End)
	}
	s = NewAIStrategy(cfg, nil)
	result, err := s.LabelAllAndRetrainContext(context.Background())
	if err != nil || !result.Resumed || !result.DatasetUpdated || result.ProcessedFiles != 7 || result.ProcessedDays != 4 {
		t.Fatal("partial day restart failed", result, err)
	}
}

func TestLabelingCapacityFinalizationScansRawCatalogOnce(t *testing.T) {
	s, cfg := labelingWorkerFixture(t)
	before := catchUpView(t, cfg).id
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.log = func(line string) {
		if strings.Contains(line, "full relabel staged day 2026-10-18") {
			cancel()
		}
	}
	staged, err := s.LabelAllAndRetrainContext(ctx)
	if !errors.Is(err, context.Canceled) || staged.ProcessedDays != staged.Days || staged.Days != 4 || staged.DatasetUpdated || catchUpView(t, cfg).id != before {
		t.Fatal("could not isolate finalization from labeling", staged, err)
	}
	finished, err := NewAIStrategy(cfg, nil).LabelAllAndRetrainContext(context.Background())
	if err != nil || !finished.Resumed || !finished.DatasetUpdated || !finished.ModelUpdated || finished.Points != 168 {
		t.Fatal("finalization could not use the existing labels", finished, err)
	}
	receipt, err := readResearchReceipt(context.Background(), cfg, workerView(t, cfg).last.End.InputsSHA256)
	if err != nil {
		t.Fatal(err)
	}
	reads := 0
	for _, entry := range receipt.Entries {
		if entry.Path == "raw" && entry.Kind == "directory" {
			for _, version := range entry.Versions {
				reads += version.Reads
			}
		}
	}
	if reads != 1 {
		t.Fatalf("finalization requires exactly one independent raw catalog scan, got %d", reads)
	}
}

func TestLabelingCapacitySmallBudgetKeepsNextInvocationVerifiable(t *testing.T) {
	_, cfg := labelingWorkerFixture(t)
	cfg.CatchUpWork.MaxInputFiles = 400
	initial := catchUpView(t, cfg).id
	lastFiles, stalls := 0, 0
	complete := false
	for call := 0; call < 10; call++ {
		s := NewAIStrategy(cfg, nil)
		result, err := s.LabelAllAndRetrainContext(context.Background())
		if result.Usage.Files > 400 || result.ProcessedFiles < lastFiles {
			t.Fatal("budget reset or cursor rollback", call, result, err)
		}
		if err == nil && result.WorkflowComplete {
			if !result.DatasetUpdated || !result.ModelUpdated || result.ProcessedFiles != 6 || result.Points != 168 {
				t.Fatal(result)
			}
			rows, err := s.LoadDatasetFromDisk(time.Time{})
			if err != nil {
				t.Fatal(err)
			}
			raw, _ := json.Marshal(rows)
			if labelingContextControlHash(t, raw, "base") != "2bdd228aeb27067198d13510ff82a27aa6b8a35d4b3ff6949b380e08dc042f25" {
				t.Fatal("small budget changed full data")
			}
			complete = true
			break
		}
		if !errors.Is(err, ErrWorkBudget) || result.DatasetUpdated || catchUpView(t, cfg).id != initial {
			t.Fatal("partial publication or wrong refusal", call, result, err)
		}
		if result.ProcessedFiles == lastFiles {
			stalls++
		} else {
			stalls = 0
		}
		if stalls >= 2 {
			t.Fatal("repeated invocation cannot make progress", call, result, err)
		}
		lastFiles = result.ProcessedFiles
	}
	if !complete {
		t.Fatal("registered ten-call budget exhausted without completion")
	}
}

package aistrat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/durablefile"
)

// Preserve one real staged result as a template, then execute the old writer
// order with a new genuine input checkpoint. All paths are t.TempDir fixtures.
func legacyRelabelFixture(t *testing.T) (*AIStrategy, Config, fullRelabelStage) {
	return legacyRelabelFixtureAt(t, "")
}

func legacyRelabelFixtureAt(t *testing.T, destination string) (*AIStrategy, Config, fullRelabelStage) {
	t.Helper()
	s, cfg := labelingWorkerFixture(t)
	if destination != "" {
		if err := os.Rename(cfg.BaseDir(), destination); err != nil {
			t.Fatal(err)
		}
		cfg.Storage.Path = destination
	}
	cfg.CatchUpWork.MaxDays = 1
	s = NewAIStrategy(cfg, nil)
	if path := os.Getenv("TRADERTIP_LRR_PRODUCER_CONFIG"); path != "" {
		raw, _ := json.Marshal(cfg)
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	first, err := s.LabelAllAndRetrainContext(context.Background())
	if !errors.Is(err, ErrWorkBudget) || !first.StagingSaved || first.ProcessedDays != 1 {
		t.Fatal(first, err)
	}
	template, err := loadRelabelStageContext(context.Background(), cfg, first.StageID)
	if err != nil {
		t.Fatal(err)
	}
	stage := *template
	stage.Files, stage.Inputs, err = newRelabelHistory(cfg, template).collect(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	stage.Schema, stage.CatalogID = "full-relabel-stage-v2", ""
	stage.History = nil
	if err := os.Rename(relabelStageRoot(cfg), filepath.Join(cfg.BaseDir(), "models", "preserved-modern-template")); err != nil {
		t.Fatal(err)
	}
	ctx, cancel, work, err := s.workerContext(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	_ = work
	ctx = withResearchCapture(ctx, newResearchCapture(cfg))
	job, ack, err := s.beginDailyJob(ctx, forecastDate(time.Now()), "full_relabel")
	if err != nil || ack {
		t.Fatal("legacy start", err)
	}
	defer job.release()
	err = func() error {
		origin, start, err := relabelCurrentOrigin(ctx, cfg)
		if err != nil {
			return err
		}
		stage.Origin, stage.Config, stage.Binary = origin, start.ConfigSHA256, start.NamedBinarySHA256
		stage.IntentVersion, stage.PreviousHead = 0, nil
		raw, err := json.Marshal(stage)
		if err != nil {
			return err
		}
		id, err := putTrainingBlobContext(ctx, cfg, raw)
		if err != nil {
			return err
		}
		if _, err := trainingBlobContext(ctx, cfg, id); err != nil {
			return err
		}
		capture := researchCapture(ctx)
		capture.mu.Lock()
		cp := capture.checkpoint
		head := relabelStageHead{Version: 1, Storage: rawStorageID(cfg), Sequence: 1, Stage: id, Origin: origin, ReadSequence: cp.head.Count, ReadSHA256: cp.head.Last}
		capture.mu.Unlock()
		data, err := json.Marshal(head)
		if err != nil {
			return err
		}
		root := relabelStageRoot(cfg)
		if err := os.MkdirAll(filepath.Join(root, "versions"), 0700); err != nil {
			return err
		}
		if err := durablefile.Write(filepath.Join(root, "activated.json"), []byte(`{"version":1}`), 0600); err != nil {
			return err
		}
		if err := durablefile.Write(filepath.Join(root, "versions", "000001.json"), data, 0600); err != nil {
			return err
		}
		if os.Getenv("TRADERTIP_LRR_CRASH_AFTER_INDEX") == "1" {
			os.Exit(73)
		}
		return fmt.Errorf("synthetic legacy writer stopped after immutable index before current pointer")
	}()
	if err == nil {
		t.Fatal("old writer interruption missing")
	}
	return s, cfg, stage
}

func TestLegacyRelabelProducerHelper(t *testing.T) {
	root := os.Getenv("TRADERTIP_LRR_PRODUCER_ROOT")
	if root == "" {
		t.Skip("explicit cross-binary synthetic producer only")
	}
	legacyRelabelFixtureAt(t, root)
	t.Fatal("actual legacy producer crash point was not enabled")
}

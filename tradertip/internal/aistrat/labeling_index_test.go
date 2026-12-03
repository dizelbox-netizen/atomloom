package aistrat

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestRelabelPagedIndexRestartsBeyondLegacyLimit(t *testing.T) {
	for _, scenario := range []struct {
		name     string
		version  int
		sequence int
		repair   bool
	}{
		{"legacy_tail", 2, 100000, true},
		{"page_boundary", 3, 100 * relabelIndexPageSize, true},
		{"working_archive_size", 3, 229855, false},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			_, cfg := labelingWorkerFixture(t)
			cfg.CatchUpWork.MaxDays = 1
			s := NewAIStrategy(cfg, nil)
			initial, err := s.LabelAllAndRetrainContext(context.Background())
			if !errors.Is(err, ErrWorkBudget) || initial.ProcessedDays != 1 {
				t.Fatal("could not establish actual private staging state", initial, err)
			}
			root := relabelStageRoot(cfg)
			stage, first, err := readRelabelStageContext(context.Background(), cfg)
			if err != nil || first == nil || first.Version != 3 || first.Sequence != 1 || stage == nil {
				t.Fatal("paged writer was not used at the normal entry point", err)
			}
			if err := os.Rename(root, root+"-original"); err != nil {
				t.Fatal(err)
			}
			prior := *first
			prior.Version, prior.Sequence = scenario.version, scenario.sequence
			// Seed only the index topology. The cursor being tested below and
			// its successor are written by the real worker with live receipts.
			seedRelabelIndexPrefix(t, root, prior)
			if err := os.WriteFile(filepath.Join(root, "activated.json"), []byte(`{"version":1}`), 0600); err != nil {
				t.Fatal(err)
			}
			priorBytes, err := json.Marshal(prior)
			if err != nil {
				t.Fatal(err)
			}
			currentPath := filepath.Join(root, "current.json")
			if err := os.WriteFile(currentPath, priorBytes, 0600); err != nil {
				t.Fatal(err)
			}
			before := catchUpView(t, cfg).id
			ctx, cancel, work, err := s.workerContext(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			defer cancel()
			report, err := s.runWorkerResearch(ctx, work, "full_relabel", func(ctx context.Context, report *CatchUpReport) error {
				next, err := saveRelabelStageContext(ctx, cfg, stage, &prior)
				if err != nil {
					return err
				}
				if next.Sequence != scenario.sequence+1 || next.Version != 3 {
					t.Fatalf("unexpected checkpoint: %+v", next)
				}
				if scenario.repair {
					index := relabelIndexPath(root, *next)
					if err := os.Remove(index); err != nil {
						t.Fatal(err)
					}
					if err := os.Remove(filepath.Dir(index)); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(currentPath, priorBytes, 0600); err != nil {
						t.Fatal(err)
					}
					_, recovered, err := readRelabelStageContext(ctx, cfg)
					if err != nil || recovered == nil || *recovered != *next {
						t.Fatal("owned recovery lost a checkpoint at a page boundary", err)
					}
				}
				report.RelabelStageID, report.Days, report.PlannedDays = next.Stage, stage.Done, len(stage.Days)
				report.RelabelCompletedFiles, report.RelabelTotalFiles = relabelFileProgress(stage)
				return ErrWorkBudget
			})
			if !errors.Is(err, ErrWorkBudget) || report.RelabelStageID == "" {
				t.Fatal("expected acknowledged private progress", report, err)
			}
			result, err := NewAIStrategy(cfg, nil).LabelAllAndRetrainContext(context.Background())
			if !errors.Is(err, ErrWorkBudget) || !result.Resumed || result.ProcessedDays != 2 || result.ProcessedFiles != 2 || result.DatasetUpdated || catchUpView(t, cfg).id != before {
				t.Fatal("normal restart lost cursor or published a partial dataset", result, err)
			}
			_, final, err := readRelabelStageContext(context.Background(), cfg)
			if err != nil || final == nil || final.Sequence != scenario.sequence+2 {
				t.Fatal("next labeled file did not advance the high sequence", err)
			}
			t.Logf("seeded index sequence=%d recovered sequence=%d resumed worker sequence=%d", prior.Sequence, prior.Sequence+1, final.Sequence)
		})
	}
}

func seedRelabelIndexPrefix(t *testing.T, root string, prior relabelStageHead) {
	t.Helper()
	write := func(head relabelStageHead) {
		index := relabelIndexPath(root, head)
		if err := os.MkdirAll(filepath.Dir(index), 0700); err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(head)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(index, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if prior.Version < 3 {
		write(prior)
		return
	}
	page, count := relabelPage(prior)
	for i := 1; i <= page; i++ {
		boundary := prior
		boundary.Sequence = i * relabelIndexPageSize
		write(boundary)
	}
	for sequence := prior.Sequence - count + 1; sequence <= prior.Sequence; sequence++ {
		indexed := prior
		indexed.Sequence = sequence
		write(indexed)
	}
}

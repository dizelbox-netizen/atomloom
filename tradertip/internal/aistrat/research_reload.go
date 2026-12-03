package aistrat

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// ReloadResearchTrainingContext installs an explicitly pinned saved research
// view in this instance. It does not open collection, cold-fit, bind a Sandbox
// generation, change limits or select execution parameters.
func (s *AIStrategy) ReloadResearchTrainingContext(parent context.Context, expected string) (version string, cause error) {
	if s == nil || !trainingDigest(strings.TrimPrefix(expected, "legacy:")) {
		return "", fmt.Errorf("exact expected training version required")
	}
	ctx, cancel, work, err := s.workerContext(parent)
	if err != nil {
		return "", err
	}
	defer cancel()
	_, cause = s.runWorkerResearch(ctx, work, "research_reload", func(ctx context.Context, report *CatchUpReport) error {
		view, err := readTrainingSnapshotContext(ctx, s.cfg)
		if err != nil {
			return err
		}
		if view.id != expected {
			return fmt.Errorf("training view changed before explicit reload")
		}
		if err := catchUpLock(ctx, s.mu.TryRLock); err != nil {
			return err
		}
		previous, stored := s.mdl, s.modelStorageID
		if err := catchUpLock(ctx, previous.mu.TryRLock); err != nil {
			s.mu.RUnlock()
			return err
		}
		generation := previous.generation
		previous.mu.RUnlock()
		s.mu.RUnlock()
		model := NewTradingModel(s.cfg.Model, FeatureDim(s.cfg))
		model.SetStrategyNames(s.cfg.StrategyNames)
		if view.Model != "" {
			raw, err := view.modelContext(ctx)
			if err != nil {
				return err
			}
			if err := model.loadModelBytes(raw); err != nil {
				return err
			}
		}
		dataset, err := loadTrainingDatasetContext(ctx, view, time.Time{})
		if err != nil {
			return err
		}
		model.replaySavedEvaluation(ctx, dataset, latestLabelObservation(dataset))
		if err := s.installStartupTrainingContext(ctx, previous, generation, stored, &startupTraining{view: view, model: model, dataset: dataset}); err != nil {
			return err
		}
		version = expected
		report.Phase, report.WorkflowComplete = "research_reload", true
		return nil
	})
	return version, cause
}

type importedTrainingSelection struct {
	Version string
	AsOf    time.Time
	Tickers []string
}

func (s *AIStrategy) RetrainImportedStoreContext(ctx context.Context, expected string, asOf time.Time, tickers []string) (OfflineTrainingResult, error) {
	if s == nil || !trainingDigest(strings.TrimPrefix(expected, "legacy:")) || asOf.IsZero() || asOf.After(time.Now()) || len(tickers) == 0 {
		return OfflineTrainingResult{}, fmt.Errorf("exact imported training version required")
	}
	owned := append([]string(nil), tickers...)
	seen := map[string]bool{}
	for _, ticker := range owned {
		if !trainingTicker(ticker) || seen[ticker] {
			return OfflineTrainingResult{}, fmt.Errorf("invalid imported training universe")
		}
		seen[ticker] = true
	}
	return s.offlineClassifierContext(ctx, "offline_disk", time.Time{}, false, 0, importedTrainingSelection{expected, asOf, owned})
}

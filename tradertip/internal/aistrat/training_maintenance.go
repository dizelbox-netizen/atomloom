package aistrat

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// TrainingMaintenanceResult describes an actual research-store change, not a
// fit, economic validation or permission to replace execution parameters.
type TrainingMaintenanceResult struct {
	Operation string `json:"operation"`
	Before    string `json:"before"`
	After     string `json:"after,omitempty"`
	Committed bool   `json:"committed"`
}

func (s *AIStrategy) SaveModelContext(ctx context.Context) (TrainingMaintenanceResult, error) {
	return s.trainingMaintenanceContext(ctx, "maintenance_save", time.Time{}, time.Time{})
}

func (s *AIStrategy) ResetTrainingDataContext(ctx context.Context) (TrainingMaintenanceResult, error) {
	return s.trainingMaintenanceContext(ctx, "maintenance_reset", time.Time{}, time.Time{})
}

func (s *AIStrategy) InvalidateTrainingCoverageContext(ctx context.Context, from, to time.Time) (TrainingMaintenanceResult, error) {
	if from.IsZero() || to.Before(from) {
		return TrainingMaintenanceResult{}, fmt.Errorf("invalid coverage window")
	}
	return s.trainingMaintenanceContext(ctx, "maintenance_invalidate", from, to)
}

func (s *AIStrategy) trainingMaintenanceContext(parent context.Context, mode string, from, to time.Time) (out TrainingMaintenanceResult, cause error) {
	ctx, cancel, work, err := s.workerContext(parent)
	if err != nil {
		return out, err
	}
	defer cancel()
	out.Operation = mode
	_, cause = s.runWorkerResearch(ctx, work, mode, func(ctx context.Context, report *CatchUpReport) error {
		if err := catchUpLock(ctx, s.mu.TryLock); err != nil {
			return err
		}
		defer s.mu.Unlock()
		if s.storageError != "" && mode != "maintenance_reset" {
			return fmt.Errorf("training storage integrity hold; explicit recovery required")
		}
		before, err := readTrainingSnapshotContext(ctx, s.cfg)
		if err != nil {
			return err
		}
		out.Before = before.id
		request, err := json.Marshal(struct {
			Schema, Mode, Before, ObservedModel string
			From, To                            time.Time
		}{"training-maintenance-request-v1", mode, before.id, s.modelStorageID, from, to})
		if err != nil {
			return err
		}
		if _, err := offlineInputContext(ctx, s.cfg, request); err != nil {
			return err
		}
		var model []byte
		var dataset []LabeledBar
		switch mode {
		case "maintenance_save":
			if before.Model != s.modelStorageID {
				return fmt.Errorf("stored model changed in another process; reload required")
			}
			if err := catchUpLock(ctx, s.mdl.mu.TryRLock); err != nil {
				return err
			}
			candidate := s.mdl.detachedLocked()
			s.mdl.mu.RUnlock()
			model, err = candidate.modelBytes()
			if err != nil {
				return err
			}
			model, err = offlineInputContext(ctx, s.cfg, model)
			if err != nil {
				return err
			}
		case "maintenance_invalidate":
			raw, err := offlineDatasetBytesContext(ctx, s.dataset)
			if err != nil {
				return err
			}
			raw, err = offlineInputContext(ctx, s.cfg, raw)
			if err != nil {
				return err
			}
			var owned struct{ Rows []LabeledBar }
			if json.Unmarshal(raw, &owned) != nil {
				return fmt.Errorf("invalid maintenance memory snapshot")
			}
			for _, row := range owned.Rows {
				if err := workSpend(ctx, "", 0, 1); err != nil {
					return err
				}
				day := forecastDate(row.Bar.Time)
				if day.Before(from) || day.After(to) {
					dataset = append(dataset, row)
				}
			}
		case "maintenance_reset":
		default:
			return fmt.Errorf("unknown training maintenance operation")
		}
		s.log("[aistrat] training maintenance prepared mode=" + mode)
		stored, err := withTrainingUpdateContext(ctx, s.cfg, func(current *trainingSnapshot) (*trainingSnapshot, error) {
			if current.id != before.id {
				return nil, fmt.Errorf("training snapshot changed during maintenance")
			}
			files := copyTrainingFiles(current)
			modelID := current.Model
			switch mode {
			case "maintenance_save":
				var err error
				modelID, err = putClassifierModelContext(ctx, s.cfg, model)
				if err != nil {
					return nil, err
				}
			case "maintenance_reset":
				files, modelID = map[string]string{}, ""
			case "maintenance_invalidate":
				for key := range files {
					if err := workSpend(ctx, "", 0, 1); err != nil {
						return nil, err
					}
					day, err := time.ParseInLocation("2006/01/02", key[:10], mskZone)
					if err == nil && !day.Before(from) && !day.After(to) {
						delete(files, key)
					}
				}
			}
			return commitTrainingContext(ctx, current, files, modelID)
		})
		if err != nil {
			return err
		}
		out.After, out.Committed = stored.id, stored.id != before.id
		switch mode {
		case "maintenance_save":
			s.modelStorageID = stored.Model
		case "maintenance_reset":
			s.modelStorageID, s.storageError = "", ""
			s.mdl = NewTradingModel(s.cfg.Model, FeatureDim(s.cfg))
			s.mdl.SetStrategyNames(s.cfg.StrategyNames)
			s.dataset = nil
			s.invalidateRecommendationsLocked()
		case "maintenance_invalidate":
			s.dataset = dataset
		}
		report.Phase = mode + "_committed"
		s.log("[aistrat] training maintenance committed mode=" + mode)
		observed, err := json.Marshal(out)
		if err != nil {
			return err
		}
		if _, err := offlineInputContext(ctx, s.cfg, observed); err != nil {
			return err
		}
		report.WorkflowComplete = true
		return nil
	})
	return out, cause
}

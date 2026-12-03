package aistrat

import (
	"context"
	"encoding/json"
	"fmt"
)

// These library entry points receive caller-supplied retrospective labels.
// They preserve exact inputs and the store transition; they do not establish
// source-market completeness, fit a model, or select execution parameters.
func (a *DayAnalyzer) AppendToDatasetContext(ctx context.Context, rows []LabeledBar) (TrainingMaintenanceResult, error) {
	return a.writeDatasetContext(ctx, "dataset_append", rows)
}

func (a *DayAnalyzer) WriteAllToDatasetContext(ctx context.Context, rows []LabeledBar) (TrainingMaintenanceResult, error) {
	return a.writeDatasetContext(ctx, "dataset_replace", rows)
}

func (a *DayAnalyzer) writeDatasetContext(parent context.Context, mode string, rows []LabeledBar) (out TrainingMaintenanceResult, cause error) {
	if a == nil || parent == nil {
		return out, fmt.Errorf("dataset analyzer and work context required")
	}
	s := NewAIStrategy(a.cfg, a.log)
	ctx, cancel, work, err := s.workerContext(parent)
	if err != nil {
		return out, err
	}
	defer cancel()
	out.Operation = mode
	_, cause = s.runWorkerResearch(ctx, work, mode, func(ctx context.Context, report *CatchUpReport) error {
		before, err := readTrainingSnapshotContext(ctx, a.cfg)
		if err != nil {
			return err
		}
		out.Before = before.id
		encoded, err := offlineDatasetBytesContext(ctx, rows)
		if err != nil {
			return err
		}
		request, err := json.Marshal(struct {
			Schema  string          `json:"schema"`
			Origin  string          `json:"origin"`
			Mode    string          `json:"mode"`
			Before  string          `json:"before"`
			Dataset json.RawMessage `json:"dataset"`
		}{"dataset-writer-request-v1", "caller_supplied_labels", mode, before.id, encoded})
		if err != nil {
			return err
		}
		owned, err := offlineInputContext(ctx, a.cfg, request)
		if err != nil {
			return err
		}
		var captured struct{ Dataset struct{ Rows []LabeledBar } }
		if json.Unmarshal(owned, &captured) != nil {
			return fmt.Errorf("invalid captured dataset request")
		}
		s.log("[aistrat] dataset writer prepared mode=" + mode)
		stored, err := withTrainingUpdateContext(ctx, a.cfg, func(current *trainingSnapshot) (*trainingSnapshot, error) {
			if current.id != before.id {
				return nil, fmt.Errorf("training snapshot changed during dataset mutation")
			}
			files := copyTrainingFiles(current)
			if mode == "dataset_replace" {
				files = map[string]string{}
			}
			if err := appendTrainingRowsContext(ctx, a.cfg, files, captured.Dataset.Rows, func(key string) ([]byte, error) {
				if mode == "dataset_replace" {
					return nil, nil
				}
				return current.fileContext(ctx, key)
			}); err != nil {
				return nil, err
			}
			return commitTrainingContext(ctx, current, files, current.Model)
		})
		if err != nil {
			return err
		}
		out.After, out.Committed = stored.id, stored.id != before.id
		report.Phase = mode + "_committed"
		s.log("[aistrat] dataset writer committed mode=" + mode)
		observed, err := json.Marshal(out)
		if err != nil {
			return err
		}
		if _, err := offlineInputContext(ctx, a.cfg, observed); err != nil {
			return err
		}
		report.WorkflowComplete = true
		return nil
	})
	return out, cause
}

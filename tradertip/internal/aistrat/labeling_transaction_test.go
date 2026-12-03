package aistrat

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLabelingTransactionPublishedStageAfterInterveningWorker(t *testing.T) {
	s, cfg := labelingWorkerFixture(t)
	first, err := s.LabelAllAndRetrainContext(context.Background())
	if err != nil || !first.WorkflowComplete {
		t.Fatal(first, err)
	}
	before := catchUpView(t, cfg).id
	trained, err := s.TrainBackfillContext(context.Background())
	if err != nil || !trained.Published || catchUpView(t, cfg).id == before {
		t.Fatal("intervening publication not exercised", trained, err)
	}
	result, err := NewAIStrategy(cfg, nil).LabelAllAndRetrainContext(context.Background())
	if err != nil || result.Resumed || !result.WorkflowComplete || !result.ModelUpdated || result.Points != 168 || result.Train != 47 || result.Val != 121 {
		t.Fatal("completed old stage blocked an independent new research request", result, err)
	}
}

func TestLabelingTransactionChangedIntentNeverRepairsAcknowledgedState(t *testing.T) {
	for _, fault := range []string{"missing_pending", "invalid_pending", "foreign_pending", "rollback_pending", "extra_index", "missing_acknowledged_index", "changed_predecessor", "forged_previous"} {
		t.Run(fault, func(t *testing.T) {
			_, cfg := labelingWorkerFixture(t)
			cfg.CatchUpWork.MaxDays = 1
			first, err := NewAIStrategy(cfg, nil).LabelAllAndRetrainContext(context.Background())
			if !errors.Is(err, ErrWorkBudget) || !first.StagingSaved {
				t.Fatal(first, err)
			}
			root := relabelStageRoot(cfg)
			pending := filepath.Join(root, "pending.json")
			original, err := os.ReadFile(pending)
			if err != nil {
				t.Fatal(err)
			}
			var head relabelStageHead
			if err := json.Unmarshal(original, &head); err != nil {
				t.Fatal(err)
			}
			switch fault {
			case "missing_pending":
				err = os.Remove(pending)
			case "invalid_pending":
				err = os.WriteFile(pending, []byte("invalid"), 0600)
			case "foreign_pending":
				head.Storage = trainingHash([]byte("different storage"))
				raw, _ := json.Marshal(head)
				err = os.WriteFile(pending, raw, 0600)
			case "rollback_pending":
				second, cause := NewAIStrategy(cfg, nil).LabelAllAndRetrainContext(context.Background())
				if !errors.Is(cause, ErrWorkBudget) || second.ProcessedDays != 2 {
					t.Fatal(second, cause)
				}
				err = os.WriteFile(pending, original, 0600)
			case "extra_index":
				err = os.WriteFile(filepath.Join(filepath.Dir(relabelIndexPath(root, head)), "999999.json"), original, 0600)
			case "missing_acknowledged_index":
				err = os.Remove(relabelIndexPath(root, head))
			case "changed_predecessor":
				second, cause := NewAIStrategy(cfg, nil).LabelAllAndRetrainContext(context.Background())
				if !errors.Is(cause, ErrWorkBudget) || second.ProcessedDays != 2 {
					t.Fatal(second, cause)
				}
				head.Stage = strings.Repeat("b", 64)
				changed, _ := json.Marshal(head)
				err = os.WriteFile(relabelIndexPath(root, head), changed, 0600)
			case "forged_previous":
				data, cause := trainingBlobContext(context.Background(), cfg, head.Stage)
				if cause != nil {
					t.Fatal(cause)
				}
				var stage fullRelabelStage
				if err := json.Unmarshal(data, &stage); err != nil {
					t.Fatal(err)
				}
				stage.PreviousHead = &head
				data, _ = json.Marshal(stage)
				id, cause := putTrainingBlobContext(context.Background(), cfg, data)
				if cause != nil {
					t.Fatal(cause)
				}
				forged := head
				forged.Sequence++
				forged.Stage = id
				data, _ = json.Marshal(forged)
				err = os.WriteFile(pending, data, 0600)
			}
			if err != nil {
				t.Fatal(err)
			}
			prior, err := os.ReadFile(filepath.Join(root, "current.json"))
			if err != nil {
				t.Fatal(err)
			}
			before := catchUpView(t, cfg).id
			result, cause := NewAIStrategy(cfg, nil).LabelAllAndRetrainContext(context.Background())
			if cause == nil || result.DatasetUpdated || result.ModelUpdated || catchUpView(t, cfg).id != before {
				t.Fatal("damaged transaction changed active research data", result, cause)
			}
			after, err := os.ReadFile(filepath.Join(root, "current.json"))
			if err != nil || string(after) != string(prior) {
				t.Fatal("unexpected metadata repair of an acknowledged or forged state", err)
			}
		})
	}
}

package aistrat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Explicit unjournaled setup/fault injection. Product entry points must never
// use this: those are exercised through the public methods below.
func datasetFixtureAppend(cfg Config, rows []LabeledBar) error {
	_, err := withTrainingUpdate(cfg, func(v *trainingSnapshot) (*trainingSnapshot, error) {
		files := copyTrainingFiles(v)
		if err := appendTrainingRows(cfg, files, rows, v.file); err != nil {
			return nil, err
		}
		return commitTraining(v, files, v.Model)
	})
	return err
}

func datasetWriterCall(ctx context.Context, a *DayAnalyzer, mode string, rows []LabeledBar) (TrainingMaintenanceResult, error) {
	if mode == "append" {
		return a.AppendToDatasetContext(ctx, rows)
	}
	return a.WriteAllToDatasetContext(ctx, rows)
}

func TestDatasetWriterReviewBlocksBothCompatibilityWrappers(t *testing.T) {
	for _, mode := range []string{"append", "replace"} {
		t.Run(mode, func(t *testing.T) {
			_, cfg, _ := researchReviewFixture(t)
			before := catchUpView(t, cfg).id
			a := NewDayAnalyzer(cfg, nil, nil)
			rows := []LabeledBar{trainingTestRow(2), trainingTestRow(3)}
			var err error
			if mode == "append" {
				err = a.AppendToDataset(rows)
			} else {
				err = a.WriteAllToDataset(rows)
			}
			if !errors.Is(err, ErrDailyResearchReview) || catchUpView(t, cfg).id != before {
				t.Fatal("library writer bypassed review", err)
			}
		})
	}
}

func TestDatasetWriterActualRequestAndIdempotentOutcome(t *testing.T) {
	for _, mode := range []string{"append", "replace"} {
		t.Run(mode, func(t *testing.T) {
			cfg := trainingTestConfig(t)
			if err := datasetFixtureAppend(cfg, []LabeledBar{trainingTestRow(0)}); err != nil {
				t.Fatal(err)
			}
			a := NewDayAnalyzer(cfg, nil, nil)
			rows := []LabeledBar{trainingTestRow(1), trainingTestRow(2)}
			before := catchUpView(t, cfg)
			out, err := datasetWriterCall(context.Background(), a, mode, rows)
			if err != nil || !out.Committed || out.Before != before.id || out.After == out.Before || out.After != catchUpView(t, cfg).id {
				t.Fatal(out, err)
			}
			loaded, err := NewAIStrategy(cfg, nil).LoadDatasetFromDisk(time.Time{})
			expected := rows
			if mode == "append" {
				expected = append([]LabeledBar{trainingTestRow(0)}, rows...)
			}
			if err != nil || len(loaded) != len(expected) {
				t.Fatal("dataset rows", len(loaded), err)
			}
			for i := range loaded {
				if canonicalTrainingRow(loaded[i]) != canonicalTrainingRow(expected[i]) {
					t.Fatal("changed row arithmetic", i)
				}
			}
			v := maintenanceTerminal(t, cfg)
			if v.head.Count != 2 || v.last.End.WorkerMode != out.Operation || v.last.End.ModelTrained || v.last.End.Published || !v.last.End.WorkflowComplete || v.last.End.SandboxCandidateID != "" {
				t.Fatal("dataset operation invented training", v.last.End)
			}
			prefix, _, _, err := readResearchCheckpointContext(context.Background(), cfg, forecastDate(time.Now()), v.last.Attempt, dailyEventID(v.start))
			if err != nil {
				t.Fatal(err)
			}
			request, observed := false, false
			for _, entry := range prefix.Entries {
				for _, ver := range entry.Versions {
					if ver.State != "read" {
						continue
					}
					raw, err := os.ReadFile(researchInputObject(cfg, ver.SHA256))
					if err != nil {
						t.Fatal(err)
					}
					var doc map[string]json.RawMessage
					if json.Unmarshal(raw, &doc) != nil {
						continue
					}
					if string(doc["schema"]) == `"dataset-writer-request-v1"` {
						var captured struct {
							Origin, Mode, Before string
							Dataset              struct{ Rows []LabeledBar }
						}
						decodeErr := json.Unmarshal(raw, &captured)
						actualRows, _ := json.Marshal(captured.Dataset.Rows)
						expectedRows, _ := json.Marshal(rows)
						if decodeErr != nil || captured.Origin != "caller_supplied_labels" || captured.Mode != out.Operation || captured.Before != out.Before || !bytes.Equal(actualRows, expectedRows) {
							t.Fatal("actual input missing", string(raw))
						}
						request = true
					}
					if string(doc["operation"]) == `"`+out.Operation+`"` {
						var actual TrainingMaintenanceResult
						if json.Unmarshal(raw, &actual) != nil || actual != out {
							t.Fatal("actual outcome missing")
						}
						observed = true
					}
				}
			}
			if !request || !observed {
				t.Fatal("request/outcome not journaled", request, observed)
			}
			again, err := datasetWriterCall(context.Background(), a, mode, rows)
			if err != nil || again.Committed || again.After != out.After {
				t.Fatal("non-idempotent operation", again, err)
			}
			if catchUpView(t, cfg).Model != before.Model {
				t.Fatal("dataset operation changed stored model")
			}
		})
	}
}

func TestDatasetWriterCanceledBudgetAndBusyDoNotCommit(t *testing.T) {
	for _, mode := range []string{"append", "replace"} {
		for _, kind := range []string{"canceled", "budget", "busy"} {
			t.Run(mode+"/"+kind, func(t *testing.T) {
				cfg := trainingTestConfig(t)
				a := NewDayAnalyzer(cfg, nil, nil)
				before := catchUpView(t, cfg).id
				ctx := context.Background()
				switch kind {
				case "canceled":
					c, cancel := context.WithCancel(ctx)
					cancel()
					ctx = c
				case "budget":
					c, cancel, w, err := newWorkContext(ctx, cfg.CatchUpWork)
					if err != nil {
						t.Fatal(err)
					}
					defer cancel()
					ctx = c
					if err := workSpend(ctx, "", w.limits.MaxInputBytes, 0); err != nil {
						t.Fatal(err)
					}
				case "busy":
					unlock, err := lockTrainingStore(dailyBarrierRoot(cfg))
					if err != nil {
						t.Fatal(err)
					}
					defer unlock()
				}
				out, err := datasetWriterCall(ctx, a, mode, []LabeledBar{trainingTestRow(0)})
				if err == nil || out.Committed || catchUpView(t, cfg).id != before {
					t.Fatal("refusal wrote data", out, err)
				}
				if kind == "canceled" && !errors.Is(err, context.Canceled) || kind == "budget" && !errors.Is(err, ErrWorkBudget) {
					t.Fatal("lost typed refusal", err)
				}
			})
		}
	}
}

func TestDatasetWriterPrecommitAndCommittedCancellation(t *testing.T) {
	for _, mode := range []string{"append", "replace"} {
		for _, phase := range []string{"prepared", "committed"} {
			t.Run(mode+"/"+phase, func(t *testing.T) {
				cfg := trainingTestConfig(t)
				before := catchUpView(t, cfg).id
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				a := NewDayAnalyzer(cfg, nil, func(line string) {
					if strings.Contains(line, "dataset writer "+phase) {
						cancel()
					}
				})
				out, err := datasetWriterCall(ctx, a, mode, []LabeledBar{trainingTestRow(0)})
				committed := phase == "committed"
				if !errors.Is(err, context.Canceled) || out.Committed != committed || (catchUpView(t, cfg).id != before) != committed {
					t.Fatal(out, err)
				}
				v := maintenanceTerminal(t, cfg)
				if v.last.End.Status != "canceled" || v.last.End.Published || v.last.End.ModelTrained {
					t.Fatal(v.last.End)
				}
			})
		}
	}
}

func TestDatasetWriterDoesNotOverwriteUncooperativeStore(t *testing.T) {
	for _, mode := range []string{"append", "replace"} {
		t.Run(mode, func(t *testing.T) {
			cfg := trainingTestConfig(t)
			changed := ""
			a := NewDayAnalyzer(cfg, nil, func(line string) {
				if strings.Contains(line, "dataset writer prepared") {
					if err := datasetFixtureAppend(cfg, []LabeledBar{trainingTestRow(3)}); err != nil {
						t.Fatal(err)
					}
					changed = catchUpView(t, cfg).id
				}
			})
			out, err := datasetWriterCall(context.Background(), a, mode, []LabeledBar{trainingTestRow(0)})
			if err == nil || out.Committed || changed == "" || catchUpView(t, cfg).id != changed {
				t.Fatal("stale publication", out, err)
			}
		})
	}
}

func TestDatasetWriterPreservesSelectedSandboxAndStoredModel(t *testing.T) {
	for _, mode := range []string{"append", "replace"} {
		t.Run(mode, func(t *testing.T) {
			s := statusTestModel(t)
			cfg := s.cfg
			selected := sandboxTestBind(t, s)
			beforeModel := catchUpView(t, cfg).Model
			beforeSelection := retirementFiles(t, filepath.Join(cfg.BaseDir(), "model-admissions"))
			if len(beforeSelection) == 0 {
				t.Fatal("empty selection control")
			}
			if _, err := datasetWriterCall(context.Background(), NewDayAnalyzer(cfg, nil, nil), mode, []LabeledBar{trainingTestRow(3)}); err != nil {
				t.Fatal(err)
			}
			if current := s.SandboxAdmissionStatus(); current.CandidateID != selected.CandidateID || current.State != "bound_for_sandbox_observation" {
				t.Fatal(current)
			}
			if catchUpView(t, cfg).Model != beforeModel || !reflect.DeepEqual(beforeSelection, retirementFiles(t, filepath.Join(cfg.BaseDir(), "model-admissions"))) {
				t.Fatal("changed model/selection")
			}
		})
	}
}

func TestDatasetWriterProcessHelper(t *testing.T) {
	path, mode := os.Getenv("TRADERTIP_DATASET_WRITER_CONFIG"), os.Getenv("TRADERTIP_DATASET_WRITER_MODE")
	if path == "" || mode == "" {
		t.Skip("isolated process-death helper")
	}
	raw, err := os.ReadFile(path)
	var cfg Config
	if err != nil || json.Unmarshal(raw, &cfg) != nil {
		t.Fatal(err)
	}
	a := NewDayAnalyzer(cfg, nil, func(line string) {
		if strings.Contains(line, "dataset writer committed") {
			os.Exit(73)
		}
	})
	_, _ = datasetWriterCall(context.Background(), a, mode, []LabeledBar{trainingTestRow(1)})
	t.Fatal("actual process boundary not reached")
}

func TestDatasetWriterActualProcessDeathRequiresReview(t *testing.T) {
	for _, mode := range []string{"append", "replace"} {
		t.Run(mode, func(t *testing.T) {
			cfg := trainingTestConfig(t)
			path := filepath.Join(t.TempDir(), "config.json")
			raw, _ := json.Marshal(cfg)
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestDatasetWriterProcessHelper$", "-test.count=1")
			cmd.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin", "TMPDIR=/private/tmp", "TRADERTIP_DATASET_WRITER_CONFIG=" + path, "TRADERTIP_DATASET_WRITER_MODE=" + mode}
			output, err := cmd.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 73 {
				t.Fatalf("not an actual death: %v %s", err, output)
			}
			committed := catchUpView(t, cfg).id
			a := NewDayAnalyzer(cfg, nil, nil)
			if _, err := datasetWriterCall(context.Background(), a, mode, []LabeledBar{trainingTestRow(2)}); !errors.Is(err, ErrDailyResearchReview) || catchUpView(t, cfg).id != committed {
				t.Fatal("restart bypass", err)
			}
			s := NewAIStrategy(cfg, nil)
			p := mustResearchReview(t, s)
			if _, err := s.AbandonResearchReviewContext(context.Background(), p.ID, "synthetic dataset writer death reviewed"); err != nil {
				t.Fatal(err)
			}
			out, err := datasetWriterCall(context.Background(), a, mode, []LabeledBar{trainingTestRow(1)})
			if err != nil || out.Committed || out.After != committed {
				t.Fatal("reviewed idempotent retry", out, err)
			}
		})
	}
}

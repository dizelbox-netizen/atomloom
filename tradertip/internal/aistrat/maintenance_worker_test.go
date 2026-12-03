package aistrat

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

var maintenanceModes = []string{"save", "reset", "invalidate", "backfill"}

func maintenanceTerminal(t *testing.T, cfg Config) *dailyJobView {
	t.Helper()
	day := forecastDate(time.Now())
	v, err := readDailyJob(context.Background(), cfg, day, true)
	if err != nil || v == nil || v.last == nil || v.last.End == nil {
		t.Fatal("missing terminal", err)
	}
	prefix, head, id, err := readResearchCheckpointContext(context.Background(), cfg, day, v.last.Attempt, dailyEventID(v.start))
	if err != nil || id != v.last.End.InputCheckpointSHA256 || head.Receipt != v.last.End.InputsSHA256 {
		t.Fatal("terminal/checkpoint mismatch", err)
	}
	if err := verifyResearchCopiesContext(context.Background(), cfg, prefix); err != nil {
		t.Fatal(err)
	}
	return v
}

func maintenanceFixture(t *testing.T) (*AIStrategy, Config) {
	t.Helper()
	cfg := trainingTestConfig(t)
	cfg.AnalysisIntervalMin, cfg.Model.ValDays = 1, 0
	rows := []LabeledBar{trainingTestRow(0), trainingTestRow(1)}
	if err := datasetFixtureAppend(cfg, rows); err != nil {
		t.Fatal(err)
	}
	s := NewAIStrategy(cfg, nil)
	s.dataset = rows
	if _, err := cfg.Dir("raw"); err != nil {
		t.Fatal(err)
	}
	return s, cfg
}

func maintenanceCall(ctx context.Context, s *AIStrategy, mode string) (TrainingMaintenanceResult, error) {
	switch mode {
	case "save":
		return s.SaveModelContext(ctx)
	case "reset":
		return s.ResetTrainingDataContext(ctx)
	case "invalidate":
		day := forecastDate(trainingTestRow(0).Bar.Time)
		return s.InvalidateTrainingCoverageContext(ctx, day, day.Add(24*time.Hour))
	default:
		bars := replayRegressionBars()
		out, err := s.BackfillTickerAtContext(ctx, "SBER", bars, 1, bars[len(bars)-1].Time.Add(time.Minute))
		return out.TrainingMaintenanceResult, err
	}
}

func TestMaintenanceWorkerPositiveAndIdempotent(t *testing.T) {
	for _, mode := range maintenanceModes {
		t.Run(mode, func(t *testing.T) {
			s, cfg := maintenanceFixture(t)
			out, err := maintenanceCall(context.Background(), s, mode)
			if err != nil || !out.Committed || out.Before == out.After || out.After != catchUpView(t, cfg).id {
				t.Fatal(out, err)
			}
			v := workerView(t, cfg)
			if v.head.Count != 2 || v.last.End.WorkerMode != out.Operation || !v.last.End.WorkflowComplete || v.last.End.ModelTrained || v.last.End.Published || v.last.End.SandboxCandidateID != "" {
				t.Fatal("misreported maintenance as training", v.last.End)
			}
			if mode == "reset" || mode == "invalidate" {
				if s.DatasetSize() != 0 || len(catchUpView(t, cfg).Files) != 0 {
					t.Fatal("coverage and memory differ")
				}
			}
			if mode == "backfill" && s.DatasetSize() != 32 {
				t.Fatal("numeric import control", s.DatasetSize())
			}
			again, err := maintenanceCall(context.Background(), s, mode)
			if err != nil || again.Committed || again.After != out.After {
				t.Fatal("non-idempotent maintenance", again, err)
			}
			if mode == "backfill" && s.DatasetSize() != 32 {
				t.Fatal("repeat multiplied memory dataset", s.DatasetSize())
			}
			if workerView(t, cfg).head.Count != 4 {
				t.Fatal("repeat was not separately journaled")
			}
		})
	}
}

func TestMaintenanceWorkerRefusesCancellationBudgetAndBusy(t *testing.T) {
	for _, mode := range maintenanceModes {
		for _, failure := range []string{"cancel", "budget", "busy"} {
			t.Run(mode+"/"+failure, func(t *testing.T) {
				s, cfg := maintenanceFixture(t)
				before := catchUpView(t, cfg).id
				ctx := context.Background()
				var release func()
				switch failure {
				case "cancel":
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
					var err error
					release, err = lockTrainingStore(dailyBarrierRoot(cfg))
					if err != nil {
						t.Fatal(err)
					}
					defer release()
				}
				out, err := maintenanceCall(ctx, s, mode)
				if err == nil || out.Committed || catchUpView(t, cfg).id != before || s.DatasetSize() != 2 {
					t.Fatal("refusal mutated training", out, err)
				}
				if failure == "cancel" && !errors.Is(err, context.Canceled) || failure == "budget" && !errors.Is(err, ErrWorkBudget) {
					t.Fatal("lost caller budget/cancellation", err)
				}
			})
		}
	}
}

func TestMaintenanceWorkerCommitAndPrecommitCancellation(t *testing.T) {
	for _, mode := range []string{"save", "reset", "invalidate"} {
		for _, phase := range []string{"prepared", "committed"} {
			t.Run(mode+"/"+phase, func(t *testing.T) {
				s, cfg := maintenanceFixture(t)
				before := catchUpView(t, cfg).id
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				s.log = func(line string) {
					if strings.Contains(line, "training maintenance "+phase+" mode=") {
						cancel()
					}
				}
				out, err := maintenanceCall(ctx, s, mode)
				if !errors.Is(err, context.Canceled) || out.Committed != (phase == "committed") || (catchUpView(t, cfg).id != before) != (phase == "committed") {
					t.Fatal("incorrect committed result", out, err)
				}
				v := maintenanceTerminal(t, cfg)
				if v.last.End.Status != "canceled" || v.last.End.ModelTrained || v.last.End.Published {
					t.Fatal(v.last.End)
				}
			})
		}
	}
}

func TestMaintenanceWorkerConcurrentUncooperativeStoreIsNotOverwritten(t *testing.T) {
	for _, mode := range []string{"save", "reset", "invalidate"} {
		t.Run(mode, func(t *testing.T) {
			s, cfg := maintenanceFixture(t)
			changed := ""
			s.log = func(line string) {
				if strings.Contains(line, "training maintenance prepared") {
					if err := datasetFixtureAppend(cfg, []LabeledBar{trainingTestRow(3)}); err != nil {
						t.Fatal(err)
					}
					changed = catchUpView(t, cfg).id
				}
			}
			out, err := maintenanceCall(context.Background(), s, mode)
			if err == nil || out.Committed || changed == "" || catchUpView(t, cfg).id != changed {
				t.Fatal("stale maintenance overwrote store", out, err)
			}
		})
	}
}

func TestMaintenanceWorkerImportRetainsCommittedCancellation(t *testing.T) {
	s, cfg := maintenanceFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.log = func(line string) {
		if strings.Contains(line, "historical import day committed") {
			cancel()
		}
	}
	bars := replayRegressionBars()
	out, err := s.BackfillTickerAtContext(ctx, "SBER", bars, 1, bars[len(bars)-1].Time.Add(time.Minute))
	if !errors.Is(err, context.Canceled) || !out.Committed || out.Labeled != 30 || out.Added != 30 || out.RawFiles != 1 || out.RemainingDays != 0 || s.DatasetSize() != 32 {
		t.Fatal(out, err)
	}
	v := maintenanceTerminal(t, cfg)
	if v.last.End.Status != "canceled" || v.last.End.WorkflowComplete || v.last.End.ModelTrained {
		t.Fatal(v.last.End)
	}
}

func TestMaintenanceWorkerCapturesActualRequestAndOutcome(t *testing.T) {
	s, cfg := maintenanceFixture(t)
	day := forecastDate(trainingTestRow(0).Bar.Time)
	out, err := s.InvalidateTrainingCoverageContext(context.Background(), day, day.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	v := workerView(t, cfg)
	receipt, err := readResearchReceipt(context.Background(), cfg, v.last.End.InputsSHA256)
	if err != nil {
		t.Fatal(err)
	}
	request, observed := false, false
	for _, entry := range receipt.Entries {
		for _, version := range entry.Versions {
			if version.State != "read" {
				continue
			}
			raw, err := trainingReadContext(context.Background(), researchInputObject(cfg, version.SHA256), trainingMaxBytes)
			if err != nil {
				t.Fatal(err)
			}
			var d map[string]json.RawMessage
			if json.Unmarshal(raw, &d) != nil {
				continue
			}
			if string(d["Schema"]) == `"training-maintenance-request-v1"` {
				if string(d["Before"]) != `"`+out.Before+`"` {
					t.Fatal("wrong before")
				}
				request = true
			}
			if string(d["operation"]) == `"maintenance_invalidate"` {
				var x TrainingMaintenanceResult
				if json.Unmarshal(raw, &x) != nil || x != out {
					t.Fatal("wrong committed outcome")
				}
				observed = true
			}
		}
	}
	if !request || !observed {
		t.Fatal("actual maintenance request/outcome missing", request, observed)
	}
}

func TestMaintenanceWorkerPreservesSelectedSandboxGeneration(t *testing.T) {
	for _, mode := range maintenanceModes {
		t.Run(mode, func(t *testing.T) {
			s, _ := maintenanceFixture(t)
			if out, err := s.TrainBackfillContext(context.Background()); err != nil || !out.Published {
				t.Fatal(out, err)
			}
			selected := sandboxTestBind(t, s)
			if _, err := maintenanceCall(context.Background(), s, mode); err != nil {
				t.Fatal(err)
			}
			current := s.SandboxAdmissionStatus()
			if current.CandidateID != selected.CandidateID || current.State != "bound_for_sandbox_observation" {
				t.Fatal("maintenance replaced the selected execution generation", current)
			}
		})
	}
}

func TestMaintenanceWorkerProcessHelper(t *testing.T) {
	root := os.Getenv("TRADERTIP_MAINTENANCE_DEATH_ROOT")
	if root == "" {
		t.Skip("child process only")
	}
	cfg := DefaultConfig()
	cfg.Storage.Path = root
	cfg.AnalysisIntervalMin = 1
	cfg.Model.Trees, cfg.Model.Depth = 4, 2
	cfg.Model.ValDays = 0
	s := NewAIStrategy(cfg, func(line string) {
		if strings.Contains(line, "training maintenance committed") {
			os.Exit(73)
		}
	})
	if _, err := s.ResetTrainingDataContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Fatal("registered crash point not reached")
}

func TestMaintenanceWorkerProcessDeathPreservesReviewBoundary(t *testing.T) {
	_, cfg := maintenanceFixture(t)
	command := exec.Command(os.Args[0], "-test.run=^TestMaintenanceWorkerProcessHelper$", "-test.v")
	command.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin", "TMPDIR=/private/tmp", "TRADERTIP_MAINTENANCE_DEATH_ROOT=" + cfg.BaseDir()}
	bytes, err := command.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 73 {
		t.Fatal("actual process death", err, string(bytes))
	}
	before := catchUpView(t, cfg).id
	if len(catchUpView(t, cfg).Files) != 0 {
		t.Fatal("committed reset lost after death")
	}
	fresh := NewAIStrategy(cfg, nil)
	if _, err := fresh.SaveModelContext(context.Background()); !errors.Is(err, ErrDailyResearchReview) || catchUpView(t, cfg).id != before {
		t.Fatal("restart bypassed unacknowledged mutation", err)
	}
}

package aistrat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Isolated regression probe: all rows and stores are generated in t.TempDir.
// The expectation is fixed before observing the six public entrypoints.
func TestOfflineWorkerProbeInterruptedResearchBlocksEveryEntry(t *testing.T) {
	for _, mode := range []string{"backfill", "backfill_net", "disk", "disk_offlock", "forecast", "forecast_live"} {
		t.Run(mode, func(t *testing.T) {
			cfg := trainingTestConfig(t)
			cfg.Model.ValDays = 0
			cfg.Model.ForecastRetrainDays = 0
			rows := []LabeledBar{trainingTestRow(0), trainingTestRow(1)}
			if err := datasetFixtureAppend(cfg, rows); err != nil {
				t.Fatal(err)
			}
			s := NewAIStrategy(cfg, nil)
			s.dataset = append([]LabeledBar(nil), rows...)
			root, err := cfg.Dir("raw")
			if err != nil {
				t.Fatal(err)
			}
			day := forecastDate(time.Now()).AddDate(0, 0, -2)
			forecastTrainingFile(t, root, day, "SBER", 5, -1)
			workerLegacyHold(t, s, day)
			barrierPath := filepath.Join(dailyBarrierRoot(cfg), "current.json")
			beforeBarrier, err := os.ReadFile(barrierPath)
			if err != nil {
				t.Fatal(err)
			}
			beforeTraining, err := readTrainingSnapshot(cfg)
			if err != nil {
				t.Fatal(err)
			}
			beforeForecast, err := readForecastSnapshot(cfg)
			if err != nil {
				t.Fatal(err)
			}
			beforeModel := s.mdl
			n := 0
			var callErr error
			switch mode {
			case "backfill":
				n, _, _ = s.TrainBackfill()
			case "backfill_net":
				n, _, _, _ = s.TrainBackfillNet(.3)
			case "disk":
				n, _, _ = s.RetrainFromDisk(time.Time{})
			case "disk_offlock":
				n, _, _ = s.RetrainFromDiskOffLock(time.Time{})
			case "forecast":
				n, callErr = s.TrainForecastNet()
			case "forecast_live":
				n, callErr = s.RetrainForecastLive()
			}
			afterTraining, trainingErr := readTrainingSnapshot(cfg)
			afterForecast, forecastErr := readForecastSnapshot(cfg)
			afterBarrier, barrierErr := os.ReadFile(barrierPath)
			if trainingErr != nil || forecastErr != nil || barrierErr != nil {
				t.Fatal("post-call stores unreadable", trainingErr, forecastErr, barrierErr)
			}
			if n != 0 || s.mdl != beforeModel || afterTraining.id != beforeTraining.id || afterForecast.id != beforeForecast.id || !bytes.Equal(beforeBarrier, afterBarrier) {
				t.Fatalf("public research entry bypassed durable review: reported_train=%d model_changed=%v training_changed=%v forecast_changed=%v barrier_changed=%v err=%v", n, s.mdl != beforeModel, afterTraining.id != beforeTraining.id, afterForecast.id != beforeForecast.id, !bytes.Equal(beforeBarrier, afterBarrier), callErr)
			}
			if mode == "forecast" || mode == "forecast_live" {
				if !errors.Is(callErr, ErrDailyResearchReview) {
					t.Fatal("forecast entry must explain research refusal", callErr)
				}
			}
			barrier, err := readDailyBarrier(context.Background(), cfg)
			if err != nil || barrier == nil || barrier.State != "review" {
				t.Fatal("review boundary lost", err)
			}
		})
	}
}

var offlineTestModes = []string{"backfill", "backfill_net", "disk", "disk_offlock", "forecast", "forecast_live"}

func offlineTestFixture(t *testing.T) (*AIStrategy, Config) {
	t.Helper()
	cfg := trainingTestConfig(t)
	cfg.Model.ValDays, cfg.Model.ForecastRetrainDays = 0, 0
	rows := []LabeledBar{trainingTestRow(0), trainingTestRow(1)}
	if err := datasetFixtureAppend(cfg, rows); err != nil {
		t.Fatal(err)
	}
	s := NewAIStrategy(cfg, nil)
	s.dataset = rows
	root, err := cfg.Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	forecastTrainingFile(t, root, forecastDate(time.Now()).AddDate(0, 0, -2), "SBER", 5, -1)
	return s, cfg
}

func offlineTestCall(ctx context.Context, s *AIStrategy, mode string) (OfflineTrainingResult, error) {
	switch mode {
	case "backfill":
		return s.TrainBackfillContext(ctx)
	case "backfill_net":
		return s.TrainBackfillNetContext(ctx, .3)
	case "disk":
		return s.RetrainFromDiskContext(ctx, time.Time{})
	case "disk_offlock":
		return s.RetrainFromDiskOffLockContext(ctx, time.Time{})
	case "forecast":
		n, err := s.TrainForecastNetContext(ctx)
		return OfflineTrainingResult{Train: n, Published: n > 0}, err
	default:
		n, err := s.RetrainForecastLiveContext(ctx)
		return OfflineTrainingResult{Train: n, Published: n > 0}, err
	}
}

func TestOfflineResearchPositiveEntriesJournalActualInputs(t *testing.T) {
	for _, mode := range offlineTestModes {
		t.Run(mode, func(t *testing.T) {
			s, cfg := offlineTestFixture(t)
			s.dataset = append(s.dataset, trainingTestRow(2)) // deliberately differs from disk
			out, err := offlineTestCall(context.Background(), s, mode)
			expected := 3
			if strings.HasPrefix(mode, "disk") {
				expected = 2
			} else if strings.HasPrefix(mode, "forecast") {
				expected = 19
			}
			if err != nil || out.Train != expected || !out.Published {
				t.Fatal("positive public entry failed", mode, out, err)
			}
			v := workerView(t, cfg)
			if v.last.End.Status != "completed" || v.last.End.WorkerMode != "offline_"+mode || !v.last.End.WorkflowComplete || v.head.Count != 2 {
				t.Fatal("missing or nested actual terminal", v.head, v.last.End)
			}
			receipt, err := readResearchReceipt(context.Background(), cfg, v.last.End.InputsSHA256)
			if err != nil || !receipt.Complete {
				t.Fatal(err)
			}
			memoryInput, rawInput := false, false
			for _, entry := range receipt.Entries {
				if strings.HasPrefix(entry.Path, "models/research-snapshots/") {
					for _, version := range entry.Versions {
						if version.State == "read" {
							raw, err := os.ReadFile(researchInputObject(cfg, version.SHA256))
							if err != nil || !bytes.Contains(raw, []byte(`"origin":"current_process_memory"`)) {
								t.Fatal("memory origin/copy missing", err)
							}
							memoryInput = true
						}
					}
				}
				rawInput = rawInput || strings.HasPrefix(entry.Path, "raw/") && strings.HasSuffix(entry.Path, "SBER.txt")
			}
			if strings.HasPrefix(mode, "forecast") {
				if !rawInput || !v.last.End.ForecastRetrained {
					t.Fatal("forecast did not capture actual raw inputs")
				}
			} else {
				if !memoryInput || !v.last.End.ModelTrained {
					t.Fatal("classifier did not bind memory source")
				}
				golden := NewTradingModel(cfg.Model, FeatureDim(cfg))
				golden.SetStrategyNames(s.mdl.strategyNames())
				if err := golden.train(s.dataset, true); err != nil {
					t.Fatal(err)
				}
				want, _ := golden.modelBytes()
				got, _ := s.mdl.modelBytes()
				if !bytes.Equal(got, want) {
					t.Fatal("public boundary changed deterministic classifier math")
				}
			}
		})
	}
}

func TestOfflineResearchBudgetCancellationAndBusy(t *testing.T) {
	for _, mode := range offlineTestModes {
		for _, failure := range []string{"canceled", "budget", "shared_budget", "busy", "precommit_cancel"} {
			t.Run(mode+"/"+failure, func(t *testing.T) {
				s, cfg := offlineTestFixture(t)
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				switch failure {
				case "canceled":
					cancel()
				case "budget":
					s.cfg.CatchUpWork.MaxInputBytes = 1
				case "shared_budget":
					limits := cfg.CatchUpWork
					limits.MaxInputBytes = 1
					var release context.CancelFunc
					var err error
					ctx, release, _, err = newWorkContext(ctx, limits)
					if err != nil {
						t.Fatal(err)
					}
					defer release()
				case "busy":
					if err := trainingMkdir(dailyBarrierRoot(cfg)); err != nil {
						t.Fatal(err)
					}
					unlock, err := lockTrainingStore(dailyBarrierRoot(cfg))
					if err != nil {
						t.Fatal(err)
					}
					defer unlock()
				case "precommit_cancel":
					s.log = func(line string) {
						if strings.Contains(line, "кандидат обучен; публикация модели") || strings.Contains(line, "завершённых непрерывных серий:") {
							cancel()
						}
					}
				}
				before := s.mdl
				training, _ := readTrainingSnapshot(cfg)
				forecast, _ := readForecastSnapshot(cfg)
				out, err := offlineTestCall(ctx, s, mode)
				if err == nil || out.Published || out.Train != 0 || s.mdl != before {
					t.Fatal("refusal published training", out, err)
				}
				if (failure == "budget" || failure == "shared_budget") && !errors.Is(err, ErrWorkBudget) || (failure == "canceled" || failure == "precommit_cancel") && !errors.Is(err, context.Canceled) {
					t.Fatal("typed cause lost", err)
				}
				after, _ := readTrainingSnapshot(cfg)
				afterForecast, _ := readForecastSnapshot(cfg)
				if after.id != training.id || afterForecast.id != forecast.id {
					t.Fatal("failed worker wrote a model head")
				}
			})
		}
	}
}

func TestOfflineResearchDatasetFenceKeepsConcurrentRecords(t *testing.T) {
	for _, change := range []string{"dataset", "stored_model", "damaged_memory_snapshot"} {
		t.Run(change, func(t *testing.T) {
			s, cfg := offlineTestFixture(t)
			storedOther := ""
			if change == "damaged_memory_snapshot" {
				raw, err := offlineDatasetBytesContext(context.Background(), s.dataset)
				if err != nil {
					t.Fatal(err)
				}
				path := filepath.Join(cfg.BaseDir(), "models", "research-snapshots", trainingHash(raw)+".json")
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte("damaged retained snapshot"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			s.log = func(line string) {
				if !strings.Contains(line, "кандидат обучен; публикация модели") {
					return
				}
				if change == "dataset" {
					s.mu.Lock()
					s.dataset = append(s.dataset, trainingTestRow(3))
					s.mu.Unlock()
				} else if change == "stored_model" {
					other := NewAIStrategy(cfg, nil)
					// Deliberately uncooperative lower-level writer: public SaveModel
					// now refuses this occupied research lease before mutation.
					other.mu.Lock()
					err := other.persistTrainingModel(other.mdl)
					other.mu.Unlock()
					if err != nil {
						t.Fatal(err)
					}
					storedOther = other.modelStorageID
				}
			}
			before := s.mdl
			out, err := s.TrainBackfillContext(context.Background())
			if err == nil || out.Published || s.mdl != before || change == "dataset" && len(s.dataset) != 3 {
				t.Fatal("offline publication lost concurrent data or ignored corrupt input", out, err)
			}
			if change == "stored_model" {
				view, err := readTrainingSnapshot(cfg)
				if err != nil || storedOther == "" || view.Model != storedOther {
					t.Fatal("offline fit overwrote concurrent saved model", err)
				}
			}
			v := workerView(t, cfg)
			if v.last.End.Status != "failed" || v.last.End.Published {
				t.Fatal("concurrent source refusal mislabeled", v.last.End)
			}
		})
	}
}

func TestOfflineResearchCommittedPhaseCancellationIsTruthful(t *testing.T) {
	for _, mode := range []string{"backfill", "forecast"} {
		t.Run(mode, func(t *testing.T) {
			s, cfg := offlineTestFixture(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			s.log = func(line string) {
				if strings.Contains(line, "offline classifier publication committed") || strings.Contains(line, "модель прогноза сохранена:") {
					cancel()
				}
			}
			out, err := offlineTestCall(ctx, s, mode)
			if !errors.Is(err, context.Canceled) || !out.Published || out.Train == 0 {
				t.Fatal("committed partial phase concealed", out, err)
			}
			v := workerView(t, cfg)
			if v.last.End.Status != "canceled" || mode == "backfill" && !v.last.End.Published || mode == "forecast" && !v.last.End.ForecastRetrained {
				t.Fatal("terminal invents success or loses commit", v.last.End)
			}
		})
	}
}

func TestOfflineResearchAccuracyDiagnosticAndFrozenGeneration(t *testing.T) {
	s, cfg := offlineTestFixture(t)
	if out, err := s.TrainBackfillContext(context.Background()); err != nil || !out.Published {
		t.Fatal(out, err)
	}
	selected := sandboxTestBind(t, s)
	s.cfg.Model.ValDays = 1
	s.dataset = nil
	for _, day := range []time.Time{forecastDate(time.Now()).AddDate(0, 0, -4), forecastDate(time.Now()).AddDate(0, 0, -1)} {
		for i := 0; i < 40; i++ {
			rec := mkBar(day.Add(10*time.Hour+time.Duration(i)*5*time.Minute), 100)
			rec.Ind = make([]float64, indicatorCount())
			s.dataset = append(s.dataset, LabeledBar{BarRecord: rec, Target: TargetBuy, LabelKnownAt: rec.Bar.Time.Add(time.Hour)})
		}
	}
	if err := s.accStore.MergeChecked(map[string]TickerAccStat{"SBER": {Hits: 10, Total: 20}}, .7); err != nil {
		t.Fatal(err)
	}
	out, err := s.TrainBackfillNetContext(context.Background(), .3)
	if err != nil || !out.Published || out.Validation == 0 || out.Evaluation == nil || out.Diagnostic == nil || out.Diagnostic.Scope != "label_diagnostic_only" {
		t.Fatal("validation/diagnostic path", out, err)
	}
	fresh := out.Evaluation.PerTicker["SBER"]
	if fresh.Total == 0 {
		t.Fatal("positive accuracy fixture had no validation predictions")
	}
	s.accStore.mu.RLock()
	stat := s.accStore.stats["SBER"]
	s.accStore.mu.RUnlock()
	if stat.Hits != 7+fresh.Hits || stat.Total != 14+fresh.Total {
		t.Fatal("accuracy decay arithmetic changed", stat, fresh)
	}
	loaded := NewTickerAccuracyStore(s.tickerAccPath())
	if err := loaded.Load(); err != nil || loaded.stats["SBER"] != stat {
		t.Fatal("accuracy not durably committed", err)
	}
	if current := s.SandboxAdmissionStatus(); current.CandidateID != selected.CandidateID || current.State != "bound_for_sandbox_observation" {
		t.Fatal("research replaced selected Sandbox generation", current)
	}
	_ = workerView(t, cfg)
}

func TestOfflineResearchProcessHelper(t *testing.T) {
	if os.Getenv("TRADERTIP_OFFLINE_HELPER") != "1" {
		t.Skip("actual subprocess helper")
	}
	raw, err := os.ReadFile(os.Getenv("TRADERTIP_OFFLINE_CONFIG"))
	var cfg Config
	if err != nil || json.Unmarshal(raw, &cfg) != nil {
		t.Fatal("helper config", err)
	}
	s := NewAIStrategy(cfg, func(line string) {
		if strings.Contains(line, "offline classifier publication committed") {
			os.Exit(78)
		}
	})
	s.dataset = []LabeledBar{trainingTestRow(0), trainingTestRow(1)}
	_, _ = s.TrainBackfillContext(context.Background())
	t.Fatal("actual committed classifier boundary not reached")
}

func TestOfflineResearchProcessDeathReviewAndExactNewAttempt(t *testing.T) {
	s, cfg := offlineTestFixture(t)
	path := filepath.Join(t.TempDir(), "offline-config.json")
	raw, _ := json.Marshal(cfg)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestOfflineResearchProcessHelper$")
	cmd.Env = append(os.Environ(), "TRADERTIP_OFFLINE_HELPER=1", "TRADERTIP_OFFLINE_CONFIG="+path)
	err := cmd.Run()
	var exited *exec.ExitError
	if !errors.As(err, &exited) || exited.ExitCode() != 78 {
		t.Fatal("helper failed before actual commit", err)
	}
	stored, err := readTrainingSnapshot(cfg)
	if err != nil || stored.Model == "" {
		t.Fatal("committed classifier lost", err)
	}
	restarted := NewAIStrategy(cfg, nil)
	restarted.dataset = s.dataset
	if out, err := restarted.TrainBackfillContext(context.Background()); !errors.Is(err, ErrDailyResearchReview) || out.Published {
		t.Fatal("restart guessed worker success", out, err)
	}
	proposal := mustResearchReview(t, restarted)
	if proposal.Evidence.CurrentModels.Model != stored.Model {
		t.Fatal("review omitted actual partial model")
	}
	headPath := filepath.Join(dailyJobRoot(cfg, forecastDate(time.Now())), "current.json")
	beforeReview, err := os.ReadFile(headPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := restarted.AbandonResearchReviewContext(context.Background(), proposal.ID, "explicit offline process-death fixture review"); err != nil {
		t.Fatal(err)
	}
	afterReview, err := os.ReadFile(headPath)
	if err != nil || !bytes.Equal(beforeReview, afterReview) {
		t.Fatal("explicit review rewrote original day history", err)
	}
	out, err := restarted.TrainBackfillContext(context.Background())
	if err != nil || !out.Published || out.Train != 2 {
		t.Fatal("explicit reviewed new attempt failed", out, err)
	}
	v := workerView(t, cfg)
	if v.head.Count != proposal.Evidence.DayHead.Count+2 || v.start.Start.ReviewID == "" || v.last.End.Status != "completed" {
		t.Fatal("history or exact reviewed new boundary missing", v.head, v.last.End)
	}
}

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
)

func calibrationWorkerFixture(t *testing.T, kind string) (*AIStrategy, Config, string) {
	t.Helper()
	cfg := trainingTestConfig(t)
	cfg.Shape.Days, cfg.Shape.MinDays, cfg.Shape.PathEnabled = 3, 2, false
	cfg.Shape.BiasStrength = 1
	days := 10
	if kind == "network" {
		days = 40 // enough for the existing >=30-series warmup and held-out targets
	}
	s := NewAIStrategy(cfg, nil)
	root, err := cfg.Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	for i := days; i >= 1; i-- {
		forecastTrainingFile(t, root, forecastTrainingDay().AddDate(0, 0, -i), "SBER", 5, -1)
	}
	return s, cfg, root
}

func calibrationTestCall(ctx context.Context, s *AIStrategy, kind, root string) (string, error) {
	if kind == "network" {
		report, err := s.WalkForwardForecastContext(ctx, root, 60, 2, 10, 5)
		if report != nil {
			return report.SavedCalib, err
		}
		return "", err
	}
	report, err := s.WalkForwardShapeContext(ctx, root, 6, 2)
	if report != nil {
		return report.SavedCalib, err
	}
	return "", err
}

func TestCalibrationWorkerPositiveRootsAndExactRequests(t *testing.T) {
	for _, kind := range []string{"network", "shape"} {
		for _, external := range []bool{false, true} {
			label := kind + "/configured"
			if external {
				label = kind + "/declared"
			}
			t.Run(label, func(t *testing.T) {
				s, cfg, root := calibrationWorkerFixture(t, kind)
				if external {
					destination := filepath.Join(t.TempDir(), "external-market-history")
					if err := os.Rename(root, destination); err != nil {
						t.Fatal(err)
					}
					root = destination
				}
				for _, offset := range []int{0, 1} {
					forecastTrainingFile(t, root, forecastTrainingDay().AddDate(0, 0, offset), "SBER", 5, -1)
				}
				saved, err := calibrationTestCall(context.Background(), s, kind, root)
				if err != nil || saved == "" {
					t.Fatal("positive publication", saved, err)
				}
				view := workerView(t, cfg)
				if view.head.Count != 2 || view.last.End.CalibrationPublished != kind || view.last.End.Published || view.last.End.ModelTrained || view.last.End.Status != "completed" {
					t.Fatal("wrong calibration/daily/classifier outcome", view.last.End)
				}
				receipt, err := readResearchReceipt(context.Background(), cfg, view.last.End.InputsSHA256)
				if err != nil {
					t.Fatal(err)
				}
				var request calibrationResearchRequest
				requestID, aliasFound := "", false
				for _, entry := range receipt.Entries {
					aliasFound = aliasFound || strings.HasPrefix(entry.Path, "declared-raw/")
					if !strings.HasPrefix(entry.Path, "models/research-snapshots/") {
						continue
					}
					for _, version := range entry.Versions {
						if version.State != "read" {
							continue
						}
						raw, err := os.ReadFile(researchInputObject(cfg, version.SHA256))
						if err != nil {
							t.Fatal(err)
						}
						var candidate calibrationResearchRequest
						if json.Unmarshal(raw, &candidate) == nil && candidate.Schema == "calibration-research-request-v1" {
							request, requestID = candidate, version.SHA256
						}
					}
				}
				wantRoot, _ := filepath.Abs(root)
				if !validCalibrationRequest(request) || request.RawRoot != wantRoot || request.Mode != "calibration_"+kind || aliasFound != external || (request.RootKind == "declared_raw") != external {
					t.Fatal("lost true source/arguments", request, aliasFound)
				}
				state, err := readForecastSnapshot(cfg)
				if err != nil {
					t.Fatal(err)
				}
				var inputs HistoricalInputReport
				if kind == "network" {
					inputs = state.network.Fit.Inputs
				} else {
					inputs = state.shapeCalibration.Fit.Inputs
				}
				if !inputs.Before.Equal(forecastDate(request.AsOf)) {
					t.Fatal("calculation clock detached from recorded request", inputs.Before, request.AsOf)
				}
				for _, file := range inputs.Files {
					if !file.Date.Before(forecastDate(request.AsOf)) {
						t.Fatal("current/future targets admitted", file)
					}
				}
				if external {
					bad := receipt
					bad.Entries = nil
					for _, entry := range receipt.Entries {
						if entry.Path != "models/research-snapshots/"+requestID+".json" {
							bad.Entries = append(bad.Entries, entry)
						}
					}
					if verifyResearchCopiesContext(context.Background(), cfg, bad) == nil {
						t.Fatal("external read verified without its source declaration")
					}
					if err := os.RemoveAll(root); err != nil {
						t.Fatal(err)
					} // synthetic t.TempDir history only
					if err := verifyResearchReceipt(context.Background(), cfg, view.last.End.InputsSHA256); err != nil {
						t.Fatal("copied inputs depended on deleted original external root", err)
					}
				}
			})
		}
	}
}

func TestCalibrationWorkerCancellationBudgetAndBusy(t *testing.T) {
	for _, kind := range []string{"network", "shape"} {
		for _, failure := range []string{"canceled", "budget", "shared_budget", "busy", "during_compute", "precommit"} {
			t.Run(kind+"/"+failure, func(t *testing.T) {
				s, cfg, root := calibrationWorkerFixture(t, kind)
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				switch failure {
				case "canceled":
					cancel()
				case "budget":
					s.cfg.CatchUpWork.MaxRows = 1
				case "shared_budget":
					limits := cfg.CatchUpWork
					limits.MaxInputBytes = 1
					bounded, release, _, err := newWorkContext(ctx, limits)
					if err != nil {
						t.Fatal(err)
					}
					defer release()
					ctx = bounded
				case "busy":
					if err := trainingMkdir(dailyBarrierRoot(cfg)); err != nil {
						t.Fatal(err)
					}
					unlock, err := lockTrainingStore(dailyBarrierRoot(cfg))
					if err != nil {
						t.Fatal(err)
					}
					defer unlock()
				case "during_compute", "precommit":
					s.log = func(line string) {
						if failure == "precommit" && strings.Contains(line, "calibration candidate ready;") || failure == "during_compute" && (strings.Contains(line, "[shape-eval] история:") || strings.Contains(line, "[forecast-wself] стартовая модель:")) {
							cancel()
						}
					}
				}
				before, err := readForecastSnapshot(cfg)
				if err != nil {
					t.Fatal(err)
				}
				saved, err := calibrationTestCall(ctx, s, kind, root)
				if err == nil || saved != "" {
					t.Fatal("refusal published calibration", saved, err)
				}
				if (failure == "budget" || failure == "shared_budget") && !errors.Is(err, ErrWorkBudget) {
					t.Fatal("budget cause lost", err)
				}
				if (failure == "canceled" || failure == "during_compute" || failure == "precommit") && !errors.Is(err, context.Canceled) {
					t.Fatal("cancel cause lost", err)
				}
				after, readErr := readForecastSnapshot(cfg)
				if readErr != nil || after.id != before.id {
					t.Fatal("failed work changed forecast head", readErr)
				}
			})
		}
	}
}

func TestCalibrationWorkerChangedSourceAndOverlappingRootsRefuse(t *testing.T) {
	for _, kind := range []string{"network", "shape"} {
		t.Run(kind, func(t *testing.T) {
			s, cfg, root := calibrationWorkerFixture(t, kind)
			changed := false
			s.log = func(line string) {
				if !changed && strings.Contains(line, "calibration candidate ready;") {
					changed = true
					matches, err := filepath.Glob(filepath.Join(root, "*", "*", "*", "SBER.txt"))
					if err != nil || len(matches) == 0 {
						t.Fatal("source fixture", err)
					}
					raw, err := os.ReadFile(matches[0])
					if err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(matches[0], append(raw, '\n'), 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
			before, _ := readForecastSnapshot(cfg)
			saved, err := calibrationTestCall(context.Background(), s, kind, root)
			after, readErr := readForecastSnapshot(cfg)
			if !changed || err == nil || saved != "" || readErr != nil || after.id != before.id {
				t.Fatal("changed source committed or fixture never reached verification", changed, saved, err, readErr)
			}
			view := workerView(t, cfg)
			if view.last.End.CalibrationPublished != "" {
				t.Fatal("refused publication marked committed")
			}
		})
	}
	t.Run("overlap", func(t *testing.T) {
		s, cfg, _ := calibrationWorkerFixture(t, "shape")
		_, err := s.WalkForwardShapeContext(context.Background(), filepath.Join(cfg.BaseDir(), "models"), 6, 2)
		if err == nil || !strings.Contains(err.Error(), "overlap") {
			t.Fatal("research outputs accepted as market source", err)
		}
	})
}

func TestCalibrationWorkerCommittedCancellationIsTruthful(t *testing.T) {
	for _, kind := range []string{"network", "shape"} {
		t.Run(kind, func(t *testing.T) {
			s, cfg, root := calibrationWorkerFixture(t, kind)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			s.log = func(line string) {
				if strings.Contains(line, "calibration publication committed") {
					cancel()
				}
			}
			saved, err := calibrationTestCall(ctx, s, kind, root)
			if saved == "" || !errors.Is(err, context.Canceled) {
				t.Fatal("committed phase concealed", saved, err)
			}
			view := workerView(t, cfg)
			if view.last.End.Status != "canceled" || view.last.End.CalibrationPublished != kind || view.last.End.Published {
				t.Fatal("partial calibration misreported", view.last.End)
			}
		})
	}
}

func TestCalibrationWorkerProcessHelper(t *testing.T) {
	if os.Getenv("TRADERTIP_CALIBRATION_HELPER") != "1" {
		t.Skip("actual subprocess helper")
	}
	raw, err := os.ReadFile(os.Getenv("TRADERTIP_CALIBRATION_CONFIG"))
	var cfg Config
	if err != nil || json.Unmarshal(raw, &cfg) != nil {
		t.Fatal(err)
	}
	s := NewAIStrategy(cfg, func(line string) {
		if strings.Contains(line, "calibration publication committed") {
			os.Exit(79)
		}
	})
	_, _ = calibrationTestCall(context.Background(), s, os.Getenv("TRADERTIP_CALIBRATION_KIND"), os.Getenv("TRADERTIP_CALIBRATION_RAW"))
	t.Fatal("actual commit/death boundary not reached")
}

func TestCalibrationWorkerProcessDeathAndExplicitReview(t *testing.T) {
	for _, kind := range []string{"network", "shape"} {
		t.Run(kind, func(t *testing.T) {
			_, cfg, root := calibrationWorkerFixture(t, kind)
			path := filepath.Join(t.TempDir(), "calibration-config.json")
			raw, _ := json.Marshal(cfg)
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestCalibrationWorkerProcessHelper$")
			cmd.Env = append(os.Environ(), "TRADERTIP_CALIBRATION_HELPER=1", "TRADERTIP_CALIBRATION_CONFIG="+path, "TRADERTIP_CALIBRATION_KIND="+kind, "TRADERTIP_CALIBRATION_RAW="+root)
			err := cmd.Run()
			var exited *exec.ExitError
			if !errors.As(err, &exited) || exited.ExitCode() != 79 {
				t.Fatal("child failed before committed phase", err)
			}
			state, err := readForecastSnapshot(cfg)
			if err != nil {
				t.Fatal(err)
			}
			s := NewAIStrategy(cfg, nil)
			if _, err := calibrationTestCall(context.Background(), s, kind, root); !errors.Is(err, ErrDailyResearchReview) {
				t.Fatal("restart guessed success", err)
			}
			proposal := mustResearchReview(t, s)
			if proposal.Evidence.CurrentModels.Forecast != state.id {
				t.Fatal("actual saved calibration missing from review")
			}
			if _, err := s.AbandonResearchReviewContext(context.Background(), proposal.ID, "explicit synthetic calibration process-death review"); err != nil {
				t.Fatal(err)
			}
			saved, err := calibrationTestCall(context.Background(), s, kind, root)
			if err != nil || saved == "" {
				t.Fatal("reviewed new attempt", saved, err)
			}
			view := workerView(t, cfg)
			if view.head.Count != proposal.Evidence.DayHead.Count+2 || view.start.Start.ReviewID == "" || view.last.End.CalibrationPublished != kind {
				t.Fatal("lost original prefix/exact reviewed boundary", view.head, view.last.End)
			}
		})
	}
}

func TestCalibrationWorkerFrozenGeneration(t *testing.T) {
	for _, kind := range []string{"network", "shape"} {
		t.Run(kind, func(t *testing.T) {
			s, _, root := calibrationWorkerFixture(t, kind)
			s.cfg.Model.ValDays = 0
			s.dataset = []LabeledBar{trainingTestRow(0), trainingTestRow(1)}
			out, err := s.TrainBackfillContext(context.Background())
			if err != nil || !out.Published {
				t.Fatal("classifier selection fixture", out, err)
			}
			selected := sandboxTestBind(t, s)
			saved, err := calibrationTestCall(context.Background(), s, kind, root)
			if err != nil || saved == "" {
				t.Fatal("calibration with bound generation", saved, err)
			}
			current := s.SandboxAdmissionStatus()
			if current.CandidateID != selected.CandidateID || current.State != "bound_for_sandbox_observation" {
				t.Fatal("calibration changed selected generation", current)
			}
		})
	}
}

func TestCalibrationWorkerProbeReviewBlocksBothPublications(t *testing.T) {
	for _, kind := range []string{"network", "shape"} {
		t.Run(kind, func(t *testing.T) {
			s, cfg, root := calibrationWorkerFixture(t, kind)
			workerLegacyHold(t, s, forecastTrainingDay().AddDate(0, 0, -2))
			head := filepath.Join(dailyBarrierRoot(cfg), "current.json")
			beforeBarrier, err := os.ReadFile(head)
			if err != nil {
				t.Fatal(err)
			}
			before, err := readForecastSnapshot(cfg)
			if err != nil {
				t.Fatal(err)
			}
			var callErr error
			observations := 0
			if kind == "network" {
				var report *ForecastWalkReport
				report, callErr = s.WalkForwardForecast(root, 60, 2, 10, 5)
				if report != nil {
					observations = report.Examples
				}
			} else {
				var report *ShapeWalkReport
				report, callErr = s.WalkForwardShape(root, 6, 2)
				if report != nil {
					observations = report.Points
				}
			}
			after, err := readForecastSnapshot(cfg)
			if err != nil {
				t.Fatal(err)
			}
			afterBarrier, err := os.ReadFile(head)
			if err != nil {
				t.Fatal(err)
			}
			if !errors.Is(callErr, ErrDailyResearchReview) || before.id != after.id || !bytes.Equal(beforeBarrier, afterBarrier) {
				t.Fatalf("public calibration bypassed review: publication_changed=%v evaluated_points=%d barrier_changed=%v err=%v", before.id != after.id, observations, !bytes.Equal(beforeBarrier, afterBarrier), callErr)
			}
		})
	}
}

package aistrat

import (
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

func retirementReviewedFixture(t *testing.T) (*AIStrategy, Config, RelabelRetirementReport) {
	t.Helper()
	s, cfg, _ := legacyRelabelFixture(t)
	retirementReview(t, s)
	p, err := s.InspectRelabelRetirementContext(context.Background())
	if err != nil || !p.Eligible || !p.ReadOnly || !trainingDigest(p.ID) {
		t.Fatal("legacy proposal unavailable", p, err)
	}
	return s, cfg, p
}

func retirementReview(t *testing.T, s *AIStrategy) {
	t.Helper()
	// Trigger the existing crash-review boundary without inventing a terminal.
	_, _ = s.LabelAllAndRetrainContext(context.Background())
	p := mustResearchReview(t, s)
	if _, err := s.AbandonResearchReviewContext(context.Background(), p.ID, "explicit synthetic interruption review"); err != nil {
		t.Fatal(err)
	}
}

func retirementFiles(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, e os.DirEntry, err error) error {
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if !e.IsDir() {
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(root, path)
			out[filepath.ToSlash(rel)] = trainingHash(raw)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestRelabelRetirementReadOnlyAndExplicitReview(t *testing.T) {
	s, cfg, _ := legacyRelabelFixture(t)
	before := retirementFiles(t, cfg.BaseDir())
	p, err := s.InspectRelabelRetirementContext(context.Background())
	if err != nil || p.Eligible || p.State != "research_review_required" || !p.ReadOnly {
		t.Fatal("inspection bypassed the interrupted attempt", p, err)
	}
	if !reflect.DeepEqual(before, retirementFiles(t, cfg.BaseDir())) {
		t.Fatal("inspection wrote data")
	}
	out, err := s.RetireRelabelStageContext(context.Background(), p.ID, "unreviewed attempt")
	if !errors.Is(err, ErrDailyResearchReview) || out.Committed {
		t.Fatal(out, err)
	}
	if _, err := os.Stat(relabelStageRoot(cfg)); err != nil {
		t.Fatal("refusal lost legacy files", err)
	}
}

func TestRelabelRetirementArchiveAndFreshNumericControl(t *testing.T) {
	s, cfg, p := retirementReviewedFixture(t)
	stage := retirementFiles(t, relabelStageRoot(cfg))
	raw := retirementFiles(t, filepath.Join(cfg.BaseDir(), "raw"))
	before, err := reviewSavedModels(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	out, err := s.RetireRelabelStageContext(context.Background(), p.ID, "archive old unsupported write order")
	if err != nil || !out.Committed || !out.Archived || !out.Durable || out.ReadOnly || out.Eligible || out.State != "archived_without_success" || out.OriginalSuccessInferred || out.OldProgressResumed || out.OwnerAuthenticated || out.WorkerLivenessAttested || out.ExecutionAuthorized || out.LiveApproved {
		t.Fatal(out, err)
	}
	if !reflect.DeepEqual(stage, retirementFiles(t, legacyRetirementPath(cfg, p.ID))) {
		t.Fatal("archive is not byte exact")
	}
	if !reflect.DeepEqual(raw, retirementFiles(t, filepath.Join(cfg.BaseDir(), "raw"))) {
		t.Fatal("raw changed")
	}
	after, err := reviewSavedModels(context.Background(), cfg)
	if err != nil || before != after {
		t.Fatal("retirement changed saved models", before, after, err)
	}
	v := maintenanceTerminal(t, cfg)
	if v.last.End.WorkerMode != "relabel_retire" || !v.last.End.WorkflowComplete || v.last.End.ModelTrained || v.last.End.Published || v.last.End.SandboxCandidateID != "" {
		t.Fatal("archive misreported as training", v.last.End)
	}
	// Same explicit retry verifies rather than reapplying the directory move.
	again, err := s.RetireRelabelStageContext(context.Background(), p.ID, "archive old unsupported write order")
	if err != nil || again.Committed || !again.Archived {
		t.Fatal("archive retry", again, err)
	}
	// Preserve the configured one-day quota. Each call advances a new experiment.
	s = NewAIStrategy(cfg, nil)
	var result LabelAllAndRetrainResult
	for calls := 0; calls < 8; calls++ {
		result, err = s.LabelAllAndRetrainContext(context.Background())
		if err == nil {
			break
		}
		if !errors.Is(err, ErrWorkBudget) {
			t.Fatal(result, err)
		}
	}
	if err != nil || !result.ModelUpdated || !result.DatasetUpdated || result.Points != 168 || result.Train != 47 || result.Val != 121 {
		t.Fatal("fresh numeric control", result, err)
	}
	rows, err := s.LoadDatasetFromDisk(time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(rows)
	if labelingContextControlHash(t, encoded, "base") != "2bdd228aeb27067198d13510ff82a27aa6b8a35d4b3ff6949b380e08dc042f25" {
		t.Fatal("fresh experiment changed labels", trainingHash(encoded))
	}
	archived, err := s.InspectRetiredRelabelContext(context.Background(), p.ID)
	if err != nil || !archived.ReadOnly || !archived.Archived || archived.Committed || archived.Eligible {
		t.Fatal("archive unreadable after new model", archived, err)
	}
	if !reflect.DeepEqual(stage, retirementFiles(t, legacyRetirementPath(cfg, p.ID))) {
		t.Fatal("new research changed archive")
	}
}

func TestRelabelRetirementRefusesStaleBusyCanceledAndSharedBudget(t *testing.T) {
	for _, kind := range []string{"stale", "busy", "cancel", "budget", "reason", "changed_config"} {
		t.Run(kind, func(t *testing.T) {
			s, cfg, p := retirementReviewedFixture(t)
			before := retirementFiles(t, relabelStageRoot(cfg))
			ctx, expected, reason := context.Background(), p.ID, "bounded retirement"
			switch kind {
			case "stale":
				expected = strings.Repeat("a", 64)
			case "busy":
				unlock, err := lockTrainingStore(dailyBarrierRoot(cfg))
				if err != nil {
					t.Fatal(err)
				}
				defer unlock()
			case "cancel":
				c, cancel := context.WithCancel(ctx)
				cancel()
				ctx = c
			case "budget":
				c, cancel, work, err := newWorkContext(ctx, cfg.CatchUpWork)
				if err != nil {
					t.Fatal(err)
				}
				defer cancel()
				ctx = c
				if err := workSpend(ctx, "", work.limits.MaxInputBytes, 0); err != nil {
					t.Fatal(err)
				}
			case "reason":
				reason = "invalid\nreason"
			case "changed_config":
				s.cfg.Model.DecisionThreshold += .01
			}
			out, err := s.RetireRelabelStageContext(ctx, expected, reason)
			if err == nil || out.Committed || !reflect.DeepEqual(before, retirementFiles(t, relabelStageRoot(cfg))) {
				t.Fatal("refusal mutated legacy stage", out, err)
			}
			if kind == "cancel" && !errors.Is(err, context.Canceled) || kind == "budget" && !errors.Is(err, ErrWorkBudget) {
				t.Fatal("lost typed refusal", err)
			}
		})
	}
}

func TestRelabelRetirementRejectsCorruptionAndModernIntent(t *testing.T) {
	for _, kind := range []string{"modern", "unacknowledged", "changed_blob", "linked", "unknown_entry", "pointer", "missing_index", "missing_copy"} {
		t.Run(kind, func(t *testing.T) {
			s, cfg, p := retirementReviewedFixture(t)
			root := relabelStageRoot(cfg)
			index := filepath.Join(root, "versions", "000001.json")
			data, err := os.ReadFile(index)
			if err != nil {
				t.Fatal(err)
			}
			var head relabelStageHead
			if json.Unmarshal(data, &head) != nil {
				t.Fatal("fixture head")
			}
			switch kind {
			case "modern":
				err = os.WriteFile(filepath.Join(root, "pending.json"), data, 0600)
			case "unacknowledged":
				head.ReadSHA256 = strings.Repeat("b", 64)
				data, _ = json.Marshal(head)
				err = os.WriteFile(index, data, 0600)
			case "changed_blob":
				err = os.WriteFile(trainingObject(cfg, head.Stage), []byte("changed"), 0600)
			case "linked":
				err = os.Symlink(index, filepath.Join(root, "current.json"))
			case "unknown_entry":
				err = os.WriteFile(filepath.Join(root, "unknown.json"), []byte("{}"), 0600)
			case "pointer":
				err = os.WriteFile(filepath.Join(root, "current.json"), []byte("{}"), 0600)
			case "missing_index":
				err = os.Remove(index)
			case "missing_copy":
				err = os.Remove(researchInputObject(cfg, head.Stage))
			}
			if err != nil {
				t.Fatal(err)
			}
			before := retirementFiles(t, root)
			if _, err := s.InspectRelabelRetirementContext(context.Background()); err == nil {
				t.Fatal("invalid inspection accepted", kind)
			}
			out, err := s.RetireRelabelStageContext(context.Background(), p.ID, "refuse corrupted evidence")
			if err == nil || out.Committed || !reflect.DeepEqual(before, retirementFiles(t, root)) {
				t.Fatal("invalid archive accepted or mutated", kind, out, err)
			}
		})
	}
}

func TestRelabelRetirementCancellationBeforeAndAfterMove(t *testing.T) {
	for _, phase := range []string{"intent retained", "archive committed"} {
		t.Run(phase, func(t *testing.T) {
			s, cfg, p := retirementReviewedFixture(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			s.log = func(line string) {
				if strings.Contains(line, "legacy relabel retirement "+phase) {
					cancel()
				}
			}
			out, err := s.RetireRelabelStageContext(ctx, p.ID, "cancellation boundary")
			committed := phase == "archive committed"
			if !errors.Is(err, context.Canceled) || out.Committed != committed || out.Archived != committed || out.Durable != committed {
				t.Fatal("lost actual commit state", out, err)
			}
			v := maintenanceTerminal(t, cfg)
			if v.last.End.Status != "canceled" || v.last.End.Published || v.last.End.ModelTrained {
				t.Fatal(v.last.End)
			}
			s = NewAIStrategy(cfg, nil)
			retry, err := s.RetireRelabelStageContext(context.Background(), p.ID, "cancellation boundary")
			if err != nil || !retry.Archived || retry.Committed == committed {
				t.Fatal("explicit retry failed", retry, err)
			}
		})
	}
}

func TestRelabelRetirementPreservesSelectedSandboxGeneration(t *testing.T) {
	s, cfg, _ := retirementReviewedFixture(t)
	if err := s.mdl.train([]LabeledBar{trainingTestRow(0), trainingTestRow(1)}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveModelContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	selected := sandboxTestBind(t, s)
	before := retirementFiles(t, filepath.Join(cfg.BaseDir(), "model-admissions"))
	if len(before) == 0 {
		t.Fatal("selection byte-control is empty")
	}
	p, err := s.InspectRelabelRetirementContext(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RetireRelabelStageContext(context.Background(), p.ID, "frozen selection control"); err != nil {
		t.Fatal(err)
	}
	if current := s.SandboxAdmissionStatus(); current.CandidateID != selected.CandidateID || current.State != "bound_for_sandbox_observation" {
		t.Fatal("changed selected generation", current)
	}
	if !reflect.DeepEqual(before, retirementFiles(t, filepath.Join(cfg.BaseDir(), "model-admissions"))) {
		t.Fatal("changed selection bytes")
	}
}

func TestRelabelRetirementProcessHelper(t *testing.T) {
	path, phase := os.Getenv("TRADERTIP_LRR_CONFIG"), os.Getenv("TRADERTIP_LRR_PHASE")
	if path == "" || phase == "" {
		t.Skip("isolated process-death helper")
	}
	raw, err := os.ReadFile(path)
	var cfg Config
	if err != nil || json.Unmarshal(raw, &cfg) != nil {
		t.Fatal(err)
	}
	s := NewAIStrategy(cfg, func(line string) {
		if strings.Contains(line, "legacy relabel retirement "+phase) {
			os.Exit(73)
		}
	})
	_, _ = s.RetireRelabelStageContext(context.Background(), os.Getenv("TRADERTIP_LRR_PROPOSAL"), "process-death boundary")
	t.Fatal("process-death boundary not reached")
}

func TestRelabelRetirementActualDeathReviewAndRetry(t *testing.T) {
	for _, phase := range []string{"intent retained", "archive committed"} {
		t.Run(phase, func(t *testing.T) {
			s, cfg, p := retirementReviewedFixture(t)
			config := filepath.Join(t.TempDir(), "config.json")
			raw, _ := json.Marshal(cfg)
			if err := os.WriteFile(config, raw, 0600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRelabelRetirementProcessHelper$", "-test.count=1")
			cmd.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin", "TMPDIR=/private/tmp", "TRADERTIP_LRR_CONFIG=" + config, "TRADERTIP_LRR_PHASE=" + phase, "TRADERTIP_LRR_PROPOSAL=" + p.ID}
			output, err := cmd.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 73 {
				t.Fatalf("not an actual process death: %v %s", err, output)
			}
			s = NewAIStrategy(cfg, nil)
			if _, err := s.RetireRelabelStageContext(context.Background(), p.ID, "process-death boundary"); !errors.Is(err, ErrDailyResearchReview) {
				t.Fatal("restart bypassed review", err)
			}
			retirementReview(t, s)
			out, err := s.RetireRelabelStageContext(context.Background(), p.ID, "process-death boundary")
			if err != nil || !out.Archived || out.Committed != (phase == "intent retained") {
				t.Fatal("reviewed retry failed", out, err)
			}
		})
	}
}

func TestRelabelRetirementArchiveTamperAndReasonCannotBeHidden(t *testing.T) {
	s, cfg, p := retirementReviewedFixture(t)
	if _, err := s.RetireRelabelStageContext(context.Background(), p.ID, "original reason"); err != nil {
		t.Fatal(err)
	}
	before := retirementFiles(t, legacyRetirementPath(cfg, p.ID))
	if _, err := s.RetireRelabelStageContext(context.Background(), p.ID, "changed reason"); err == nil {
		t.Fatal("changed archived reason accepted")
	}
	if !reflect.DeepEqual(before, retirementFiles(t, legacyRetirementPath(cfg, p.ID))) {
		t.Fatal("failed retry changed archive")
	}
	path := filepath.Join(legacyRetirementPath(cfg, p.ID), "activated.json")
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.InspectRetiredRelabelContext(context.Background(), p.ID); err == nil {
		t.Fatal("changed archive verified")
	}
	var nilStrategy *AIStrategy
	if _, err := nilStrategy.InspectRelabelRetirementContext(context.Background()); err == nil {
		t.Fatal("nil inspection accepted")
	}
	if _, err := nilStrategy.RetireRelabelStageContext(context.Background(), p.ID, "nil"); err == nil {
		t.Fatal("nil retirement accepted")
	}
	if _, err := s.InspectRetiredRelabelContext(context.Background(), "../escape"); err == nil {
		t.Fatal("path escape accepted")
	}
}

func TestRelabelRetirementRechecksBeforeMoveAndNeverReplacesArchive(t *testing.T) {
	for _, fault := range []string{"changed_after_intent", "existing_archive", "linked_archive_parent"} {
		t.Run(fault, func(t *testing.T) {
			s, cfg, p := retirementReviewedFixture(t)
			destination := legacyRetirementPath(cfg, p.ID)
			var sentinel string
			switch fault {
			case "changed_after_intent":
				s.log = func(line string) {
					if strings.Contains(line, "legacy relabel retirement intent retained") {
						if err := os.WriteFile(filepath.Join(relabelStageRoot(cfg), "activated.json"), []byte("{}"), 0600); err != nil {
							t.Fatal(err)
						}
					}
				}
			case "existing_archive":
				if err := os.MkdirAll(destination, 0700); err != nil {
					t.Fatal(err)
				}
				sentinel = filepath.Join(destination, "preserve.txt")
				if err := os.WriteFile(sentinel, []byte("existing archive"), 0600); err != nil {
					t.Fatal(err)
				}
			case "linked_archive_parent":
				if err := os.Symlink(t.TempDir(), filepath.Join(cfg.BaseDir(), "models", "relabel-retired")); err != nil {
					t.Fatal(err)
				}
			}
			out, err := s.RetireRelabelStageContext(context.Background(), p.ID, "must not replace or move changed evidence")
			if err == nil || out.Committed {
				t.Fatal("unsafe move accepted", out, err)
			}
			if _, err := os.Stat(relabelStageRoot(cfg)); err != nil {
				t.Fatal("original stage lost", err)
			}
			if sentinel != "" {
				raw, err := os.ReadFile(sentinel)
				if err != nil || string(raw) != "existing archive" {
					t.Fatal("existing archive changed", err)
				}
			}
		})
	}
}

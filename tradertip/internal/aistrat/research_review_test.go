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

func researchReviewFixture(t *testing.T) (*AIStrategy, Config, time.Time) {
	t.Helper()
	cfg := trainingTestConfig(t)
	s := NewAIStrategy(cfg, nil)
	day := forecastDate(time.Now()).AddDate(0, 0, -1)
	ctx := withResearchCapture(context.Background(), newResearchCapture(cfg))
	job, ack, err := s.beginDailyJob(ctx, day, "classifier")
	if err != nil || ack {
		t.Fatal("synthetic review start", ack, err)
	}
	path := filepath.Join(cfg.BaseDir(), "raw", "SYNTH.txt")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("synthetic observed bytes\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := trainingReadContext(ctx, path, 1024); err != nil {
		t.Fatal(err)
	}
	job.release() // An interrupted attempt, never a claimed completion.
	if _, _, err := s.beginDailyJob(context.Background(), day, "classifier"); !errors.Is(err, ErrDailyResearchReview) {
		t.Fatal("unreviewed interrupted job was not held", err)
	}
	return s, cfg, day
}

func mustResearchReview(t *testing.T, s *AIStrategy) ResearchReviewReport {
	t.Helper()
	v, err := s.InspectResearchReviewContext(context.Background())
	if err != nil || !v.EligibleForAbandonment || !trainingDigest(v.ID) || v.OriginalSuccessInferred || v.WorkerLivenessAttested || v.OwnerAuthenticated || v.ExecutionAuthorized || v.LiveApproved {
		t.Fatal("invalid explicit research proposal", err, v)
	}
	return v
}

func TestResearchReviewExplicitAbandonPreservesHistoryAndAllowsNewAttempt(t *testing.T) {
	s, cfg, day := researchReviewFixture(t)
	head := filepath.Join(dailyJobRoot(cfg, day), "current.json")
	before, err := os.ReadFile(head)
	if err != nil {
		t.Fatal(err)
	}
	proposal := mustResearchReview(t, s)
	if proposal.State != "ready_for_explicit_abandonment" || proposal.Evidence.Reads < 1 || proposal.Evidence.CheckpointSealed {
		t.Fatal("unfinished prefix mislabeled", proposal)
	}
	afterInspect, _ := os.ReadFile(head)
	if !bytes.Equal(before, afterInspect) {
		t.Fatal("inspection rewrote history")
	}
	result, err := s.AbandonResearchReviewContext(context.Background(), proposal.ID, "reviewed synthetic interrupted attempt")
	if err != nil || result.State != "abandoned_without_success" || result.OriginalSuccessInferred || result.ExecutionAuthorized || result.LiveApproved {
		t.Fatal("explicit abandonment failed or granted authority", err, result)
	}
	after, _ := os.ReadFile(head)
	if !bytes.Equal(before, after) {
		t.Fatal("abandonment rewrote original day history")
	}
	if _, err := s.AbandonResearchReviewContext(context.Background(), proposal.ID, "reviewed synthetic interrupted attempt"); err == nil {
		t.Fatal("same local decision replayed as a new abandonment")
	}
	ctx := withResearchCapture(context.Background(), newResearchCapture(cfg))
	job, ack, err := s.beginDailyJob(ctx, day, "classifier")
	if err != nil || ack {
		t.Fatal("new reviewed attempt did not start", ack, err)
	}
	if job.view.start.Start.ReviewID != result.PendingDecisionID || job.view.start.Attempt == proposal.Evidence.Attempt {
		t.Fatal("new attempt reused or lost exact review boundary")
	}
	if err := job.finish(ctx, &CatchUpReport{WorkflowComplete: true, Phase: "classifier"}, nil); err != nil {
		t.Fatal("new attempt terminal", err)
	}
	view, err := readDailyJob(context.Background(), cfg, day, true)
	if err != nil || view.last.Kind != "terminal" || view.last.End.Status != "completed" {
		t.Fatal("new journal lost reviewed transition", err)
	}
	barrier, err := readDailyBarrier(context.Background(), cfg)
	if err != nil || barrier.ReviewSequence != 1 || barrier.ReviewID != result.PendingDecisionID {
		t.Fatal("ordinary terminal dropped review history", err)
	}
	later := day.AddDate(0, 0, 1)
	ctx = withResearchCapture(context.Background(), newResearchCapture(cfg))
	other, _, err := s.beginDailyJob(ctx, later, "classifier")
	if err != nil {
		t.Fatal("review incorrectly blocked another date", err)
	}
	if err := other.finish(ctx, &CatchUpReport{WorkflowComplete: true, Phase: "classifier"}, nil); err != nil {
		t.Fatal(err)
	}
	barrier, _ = readDailyBarrier(context.Background(), cfg)
	if barrier.ReviewID != result.PendingDecisionID {
		t.Fatal("cross-day attempt lost global review chain")
	}
}

func TestResearchReviewArchivesOnlyUnacknowledgedCheckpointEvent(t *testing.T) {
	s, cfg, day := researchReviewFixture(t)
	ctx := context.Background()
	p := mustResearchReview(t, s)
	root := researchCheckpointRoot(cfg, day, p.Evidence.Attempt)
	head, headID, err := researchCheckpointHeadContext(ctx, cfg, day, p.Evidence.Attempt, p.Evidence.StartID)
	if err != nil {
		t.Fatal(err)
	}
	event, err := json.Marshal(researchCheckpointNode{
		Version: 1, Start: head.Start, Sequence: head.Count + 1, Parent: head.Last,
		Path: "raw/absent.txt", Kind: "file", Read: researchReadVersion{State: "absent", Reads: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	tail := researchCheckpointNodePath(root, head.Count+1)
	if err := os.WriteFile(tail, event, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.InspectResearchReviewContext(ctx); err == nil {
		t.Fatal("ordinary review silently ignored the extra event")
	}
	if _, err := s.ArchiveUnacknowledgedResearchEvent(ctx, strings.Repeat("a", 64)); err == nil {
		t.Fatal("stale hash accepted")
	}
	id := trainingHash(event)
	expectedArchive := filepath.Join(root, "unacknowledged-"+id+".json")
	if err := os.Link(tail, expectedArchive); err != nil {
		t.Fatal(err)
	}
	archive, err := s.ArchiveUnacknowledgedResearchEvent(ctx, id)
	if err != nil || archive != expectedArchive {
		t.Fatal("could not finish interrupted archive operation", archive, err)
	}
	saved, err := os.ReadFile(archive)
	if err != nil || !bytes.Equal(saved, event) {
		t.Fatal("unacknowledged event was not preserved", err)
	}
	if _, err := os.Stat(tail); !os.IsNotExist(err) {
		t.Fatal("unacknowledged event remains in the active index", err)
	}
	if _, current, err := researchCheckpointHeadContext(ctx, cfg, day, head.Attempt, head.Start); err != nil || current != headID {
		t.Fatal("archiving an event rewrote the acknowledged head", err)
	}
	review := mustResearchReview(t, s)
	if review.ID != p.ID || review.Evidence.Reads != p.Evidence.Reads {
		t.Fatal("unacknowledged read changed the review evidence", review)
	}
	result, err := s.AbandonResearchReviewContext(ctx, review.ID, "interrupted checkpoint append")
	if err != nil || result.State != "abandoned_without_success" || result.OriginalSuccessInferred {
		t.Fatal("explicit review failed", result, err)
	}
}

func TestResearchReviewStaleProposalReasonAndActiveWriterRefused(t *testing.T) {
	s, cfg, _ := researchReviewFixture(t)
	p := mustResearchReview(t, s)
	for _, reason := range []string{"", " leading", "line\nbreak", strings.Repeat("x", 513)} {
		if _, err := s.AbandonResearchReviewContext(context.Background(), p.ID, reason); err == nil {
			t.Fatal("invalid reason accepted")
		}
	}
	unlock, err := lockTrainingStore(dailyBarrierRoot(cfg))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AbandonResearchReviewContext(context.Background(), p.ID, "active writer control"); err == nil {
		unlock()
		t.Fatal("review bypassed active kernel writer")
	}
	unlock()
	s.cfg.Model.DecisionThreshold += .01
	if _, err := s.AbandonResearchReviewContext(context.Background(), p.ID, "stale configuration"); err == nil {
		t.Fatal("stale proposal accepted")
	}
	if _, err := os.Stat(filepath.Join(researchReviewRoot(cfg), "events")); !os.IsNotExist(err) {
		t.Fatal("failed review created committed sequence", err)
	}
}

func TestResearchReviewCanceledAndBudgetRefusalLeaveBarrier(t *testing.T) {
	s, cfg, _ := researchReviewFixture(t)
	p := mustResearchReview(t, s)
	path := filepath.Join(dailyBarrierRoot(cfg), "current.json")
	before, _ := os.ReadFile(path)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.InspectResearchReviewContext(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled inspection cause lost", err)
	}
	if _, err := s.AbandonResearchReviewContext(ctx, p.ID, "canceled request"); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled review cause lost", err)
	}
	limits := DefaultWorkLimits()
	limits.MaxInputFiles = 1
	bounded, stop, _, err := newWorkContext(context.Background(), limits)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if _, err := s.AbandonResearchReviewContext(bounded, p.ID, "small budget"); !errors.Is(err, ErrWorkBudget) {
		t.Fatal("resource refusal cause lost", err)
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Fatal("canceled/resource request mutated barrier")
	}
	if _, err := s.AbandonResearchReviewContext(context.Background(), p.ID, "resource classification after completed review"); err != nil {
		t.Fatal(err)
	}
	b, err := readDailyBarrier(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	// Exercise refusal at different metadata/checkpoint depths, without guessing
	// an implementation-specific number of files or changing financial limits.
	completed := false
	for allowance := 1; allowance <= 32; allowance++ {
		limits := DefaultWorkLimits()
		limits.MaxInputFiles = allowance
		ctx, cancel, _, err := newWorkContext(context.Background(), limits)
		if err != nil {
			t.Fatal(err)
		}
		err = checkDailyBarrier(ctx, cfg, b)
		cancel()
		if err == nil {
			completed = true
			break
		}
		if !errors.Is(err, ErrWorkBudget) {
			t.Fatal("bounded reviewed-state verification mislabeled a resource refusal", allowance, err)
		}
	}
	if !completed {
		t.Fatal("small fixed fixture never verified within the bounded test allowance")
	}
}

func TestResearchReviewMissingOrChangedInputsCannotBeAcknowledged(t *testing.T) {
	for _, kind := range []string{"checkpoint", "copy", "legacy", "foreign"} {
		t.Run(kind, func(t *testing.T) {
			s, cfg, day := researchReviewFixture(t)
			p := mustResearchReview(t, s)
			switch kind {
			case "checkpoint":
				if err := os.Remove(filepath.Join(researchCheckpointRoot(cfg, day, p.Evidence.Attempt), "current.json")); err != nil {
					t.Fatal(err)
				}
			case "copy":
				prefix, _, _, err := readResearchCheckpointContext(context.Background(), cfg, day, p.Evidence.Attempt, p.Evidence.StartID)
				if err != nil {
					t.Fatal(err)
				}
				found := false
				for _, e := range prefix.Entries {
					for _, v := range e.Versions {
						if v.State == "read" && v.SHA256 != "" {
							if err := os.WriteFile(researchInputObject(cfg, v.SHA256), []byte("corrupt"), 0600); err != nil {
								t.Fatal(err)
							}
							found = true
							break
						}
					}
					if found {
						break
					}
				}
				if !found {
					t.Fatal("fixture lacks actual copied bytes")
				}
			case "legacy":
				legacy := cfg.Clone()
				legacy.Storage.Path = t.TempDir()
				s = NewAIStrategy(legacy, nil)
				job, _, err := s.beginDailyJob(context.Background(), day, "classifier")
				if err != nil {
					t.Fatal(err)
				}
				job.release()
			case "foreign":
				foreign := cfg.Clone()
				foreign.Storage.Path = t.TempDir()
				s = NewAIStrategy(foreign, nil)
			}
			if _, err := s.AbandonResearchReviewContext(context.Background(), p.ID, "invalid evidence must stay held"); err == nil {
				t.Fatal("missing/foreign evidence acknowledged")
			}
		})
	}
}

func TestResearchReviewIndexedCancellationRequiresExactRetry(t *testing.T) {
	s, cfg, day := researchReviewFixture(t)
	p := mustResearchReview(t, s)
	ctx, cancel := context.WithCancel(context.Background())
	s.log = func(line string) {
		if strings.Contains(line, "research review decision indexed") {
			cancel()
		}
	}
	const reason = "explicit interrupted commit"
	if _, err := s.AbandonResearchReviewContext(ctx, p.ID, reason); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled indexed review committed or lost cause", err)
	}
	s.log = func(string) {}
	pending := mustResearchReview(t, s)
	if pending.State != "commit_pending" || pending.ID != p.ID || !trainingDigest(pending.PendingDecisionID) {
		t.Fatal("pending explicit decision lost", pending)
	}
	raw, _ := json.Marshal(pending)
	var inspectable map[string]any
	if json.Unmarshal(raw, &inspectable) != nil || inspectable["pending_reason"] != reason {
		t.Fatal("read-only pending report cannot recover the exact required retry reason")
	}
	if _, _, err := s.beginDailyJob(context.Background(), day.AddDate(0, 0, 1), "classifier"); !errors.Is(err, ErrDailyResearchReview) {
		t.Fatal("ordinary worker bypassed partial review commit", err)
	}
	if _, err := s.AbandonResearchReviewContext(context.Background(), p.ID, "different reason"); err == nil {
		t.Fatal("pending decision replaced")
	}
	result, err := s.AbandonResearchReviewContext(context.Background(), p.ID, reason)
	if err != nil || result.PendingDecisionID != pending.PendingDecisionID {
		t.Fatal("exact pending retry failed", err)
	}
	barrier, err := readDailyBarrier(context.Background(), cfg)
	if err != nil || barrier.State != "reviewed" || barrier.ReviewSequence != 1 {
		t.Fatal("pending decision not committed exactly once", err)
	}
}

func TestResearchReviewRollbackTailAndCorruptionKeepNewJobsHeld(t *testing.T) {
	for _, kind := range []string{"rollback", "tail", "decision", "lost_index", "lost_barrier"} {
		t.Run(kind, func(t *testing.T) {
			s, cfg, day := researchReviewFixture(t)
			proposal := mustResearchReview(t, s)
			path := filepath.Join(dailyBarrierRoot(cfg), "current.json")
			old, _ := os.ReadFile(path)
			r, err := s.AbandonResearchReviewContext(context.Background(), proposal.ID, "corruption control")
			if err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "rollback":
				err = os.WriteFile(path, old, 0600)
			case "tail":
				err = os.WriteFile(researchReviewIndex(cfg, 2), []byte(r.PendingDecisionID+"\n"), 0600)
			case "decision":
				err = os.WriteFile(researchReviewObject(cfg, r.PendingDecisionID), []byte("changed"), 0600)
			case "lost_index":
				err = os.Remove(researchReviewIndex(cfg, 1))
			case "lost_barrier":
				err = os.Remove(path)
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := s.beginDailyJob(context.Background(), day.AddDate(0, 0, 1), "classifier"); !errors.Is(err, ErrDailyResearchReview) {
				t.Fatal("uncertain review history permitted new work", err)
			}
		})
	}
}

func TestResearchReviewDoesNotChangeSelectedGenerationOrWeights(t *testing.T) {
	s, cfg, _ := researchReviewFixture(t)
	// Only set a synthetic classifier for this explicitly selected observation
	// generation; the review itself must never fit, replace or select it.
	s.mdl.mu.Lock()
	s.mdl.trained, s.mdl.featureSchema, s.mdl.buyBase, s.mdl.calibT = true, DenseFeatureSchema, 2, 1
	s.mdl.generation++
	s.mdl.mu.Unlock()
	selected := sandboxTestBind(t, s)
	before, err := s.SnapshotParameters()
	if err != nil {
		t.Fatal(err)
	}
	proposal := mustResearchReview(t, s)
	if _, err := s.AbandonResearchReviewContext(context.Background(), proposal.ID, "research-only decision"); err != nil {
		t.Fatal(err)
	}
	after, err := s.SnapshotParameters()
	if err != nil || before.Info().ID != after.Info().ID || s.SandboxAdmissionStatus().GenerationID != selected.GenerationID || s.SandboxAdmissionStatus().ExecutionAuthorized || s.EODRuns() != 0 {
		t.Fatal("review mutated models, local training count or Sandbox generation", err)
	}
	if _, err := os.Stat(sandboxReleasePath(sandboxReleaseRoot(cfg, sandboxTestScope()), 2)); !os.IsNotExist(err) {
		t.Fatal("review selected a new generation", err)
	}
}

func TestResearchReviewCannotResetInheritedChainAfterLostHead(t *testing.T) {
	s, cfg, _ := researchReviewFixture(t)
	proposal := mustResearchReview(t, s)
	if _, err := s.AbandonResearchReviewContext(context.Background(), proposal.ID, "head loss control"); err != nil {
		t.Fatal(err)
	}
	prior, err := readDailyBarrier(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dailyBarrierRoot(cfg), "current.json")); err != nil {
		t.Fatal(err)
	}
	if err := saveDailyBarrier(cfg, prior, dailyJobBarrier{State: "terminal", Day: prior.Day, Attempt: prior.Attempt, Event: prior.Event, Outcome: "failed"}); err == nil {
		t.Fatal("ordinary writer recreated a missing barrier without review history")
	}
}

func TestResearchReviewProcessHelper(t *testing.T) {
	config := os.Getenv("TRADERTIP_REVIEW_TEST_CONFIG")
	if config == "" {
		t.Skip("explicit isolated research review child only")
	}
	if filepath.Base(config) != "research-config.json" {
		t.Fatal("isolated named configuration required")
	}
	cfg, err := Load(config)
	if err != nil {
		t.Fatal(err)
	}
	phase := os.Getenv("TRADERTIP_REVIEW_TEST_PHASE")
	s := NewAIStrategy(cfg, nil)
	if phase == "partial_phase" {
		raw, _ := cfg.Dir("raw")
		for i := 1; i <= 3; i++ {
			writeWSDay(t, raw, forecastDate(time.Now()).AddDate(0, 0, -i), "SBER", vsDay(100+float64(i)))
		}
		ctx := withResearchCapture(context.Background(), newResearchCapture(cfg))
		job, _, err := s.beginDailyJob(ctx, forecastDate(time.Now()), "classifier")
		if err != nil {
			t.Fatal(err)
		}
		defer job.release()
		r := s.catchUpClassifierThroughContext(ctx, nil)
		if r.Error != "" || !r.Published || !r.ModelTrained {
			t.Fatal("actual synthetic phase did not commit", r)
		}
		os.Exit(73)
	}
	s.log = func(line string) {
		if phase == "object" && strings.Contains(line, "research review object retained") || phase == "index" && strings.Contains(line, "research review decision indexed") || phase == "commit" && strings.Contains(line, "research review abandonment committed") {
			os.Exit(73)
		}
	}
	_, err = s.AbandonResearchReviewContext(context.Background(), os.Getenv("TRADERTIP_REVIEW_TEST_PROPOSAL"), "explicit process review")
	t.Fatal("intended review crash boundary not reached", err)
}

func researchReviewChild(t *testing.T, cfg Config, phase, proposal string) {
	t.Helper()
	config := filepath.Join(t.TempDir(), "research-config.json")
	raw, _ := json.Marshal(cfg)
	if err := os.WriteFile(config, raw, 0600); err != nil {
		t.Fatal(err)
	}
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-test.run=^TestResearchReviewProcessHelper$", "-test.v")
	cmd.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin", "TMPDIR=/private/tmp", "TRADERTIP_REVIEW_TEST_CONFIG=" + config, "TRADERTIP_REVIEW_TEST_PHASE=" + phase, "TRADERTIP_REVIEW_TEST_PROPOSAL=" + proposal}
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 73 {
		t.Fatalf("actual review subprocess did not reach crash boundary: %v\n%s", err, out)
	}
}

func TestResearchReviewProcessDeathAndExactExplicitRetry(t *testing.T) {
	for _, phase := range []string{"object", "index", "commit"} {
		t.Run(phase, func(t *testing.T) {
			s, cfg, day := researchReviewFixture(t)
			p := mustResearchReview(t, s)
			before, _ := os.ReadFile(filepath.Join(dailyJobRoot(cfg, day), "current.json"))
			researchReviewChild(t, cfg, phase, p.ID)
			restarted := NewAIStrategy(cfg, nil)
			if phase != "commit" {
				r, err := restarted.AbandonResearchReviewContext(context.Background(), p.ID, "explicit process review")
				if err != nil || r.State != "abandoned_without_success" {
					t.Fatal("explicit retry after process death failed", err)
				}
			} else if _, err := restarted.AbandonResearchReviewContext(context.Background(), p.ID, "explicit process review"); err == nil {
				t.Fatal("committed decision replayed")
			}
			after, _ := os.ReadFile(filepath.Join(dailyJobRoot(cfg, day), "current.json"))
			if !bytes.Equal(before, after) {
				t.Fatal("crash/retry rewrote original attempt")
			}
			b, err := readDailyBarrier(context.Background(), cfg)
			if err != nil || b.State != "reviewed" || b.ReviewSequence != 1 {
				t.Fatal("review did not recover exactly once", err)
			}
		})
	}
}

func TestResearchReviewActualCommittedPhasePreservedAfterProcessDeath(t *testing.T) {
	cfg := checkpointFixtureConfig(t.TempDir())
	researchReviewChild(t, cfg, "partial_phase", "")
	s := NewAIStrategy(cfg, nil)
	p := mustResearchReview(t, s)
	if p.Evidence.CurrentModels.Model == "" || p.Evidence.OriginallyDeclared.Classifier != "" {
		t.Fatal("forensic report lost actual committed phase", p.Evidence)
	}
	before := catchUpView(t, cfg).id
	if _, err := s.AbandonResearchReviewContext(context.Background(), p.ID, "partial classifier preserved, research abandoned"); err != nil {
		t.Fatal(err)
	}
	if catchUpView(t, cfg).id != before || s.Trained() {
		t.Fatal("review rewrote or loaded saved models")
	}
	restarted, err := StartAIStrategyContext(context.Background(), cfg, nil)
	if err != nil {
		t.Fatal("separate normal startup could not load preserved phase", err)
	}
	defer restarted.FlushRecordingContext(context.Background())
	if !restarted.Trained() || catchUpView(t, cfg).id != before || restarted.EODRuns() != 0 {
		t.Fatal("startup lost preserved classifier or invented training")
	}
}

func TestResearchReviewChangedEvidenceAfterIndexCannotCommit(t *testing.T) {
	s, cfg, day := researchReviewFixture(t)
	p := mustResearchReview(t, s)
	s.log = func(line string) {
		if strings.Contains(line, "research review decision indexed") {
			path := filepath.Join(researchCheckpointRoot(cfg, day, p.Evidence.Attempt), "current.json")
			if err := os.WriteFile(path, []byte("unexpected concurrent change"), 0600); err != nil {
				t.Error(err)
			}
		}
	}
	if _, err := s.AbandonResearchReviewContext(context.Background(), p.ID, "refuse an external change"); err == nil {
		t.Fatal("changed input proof was certified after indexing")
	}
	b, err := readDailyBarrier(context.Background(), cfg)
	if err != nil || b.State == "reviewed" || b.ReviewSequence != 0 {
		t.Fatal("changed evidence advanced the committed review head", err)
	}
	if _, _, err := s.beginDailyJob(context.Background(), day.AddDate(0, 0, 1), "classifier"); !errors.Is(err, ErrDailyResearchReview) {
		t.Fatal("uncertain pending decision permitted ordinary work", err)
	}
}

func TestResearchReviewExactBarrierBytesSurviveValidJSONFormatting(t *testing.T) {
	s, cfg, _ := researchReviewFixture(t)
	path := filepath.Join(dailyBarrierRoot(cfg), "current.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var formatted bytes.Buffer
	if err := json.Indent(&formatted, raw, "", "  "); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(formatted.Bytes(), '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	p := mustResearchReview(t, s)
	actual, _ := os.ReadFile(path)
	if p.Evidence.BarrierSHA256 != trainingHash(actual) {
		t.Fatal("proposal fingerprints reconstructed JSON instead of actual barrier bytes")
	}
	if _, err := s.AbandonResearchReviewContext(context.Background(), p.ID, "valid noncanonical metadata formatting"); err != nil {
		t.Fatal("valid existing metadata cannot be explicitly reviewed", err)
	}
}

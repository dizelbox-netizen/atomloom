package aistrat

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func dailyJobFixture(t *testing.T) (*AIStrategy, Config, time.Time) {
	t.Helper()
	s, cfg := catchUpAtomicFixture(t)
	if err := s.ReopenDay(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.FlushRecordingContext(context.Background()) })
	return s, cfg, forecastDate(time.Now()).AddDate(0, 0, -1)
}

func TestDailyJobResourceStatusUsesCurrentAttemptLimits(t *testing.T) {
	s, _, _ := dailyJobFixture(t)
	s.cfg.CatchUpWork.MaxRows = 500
	ctx, cancel, work, err := s.workerContext(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	day := forecastDate(time.Now())
	_, err = s.runWorkerResearchAt(ctx, work, "startup_profiles", day, func(ctx context.Context, _ *CatchUpReport) error {
		if err := workSpend(ctx, "", 0, 500-work.snapshot().Rows); err != nil {
			return err
		}
		return workSpend(ctx, "", 0, 1)
	})
	if !errors.Is(err, ErrWorkBudget) {
		t.Fatal("fixture did not reach the row limit", err)
	}
	status := s.DailyResearchStatus(context.Background(), day)
	if status.State != "deferred" || status.Issue != "resource_deferred" || status.Mode != "startup_profiles" ||
		status.ResourceLimits == nil || status.ResourceLimits.MaxRows != 500 ||
		status.ResourceUsage == nil || status.ResourceUsage.Rows != 500 {
		t.Fatalf("missing measurements from the current attempt: %+v", status)
	}
}

func TestDailyJobLegacyCanceledAttemptPersistsEvidence(t *testing.T) {
	s, cfg, day := dailyJobFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	staged := false
	s.log = func(line string) {
		if strings.Contains(line, "catch-up staged day") {
			staged = true
			cancel()
		}
	}
	if err := s.ResearchDayContext(ctx, day); !staged || !errors.Is(err, context.Canceled) {
		t.Fatal("causal cancellation not exercised", staged, err)
	}
	path := filepath.Join(cfg.BaseDir(), "research-jobs", day.Format("2006/01/02"), "current.json")
	if _, err := os.Stat(path); err != nil {
		t.Fatal("actual canceled daily workflow left no durable per-attempt evidence", err)
	}
}

func TestDailyJobSealedCompletionSurvivesNewExecutable(t *testing.T) {
	s, cfg, day := dailyJobFixture(t)
	ctx := context.Background()
	if err := s.ResearchDayContext(ctx, day); err != nil {
		t.Fatal(err)
	}
	original, err := readDailyJob(ctx, cfg, day, true)
	if err != nil || original.last.End.Status != "completed" || !original.last.End.InputsComplete {
		t.Fatalf("test requires a sealed completed day: %v", err)
	}
	dailyBinaryCache.Lock()
	previous := dailyBinaryCache.id
	dailyBinaryCache.id = strings.Repeat("b", 64)
	dailyBinaryCache.Unlock()
	t.Cleanup(func() {
		dailyBinaryCache.Lock()
		dailyBinaryCache.id = previous
		dailyBinaryCache.Unlock()
	})
	if err := s.ResearchDayContext(ctx, day); err != nil {
		t.Fatal(err)
	}
	after, err := readDailyJob(ctx, cfg, day, true)
	if err != nil || after.head != original.head || after.start.Start.NamedBinarySHA256 != previous || s.EODRuns() != 1 {
		t.Fatalf("new executable did not preserve the verified historical day: %v", err)
	}
	s.cfg.Model.DecisionThreshold += 0.01
	if err := s.ResearchDayContext(ctx, day); !errors.Is(err, ErrDailyResearchReview) {
		t.Fatalf("configuration change bypassed review: %v", err)
	}
}

func TestDailyJobWorkflowCancellationRetryAndDurableDuplicate(t *testing.T) {
	s, cfg, day := dailyJobFixture(t)
	before := catchUpView(t, cfg).id
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.log = func(line string) {
		if strings.Contains(line, "catch-up staged day") {
			cancel()
		}
	}
	if err := s.ResearchDayContext(ctx, day); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation lost", err)
	}
	view, err := readDailyJob(context.Background(), cfg, day, true)
	if err != nil || view.head.Count != 2 || view.last.End.Status != "canceled" || catchUpView(t, cfg).id != before {
		t.Fatal("canceled attempt not retained", err, view)
	}
	first := view.head.Last
	start := view.start
	if !trainingDigest(start.Start.NamedBinarySHA256) || len(start.Start.Source.Files) != 1 || start.Start.Source.Rows == 0 {
		t.Fatal("start lacks code/config/source metadata")
	}
	s.log = func(string) {}
	if err := s.ResearchDayContext(context.Background(), day); err != nil {
		t.Fatal("unchanged retry failed", err)
	}
	complete, err := readDailyJob(context.Background(), cfg, day, true)
	if err != nil || complete.head.Count != 4 || complete.last.End.Status != "completed" || !complete.last.End.SourceRechecked {
		t.Fatal("completed retry not journaled", err, complete)
	}
	if _, err := readDailyJobObject(context.Background(), dailyJobRoot(cfg, day), first); err != nil {
		t.Fatal("failed attempt was overwritten", err)
	}
	head, model := complete.head, s.mdl
	if err := s.ResearchDayContext(context.Background(), day); err != nil {
		t.Fatal("durable duplicate not recognized", err)
	}
	again, _ := readDailyJob(context.Background(), cfg, day, true)
	if again.head != head || s.mdl != model || s.EODRuns() != 1 {
		t.Fatal("duplicate retrained or changed immutable history")
	}
	// A new strategy instance restores no controller memory; persisted evidence is
	// still the gate. Its models are loaded from the committed stores.
	restarted := NewAIStrategy(cfg, nil)
	if err := restarted.ResearchDayContext(context.Background(), day); err == nil {
		t.Fatal("unopened recorder should remain required")
	}
	if err := s.FlushRecordingContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := restarted.OpenContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer restarted.FlushRecordingContext(context.Background())
	loadedModel, loadedRuns := restarted.mdl, restarted.EODRuns()
	if err := restarted.ResearchDayContext(context.Background(), day); err != nil {
		t.Fatal("restart duplicate gate", err, "expected", complete.last.End.After, "observed", restarted.dailyModelReferences())
	}
	after, _ := readDailyJob(context.Background(), cfg, day, true)
	if after.head != head || restarted.mdl != loadedModel || restarted.EODRuns() != loadedRuns {
		t.Fatal("restart replayed completed daily work")
	}
}

func TestDailyJobChangedSourceAndUnfinishedAttemptPersistReview(t *testing.T) {
	for _, kind := range []string{"source", "unfinished", "config", "model"} {
		t.Run(kind, func(t *testing.T) {
			s, cfg, day := dailyJobFixture(t)
			job, ack, err := s.beginDailyJob(context.Background(), day, "civil_day")
			if err != nil || ack {
				t.Fatal(err)
			}
			if kind == "unfinished" {
				job.release()
			} else {
				if err := job.finish(context.Background(), &CatchUpReport{Phase: "fixture", WorkflowComplete: true}, nil); err != nil {
					t.Fatal(err)
				}
			}
			switch kind {
			case "source":
				path := filepath.Join(cfg.BaseDir(), "raw", day.Format("2006/01/02"), "SBER.txt")
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, append(raw, '\n'), 0600); err != nil {
					t.Fatal(err)
				}
			case "config":
				s.cfg.Model.DecisionThreshold += 0.01
			case "model":
				s.modelStorageID = strings.Repeat("1", 64)
			}
			before := catchUpView(t, cfg).id
			if _, _, err := s.beginDailyJob(context.Background(), day, "civil_day"); !errors.Is(err, ErrDailyResearchReview) {
				t.Fatal("uncertainty did not require review", err)
			}
			view, err := readDailyJob(context.Background(), cfg, day, true)
			if err != nil || view.last.Kind != "review" {
				t.Fatal("review not durably recorded", err, view)
			}
			head := view.head
			if _, _, err := NewAIStrategy(cfg, nil).beginDailyJob(context.Background(), day, "civil_day"); !errors.Is(err, ErrDailyResearchReview) {
				t.Fatal("restart cleared review", err)
			}
			after, _ := readDailyJob(context.Background(), cfg, day, true)
			if after.head != head || catchUpView(t, cfg).id != before {
				t.Fatal("refusal mutated history/model")
			}
		})
	}
}

func TestDailyJobRetriesOnlyVerifiedAppendsAfterCleanCancellation(t *testing.T) {
	for _, scenario := range []struct {
		name             string
		correctOldPrice  bool
		published        bool
		removeSavedInput bool
	}{
		{name: "append closed row"},
		{name: "past price corrected", correctOldPrice: true},
		{name: "published before cancellation", published: true},
		{name: "old bytes unavailable", removeSavedInput: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			s, cfg, day := dailyJobFixture(t)
			ctx := withResearchCapture(context.Background(), newResearchCapture(cfg))
			job, _, err := s.beginDailyJob(ctx, day, "civil_day")
			if err != nil {
				t.Fatal(err)
			}
			old := job.view.start.Start.Source
			attempt := job.view.start.Attempt
			if err := job.finish(ctx, &CatchUpReport{Phase: "classifier", Published: scenario.published}, context.Canceled); !errors.Is(err, context.Canceled) {
				t.Fatal("fixture did not record the cancellation", err)
			}
			previous, err := readDailyJob(ctx, cfg, day, true)
			if err != nil || !previous.last.End.InputsComplete {
				t.Fatal("fixture lacks a sealed record", err)
			}
			closes := vsDay(101)
			if scenario.correctOldPrice {
				closes[0] *= 1.001
			}
			writeWSDay(t, filepath.Join(cfg.BaseDir(), "raw"), day, "SBER", append(closes, closes[len(closes)-1]))
			if scenario.removeSavedInput {
				for _, digest := range old.Files {
					if err := os.Remove(researchInputObject(cfg, digest)); err != nil {
						t.Fatal(err)
					}
				}
			}
			ctx = withResearchCapture(context.Background(), newResearchCapture(cfg))
			retry, ack, err := s.beginDailyJob(ctx, day, "civil_day")
			if scenario.correctOldPrice || scenario.published || scenario.removeSavedInput {
				if !errors.Is(err, ErrDailyResearchReview) || retry != nil || ack {
					t.Fatal("unverified change passed the barrier", err)
				}
				return
			}
			if err != nil || retry == nil || ack {
				t.Fatal("verified append did not start a new attempt", err)
			}
			defer retry.release()
			start := retry.view.start
			if start.Attempt == attempt || start.Parent != previous.head.Last || start.Start.Source.Rows != old.Rows+1 || start.Start.ReviewID != "" {
				t.Fatal("retry did not preserve the previous outcome and revised source")
			}
			if err := retry.finish(ctx, &CatchUpReport{Phase: "fixture", WorkflowComplete: true}, nil); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestDailyJobCorruptMissingAndForeignEvidenceRefused(t *testing.T) {
	for _, kind := range []string{"head_missing", "activation_missing", "bad_head", "foreign", "bad_object", "linked", "future_version"} {
		t.Run(kind, func(t *testing.T) {
			s, cfg, day := dailyJobFixture(t)
			job, _, err := s.beginDailyJob(context.Background(), day, "civil_day")
			if err != nil {
				t.Fatal(err)
			}
			job.release()
			root := dailyJobRoot(cfg, day)
			headPath := filepath.Join(root, "current.json")
			raw, _ := os.ReadFile(headPath)
			switch kind {
			case "head_missing":
				err = os.Remove(headPath)
			case "activation_missing":
				err = os.Remove(filepath.Join(root, "activated.json"))
			case "bad_head":
				err = os.WriteFile(headPath, []byte("broken"), 0600)
			case "foreign", "future_version":
				var h dailyJobHead
				if err := json.Unmarshal(raw, &h); err != nil {
					t.Fatal(err)
				}
				if kind == "foreign" {
					h.Storage = strings.Repeat("0", 64)
				} else {
					h.Version++
				}
				raw, _ = json.Marshal(h)
				err = os.WriteFile(headPath, raw, 0600)
			case "bad_object":
				err = os.WriteFile(dailyJobObject(root, job.view.head.Last), []byte("broken"), 0600)
			case "linked":
				if err := os.Remove(headPath); err != nil {
					t.Fatal(err)
				}
				target := filepath.Join(t.TempDir(), "head.json")
				if err := os.WriteFile(target, raw, 0600); err != nil {
					t.Fatal(err)
				}
				err = os.Symlink(target, headPath)
			}
			if err != nil {
				t.Fatal(err)
			}
			before := catchUpView(t, cfg).id
			if _, _, err := s.beginDailyJob(context.Background(), day, "civil_day"); !errors.Is(err, ErrDailyResearchReview) {
				t.Fatal("damaged journal became new start", err)
			}
			if catchUpView(t, cfg).id != before {
				t.Fatal("bad evidence changed model")
			}
		})
	}
}

func TestDailyJobCanceledPreflightAndCapacityPreserveHistory(t *testing.T) {
	s, cfg, day := dailyJobFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := s.beginDailyJob(ctx, day, "civil_day"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := os.Stat(dailyJobRoot(cfg, day)); !os.IsNotExist(err) {
		t.Fatal("canceled preflight created journal", err)
	}
	view := &dailyJobView{head: dailyJobHead{Version: 1, Count: dailyJobMaxEvents}}
	if _, err := appendDailyJob(cfg, day, view, dailyJobEvent{}); err == nil {
		t.Fatal("event budget silently expanded")
	}
	job, _, err := s.beginDailyJob(context.Background(), day, "civil_day")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.beginDailyJob(context.Background(), day, "civil_day"); err == nil {
		t.Fatal("concurrent day writer accepted")
	}
	job.release()
}

func TestDailyJobStatusReadsOnlyMetadataAndHasNoAuthority(t *testing.T) {
	s, cfg, day := dailyJobFixture(t)
	status := s.DailyResearchStatus(context.Background(), day)
	if status.State != "not_started" {
		t.Fatal(status)
	}
	if _, err := os.Stat(dailyJobRoot(cfg, day)); !os.IsNotExist(err) {
		t.Fatal("read-only status created store")
	}
	job, _, err := s.beginDailyJob(context.Background(), day, "civil_day")
	if err != nil {
		t.Fatal(err)
	}
	job.release()
	// Remove only this test's synthetic raw directory. Status must not use raw.
	if err := os.RemoveAll(filepath.Join(cfg.BaseDir(), "raw")); err != nil {
		t.Fatal(err)
	}
	status = s.DailyResearchStatus(context.Background(), day)
	if status.State != "unresolved" || status.Events != 1 || !status.ReadOnly || status.ExecutionAuthorized || status.LiveApproved || status.HistoryVerified || status.WorkerLivenessAttested || status.RuntimeImageAttested {
		t.Fatal("metadata read inferred authority or read market data", status)
	}
}

func TestDailyJobHistoryCorruptionAndFailureToStartCannotRunWorkflow(t *testing.T) {
	s, cfg, day := dailyJobFixture(t)
	job, _, err := s.beginDailyJob(context.Background(), day, "civil_day")
	if err != nil {
		t.Fatal(err)
	}
	first := job.view.head.Last
	if err := job.finish(context.Background(), &CatchUpReport{Phase: "fixture"}, context.Canceled); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	job, _, err = s.beginDailyJob(context.Background(), day, "civil_day")
	if err != nil {
		t.Fatal(err)
	}
	if err := job.finish(context.Background(), &CatchUpReport{Phase: "fixture"}, nil); err != nil {
		t.Fatal(err)
	}
	path := dailyJobObject(dailyJobRoot(cfg, day), first)
	if err := os.WriteFile(path, []byte("older event damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	// A latest-only status is not the mutation gate. Admission validates the full chain.
	before := catchUpView(t, cfg).id
	if err := s.ResearchDayContext(context.Background(), day); !errors.Is(err, ErrDailyResearchReview) {
		t.Fatal("old history corruption ignored", err)
	}
	if catchUpView(t, cfg).id != before {
		t.Fatal("unverifiable journal admitted workflow")
	}
	other := day.AddDate(0, 0, -1)
	root := dailyJobRoot(cfg, other)
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "activated.json"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := s.ResearchDayContext(context.Background(), other); err == nil {
		t.Fatal("failed journal write admitted work")
	}
	if catchUpView(t, cfg).id != before {
		t.Fatal("journal failure changed model")
	}
}

func TestDailyJobRollbackAndIndexLossCannotResetHistory(t *testing.T) {
	for _, kind := range []string{"rollback", "missing_index", "foreign_index", "extra_index", "empty_head"} {
		t.Run(kind, func(t *testing.T) {
			s, cfg, day := dailyJobFixture(t)
			job, _, err := s.beginDailyJob(context.Background(), day, "civil_day")
			if err != nil {
				t.Fatal(err)
			}
			root := dailyJobRoot(cfg, day)
			headPath := filepath.Join(root, "current.json")
			old, _ := os.ReadFile(headPath)
			if err := job.finish(context.Background(), &CatchUpReport{Phase: "fixture"}, nil); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "rollback":
				err = os.WriteFile(headPath, old, 0600)
			case "missing_index":
				err = os.Remove(dailyJobIndex(root, 1))
			case "foreign_index":
				err = os.WriteFile(dailyJobIndex(root, 2), []byte(strings.Repeat("0", 64)+"\n"), 0600)
			case "extra_index":
				err = os.WriteFile(dailyJobIndex(root, 3), []byte(strings.Repeat("0", 64)+"\n"), 0600)
			case "empty_head":
				h := job.view.head
				h.Count = 0
				h.Last = ""
				raw, _ := json.Marshal(h)
				err = os.WriteFile(headPath, raw, 0600)
			}
			if err != nil {
				t.Fatal(err)
			}
			before := catchUpView(t, cfg).id
			if _, _, err := s.beginDailyJob(context.Background(), day, "civil_day"); !errors.Is(err, ErrDailyResearchReview) {
				t.Fatal("rollback/missing durable index was accepted", kind, err)
			}
			if catchUpView(t, cfg).id != before {
				t.Fatal("bad journal changed model")
			}
		})
	}
}

func TestDailyJobTerminalFailurePreservesCommittedModelAndRefusesReplay(t *testing.T) {
	s, cfg, day := dailyJobFixture(t)
	path := filepath.Join(dailyJobRoot(cfg, day), "current.json")
	var initial []byte
	changed := false
	s.log = func(line string) {
		if strings.Contains(line, "catch-up staged day") && !changed {
			changed = true
			var err error
			initial, err = os.ReadFile(path)
			if err != nil {
				t.Error(err)
				return
			}
			if err := os.Remove(path); err != nil {
				t.Error(err)
				return
			}
			if err := os.Mkdir(path, 0700); err != nil {
				t.Error(err)
			}
		}
	}
	if err := s.ResearchDayContext(context.Background(), day); !changed || !errors.Is(err, ErrDailyResearchReview) {
		t.Fatal("failed terminal acknowledgement became success", err)
	}
	committed := catchUpView(t, cfg).id
	if !s.Trained() || s.EODRuns() != 1 {
		t.Fatal("committed model was falsely rolled back")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, initial, 0600); err != nil {
		t.Fatal(err)
	}
	s.log = func(string) {}
	if err := s.ResearchDayContext(context.Background(), day); !errors.Is(err, ErrDailyResearchReview) {
		t.Fatal("ambiguous terminal was silently replayed", err)
	}
	if catchUpView(t, cfg).id != committed || s.EODRuns() != 1 {
		t.Fatal("uncertain replay changed committed model")
	}
}

func TestDailyJobJournalReadResourceRefusalIsRetryable(t *testing.T) {
	s, cfg, day := dailyJobFixture(t)
	job, _, err := s.beginDailyJob(context.Background(), day, "civil_day")
	if err != nil {
		t.Fatal(err)
	}
	if err := job.finish(context.Background(), &CatchUpReport{Phase: "fixture"}, context.Canceled); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	before, _ := readDailyJob(context.Background(), cfg, day, true)
	limits := DefaultWorkLimits()
	limits.MaxInputBytes = 1
	ctx, cancel, _, err := newWorkContext(context.Background(), limits)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	if _, _, err := s.beginDailyJob(ctx, day, "civil_day"); !errors.Is(err, ErrWorkBudget) || errors.Is(err, ErrDailyResearchReview) {
		t.Fatal("resource deferral became permanent evidence review", err)
	}
	after, _ := readDailyJob(context.Background(), cfg, day, true)
	if after.head != before.head {
		t.Fatal("resource refusal changed evidence")
	}
	job, _, err = s.beginDailyJob(context.Background(), day, "civil_day")
	if err != nil {
		t.Fatal("fresh bounded retry failed", err)
	}
	job.release()
}

func TestDailyJobEarlierReviewAndCrashBlockLaterDatesAfterRestart(t *testing.T) {
	for _, kind := range []string{"crash", "review", "preflight"} {
		t.Run(kind, func(t *testing.T) {
			s, cfg, later := dailyJobFixture(t)
			earlier := later.AddDate(0, 0, -1)
			job, _, err := s.beginDailyJob(context.Background(), earlier, "civil_day")
			if err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "crash":
				job.release()
			case "review":
				job.release()
				if _, _, err := s.beginDailyJob(context.Background(), earlier, "civil_day"); !errors.Is(err, ErrDailyResearchReview) {
					t.Fatal(err)
				}
			case "preflight":
				job.release()
				barrier, err := readDailyBarrier(context.Background(), cfg)
				if err != nil {
					t.Fatal(err)
				}
				barrier.State = "checking"
				if err := saveDailyBarrier(cfg, barrier, *barrier); err != nil {
					t.Fatal(err)
				}
			}
			if err := s.FlushRecordingContext(context.Background()); err != nil {
				t.Fatal(err)
			}
			restarted, err := StartAIStrategyContext(context.Background(), cfg, nil)
			if !errors.Is(err, ErrDailyResearchReview) {
				t.Fatal(err)
			}
			defer restarted.FlushRecordingContext(context.Background())
			entered := false
			restarted.log = func(line string) {
				if strings.Contains(line, "daily research start evidence committed") {
					entered = true
				}
			}
			if err := restarted.ResearchDayContext(context.Background(), later); !errors.Is(err, ErrDailyResearchReview) || entered {
				t.Fatal("later date bypassed persisted earlier review/crash", err, entered)
			}
			if status := restarted.DailyResearchStatus(context.Background(), later); status.State != "review_required" {
				t.Fatal("global hold missing from status", status)
			}
		})
	}
}

func TestDailyJobMissingGlobalBarrierCannotBecomeFreshState(t *testing.T) {
	for _, kind := range []string{"head", "activation", "foreign", "idle"} {
		t.Run(kind, func(t *testing.T) {
			s, cfg, day := dailyJobFixture(t)
			job, _, err := s.beginDailyJob(context.Background(), day, "civil_day")
			if err != nil {
				t.Fatal(err)
			}
			if err := job.finish(context.Background(), &CatchUpReport{Phase: "fixture"}, context.Canceled); !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
			root := dailyBarrierRoot(cfg)
			switch kind {
			case "head":
				err = os.Remove(filepath.Join(root, "current.json"))
			case "activation":
				err = os.Remove(filepath.Join(root, "activated.json"))
			case "idle":
				v := dailyJobBarrier{Version: 1, Storage: rawStorageID(cfg), State: "idle"}
				raw, _ := json.Marshal(v)
				err = os.WriteFile(filepath.Join(root, "current.json"), raw, 0600)
			case "foreign":
				v, readErr := readDailyBarrier(context.Background(), cfg)
				if readErr != nil {
					t.Fatal(readErr)
				}
				v.Storage = strings.Repeat("0", 64)
				raw, _ := json.Marshal(v)
				err = os.WriteFile(filepath.Join(root, "current.json"), raw, 0600)
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := s.beginDailyJob(context.Background(), day.AddDate(0, 0, 1), "civil_day"); !errors.Is(err, ErrDailyResearchReview) {
				t.Fatal("new date cleared damaged global barrier", err)
			}
		})
	}
}

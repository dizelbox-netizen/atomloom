package aistrat

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func workerLegacyHold(t *testing.T, s *AIStrategy, day time.Time) {
	t.Helper()
	job, _, err := s.beginDailyJob(context.Background(), day, "civil_day")
	if err != nil {
		t.Fatal(err)
	}
	job.release()
	if _, _, err := s.beginDailyJob(context.Background(), day, "civil_day"); !errors.Is(err, ErrDailyResearchReview) {
		t.Fatal("actual durable review fixture", err)
	}
}
func TestWorkerResearchLegacyCatchupCannotBypassReview(t *testing.T) {
	s, _, day := dailyJobFixture(t)
	workerLegacyHold(t, s, day)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	staged := false
	s.log = func(line string) {
		if strings.Contains(line, "catch-up staged day") {
			staged = true
			cancel()
		}
	}
	report := s.CatchUpRetrainContext(ctx)
	if staged || !strings.Contains(report.Error, ErrDailyResearchReview.Error()) {
		t.Fatal("standalone catchup bypassed actual persisted review", staged, report.Error)
	}
}
func TestWorkerResearchLegacyColdFitCannotBypassReview(t *testing.T) {
	cfg := trainingTestConfig(t)
	cfg.Model.ValDays = 0
	if err := datasetFixtureAppend(cfg, []LabeledBar{trainingTestRow(0), trainingTestRow(1)}); err != nil {
		t.Fatal(err)
	}
	s := NewAIStrategy(cfg, nil)
	day := forecastDate(time.Now()).AddDate(0, 0, -1)
	workerLegacyHold(t, s, day)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	entered := false
	s.log = func(line string) {
		if strings.Contains(line, "cold start: подготовка") {
			entered = true
			cancel()
		}
	}
	err := s.OpenContext(ctx)
	defer s.FlushRecordingContext(context.Background())
	if entered || !errors.Is(err, ErrDailyResearchReview) {
		t.Fatal("cold fit bypassed actual persisted review", entered, err)
	}
}

// Every fixture below is generated in t.TempDir; no market capture is read.
func workerView(t *testing.T, cfg Config) *dailyJobView {
	t.Helper()
	v, err := readDailyJob(context.Background(), cfg, forecastDate(time.Now()), true)
	if err != nil || v == nil || v.last == nil {
		t.Fatal("worker journal absent", err)
	}
	if err := verifyResearchReceipt(context.Background(), cfg, v.last.End.InputsSHA256); err != nil {
		t.Fatal(err)
	}
	return v
}
func TestWorkerResearchEveryPublicEntryHonorsReviewAndKeepsRawCollection(t *testing.T) {
	for _, kind := range []string{"start", "open", "legacy", "profiles", "startup_catchup", "catchup", "classifier"} {
		t.Run(kind, func(t *testing.T) {
			s, cfg, day := dailyJobFixture(t)
			workerLegacyHold(t, s, day.AddDate(0, 0, -3))
			if err := s.FlushRecordingContext(context.Background()); err != nil {
				t.Fatal(err)
			}
			before := catchUpView(t, cfg).id
			s = NewAIStrategy(cfg, nil) // no in-memory barrier from prior owner
			var err error
			switch kind {
			case "start":
				s, err = StartAIStrategyContext(context.Background(), cfg, nil)
			case "open":
				err = s.OpenContext(context.Background())
			case "legacy":
				lines := ""
				s.log = func(line string) { lines += line }
				s.Open()
				if !strings.Contains(lines, ErrDailyResearchReview.Error()) {
					t.Fatal("legacy refusal hidden", lines)
				}
			case "profiles":
				err = s.StartupResearchContext(context.Background(), false)
			case "startup_catchup":
				err = s.StartupResearchContext(context.Background(), true)
			case "catchup":
				r := s.CatchUpRetrainContext(context.Background())
				if !strings.Contains(r.Error, ErrDailyResearchReview.Error()) {
					t.Fatal(r)
				}
			case "classifier":
				r := s.CatchUpClassifierContext(context.Background())
				if !strings.Contains(r.Error, ErrDailyResearchReview.Error()) {
					t.Fatal(r)
				}
			}
			if kind != "legacy" && kind != "catchup" && kind != "classifier" && !errors.Is(err, ErrDailyResearchReview) {
				t.Fatal("refusal lost", err)
			}
			if s.Trained() || catchUpView(t, cfg).id != before {
				t.Fatal("review allowed model mutation")
			}
			if kind != "catchup" && kind != "classifier" && !s.RawRecordingStatus().Running {
				t.Fatal("research refusal stopped raw collection")
			}
			if err := s.FlushRecordingContext(context.Background()); err != nil {
				t.Fatal(err)
			}
			b, err := readDailyBarrier(context.Background(), cfg)
			if err != nil || b.State != "review" {
				t.Fatal("raw collection cleared hold", err)
			}
			if _, err := os.Stat(dailyJobRoot(cfg, forecastDate(time.Now()))); !os.IsNotExist(err) {
				t.Fatal("refusal created fresh-date attempt", err)
			}
		})
	}
}
func TestWorkerResearchColdFitAndRepeatedProfilesBindActualInputs(t *testing.T) {
	cfg := trainingTestConfig(t)
	cfg.Model.ValDays = 0
	if err := datasetFixtureAppend(cfg, []LabeledBar{trainingTestRow(0), trainingTestRow(1)}); err != nil {
		t.Fatal(err)
	}
	s, err := StartAIStrategyContext(context.Background(), cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.FlushRecordingContext(context.Background())
	v := workerView(t, cfg)
	if v.head.Count != 2 || v.start.Start.Mode != "startup_open" || v.start.Start.Source.Scope != "actual_context_reads" || v.last.End.WorkerMode != "startup_open" || !v.last.End.Published || !v.last.End.ModelTrained || !v.last.End.WorkflowComplete || v.last.End.SourceRechecked {
		t.Fatal("incorrect cold fit receipt", v.last.End)
	}
	input, err := readResearchReceipt(context.Background(), cfg, v.last.End.InputsSHA256)
	if err != nil {
		t.Fatal(err)
	}
	dataset := false
	for _, e := range input.Entries {
		if strings.HasPrefix(e.Path, "training-store/objects/") {
			dataset = true
		}
	}
	if !dataset || !input.Complete {
		t.Fatal("cold fit actual inputs missing", input)
	}
	first := v.head.Last
	before := catchUpView(t, cfg).id
	for i := 0; i < 2; i++ {
		if err := s.StartupResearchContext(context.Background(), false); err != nil {
			t.Fatal(err)
		}
		v = workerView(t, cfg)
		if v.head.Count != 4+2*i || v.start.Start.Mode != "startup_profiles" || v.last.End.ModelTrained || v.last.End.Published || !v.last.End.ShapesRefreshed || !v.last.End.WorkflowComplete || catchUpView(t, cfg).id != before {
			t.Fatal("profile invocation suppressed or changed classifier", v.last.End)
		}
	}
	if _, err := readDailyJobObject(context.Background(), dailyJobRoot(cfg, forecastDate(time.Now())), first); err != nil {
		t.Fatal("prior attempt lost", err)
	}
	st := s.LatestResearchStatus(context.Background())
	if st.Mode != "startup_profiles" || st.Scope != "PUBLIC_WORKER_INVOCATION_ONLY" || st.Events != 6 || st.ExecutionAuthorized || st.LiveApproved {
		t.Fatal(st)
	}
}
func TestWorkerResearchCatchupCancellationRetryAndClassifierScope(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.log = func(line string) {
		if strings.Contains(line, "catch-up staged day") {
			cancel()
		}
	}
	r := s.CatchUpRetrainContext(ctx)
	v := workerView(t, cfg)
	if r.Error == "" || r.Published || v.head.Count != 2 || v.last.End.Status != "canceled" || v.last.End.WorkerMode != "catchup" {
		t.Fatal(r, v.last.End)
	}
	first := v.head.Last
	s.log = func(string) {}
	r = s.CatchUpRetrainContext(context.Background())
	v = workerView(t, cfg)
	if r.Error != "" || !r.WorkflowComplete || !v.last.End.WorkflowComplete || v.last.End.Status != "completed" || v.head.Count != 4 {
		t.Fatal(r, v.last.End)
	}
	r = s.CatchUpClassifierContext(context.Background())
	v = workerView(t, cfg)
	if r.Error != "" || r.WorkflowComplete || v.head.Count != 6 || v.last.End.WorkerMode != "classifier" || v.last.End.WorkflowComplete {
		t.Fatal("classifier claims full model workflow", r, v.last.End)
	}
	if _, err := readDailyJobObject(context.Background(), dailyJobRoot(cfg, forecastDate(time.Now())), first); err != nil {
		t.Fatal("canceled attempt lost", err)
	}
}
func TestWorkerResearchGlobalLeasePreventsNestedOrConcurrentEntry(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	ctx, cancel, work, err := s.workerContext(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	entered := false
	_, err = s.runWorkerResearch(ctx, work, "startup_open", func(inner context.Context, r *CatchUpReport) error {
		entered = true
		nested := s.CatchUpClassifierContext(inner)
		if nested.Error == "" || nested.Published {
			t.Error("nested worker acquired global lease", nested)
		}
		other := NewAIStrategy(cfg, nil)
		if r := other.CatchUpRetrainContext(context.Background()); r.Error == "" || r.Published {
			t.Error("other instance acquired global lease", r)
		}
		return nil
	})
	if err != nil || !entered {
		t.Fatal(err)
	}
	if v := workerView(t, cfg); v.head.Count != 2 {
		t.Fatal("nested attempts created", v.head.Count)
	}
}
func TestWorkerResearchReusesSuppliedBudgetAndMetadataConstructorHasNoAttempt(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	if _, err := os.Stat(dailyBarrierRoot(cfg)); !os.IsNotExist(err) {
		t.Fatal("metadata constructor created research journal", err)
	}
	ctx, cancel, w, err := s.workerContext(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	if err := workSpend(ctx, "", 0, w.limits.MaxRows); err != nil {
		t.Fatal(err)
	}
	r := s.CatchUpClassifierContext(ctx)
	if r.Error == "" || !r.ResourceDeferred || r.Published || r.Usage.Rows != w.limits.MaxRows {
		t.Fatal("nested public call reset budget", r)
	}
	if catchUpView(t, cfg).Model != "" {
		t.Fatal("budget refusal published model")
	}
}
func TestWorkerResearchCorruptInputCopyBlocksOtherPublicEntries(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	if r := s.CatchUpClassifierContext(context.Background()); r.Error != "" {
		t.Fatal(r)
	}
	v := workerView(t, cfg)
	receipt, err := readResearchReceipt(context.Background(), cfg, v.last.End.InputsSHA256)
	if err != nil {
		t.Fatal(err)
	}
	id := ""
	for _, e := range receipt.Entries {
		for _, version := range e.Versions {
			if version.SHA256 != "" {
				id = version.SHA256
				break
			}
		}
		if id != "" {
			break
		}
	}
	if id == "" {
		t.Fatal("no copied input")
	}
	if err := os.WriteFile(researchInputObject(cfg, id), []byte("damaged synthetic input"), 0600); err != nil {
		t.Fatal(err)
	}
	before := catchUpView(t, cfg).id
	if err := s.StartupResearchContext(context.Background(), false); !errors.Is(err, ErrDailyResearchReview) {
		t.Fatal("corrupt copy reused", err)
	}
	defer s.FlushRecordingContext(context.Background())
	if catchUpView(t, cfg).id != before {
		t.Fatal("refusal changed model")
	}
	if st := s.LatestResearchStatus(context.Background()); st.State != "review_required" || st.Mode != "classifier" {
		t.Fatal(st)
	}
}
func TestWorkerResearchPostCommitCancellationPreservesPublicationReceipt(t *testing.T) {
	cfg := trainingTestConfig(t)
	cfg.Model.ValDays = 0
	if err := datasetFixtureAppend(cfg, []LabeledBar{trainingTestRow(0), trainingTestRow(1)}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s, err := StartAIStrategyContext(ctx, cfg, func(line string) {
		if strings.Contains(line, "модель обучена из размеченного датасета") {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) || !s.Trained() || catchUpView(t, cfg).Model == "" {
		t.Fatal("committed classifier not preserved", err)
	}
	v, err := readDailyJob(context.Background(), cfg, forecastDate(time.Now()), true)
	if err != nil || v.last.End.Status != "canceled" || !v.last.End.Published || !v.last.End.ModelTrained || v.last.End.WorkflowComplete || v.last.End.ForecastRetrained {
		t.Fatal("partial publication lost", err, v)
	}
	if err := s.OpenContext(context.Background()); err != nil {
		t.Fatal("post commit retry", err)
	}
	defer s.FlushRecordingContext(context.Background())
	if v := workerView(t, cfg); v.head.Count != 4 || v.last.End.ModelTrained || v.last.End.Published {
		t.Fatal("retry repeated cold fit", v.last.End)
	}
}

func TestWorkerResearchProcessHelper(t *testing.T) {
	root, phase := os.Getenv("TRADERTIP_WORKER_FIXTURE"), os.Getenv("TRADERTIP_WORKER_PHASE")
	if root == "" {
		t.Skip("explicit synthetic child process only")
	}
	cfg := DefaultConfig()
	cfg.Storage.Path = root
	cfg.Model.ValDays = 1
	cfg.Model.Trees = 8
	cfg.Model.Depth = 2
	raw, _ := cfg.Dir("raw")
	for i := 1; i <= 3; i++ {
		writeWSDay(t, raw, forecastDate(time.Now()).AddDate(0, 0, -i), "SYNTH", vsDay(100+float64(i)))
	}
	s := NewAIStrategy(cfg, func(line string) {
		if phase == "start" && strings.Contains(line, "worker research start evidence committed") || phase == "terminal" && strings.Contains(line, "worker research terminal evidence committed") {
			os.Exit(73)
		}
	})
	if r := s.CatchUpClassifierContext(context.Background()); r.Error != "" {
		t.Fatal(r)
	}
	t.Fatal("intended crash boundary was not reached")
}
func TestWorkerResearchProcessCrashBlocksCrossEntryAndKeepsTerminal(t *testing.T) {
	for _, phase := range []string{"start", "terminal"} {
		t.Run(phase, func(t *testing.T) {
			root := t.TempDir()
			bin, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, bin, "-test.run=^TestWorkerResearchProcessHelper$", "-test.v")
			cmd.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin", "TMPDIR=/private/tmp", "TRADERTIP_WORKER_FIXTURE=" + root, "TRADERTIP_WORKER_PHASE=" + phase}
			out, err := cmd.CombinedOutput()
			exit, ok := err.(*exec.ExitError)
			if !ok || exit.ExitCode() != 73 {
				t.Fatalf("crash boundary not reached: %v %s", err, out)
			}
			cfg := DefaultConfig()
			cfg.Storage.Path = root
			cfg.Model.ValDays = 1
			cfg.Model.Trees = 8
			cfg.Model.Depth = 2
			s := NewAIStrategy(cfg, nil)
			if phase == "start" {
				if r := s.CatchUpRetrainContext(context.Background()); !strings.Contains(r.Error, ErrDailyResearchReview.Error()) {
					t.Fatal("crash bypassed through another entry", r)
				}
				if status := s.LatestResearchStatus(context.Background()); status.State != "review_required" || status.Mode != "classifier" {
					t.Fatal(status)
				}
			} else {
				v := workerView(t, cfg)
				if v.head.Count != 2 || v.last.End.Status != "completed" || !v.last.End.Published {
					t.Fatal("terminal lost", v.last.End)
				}
				if r := s.CatchUpClassifierContext(context.Background()); r.Error != "" || r.Published || r.ModelTrained {
					t.Fatal("terminal crash replayed fit", r)
				}
				if v := workerView(t, cfg); v.head.Count != 4 {
					t.Fatal("fresh invocation not recorded", v.head.Count)
				}
			}
			if _, err := os.Stat(filepath.Join(dailyBarrierRoot(cfg), "current.json")); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestWorkerResearchScopeCannotBeRewrittenAsDailyCompletion(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	day := forecastDate(time.Now())
	job, _, err := s.beginDailyJob(context.Background(), day, "classifier")
	if err != nil {
		t.Fatal(err)
	}
	defer job.release()
	original := *job.view.start.Start
	for _, kind := range []string{"scope", "pretend_daily", "unknown_mode", "fabricated_day_files"} {
		candidate := original
		candidate.Source.Files = map[string]string{}
		switch kind {
		case "scope":
			candidate.Source.Scope = ""
		case "pretend_daily":
			candidate.Mode = "civil_day"
		case "unknown_mode":
			candidate.Mode = "unreviewed"
		case "fabricated_day_files":
			candidate.Source.Files[day.Format("2006/01/02/")+"SYNTH.txt"] = strings.Repeat("1", 64)
		}
		if err := validateDailyStart(&candidate); err == nil {
			t.Fatal("invalid scope accepted", kind)
		}
	}
	for _, bad := range []string{"legacy:", "legacy:wrong", strings.Repeat("x", 64), "legacy:legacy:" + strings.Repeat("1", 64)} {
		if validDailyRefs(dailyModelRefs{Forecast: bad}) {
			t.Fatal("malformed forecast reference accepted", bad)
		}
	}
	if !validDailyRefs(dailyModelRefs{Forecast: "legacy:" + strings.Repeat("1", 64)}) {
		t.Fatal("valid legacy forecast identity lost")
	}
	// Standalone valid daily terminal metadata must still fail its linkage to a
	// worker start. Hashes and event indices are real, so the pairing is the gate.
	end := &dailyJobEnd{Status: "completed", Phase: "fixture", SourceRechecked: true, After: original.Before}
	if err := validateDailyEnd(end); err != nil {
		t.Fatal(err)
	}
	if _, err := appendDailyJob(cfg, day, job.view, dailyJobEvent{Kind: "terminal", Attempt: job.view.last.Attempt, End: end}); err != nil {
		t.Fatal(err)
	}
	if _, err := readDailyJob(context.Background(), cfg, day, true); err == nil {
		t.Fatal("worker terminal stripped of scope accepted as daily")
	}
}

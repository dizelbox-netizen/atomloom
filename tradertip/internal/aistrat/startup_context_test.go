package aistrat

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStartupContextCanceledConstructionHasNoStorageSideEffects(t *testing.T) {
	cfg := trainingTestConfig(t)
	cfg.Storage.Path = filepath.Join(cfg.Storage.Path, "never-created")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, start := range []func(context.Context, Config, func(string)) (*AIStrategy, error){NewAIStrategyContext, StartAIStrategyContext, LoadAIStrategyArchive} {
		s, err := start(ctx, cfg, nil)
		if !errors.Is(err, context.Canceled) || s == nil || s.Trained() || s.RawRecordingStatus().Running {
			t.Fatal("canceled allocation admitted work", err)
		}
	}
	if _, err := os.Stat(cfg.Storage.Path); !os.IsNotExist(err) {
		t.Fatal("canceled construction created storage", err)
	}
}

func TestStartupContextArchiveLoadsSavedModelAndSkipsColdFit(t *testing.T) {
	saved := statusTestModel(t)
	identity := catchUpView(t, saved.cfg).id
	read, err := LoadAIStrategyArchive(context.Background(), saved.cfg, nil)
	if err != nil || !read.Trained() || read.RawRecordingStatus().Running || catchUpView(t, saved.cfg).id != identity {
		t.Fatalf("archival model was not loaded read-only: %v", err)
	}
	cfg := trainingTestConfig(t)
	cfg.Model.ValDays = 0
	rows := []LabeledBar{trainingTestRow(0), trainingTestRow(1)}
	if err := NewDayAnalyzer(cfg, nil, nil).AppendToDataset(rows); err != nil {
		t.Fatal(err)
	}
	untrained := catchUpView(t, cfg)
	read, err = LoadAIStrategyArchive(context.Background(), cfg, nil)
	if err != nil || read.Trained() || read.DatasetSize() != len(rows) || read.RawRecordingStatus().Running ||
		catchUpView(t, cfg).id != untrained.id {
		t.Fatalf("opening an archive published a model or masked the saved rows: %v", err)
	}
}

func TestStartupContextCapturesSavedTrainingInputsBeforeInstalling(t *testing.T) {
	writer := statusTestModel(t)
	cfg := writer.cfg
	before := catchUpView(t, cfg)
	started, err := StartAIStrategyContext(context.Background(), cfg, nil)
	if err != nil || !started.Trained() || started.modelStorageID != before.Model || catchUpView(t, cfg).id != before.id {
		t.Fatalf("committed model was not restored from its original training snapshot: %v", err)
	}
	defer started.FlushRecordingContext(context.Background())
	_, _, head := checkpointTerminal(t, cfg)
	seed, err := readResearchReceipt(context.Background(), cfg, head.Seed)
	if err != nil || !seed.Complete || seed.Reads+head.Count != head.Reads {
		t.Fatalf("startup input checkpoint did not retain the preflight reads: %v", err)
	}
	inputs := make(map[string]string)
	for _, entry := range seed.Entries {
		if entry.Kind == "file" && len(entry.Versions) == 1 && entry.Versions[0].State == "read" {
			inputs[entry.Path] = entry.Versions[0].SHA256
		}
	}
	want := []string{before.Model}
	for name, id := range before.Files {
		if name == "dataset.tsv" || strings.HasSuffix(name, ".txt") {
			want = append(want, id)
		}
	}
	for _, id := range want {
		path, err := filepath.Rel(cfg.BaseDir(), trainingObject(cfg, id))
		if err != nil || inputs[filepath.ToSlash(path)] != id {
			t.Fatalf("seed omitted verified training object %s", id)
		}
	}
}

func TestStartupContextRefusesChangedPreparedTrainingSnapshot(t *testing.T) {
	writer := statusTestModel(t)
	cfg := writer.cfg
	before := catchUpView(t, cfg)
	var replaced bool
	var replaceErr error
	started, err := StartAIStrategyContext(context.Background(), cfg, func(message string) {
		if strings.Contains(message, "worker research start evidence committed mode=startup_open") {
			replaced = true
			replaceErr = datasetFixtureAppend(cfg, []LabeledBar{trainingTestRow(314)})
		}
	})
	if !replaced || replaceErr != nil {
		t.Fatalf("could not change the saved dataset after preflight: %v", replaceErr)
	}
	if err == nil || !strings.Contains(err.Error(), "startup training source changed") || started.Trained() ||
		started.RawRecordingStatus().Running || catchUpView(t, cfg).id == before.id {
		t.Fatalf("startup installed a model or started recording after the source changed: %v", err)
	}
}

func TestStartupContextCancellationAfterRecorderStartReleasesHealthyWriter(t *testing.T) {
	cfg := trainingTestConfig(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := false
	s, err := StartAIStrategyContext(ctx, cfg, func(message string) {
		if strings.Contains(message, "запись данных на день началась") {
			started = true
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) || !started || s.RawRecordingStatus().Running {
		t.Fatal("cancellation after raw start left recording active", err)
	}
	other := NewDataRecorder(cfg, nil)
	if err := other.startRecording(); err != nil {
		t.Fatal("canceled healthy startup retained writer lease", err)
	}
	if err := other.endRecording(); err != nil {
		t.Fatal(err)
	}
}

func TestStartupContextAccuracyDeferralPreservesVerifiedView(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accuracy.json")
	if err := os.WriteFile(path, []byte(`{"ONE":{"hits":9,"total":10}}`), 0600); err != nil {
		t.Fatal(err)
	}
	store := NewTickerAccuracyStore(path)
	if err := store.LoadContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	generation := store.generation
	if err := os.WriteFile(path, []byte(`{"ONE":{"hits":1,"total":10},"TWO":{"hits":2,"total":10}}`), 0600); err != nil {
		t.Fatal(err)
	}
	limits := DefaultWorkLimits()
	limits.MaxRows = 1
	ctx, cancel, _, err := newWorkContext(context.Background(), limits)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	if err := store.LoadContext(ctx); !errors.Is(err, ErrWorkBudget) {
		t.Fatal("accuracy row budget ignored", err)
	}
	if acc, _, ok := store.Get("ONE"); !ok || acc != .9 || store.generation != generation || store.IntegrityIssue() != "" {
		t.Fatal("resource deferral changed the verified view")
	}
	store.persistMu.Lock()
	stopped, stop := context.WithCancel(context.Background())
	stop()
	if err := store.LoadContext(stopped); !errors.Is(err, context.Canceled) {
		t.Error("canceled persist-lock wait ignored", err)
	}
	store.persistMu.Unlock()
	if err := os.WriteFile(path, []byte(`{"ONE":{"hits":99,"total":1}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := store.LoadContext(context.Background()); !errors.Is(err, ErrAccuracyIntegrity) {
		t.Fatal("corrupt source did not latch integrity failure", err)
	}
	if _, _, ok := store.Get("ONE"); ok {
		t.Fatal("known invalid accuracy was served")
	}
}

func TestStartupContextInitialAccuracyDeferralIsVisibleAndRetryable(t *testing.T) {
	cfg := trainingTestConfig(t)
	path := filepath.Join(cfg.BaseDir(), "models", "ticker_accuracy.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"SYNTH":{"hits":9,"total":10}}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg.CatchUpWork.MaxInputBytes = 1
	s, err := NewAIStrategyContext(context.Background(), cfg, nil)
	if !errors.Is(err, ErrWorkBudget) || s.accStore.IntegrityIssue() != "accuracy_load_deferred" || s.Info().AccuracyStorageError != "accuracy_load_deferred" {
		t.Fatal("unverified initial read presented as healthy", err, s.accStore.IntegrityIssue())
	}
	s.cfg.CatchUpWork = DefaultWorkLimits()
	if err := s.OpenContext(context.Background()); err != nil {
		t.Fatal("deferred initial read could not retry", err)
	}
	defer s.FlushRecordingContext(context.Background())
	if acc, _, ok := s.TickerAccuracy("SYNTH"); !ok || acc != .9 || s.Info().AccuracyStorageError != "" {
		t.Fatal("verified retry did not clear deferred status")
	}
}

func TestStartupContextColdFitCancellationAndAtomicRetry(t *testing.T) {
	cfg := trainingTestConfig(t)
	cfg.Model.ValDays = 0
	rows := []LabeledBar{trainingTestRow(0), trainingTestRow(1)}
	if err := NewDayAnalyzer(cfg, nil, nil).AppendToDataset(rows); err != nil {
		t.Fatal(err)
	}
	s := NewAIStrategy(cfg, nil)
	before, model := catchUpView(t, cfg).id, s.mdl
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	boundary := false
	s.log = func(message string) {
		if strings.Contains(message, "cold start: подготовка") {
			boundary = true
			if !s.mu.TryLock() {
				t.Error("cold fit holds live mutex")
			} else {
				s.mu.Unlock()
			}
			cancel()
		}
	}
	if err := s.OpenContext(ctx); !errors.Is(err, context.Canceled) || !boundary {
		t.Fatal("cold-fit cancellation boundary not exercised", err)
	}
	if catchUpView(t, cfg).id != before || s.mdl != model || s.Trained() || s.RawRecordingStatus().Running {
		t.Fatal("canceled startup published or started recording")
	}
	s.log = func(string) {}
	if err := s.OpenContext(context.Background()); err != nil {
		t.Fatal("startup retry failed", err)
	}
	defer s.FlushRecordingContext(context.Background())
	after := catchUpView(t, cfg)
	if !s.Trained() || after.Model == "" || len(after.Files) != 1 || s.DatasetSize() != len(rows) {
		t.Fatal("cold-fit retry lost labels or model binding")
	}
}

func TestStartupContextSourceAndGenerationChangesRejectInstallation(t *testing.T) {
	writer := statusTestModel(t)
	reader := NewAIStrategy(writer.cfg, nil)
	ctx, cancel, _, err := newWorkContext(context.Background(), writer.cfg.CatchUpWork)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	prepared, err := reader.prepareStartupTrainingContext(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	previous, generation, _ := reader.modelBaseline()
	stored := reader.modelStorageID
	if err := writer.mdl.train([]LabeledBar{trainingTestRow(2)}, true); err != nil {
		t.Fatal(err)
	}
	if err := writer.SaveModel(); err != nil {
		t.Fatal(err)
	}
	if err := reader.installStartupTrainingContext(ctx, previous, generation, stored, prepared); err == nil || reader.mdl != previous {
		t.Fatal("changed stored view was installed", err)
	}
	prepared, err = reader.prepareStartupTrainingContext(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := previous.train([]LabeledBar{trainingTestRow(3)}, true); err != nil {
		t.Fatal(err)
	}
	if err := reader.installStartupTrainingContext(ctx, previous, generation, stored, prepared); err == nil || reader.mdl != previous {
		t.Fatal("changed local generation was overwritten", err)
	}
}

func TestStartupContextActivatedMetadataCannotFallBackToLegacy(t *testing.T) {
	writer := statusTestModel(t)
	legacy := filepath.Join(writer.cfg.BaseDir(), "models", "model.json")
	if err := os.MkdirAll(filepath.Dir(legacy), 0700); err != nil {
		t.Fatal(err)
	}
	if err := writer.mdl.SaveModel(legacy); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(trainingRoot(writer.cfg), "current.json")); err != nil {
		t.Fatal(err)
	}
	s, err := NewAIStrategyContext(context.Background(), writer.cfg, nil)
	if err == nil || s.modelStorageID != "" || s.storageError == "" {
		t.Fatal("constructor silently fell back after activated head loss", err)
	}
	if err := s.OpenContext(context.Background()); err == nil || s.Trained() {
		t.Fatal("Open cold-started over lost activated head", err)
	}
}

func TestStartupContextCanceledAndBusyWaitHasNoLateMutation(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	before, model := catchUpView(t, cfg).id, s.mdl
	s.lifecycleMu.Lock()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.OpenContext(ctx); !errors.Is(err, context.Canceled) {
		t.Error("canceled lifecycle wait ignored", err)
	}
	s.lifecycleMu.Unlock()
	s.catchUpMu.Lock()
	if err := s.OpenContext(context.Background()); err == nil || !strings.Contains(err.Error(), "busy") {
		t.Error("concurrent startup workflow admitted", err)
	}
	s.catchUpMu.Unlock()
	if err := s.OpenContext(nil); err == nil {
		t.Fatal("nil context accepted")
	}
	if catchUpView(t, cfg).id != before || s.mdl != model || s.RawRecordingStatus().Running {
		t.Fatal("refused startup left a queued mutation")
	}
}

func TestStartupContextProfilesOnlyDoesNotFitClassifierOrForecast(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	before := catchUpView(t, cfg).id
	if err := s.StartupResearchContext(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	defer s.FlushRecordingContext(context.Background())
	if catchUpView(t, cfg).id != before || s.Trained() || s.shapeHistoryID == "" {
		t.Fatal("profiles-only startup changed classifier or omitted profiles")
	}
	for _, path := range []string{catchUpProgressPath(cfg), filepath.Join(forecastRoot(cfg), "current.json")} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("profiles-only startup published forecast/catch-up", path, err)
		}
	}
}

func TestStartupContextFutureMaturityCannotTrainColdModel(t *testing.T) {
	cfg := trainingTestConfig(t)
	cfg.Model.ValDays = 0
	row := trainingTestRow(0)
	row.Bar.Time = time.Now().Add(-time.Hour).Truncate(5 * time.Minute)
	row.LabelKnownAt = time.Now().Add(24 * time.Hour)
	if err := NewDayAnalyzer(cfg, nil, nil).AppendToDataset([]LabeledBar{row}); err != nil {
		t.Fatal(err)
	}
	s, err := StartAIStrategyContext(context.Background(), cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.FlushRecordingContext(context.Background())
	if s.Trained() || catchUpView(t, cfg).Model != "" {
		t.Fatal("future target maturity trained a cold model")
	}
	// Same observed bar with an already mature target is a viable positive
	// control; the rejection above must not be caused by invalid features.
	control := cfg.Clone()
	control.Storage.Path = t.TempDir()
	row.LabelKnownAt = row.Bar.Time.Add(30 * time.Minute)
	if err := NewDayAnalyzer(control, nil, nil).AppendToDataset([]LabeledBar{row}); err != nil {
		t.Fatal(err)
	}
	allowed, err := StartAIStrategyContext(context.Background(), control, nil)
	if err != nil || !allowed.Trained() || catchUpView(t, control).Model == "" {
		t.Fatal("mature positive control did not train", err)
	}
	defer allowed.FlushRecordingContext(context.Background())
}

func TestStartupContextColdFitCannotBypassPendingRawHold(t *testing.T) {
	r, cfg, row, _ := recorderFlushFailureFixture(t)
	defer r.endRecording()
	cfg.Model.ValDays = 0
	if err := NewDayAnalyzer(cfg, nil, nil).AppendToDataset([]LabeledBar{trainingTestRow(0), trainingTestRow(1)}); err != nil {
		t.Fatal(err)
	}
	s := NewAIStrategy(cfg, nil)
	s.rec = r
	before := catchUpView(t, cfg).id
	if err := s.OpenContext(context.Background()); err == nil || s.Trained() || catchUpView(t, cfg).id != before || len(r.pend[row.Ticker]) != 1 {
		t.Fatal("cold fit bypassed unresolved raw collection", err)
	}
}

func TestStartupContextValidSavedSeedStillColdFits(t *testing.T) {
	cfg := trainingTestConfig(t)
	cfg.Model.ValDays = 0
	if err := NewDayAnalyzer(cfg, nil, nil).AppendToDataset([]LabeledBar{trainingTestRow(0), trainingTestRow(1)}); err != nil {
		t.Fatal(err)
	}
	seed := NewAIStrategy(cfg, nil)
	if err := seed.SaveModel(); err != nil {
		t.Fatal(err)
	}
	before := catchUpView(t, cfg)
	s, err := StartAIStrategyContext(context.Background(), cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.FlushRecordingContext(context.Background())
	after := catchUpView(t, cfg)
	if !s.Trained() || before.Model == after.Model || len(after.Files) != len(before.Files) || s.DatasetSize() != 2 {
		t.Fatal("valid untrained seed prevented compatible cold fit")
	}
	if _, err := before.model(); err != nil {
		t.Fatal("startup lost previous seed evidence", err)
	}
}

package aistrat

import (
	"context"
	"errors"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestCatchUpClassifierContinuesPartialTickerBatches(t *testing.T) {
	ctx := context.Background()
	today := forecastDate(time.Now())
	for _, changeSource := range []bool{false, true} {
		name := "same archive"
		if changeSource {
			name = "changed archive"
		}
		t.Run(name, func(t *testing.T) {
			s, cfg := catchUpAtomicFixture(t)
			root := filepath.Join(cfg.BaseDir(), "raw")
			for offset := 1; offset <= 3; offset++ {
				for _, ticker := range []string{"FESH", "LKOH", "MOEX"} {
					writeWSDay(t, root, today.AddDate(0, 0, -offset), ticker, vsDay(100+float64(offset)))
				}
			}
			s.cfg.CatchUpWork.MaxRows = 1150
			before := catchUpView(t, cfg).id
			first := s.CatchUpClassifierContext(ctx)
			if !errors.Is(first.workError, ErrHistoricalReadPending) || first.Published || catchUpView(t, cfg).id != before {
				t.Fatalf("resource pause did not keep a private stage: %+v", first)
			}
			if changeSource {
				day := today.AddDate(0, 0, -3)
				writeWSDay(t, root, day, "FESH", vsDay(200))
			}
			var report *CatchUpReport
			for attempt := 0; attempt < 12; attempt++ {
				report = s.CatchUpClassifierContext(ctx)
				if !errors.Is(report.workError, ErrHistoricalReadPending) {
					break
				}
				if report.Published || catchUpView(t, cfg).id != before {
					t.Fatalf("partial batch published while pending: %+v", report)
				}
			}
			after := catchUpView(t, cfg)
			if changeSource {
				if !strings.Contains(report.Error, "source changed") || report.Published || after.id != before {
					t.Fatalf("changed source reused staged labels: %+v", report)
				}
				return
			}
			if report.Error != "" || !report.Published || !report.ModelTrained || report.Days != 3 || s.catchUpClassifier != nil {
				t.Fatalf("bounded classifier never completed: %+v", report)
			}
			baselineCfg := cfg.Clone()
			baselineCfg.Storage.Path = t.TempDir()
			baseline := NewAIStrategy(baselineCfg, nil)
			for offset := 1; offset <= 3; offset++ {
				for _, ticker := range []string{"SBER", "FESH", "LKOH", "MOEX"} {
					writeWSDay(t, filepath.Join(baselineCfg.BaseDir(), "raw"), today.AddDate(0, 0, -offset), ticker, vsDay(100+float64(offset)))
				}
			}
			onePass := baseline.CatchUpClassifierContext(ctx)
			if onePass.Error != "" || report.RawSourceSHA256 != onePass.RawSourceSHA256 ||
				!reflect.DeepEqual(after.Files, catchUpView(t, baselineCfg).Files) {
				t.Fatalf("split classifier changed its data: resumed=%+v one-pass=%+v", report, onePass)
			}
		})
	}
}

func TestDailyClassifierReusesVerifiedLineage(t *testing.T) {
	if !relabelStableRawIdentity {
		t.Skip("stable file change times unavailable")
	}
	s, cfg := catchUpAtomicFixture(t)
	ctx := context.Background()
	if seed := s.CatchUpClassifierContext(ctx); seed.Error != "" || !seed.ModelTrained {
		t.Fatalf("classifier seed failed: %+v", seed)
	}
	day := forecastDate(time.Now()).AddDate(0, 0, -1)
	run := func() (*CatchUpReport, WorkUsage) {
		workCtx, cancel, work, err := newWorkContext(ctx, DefaultWorkLimits())
		if err != nil {
			t.Fatal(err)
		}
		defer cancel()
		return s.catchUpClassifierThroughContext(workCtx, &day), work.snapshot()
	}
	first, verified := run()
	second, resumed := run()
	if first.Error != "" || second.Error != "" || first.Phase != "no_classifier_work" ||
		second.Phase != first.Phase || verified.Bytes <= resumed.Bytes {
		t.Fatalf("forecast retry lost verified classifier source: first=%+v/%+v second=%+v/%+v", first, verified, second, resumed)
	}
	before := catchUpView(t, cfg).id
	path := catchUpTickerPath(cfg, day, "SBER")
	stamp, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	writeWSDay(t, filepath.Join(cfg.BaseDir(), "raw"), day, "SBER", vsDay(200))
	if err := os.Chtimes(path, stamp.ModTime(), stamp.ModTime()); err != nil {
		t.Fatal(err)
	}
	changed, _ := run()
	if !strings.Contains(changed.Error, "source continuity") || changed.Published ||
		catchUpView(t, cfg).id != before || s.catchUpClassifier != nil {
		t.Fatalf("forecast retry accepted a changed classifier source: %+v", changed)
	}
}

func catchUpAtomicFixture(t *testing.T) (*AIStrategy, Config) {
	t.Helper()
	cfg := DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	cfg.Model.ValDays = 1
	cfg.Model.Trees = 8
	cfg.Model.Depth = 2
	s := NewAIStrategy(cfg, func(string) {})
	root, _ := cfg.Dir("raw")
	for i := 1; i <= 3; i++ {
		writeWSDay(t, root, forecastDate(time.Now()).AddDate(0, 0, -i), "SBER", vsDay(100+float64(i)))
	}
	return s, cfg
}

func catchUpView(t *testing.T, cfg Config) *trainingSnapshot {
	t.Helper()
	v, err := readTrainingSnapshot(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestCatchUpAtomicFailureCannotMarkDaysProcessed(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	s.cfg.Model.ValDays = 365 // all available observations belong to validation
	before := catchUpView(t, cfg)
	rep := s.CatchUpRetrain() // production compatibility entry, also used by the baseline
	after := catchUpView(t, cfg)
	if rep.Error == "" || rep.Published || rep.ModelTrained || rep.Days != 0 || before.id != after.id || len(after.Files) != 0 || s.mdl.Trained() {
		t.Fatalf("failed fit consumed coverage or labels: report=%+v before=%s after=%s files=%d", rep, before.id, after.id, len(after.Files))
	}
	if got := s.unlearnedRawDays(); len(got) != 3 {
		t.Fatalf("failed work cannot resume: %v", got)
	}
	s.cfg.Model.ValDays = 1
	rep = s.CatchUpClassifierContext(context.Background())
	if rep.Error != "" || !rep.Published || !rep.ModelTrained || rep.Days != 3 || len(rep.PendingPhases) != 2 {
		t.Fatalf("retry: %+v", rep)
	}
}

func TestCatchUpAtomicLabelingDoesNotHoldLiveMutex(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	staged := 0
	s.log = func(message string) {
		if !strings.Contains(message, "catch-up staged day") {
			return
		}
		staged++
		if !s.mu.TryLock() {
			t.Error("historical labeling holds the live mutex")
		} else {
			s.mu.Unlock()
		}
		v := catchUpView(t, cfg)
		if len(v.Files) != 0 || v.Model != "" || s.mdl.Trained() {
			t.Error("staged day already changed active training view")
		}
	}
	rep := s.CatchUpClassifierContext(context.Background())
	v := catchUpView(t, cfg)
	if rep.Error != "" || staged != 3 || !rep.Published || v.Model == "" || !s.mdl.Trained() || rep.RawSourceSHA256 == "" {
		t.Fatalf("atomic publication: %+v", rep)
	}
	for i := 1; i <= 3; i++ {
		if !trainingDayCovered(v, forecastDate(time.Now()).AddDate(0, 0, -i)) {
			t.Fatal("committed model missing its coverage")
		}
	}
	ds, err := loadTrainingDataset(v, time.Time{})
	if err != nil || len(ds) == 0 {
		t.Fatal("committed model lacks labels", err)
	}
	second := s.CatchUpClassifierContext(context.Background())
	if second.Error != "" || second.CatchUpDone || second.Published || catchUpView(t, cfg).id != v.id {
		t.Fatalf("unchanged input retrained or republished: %+v", second)
	}
}

func TestCatchUpAtomicCancellationPreservesActiveGeneration(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	before := catchUpView(t, cfg)
	model := s.mdl
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.log = func(message string) {
		if strings.Contains(message, "catch-up staged day") {
			cancel()
		}
	}
	rep := s.CatchUpClassifierContext(ctx)
	if rep.Error == "" || rep.Published || rep.Labeled != 0 || rep.Days != 0 || rep.PlannedDays != 3 || catchUpView(t, cfg).id != before.id || s.mdl != model {
		t.Fatalf("canceled work changed active state: %+v", rep)
	}
	// A new process sees all work outstanding; orphan staging blobs have no authority.
	r := NewAIStrategy(cfg, func(string) {})
	if len(r.unlearnedRawDays()) != 3 {
		t.Fatal("cancellation lost retry on restart")
	}
}

func TestCatchUpAtomicSourceChangesAndConcurrentPublicationsRejected(t *testing.T) {
	for _, mutation := range []string{"raw", "dataset", "model"} {
		t.Run(mutation, func(t *testing.T) {
			s, cfg := catchUpAtomicFixture(t)
			count := 0
			s.log = func(message string) {
				if !strings.Contains(message, "catch-up staged day") {
					return
				}
				count++
				if count != 3 {
					return
				}
				switch mutation {
				case "raw":
					p := filepath.Join(cfg.BaseDir(), "raw", forecastDate(time.Now()).AddDate(0, 0, -1).Format("2006/01/02"), "SBER.txt")
					raw, err := os.ReadFile(p)
					if err != nil {
						t.Fatal(err)
					}
					if err = os.WriteFile(p, append(raw, '\n'), 0600); err != nil {
						t.Fatal(err)
					}
				case "dataset":
					if err := markTrainingDayCovered(cfg, forecastDate(time.Now()).AddDate(0, 0, -30)); err != nil {
						t.Fatal(err)
					}
				case "model":
					s.mdl.SetStrategyNames([]string{"different concurrent model"})
				}
			}
			rep := s.CatchUpClassifierContext(context.Background())
			v := catchUpView(t, cfg)
			if rep.Error == "" || rep.Published || v.Model != "" || rep.Days != 0 {
				t.Fatalf("stale work published: %+v", rep)
			}
			for i := 1; i <= 3; i++ {
				if trainingDayCovered(v, forecastDate(time.Now()).AddDate(0, 0, -i)) {
					t.Fatal("stale work committed coverage")
				}
			}
			if mutation == "raw" && !strings.Contains(rep.Error, "source changed") {
				t.Fatal(rep.Error)
			}
		})
	}
}

func TestCatchUpAtomicPreservesExistingHistoryAndRetriesUnfittedLabels(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	// Simulate the old failure: labels/coverage were saved without a model.
	worker := &AIStrategy{cfg: cfg, rec: NewDataRecorder(cfg, nil), anl: NewDayAnalyzer(cfg, nil, func(string) {}), stratSetVal: s.stratSetVal}
	inputs := map[string]string{}
	for i := 1; i <= 3; i++ {
		day := forecastDate(time.Now()).AddDate(0, 0, -i)
		rows, err := worker.labelCatchUpDay(context.Background(), day, inputs)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.anl.AppendToDataset(rows); err != nil {
			t.Fatal(err)
		}
		if err := markTrainingDayCovered(cfg, day); err != nil {
			t.Fatal(err)
		}
	}
	before := catchUpView(t, cfg)
	if before.Model != "" || len(s.unlearnedRawDays()) != 0 {
		t.Fatal("fixture")
	}
	rep := s.CatchUpClassifierContext(context.Background())
	after := catchUpView(t, cfg)
	if rep.Error != "" || !rep.ModelTrained || !rep.Published || rep.Days != 0 || rep.PlannedDays != 0 || rep.Labeled != 0 || after.Model == "" {
		t.Fatalf("previously consumed labels never retrained: %+v", rep)
	}
	for key, digest := range before.Files {
		if after.Files[key] != digest {
			t.Fatal("incremental catch-up erased old history", key)
		}
	}
}

func TestCatchUpAtomicBusyAndCanceledWaitHasNoDeferredMutation(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	before := catchUpView(t, cfg)
	s.labelMu.Lock()
	rep := s.CatchUpClassifierContext(context.Background())
	s.labelMu.Unlock()
	if rep.Error == "" || rep.Published {
		t.Fatal("parallel label job accepted")
	}
	s.mu.Lock()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	rep = s.CatchUpClassifierContext(ctx)
	cancel()
	s.mu.Unlock()
	if rep.Error == "" || rep.Published || catchUpView(t, cfg).id != before.id {
		t.Fatalf("canceled lock wait: %+v", rep)
	}
	if rep = s.CatchUpClassifierContext(nil); rep.Error == "" || rep.Published {
		t.Fatal("nil context accepted")
	}
}

func TestCatchUpAtomicStrictRawDatesWarmupAndEmptyDays(t *testing.T) {
	for _, damage := range []string{"invalid date", "duplicate", "bad warmup", "empty", "symlink"} {
		t.Run(damage, func(t *testing.T) {
			s, cfg := catchUpAtomicFixture(t)
			root := filepath.Join(cfg.BaseDir(), "raw")
			day := forecastDate(time.Now()).AddDate(0, 0, -3)
			p := filepath.Join(root, day.Format("2006/01/02"), "SBER.txt")
			switch damage {
			case "invalid date":
				if err := os.MkdirAll(filepath.Join(root, "2026", "02", "31"), 0700); err != nil {
					t.Fatal(err)
				}
			case "duplicate":
				raw, _ := os.ReadFile(p)
				if err := os.WriteFile(p, append(raw, raw...), 0600); err != nil {
					t.Fatal(err)
				}
			case "bad warmup":
				p = filepath.Join(root, day.AddDate(0, 0, -1).Format("2006/01/02"), "SBER.txt")
				os.MkdirAll(filepath.Dir(p), 0700)
				os.WriteFile(p, []byte("broken warmup\n"), 0600)
			case "empty":
				os.WriteFile(p, nil, 0600)
			case "symlink":
				raw, _ := os.ReadFile(p)
				target := filepath.Join(cfg.BaseDir(), "copy.txt")
				os.WriteFile(target, raw, 0600)
				os.Remove(p)
				os.Symlink(target, p)
			}
			before := catchUpView(t, cfg)
			rep := s.CatchUpClassifierContext(context.Background())
			if rep.Error == "" || rep.Published || catchUpView(t, cfg).id != before.id {
				t.Fatalf("damaged source consumed: %+v", rep)
			}
		})
	}
}

func TestCatchUpLabelUnitReadsEachRawVersionOnce(t *testing.T) {
	s, cfg := labelingWorkerFixture(t)
	capture := newResearchCapture(cfg)
	ctx := withResearchCapture(context.Background(), capture)
	day := time.Date(2026, 10, 18, 0, 0, 0, 0, mskZone)
	inputs := map[string]string{}
	rows, err := s.labelCatchUpDaySelected(ctx, day, inputs, "SBER", nil)
	if err != nil || len(rows) == 0 {
		t.Fatalf("labeling did not produce rows: %d, %v", len(rows), err)
	}
	receipt := capture.snapshot()
	var duplicates, directories int
	for _, file := range receipt.Entries {
		if file.Kind == "directory" {
			directories++
		}
		for _, v := range file.Versions {
			duplicates += v.Reads - 1
		}
	}
	t.Logf("physical reads=%d distinct raw files=%d repeated reads=%d directory reads=%d", receipt.Reads, len(inputs), duplicates, directories)
	if !receipt.Complete || receipt.Reads != len(inputs) || duplicates != 0 || directories != 0 {
		t.Error("a selected ticker should use each captured raw version once")
	}
	if _, err := verifyCatchUpInputs(context.Background(), cfg.BaseDir(), inputs); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(cfg.BaseDir(), "raw", "2026/10/16", "SBER.txt")
	if hash, observed := inputs[missing]; !observed || hash != "" {
		t.Fatalf("absent warmup file missing from receipt: %q, %v", hash, observed)
	}
	if err := os.MkdirAll(filepath.Dir(missing), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(missing, []byte("a new source version"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := verifyCatchUpInputs(context.Background(), cfg.BaseDir(), inputs); err == nil {
		t.Fatal("cache masked a raw file that appeared before publication")
	}
}

func TestCatchUpSharesAbsentWarmupAndChecksItBeforePublication(t *testing.T) {
	s, cfg := labelingWorkerFixture(t)
	capture := newResearchCapture(cfg)
	ctx := withResearchCapture(context.Background(), capture)
	inputs := map[string]string{}
	day := time.Date(2026, 10, 17, 0, 0, 0, 0, mskZone)
	label := func(at time.Time) {
		t.Helper()
		if rows, err := s.labelCatchUpDaySelected(ctx, at, inputs, "SBER", nil); err != nil || len(rows) == 0 {
			t.Fatalf("labeling %s: %d rows, %v", at, len(rows), err)
		}
	}
	label(day)
	warmupDay := day.AddDate(0, 0, -1)
	missing := filepath.Join(cfg.BaseDir(), "raw", warmupDay.Format("2006/01/02"), "SBER.txt")
	if hash, observed := inputs[missing]; !observed || hash != "" {
		t.Fatal("absent warmup file was not captured")
	}
	if err := os.MkdirAll(filepath.Dir(missing), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(missing, []byte("late raw source"), 0600); err != nil {
		t.Fatal(err)
	}
	label(day.AddDate(0, 0, 1))
	entry := capture.snapshot().Entries[capture.index["file:raw/2026/10/16/SBER.txt"]]
	if len(entry.Versions) != 1 || entry.Versions[0].State != "absent" || entry.Versions[0].Reads != 1 {
		t.Fatalf("the next day repeated the absent warmup read: %+v", entry)
	}
	if _, err := verifyCatchUpInputs(ctx, cfg.BaseDir(), inputs); err == nil || !strings.Contains(err.Error(), "source changed") {
		t.Fatalf("publication did not reject a later arrival: %v", err)
	}
	if _, err := s.labelCatchUpDaySelected(ctx, warmupDay, inputs, "SBER", nil); err == nil || !strings.Contains(err.Error(), "source changed") {
		t.Fatalf("an explicit target day used a previously absent warmup: %v", err)
	}
}

func TestCatchUpReadCannotReplacePresentVersionWithAbsence(t *testing.T) {
	_, cfg := labelingWorkerFixture(t)
	day := time.Date(2026, 10, 18, 0, 0, 0, 0, mskZone)
	inputs := map[string]string{}
	_, err := readCatchUpTicker(context.Background(), cfg, day, "SBER", inputs)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(cfg.BaseDir(), "raw", day.Format("2006/01/02"), "SBER.txt")
	original := inputs[path]
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := readCatchUpTicker(context.Background(), cfg, day, "SBER", inputs); err == nil || inputs[path] != original {
		t.Fatal("missing raw source replaced evidence of the bytes previously used")
	}
}

func TestCatchUpSharesPresentWarmupAndChecksItBeforePublication(t *testing.T) {
	uncached, cfg := labelingWorkerFixture(t)
	cached := NewAIStrategy(cfg, nil)
	day := time.Date(2026, 10, 17, 0, 0, 0, 0, mskZone)
	label := func(s *AIStrategy, capture *researchInputCapture, inputs map[string]string, cache *catchUpWarmups) []LabeledBar {
		t.Helper()
		ctx := withResearchCapture(context.Background(), capture)
		var labels []LabeledBar
		for _, at := range []time.Time{day, day.AddDate(0, 0, 1)} {
			rows, err := s.labelCatchUpDaySelected(ctx, at, inputs, "SBER", cache)
			if err != nil || len(rows) == 0 {
				t.Fatalf("labeling %s: %d rows, %v", at, len(rows), err)
			}
			labels = append(labels, rows...)
		}
		return labels
	}
	before, after := newResearchCapture(cfg), newResearchCapture(cfg)
	beforeInputs, afterInputs := map[string]string{}, map[string]string{}
	warmups := &catchUpWarmups{files: make(map[string][]Bar)}
	want := label(uncached, before, beforeInputs, nil)
	got := label(cached, after, afterInputs, warmups)
	if !reflect.DeepEqual(want, got) || !reflect.DeepEqual(beforeInputs, afterInputs) {
		t.Fatal("warmup reuse changed the labels or their source set")
	}
	const key = "file:raw/2026/10/17/SBER.txt"
	beforeReceipt, afterReceipt := before.snapshot(), after.snapshot()
	beforeRead := beforeReceipt.Entries[before.index[key]].Versions[0].Reads
	afterRead := afterReceipt.Entries[after.index[key]].Versions[0].Reads
	t.Logf("labeling reads %d → %d (%d labels)", beforeReceipt.Reads, afterReceipt.Reads, len(got))
	if !beforeReceipt.Complete || !afterReceipt.Complete || beforeRead != 2 || afterRead != 1 || afterReceipt.Reads >= beforeReceipt.Reads {
		t.Fatal("the second day reread the present warmup")
	}
	path := catchUpTickerPath(cfg, day, "SBER")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(raw, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := verifyCatchUpInputs(context.Background(), cfg.BaseDir(), afterInputs); err == nil || !strings.Contains(err.Error(), "source changed") {
		t.Fatalf("publication accepted a changed cached file: %v", err)
	}
	if _, err := cached.labelCatchUpDaySelected(context.Background(), day, afterInputs, "SBER", warmups); err == nil || !strings.Contains(err.Error(), "source changed") {
		t.Fatalf("target day reused cached input: %v", err)
	}
}

type catchUpStepContext struct {
	context.Context
	calls, cancelAt int
}

func (c *catchUpStepContext) Err() error {
	c.calls++
	if c.calls >= c.cancelAt {
		return context.Canceled
	}
	return nil
}

func TestCatchUpContextBoostCancellationAndDeterministicCompatibility(t *testing.T) {
	samples := make([]sample, 128)
	for i := range samples {
		samples[i] = sample{x: []float64{float64(i), float64(i % 7)}, y: float64(i%3) / 2, w: 1}
	}
	a, base := fitBoost(samples, 8, 3, .1, .9, rand.New(rand.NewSource(9)))
	b, bbase, err := fitBoostContext(context.Background(), samples, 8, 3, .1, .9, rand.New(rand.NewSource(9)))
	if err != nil || base != bbase || !reflect.DeepEqual(a, b) {
		t.Fatal("context refactor changed weights without cancellation")
	}
	ctx := &catchUpStepContext{Context: context.Background(), cancelAt: 12}
	if trees, _, err := fitBoostContext(ctx, samples, 8, 3, .1, .9, rand.New(rand.NewSource(9))); err != context.Canceled || trees != nil {
		t.Fatal("boost ignored cancellation or returned partial weights", err)
	}
}

type boostTreeInterruption struct {
	context.Context
	fit *boostFit
}

func (ctx boostTreeInterruption) Err() error {
	if len(ctx.fit.trees) == 3 && ctx.fit.selected != nil {
		return context.Canceled
	}
	return ctx.Context.Err()
}

func TestBoostContinuesAfterInterruptedTreeWithoutChangingWeights(t *testing.T) {
	const trees, depth, seed = 8, 3, 9
	samples := make([]sample, 128)
	for i := range samples {
		samples[i] = sample{x: []float64{float64(i), float64(i % 7)}, y: float64(i % 3), w: 1}
	}
	ctx := context.Background()
	onePassRNG := rand.New(rand.NewSource(seed))
	onePass, base, err := fitBoostContext(ctx, samples, trees, depth, .1, .9, onePassRNG)
	if err != nil {
		t.Fatal(err)
	}
	fit, err := newBoostFit(ctx, samples, trees, depth)
	if err != nil {
		t.Fatal(err)
	}
	rng := rand.New(rand.NewSource(seed))
	err = fit.advance(boostTreeInterruption{Context: ctx, fit: fit}, trees, depth, .1, .9, rng)
	if err != context.Canceled || len(fit.trees) != 3 || fit.selected == nil {
		t.Fatalf("fit lost completed trees or the interrupted sample: trees=%d error=%v", len(fit.trees), err)
	}
	if err := fit.advance(ctx, trees, depth, .1, .9, rng); err != nil {
		t.Fatal(err)
	}
	if fit.base != base || !reflect.DeepEqual(fit.trees, onePass) || rng.Int63() != onePassRNG.Int63() {
		t.Fatal("continuation changed the weights or the RNG state")
	}
}

func TestCatchUpAtomicCanceledHeadPublicationPreservesHead(t *testing.T) {
	_, cfg := catchUpAtomicFixture(t)
	before := catchUpView(t, cfg)
	batch, err := beginTrainingBatch(cfg)
	if err != nil {
		t.Fatal(err)
	}
	batch.files = copyTrainingFiles(batch.base)
	id, err := putTrainingBlob(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	batch.files["2026/01/01/.covered"] = id
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := batch.commitContext(ctx, nil); err != context.Canceled || catchUpView(t, cfg).id != before.id {
		t.Fatal("canceled commit changed active head", err)
	}
	// Cancel only after staging a manifest and immediately before atomic head
	// publication. Orphaned blobs must not become authoritative on restart.
	step := &catchUpStepContext{Context: context.Background(), cancelAt: 3}
	if _, err := batch.commitContext(step, nil); err != context.Canceled || catchUpView(t, cfg).id != before.id {
		t.Fatal("late canceled commit changed active head", err)
	}
}

func TestCatchUpRawReceiptIndependentOfWorkspaceLocation(t *testing.T) {
	a, _ := catchUpAtomicFixture(t)
	b, _ := catchUpAtomicFixture(t)
	x, y := a.CatchUpClassifierContext(context.Background()), b.CatchUpClassifierContext(context.Background())
	if x.Error != "" || y.Error != "" || x.RawSourceSHA256 == "" || x.RawSourceSHA256 != y.RawSourceSHA256 {
		t.Fatalf("ephemeral workspace path changed input identity: a=%+v b=%+v", x, y)
	}
}

func TestCatchUpAtomicStorageHoldCannotBeCleared(t *testing.T) {
	for _, late := range []bool{false, true} {
		t.Run(map[bool]string{false: "initial", true: "during fit"}[late], func(t *testing.T) {
			s, cfg := catchUpAtomicFixture(t)
			before := catchUpView(t, cfg)
			if late {
				s.log = func(message string) {
					if strings.Contains(message, "catch-up staged day") {
						s.mu.Lock()
						s.storageError = "latched storage issue"
						s.mu.Unlock()
					}
				}
			} else {
				s.storageError = "latched storage issue"
			}
			rep := s.CatchUpClassifierContext(context.Background())
			if rep.Error == "" || rep.Published || s.storageError == "" || catchUpView(t, cfg).id != before.id {
				t.Fatalf("automatic training cleared hold: %+v", rep)
			}
		})
	}
}

func TestCatchUpAtomicForecastFailureIsReportedAfterClassifierCommit(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	// Outside the classifier's90-day scan, but within the configured730-day
	// forecast window. The classifier transaction may complete independently.
	p := filepath.Join(cfg.BaseDir(), "raw", forecastDate(time.Now()).AddDate(0, 0, -120).Format("2006/01/02"), "SBER.txt")
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("broken forecast input\n"), 0600); err != nil {
		t.Fatal(err)
	}
	rep := s.CatchUpRetrain()
	if !rep.Published || !rep.ModelTrained || rep.ForecastRetrained || !strings.HasPrefix(rep.Error, "forecast:") || rep.Phase != "forecast" || len(rep.PendingPhases) != 2 || !strings.Contains(rep.Summary(), "не завершена") {
		t.Fatalf("forecast failure reported as complete: %+v", rep)
	}
}

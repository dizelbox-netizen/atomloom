package aistrat

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestWorkLimitsStrictConfigurationAndPredictorIdentity(t *testing.T) {
	cfg, e, err := DecodeConfigSource([]byte(`{"catch_up_work":{"max_days":2,"timeout_seconds":9}}`))
	if err != nil || !e.Available || cfg.CatchUpWork.MaxDays != 2 || cfg.CatchUpWork.TimeoutSeconds != 9 || cfg.CatchUpWork.MaxRows != DefaultWorkLimits().MaxRows {
		t.Fatal("runtime policy overlay", cfg.CatchUpWork, err)
	}
	for _, raw := range []string{`{"catch_up_work":{"max_days":-1}}`, `{"catch_up_work":{"max_input_bytes":-1}}`, `{"catch_up_work":{"timeout_seconds":86401}}`, `{"catch_up_work":{"max_rows":1.5}}`, `{"catch_up_work":{"unknown":1}}`} {
		if _, _, err := DecodeConfigSource([]byte(raw)); err == nil {
			t.Fatal("invalid resource policy accepted", raw)
		}
	}
	a := DefaultConfig()
	b := a.Clone()
	b.CatchUpWork = WorkLimits{TimeoutSeconds: 1, MaxDays: 1, MaxRows: 1, MaxInputBytes: 1, MaxInputFiles: 1}
	x, _ := parameterConfigJSON(a)
	y, _ := parameterConfigJSON(b)
	if string(x) != string(y) || strings.Contains(string(x), "catch_up_work") {
		t.Fatal("runtime budget changed predictor artifact")
	}
}

func TestWorkPredictiveConfigurationRemainsStrictWithoutRuntimePolicy(t *testing.T) {
	cfg := DefaultConfig()
	raw, err := parameterConfigJSON(cfg)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParsePredictiveConfiguration(raw)
	if err != nil || parsed.AnalysisIntervalMin != cfg.AnalysisIntervalMin {
		t.Fatal("legacy/predictive receipt rejected", err)
	}
	var shape map[string]any
	if err := json.Unmarshal(raw, &shape); err != nil {
		t.Fatal(err)
	}
	for _, mutation := range []string{"missing", "null", "runtime", "unknown"} {
		copy := map[string]any{}
		for k, v := range shape {
			copy[k] = v
		}
		switch mutation {
		case "missing":
			delete(copy, "model")
		case "null":
			copy["model"] = nil
		case "runtime":
			copy["catch_up_work"] = map[string]any{"max_days": 1}
		case "unknown":
			copy["extra"] = true
		}
		b, _ := json.Marshal(copy)
		if _, err := ParsePredictiveConfiguration(b); err == nil {
			t.Fatal("ambiguous predictor receipt accepted", mutation)
		}
	}
}

func TestWorkStatusReadOnlyMetadataAndDeferredRetry(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	v := s.CatchUpWorkStatus(context.Background())
	if !v.ReadOnly || v.State != "not_started" {
		t.Fatal(v)
	}
	if _, err := os.Stat(catchUpRoot(cfg)); !os.IsNotExist(err) {
		t.Fatal("GET created a job directory")
	}
	s.cfg.CatchUpWork.MaxInputBytes = 1
	rep := s.CatchUpRetrainContext(context.Background())
	if !rep.ResourceDeferred {
		t.Fatal(rep)
	}
	v = s.CatchUpWorkStatus(context.Background())
	if v.State != "deferred" || !v.ResourceDeferred || v.LastError == "" || v.LastPhase == "" {
		t.Fatal(v)
	}
	before, err := os.ReadFile(catchUpProgressPath(cfg))
	if err != nil {
		t.Fatal(err)
	}
	_ = s.CatchUpWorkStatus(context.Background())
	after, _ := os.ReadFile(catchUpProgressPath(cfg))
	if string(before) != string(after) {
		t.Fatal("status read mutated progress")
	}
	s.cfg.CatchUpWork = DefaultWorkLimits()
	if r := s.CatchUpRetrainContext(context.Background()); r.Error != "" || !r.WorkflowComplete {
		t.Fatal(r)
	}
	v = s.CatchUpWorkStatus(context.Background())
	if v.State != "acknowledged" || v.LastError != "" || v.ResourceDeferred {
		t.Fatal(v)
	}
	s.catchUpMu.Lock()
	v = s.CatchUpWorkStatus(context.Background())
	s.catchUpMu.Unlock()
	if v.State != "running" || !v.LocalRunning {
		t.Fatal(v)
	}
}

func TestWorkProfileCPUContextPreservesMathAndDropsCanceledCandidate(t *testing.T) {
	var days []dayL
	for d := 0; d < 10; d++ {
		day := dayL{date: time.Date(2026, 1, 1, 0, 0, 0, 0, mskZone).AddDate(0, 0, d)}
		day.dow = day.date.Weekday()
		for i := 0; i < 160; i++ {
			day.closes = append(day.closes, 100+math.Sin(float64(i+d)/12)+float64(i)*.01)
			day.mins = append(day.mins, 600+i*5)
		}
		days = append(days, day)
	}
	profile := buildShapeProfile("SBER", days, 5, 3, 3, 0, 0)
	cfg := DefaultConfig().Shape
	a := trainPathModel(profile, cfg)
	b := trainPathModelContext(context.Background(), profile, cfg)
	if a == nil || !reflect.DeepEqual(a, b) {
		t.Fatal("context changed ridge/profile math")
	}
	step := &catchUpStepContext{Context: context.Background(), cancelAt: 4000}
	if candidate := trainPathModelContext(step, profile, cfg); candidate != nil || step.calls < 4000 {
		t.Fatal("canceled CPU path returned a usable candidate")
	}
}

func TestWorkBudgetExactBoundariesAndStickyRefusal(t *testing.T) {
	ctx, cancel, w, err := newWorkContext(context.Background(), WorkLimits{MaxInputBytes: 10, MaxInputFiles: 1, MaxRows: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	if workSpend(ctx, "a", 5, 1) != nil || workSpend(ctx, "a", 5, 1) != nil {
		t.Fatal("exact limit refused")
	}
	if u := w.snapshot(); u.Bytes != 10 || u.Files != 1 || u.Rows != 2 {
		t.Fatal(u)
	}
	if !errors.Is(workSpend(ctx, "b", 0, 0), ErrWorkBudget) || !errors.Is(workSpend(ctx, "a", 0, 0), ErrWorkBudget) || !errors.Is(workCheck(ctx), ErrWorkBudget) {
		t.Fatal("resource refusal was not latched")
	}
	for _, limits := range []WorkLimits{{MaxRows: -1}, {MaxInputFiles: -1}, {MaxDays: -1}, {MaxInputBytes: -1}, {TimeoutSeconds: -1}} {
		if _, _, _, err := newWorkContext(context.Background(), limits); err == nil {
			t.Fatal("negative resource policy accepted")
		}
	}
}

func TestWorkReadBudgetAndCancellationDoNotPublishAnything(t *testing.T) {
	p := filepath.Join(t.TempDir(), "source.txt")
	if err := os.WriteFile(p, make([]byte, 100), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel, _, _ := newWorkContext(context.Background(), WorkLimits{MaxInputBytes: 99})
	defer cancel()
	if _, err := trainingReadContext(ctx, p, 1000); !errors.Is(err, ErrWorkBudget) {
		t.Fatal("oversized input read", err)
	}
	ctx2, stop := context.WithCancel(context.Background())
	stop()
	if _, err := trainingReadContext(ctx2, p, 1000); err != context.Canceled {
		t.Fatal("canceled read", err)
	}
	raw, err := trainingRead(p, 1000)
	if err != nil || len(raw) != 100 {
		t.Fatal("ordinary read changed", err)
	}
}

func TestCatchUpWorkflowResumesForecastAfterCancellation(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.log = func(message string) {
		if strings.Contains(message, "[forecast-net] эпоха") {
			cancel()
		}
	}
	rep := s.CatchUpRetrainContext(ctx)
	if rep.Error == "" || !rep.ModelTrained || !rep.Published || rep.ForecastRetrained || rep.WorkflowComplete || rep.Phase != "forecast" || len(rep.PendingPhases) != 2 {
		t.Fatalf("canceled phase: %+v", rep)
	}
	v := catchUpView(t, cfg)
	modelID := v.Model
	p, err := loadCatchUpProgress(context.Background(), cfg)
	if err != nil || !p.ForecastPending || p.ClassifierModelID != modelID {
		t.Fatal("lost pending forecast", p, err)
	}
	r := NewAIStrategy(cfg, nil)
	again := r.CatchUpRetrainContext(context.Background())
	if again.Error != "" || again.ModelTrained || again.ForecastRetrained || !again.WorkflowComplete ||
		again.ForecastReview == nil || again.ForecastReview.Decision != "insufficient_validation" || catchUpView(t, cfg).Model != modelID {
		t.Fatalf("restart lost phase or retrained classifier: %+v", again)
	}
	p, err = loadCatchUpProgress(context.Background(), cfg)
	if err != nil || p.ForecastPending || p.ShapesPending {
		t.Fatal(p, err)
	}
}

func TestCatchUpWorkflowCrashAfterClassifierBeforeProgress(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	rep := s.CatchUpClassifierContext(context.Background())
	if rep.Error != "" || !rep.ModelTrained {
		t.Fatal(rep)
	}
	if _, err := os.Stat(catchUpProgressPath(cfg)); !os.IsNotExist(err) {
		t.Fatal("fixture already has workflow progress")
	}
	before := catchUpView(t, cfg).Model
	r := NewAIStrategy(cfg, nil)
	rep = r.CatchUpRetrainContext(context.Background())
	if rep.Error != "" || rep.ModelTrained || rep.ForecastRetrained || !rep.WorkflowComplete ||
		rep.ForecastReview == nil || rep.ForecastReview.Decision != "insufficient_validation" || catchUpView(t, cfg).Model != before {
		t.Fatalf("committed classifier was not recovered: %+v", rep)
	}
	if r.mdl.fit == nil || len(r.mdl.fit.RawInputs) == 0 || r.mdl.fit.RawInputsSHA256 == "" {
		t.Fatal("raw source receipt was lost across classifier commit/recovery")
	}
}

func TestCatchUpWorkflowCrashAfterForecastBeforeProgressAck(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	cut := time.Now().AddDate(0, 0, -cfg.Model.ForecastRetrainDays)
	if _, err := s.buildForecastNet(filepath.Join(cfg.BaseDir(), "raw"), cut); err != nil {
		t.Fatal(err)
	}
	rep := s.CatchUpRetrainContext(context.Background())
	if rep.Error != "" || !rep.WorkflowComplete {
		t.Fatal(rep)
	}
	forecast, err := readForecastSnapshot(cfg)
	if err != nil {
		t.Fatal(err)
	}
	p, err := loadCatchUpProgress(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	p.ForecastPending, p.ShapesPending, p.ForecastStoreID = true, true, ""
	if err := saveCatchUpProgress(cfg, p); err != nil {
		t.Fatal(err)
	}
	fitLogs := 0
	r := NewAIStrategy(cfg, func(message string) {
		if strings.Contains(message, "[forecast-net] обучение:") {
			fitLogs++
		}
	})
	rep = r.CatchUpRetrainContext(context.Background())
	after, err := readForecastSnapshot(cfg)
	if err != nil || rep.Error != "" || !rep.WorkflowComplete || rep.ForecastRetrained || fitLogs != 0 || after.id != forecast.id || !rep.ShapesRefreshed {
		t.Fatalf("committed forecast was not reused: %+v fits%d err%v", rep, fitLogs, err)
	}
}

func TestCatchUpWorkflowResourceRefusalAndBudgetChangeRetry(t *testing.T) {
	for _, kind := range []string{"bytes", "files", "rows"} {
		t.Run(kind, func(t *testing.T) {
			s, cfg := catchUpAtomicFixture(t)
			before := catchUpView(t, cfg).id
			switch kind {
			case "bytes":
				s.cfg.CatchUpWork.MaxInputBytes = 1
			case "files":
				s.cfg.CatchUpWork.MaxInputFiles = 1
			case "rows":
				s.cfg.CatchUpWork.MaxRows = 2
			}
			rep := s.CatchUpRetrainContext(context.Background())
			if rep.Error == "" || !rep.ResourceDeferred || rep.Published || rep.WorkflowComplete || catchUpView(t, cfg).id != before {
				t.Fatalf("resource limit failed open: %+v", rep)
			}
			s.cfg.CatchUpWork = DefaultWorkLimits()
			rep = s.CatchUpRetrainContext(context.Background())
			if rep.Error != "" || !rep.WorkflowComplete {
				t.Fatalf("budget retry failed: %+v", rep)
			}
		})
	}
}

func TestCatchUpWorkflowFitsShapeSnapshotWithinSingleScanBudget(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	s.cfg.Shape.MinDays = 2
	if report := s.CatchUpRetrainContext(context.Background()); report.Error != "" || !report.WorkflowComplete {
		t.Fatalf("initial fit: %+v", report)
	}
	unchanged := s.CatchUpRetrainContext(context.Background())
	if unchanged.Error != "" || !unchanged.WorkflowComplete || unchanged.ShapesRefreshed {
		t.Fatalf("matching snapshot: %+v", unchanged)
	}
	// Simulate loss of the in-memory profiles while retaining verified classifier
	// and forecast generations. Reading their inputs and the shape inputs once
	// fits the same row budget as checking an already-loaded shape snapshot.
	before := s.Info().ShapeHistoryQuality
	if before.InputID == "" || before.ProfileTickerDays != 3 {
		t.Fatalf("initial profile missing: %+v", before)
	}
	s.applyShapeHistory(nil, ShapeHistoryQuality{}, "")
	s.cfg.CatchUpWork.MaxRows = unchanged.Usage.Rows
	restored := s.CatchUpRetrainContext(context.Background())
	if restored.Error != "" || !restored.WorkflowComplete || !restored.ShapesRefreshed {
		t.Fatalf("one-scan recovery: %+v", restored)
	}
	p, err := loadCatchUpProgress(context.Background(), cfg)
	if err != nil || p == nil || p.ShapesPending || p.ShapeInputID != before.InputID || s.Info().ShapeHistoryQuality != before {
		t.Fatalf("recovery changed the profile inputs or missed the checkpoint: %+v, %v", p, err)
	}
}

func TestCatchUpWorkflowFiniteDayBatchesRetainBacklog(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	s.cfg.CatchUpWork.MaxDays = 3 // includes a mature train date after purging validation overlap
	root, _ := cfg.Dir("raw")
	for i := 4; i <= 5; i++ {
		writeWSDay(t, root, forecastDate(time.Now()).AddDate(0, 0, -i), "SBER", vsDay(100+float64(i)))
	}
	for i, want := range []int{2, 0} {
		rep := s.CatchUpRetrainContext(context.Background())
		if rep.Error != "" || rep.Days > 3 || rep.RemainingDays != want || rep.WorkflowComplete != (want == 0) {
			t.Fatalf("batch%d lost backlog: %+v", i, rep)
		}
	}
}

func TestCatchUpWorkflowDeadlineAndBusyHaveNoLateMutation(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	before := catchUpView(t, cfg).id
	s.catchUpMu.Lock()
	rep := s.CatchUpRetrainContext(context.Background())
	s.catchUpMu.Unlock()
	if rep.Error == "" || rep.Published {
		t.Fatal("parallel workflow accepted")
	}
	s.mu.Lock()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	started := time.Now()
	rep = s.CatchUpRetrainContext(ctx)
	cancel()
	s.mu.Unlock()
	if rep.Error == "" || !rep.ResourceDeferred || rep.Published || time.Since(started) > time.Second || catchUpView(t, cfg).id != before {
		t.Fatalf("deadline failed: %+v", rep)
	}
	unlock, err := lockTrainingStore(catchUpRoot(cfg))
	if err != nil {
		t.Fatal(err)
	}
	rep = s.CatchUpRetrainContext(context.Background())
	unlock()
	if rep.Error == "" || rep.Published {
		t.Fatal("cross-process workflow lease ignored")
	}
}

func TestCatchUpWorkflowDamagedProgressNeverBecomesFreshStart(t *testing.T) {
	for _, damage := range []string{"invalid", "future schema", "symlink"} {
		t.Run(damage, func(t *testing.T) {
			s, cfg := catchUpAtomicFixture(t)
			before := catchUpView(t, cfg).id
			unlock, err := lockTrainingStore(catchUpRoot(cfg))
			if err != nil {
				t.Fatal(err)
			}
			unlock()
			p := catchUpProgressPath(cfg)
			switch damage {
			case "invalid":
				os.WriteFile(p, []byte("{"), 0600)
			case "future schema":
				os.WriteFile(p, []byte(`{"version":99}`), 0600)
			case "symlink":
				target := filepath.Join(cfg.BaseDir(), "other.json")
				os.WriteFile(target, []byte(`{}`), 0600)
				os.Symlink(target, p)
			}
			rep := s.CatchUpRetrainContext(context.Background())
			if rep.Error == "" || rep.Published || rep.WorkflowComplete || catchUpView(t, cfg).id != before {
				t.Fatalf("progress corruption reset silently: %+v", rep)
			}
		})
	}
}

func TestCatchUpWorkflowChangedCommittedRawCannotReuseCoverage(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	rep := s.CatchUpRetrainContext(context.Background())
	if rep.Error != "" {
		t.Fatal(rep)
	}
	before := catchUpView(t, cfg).Model
	p := filepath.Join(cfg.BaseDir(), "raw", forecastDate(time.Now()).AddDate(0, 0, -1).Format("2006/01/02"), "SBER.txt")
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, append(raw, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	r := NewAIStrategy(cfg, nil)
	rep = r.CatchUpRetrainContext(context.Background())
	if rep.Error == "" || !strings.Contains(rep.Error, "source continuity") || rep.WorkflowComplete || rep.Published || catchUpView(t, cfg).Model != before {
		t.Fatalf("changed raw reused old labels: %+v", rep)
	}
}

func TestCatchUpContextNeuralAndProfileCancellationPreservesPublication(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	before, err := readForecastSnapshot(cfg)
	if err != nil {
		t.Fatal(err)
	}
	step := &catchUpStepContext{Context: context.Background(), cancelAt: 100}
	if _, err := s.buildForecastNetContext(step, filepath.Join(cfg.BaseDir(), "raw"), time.Time{}); !errors.Is(err, context.Canceled) {
		t.Fatal("neural work ignored cancellation", err)
	}
	after, err := readForecastSnapshot(cfg)
	if err != nil || before.id != after.id {
		t.Fatal("canceled network published", err)
	}
	s.shapes = map[string]*shapeProfile{"OLD": {nDays: 1}}
	epoch := s.forecastEpoch.Load()
	step = &catchUpStepContext{Context: context.Background(), cancelAt: 100}
	if err := s.refreshShapesAtContext(step, time.Now()); !errors.Is(err, context.Canceled) {
		t.Fatal("profile work ignored cancellation", err)
	}
	if s.shapes["OLD"] == nil || s.forecastEpoch.Load() != epoch {
		t.Fatal("canceled profile cleared/published state")
	}
}

func TestCatchUpWorkflowSmallDayBudgetCannotBypassValidationPurging(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	s.cfg.CatchUpWork.MaxDays = 2
	before := catchUpView(t, cfg).id
	rep := s.CatchUpRetrainContext(context.Background())
	if rep.Error == "" || rep.Published || rep.WorkflowComplete || rep.RemainingDays != 1 || catchUpView(t, cfg).id != before {
		t.Fatalf("small batch bypassed mature train/validation split: %+v", rep)
	}
	if retry := s.CatchUpRetrainContext(context.Background()); retry.Error != "" || !retry.WorkflowComplete {
		t.Fatalf("bounded retry could not extend the staged maturity window: %+v", retry)
	}
}

func TestCatchUpContextRestoringForecastWaitIsCancelable(t *testing.T) {
	s, _ := catchUpAtomicFixture(t)
	epoch := s.forecastEpoch.Load()
	s.forecastMu.Lock()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	err := s.applyForecastSnapshotContext(ctx, &forecastSnapshot{})
	cancel()
	s.forecastMu.Unlock()
	if err == nil || s.forecastEpoch.Load() != epoch || s.fnet != nil {
		t.Fatal("canceled restore eventually applied")
	}
}

func TestCatchUpNeuralContextPreservesDeterministicMath(t *testing.T) {
	series := []fSeries{{}}
	for i := 0; i < 80; i++ {
		series[0].closes = append(series[0].closes, 100+math.Sin(float64(i)/8))
		series[0].mins = append(series[0].mins, 600+i*5)
	}
	a, b := newFnet(), newFnet()
	a.train(series, nil)
	if err := b.trainContext(context.Background(), series, nil); err != nil || !reflect.DeepEqual(a, b) {
		t.Fatal("context changed neural math", err)
	}
	x, y, z, n := evalForecast(a, series)
	xx, yy, zz, nn, err := evalForecastContext(context.Background(), a, series)
	if err != nil || x != xx || y != yy || z != zz || n != nn {
		t.Fatal("context changed evaluation")
	}
}

func TestCatchUpRawLineageOwnedValidatedAndDurable(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	rep := s.CatchUpClassifierContext(context.Background())
	if rep.Error != "" {
		t.Fatal(rep)
	}
	fit := cloneFit(s.mdl.fit)
	if fit == nil || fit.validate() != nil || len(fit.RawInputs) == 0 {
		t.Fatal("no durable receipt")
	}
	for key := range fit.RawInputs {
		fit.RawInputs[key] = "altered"
		break
	}
	if fit.validate() == nil || s.mdl.fit.validate() != nil {
		t.Fatal("raw receipt aliases active lineage or accepts changed checksum")
	}
	v := catchUpView(t, cfg)
	raw, err := v.model()
	if err != nil {
		t.Fatal(err)
	}
	var saved savedModel
	if json.Unmarshal(raw, &saved) != nil || saved.Fit == nil || saved.Fit.RawInputsSHA256 != s.mdl.fit.RawInputsSHA256 {
		t.Fatal("receipt not in the atomic model artifact")
	}
}

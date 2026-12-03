package aistrat

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// NewAIStrategy retains the allocation/metadata interface. Work failures are
// visible in storage state/logs; callers needing an error use the context API.
func NewAIStrategy(cfg Config, log func(string)) *AIStrategy {
	s, _ := NewAIStrategyContext(context.Background(), cfg, log)
	return s
}

func NewAIStrategyContext(parent context.Context, cfg Config, log func(string)) (*AIStrategy, error) {
	s := newAIStrategyState(cfg, log)
	ctx, cancel, _, err := newWorkContext(parent, s.cfg.CatchUpWork)
	if err != nil {
		s.storageError = "startup metadata unavailable: " + err.Error()
		return s, err
	}
	defer cancel()
	id, err := trainingModelIdentityContext(ctx, s.cfg)
	if err != nil {
		s.storageError = "startup metadata unavailable: " + err.Error()
		s.log("[aistrat] ERROR training storage: " + err.Error())
		return s, err
	}
	s.modelStorageID = id
	if err := s.accStore.LoadContext(ctx); err != nil {
		if workCheck(ctx) != nil {
			s.accStore.markInitialAccuracyDeferred()
		}
		s.log("[aistrat] WARN загрузка пер-тикерной точности: " + err.Error())
		return s, err
	}
	return s, nil
}

// StartAIStrategyContext covers production allocation, accuracy, model/dataset
// loading, optional cold fit and recorder start with one shared work budget.
// It launches no detached tasks. The polling owner runs/joins startup research.
func StartAIStrategyContext(parent context.Context, cfg Config, log func(string)) (*AIStrategy, error) {
	s := newAIStrategyState(cfg, log)
	ctx, cancel, work, err := s.workerContext(parent)
	if err != nil {
		return s, err
	}
	defer cancel()
	_, err = s.openResearchContext(ctx, work, "startup_open", false, true)
	return s, err
}

// LoadAIStrategyArchive loads saved models for historical display. It does not
// start the recorder, fit a replacement model or resume a research job.
func LoadAIStrategyArchive(parent context.Context, cfg Config, log func(string)) (*AIStrategy, error) {
	s := newAIStrategyState(cfg, log)
	ctx, cancel, _, err := newWorkContext(parent, s.cfg.CatchUpWork)
	if err != nil {
		return s, err
	}
	defer cancel()
	forecast, forecastErr := readForecastSnapshotContext(ctx, s.cfg)
	if forecastErr == nil {
		forecastErr = s.applyForecastSnapshotContext(ctx, forecast)
	}
	if forecastErr != nil {
		s.forecastStoreFailure()
	}
	training, trainingErr := s.prepareStartupTrainingContext(ctx, false)
	if trainingErr == nil {
		s.mdl, s.dataset, s.modelStorageID = training.model, training.dataset, training.view.Model
	} else {
		s.storageError = trainingErr.Error()
	}
	accuracyErr := s.accStore.LoadContext(ctx)
	return s, errors.Join(forecastErr, trainingErr, accuracyErr)
}

func (s *AIStrategy) OpenContext(parent context.Context) error {
	ctx, cancel, work, err := s.workerContext(parent)
	if err != nil {
		return err
	}
	defer cancel()
	_, err = s.openResearchContext(ctx, work, "startup_open", false, false)
	return err
}

type startupTraining struct {
	view       *trainingSnapshot
	model      *TradingModel
	dataset    []LabeledBar
	asOf       time.Time
	coldFit    bool
	evaluation *EvalResult
}

func (s *AIStrategy) prepareStartupTrainingContext(ctx context.Context, allowColdFit bool) (*startupTraining, error) {
	v, err := readTrainingSnapshotContext(ctx, s.cfg)
	if err != nil {
		return nil, err
	}
	m := NewTradingModel(s.cfg.Model, FeatureDim(s.cfg))
	m.SetStrategyNames(s.cfg.StrategyNames)
	if v.Model != "" {
		raw, err := v.modelContext(ctx)
		if err != nil {
			return nil, err // corrupt declared model can never become a cold start
		}
		if err := m.loadModelBytes(raw); err != nil {
			return nil, err
		}
	}
	ds, err := loadTrainingDatasetContext(ctx, v, time.Time{})
	if err != nil {
		return nil, err
	}
	latest := latestLabelObservation(ds)
	if latest.After(time.Now()) {
		latest = time.Now() // future label maturity cannot train the cold model
	}
	m.replaySavedEvaluation(ctx, ds, latest)
	ds = s.trimWindow(ds, latest)
	p := &startupTraining{view: v, model: m, dataset: ds, asOf: latest}
	if allowColdFit {
		if err := s.fitStartupTrainingContext(ctx, p); err != nil {
			return nil, err
		}
	}
	return p, workCheck(ctx)
}

func (s *AIStrategy) fitStartupTrainingContext(ctx context.Context, p *startupTraining) error {
	if p.model.Trained() || len(p.dataset) == 0 {
		return nil
	}
	train, val := s.splitVal(p.dataset, p.asOf)
	if len(train) == 0 {
		return nil
	}
	if err := s.rawHistoryReadyContext(ctx); err != nil {
		return err
	}
	// A valid saved optimizer seed retains the former cold-start behavior.
	// It is distinct from an unreadable declared model.
	m := NewTradingModel(s.cfg.Model, FeatureDim(s.cfg))
	m.SetStrategyNames(p.model.strategyNames())
	p.model = m
	s.log("[aistrat] cold start: подготовка изолированного кандидата")
	if err := m.trainContext(ctx, train, true); err != nil {
		return err
	}
	if len(val) > 0 {
		eval, err := m.evaluateCandidateContext(ctx, val)
		if err != nil {
			return err
		}
		p.evaluation = eval
	}
	p.coldFit = true
	return nil
}

func (s *AIStrategy) installStartupTrainingContext(ctx context.Context, previous *TradingModel, generation uint64, stored string, p *startupTraining) error {
	if p.coldFit {
		batch := &trainingBatch{base: p.view, files: copyTrainingFiles(p.view)}
		return s.publishTrainingContext(ctx, previous, generation, p.model, p.dataset, batch)
	}
	// Load from one immutable view and verify it is still current while holding
	// the cooperating writer lease. No parsing or dataset scan holds live mu.
	unlock, err := lockTrainingStore(trainingRoot(s.cfg))
	if err != nil {
		return err
	}
	defer unlock()
	current, err := readTrainingSnapshotContext(ctx, s.cfg)
	if err != nil || current.id != p.view.id {
		return fmt.Errorf("startup training source changed before installation")
	}
	if err := catchUpLock(ctx, s.mu.TryLock); err != nil {
		return err
	}
	defer s.mu.Unlock()
	if err := catchUpLock(ctx, previous.mu.TryRLock); err != nil {
		return err
	}
	defer previous.mu.RUnlock()
	if s.mdl != previous || previous.generation != generation || s.modelStorageID != stored {
		return fmt.Errorf("startup model changed before installation")
	}
	s.mdl, s.dataset, s.modelStorageID = p.model, p.dataset, p.view.Model
	s.storageError = ""
	s.invalidateRecommendationsLocked()
	return nil
}

func (s *AIStrategy) startupStorageFailure(ctx context.Context, cause error) error {
	if err := workCheck(ctx); err != nil {
		return err // a canceled read is not evidence of corrupt committed bytes
	}
	if err := catchUpLock(ctx, s.mu.TryLock); err != nil {
		return err
	}
	defer s.mu.Unlock()
	s.storageError = cause.Error()
	s.mdl = NewTradingModel(s.cfg.Model, FeatureDim(s.cfg))
	s.mdl.SetStrategyNames(s.cfg.StrategyNames)
	s.dataset = nil
	s.invalidateRecommendationsLocked()
	return cause
}

// Hydrate the exact models recorded before the held attempt while preserving
// the research journal and its review barrier.
func (s *AIStrategy) restoreModelsBeforeResearchReview(ctx context.Context) error {
	if err := catchUpLock(ctx, s.forecastMu.TryRLock); err != nil {
		return err
	}
	forecastMissing := s.forecastStoreID == ""
	s.forecastMu.RUnlock()
	classifierMissing := !s.Trained()
	if !classifierMissing && !forecastMissing {
		return nil
	}
	unlock, err := lockTrainingStore(dailyBarrierRoot(s.cfg))
	if err != nil {
		return err
	}
	defer unlock()
	barrier, err := readDailyBarrier(ctx, s.cfg)
	if err != nil || barrier == nil || barrier.State != "review" {
		return err
	}
	if barrier.Issue != "unfinished_attempt" && barrier.Issue != "source_changed" {
		return nil
	}
	if _, _, err := readResearchReviewLog(ctx, s.cfg, barrier, false); err != nil {
		return err
	}
	day, err := time.ParseInLocation(time.DateOnly, barrier.Day, mskZone)
	if err != nil {
		return err
	}
	view, err := readDailyJob(ctx, s.cfg, day, true)
	if err != nil || view == nil || view.start == nil || view.last == nil {
		return err // a crash before the start record has no known prior model reference
	}
	if view.start.Attempt != view.last.Attempt || view.start.Start.Mode != barrier.Mode {
		return fmt.Errorf("saved AI models: research attempt does not match the journal")
	}
	before := view.start.Start.Before
	if barrier.Issue == "unfinished_attempt" {
		if view.start.Attempt != barrier.Attempt || view.last.Kind != "start" &&
			(view.last.Kind != "review" || view.last.Issue != barrier.Issue) {
			return fmt.Errorf("saved AI models: interrupted research boundary does not match the journal")
		}
	} else if err := verifySourceChangeModelBoundary(ctx, s.cfg, day, barrier, view); err != nil {
		return err
	}
	if !before.Observed || before.Classifier == "" && before.Forecast == "" {
		return nil
	}
	config, err := parameterConfigJSON(s.cfg)
	if err != nil || view.start.Start.ConfigSHA256 != trainingHash(config) {
		return fmt.Errorf("saved AI models: configuration differs from the held research attempt")
	}
	var classifierErr, forecastErr error
	if classifierMissing && trainingDigest(before.Classifier) {
		classifierErr = s.restoreClassifierBeforeResearch(ctx, before)
	}
	if forecastMissing && trainingDigest(before.Forecast) {
		forecastErr = s.restoreForecastBeforeResearch(ctx, before.Forecast)
	}
	return errors.Join(classifierErr, forecastErr)
}

func verifySourceChangeModelBoundary(ctx context.Context, cfg Config, day time.Time, barrier *dailyJobBarrier, view *dailyJobView) error {
	boundaryErr := fmt.Errorf("saved AI models: source-change boundary does not match the journal")
	if !dailyResearchMode(barrier.Mode) {
		return boundaryErr
	}
	terminal := view.last
	if barrier.Event == "" {
		// A retry has its own attempt ID. Preflight records the rejection on
		// the preceding attempt, which had already recorded its outcome.
		if barrier.Outcome != "" || view.last.Kind != "review" || view.last.Issue != barrier.Issue {
			return boundaryErr
		}
		var err error
		terminal, err = readDailyJobObject(ctx, dailyJobRoot(cfg, day), view.last.Parent)
		if err != nil {
			return errors.Join(boundaryErr, err)
		}
	} else if barrier.Event != view.head.Last || barrier.Attempt != terminal.Attempt ||
		barrier.Outcome != "review_required" || terminal.End == nil ||
		terminal.End.Status != barrier.Outcome || terminal.End.Issue != barrier.Issue {
		return boundaryErr
	}
	if terminal.Kind != "terminal" || terminal.Attempt != view.start.Attempt ||
		terminal.End.After != view.start.Start.Before {
		return fmt.Errorf("saved AI models: the held attempt lacks unchanged pre-research model references")
	}
	return nil
}

func (s *AIStrategy) restoreClassifierBeforeResearch(ctx context.Context, before dailyModelRefs) error {
	unlock, err := lockTrainingStore(trainingRoot(s.cfg))
	if err != nil {
		return err
	}
	defer unlock()
	view, err := readTrainingSnapshotContext(ctx, s.cfg)
	if err != nil || view.Model != before.Classifier {
		return fmt.Errorf("saved classifier: current artifact differs from the pre-research model or is unavailable")
	}
	raw, err := view.modelContext(ctx)
	if err != nil {
		return err
	}
	model := NewTradingModel(s.cfg.Model, FeatureDim(s.cfg))
	model.SetStrategyNames(s.cfg.StrategyNames)
	if err := model.loadModelBytes(raw); err != nil {
		return err
	}
	var rawID, datasetID string
	if model.fit != nil {
		rawID, datasetID = model.fit.RawInputsSHA256, model.fit.DatasetSHA256
	}
	if !model.Trained() || rawID != before.ClassifierRaw || datasetID != before.ClassifierDataset {
		return fmt.Errorf("saved classifier: training evidence differs from the pre-research model")
	}
	if err := catchUpLock(ctx, s.mu.TryLock); err != nil {
		return err
	}
	defer s.mu.Unlock()
	if !s.mdl.Trained() {
		s.mdl, s.modelStorageID, s.storageError = model, view.Model, ""
		s.invalidateRecommendationsLocked()
	}
	return nil
}

func (s *AIStrategy) restoreForecastBeforeResearch(ctx context.Context, expected string) error {
	unlock, err := lockTrainingStore(forecastRoot(s.cfg))
	if err != nil {
		return err
	}
	defer unlock()
	view, err := readForecastSnapshotContext(ctx, s.cfg)
	if err != nil || view.id != expected {
		return fmt.Errorf("saved forecast: current artifact differs from the pre-research forecast or is unavailable")
	}
	return s.applyForecastSnapshotContext(ctx, view)
}

func (s *AIStrategy) openContext(ctx context.Context) (bool, error) {
	return s.openContextReport(ctx, nil, nil)
}

func (s *AIStrategy) openContextReport(ctx context.Context, report *CatchUpReport, prepare func(context.Context) (*startupTraining, error)) (bool, error) {
	if err := catchUpLock(ctx, s.lifecycleMu.TryLock); err != nil {
		return false, err
	}
	defer s.lifecycleMu.Unlock()
	if !s.catchUpMu.TryLock() {
		return false, fmt.Errorf("startup research workflow busy")
	}
	defer s.catchUpMu.Unlock()
	if err := catchUpLock(ctx, s.mu.TryRLock); err != nil {
		return false, err
	}
	if s.running {
		s.mu.RUnlock()
		return false, nil
	}
	previous, stored := s.mdl, s.modelStorageID
	if err := catchUpLock(ctx, previous.mu.TryRLock); err != nil {
		s.mu.RUnlock()
		return false, err
	}
	generation := previous.generation
	previous.mu.RUnlock()
	s.mu.RUnlock()
	if err := s.accStore.LoadContext(ctx); err != nil {
		if workCheck(ctx) != nil {
			s.accStore.markInitialAccuracyDeferred()
		}
		return false, err
	}
	var p *startupTraining
	var err error
	if prepare == nil {
		p, err = s.prepareStartupTrainingContext(ctx, true)
	} else {
		p, err = prepare(ctx)
		if err == nil {
			err = s.fitStartupTrainingContext(ctx, p)
		}
	}
	if err != nil {
		return false, s.startupStorageFailure(ctx, err)
	}
	if err := s.installStartupTrainingContext(ctx, previous, generation, stored, p); err != nil {
		return false, err
	}
	if p.coldFit {
		if report != nil {
			report.ModelTrained, report.Published = true, true
		}
		s.ApplyTickerAccuracy(p.evaluation) // existing post-commit bounded-size receipt
		s.log("[aistrat] модель обучена из размеченного датасета (cold start)")
	} else if p.model.Trained() {
		s.log("[aistrat] модель загружена, artifact=" + p.view.Model)
	}
	forecastUpdate, forecastErr := s.beginForecastUpdateContext(ctx)
	if forecastErr != nil {
		if workCheck(ctx) != nil {
			return false, workCheck(ctx)
		}
	} else {
		err := s.applyForecastSnapshotContext(ctx, forecastUpdate.base)
		forecastUpdate.close()
		if err != nil {
			return false, err
		}
	}
	if err := s.rec.startRecordingContext(ctx); err != nil {
		return false, err
	}
	// If cancellation races with successful recorder start, finalize only raw
	// using its own bounded cleanup budget. Do not leave an unowned writer.
	if err := catchUpLock(ctx, s.mu.TryLock); err != nil {
		cleanup, cancel, _, cleanupErr := newWorkContext(context.WithoutCancel(ctx), s.cfg.CatchUpWork)
		if cleanupErr == nil {
			cleanupErr = s.rec.endRecordingContext(cleanup)
			cancel()
		}
		return false, errors.Join(err, cleanupErr)
	}
	s.running = true
	s.mu.Unlock()
	return true, forecastErr
}

// Called only by a tracked owner. A single budget covers retrying startup and
// either all catch-up phases or a profiles-only refresh when catch-up is off.
func (s *AIStrategy) StartupResearchContext(parent context.Context, catchUp bool) error {
	ctx, cancel, work, err := s.workerContext(parent)
	if err != nil {
		return err
	}
	defer cancel()
	mode := "startup_profiles"
	if catchUp {
		mode = "startup_catchup"
	}
	report, err := s.runWorkerResearch(ctx, work, mode, func(ctx context.Context, report *CatchUpReport) error {
		if _, err := s.openContextReport(ctx, report, nil); err != nil {
			return err
		}
		if !catchUp {
			err := s.refreshStartupShapesContext(ctx, time.Now())
			report.ShapesRefreshed, report.WorkflowComplete = err == nil, err == nil
			return err
		}
		core := s.catchUpWorkflowContext(ctx, work, nil)
		core.ModelTrained = core.ModelTrained || report.ModelTrained
		core.Published = core.Published || report.Published
		*report = *core
		return workerReportError(ctx, report)
	})
	s.log(report.Summary())
	return s.collectAfterResearchRefusal(ctx, err)
}

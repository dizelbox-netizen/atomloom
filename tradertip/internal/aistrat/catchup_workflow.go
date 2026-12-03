package aistrat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"tradertip/internal/durablefile"
)

// Phase acknowledgements are receipts, never model/risk/execution authority.
// Classifier and forecast manifests remain the authoritative committed state.
type catchUpProgress struct {
	Version           int       `json:"version"`
	ConfigSHA256      string    `json:"configSHA256"`
	ClassifierModelID string    `json:"classifierModelID"`
	ForecastInputID   string    `json:"forecastInputID"`
	ForecastStoreID   string    `json:"forecastStoreID"`
	ShapeInputID      string    `json:"shapeInputID"`
	ForecastPending   bool      `json:"forecastPending"`
	ShapesPending     bool      `json:"shapesPending"`
	LastError         string    `json:"lastError,omitempty"`
	LastPhase         string    `json:"lastPhase,omitempty"`
	Usage             WorkUsage `json:"usage"`
	ResourceDeferred  bool      `json:"resourceDeferred"`
	RemainingDays     int       `json:"remainingDays"`
	UpdatedAt         time.Time `json:"updatedAt"`
}

func catchUpRoot(cfg Config) string         { return filepath.Join(cfg.BaseDir(), "catchup-work") }
func catchUpProgressPath(cfg Config) string { return filepath.Join(catchUpRoot(cfg), "progress.json") }
func loadCatchUpProgress(ctx context.Context, cfg Config) (*catchUpProgress, error) {
	raw, err := trainingReadContext(ctx, catchUpProgressPath(cfg), 1<<20)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var p catchUpProgress
	if trainingJSON(raw, &p) != nil || p.Version != 1 || !trainingDigest(p.ConfigSHA256) || p.ClassifierModelID != "" && !trainingDigest(p.ClassifierModelID) || p.ForecastInputID != "" && !trainingDigest(p.ForecastInputID) || p.ShapeInputID != "" && !trainingDigest(p.ShapeInputID) {
		return nil, fmt.Errorf("invalid catch-up progress; explicit review required")
	}
	if p.Usage.Bytes < 0 || p.Usage.Files < 0 || p.Usage.Rows < 0 || p.RemainingDays < 0 {
		return nil, fmt.Errorf("invalid catch-up progress counters")
	}
	return &p, nil
}
func saveCatchUpProgress(cfg Config, p *catchUpProgress) error {
	p.UpdatedAt = time.Now().UTC()
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if len(raw) > 1<<20 {
		return fmt.Errorf("catch-up progress exceeds byte boundary")
	}
	// A canceled job must still record its pending phases. This small durable
	// acknowledgement is a final critical section, not another training task.
	return durablefile.Write(catchUpProgressPath(cfg), raw, 0600)
}

func (s *AIStrategy) restoreCatchUpModelContext(ctx context.Context) error {
	if err := catchUpLock(ctx, s.mu.TryRLock); err != nil {
		return err
	}
	if s.storageError != "" {
		s.mu.RUnlock()
		return fmt.Errorf("training storage integrity failure is latched")
	}
	previous, stored, running := s.mdl, s.modelStorageID, s.running
	if err := catchUpLock(ctx, previous.mu.TryRLock); err != nil {
		s.mu.RUnlock()
		return err
	}
	trained, generation := previous.trained, previous.generation
	previous.mu.RUnlock()
	s.mu.RUnlock()
	if running || trained || stored == "" {
		return nil
	}
	v, err := readTrainingSnapshotContext(ctx, s.cfg)
	if err != nil {
		return err
	}
	if v.Model != stored {
		return fmt.Errorf("training model changed before restore")
	}
	raw, err := v.modelContext(ctx)
	if err != nil {
		return err
	}
	m := NewTradingModel(s.cfg.Model, FeatureDim(s.cfg))
	if err := m.loadModelBytes(raw); err != nil {
		return err
	}
	ds, err := loadTrainingDatasetContext(ctx, v, time.Time{})
	if err != nil {
		return err
	}
	if err := catchUpLock(ctx, s.mu.TryLock); err != nil {
		return err
	}
	defer s.mu.Unlock()
	if err := catchUpLock(ctx, previous.mu.TryRLock); err != nil {
		return err
	}
	defer previous.mu.RUnlock()
	if s.mdl != previous || previous.generation != generation || s.modelStorageID != stored || s.storageError != "" {
		return fmt.Errorf("training state changed during restore")
	}
	s.mdl, s.dataset = m, ds
	s.invalidateRecommendationsLocked()
	return nil
}

func (s *AIStrategy) CatchUpRetrainContext(parent context.Context) (rep *CatchUpReport) {
	ctx, cancel, work, err := s.workerContext(parent)
	if err != nil {
		return &CatchUpReport{Phase: "queued", Error: err.Error()}
	}
	defer cancel()
	rep, _ = s.runWorkerResearch(ctx, work, "catchup", func(ctx context.Context, report *CatchUpReport) error {
		*report = *s.catchUpWorkflowContext(ctx, work, nil)
		return workerReportError(ctx, report)
	})
	return rep
}

// The EOD caller supplies its existing budget so finalization and every phase
// spend from one allowance instead of resetting it at each nested call.
func (s *AIStrategy) catchUpWorkflowContext(ctx context.Context, work *boundedAIWork, through *time.Time) (rep *CatchUpReport) {
	rep = &CatchUpReport{Phase: "queued"}
	defer func() {
		rep.Usage = work.snapshot()
		rep.ResourceDeferred = rep.Error != "" && (errors.Is(rep.workError, ErrWorkBudget) || errors.Is(workCheck(ctx), ErrWorkBudget) || errors.Is(ctx.Err(), context.DeadlineExceeded))
	}()
	if err := workCheck(ctx); err != nil {
		rep.Error = err.Error()
		return rep
	}
	if !s.catchUpMu.TryLock() {
		rep.Error = "catch-up workflow already running"
		return rep
	}
	defer s.catchUpMu.Unlock()
	if err := forecastSafeRoot(s.cfg); err != nil {
		rep.Error = err.Error()
		return rep
	}
	unlock, err := lockTrainingStore(catchUpRoot(s.cfg))
	if err != nil {
		rep.Error = err.Error()
		return rep
	}
	defer unlock()
	p, err := loadCatchUpProgress(ctx, s.cfg)
	if err != nil {
		rep.Error = err.Error()
		return rep
	}
	config, err := parameterConfigJSON(s.cfg)
	if err != nil {
		rep.Error = err.Error()
		return rep
	}
	configID := trainingHash(config)
	if p == nil || p.ConfigSHA256 != configID {
		p = &catchUpProgress{Version: 1, ConfigSHA256: configID, ForecastPending: true, ShapesPending: true}
	}
	defer func() {
		p.LastPhase, p.Usage, p.RemainingDays = rep.Phase, work.snapshot(), rep.RemainingDays
		p.ResourceDeferred = rep.Error != "" && (errors.Is(rep.workError, ErrWorkBudget) || errors.Is(workCheck(ctx), ErrWorkBudget) || errors.Is(ctx.Err(), context.DeadlineExceeded))
		p.LastError = rep.Error
		if err := saveCatchUpProgress(s.cfg, p); err != nil {
			rep.WorkflowComplete = false
			if rep.Error == "" {
				rep.Error = "progress acknowledgement failed"
			}
		}
	}()
	var history *catchUpHistory
	var historyBefore historicalReadProgress
	forecastSaved := false
	fail := func(err error) *CatchUpReport {
		if history != nil {
			err = history.continueAfter(err, historyBefore)
			if errors.Is(err, ErrWorkBudget) && !errors.Is(err, ErrHistoricalReadPending) && forecastSaved {
				err = fmt.Errorf("%w (forecast review saved)", ErrHistoricalReadPending)
			}
			if !errors.Is(err, ErrHistoricalReadPending) {
				s.catchUpHistory = nil
			}
		}
		if errors.Is(err, ErrWorkBudget) {
			rep.workError = err
		}
		rep.Error = rep.Phase + ": " + err.Error()
		rep.PendingPhases = nil
		if rep.Phase == "classifier" || rep.Phase == "classifier_backlog" {
			rep.PendingPhases = append(rep.PendingPhases, "classifier")
		}
		if rep.Phase == "forecast" {
			p.ForecastPending = true
		}
		if rep.Phase == "shapes" {
			p.ShapesPending = true
		}
		if p.ForecastPending {
			rep.PendingPhases = append(rep.PendingPhases, "forecast")
		}
		if p.ShapesPending {
			rep.PendingPhases = append(rep.PendingPhases, "shapes")
		}
		p.LastError = rep.Error
		if saveErr := saveCatchUpProgress(s.cfg, p); saveErr != nil {
			rep.Error += "; progress acknowledgement failed"
			if rep.workError != nil {
				rep.workError = fmt.Errorf("progress acknowledgement failed: %w", saveErr)
			}
		}
		return rep
	}
	rep.Phase = "classifier"
	if err := s.restoreCatchUpModelContext(ctx); err != nil {
		return fail(err)
	}
	core := s.catchUpClassifierThroughContext(ctx, through)
	rep = core
	if rep.Error != "" {
		if rep.workError != nil {
			return fail(rep.workError)
		}
		return fail(fmt.Errorf("%s", rep.Error))
	}
	if through != nil && rep.Published && rep.RemainingDays > 0 {
		rep.Phase = "classifier_backlog"
		return fail(fmt.Errorf("%w (%d classifier dates left)", ErrHistoricalReadPending, rep.RemainingDays))
	}
	v, err := readTrainingSnapshotContext(ctx, s.cfg)
	if err != nil {
		return fail(err)
	}
	if v.Model == "" {
		rep.Phase = "no_classifier_work"
		return rep
	}
	if p.ClassifierModelID != v.Model {
		p.ClassifierModelID = v.Model
		p.ForecastInputID = ""
		p.ForecastStoreID = ""
		p.ShapeInputID = ""
		p.ForecastPending = true
		p.ShapesPending = true
	}
	if err := saveCatchUpProgress(s.cfg, p); err != nil {
		return fail(err)
	}

	rep.Phase = "forecast"
	asOf := forecastDate(time.Now())
	if through != nil {
		before := forecastDate(*through).AddDate(0, 0, 1)
		if before.Before(asOf) {
			asOf = before
		}
	}
	history, err = s.catchUpHistoryAt(asOf)
	if err != nil {
		return fail(err)
	}
	historyBefore = history.progress()
	if err := s.rawHistoryReadyContext(ctx); err != nil {
		return fail(err)
	}
	rawRoot := filepath.Join(s.cfg.BaseDir(), "raw")
	if err := history.read(ctx, rawRoot); err != nil {
		p.ShapesPending = true
		return fail(err)
	}
	inputs := history.forecastReport
	inputID := inputs.ID()
	current, err := readForecastSnapshotContext(ctx, s.cfg)
	if err != nil {
		return fail(err)
	}
	review, err := readForecastUpdateReview(ctx, s.cfg)
	if err != nil {
		return fail(err)
	}
	// Includes recovery when the forecast head committed before progress saved.
	matching := current.network != nil && current.network.Fit != nil && current.network.Fit.Method == automaticForecastFitMethod && current.network.Fit.InputsSHA256 == inputID
	reviewed := review.canReuseRejection(inputID, current.id)
	if !matching && !reviewed {
		p.ForecastInputID = inputID
		p.ForecastPending = true
		p.ShapesPending = true
		if err := saveCatchUpProgress(s.cfg, p); err != nil {
			return fail(err)
		}
		update, err := s.beginForecastFitContext(ctx, rawRoot)
		if err != nil {
			return fail(err)
		}
		_, review, err = update.fitVerifiedInputsContext(ctx, rawRoot, history.forecast, inputs, true, history.verify)
		update.close()
		if err != nil {
			return fail(err)
		}
		rep.ForecastRetrained = !review.keepCurrent()
		current, err = readForecastSnapshotContext(ctx, s.cfg)
		if err != nil {
			return fail(err)
		}
		if !review.matches(inputID, current.id) {
			return fail(fmt.Errorf("forecast store changed across phase"))
		}
		if review.keepCurrent() {
			if err := s.applyForecastSnapshotContext(ctx, current); err != nil {
				return fail(err)
			}
		}
		if err := saveForecastUpdateReview(s.cfg, review); err != nil {
			return fail(err)
		}
	} else {
		if err := history.verify(ctx, rawRoot, inputs); err != nil {
			return fail(err)
		}
		// A fresh instance can restore a verified committed model without fitting.
		if err := s.applyForecastSnapshotContext(ctx, current); err != nil {
			return fail(err)
		}
	}
	if review.matches(inputID, current.id) {
		rep.ForecastReview = review
	}
	p.ForecastInputID, p.ForecastStoreID, p.ForecastPending = inputID, current.id, false
	if err := saveCatchUpProgress(s.cfg, p); err != nil {
		return fail(err)
	}
	forecastSaved = !matching && !reviewed

	rep.Phase = "shapes"
	if err := s.rawHistoryReadyContext(ctx); err != nil {
		return fail(err)
	}
	if !s.shapeRefreshMu.TryLock() {
		return fail(ErrShapeRefreshBusy)
	}
	defer s.shapeRefreshMu.Unlock()
	shapeInput := history.shape
	shapeInputID := shapeInput.quality.InputID
	if err := catchUpLock(ctx, s.shapesLock.TryRLock); err != nil {
		return fail(err)
	}
	shapeReady := s.shapeHistoryID == shapeInputID && s.shapeHistoryError == ""
	s.shapesLock.RUnlock()
	if !shapeReady {
		p.ShapeInputID = shapeInputID
		p.ShapesPending = true
		if err := saveCatchUpProgress(s.cfg, p); err != nil {
			return fail(err)
		}
		if err := s.rawHistoryReadyContext(ctx); err != nil {
			return fail(err)
		}
		if err := s.fitShapeHistoryContext(ctx, rawRoot, shapeInput, history.verify); err != nil {
			return fail(err)
		}
		rep.ShapesRefreshed = true
	} else if err := history.verify(ctx, rawRoot, shapeInput.report); err != nil {
		return fail(err)
	}
	p.ShapeInputID, p.ShapesPending, p.LastError = shapeInputID, false, ""
	// Reconcile the phase's classifier receipt before declaring the workflow done.
	v, err = readTrainingSnapshotContext(ctx, s.cfg)
	if err != nil {
		return fail(err)
	}
	if v.Model != p.ClassifierModelID {
		p.ForecastPending = true
		p.ShapesPending = true
		return fail(fmt.Errorf("classifier changed during forecast phases"))
	}
	if err := saveCatchUpProgress(s.cfg, p); err != nil {
		return fail(err)
	}
	if through == nil {
		s.catchUpHistory = nil
	}
	rep.PendingPhases = nil
	if rep.RemainingDays > 0 {
		rep.Phase = "classifier_backlog"
		rep.PendingPhases = []string{"classifier"}
	} else {
		rep.Phase = "complete"
		rep.WorkflowComplete = true
	}
	return rep
}

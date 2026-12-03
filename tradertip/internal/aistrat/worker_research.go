package aistrat

import (
	"context"
	"errors"
	"fmt"
	"time"
)

func dailyResearchMode(mode string) bool { return mode == "civil_day" || mode == "legacy_close" }
func workerResearchMode(mode string) bool {
	switch mode {
	case "startup_open", "legacy_open", "startup_profiles", "startup_catchup", "catchup", "classifier":
		return true
	case "offline_backfill", "offline_backfill_net", "offline_disk", "offline_disk_offlock", "offline_forecast", "offline_forecast_live":
		return true
	case "calibration_network", "calibration_shape", "full_relabel":
		return true
	case "maintenance_save", "maintenance_reset", "maintenance_invalidate", "import_backfill":
		return true
	case "relabel_retire":
		return true
	case "dataset_append", "dataset_replace":
		return true
	case "research_reload", "import_archive":
		return true
	}
	return false
}

// Public worker boundaries reuse an existing bounded context instead of giving
// nested operations another allowance. No goroutine/queued mutation is created.
func (s *AIStrategy) workerContext(parent context.Context) (context.Context, context.CancelFunc, *boundedAIWork, error) {
	if parent == nil {
		return nil, nil, nil, fmt.Errorf("AI work context required")
	}
	if work := workState(parent); work != nil {
		return parent, func() {}, work, workCheck(parent)
	}
	return newWorkContext(parent, s.cfg.CatchUpWork)
}

func workerReportError(ctx context.Context, report *CatchUpReport) error {
	if report.workError != nil && ctx.Err() == nil {
		return report.workError
	}
	if err := workCheck(ctx); err != nil {
		return err
	}
	if report.Error != "" {
		return fmt.Errorf("%s", report.Error)
	}
	return nil
}

func (s *AIStrategy) runWorkerResearch(ctx context.Context, work *boundedAIWork, mode string, task func(context.Context, *CatchUpReport) error) (report *CatchUpReport, cause error) {
	return s.runWorkerResearchAt(ctx, work, mode, forecastDate(time.Now()), task)
}

// Historical streaming partitions journal indexes by the source progress day;
// event At still records the actual invocation clock. Existing workers keep
// their original current-day index through runWorkerResearch.
func (s *AIStrategy) runWorkerResearchAt(ctx context.Context, work *boundedAIWork, mode string, day time.Time, task func(context.Context, *CatchUpReport) error, preflight ...func(context.Context)) (report *CatchUpReport, cause error) {
	report = &CatchUpReport{Phase: mode}
	defer func() {
		report.Usage = work.snapshot()
		report.ResourceDeferred = errors.Is(cause, ErrWorkBudget) || errors.Is(cause, context.DeadlineExceeded)
	}()
	if err := workCheck(ctx); err != nil {
		report.Error = err.Error()
		return report, err
	}
	if !workerResearchMode(mode) {
		cause = fmt.Errorf("unknown research worker")
		report.Error = cause.Error()
		return report, cause
	}
	ctx = withResearchCapture(ctx, newResearchCapture(s.cfg))
	job, ack, err := s.beginDailyJob(ctx, day, mode, preflight...)
	if err != nil {
		report.Error = err.Error()
		return report, err
	}
	if ack {
		cause = fmt.Errorf("worker invocation cannot be inferred from a daily acknowledgement")
		report.Error = cause.Error()
		return report, cause
	}
	defer job.release()
	s.log("[aistrat] worker research start evidence committed mode=" + mode)
	cause = task(ctx, report)
	report.Usage = work.snapshot()
	if cause == nil {
		cause = workerReportError(ctx, report)
	}
	report.ResourceDeferred = errors.Is(cause, ErrWorkBudget) || errors.Is(cause, context.DeadlineExceeded)
	if cause != nil && report.Error == "" {
		report.Error = cause.Error()
	}
	cause = job.stageSandboxCandidate(ctx, s, report, cause)
	cause = job.finish(ctx, report, cause)
	if cause != nil && report.Error == "" {
		report.Error = cause.Error()
	}
	if cause == nil {
		s.log("[aistrat] worker research terminal evidence committed mode=" + mode)
	}
	return report, cause
}

// Research refusal keeps collection and previously published inference available.
func (s *AIStrategy) collectAfterResearchRefusal(ctx context.Context, cause error) error {
	if !errors.Is(cause, ErrDailyResearchReview) || workCheck(ctx) != nil {
		return cause
	}
	recordingErr := s.ReopenDayContext(ctx)
	return errors.Join(cause, recordingErr, s.restoreModelsBeforeResearchReview(ctx))
}

func (s *AIStrategy) openResearchContext(ctx context.Context, work *boundedAIWork, mode string, profiles, preload bool) (*CatchUpReport, error) {
	var preflight func(context.Context)
	var prepare func(context.Context) (*startupTraining, error)
	if preload {
		var training *startupTraining
		var loadErr error
		// Read into a private snapshot while the journal is checking. Its
		// inputs become the durable seed before model fitting or installation.
		preflight = func(ctx context.Context) {
			training, loadErr = s.prepareStartupTrainingContext(ctx, false)
		}
		prepare = func(context.Context) (*startupTraining, error) { return training, loadErr }
	}
	report, err := s.runWorkerResearchAt(ctx, work, mode, forecastDate(time.Now()), func(ctx context.Context, report *CatchUpReport) error {
		opened, err := s.openContextReport(ctx, report, prepare)
		if err == nil && opened && profiles {
			err = s.refreshShapesAtContext(ctx, time.Now())
			report.ShapesRefreshed = err == nil
		}
		report.WorkflowComplete = err == nil
		return err
	}, preflight)
	return report, s.collectAfterResearchRefusal(ctx, err)
}

func (s *AIStrategy) workerModelReferencesContext(ctx context.Context) (dailyModelRefs, error) {
	var v dailyModelRefs
	if err := catchUpLock(ctx, s.mu.TryRLock); err != nil {
		return v, err
	}
	defer s.mu.RUnlock()
	if err := catchUpLock(ctx, s.forecastMu.TryRLock); err != nil {
		return v, err
	}
	defer s.forecastMu.RUnlock()
	if err := catchUpLock(ctx, s.mdl.mu.TryRLock); err != nil {
		return v, err
	}
	defer s.mdl.mu.RUnlock()
	v.Observed, v.Classifier, v.Forecast = true, s.modelStorageID, s.forecastStoreID
	if s.mdl.fit != nil {
		v.ClassifierRaw, v.ClassifierDataset = s.mdl.fit.RawInputsSHA256, s.mdl.fit.DatasetSHA256
	}
	return v, nil
}

// The latest immutable global reference can identify a different public worker
// kind/day. Reading it has no raw/model IO, jobs or trading authority.
func (s *AIStrategy) LatestResearchStatus(ctx context.Context) DailyResearchStatus {
	day := forecastDate(time.Now()).AddDate(0, 0, -1)
	if s != nil && ctx != nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if barrier, err := readDailyBarrier(ctx, s.cfg); err == nil && barrier != nil && barrier.Day != "" {
			if parsed, err := time.ParseInLocation("2006-01-02", barrier.Day, mskZone); err == nil {
				day = parsed
			}
		}
	}
	return s.DailyResearchStatus(ctx, day)
}

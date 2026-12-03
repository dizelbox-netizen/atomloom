package aistrat

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// CloseDayContext finalizes collection, then runs the existing atomic research
// workflow. One budget covers raw flush and every learning phase. A canceled
// candidate is discarded; phases committed before cancellation remain durable
// and are reconciled by the next attempt. This is not economic model admission.
func (s *AIStrategy) CloseDayContext(parent context.Context, day time.Time) error {
	ctx, cancel, work, err := newWorkContext(parent, s.cfg.CatchUpWork)
	if err != nil {
		return err
	}
	defer cancel()
	if err := workCheck(ctx); err != nil {
		return err
	}
	if day.IsZero() || forecastDate(day).After(forecastDate(time.Now())) {
		return fmt.Errorf("invalid EOD date")
	}
	// No queued legacy invocation may reopen or finalize the recorder after
	// this owner has returned. Callers retry an explicitly busy lifecycle.
	if !s.lifecycleMu.TryLock() {
		return fmt.Errorf("AI recording lifecycle busy")
	}
	defer s.lifecycleMu.Unlock()
	if err := catchUpLock(ctx, s.mu.TryLock); err != nil {
		return err
	}
	s.running = false
	s.mu.Unlock()
	if err := s.rec.endRecordingContext(ctx); err != nil {
		return fmt.Errorf("EOD raw finalization: %w", err)
	}
	return s.researchDayWorkflowContext(ctx, work, day, "legacy_close", nil)
}

// Automatic research uses a previous civil date and never stops the writer.
// Live appends may continue; source receipts are verified by the workflow.
// A completed civil date is not proof of a complete exchange session.
func (s *AIStrategy) ResearchDayContext(parent context.Context, day time.Time) error {
	return s.researchDayContext(parent, day, nil)
}

func (s *AIStrategy) ResearchObservedDayContext(parent context.Context, day time.Time, observation ArchivedDayObservation) error {
	return s.researchDayContext(parent, day, &observation)
}

func (s *AIStrategy) researchDayContext(parent context.Context, day time.Time, expected *ArchivedDayObservation) error {
	ctx, cancel, work, err := newWorkContext(parent, s.cfg.CatchUpWork)
	if err != nil {
		return err
	}
	defer cancel()
	if err := workCheck(ctx); err != nil {
		return err
	}
	if day.IsZero() || !forecastDate(day).Before(forecastDate(time.Now())) {
		return fmt.Errorf("research requires a previous Moscow civil date")
	}
	if !s.lifecycleMu.TryLock() {
		return fmt.Errorf("AI recording lifecycle busy")
	}
	defer s.lifecycleMu.Unlock()
	state := s.RawDayObservation(day)
	if !state.Available || !state.Running || state.Pending || state.Issue != "" {
		return fmt.Errorf("raw collection is not ready for historical research")
	}
	return s.researchDayWorkflowContext(ctx, work, day, "civil_day", expected)
}

func (s *AIStrategy) researchDayWorkflowContext(ctx context.Context, work *boundedAIWork, day time.Time, mode string, expected *ArchivedDayObservation) error {
	ctx = withResearchCapture(ctx, newResearchCapture(s.cfg))
	job, acknowledged, err := s.beginDailyJob(ctx, day, mode)
	if err != nil {
		return err
	}
	if acknowledged {
		return nil
	}
	defer job.release()
	if expected != nil {
		actual := s.ObserveArchivedDay(ctx, day)
		if !expected.ArchiveReady() || !actual.ArchiveReady() || !actual.Day.Equal(expected.Day) || actual.ChangedSince(*expected) {
			err := workCheck(ctx)
			if err == nil {
				err = fmt.Errorf("stored day changed before research started")
			}
			return job.finish(ctx, &CatchUpReport{Phase: "archive_preflight"}, err)
		}
	}
	s.log("[aistrat] daily research start evidence committed")
	report := s.catchUpWorkflowContext(ctx, work, &day)
	s.log(report.Summary())
	err = workerReportError(ctx, report)
	if err != nil {
		err = fmt.Errorf("EOD %s: %w", report.Phase, err)
	} else if !report.WorkflowComplete {
		err = fmt.Errorf("EOD %s: workflow deferred or no mature training data", report.Phase)
	}
	err = job.stageSandboxCandidate(ctx, s, report, err)
	err = job.finish(ctx, report, err)
	if report.WorkflowComplete && errors.Is(err, ErrWorkBudget) &&
		!errors.Is(err, ErrDailyResearchReview) && !errors.Is(err, ErrHistoricalReadPending) {
		err = fmt.Errorf("%w (final daily acknowledgement)", ErrHistoricalReadPending)
	}
	if err == nil {
		if s.labelMu.TryLock() {
			if stage := s.catchUpClassifier; stage != nil && stage.through.Equal(forecastDate(day)) {
				s.catchUpClassifier = nil
			}
			s.labelMu.Unlock()
		}
		if s.catchUpMu.TryLock() {
			// The final source read can consume the remainder of a budget.
			// Retain verified history until this acknowledgement succeeds.
			if s.catchUpHistory != nil && s.catchUpHistory.ready {
				s.catchUpHistory = nil
			}
			s.catchUpMu.Unlock()
		}
		s.log("[aistrat] daily research terminal evidence committed")
	}
	return err
}

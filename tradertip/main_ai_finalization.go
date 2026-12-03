package main

import (
	"context"
	"errors"
	"time"

	"tradertip/internal/aistrat"
)

type aiFinalizationController struct {
	policy               aistrat.FinalizationPolicy
	day                  time.Time
	fence                aistrat.ArchivedDayObservation
	quietSince, lastPoll time.Time
	count                int
	ackedDay             string
	ackedFence           aistrat.ArchivedDayObservation
	workDay              time.Time
	workFence            aistrat.ArchivedDayObservation
	interrupted          bool
	workSourceChanged    bool
	reviewDay            time.Time
}

func (c *aiFinalizationController) resetQuiet() {
	c.quietSince, c.count = time.Time{}, 0
}

func (c *aiFinalizationController) observe(at time.Time, raw aistrat.ArchivedDayObservation) (aistrat.FinalizationStatus, bool) {
	v := aistrat.FinalizationStatus{ReadOnly: true, Policy: c.policy, ObservedAt: at.UTC()}
	day, enabled := c.policy.TargetAt(at)
	if !enabled {
		v.State = "disabled"
		return v, false
	}
	v.TargetDay = day.Format("2006-01-02")
	v.ArchiveFiles = raw.ArchiveFiles
	if !c.lastPoll.IsZero() && at.UTC().Before(c.lastPoll.UTC()) {
		c.resetQuiet()
		c.lastPoll = at
		v.State, v.Issue = "waiting_poll", "clock_moved_backwards"
		return v, false
	}
	if !c.day.Equal(day) {
		c.day, c.fence = day, raw
		c.resetQuiet()
	}
	if raw.ChangedSince(c.fence) || !c.fence.ArchiveReady() && raw.ArchiveReady() {
		c.fence = raw
		c.resetQuiet()
	}
	if c.ackedDay == v.TargetDay && raw.ChangedSince(c.ackedFence) {
		c.reviewDay = day
	}
	if !c.workDay.IsZero() {
		v.TargetDay, v.State = c.workDay.Format("2006-01-02"), "running"
		v.ArchiveFiles = c.workFence.ArchiveFiles
		if c.interrupted {
			v.State, v.Issue = "canceling", "source_changed_or_unavailable"
		}
		c.lastPoll = at
		return v, false
	}
	if !c.reviewDay.IsZero() {
		v.TargetDay = c.reviewDay.Format("2006-01-02")
		if !day.Equal(c.reviewDay) {
			v.ArchiveFiles = 0
		}
		v.State, v.Issue = "review_required", "raw_changed_after_or_during_research"
		return v, false
	}
	if !raw.Available || !raw.Running || raw.Pending || raw.Issue != "" {
		c.resetQuiet()
		c.lastPoll = at
		v.State, v.Issue = "waiting_raw", raw.Issue
		if v.Issue == "" {
			v.Issue = "raw_stopped_pending_or_unavailable"
		}
		return v, false
	}
	if !raw.ArchiveReady() || !raw.Day.Equal(day) {
		c.resetQuiet()
		c.lastPoll = at
		v.State, v.Issue = "waiting_archive", raw.ArchiveIssue
		if v.Issue == "" {
			v.Issue = "raw_archive_unavailable"
		}
		return v, false
	}
	if c.ackedDay >= v.TargetDay && c.ackedDay != "" {
		v.State = "acknowledged"
		c.lastPoll = at
		return v, false
	}
	if c.quietSince.IsZero() {
		c.quietSince, c.count = at, 1
	} else if at.After(c.lastPoll) && c.count < c.policy.SuccessfulPolls {
		c.count++
	}
	c.lastPoll = at
	v.State, v.QuietSince, v.SuccessfulPolls = "waiting_quiet", c.quietSince.UTC(), c.count
	v.NotBefore = c.quietSince.Add(time.Duration(c.policy.QuietSeconds) * time.Second).UTC()
	ready := at.Sub(c.quietSince) >= time.Duration(c.policy.QuietSeconds)*time.Second && c.count >= c.policy.SuccessfulPolls
	if ready {
		v.State = "ready"
	}
	return v, ready
}

func (c *aiFinalizationController) started(day time.Time, fence aistrat.ArchivedDayObservation) {
	c.workDay, c.workFence, c.interrupted, c.workSourceChanged = day, fence, false, false
}

func (c *aiFinalizationController) invalidateWork(raw aistrat.ArchivedDayObservation) bool {
	if c.workDay.IsZero() {
		return false
	}
	if !raw.Available && raw.Issue == "raw_recording_busy" {
		return false
	}
	changed := raw.ChangedSince(c.workFence)
	if changed || !raw.ArchiveReady() || !raw.Available || !raw.Running || raw.Pending || raw.Issue != "" {
		c.interrupted = true
		c.workSourceChanged = c.workSourceChanged || changed
		return true
	}
	return false
}

func (c *aiFinalizationController) finished(result aiDayResult) {
	// A canceled run can verify the revised archive against its durable start
	// and terminal records on the next attempt. A late success still needs review.
	review := errors.Is(result.err, aistrat.ErrDailyResearchReview) || c.workSourceChanged && !errors.Is(result.err, context.Canceled)
	if review {
		c.reviewDay = c.workDay
	}
	if result.err == nil && !c.interrupted {
		c.ackedDay, c.ackedFence = result.day, c.workFence
	}
	resume := !review && !c.interrupted &&
		(errors.Is(result.err, aistrat.ErrHistoricalReadPending) || errors.Is(result.err, context.DeadlineExceeded))
	c.workDay = time.Time{}
	c.interrupted, c.workSourceChanged = false, false
	if !resume {
		c.resetQuiet()
	}
}

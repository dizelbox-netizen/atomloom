package main

import (
	"fmt"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/forecastbuffer"
)

const forecastBufferOriginMaxBytes = 32 << 20

// JSON strings escape embedded receipts. Bound the complete persisted file too.
const forecastBufferDiskMaxBytes = 96 << 20

func forecastTaskOriginRaw(task *aiBufTask) string {
	if task.forecastOrigin != nil {
		return string(task.forecastOrigin.Artifact())
	}
	return task.forecastOriginRejected
}

func checkForecastTaskOrigin(task *forecastbuffer.Task, origin *aistrat.ForecastOrigin) error {
	if task == nil || origin == nil || task.Source != "ai" || task.AuthorityPresent || !task.ValidUntil.IsZero() || task.OriginIssue != "" || task.OriginID != "" && task.OriginID != origin.ID() {
		return fmt.Errorf("buffer_forecast_origin_identity_invalid")
	}
	plan := origin.Plan()
	if plan == nil {
		return fmt.Errorf("buffer_forecast_origin_plan_missing")
	}
	p := &forecastbuffer.Plan{Issue: plan.Issue, Signal: plan.Signal, Score: plan.Score, Entry: plan.Entry.Time, Exit: plan.Exit.Time, Reason: plan.Reason}
	step := forecastbuffer.DecideFeed(origin.Ticker(), nil, time.Time{}, p, origin.RequestedAt(), origin.ReceivedAt(), "ai")
	want := step.Task
	if step.Disposition != "REPLACE" || want == nil || task.Ticker != want.Ticker || task.Signal != want.Signal || task.Score != want.Score || task.Reason != want.Reason || !task.EntryAt.Equal(want.EntryAt) || !task.ExitAt.Equal(want.ExitAt) || !task.Created.Equal(want.Created) || !task.AvailableAt.Equal(want.AvailableAt) {
		return fmt.Errorf("buffer_task_differs_from_original_forecast")
	}
	return nil
}

// Caller holds mu. Count all retained receipts, including rejected persisted
// evidence; never evict another source's task to make a new receipt fit.
func (b *forecastBuffer) forecastOriginFitsLocked(ticker string, origin *aistrat.ForecastOrigin) bool {
	total := origin.ByteLen()
	for key, task := range b.tasks {
		if key == ticker || task == nil {
			continue
		}
		if task.forecastOrigin != nil {
			total += task.forecastOrigin.ByteLen()
		}
		total += len(task.forecastOriginRejected)
		if total > forecastBufferOriginMaxBytes {
			return false
		}
	}
	return total <= forecastBufferOriginMaxBytes
}

func (b *forecastBuffer) feedForecastOrigin(origin *aistrat.ForecastOrigin) *aiBufTask {
	if origin == nil {
		return nil
	}
	return b.feedPlanOriginReceived(origin.Ticker(), origin.DecisionPlan(), origin.RequestedAt(), origin.ReceivedAt(), "ai", origin)
}

// A transient parameter lock refusal stays NO_TRADE but must not reserve a
// fifteen-minute refresh slot. Never clear a slot owned by a newer request.
func (b *forecastBuffer) releaseForecastRefreshSlot(ticker string, request time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.lastFeed[ticker].Equal(request) {
		delete(b.lastFeed, ticker)
	}
}

// Legacy receipts remain explicitly limited to queue replay. If an origin ID
// is declared, omission or substitution must fail even after outer rehashing.
func verifyBufferOrigin(task *forecastbuffer.Task, raw string, p *aistrat.ParametersSnapshot) (string, error) {
	if task == nil || task.OriginID == "" {
		if raw != "" {
			return "", fmt.Errorf("unbound_forecast_origin_supplied")
		}
		return "", nil
	}
	origin, err := aistrat.ParseForecastOrigin([]byte(raw))
	if err != nil || checkForecastTaskOrigin(task, origin) != nil || p.CheckForecastParameters(origin.Parameters(), task.Ticker) != nil {
		return "", fmt.Errorf("original_buffer_forecast_unavailable_or_changed")
	}
	return origin.ID(), nil
}

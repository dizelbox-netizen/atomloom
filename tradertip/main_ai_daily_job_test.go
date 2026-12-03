package main

import (
	"fmt"
	"testing"
	"time"
	"tradertip/internal/aistrat"
)

func TestAIDailyJobReviewErrorCannotBecomeAcknowledgement(t *testing.T) {
	policy, _ := aistrat.DefaultConfig().Finalization.Normalized(5)
	c := aiFinalizationController{policy: policy}
	at := time.Now()
	day, _ := policy.TargetAt(at)
	raw := aistrat.ArchivedDayObservation{Day: day, ArchiveID: "sample", ArchiveFiles: 1,
		RawDayObservation: aistrat.RawDayObservation{Available: true, Running: true, Epoch: 1}}
	c.started(day, raw)
	c.finished(aiDayResult{day: day.Format("2006-01-02"), err: fmt.Errorf("wrapped: %w", aistrat.ErrDailyResearchReview)})
	status, ready := c.observe(at, raw)
	if ready || status.State != "review_required" || c.ackedDay != "" {
		t.Fatal("durable review error acknowledged or retried", status)
	}
}

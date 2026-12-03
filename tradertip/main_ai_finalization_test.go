package main

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"tradertip/internal/aistrat"
)

func finalizationControllerFixture(t *testing.T) (*aiFinalizationController, time.Time, aistrat.ArchivedDayObservation) {
	t.Helper()
	p, err := (aistrat.FinalizationPolicy{QuietSeconds: 10}).Normalized(5)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 1, 12, 0, 0, 0, 0, mskZone)
	return &aiFinalizationController{policy: p}, at, aistrat.ArchivedDayObservation{
		Day: at.AddDate(0, 0, -1), ArchiveID: "sample", ArchiveFiles: 111,
		RawDayObservation: aistrat.RawDayObservation{Available: true, Running: true, Epoch: 1},
	}
}

func TestAIFinalizationQuietPeriodNeedsSeparateSuccessfulPolls(t *testing.T) {
	c, at, raw := finalizationControllerFixture(t)
	v, ready := c.observe(at, raw)
	if ready || v.State != "waiting_quiet" || v.TargetDay != "2026-01-11" || v.SuccessfulPolls != 1 {
		t.Fatal(v)
	}
	if v, ready := c.observe(at, raw); ready || v.SuccessfulPolls != 1 {
		t.Fatal("same instant counted as a separate successful observation", v)
	}
	if _, ready := c.observe(at.Add(9*time.Second), raw); ready {
		t.Fatal("quiet interval shortened")
	}
	if v, ready := c.observe(at.Add(10*time.Second), raw); !ready || v.ExchangeSessionVerified {
		t.Fatal("stable civil-day archive not eligible, or calendar attestation invented", v)
	}
}

func TestAIFinalizationLateWriteOutageAndClockResetQuietPeriod(t *testing.T) {
	c, at, raw := finalizationControllerFixture(t)
	c.observe(at, raw)
	raw.Revision++
	if v, ready := c.observe(at.Add(8*time.Second), raw); ready || !v.QuietSince.Equal(at.Add(8*time.Second)) {
		t.Fatal("late write did not reset quiet period", v)
	}
	if _, ready := c.observe(at.Add(18*time.Second), raw); !ready {
		t.Fatal("new stable prefix never became eligible")
	}
	unavailable := raw
	unavailable.ArchiveID, unavailable.ArchiveIssue = "", "raw_archive_unavailable"
	if v, ready := c.observe(at.Add(19*time.Second), unavailable); ready || v.State != "waiting_archive" || v.Issue != "raw_archive_unavailable" {
		t.Fatal("outage accepted as complete collection", v)
	}
	if _, ready := c.observe(at.Add(20*time.Second), raw); ready {
		t.Fatal("outage did not reset observation period")
	}
	if v, ready := c.observe(at.Add(5*time.Second), raw); ready || v.Issue != "clock_moved_backwards" {
		t.Fatal("backward clock reused quiet coverage", v)
	}
}

func TestAIFinalizationAcknowledgementAndLateRevisionRequireReview(t *testing.T) {
	c, at, raw := finalizationControllerFixture(t)
	c.observe(at, raw)
	c.observe(at.Add(10*time.Second), raw)
	c.started(c.day, raw)
	if c.invalidateWork(raw) {
		t.Fatal("stable concurrent collection invalidated work")
	}
	c.finished(aiDayResult{day: c.day.Format("2006-01-02")})
	if v, ready := c.observe(at.Add(11*time.Second), raw); ready || v.State != "acknowledged" {
		t.Fatal("successful workflow not acknowledged", v)
	}
	raw.Revision++
	if v, ready := c.observe(at.Add(12*time.Second), raw); ready || v.State != "review_required" {
		t.Fatal("post-commit raw change silently reused acknowledgement", v)
	}
	if v, ready := c.observe(at.Add(25*time.Hour), raw); ready || v.State != "review_required" || v.TargetDay != "2026-01-11" {
		t.Fatal("midnight silently cleared known revision review", v)
	}
}

func TestAIFinalizationInterruptionCannotAcknowledgeLateSuccess(t *testing.T) {
	for _, changed := range []bool{false, true} {
		c, at, raw := finalizationControllerFixture(t)
		c.observe(at, raw)
		c.started(c.day, raw)
		if changed {
			raw.Revision++
		}
		interrupted := raw
		if !changed {
			interrupted.ArchiveID, interrupted.ArchiveIssue = "", "raw_archive_unavailable"
		}
		if !c.invalidateWork(interrupted) {
			t.Fatal("known interruption ignored")
		}
		// Task can have committed a phase before cancellation arrived; do not
		// claim unchanged data or roll back that commit as if it never happened.
		c.finished(aiDayResult{day: c.day.Format("2006-01-02")})
		v, ready := c.observe(at.Add(20*time.Second), raw)
		if ready || v.State == "acknowledged" || c.ackedDay != "" {
			t.Fatal("interrupted job's late success became an acknowledgement", v)
		}
		if changed && v.State != "review_required" {
			t.Fatal(v)
		}
	}
}

func TestAIFinalizationRechecksArchiveAfterSourceChangeCancelsWorker(t *testing.T) {
	c, at, raw := finalizationControllerFixture(t)
	c.observe(at, raw)
	c.started(c.day, raw)
	raw.Revision++
	if !c.invalidateWork(raw) {
		t.Fatal("changed archive did not interrupt research")
	}
	if v, ready := c.observe(at.Add(time.Second), raw); ready || v.State != "canceling" {
		t.Fatal("retry began before cancellation", v)
	}
	c.finished(aiDayResult{day: c.day.Format("2006-01-02"), err: context.Canceled})
	if v, ready := c.observe(at.Add(2*time.Second), raw); ready || v.State != "waiting_quiet" {
		t.Fatal("revised archive was not observed before retry", v)
	}
	if v, ready := c.observe(at.Add(12*time.Second), raw); !ready || v.State != "ready" {
		t.Fatal("stable archive did not reach the durable preflight", v)
	}
	c.started(c.day, raw)
	c.finished(aiDayResult{day: c.day.Format("2006-01-02"), err: aistrat.ErrDailyResearchReview})
	if v, ready := c.observe(at.Add(13*time.Second), raw); ready || v.State != "review_required" {
		t.Fatal("preflight review was ignored", v)
	}
}

func TestAIFinalizationDeadlineKeepsOnlyTheStableArchiveReady(t *testing.T) {
	c, at, raw := finalizationControllerFixture(t)
	c.observe(at, raw)
	if v, ready := c.observe(at.Add(10*time.Second), raw); !ready {
		t.Fatal("fixture did not settle", v)
	}
	c.started(c.day, raw)
	c.finished(aiDayResult{day: c.day.Format("2006-01-02"), err: context.DeadlineExceeded})
	if v, ready := c.observe(at.Add(11*time.Second), raw); !ready || v.State != "ready" {
		t.Fatal("deadline discarded the existing observation of stable data", v)
	}
	raw.Revision++
	if v, ready := c.observe(at.Add(12*time.Second), raw); ready || v.State != "waiting_quiet" {
		t.Fatal("changed data reused the earlier quiet interval", v)
	}
}

func TestAIFinalizationFailureRetryAndPendingDoNotConsumeDay(t *testing.T) {
	c, at, raw := finalizationControllerFixture(t)
	c.observe(at, raw)
	c.started(c.day, raw)
	c.finished(aiDayResult{day: c.day.Format("2006-01-02"), err: errors.New("synthetic deferred phase")})
	raw.Pending = true
	if v, ready := c.observe(at.Add(time.Second), raw); ready || v.State != "waiting_raw" {
		t.Fatal(v)
	}
	raw.Pending = false
	c.observe(at.Add(2*time.Second), raw)
	if _, ready := c.observe(at.Add(12*time.Second), raw); !ready {
		t.Fatal("failed phase consumed the day's retry")
	}
	policy, _ := (aistrat.FinalizationPolicy{Mode: "off"}).Normalized(5)
	c.policy = policy
	if v, ready := c.observe(at, aistrat.ArchivedDayObservation{}); ready || v.State != "disabled" {
		t.Fatal(v)
	}
}

func TestAIFinalizationResumesBudgetDeferralAgainstSameArchive(t *testing.T) {
	c, at, raw := finalizationControllerFixture(t)
	c.observe(at, raw)
	if _, ready := c.observe(at.Add(10*time.Second), raw); !ready {
		t.Fatal("stable archive was not ready")
	}
	c.started(c.day, raw)
	c.finished(aiDayResult{day: c.day.Format(time.DateOnly), err: aistrat.ErrHistoricalReadPending})
	if v, ready := c.observe(at.Add(11*time.Second), raw); !ready || v.SuccessfulPolls != 2 {
		t.Fatal("resumed read spent the quiet interval again", v)
	}
	raw.ArchiveID = "externally replaced"
	if v, ready := c.observe(at.Add(12*time.Second), raw); ready || v.SuccessfulPolls != 1 {
		t.Fatal("archive replacement reused the previous quiet interval", v)
	}
}

func TestAIResearchRunsAgainstStoredDayDuringLiveSourceOutage(t *testing.T) {
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	cfg.Model.Trees, cfg.Model.Depth, cfg.Model.ValDays = 4, 2, 1
	cfg.Model.CatchUpWindowDays = 3
	cfg.Finalization.QuietSeconds = 1
	now := time.Now().In(mskZone)
	base := time.Date(now.Year(), now.Month(), now.Day(), 12, 0, 0, 0, mskZone)
	for i := 1; i <= 3; i++ {
		enabledModulesRaw(t, filepath.Join(cfg.BaseDir(), "raw"), base.AddDate(0, 0, -i), "FESH", 100+float64(i))
	}
	var ticks atomic.Int64
	clock := func() time.Time { return base.Add(time.Duration(ticks.Add(1)) * time.Second) }
	ready := make(chan struct{})
	var once sync.Once
	ai := aistrat.NewAIStrategy(cfg, func(message string) {
		if strings.Contains(message, "daily research terminal evidence committed") {
			once.Do(func() { close(ready) })
		}
	})
	source := aiCollector{raw: aiClosedSource{err: errors.New("synthetic current source outage")}}
	stop := startAIPollingClock(context.Background(), source, []Stock{{Ticker: "FESH"}}, ai, 1, 10*time.Millisecond, false, clock)
	defer stop()
	select {
	case <-ready:
	case <-time.After(15 * time.Second):
		t.Fatal("daily research did not finish during the live outage", ai.FinalizationStatus())
	}
	if j := ai.DailyResearchStatus(context.Background(), base.AddDate(0, 0, -1)); j.State != "completed" || ai.FinalizationStatus().ExchangeSessionVerified {
		t.Fatalf("archive work was not acknowledged in the expected scope: %+v", j)
	}
}

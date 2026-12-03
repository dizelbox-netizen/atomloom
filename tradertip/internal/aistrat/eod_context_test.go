package aistrat

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestEODContextCancellationBeforeCommitKeepsRetryAndLiveMutex(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	before, model := catchUpView(t, cfg).id, s.mdl
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	staged := 0
	s.log = func(message string) {
		if strings.Contains(message, "catch-up staged day") {
			staged++
			if !s.mu.TryLock() {
				t.Error("EOD labeling holds live mutex")
			} else {
				s.mu.Unlock()
			}
			cancel()
		}
	}
	day := forecastDate(time.Now()).AddDate(0, 0, -1)
	if err := s.CloseDayContext(ctx, day); err == nil || !strings.Contains(err.Error(), "canceled") {
		t.Fatal("canceled EOD succeeded", err)
	}
	if staged != 1 || catchUpView(t, cfg).id != before || s.mdl != model || s.DatasetSize() != 0 || s.EODRuns() != 0 {
		t.Fatal("cancellation consumed staged labels or changed active generation")
	}
	s.log = func(string) {}
	if err := s.CloseDayContext(context.Background(), day); err != nil {
		t.Fatal("retry failed", err)
	}
	after := catchUpView(t, cfg)
	if after.id == before || !s.Trained() || s.EODRuns() != 1 || !trainingDayCovered(after, day) {
		t.Fatal("retry did not publish atomic model/labels/coverage")
	}
	if err := s.CloseDayContext(context.Background(), day); err != nil || s.EODRuns() != 1 || catchUpView(t, cfg).id != after.id {
		t.Fatal("acknowledged EOD counted or published twice", err)
	}
}

func TestEODContextLifecycleExcludesReopenAndFlush(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	before := catchUpView(t, cfg).id
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	entered, release := make(chan struct{}), make(chan struct{})
	s.log = func(message string) {
		if strings.Contains(message, "catch-up staged day") {
			close(entered)
			<-release
		}
	}
	done := make(chan error, 1)
	go func() { done <- s.CloseDayContext(ctx, forecastDate(time.Now()).AddDate(0, 0, -1)) }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("EOD did not reach staged work")
	}
	if err := s.ReopenDayContext(context.Background()); err == nil || !strings.Contains(err.Error(), "lifecycle busy") {
		t.Error("reopen overlapped EOD", err)
	}
	stopped, stop := context.WithCancel(context.Background())
	stop()
	if err := s.FlushRecordingContext(stopped); !errors.Is(err, context.Canceled) {
		t.Error("flush did not respect canceled lifecycle wait", err)
	}
	cancel()
	close(release)
	if err := <-done; err == nil {
		t.Fatal("canceled EOD succeeded")
	}
	if catchUpView(t, cfg).id != before {
		t.Fatal("canceled lifecycle published a candidate")
	}
	if err := s.ReopenDayContext(context.Background()); err != nil {
		t.Fatal("joined EOD retained lifecycle ownership", err)
	}
	if err := s.FlushRecordingContext(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestEODContextCommittedClassifierSurvivesForecastCancellation(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	interrupted := false
	s.log = func(message string) {
		if strings.Contains(message, "[forecast-net] завершённых непрерывных серий") {
			interrupted = true
			cancel()
		}
	}
	day := forecastDate(time.Now()).AddDate(0, 0, -1)
	if err := s.CloseDayContext(ctx, day); err == nil || !interrupted {
		t.Fatal("forecast cancellation not exercised", err)
	}
	committed := catchUpView(t, cfg)
	if committed.Model == "" || !trainingDayCovered(committed, day) || s.EODRuns() != 1 {
		t.Fatal("committed classifier was lost on later cancellation")
	}
	s.log = func(string) {}
	if err := s.CloseDayContext(context.Background(), day); err != nil || catchUpView(t, cfg).id != committed.id || s.EODRuns() != 1 {
		t.Fatal("forecast retry changed committed classifier", err)
	}
	status := s.CatchUpWorkStatus(context.Background())
	if status.State != "acknowledged" || status.ForecastPending || status.ShapesPending {
		t.Fatal("completed retry left phases pending", status)
	}
}

func TestEODContextInvalidDatesAndCanceledWaitDoNotMutate(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	before := catchUpView(t, cfg).id
	for _, day := range []time.Time{{}, forecastDate(time.Now()).AddDate(0, 0, 1)} {
		if err := s.CloseDayContext(context.Background(), day); err == nil {
			t.Fatal("invalid EOD date accepted", day)
		}
	}
	s.mu.Lock()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.CloseDayContext(ctx, time.Now()); !errors.Is(err, context.Canceled) {
		t.Error("canceled work ignored lock wait", err)
	}
	s.mu.Unlock()
	if catchUpView(t, cfg).id != before || s.EODRuns() != 0 {
		t.Fatal("rejected invocation changed training")
	}
}

func TestEODContextFailedFitDoesNotPublishLabelsOrCoverage(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	s.cfg.Model.ValDays = 365
	before, model := catchUpView(t, cfg).id, s.mdl
	day := forecastDate(time.Now()).AddDate(0, 0, -1)
	if err := s.CloseDayContext(context.Background(), day); err == nil {
		t.Fatal("EOD with no mature train observations succeeded")
	}
	after := catchUpView(t, cfg)
	if after.id != before || len(after.Files) != 0 || s.mdl != model || s.EODRuns() != 0 || s.DatasetSize() != 0 {
		t.Fatal("failed EOD fit committed labels or coverage")
	}
}

func TestEODContextMissingRequestedDayCannotConsumeOlderCoverage(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	before := catchUpView(t, cfg).id
	// Fixture has three prior raw days and no current-day collection.
	if err := s.CloseDayContext(context.Background(), time.Now()); err == nil {
		t.Fatal("absent requested collection was treated as a completed day")
	}
	if catchUpView(t, cfg).id != before || s.EODRuns() != 0 || s.DatasetSize() != 0 {
		t.Fatal("missing day committed previously staged coverage")
	}
}

func TestEODContextClassifierDoesNotCoverDatesAfterRequest(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	today := forecastDate(time.Now())
	raw, err := cfg.Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	// Keep three eligible dates before this earlier request, so purged
	// validation still leaves mature training observations.
	writeWSDay(t, raw, today.AddDate(0, 0, -4), "SBER", vsDay(104))
	day := today.AddDate(0, 0, -2)
	if err := s.CloseDayContext(context.Background(), day); err != nil {
		t.Fatal(err)
	}
	v := catchUpView(t, cfg)
	if !trainingDayCovered(v, day) || trainingDayCovered(v, today.AddDate(0, 0, -1)) {
		t.Fatal("EOD classifier consumed a date after requested date")
	}
	before := day.AddDate(0, 0, 1)
	if shape := s.Info().ShapeHistoryQuality; !shape.Before.Equal(before) || shape.SelectedFiles != 3 {
		t.Fatalf("EOD shape history went beyond the requested day: %+v", shape)
	}
	_, forecast, err := readForecastInputs(raw, cfg.AnalysisIntervalMin, before.AddDate(0, 0, -cfg.Model.ForecastRetrainDays), before)
	if review := s.CatchUpWorkStatus(context.Background()).ForecastReview; err != nil || review == nil || review.InputID != forecast.ID() {
		t.Fatal("EOD forecast did not use the requested historical cutoff", err)
	}
}

package aistrat

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestResearchReviewRepeatedInterruptionPendingCannotGrantAuthority(t *testing.T) {
	s, cfg, day := researchReviewFixture(t)
	first := mustResearchReview(t, s)
	done, err := s.AbandonResearchReviewContext(context.Background(), first.ID, "first interrupted attempt")
	if err != nil {
		t.Fatal(err)
	}
	ctx := withResearchCapture(context.Background(), newResearchCapture(cfg))
	job, _, err := s.beginDailyJob(ctx, day, "classifier")
	if err != nil {
		t.Fatal(err)
	}
	job.release()
	if _, _, err := s.beginDailyJob(context.Background(), day, "classifier"); !errors.Is(err, ErrDailyResearchReview) {
		t.Fatal(err)
	}
	second := mustResearchReview(t, s)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.log = func(line string) {
		if strings.Contains(line, "research review decision indexed") {
			cancel()
		}
	}
	if _, err := s.AbandonResearchReviewContext(ctx, second.ID, "second interrupted attempt"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	s.log = func(string) {}
	pending := mustResearchReview(t, s)
	if pending.State != "commit_pending" || pending.PendingDecisionID == "" {
		t.Fatal("pending evidence lost", pending)
	}
	if _, err := committedResearchReview(context.Background(), cfg, first.Evidence.Day, first.Evidence.Attempt, first.Evidence.DayHead.Last, done.PendingDecisionID, first.Evidence.DayHead.Count); err != nil {
		t.Fatal("pending successor hid a committed historical decision", err)
	}
	if _, err := committedResearchReview(context.Background(), cfg, second.Evidence.Day, second.Evidence.Attempt, second.Evidence.DayHead.Last, pending.PendingDecisionID, second.Evidence.DayHead.Count); err == nil {
		t.Fatal("pending successor granted authority")
	}
	if _, err := s.SaveModelContext(context.Background()); !errors.Is(err, ErrDailyResearchReview) {
		t.Fatal("worker crossed pending boundary", err)
	}
	if _, err := s.AbandonResearchReviewContext(context.Background(), second.ID, "second interrupted attempt"); err != nil {
		t.Fatal("second exact decision could not commit", err)
	}
	b, err := readDailyBarrier(context.Background(), cfg)
	if err != nil || b.ReviewSequence != 2 || b.ReviewID != pending.PendingDecisionID {
		t.Fatal("review chain lost its predecessor", b, err)
	}
}

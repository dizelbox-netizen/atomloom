package main

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestAIDayWorkerCancellationJoinsAndPreventsDetachedWork(t *testing.T) {
	var worker aiDayWorker
	entered, canceled, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	task := func(ctx context.Context, _ time.Time) error {
		close(entered)
		<-ctx.Done()
		close(canceled)
		<-release
		return ctx.Err()
	}
	if !worker.start(context.Background(), time.Now(), task) {
		t.Fatal("worker did not start")
	}
	<-entered
	if worker.start(context.Background(), time.Now(), task) {
		t.Fatal("duplicate worker admitted")
	}
	if _, ok := worker.poll(); ok {
		t.Fatal("incomplete worker acknowledged")
	}
	done := make(chan aiDayResult, 1)
	go func() { result, _ := worker.stop(); done <- result }()
	<-canceled
	select {
	case <-done:
		t.Fatal("shutdown returned before worker exited")
	default:
	}
	close(release)
	result := <-done
	if !errors.Is(result.err, context.Canceled) || worker.done != nil {
		t.Fatal("worker failed to join and clear", result)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if worker.start(ctx, time.Now(), task) {
		t.Fatal("new work started after shutdown")
	}
}

func TestAIDayWorkerPollRetainsFailureAndAllowsExplicitRetry(t *testing.T) {
	var worker aiDayWorker
	want := errors.New("synthetic phase failure")
	if !worker.start(context.Background(), time.Now(), func(context.Context, time.Time) error { return want }) {
		t.Fatal("worker did not start")
	}
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	for {
		if result, ok := worker.poll(); ok {
			if !errors.Is(result.err, want) || result.day == "" || worker.done != nil {
				t.Fatal("failure was marked successful or not consumed", result)
			}
			break
		}
		select {
		case <-deadline.C:
			t.Fatal("completed worker not observable")
		case <-time.After(time.Millisecond):
		}
	}
	if !worker.start(context.Background(), time.Now(), func(context.Context, time.Time) error { return nil }) {
		t.Fatal("retry not admitted after observed failure")
	}
	if result, ok := worker.stop(); !ok || result.err != nil {
		t.Fatal("retry failed", result)
	}
}

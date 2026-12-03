package main

import (
	"context"
	"sync"
	"time"

	"tradertip/internal/aistrat"

	"tradertip/internal/risk"
)

type aiDayResult struct {
	day string
	err error
}

// Owned by the runAI goroutine. The result channel is buffered so the worker
// can exit while the owner is polling. Shutdown cancels and joins the exact
// worker before final raw flush; no detached EOD remains behind.
type aiDayWorker struct {
	done   chan aiDayResult
	cancel context.CancelFunc
}

func (w *aiDayWorker) start(parent context.Context, day time.Time, task func(context.Context, time.Time) error) bool {
	if w.done != nil || parent == nil || parent.Err() != nil {
		return false
	}
	ctx, cancel := context.WithCancel(parent)
	done := make(chan aiDayResult, 1)
	w.done, w.cancel = done, cancel
	go func() {
		done <- aiDayResult{day: day.In(risk.MSK).Format("2006-01-02"), err: task(ctx, day)}
	}()
	return true
}

func (w *aiDayWorker) clear() {
	w.cancel()
	w.done, w.cancel = nil, nil
}

func (w *aiDayWorker) poll() (aiDayResult, bool) {
	if w.done != nil {
		select {
		case result := <-w.done:
			w.clear()
			return result, true
		default:
		}
	}
	return aiDayResult{}, false
}

func (w *aiDayWorker) stop() (aiDayResult, bool) {
	if w.done == nil {
		return aiDayResult{}, false
	}
	w.cancel()
	result := <-w.done
	w.clear()
	return result, true
}

// The application defers this stop function before releasing account/logging
// resources. It also works when the application returns without a signal.
func startAIPolling(parent context.Context, src aiCollector, stocks []Stock, ai *aistrat.AIStrategy, interval int, refresh time.Duration, catchUpOnStart bool) func() {
	return startAIPollingClock(parent, src, stocks, ai, interval, refresh, catchUpOnStart, time.Now)
}

func startAIPollingClock(parent context.Context, src aiCollector, stocks []Stock, ai *aistrat.AIStrategy, interval int, refresh time.Duration, catchUpOnStart bool, clock func() time.Time) func() {
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		runAIStartupClock(ctx, src, stocks, ai, interval, refresh, catchUpOnStart, clock)
	}()
	var once sync.Once
	return func() { once.Do(func() { cancel(); <-done }) }
}

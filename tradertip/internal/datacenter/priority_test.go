package datacenter

import (
	"context"
	"errors"
	"testing"
	"time"
)

func waitPriorityCount(t *testing.T, r *RateLimiter, want int) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		r.mu.Lock()
		got := r.foreground
		r.mu.Unlock()
		if got == want {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("priority waiter registration did not reach expected state")
}

func manualToken(r *RateLimiter) {
	r.mu.Lock()
	r.tokens, r.last = 1, time.Now()
	r.notifyLocked()
	r.mu.Unlock()
}

func TestRateLimiterPrioritySharedTokenGoesToForeground(t *testing.T) {
	r := NewRateLimiter(.000001) // no spontaneous token refill during this test
	r.mu.Lock()
	r.tokens = 0
	r.mu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	foreground, background := make(chan error, 1), make(chan error, 1)
	go func() { foreground <- r.Wait(ctx) }()
	waitPriorityCount(t, r, 1)
	go func() { background <- r.WaitBackground(ctx) }()
	manualToken(r)
	select {
	case err := <-foreground:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("background traffic stole the account token")
	}
	select {
	case err := <-background:
		t.Fatal("a second request used the same token", err)
	default:
	}
	cancel()
	select {
	case err := <-background:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("background cancellation left a waiter")
	}
	waitPriorityCount(t, r, 0)
}

func TestRateLimiterPriorityCancelledForegroundReleasesBackground(t *testing.T) {
	r := NewRateLimiter(.000001)
	r.mu.Lock()
	r.tokens = 0
	r.mu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	foreground := make(chan error, 1)
	go func() { foreground <- r.Wait(ctx) }()
	waitPriorityCount(t, r, 1)
	bgCtx, bgCancel := context.WithTimeout(context.Background(), time.Second)
	defer bgCancel()
	background := make(chan error, 1)
	go func() { background <- r.WaitBackground(bgCtx) }()
	// A token is available but remains reserved for the pending priority class.
	r.mu.Lock()
	r.tokens = 1
	r.last = time.Now()
	r.mu.Unlock()
	cancel()
	if err := <-foreground; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := <-background; err != nil {
		t.Fatal("cancelled foreground stranded background", err)
	}
	waitPriorityCount(t, r, 0)
}

func TestRateLimiterPriorityCancelledRequestCannotConsumeAvailableToken(t *testing.T) {
	for _, background := range []bool{false, true} {
		r := NewRateLimiter(1)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		var err error
		if background {
			err = r.WaitBackground(ctx)
		} else {
			err = r.Wait(ctx)
		}
		if !errors.Is(err, context.Canceled) {
			t.Fatal("cancelled wait succeeded", err)
		}
		r.mu.Lock()
		tokens, waiters := r.tokens, r.foreground
		r.mu.Unlock()
		if tokens != 1 || waiters != 0 {
			t.Fatal("cancelled request spent budget", tokens, waiters)
		}
	}
}

func TestRateLimiterPriorityFractionalRateAndOneSharedBudget(t *testing.T) {
	r := NewRateLimiter(.5)
	r.mu.Lock()
	r.last = time.Now().Add(-time.Second)
	r.mu.Unlock()
	if err := r.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Millisecond)
	defer cancel()
	if err := r.WaitBackground(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("background received a separate burst budget", err)
	}
	r.mu.Lock()
	r.last = time.Now().Add(-2 * time.Second)
	r.mu.Unlock()
	ctx2, cancel2 := context.WithTimeout(context.Background(), time.Second)
	defer cancel2()
	if err := r.WaitBackground(ctx2); err != nil {
		t.Fatal("fractional rate never refilled one token", err)
	}
}

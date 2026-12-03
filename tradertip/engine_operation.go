package main

import (
	"context"
	"fmt"
	"sync"
	"time"

	"tradertip/internal/broker"
)

// Zero-value compatible submission boundary. Cancellation never leaves a
// goroutine queued to acquire ownership and execute later.
type operationMutex struct {
	once sync.Once
	gate chan struct{}
}

func (m *operationMutex) init() { m.once.Do(func() { m.gate = make(chan struct{}, 1) }) }
func (m *operationMutex) LockContext(ctx context.Context) error {
	if ctx == nil {
		return fmt.Errorf("operation context required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	m.init()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case m.gate <- struct{}{}:
		if err := ctx.Err(); err != nil {
			<-m.gate
			return err
		}
		return nil
	}
}
func (m *operationMutex) Lock() { _ = m.LockContext(context.Background()) }
func (m *operationMutex) TryLock() bool {
	m.init()
	select {
	case m.gate <- struct{}{}:
		return true
	default:
		return false
	}
}
func (m *operationMutex) Unlock() {
	select {
	case <-m.gate:
	default:
		panic("unlock of unlocked operation mutex")
	}
}

func boundedEngineContext(parent context.Context, budget time.Duration) (context.Context, context.CancelFunc, error) {
	if parent == nil {
		return nil, nil, fmt.Errorf("operation context required")
	}
	ctx, cancel := context.WithTimeout(parent, budget)
	if err := ctx.Err(); err != nil {
		cancel()
		return nil, nil, err
	}
	return ctx, cancel, nil
}

// A command has one existing SDK-sized budget, including admission. This is
// a transport/liveness bound, never a financial risk limit or trading permit.
func engineOperationContext(parent context.Context) (context.Context, context.CancelFunc, error) {
	return boundedEngineContext(parent, broker.OperationTimeout)
}

// Reserve one existing RPC budget for cooperative cleanup before the unchanged
// watchdog. Legacy code that ignores cancellation is still subject to watchdog.
func engineCycleContext(parent context.Context) (context.Context, context.CancelFunc, error) {
	return boundedEngineContext(parent, maxCycleStuck-broker.OperationTimeout)
}

// Reserve time for account and order checks before the first applicable deadline.
// A short window reserves half its remaining time for those checks.
func engineQuoteContext(cycle context.Context, started, entryUntil time.Time) (context.Context, context.CancelFunc) {
	deadline, _ := cycle.Deadline()
	if !entryUntil.IsZero() && entryUntil.Before(deadline) {
		deadline = entryUntil
	}
	reserve := max(time.Duration(0), deadline.Sub(started)/2)
	if reserve > 2*broker.OperationTimeout {
		reserve = 2 * broker.OperationTimeout
	}
	return context.WithDeadline(cycle, deadline.Add(-reserve))
}

func (e *Engine) withOrderLock(ctx context.Context, call func() error) error {
	if err := e.orderMu.LockContext(ctx); err != nil {
		return err
	}
	defer e.orderMu.Unlock()
	return call()
}

package moex

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// CandleLimits bounds one acquisition/replay invocation, not the history's
// total length. Callers supply their existing resource policy explicitly.
type CandleLimits struct {
	MaxRows     int
	MaxBytes    int64
	MaxRequests int
}

var ErrCandleBudget = errors.New("MOEX candle acquisition resource budget exceeded")

type candleAllowanceKey struct{}
type candleAllowance struct {
	mu             sync.Mutex
	limits         CandleLimits
	rows, requests int
	bytes          int64
}

// WithCandleLimits preserves an existing allowance: nested calls and retries
// cannot silently obtain a fresh budget. Legacy callers remain unchanged.
func WithCandleLimits(ctx context.Context, limits CandleLimits) (context.Context, error) {
	if ctx == nil || limits.MaxRows < 1 || limits.MaxBytes < 1 || limits.MaxRequests < 1 {
		return nil, fmt.Errorf("positive candle resource limits and context required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if candleWork(ctx) != nil {
		return ctx, nil
	}
	return context.WithValue(ctx, candleAllowanceKey{}, &candleAllowance{limits: limits}), nil
}

func candleWork(ctx context.Context) *candleAllowance {
	if ctx == nil {
		return nil
	}
	w, _ := ctx.Value(candleAllowanceKey{}).(*candleAllowance)
	return w
}

func candleSpend(ctx context.Context, rows, requests int, bytes int64) error {
	if ctx == nil {
		return fmt.Errorf("candle context required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if w := candleWork(ctx); w != nil {
		w.mu.Lock()
		defer w.mu.Unlock()
		if rows < 0 || requests < 0 || bytes < 0 || rows > w.limits.MaxRows-w.rows || requests > w.limits.MaxRequests-w.requests || bytes > w.limits.MaxBytes-w.bytes {
			return ErrCandleBudget
		}
		w.rows += rows
		w.requests += requests
		w.bytes += bytes
	}
	return nil
}

func candleReadAllowance(ctx context.Context, maximum int64) (int64, error) {
	if err := candleSpend(ctx, 0, 0, 0); err != nil {
		return 0, err
	}
	if w := candleWork(ctx); w != nil {
		w.mu.Lock()
		defer w.mu.Unlock()
		left := w.limits.MaxBytes - w.bytes
		if left < maximum {
			maximum = left
		}
	}
	return maximum, nil
}

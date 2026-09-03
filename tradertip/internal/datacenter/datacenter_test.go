package datacenter

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestRetrySucceedsAfterFailures(t *testing.T) {
	var n int32
	err := Retry(context.Background(), RetryOpts{Attempts: 3, BaseDelay: time.Millisecond, MaxDelay: 5 * time.Millisecond}, func() error {
		if atomic.AddInt32(&n, 1) < 2 {
			return errors.New("boom")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("ретрай должен в итоге пройти, got %v", err)
	}
	if n < 2 {
		t.Fatalf("должно быть минимум 2 попытки, got %d", n)
	}
}

func TestRetryExhausted(t *testing.T) {
	err := Retry(context.Background(), RetryOpts{Attempts: 2, BaseDelay: time.Millisecond, MaxDelay: 5 * time.Millisecond}, func() error {
		return errors.New("always fail")
	})
	if err == nil {
		t.Fatal("при исчерпании попыток нужна ошибка")
	}
}

func TestRateLimiterLimits(t *testing.T) {
	rl := NewRateLimiter(50) // 50 req/сек
	ctx := context.Background()
	start := time.Now()
	for i := 0; i < 100; i++ {
		if err := rl.Wait(ctx); err != nil {
			t.Fatalf("wait: %v", err)
		}
	}
	elapsed := time.Since(start)
	// Стартовый пул токенов (50) тратится мгновенно, остальные 50 — по 1/50с.
	// Итого ~0.9с — проверяем, что скорость ограничена.
	if elapsed < 700*time.Millisecond {
		t.Fatalf("лимитер пропустил запросы слишком быстро: %v", elapsed)
	}
}

func TestRateLimiterContextCancel(t *testing.T) {
	rl := NewRateLimiter(0.001) // очень медленно: 1 токен/1000с
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if err := rl.Wait(ctx); err != context.DeadlineExceeded {
		t.Fatalf("нужен DeadlineExceeded при крайне низком RPS, got %v", err)
	}
}

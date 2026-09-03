// Пакет datacenter — блок данных и исполнения: устойчивость к ошибкам внешних
// API (ретраи с экспоненциальным backoff, контроль RPS) и абстракция источника
// котировок (Feed), чтобы движок не зависел от конкретного брокера/библиотеки
// и мог перейти с опроса на реальную подписку.
package datacenter

import (
	"context"
	"math/rand"
	"sync"
	"time"
)

// RetryOpts — параметры ретраев.
type RetryOpts struct {
	Attempts  int           // сколько всего попыток (1 = без повторов)
	BaseDelay time.Duration // базовая пауза
	MaxDelay  time.Duration // потолок паузы (экспоненциальный рост обрезается)
}

// DefaultRetry — разумные значения по умолчанию.
func DefaultRetry() RetryOpts {
	return RetryOpts{Attempts: 3, BaseDelay: 200 * time.Millisecond, MaxDelay: 2 * time.Second}
}

// Retry выполняет fn с экспоненциальным backoff и случайным джиттером до тех пор,
// пока fn не вернёт nil или не закончатся попытки. Прерывается по ctx.Done().
func Retry(ctx context.Context, o RetryOpts, fn func() error) error {
	if o.Attempts <= 0 {
		o.Attempts = 1
	}
	var err error
	for i := 0; i < o.Attempts; i++ {
		err = fn()
		if err == nil {
			return nil
		}
		if i == o.Attempts-1 {
			break
		}
		// Экспоненциальный рост с джиттером ±20%.
		mult := float64(1)
		for k := 0; k < i; k++ {
			mult *= 2
		}
		delay := float64(o.BaseDelay) * mult
		if o.MaxDelay > 0 && delay > float64(o.MaxDelay) {
			delay = float64(o.MaxDelay)
		}
		d := time.Duration(delay * (0.8 + 0.4*rand.Float64()))
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(d):
		}
	}
	return err
}

// RateLimiter — ограничитель частоты запросов (token bucket, контроль RPS).
// Гарантирует не более Rate запросов в секунду.
type RateLimiter struct {
	mu     sync.Mutex
	rate   float64 // токенов в секунду
	tokens float64
	last   time.Time
}

// NewRateLimiter создаёт лимитер с частотой rate (запросов/сек).
func NewRateLimiter(rate float64) *RateLimiter {
	if rate <= 0 {
		rate = 1e9 // практически без лимита
	}
	return &RateLimiter{rate: rate, tokens: rate, last: time.Now()}
}

// Wait блокирует до получения токена (или прерывается по ctx).
func (r *RateLimiter) Wait(ctx context.Context) error {
	for {
		r.mu.Lock()
		now := time.Now()
		elapsed := now.Sub(r.last).Seconds()
		r.tokens += elapsed * r.rate
		if r.tokens > r.rate {
			r.tokens = r.rate
		}
		r.last = now
		if r.tokens >= 1 {
			r.tokens--
			r.mu.Unlock()
			return nil
		}
		need := (1 - r.tokens) / r.rate
		r.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(need * float64(time.Second))):
		}
	}
}

// Feed — абстрактный источник котировок. Опрос или потоковая подписка.
type Feed interface {
	// Name — имя источника.
	Name() string
	// Quote возвращает последнюю цену по тикеру.
	Quote(ctx context.Context, ticker string) (float64, error)
}

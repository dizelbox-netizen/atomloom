package broker

// The old SDK wait wrapper is retained only for regression diagnostics. It
// does NOT cancel its callback or bound the number of abandoned RPCs. Native
// production paths use operation contexts on generated RPCs instead.

import (
	"fmt"
	"time"
)

// sdkCallTimeout — предельная длительность одного вызова SDK. С запасом выше
// худшего штатного ретрая (3 попытки × 0.5 с backoff) и много ниже watchdog'а
// цикла (maxCycleStuck, 5 мин).
const sdkCallTimeout = 45 * time.Second

// OperationTimeout exposes the existing technical SDK request budget for
// callers that must share it across admission and several RPCs.
const OperationTimeout = sdkCallTimeout

// Deprecated: local wait bound only; never use for broker operations.
func sdkCall[T any](name string, call func() (T, error)) (T, error) {
	return sdkCallWithin(sdkCallTimeout, name, call)
}

// sdkCallWithin — sdkCall с явным дедлайном (для тестов быстрого таймаута).
func sdkCallWithin[T any](timeout time.Duration, name string, call func() (T, error)) (T, error) {
	type result struct {
		val T
		err error
	}
	ch := make(chan result, 1)
	go func() {
		v, err := call()
		ch <- result{v, err}
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case r := <-ch:
		return r.val, r.err
	case <-timer.C:
		var zero T
		return zero, fmt.Errorf("tinkoff: %s: нет ответа за %v — зависший вызов брошен (догонит в фоне)", name, timeout)
	}
}

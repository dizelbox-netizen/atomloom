package broker

// Файл tinkoff_deadline.go — жёсткий дедлайн ОДНОГО вызова SDK Т-Инвестиций.
// SDK (investgo) не поддерживает per-call context: контекст фиксируется при
// создании клиента (md.ctx) и живёт столько же, сколько процесс, а пер-колл
// дедлайна нет вовсе. На троттлинге (Resource Exhausted) ретраи SDK ждут по
// retryInfo сервера (60 с и более × MaxRetries), при сетевом «чёрном дыре»
// вызов висит бесконечно — цикл движка не укладывается в maxCycleStuck (5 мин)
// и watchdog убивает процесс (инцидент 16.10.2026 18:19: 1210 горутин,
// копившихся в SDK от цикла и дашборда, стеки-цикла-20261016-182353.txt).
// sdkCall ограничивает каждый вызов дедлайном: зависший RPC бросается (он
// догонит в фоне и уйдёт в буферизованный канал), а движок получает ошибку
// и повторяет запрос штатно в следующем цикле.

import (
	"fmt"
	"time"
)

// sdkCallTimeout — предельная длительность одного вызова SDK. С запасом выше
// худшего штатного ретрая (3 попытки × 0.5 с backoff) и много ниже watchdog'а
// цикла (maxCycleStuck, 5 мин).
const sdkCallTimeout = 45 * time.Second

// sdkCall выполняет call() с жёстким дедлайном sdkCallTimeout. Брошенный вызов
// завершится в фоне — результат уйдёт в буферизованный канал, горутина не
// зависает на отправке (утечка ограничена числом ретраев SDK).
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

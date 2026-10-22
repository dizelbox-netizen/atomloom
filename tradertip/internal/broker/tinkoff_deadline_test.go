package broker

// Тесты жёсткого дедлайна SDK-вызовов Т-Инвестиций (tinkoff_deadline.go).
// SDK не поддерживает per-call context: на троттлинге/сетевом зависании вызов
// висел бесконечно, цикл не укладывался в maxCycleStuck и watchdog убивал
// процесс (инцидент 16.10.2026 18:19, стеки-цикла-20261016-182353.txt).

import (
	"strings"
	"testing"
	"time"
)

// TestSDKCallDeadlineAbandonsHungCall: зависший вызов бросается по дедлайну
// с ошибкой в имени операции, а не блокирует вызывающего навсегда.
func TestSDKCallDeadlineAbandonsHungCall(t *testing.T) {
	start := time.Now()
	_, err := sdkCallWithin(50*time.Millisecond, "свечи SBER", func() (int, error) {
		time.Sleep(2 * time.Second) // «зависший» RPC без дедлайна
		return 1, nil
	})
	if err == nil {
		t.Fatalf("ожидалась ошибка дедлайна, получено nil")
	}
	if !strings.Contains(err.Error(), "свечи SBER") {
		t.Fatalf("в ошибке нет имени операции: %v", err)
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("дедлайн не сработал: ждали %v", d)
	}
}

// TestSDKCallPassesThroughResult: успевший вызов возвращает результат без
// изменений (дедлайн не искажает штатный путь).
func TestSDKCallPassesThroughResult(t *testing.T) {
	v, err := sdkCallWithin(time.Second, "портфель", func() (string, error) {
		return "ok", nil
	})
	if err != nil || v != "ok" {
		t.Fatalf("штатный путь искажён: v=%q err=%v", v, err)
	}
}

// TestSDKCallPassesThroughError: ошибка вызова передаётся как есть.
func TestSDKCallPassesThroughError(t *testing.T) {
	_, err := sdkCallWithin(time.Second, "заявка", func() (int, error) {
		return 0, errSentinel
	})
	if err != errSentinel {
		t.Fatalf("ошибка вызова искажена: %v", err)
	}
}

var errSentinel = errorString("штатная ошибка брокера")

type errorString string

func (e errorString) Error() string { return string(e) }

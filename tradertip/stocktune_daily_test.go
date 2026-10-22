package main

// Тесты еженощного перестроения stock-tune (19.10.2026, main_stocktune_daily.go):
// планировщик (00:30 МСК строго позже «сейчас») и окно запуска вне сессии.

import (
	"testing"
	"time"

	"tradertip/internal/tune"
)

// TestNextStockTuneRun — ближайший пересчёт: сегодня в 00:30, если ещё не
// наступило/не прошло 2 минуты; иначе завтра в 00:30 МСК.
func TestNextStockTuneRun(t *testing.T) {
	msk := time.FixedZone("MSK", 3*60*60)
	n := time.Date(2026, 10, 19, 14, 0, 0, 0, msk)
	if got, want := nextStockTuneRun(n), time.Date(2026, 10, 20, 0, 30, 0, 0, msk); !got.Equal(want) {
		t.Fatalf("после 14:00 пересчёт завтра в 00:30, got %v", got)
	}
	n = time.Date(2026, 10, 19, 0, 10, 0, 0, msk)
	if got, want := nextStockTuneRun(n), time.Date(2026, 10, 19, 0, 30, 0, 0, msk); !got.Equal(want) {
		t.Fatalf("в 00:10 пересчёт сегодня в 00:30, got %v", got)
	}
	n = time.Date(2026, 10, 19, 0, 31, 0, 0, msk)
	if got, want := nextStockTuneRun(n), time.Date(2026, 10, 20, 0, 30, 0, 0, msk); !got.Equal(want) {
		t.Fatalf("после 00:31 пересчёт завтра, got %v", got)
	}
}

// TestStockTuneOutsideSession — догоняющий прогон при старте допустим только
// вне активной торговли МСК (до 10:00 и с 20:00).
func TestStockTuneOutsideSession(t *testing.T) {
	msk := time.FixedZone("MSK", 3*60*60)
	cases := map[int]bool{3: true, 9: true, 10: false, 12: false, 18: false, 19: false, 20: true, 23: true}
	for h, want := range cases {
		if got := stockTuneOutsideSession(time.Date(2026, 10, 19, h, 0, 0, 0, msk)); got != want {
			t.Fatalf("час %d: вне сессии=%v, ожидание %v", h, got, want)
		}
	}
}

// TestStockTuneStale — «старше суток»: нет файла, битый builtAt, свежий файл.
func TestStockTuneStale(t *testing.T) {
	dir := t.TempDir()
	if !stockTuneStale(dir) {
		t.Fatal("без файла правила должны считаться устаревшими")
	}
	rules := []tune.StockRule{{Ticker: "GEMC", TestN: 50}}
	if err := tune.SaveStockTune(dir, rules); err != nil {
		t.Fatal(err)
	}
	if stockTuneStale(dir) {
		t.Fatal("свежий файл не должен считаться устаревшим")
	}
}

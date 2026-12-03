package main

import (
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/behavior"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
)

func historyBar(day string) behavior.Bar {
	d, _ := time.ParseInLocation("2006-01-02", day, risk.MSK)
	return behavior.Bar{Date: d, Open: 100, High: 105, Low: 95, Close: 101, Volume: 1000}
}

func historyCandle(b behavior.Bar) moex.Candle {
	return moex.Candle{Begin: b.Date, Open: b.Open, High: b.High, Low: b.Low, Close: b.Close, Volume: b.Volume}
}

func TestHistoryRevisionReplacesWholeBarWithoutAddingVolume(t *testing.T) {
	old := historyBar("2026-10-12")
	old.Volume = 2000
	updated := historyBar("2026-10-12")
	updated.Open = 99
	now := historyBar("2026-10-14").Date
	got, err := mergeBehaviorCandles([]behavior.Bar{old}, []moex.Candle{historyCandle(updated)}, now)
	if err != nil || len(got) != 1 || got[0] != updated {
		t.Fatalf("revision not applied exactly: %+v, %v", got, err)
	}
	again, err := mergeBehaviorCandles(got, []moex.Candle{historyCandle(updated)}, now)
	if err != nil || !reflect.DeepEqual(got, again) {
		t.Fatalf("refresh not idempotent: %+v, %v", again, err)
	}
}

func TestHistoryCurrentMoscowDayExcluded(t *testing.T) {
	// UTC still has the previous date; Moscow is already October 14.
	now := time.Date(2026, 10, 13, 22, 0, 0, 0, time.UTC)
	closed, partial := historyBar("2026-10-13"), historyBar("2026-10-14")
	got, err := mergeBehaviorCandles([]behavior.Bar{closed, partial}, []moex.Candle{historyCandle(partial)}, now)
	if err != nil || !reflect.DeepEqual(got, []behavior.Bar{closed}) {
		t.Fatalf("partial current-day bar leaked: %+v, %v", got, err)
	}
}

func TestHistoryConflictingSourceDuplicateRejected(t *testing.T) {
	b := historyBar("2026-10-12")
	c := historyCandle(b)
	c.Volume++
	got, err := mergeBehaviorCandles(nil, []moex.Candle{historyCandle(b), c}, b.Date.AddDate(0, 0, 1))
	if err == nil || got != nil {
		t.Fatalf("duplicate accepted: %+v, %v", got, err)
	}
}

func TestHistoryInvalidUpdateIsAtomic(t *testing.T) {
	old := []behavior.Bar{historyBar("2026-10-12")}
	before := append([]behavior.Bar(nil), old...)
	valid := historyCandle(historyBar("2026-10-13"))
	bad := historyCandle(historyBar("2026-10-14"))
	bad.High = 90
	got, err := mergeBehaviorCandles(old, []moex.Candle{valid, bad}, historyBar("2026-10-15").Date)
	if err == nil || got != nil || !reflect.DeepEqual(old, before) {
		t.Fatalf("partial mutation on invalid source: %+v, %v", got, err)
	}
}

func TestHistoryRejectsInvalidNumbersDatesAndBounds(t *testing.T) {
	for _, change := range []func(*behavior.Bar){
		func(b *behavior.Bar) { b.Open = math.NaN() },
		func(b *behavior.Bar) { b.Close = math.Inf(1) },
		func(b *behavior.Bar) { b.Low = 0 },
		func(b *behavior.Bar) { b.High = 99 },
		func(b *behavior.Bar) { b.Volume = -1 },
		func(b *behavior.Bar) { b.Date = time.Time{} },
	} {
		b := historyBar("2026-10-12")
		change(&b)
		if _, err := mergeBehaviorCandles(nil, []moex.Candle{historyCandle(b)}, historyBar("2026-10-14").Date); err == nil {
			t.Fatalf("invalid source accepted: %+v", b)
		}
	}
}

func TestHistoryFutureOrUnorderedCacheRejected(t *testing.T) {
	now := historyBar("2026-10-14").Date
	for _, rows := range [][]behavior.Bar{
		{historyBar("2026-10-13"), historyBar("2026-10-12")},
		{historyBar("2026-10-12"), historyBar("2026-10-12")},
		{historyBar("2026-10-15")},
	} {
		if _, err := mergeBehaviorCandles(rows, nil, now); err == nil {
			t.Fatalf("invalid cached chronology accepted: %+v", rows)
		}
	}
}

func TestHistoryWeekendZeroVolumeAndUnorderedResponse(t *testing.T) {
	a, b := historyBar("2026-10-10"), historyBar("2026-10-11")
	a.Volume = 0
	got, err := mergeBehaviorCandles(nil, []moex.Candle{historyCandle(b), historyCandle(a)}, historyBar("2026-10-12").Date)
	if err != nil || !reflect.DeepEqual(got, []behavior.Bar{a, b}) {
		t.Fatalf("weekend/zero-volume observations lost: %+v, %v", got, err)
	}
}

func TestHistoryStrictReadDoesNotTreatCorruptionAsMissing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	if bars, err := readBehaviorCacheFile(path); err != nil || bars != nil {
		t.Fatalf("missing cache: %+v %v", bars, err)
	}
	for _, data := range []string{"", "null", "[]", "{", `[{"d":"2026-10-12T00:00:00+03:00","o":0}]`} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readBehaviorCacheFile(path); err == nil {
			t.Fatalf("corrupt cache accepted: %q", data)
		}
		unchanged, err := os.ReadFile(path)
		if err != nil || string(unchanged) != data {
			t.Fatal("read changed original cache")
		}
	}
}

func TestHistoryTickerPathValidation(t *testing.T) {
	if !behaviorTickerPattern.MatchString("VEON-RX") {
		t.Fatal("valid MOEX ticker rejected")
	}
	for _, ticker := range []string{"../history", "A/B", "", "A.B"} {
		if err := saveBehaviorCache(ticker, nil); err == nil {
			t.Fatal("unsafe ticker accepted")
		}
	}
}

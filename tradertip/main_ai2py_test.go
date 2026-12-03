package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
)

func TestAI2ExportLoopRetriesBusyRunBeforeTheNextExport(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	exports, launches := 0, 0
	runAI2ExportLoop(ctx, func(time.Time) time.Duration { return time.Hour }, time.Millisecond, 0, time.Now, func() { exports++ }, func() bool {
		launches++
		if launches == 1 {
			return false
		}
		cancel()
		return true
	})
	if exports != 1 || launches != 2 {
		t.Fatalf("expected one export and two launch attempts, got %d and %d", exports, launches)
	}
}

func TestAI2ExportLoopPublishesRangesWhileEnsembleIsBusy(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	exports, ranges, ensemble := 0, 0, 0
	runAI2ExportLoop(ctx, func(time.Time) time.Duration { return time.Hour }, time.Millisecond, 0, time.Now, func() { exports++ },
		func() bool { ranges++; return true }, func() bool {
			ensemble++
			if ensemble < 3 {
				return false
			}
			cancel()
			return true
		})
	if exports != 1 || ranges != 1 || ensemble != 3 {
		t.Fatalf("expected one sweep, one range launch and three ensemble attempts, got %d/%d/%d", exports, ranges, ensemble)
	}
}

func TestAI2ExportLoopResumesAtWallClockDeadlineAfterSleep(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	var wall atomic.Int64
	start := time.Date(2026, 11, 27, 6, 26, 30, 0, time.UTC)
	wall.Store(start.UnixNano())
	clock := func() time.Time { return time.Unix(0, wall.Load()) }
	exports := make(chan time.Time, 1)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		runAI2ExportLoop(ctx, func(now time.Time) time.Duration { return sandboxAI2ExportDelay(now, 5*time.Minute) },
			time.Hour, 5*time.Millisecond, clock, func() {
				select {
				case exports <- clock():
				case <-ctx.Done():
				}
			})
	}()
	defer func() { cancel(); <-finished }()
	next := func() time.Time {
		t.Helper()
		select {
		case at := <-exports:
			return at
		case <-ctx.Done():
			t.Fatal("sweep did not run before the old monotonic deadline")
			return time.Time{}
		}
	}
	if at := next(); !at.Equal(start) {
		t.Fatalf("startup sweep at %v", at)
	}
	select {
	case <-exports:
		t.Fatal("wall-clock probe repeated the sweep before the deadline")
	case <-time.After(20 * time.Millisecond):
	}
	wake := start.Add(4*time.Hour + 17*time.Minute)
	wall.Store(wake.UnixNano())
	if at := next(); !at.Equal(wake) {
		t.Fatalf("sweep at %v after wake %v", at, wake)
	}
	select {
	case <-exports:
		t.Fatal("missed sweeps were repeated after wake")
	case <-time.After(20 * time.Millisecond):
	}
}

func TestSandboxAI2LoopKeepsSweepingWhilePublishersWaitForTheSession(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses the test producer's POSIX shell")
	}
	dir := t.TempDir()
	source := filepath.Join(dir, "source")
	python := filepath.Join(dir, ".venv", "bin", "python")
	for _, p := range []string{source, filepath.Dir(python)} {
		if err := os.MkdirAll(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(source, "FESH.csv"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(python, []byte(`#!/bin/sh
case " $* " in
  *" --sandbox-range-only "*) printf '%s\n' "$TRADERTIP_AI2_RANGE_CALENDAR" > range.tmp; mv range.tmp range-done.json ;;
  *) : > ensemble-done ;;
esac
`), 0700); err != nil {
		t.Fatal(err)
	}
	const period = 20 * time.Millisecond
	start := scheduleTestDay(10, 0)
	open := make(chan struct{})
	sweeps := make(chan struct{}, 8)
	checks := make(chan struct{}, 8)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		runAI2PythonLoop(ctx, dir, source, source, filepath.Join(dir, "predictions.json"), period,
			"--quick --sandbox-range", func() {
				select {
				case sweeps <- struct{}{}:
				default:
				}
			}, func() ai2RangeCalendar {
				select {
				case <-open:
					return ai2RangeCalendar{CalendarID: "verified", CapturedAt: start.Add(sandboxAI2Step + sandboxAI2CloseWait),
						ValidUntil: start.Add(time.Hour), Phases: map[string]*ai2RangePhase{"FESH": {From: start, Until: start.Add(time.Hour)}}}
				default:
					select {
					case checks <- struct{}{}:
					default:
					}
					return ai2RangeCalendar{}
				}
			}, nil)
	}()
	defer func() { cancel(); <-done }()

	for checked := 0; checked < 4; checked++ {
		select {
		case <-checks:
		case <-ctx.Done():
			t.Fatal("scheduler stopped checking the calendar")
		}
	}
	if len(sweeps) < 2 {
		t.Fatal("the collection and settlement loop stopped while the market was closed")
	}
	for _, name := range []string{"range-done.json", "ensemble-done", "py-range-run.lock", "py-run.lock"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Fatalf("producer started without an eligible phase: %s: %v", name, err)
		}
	}
	close(open)
	for ctx.Err() == nil {
		body, err := os.ReadFile(filepath.Join(dir, "range-done.json"))
		_, modelErr := os.Stat(filepath.Join(dir, "ensemble-done"))
		if err == nil && modelErr == nil {
			var snapshot ai2RangeCalendar
			if err := json.Unmarshal(body, &snapshot); err != nil || snapshot.CalendarID != "verified" || !snapshot.readyForPrediction() {
				t.Fatalf("range producer did not receive its verified phase: %s (%v)", body, err)
			}
			cancel()
			<-done
			deadline := time.Now().Add(time.Second)
			for time.Now().Before(deadline) {
				_, rangeLock := os.Stat(filepath.Join(dir, "py-range-run.lock"))
				_, modelLock := os.Stat(filepath.Join(dir, "py-run.lock"))
				if os.IsNotExist(rangeLock) && os.IsNotExist(modelLock) {
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
			t.Fatal("test producers did not release their run locks")
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("publishers did not wake after the first eligible candle")
}

// TestHasAI2CSV — ожидание первого экспорта: CSV в каталоге есть/нет.
func TestHasAI2CSV(t *testing.T) {
	dir := t.TempDir()
	if hasAI2CSV(dir) {
		t.Fatal("в пустом каталоге CSV быть не должно")
	}
	// Подкаталог «csv/» не считается (важны только файлы тикеров).
	if err := os.Mkdir(filepath.Join(dir, "csv"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "readme.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if hasAI2CSV(dir) {
		t.Fatal("txt-файл и каталог не должны считаться CSV")
	}
	if err := os.WriteFile(filepath.Join(dir, "SBER.csv"), []byte("date,open,high,low,close,volume\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !hasAI2CSV(dir) {
		t.Fatal("CSV-файл не найден")
	}
	// Несуществующий каталог — нет данных, без паники.
	if hasAI2CSV(filepath.Join(dir, "нет_такого")) {
		t.Fatal("несуществующий каталог не должен содержать CSV")
	}
}

// TestBuildAI2PyArgs — командная строка main.py собирается из каталогов и доп. аргументов.
func TestBuildAI2PyArgs(t *testing.T) {
	args := buildAI2PyArgs("/tmp/ai2/csv", "/tmp/ai2/predictions.json", "--quick --tickers SBER,GAZP")
	want := []string{"main.py", "--dir", "/tmp/ai2/csv", "--out", "/tmp/ai2/predictions.json",
		"--quick", "--tickers", "SBER,GAZP"}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("args: got %v, want %v", args, want)
	}
	if extra := buildAI2PyArgs("/c", "/o", ""); !reflect.DeepEqual(extra, []string{"main.py", "--dir", "/c", "--out", "/o"}) {
		t.Fatalf("args без доп.: %v", extra)
	}
}

// TestParsePyVersion — разбор версии python «major.minor».
func TestParsePyVersion(t *testing.T) {
	if major, minor, ok := parsePyVersion("3.12\n"); !ok || major != 3 || minor != 12 {
		t.Fatalf("3.12 должен разбираться: %d.%d ok=%v", major, minor, ok)
	}
	if _, _, ok := parsePyVersion("мусор"); ok {
		t.Fatal("мусор не должен разбираться")
	}
	if _, _, ok := parsePyVersion("3"); ok {
		t.Fatal("версия без minor не должна разбираться")
	}
}

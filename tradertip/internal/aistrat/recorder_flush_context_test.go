package aistrat

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func TestRecorderFlushContextPreservesCanceledAndResourceDeferredRows(t *testing.T) {
	for _, kind := range []string{"canceled", "bytes", "rows", "mutex"} {
		t.Run(kind, func(t *testing.T) {
			r, _, row, path := recorderFlushFailureFixture(t)
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			older := mkBar(row.Bar.Time.Add(-time.Minute), 99)
			before := encodeLine(older)
			if err := os.WriteFile(path, []byte(before), 0600); err != nil {
				t.Fatal(err)
			}
			parent := context.Background()
			limits := DefaultWorkLimits()
			switch kind {
			case "canceled":
				var stop context.CancelFunc
				parent, stop = context.WithCancel(parent)
				stop()
			case "bytes":
				limits.MaxInputBytes = 1
			case "rows":
				limits.MaxRows = 1
			case "mutex":
				r.mu.Lock()
				var stop context.CancelFunc
				parent, stop = context.WithTimeout(parent, 15*time.Millisecond)
				defer stop()
			}
			ctx, cancel, _, err := newWorkContext(parent, limits)
			if err != nil {
				t.Fatal(err)
			}
			defer cancel()
			err = r.endRecordingContext(ctx)
			if kind == "mutex" {
				r.mu.Unlock()
			}
			if err == nil || kind == "bytes" && !errors.Is(err, ErrWorkBudget) || kind == "rows" && !errors.Is(err, ErrWorkBudget) || len(r.pend[row.Ticker]) != 1 {
				t.Fatal("failed flush changed pending state", err)
			}
			after, readErr := os.ReadFile(path)
			if readErr != nil || string(after) != before {
				t.Fatal("canceled flush changed the recorded prefix", readErr)
			}
			if err := r.endRecording(); err != nil {
				t.Fatal("fresh bounded retry failed", err)
			}
			after, _ = os.ReadFile(path)
			if string(after) != before+encodeLine(row) || len(r.pend) != 0 {
				t.Fatal("retry did not finish exactly once")
			}
		})
	}
}

func TestRecorderFlushReplayAcknowledgesFullWriteAndRejectsUncertainty(t *testing.T) {
	for _, kind := range []string{"exact", "conflicting", "incomplete", "later", "duplicate"} {
		t.Run(kind, func(t *testing.T) {
			r, _, row, path := recorderFlushFailureFixture(t)
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			data := encodeLine(row)
			switch kind {
			case "conflicting":
				data = encodeLine(mkBar(row.Bar.Time, 200))
			case "incomplete":
				data = data[:len(data)/2]
			case "later":
				data = encodeLine(mkBar(row.Bar.Time.Add(time.Minute), 101))
			case "duplicate":
				data += data
			}
			if err := os.WriteFile(path, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			err := r.endRecording()
			after, readErr := os.ReadFile(path)
			if readErr != nil || string(after) != data {
				t.Fatal("recovery rewrote uncertain prior bytes", readErr)
			}
			if kind == "exact" {
				if err != nil || len(r.pend) != 0 {
					t.Fatal("exact completed append was not acknowledged", err)
				}
				if err := r.endRecording(); err != nil {
					t.Fatal(err)
				}
			} else if err == nil || len(r.pend[row.Ticker]) != 1 {
				t.Fatal("uncertain append was treated as acknowledged", err)
			}
		})
	}
}

func TestRecorderFlushReplayDoesNotRepeatAcknowledgedTicker(t *testing.T) {
	r, _, row, sberPath := recorderFlushFailureFixture(t)
	a := row
	a.Ticker = "AFKS"
	path := r.dayPath(a.Bar.Time, a.Ticker)
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	r.recordBar(a)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := r.endRecording(); err == nil || len(r.pend["AFKS"]) != 0 || len(r.pend["SBER"]) != 1 {
		t.Fatal("acknowledged and failed tickers were not retained separately", err)
	}
	before, err := os.ReadFile(path)
	if err != nil || string(before) != encodeLine(a) {
		t.Fatal("first ticker was not saved", err)
	}
	if err := os.Remove(sberPath); err != nil {
		t.Fatal(err)
	}
	if err := r.endRecording(); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(path)
	other, _ := os.ReadFile(sberPath)
	if string(after) != string(before) || string(other) != encodeLine(row) || len(r.pend) != 0 {
		t.Fatal("retry repeated an acknowledged ticker or lost the other")
	}
}

func TestRecorderFlushOnlyDoesNotFitModelsOrReadHistoricalSources(t *testing.T) {
	s, cfg := catchUpAtomicFixture(t)
	if err := s.rec.startRecording(); err != nil {
		t.Fatal(err)
	}
	s.running = true
	before := catchUpView(t, cfg).id
	s.cfg.CatchUpWork.MaxInputBytes = 1
	fits := 0
	s.log = func(line string) {
		if strings.Contains(line, "обуч") {
			fits++
		}
	}
	if err := s.FlushRecordingContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	if fits != 0 || s.running || s.rec.running || s.EODRuns() != 0 || catchUpView(t, cfg).id != before {
		t.Fatal("flush started historical work")
	}
}

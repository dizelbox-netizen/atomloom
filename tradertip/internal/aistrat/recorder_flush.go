package aistrat

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The caller holds r.mu. Acknowledged rows are removed individually so that
// failure on another row/ticker cannot cause their blind replay.
func (r *DataRecorder) flushPendingLocked(ctx context.Context) error {
	if len(r.pend) > 0 && !r.rawPendingPersisted {
		if err := r.persistRawPendingLocked(ctx, r.pend); err != nil {
			return err
		}
	}
	for _, ticker := range pendingTickers(r.pend) {
		for len(r.pend[ticker]) > 0 {
			if err := workSpend(ctx, "", 0, 1); err != nil {
				return err
			}
			rows := r.pend[ticker]
			day := dayKeyOf(rows[0].Bar.Time)
			n := 1
			for n < len(rows) && dayKeyOf(rows[n].Bar.Time) == day {
				n++
			}
			if err := r.replayPendingRecords(ctx, rows[:n]); err != nil {
				return fmt.Errorf("pending raw %s: %w", ticker, err)
			}
			r.noteRawDayWriteLocked(rows[0].Bar.Time)
			proposed := copyPending(r.pend)
			proposed[ticker] = rows[n:]
			if len(proposed[ticker]) == 0 {
				delete(proposed, ticker)
			}
			if err := r.persistRawPendingLocked(ctx, proposed); err != nil {
				return err
			}
			r.log(fmt.Sprintf("[aistrat] raw recovery acknowledged ticker=%s rows=%d", ticker, n))
			r.pend = proposed
		}
	}
	r.rawRecordingIssue = ""
	return workCheck(ctx)
}

func (r *DataRecorder) replayPendingRecord(ctx context.Context, row BarRecord) error {
	return r.replayPendingRecords(ctx, []BarRecord{row})
}

func (r *DataRecorder) replayPendingRecords(ctx context.Context, rows []BarRecord) error {
	if len(rows) == 0 {
		return nil
	}
	first := rows[0]
	path := r.dayPath(first.Bar.Time, first.Ticker)
	raw, err := trainingReadContext(ctx, path, trainingMaxBytes)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if len(raw) > 0 && raw[len(raw)-1] != '\n' {
		return fmt.Errorf("incomplete prior raw append; explicit recovery required")
	}
	var latest time.Time
	lines := map[string]string{}
	for _, existing := range strings.Split(string(raw), "\n") {
		if err := workSpend(ctx, "", 0, 1); err != nil {
			return err
		}
		if strings.TrimSpace(existing) == "" {
			continue
		}
		existing = strings.TrimSuffix(existing, "\r")
		rec, err := trainingRaw(first.Ticker, existing, first.Bar.Time)
		if err != nil || !latest.IsZero() && !rec.Bar.Time.After(latest) {
			return fmt.Errorf("invalid or unordered prior raw append; explicit recovery required")
		}
		latest = rec.Bar.Time
		lines[rec.Bar.Time.UTC().Format(time.RFC3339Nano)] = existing + "\n"
	}
	if err := workCheck(ctx); err != nil {
		return err
	}
	for _, row := range rows {
		if err := workSpend(ctx, "", 0, 1); err != nil {
			return err
		}
		if row.Ticker != first.Ticker || dayKeyOf(row.Bar.Time) != dayKeyOf(first.Bar.Time) || row.Validate() != nil {
			return fmt.Errorf("invalid pending raw batch")
		}
		line := encodeLine(row)
		if existing, ok := lines[row.Bar.Time.UTC().Format(time.RFC3339Nano)]; ok {
			if existing != line {
				return fmt.Errorf("conflicting prior raw append; explicit recovery required")
			}
			continue
		}
		if !latest.IsZero() && !row.Bar.Time.After(latest) {
			return fmt.Errorf("missing pending row precedes recorded data; explicit recovery required")
		}
		if err := r.appendLine(path, line); err != nil {
			return err
		}
		latest = row.Bar.Time
		r.log(fmt.Sprintf("[aistrat] raw recovery written ticker=%s at=%s", row.Ticker, row.Bar.Time.UTC().Format(time.RFC3339Nano)))
	}
	// Existing exact rows also need a fresh durability barrier after an
	// ambiguous prior Sync. The pending head is acknowledged only afterwards.
	return syncRawPath(path)
}

func syncRawParent(path string) error {
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	err = dir.Sync()
	closeErr := dir.Close()
	if err != nil {
		return err
	}
	return closeErr
}

func syncRawPath(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	err = f.Sync()
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return syncRawParent(path)
}

// FlushRecordingContext stops collection and flushes pending raw records only.
// It never labels data, fits a model, publishes weights or launches a goroutine.
func (s *AIStrategy) FlushRecordingContext(parent context.Context) error {
	ctx, cancel, _, err := newWorkContext(parent, s.cfg.CatchUpWork)
	if err != nil {
		return err
	}
	defer cancel()
	if err := catchUpLock(ctx, s.lifecycleMu.TryLock); err != nil {
		return err
	}
	defer s.lifecycleMu.Unlock()
	if err := catchUpLock(ctx, s.mu.TryLock); err != nil {
		return err
	}
	s.running = false
	s.mu.Unlock()
	return s.rec.endRecordingContext(ctx)
}

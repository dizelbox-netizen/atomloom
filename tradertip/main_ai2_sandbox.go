package main

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"tradertip/internal/ai2"
	"tradertip/internal/candlevolume"
	"tradertip/internal/risk"
	"tradertip/internal/sessioncalendar"
)

const (
	sandboxAI2Step      = 15 * time.Minute
	sandboxAI2CloseWait = 90 * time.Second
)

func newSandboxAI2(primaryPredictionPath string, maxUnc float64) *AI2 {
	// The Python publisher uses Path.with_suffix(".sandbox.json").
	path := strings.TrimSuffix(primaryPredictionPath, filepath.Ext(primaryPredictionPath))
	store := NewAI2(path+".sandbox.json", maxUnc)
	store.sandboxRange = path + ".sandbox.range"
	return store
}

type ai2RangePhase struct {
	From     time.Time `json:"from"`
	Until    time.Time `json:"until"`
	RecordID string    `json:"recordID"`
}

type ai2RangeCalendar struct {
	CapturedAt time.Time                 `json:"capturedAt"`
	ValidUntil time.Time                 `json:"validUntil"`
	CalendarID string                    `json:"calendarID"`
	Phases     map[string]*ai2RangePhase `json:"phases"` // nil value means a known ticker outside its continuous phase
}

func (c ai2RangeCalendar) hasOpenPhase() bool {
	for _, phase := range c.Phases {
		if phase != nil {
			return true
		}
	}
	return false
}

func (c ai2RangeCalendar) readyForPrediction() bool {
	if c.CalendarID == "" || !c.CapturedAt.Before(c.ValidUntil) {
		return false
	}
	latestSource := c.CapturedAt.Add(-sandboxAI2CloseWait).Truncate(sandboxAI2Step).Add(-sandboxAI2Step)
	for _, phase := range c.Phases {
		if phase != nil && c.CapturedAt.Before(phase.Until) && !latestSource.Before(phase.From) {
			return true
		}
	}
	return false
}

func sandboxAI2RangeCalendar(schedule *runtimeSessionSchedule, tickers []string, now time.Time) ai2RangeCalendar {
	snapshot := ai2RangeCalendar{CapturedAt: now, Phases: make(map[string]*ai2RangePhase)}
	if schedule == nil {
		return snapshot
	}
	schedule.mu.RLock()
	checkpoint, issue := schedule.scheduleCheckpoint, schedule.issue
	schedule.mu.RUnlock()
	if issue != "" || checkpoint.Calendar == nil || now.Before(checkpoint.ObservedAt) ||
		now.Before(checkpoint.ReceivedAt) || !now.Before(checkpoint.ValidUntil) {
		return snapshot
	}
	cal := checkpoint.Calendar
	snapshot.CalendarID, snapshot.ValidUntil = cal.ID(), checkpoint.ValidUntil
	for _, ticker := range tickers {
		if !cal.HasInstrumentRecord(ticker, now) {
			continue
		}
		phase := cal.WindowFor(ticker, now, now.Add(time.Nanosecond), now)
		snapshot.Phases[ticker] = nil
		if phase.Allowed {
			snapshot.Phases[ticker] = &ai2RangePhase{From: phase.PhaseFrom, Until: phase.PhaseUntil, RecordID: phase.RecordID}
		}
	}
	return snapshot
}

// Run once the next M15 is eligible, with retries for missing bars between
// boundaries. A slow sweep can skip a retry without moving subsequent slots.
func sandboxAI2ExportDelay(now time.Time, period time.Duration) time.Duration {
	if period > sandboxAI2Step {
		return period
	}
	eligible := now.Add(-sandboxAI2CloseWait)
	elapsed := eligible.Sub(eligible.Truncate(sandboxAI2Step))
	next := (elapsed/period + 1) * period
	if next > sandboxAI2Step {
		next = sandboxAI2Step
	}
	return next - elapsed
}

// Use the same broker, dated lots and receipt store as the Sandbox engine.
func sandboxAI2Refresh(source CandleSource, schedule *runtimeSessionSchedule, tickers []string, historyDir, outputDir string) func(context.Context) {
	reader, ok := candleSourceForInterval(source, 15).(sandboxCandleBatchReader)
	if !ok || schedule == nil {
		return nil
	}
	return sandboxAI2Collector(reader, schedule, tickers, historyDir, outputDir, time.Now, 90*time.Second, 8*time.Second)
}

func sandboxAI2Collector(reader sandboxCandleBatchReader, schedule *runtimeSessionSchedule, tickers []string, historyDir, outputDir string,
	clock func() time.Time, sweepTimeout, requestTimeout time.Duration) func(context.Context) {
	type task struct {
		ticker, history string
		saved           time.Time
	}
	type request struct {
		job           *task
		from, through time.Time
	}
	tasks := make([]task, 0, len(tickers))
	for _, ticker := range tickers {
		history := filepath.Join(historyDir, ticker+".csv")
		if info, err := os.Lstat(history); err == nil && info.Mode().IsRegular() {
			tasks = append(tasks, task{ticker: ticker, history: history})
		}
	}
	cursor := 0
	return func(parent context.Context) {
		// Observation begins before the first trading cycle of the day. Read the
		// same verified publication independently, then sample the clock used to
		// check its receipt time.
		schedule.refreshWithClock(clock)
		now := clock().In(risk.MSK)
		through := now.Add(-sandboxAI2CloseWait).Truncate(sandboxAI2Step)
		if len(tasks) == 0 || !through.After(behaviorMidnight(now)) {
			return
		}
		ctx, cancel := context.WithTimeout(parent, sweepTimeout)
		defer cancel()
		queue := make(chan request)
		var workers sync.WaitGroup
		var publication sync.Mutex
		for i := 0; i < min(4, len(tasks)); i++ {
			workers.Add(1)
			go func() {
				defer workers.Done()
				for work := range queue {
					job := work.job
					batch, err := readSandboxAI2Batch(ctx, reader, job.ticker, work.from, work.through, requestTimeout)
					if err != nil {
						log.Printf("[ai2-sandbox] %s: %v", job.ticker, err)
						continue
					}
					if len(batch.Candles) == 0 {
						continue
					}
					closed := batch.Candles[len(batch.Candles)-1].Begin.Add(sandboxAI2Step)
					if !closed.After(job.saved) || closed.After(work.through) || through.Sub(closed) >= 2*sandboxAI2Step {
						continue
					}
					publication.Lock()
					at := clock()
					phase := sandboxAI2Observation(schedule, job.ticker, closed, at)
					if ctx.Err() == nil && phase.Allowed && !batch.Candles[0].Begin.Before(phase.PhaseFrom) && at.Sub(closed) < 2*sandboxAI2Step {
						err = ai2.PublishSandboxHistory(job.history, filepath.Join(outputDir, job.ticker+".csv"), batch, closed, at)
						if err == nil {
							job.saved = closed
							log.Printf("[ai2-sandbox] %s: M15 %s, receipt %s", job.ticker, closed.Format(time.RFC3339), batch.ReceiptID)
						} else {
							log.Printf("[ai2-sandbox] %s: %v", job.ticker, err)
						}
					}
					publication.Unlock()
				}
			}()
		}
		start := cursor
	dispatch:
		for offset := range tasks {
			index := (start + offset) % len(tasks)
			job := &tasks[index]
			if !through.After(job.saved) {
				continue
			}
			end := through
			phase := sandboxAI2Observation(schedule, job.ticker, end, now)
			if !phase.Allowed {
				end = end.Add(-sandboxAI2Step)
				phase = sandboxAI2Observation(schedule, job.ticker, end, now)
			}
			if !phase.Allowed || !end.After(job.saved) {
				continue
			}
			from := phase.PhaseFrom.Truncate(sandboxAI2Step)
			if from.Before(phase.PhaseFrom) {
				from = from.Add(sandboxAI2Step)
			}
			select {
			case <-ctx.Done():
				break dispatch
			case queue <- request{job: job, from: from, through: end}:
				cursor = (index + 1) % len(tasks)
			}
		}
		close(queue)
		workers.Wait()
	}
}

func readSandboxAI2Batch(parent context.Context, reader sandboxCandleBatchReader, ticker string, from, through time.Time, timeout time.Duration) (candlevolume.Batch, error) {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return candlevolume.Batch{}, err
	}
	batch, err := reader.ReadBatch(ctx, ticker, 15, from, through)
	if err == nil {
		err = ctx.Err()
	}
	return batch, err
}

func sandboxAI2Observation(schedule *runtimeSessionSchedule, ticker string, through, now time.Time) sessioncalendar.Decision {
	return schedule.closedObservation(ticker, through, now, sandboxAI2Step)
}

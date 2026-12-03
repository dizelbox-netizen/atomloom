package main

import (
	"context"
	"errors"
	"log"
	"time"
)

const (
	m5RangeCloseDelay        = time.Minute
	m5RangeRecoveryRescan    = 20 * time.Minute
	m5RangeArchiveRescan     = 6 * time.Hour
	m5RangeRecentDays        = 2
	m5RangeArchiveDays       = 7
	m5RangeRecoveryBatch     = 8
	m5RangeRecoveryBudget    = 6 * time.Second
	m5RangeRecoveryReadLimit = 2 * time.Second
)

type m5RangeRecoveryWindow struct {
	ticker             string
	day, from, through time.Time
}

func (w *m5RangeRecoveryWindow) include(from, through time.Time) {
	if w.from.IsZero() || from.Before(w.from) {
		w.from = from
	}
	if through.After(w.through) {
		w.through = through
	}
}

// The journal worker owns pending windows and all writes to forecast outcomes.
type m5RangeCloseRecovery struct {
	source          CandleSource
	stocks          []Stock
	marketOpen      func(time.Time) bool
	pending         []m5RangeRecoveryWindow
	nextScan        time.Time
	nextArchiveScan time.Time
}

func (j *m5RangeJournal) missingOutcomeWindows(ctx context.Context, now time.Time, stocks []Stock, days int) ([]m5RangeRecoveryWindow, time.Time) {
	var windows []m5RangeRecoveryWindow
	nextScan := now.Add(m5RangeRecoveryRescan)
	ready := func(through time.Time) bool {
		at := through.Add(m5RangeCloseDelay)
		if at.After(now) && at.Before(nextScan) {
			nextScan = at
		}
		return !at.After(now)
	}
	day := behaviorMidnight(now)
	for offset := 0; offset < days; offset++ {
		date := day.AddDate(0, 0, -offset)
		for _, stock := range stocks {
			if ctx.Err() != nil {
				return windows, now.Add(m5RangeCloseDelay)
			}
			if !m5RangeEligibleTicker(stock.Ticker, date) {
				continue
			}
			window := m5RangeRecoveryWindow{ticker: stock.Ticker, day: date}
			err := j.publications(date, stock.Ticker, func(path string, row m5RangePublication, id string) error {
				through := row.lastTarget()
				if !ready(through) {
					return nil
				}
				outcome, err := readM5RangeLatest(path, id, row, now)
				if err != nil || (outcome != nil && (outcome.Schema == m5RangeOutcomeSchema || outcome.Issue == m5RangeCorrectedInputs)) {
					return err
				}
				window.include(row.Anchor.Add(-m5RangeLookback*m5RangeStep), through)
				return nil
			})
			if err != nil {
				log.Printf("[m5-range] сверка %s за %s: %v", stock.Ticker, date.Format(time.DateOnly), err)
			}
			if j.classifier != nil {
				err = j.classifier.publications(date, stock.Ticker, func(path string, row classifierPublication, id string) error {
					through := row.Anchor.Add(classifierHorizon)
					if !ready(through) {
						return nil
					}
					outcome, _, err := readClassifierOutcome(path, row, id, now)
					if err != nil || outcome != nil {
						return err
					}
					window.include(row.Anchor.Add(-m5RangeStep), through)
					return nil
				})
				if err != nil {
					log.Printf("[classifier-journal] сверка %s за %s: %v", stock.Ticker, date.Format(time.DateOnly), err)
				}
			}
			if !window.from.IsZero() {
				windows = append(windows, window)
			}
		}
	}
	return windows, nextScan
}

func (j *m5RangeJournal) recoverClosedOutcomes(owner context.Context) {
	recovery := j.closeRecovery
	now := j.clock()
	if recovery.marketOpen(now) || len(j.queue) > 0 || owner.Err() != nil {
		return
	}
	if len(recovery.pending) == 0 && now.Before(recovery.nextScan) {
		return
	}
	batch, cancelBatch := context.WithTimeout(owner, m5RangeRecoveryBudget)
	defer cancelBatch()
	if len(recovery.pending) == 0 {
		// Recent sessions have priority. Archived gaps get a slower retry
		// cadence so they cannot dominate every close-recovery pass.
		archiveDue := !now.Before(recovery.nextArchiveScan)
		days := m5RangeRecentDays
		if archiveDue {
			days = m5RangeArchiveDays
		}
		recovery.pending, recovery.nextScan = j.missingOutcomeWindows(batch, now, recovery.stocks, days)
		if archiveDue && batch.Err() == nil {
			recovery.nextArchiveScan = now.Add(m5RangeArchiveRescan)
		}
	}

	oldest := behaviorMidnight(now).AddDate(0, 0, 1-m5RangeArchiveDays)
	for i := 0; i < m5RangeRecoveryBatch && len(recovery.pending) > 0 && batch.Err() == nil; i++ {
		if recovery.marketOpen(j.clock()) || len(j.queue) > 0 {
			return
		}
		window := recovery.pending[0]
		recovery.pending = recovery.pending[1:]
		if window.day.Before(oldest) {
			continue
		}
		read, cancelRead := context.WithTimeout(batch, m5RangeRecoveryReadLimit)
		err := j.recoverClosedOutcome(read, recovery.source, window)
		cancelRead()
		if err != nil && owner.Err() == nil {
			log.Printf("[m5-range] закрытие %s за %s: %v", window.ticker, window.day.Format(time.DateOnly), err)
		}
	}
}

func (j *m5RangeJournal) recoverClosedOutcome(ctx context.Context, source CandleSource, window m5RangeRecoveryWindow) error {
	obs, receipt, err := readCandleObservation(ctx, source, window.ticker, int(m5RangeStep/time.Minute), window.from, window.through)
	if err != nil {
		return err
	}
	if ctx.Err() != nil || !decisionValidHash(receipt) || obs.ObservedAt.Before(window.through) ||
		obs.ObservedAt.After(j.clock()) || len(obs.Candles) == 0 {
		return ctx.Err()
	}
	last := obs.Candles[len(obs.Candles)-1].Begin
	input := m5RangeInput{ticker: window.ticker, receipt: receipt, lastBegin: last,
		observedAt: obs.ObservedAt, bars: obs.Candles}
	rangeErr := j.settle(input, window.day)
	if j.classifier == nil || ctx.Err() != nil {
		return rangeErr
	}
	return errors.Join(rangeErr, j.classifier.settle(input, window.day))
}

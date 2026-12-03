package main

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"slices"
	"time"

	"tradertip/internal/moex"
)

const (
	ai2CloseRecoveryDays   = 7
	ai2CloseRecoveryBatch  = 32
	ai2CloseRecoveryBudget = 20 * time.Second
	ai2CloseRecoveryRetry  = 20 * time.Minute
)

// The stored publication identifies the closing window even when the current
// calendar has already expired. Collect only outcomes for windows that the
// publisher had already verified, independently of future forecast inputs.
func (row ai2RangePublication) closesCalendarWindow() bool {
	cal := row.Calendar
	if cal == nil {
		return false
	}
	if row.RangeMethod == ai2EveningRangeMethod {
		end := cal.Until
		if cal.ValidUntil.Before(end) {
			end = cal.ValidUntil
		}
		return row.TargetAt.Equal(end.Truncate(ai2RangeStep))
	}
	return row.TargetAt.Equal(cal.Until) || row.TargetAt.Equal(cal.ValidUntil)
}

type ai2RangeCloseRecovery struct {
	root     string
	csvDir   string
	source   CandleSource
	clock    func() time.Time
	pending  []archivedAI2Range
	nextScan time.Time
}

func (r *ai2RangeCloseRecovery) findMissing(ctx context.Context, now time.Time) ([]archivedAI2Range, error) {
	versions, err := ai2RangeDirectories(r.root, 256)
	if err != nil {
		return nil, err
	}
	slices.Sort(versions)
	var pending []archivedAI2Range
	tapes := map[string][]moex.Candle{}
	day := behaviorMidnight(now)
	for offset := 0; offset < ai2CloseRecoveryDays; offset++ {
		date := day.AddDate(0, 0, -offset)
		key := date.Format(time.DateOnly)
		for _, version := range versions {
			if !rangeSHA256(version) {
				continue
			}
			tickers, err := ai2RangeDirectories(filepath.Join(r.root, version, key), 512)
			if err != nil {
				return pending, err
			}
			slices.Sort(tickers)
			for _, ticker := range tickers {
				if ctx.Err() != nil {
					return pending, ctx.Err()
				}
				walkAI2RangePublications(r.root, ticker, version, key, now, func(entry archivedAI2Range) bool {
					row := entry.row
					if !ai2RangeOutcomeEligible(r.root, row, date) || !row.hasConfirmedCalendarWindow() ||
						now.Before(row.TargetAt.Add(sandboxAI2CloseWait)) {
						return true
					}
					if _, err := os.Lstat(ai2RangeReceiptPath(r.root, entry)); !os.IsNotExist(err) {
						return true
					}
					if r.csvDir != "" {
						bars, ok := tapes[ticker]
						if !ok {
							bars, _ = readAI2RangeCandles(filepath.Join(r.csvDir, ticker+".csv"))
							tapes[ticker] = bars
						}
						candles, complete := ai2RangeTargetCandles(bars, row)
						if complete || ai2RangeHasEndpoints(row, candles) || candles[0].Close > 0 && candles[0].Close != row.Anchor {
							return true
						}
					}
					pending = append(pending, entry)
					return true
				})
			}
		}
	}
	return pending, nil
}

func (r *ai2RangeCloseRecovery) run(owner context.Context) (saved int) {
	now := r.clock()
	if len(r.pending) == 0 && now.Before(r.nextScan) {
		return 0
	}
	ctx, cancel := context.WithTimeout(owner, ai2CloseRecoveryBudget)
	defer cancel()
	if len(r.pending) == 0 {
		var err error
		r.pending, err = r.findMissing(ctx, now)
		r.nextScan = now.Add(ai2CloseRecoveryRetry)
		if err != nil && ctx.Err() == nil {
			log.Printf("[ai2-range] повторная сверка окна: %v", err)
		}
	}
	for i := 0; i < ai2CloseRecoveryBatch && len(r.pending) > 0 && ctx.Err() == nil; i++ {
		entry := r.pending[0]
		r.pending = r.pending[1:]
		read, cancelRead := context.WithTimeout(ctx, m5RangeRecoveryReadLimit)
		changed, err := r.recover(read, entry)
		cancelRead()
		if changed {
			saved++
		} else if err != nil && ctx.Err() == nil {
			log.Printf("[ai2-range] закрытие %s %s: %v", entry.row.Ticker, entry.row.TargetAt, err)
		}
	}
	return saved
}

func (r *ai2RangeCloseRecovery) recover(ctx context.Context, entry archivedAI2Range) (bool, error) {
	row := entry.row
	if !row.hasConfirmedCalendarWindow() || r.clock().Before(row.TargetAt.Add(sandboxAI2CloseWait)) {
		return false, nil
	}
	if _, err := os.Lstat(ai2RangeReceiptPath(r.root, entry)); !os.IsNotExist(err) {
		return false, err
	}
	observed, id, err := readCandleObservation(ctx, r.source, row.Ticker, 15, row.SourceBar, row.TargetAt)
	if err != nil || ctx.Err() != nil || !rangeSHA256(id) || observed.ObservedAt.Before(row.TargetAt) || observed.ObservedAt.After(r.clock()) {
		return false, err
	}
	candles, complete := ai2RangeTargetCandles(observed.Candles, row)
	return saveAI2RangeClosingReceipt(r.root, entry, candles, complete, ai2RangeClosingSource{BrokerReceipt: id}, observed.ObservedAt)
}

package moex

import (
	"context"
	"fmt"
	"time"
)

// CandleReplayCursor acknowledges a consumed native-page prefix of one frozen
// complete capture. It is an IO cursor, never a training/release authorization.
type CandleReplayCursor struct {
	SnapshotID, Previous string
	NextPage, Rows       int
	Last                 time.Time
	Complete             bool
}

// InspectCandleCapture reads bounded metadata only; it performs no HTTP and
// does not replace full page-chain verification by the replay reader.
func InspectCandleCapture(parent context.Context, root string, request CandleCaptureRequest, limits CandleLimits) (CandleCapture, error) {
	ctx, err := WithCandleLimits(parent, limits)
	if err != nil {
		return CandleCapture{}, err
	}
	state, _, err := captureLoad(ctx, root, request, false)
	if err != nil {
		return CandleCapture{}, err
	}
	return state.result(), nil
}

// VisitCapturedCandles can consume a history larger than one work allowance
// without materializing the full slice. The visitor receives native ISS candles
// (one-minute input for synthetic intervals). Callers doing aggregation must
// retain their unfinished bucket across pages. A cursor advances only after
// the visitor succeeds; persistent consumers must make that callback idempotent
// using the snapshot and page number before acknowledging the returned cursor.
func VisitCapturedCandles(parent context.Context, root string, request CandleCaptureRequest, limits CandleLimits, after CandleReplayCursor, visit func(int, []Candle) error) (next CandleReplayCursor, cause error) {
	return visitCapturedCandles(parent, root, request, limits, after, visit, 0)
}

// ReadCapturedCandlePage returns one verified native page and its exact cursor.
// A consumer may persist an offset inside this page without acknowledging rows
// it has not processed. An empty terminal page still advances the cursor.
func ReadCapturedCandlePage(parent context.Context, root string, request CandleCaptureRequest, limits CandleLimits, after CandleReplayCursor) (rows []Candle, next CandleReplayCursor, cause error) {
	next, cause = visitCapturedCandles(parent, root, request, limits, after, func(_ int, page []Candle) error { rows = page; return nil }, 1)
	return rows, next, cause
}

func visitCapturedCandles(parent context.Context, root string, request CandleCaptureRequest, limits CandleLimits, after CandleReplayCursor, visit func(int, []Candle) error, maxPages int) (next CandleReplayCursor, cause error) {
	next = after
	ctx, err := WithCandleLimits(parent, limits)
	if err != nil {
		return next, err
	}
	if visit == nil {
		return next, fmt.Errorf("candle replay visitor required")
	}
	state, _, err := captureLoad(ctx, root, request, false)
	if err != nil {
		return next, err
	}
	if !state.Complete {
		return next, fmt.Errorf("incomplete candle capture cannot be replayed")
	}
	snapshot := state.result()
	if after == (CandleReplayCursor{}) {
		next = CandleReplayCursor{SnapshotID: snapshot.SnapshotID, NextPage: 1}
	} else {
		if after.SnapshotID != snapshot.SnapshotID || after.NextPage < 1 || after.NextPage > state.Pages+1 || after.Rows < 0 || after.Rows > state.Rows || after.Complete != (after.NextPage == state.Pages+1) {
			return next, fmt.Errorf("candle replay cursor/snapshot changed")
		}
		if after.NextPage == 1 {
			if after.Previous != "" || after.Rows != 0 || !after.Last.IsZero() {
				return next, fmt.Errorf("invalid initial candle replay cursor")
			}
		} else {
			raw, err := captureRead(ctx, capturePagePath(root, after.NextPage-1), captureEnvelopeBytes, true)
			if err != nil {
				return next, err
			}
			entry, rows, err := captureDecodePage(raw, request, state.Request)
			if err != nil {
				return next, err
			}
			last := entry.LastBefore
			if len(rows) > 0 {
				last = rows[len(rows)-1].Begin
			}
			if captureHash(raw) != after.Previous || entry.Sequence != after.NextPage-1 || entry.Start > int(^uint(0)>>1)-len(rows) || entry.Start+len(rows) != after.Rows || !last.Equal(after.Last) {
				return next, fmt.Errorf("candle replay prefix acknowledgement changed")
			}
		}
	}
	readPages := 0
	for next.NextPage <= state.Pages {
		raw, err := captureRead(ctx, capturePagePath(root, next.NextPage), captureEnvelopeBytes, true)
		if err != nil {
			return next, err
		}
		entry, rows, err := captureDecodePage(raw, request, state.Request)
		if err != nil {
			return next, err
		}
		if entry.Sequence != next.NextPage || entry.Previous != next.Previous || entry.Start != next.Rows || !entry.LastBefore.Equal(next.Last) || (len(rows) == 0) != (next.NextPage == state.Pages) {
			return next, fmt.Errorf("candle replay page/terminal continuity changed")
		}
		if err := candleSpend(ctx, len(rows), 0, 0); err != nil {
			return next, err
		}
		if len(rows) > int(^uint(0)>>1)-next.Rows {
			return next, fmt.Errorf("candle replay row counter overflow")
		}
		if err := visit(next.NextPage, rows); err != nil {
			return next, err
		}
		next.Rows += len(rows)
		next.Previous = captureHash(raw)
		next.NextPage++
		if len(rows) > 0 {
			next.Last = rows[len(rows)-1].Begin
		}
		readPages++
		if maxPages > 0 && readPages >= maxPages && next.NextPage <= state.Pages {
			return next, nil
		}
	}
	if next.Previous != state.Last || next.Rows != state.Rows {
		return next, fmt.Errorf("candle replay totals changed")
	}
	next.Complete = true
	return next, nil
}

package moex

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// CandleCaptureRequest binds an observation archive to one research plan. ISS
// does not provide a historical snapshot token: these receipts prove exact
// observed responses, not point-in-time availability or upstream immutability.
type CandleCaptureRequest struct {
	Binding, Ticker string
	Interval        int
	From, Through   time.Time
}

type CandleCapture struct {
	RequestID, SnapshotID   string
	Pages, Rows, NextOffset int
	Complete                bool
}

func captureRequestID(request CandleCaptureRequest) (string, error) {
	if !captureDigest(request.Binding) {
		return "", fmt.Errorf("candle capture research binding required")
	}
	if err := validCandleRequest(request.Ticker, request.Interval, request.From, request.Through); err != nil {
		return "", err
	}
	raw, err := json.Marshal(request)
	if err != nil {
		return "", err
	}
	return captureHash(raw), nil
}

func captureValues(request CandleCaptureRequest) url.Values {
	interval := request.Interval
	if !moexServes(interval) {
		interval = 1
	}
	return url.Values{"iss.meta": {"off"}, "from": {request.From.In(moscowLoc).Format("2006-01-02")}, "till": {request.Through.In(moscowLoc).Format("2006-01-02")}, "interval": {strconv.Itoa(codeOf(interval))}}
}

type captureState struct {
	Specification CandleCaptureRequest
	captureHead
}

func captureLoad(ctx context.Context, root string, request CandleCaptureRequest, create bool) (captureState, Candle, error) {
	var state captureState
	var last Candle
	id, err := captureRequestID(request)
	if err != nil {
		return state, last, err
	}
	raw, err := captureRead(ctx, filepath.Join(root, "head.json"), 16<<10, false)
	if os.IsNotExist(err) && create {
		// Once any page exists a missing head is corruption, not a fresh run.
		if _, statErr := os.Lstat(filepath.Join(root, "pages")); !os.IsNotExist(statErr) {
			return state, last, fmt.Errorf("candle capture head missing; retained pages cannot be silently reset")
		}
		state = captureState{request, captureHead{Schema: "moex-candle-capture-v1", Request: id}}
		raw, err = json.Marshal(state)
		if err == nil {
			err = captureWrite(ctx, filepath.Join(root, "head.json"), raw, false)
		}
	}
	if err != nil {
		return state, last, err
	}
	if captureDecode(raw, &state) != nil || state.Schema != "moex-candle-capture-v1" || state.Request != id || state.Pages < 0 || state.Rows < 0 {
		return state, last, fmt.Errorf("invalid candle capture head")
	}
	bound, err := captureRequestID(state.Specification)
	if err != nil || bound != id {
		return state, last, fmt.Errorf("candle capture request changed")
	}
	if state.Pages == 0 {
		if state.Last != "" || state.Rows != 0 || state.Complete {
			return state, last, fmt.Errorf("invalid empty capture head")
		}
		return state, last, nil
	}
	if !captureDigest(state.Last) {
		return state, last, fmt.Errorf("invalid capture last-page hash")
	}
	page, err := captureRead(ctx, capturePagePath(root, state.Pages), captureEnvelopeBytes, true)
	if err != nil {
		return state, last, err
	}
	if captureHash(page) != state.Last {
		return state, last, fmt.Errorf("candle capture last page changed")
	}
	entry, rows, err := captureDecodePage(page, request, id)
	if err != nil {
		return state, last, err
	}
	if entry.Sequence != state.Pages || entry.Start > int(^uint(0)>>1)-len(rows) || entry.Start+len(rows) != state.Rows || state.Complete != (len(rows) == 0) {
		return state, last, fmt.Errorf("candle capture head/page totals differ")
	}
	if len(rows) > 0 {
		last = rows[len(rows)-1]
	} else {
		last.Begin = entry.LastBefore
	}
	return state, last, nil
}

func (s captureState) result() CandleCapture {
	raw, _ := json.Marshal(s)
	return CandleCapture{RequestID: s.Request, SnapshotID: captureHash(raw), Pages: s.Pages, Rows: s.Rows, NextOffset: s.Rows, Complete: s.Complete}
}

// CaptureCandles persists pages before advancing a single atomic head. An
// interrupted or resource-deferred call returns an explicit incomplete result;
// the next invocation resumes the same fixed request. No growing []Candle is
// retained. Caller policy bounds HTTP attempts, bytes and rows per invocation.
func (c *Client) CaptureCandles(parent context.Context, root string, request CandleCaptureRequest, limits CandleLimits) (out CandleCapture, cause error) {
	ctx, err := WithCandleLimits(parent, limits)
	if err != nil {
		return out, err
	}
	if _, err := captureRequestID(request); err != nil {
		return out, err
	}
	release, err := captureLock(root)
	if err != nil {
		return out, err
	}
	defer release()
	state, last, err := captureLoad(ctx, root, request, true)
	if err != nil {
		return out, err
	}
	defer func() { out = state.result() }()
	if state.Complete {
		return out, nil
	}
	v := captureValues(request)
	// Revalidate the last observed row on a resumed acquisition. A changed
	// boundary is refused; earlier ISS revisions still require separate source
	// version evidence, and must never be advertised as an atomic market snapshot.
	if state.Rows > 0 {
		v.Set("start", strconv.Itoa(state.Rows-1))
		v.Set("limit", "1")
		page, err := c.candlePage(ctx, request.Ticker, v)
		if err != nil {
			return out, err
		}
		rows, err := captureRows(request, page, time.Time{})
		if err != nil {
			return out, err
		}
		if len(rows) == 0 || rows[0] != last {
			return out, fmt.Errorf("MOEX source changed at resume boundary; explicit new research required")
		}
		if err := candleSpend(ctx, len(rows), 0, 0); err != nil {
			return out, err
		}
		v.Del("limit")
	}
	for {
		if err := candleSpend(ctx, 0, 0, 0); err != nil {
			return out, err
		}
		if state.Pages == int(^uint(0)>>1) {
			return out, fmt.Errorf("candle capture page counter overflow")
		}
		path := capturePagePath(root, state.Pages+1)
		raw, err := captureRead(ctx, path, captureEnvelopeBytes, true)
		var entry capturePage
		var rows []Candle
		if err == nil {
			entry, rows, err = captureDecodePage(raw, request, state.Request)
			if err != nil {
				return out, err
			}
			if entry.Sequence != state.Pages+1 || entry.Previous != state.Last || entry.Start != state.Rows || !entry.LastBefore.Equal(last.Begin) {
				return out, fmt.Errorf("orphan capture page does not continue committed prefix")
			}
		} else if os.IsNotExist(err) {
			v.Set("start", strconv.Itoa(state.Rows))
			page, fetchErr := c.candlePage(ctx, request.Ticker, v)
			if fetchErr != nil {
				return out, fetchErr
			}
			rows, err = captureRows(request, page, last.Begin)
			if err != nil {
				return out, err
			}
			entry = capturePage{Schema: "moex-candle-page-v1", Request: state.Request, Previous: state.Last, Sequence: state.Pages + 1, Start: state.Rows, RowsBefore: state.Rows, LastBefore: last.Begin, ObservedAt: time.Now().UTC(), Response: page.raw}
			raw, err = json.Marshal(entry)
			if err != nil {
				return out, err
			}
		} else {
			return out, err
		}
		if err := candleSpend(ctx, len(rows), 0, 0); err != nil {
			return out, err
		}
		if len(rows) > int(^uint(0)>>1)-state.Rows {
			return out, fmt.Errorf("candle capture offset overflow")
		}
		if err := captureWrite(ctx, path, raw, true); err != nil {
			return out, err
		}
		next := state
		next.Pages++
		next.Rows += len(rows)
		next.Last = captureHash(raw)
		next.Complete = len(rows) == 0
		head, err := json.Marshal(next)
		if err != nil {
			return out, err
		}
		if err := captureWrite(ctx, filepath.Join(root, "head.json"), head, false); err != nil {
			return out, err
		}
		state = next
		if state.Complete {
			return out, nil
		}
		last = rows[len(rows)-1]
	}
}

// LoadCapturedCandles reads only a terminal, fully verified archive. It is the
// compatibility adapter for consumers still requiring a complete slice. Budget
// refusal retains the disk archive; it never returns a truncated success.
func LoadCapturedCandles(parent context.Context, root string, request CandleCaptureRequest, limits CandleLimits) ([]Candle, CandleCapture, error) {
	ctx, err := WithCandleLimits(parent, limits)
	if err != nil {
		return nil, CandleCapture{}, err
	}
	state, _, err := captureLoad(ctx, root, request, false)
	if err != nil {
		return nil, CandleCapture{}, err
	}
	out := state.result()
	if !state.Complete {
		return nil, out, fmt.Errorf("MOEX candle capture incomplete; training input unavailable")
	}
	var candles []Candle
	previous := ""
	last := time.Time{}
	offset := 0
	for sequence := 1; sequence <= state.Pages; sequence++ {
		raw, err := captureRead(ctx, capturePagePath(root, sequence), captureEnvelopeBytes, true)
		if err != nil {
			return nil, out, err
		}
		entry, rows, err := captureDecodePage(raw, request, state.Request)
		if err != nil {
			return nil, out, err
		}
		if entry.Sequence != sequence || entry.Previous != previous || entry.Start != offset || !entry.LastBefore.Equal(last) || (len(rows) == 0) != (sequence == state.Pages) {
			return nil, out, fmt.Errorf("candle capture prefix/terminal binding changed")
		}
		if err := candleSpend(ctx, len(rows), 0, 0); err != nil {
			return nil, out, err
		}
		if len(rows) > int(^uint(0)>>1)-offset {
			return nil, out, fmt.Errorf("candle replay offset overflow")
		}
		offset += len(rows)
		candles = append(candles, rows...)
		previous = captureHash(raw)
		if len(rows) > 0 {
			last = rows[len(rows)-1].Begin
		}
	}
	if offset != state.Rows || previous != state.Last {
		return nil, out, fmt.Errorf("candle capture totals changed")
	}
	if !moexServes(request.Interval) {
		candles = resampleMinutes(candles, request.Interval)
	}
	return candles, out, nil
}

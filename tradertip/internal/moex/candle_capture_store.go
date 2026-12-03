package moex

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"tradertip/internal/durablefile"
	"tradertip/internal/strictjson"
)

const captureEnvelopeBytes = 6 << 20

type candleReadObserverKey struct{}

// WithCandleReadObserver lets a research owner retain exact disk observations
// in its existing journal. The callback receives owned bytes and may refuse a
// read; it cannot mutate the bytes subsequently validated by the MOEX reader.
func WithCandleReadObserver(ctx context.Context, observe func(string, []byte) error) context.Context {
	return context.WithValue(ctx, candleReadObserverKey{}, observe)
}

func captureHash(raw []byte) string { sum := sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }
func captureDigest(s string) bool {
	raw, err := hex.DecodeString(s)
	return err == nil && len(raw) == 32 && hex.EncodeToString(raw) == s
}

type capturePage struct {
	Schema, Request, Previous   string
	Sequence, Start, RowsBefore int
	LastBefore                  time.Time
	ObservedAt                  time.Time
	Response                    []byte // exact received bytes, not re-encoded JSON or rounded OHLCV
}

type captureHead struct {
	Schema, Request, Last string
	Pages, Rows           int
	Complete              bool
}

func captureSafeDirectory(path string) error {
	path, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	for {
		st, err := os.Lstat(path)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if err == nil && !st.IsDir() {
			return fmt.Errorf("candle capture directory contains a link or non-directory")
		}
		if filepath.Dir(path) == path {
			return nil
		}
		path = filepath.Dir(path)
	}
}

func captureRead(ctx context.Context, path string, maximum int64, charge bool) ([]byte, error) {
	if err := candleSpend(ctx, 0, 0, 0); err != nil {
		return nil, err
	}
	if err := captureSafeDirectory(filepath.Dir(path)); err != nil {
		return nil, err
	}
	st, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() > maximum {
		return nil, fmt.Errorf("candle capture file type/size invalid")
	}
	if charge {
		if err := candleSpend(ctx, 0, 1, st.Size()); err != nil {
			return nil, err
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(st, opened) {
		return nil, fmt.Errorf("candle capture file changed on open")
	}
	raw, err := io.ReadAll(io.LimitReader(f, maximum+1))
	if err != nil {
		return nil, err
	}
	end, e := f.Stat()
	named, n := os.Lstat(path)
	if e != nil || n != nil || !os.SameFile(st, named) || !os.SameFile(st, end) || !end.ModTime().Equal(st.ModTime()) || end.Size() != st.Size() || int64(len(raw)) != st.Size() {
		return nil, fmt.Errorf("candle capture file changed during read")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if observe, ok := ctx.Value(candleReadObserverKey{}).(func(string, []byte) error); ok && observe != nil {
		if err := observe(path, append([]byte(nil), raw...)); err != nil {
			return nil, err
		}
	}
	return raw, nil
}

func captureDecode(raw []byte, target any) error {
	if err := strictjson.Check(raw); err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(target)
}

func captureWrite(ctx context.Context, path string, raw []byte, immutable bool) error {
	if err := candleSpend(ctx, 0, 0, 0); err != nil {
		return err
	}
	if len(raw) > captureEnvelopeBytes {
		return ErrCandleBudget
	}
	if err := captureSafeDirectory(filepath.Dir(path)); err != nil {
		return err
	}
	prior, err := captureRead(ctx, path, captureEnvelopeBytes, false)
	if err == nil && immutable {
		if !bytes.Equal(prior, raw) {
			return fmt.Errorf("immutable candle capture already differs")
		}
		return nil
	}
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return durablefile.Write(path, raw, 0600)
}

func capturePagePath(root string, sequence int) string {
	return filepath.Join(root, "pages", fmt.Sprintf("%012d.json", sequence))
}

func captureDecodePage(raw []byte, request CandleCaptureRequest, id string) (capturePage, []Candle, error) {
	var entry capturePage
	if captureDecode(raw, &entry) != nil || entry.Schema != "moex-candle-page-v1" || entry.Request != id || entry.Sequence < 1 || entry.Start < 0 || entry.RowsBefore != entry.Start || entry.ObservedAt.IsZero() || entry.ObservedAt.After(time.Now()) || entry.Sequence == 1 && (entry.Previous != "" || entry.Start != 0 || !entry.LastBefore.IsZero()) || entry.Sequence > 1 && (!captureDigest(entry.Previous) || entry.LastBefore.IsZero()) {
		return entry, nil, fmt.Errorf("invalid candle capture page binding")
	}
	page, err := decodeCandlePage(entry.Response)
	if err != nil {
		return entry, nil, err
	}
	rows, err := captureRows(request, page, entry.LastBefore)
	return entry, rows, err
}

func captureRows(request CandleCaptureRequest, page candlePage, last time.Time) ([]Candle, error) {
	firstDay, _ := time.ParseInLocation("2006-01-02", request.From.In(moscowLoc).Format("2006-01-02"), moscowLoc)
	end, _ := time.ParseInLocation("2006-01-02", request.Through.In(moscowLoc).Format("2006-01-02"), moscowLoc)
	end = end.AddDate(0, 0, 1)
	idx := candleColumnIndices(page.columns)
	rows := make([]Candle, 0, len(page.data))
	for _, values := range page.data {
		row, err := decodeCandleRow(values, idx)
		if err != nil {
			return nil, err
		}
		if row.Begin.Before(firstDay) || !row.Begin.Before(end) || !last.IsZero() && !row.Begin.After(last) {
			return nil, fmt.Errorf("candle capture time outside dates or not advancing")
		}
		last = row.Begin
		rows = append(rows, row)
	}
	return rows, nil
}

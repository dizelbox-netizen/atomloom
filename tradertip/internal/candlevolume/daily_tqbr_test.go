package candlevolume

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"tradertip/internal/moex"
)

type lotDayHTTP func(*http.Request) (*http.Response, error)

func (f lotDayHTTP) Do(req *http.Request) (*http.Response, error) { return f(req) }

func zippedLotDay(t *testing.T, date time.Time, lot int) []byte {
	t.Helper()
	day := date.Format(time.DateOnly)
	row := []any{day, "Режим торгов «Режим основных торгов T+»", "RUB", "A", "RU000A000AAA", lot, 0.01,
		date.Add(15 * time.Minute).Format("2006-01-02 15:04:05")}
	table := map[string]any{
		"columns": []string{"tradedate", "trading_mode_name", "currency", "secid", "isin", "lot_size", "tick_size", "systime"},
		"data":    [][]any{row},
	}
	var data bytes.Buffer
	archive := zip.NewWriter(&data)
	member, err := archive.Create("stock_dra_trade_params_" + day + ".json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.NewEncoder(member).Encode(map[string]any{"dra_trade_params": table}); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func lotDayResponse(raw []byte, date time.Time) *http.Response {
	code := http.StatusOK
	if raw == nil {
		code = http.StatusNotFound
	}
	return &http.Response{StatusCode: code, Body: io.NopCloser(bytes.NewReader(raw)),
		Header: http.Header{"Last-Modified": {date.Add(20 * time.Minute).UTC().Format(http.TimeFormat)}}}
}

func TestPrepareDailyTQBRWarmsMetadataWithoutBrokerReads(t *testing.T) {
	ctx := context.Background()
	day := lotCalendarDate(at)
	previous := day.AddDate(0, 0, -1)
	archive := zippedLotDay(t, day, 10)
	requests, writes := 0, 0
	published := false
	client := lotDayHTTP(func(req *http.Request) (*http.Response, error) {
		requests++
		if req.URL.Path != "/iss/downloads/statistics/engines/stock/dra_trade_params/stock_dra_trade_params_"+day.Format(time.DateOnly)+".json.zip" || !published {
			return lotDayResponse(nil, previous), nil
		}
		return lotDayResponse(archive, day), nil
	})
	feed := &fixtureSource{bars: bars()[:1]}
	source, err := NewDailyTQBRSandbox(feed, strings.Repeat("c", 64), t.TempDir(), client, func(_ context.Context, raw []byte) (string, error) {
		writes++
		return hash(raw), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	through := at.Add(5 * time.Minute)
	if err := source.PrepareMetadata(ctx, previous, through); err == nil {
		t.Fatal("an unpublished file was reported ready")
	}
	if requests != 2 || feed.calls.Load() != 0 || writes != 0 {
		t.Fatal("prefetch performed market reads or wrote receipts", requests, feed.calls.Load(), writes)
	}
	published = true
	source.dates[day] = cachedLotDate{}
	if err := source.PrepareMetadata(ctx, previous, through); err != nil {
		t.Fatal(err)
	}
	if requests != 3 || feed.calls.Load() != 0 || writes != 0 {
		t.Fatal("prefetch retried an unrelated date or performed broker work", requests, feed.calls.Load(), writes)
	}
	batch, err := source.ReadBatch(ctx, "A", 5, previous, through)
	if err != nil || len(batch.Candles) != 1 || batch.Candles[0].Volume != 50 ||
		requests != 3 || feed.calls.Load() != 1 || writes != 1 {
		t.Fatal("first candle read did not reuse the prepared lot", batch, err, requests, feed.calls.Load(), writes)
	}
	minute, err := source.ReadBatch(ctx, "A", 1, at, at.Add(time.Minute))
	if err != nil || len(minute.Candles) != 1 || minute.Candles[0].Volume != 50 ||
		minute.Candles[0].VolumeUnit != moex.VolumeShares || minute.ReceiptID == batch.ReceiptID ||
		requests != 3 || feed.calls.Load() != 2 || writes != 2 {
		t.Fatal("M1 did not use the dated lot and its own receipt", minute, err, requests, feed.calls.Load(), writes)
	}
}

func TestSandboxVolumeDailyTQBRRecoversAtRolloverAndRestart(t *testing.T) {
	ctx := context.Background()
	first := lotCalendarDate(at)
	next := first.AddDate(0, 0, 1)
	weekend := first.AddDate(0, 0, -1)
	day1, day2 := zippedLotDay(t, first, 10), zippedLotDay(t, next, 100)
	ready := false
	requests := make(map[string]int)
	client := lotDayHTTP(func(req *http.Request) (*http.Response, error) {
		day := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(req.URL.Path), "stock_dra_trade_params_"), ".json.zip")
		requests[day]++
		switch day {
		case first.Format(time.DateOnly):
			return lotDayResponse(day1, first), nil
		case next.Format(time.DateOnly):
			if ready {
				return lotDayResponse(day2, next), nil
			}
		}
		return lotDayResponse(nil, weekend), nil
	})
	bar := bars()[0]
	source := &fixtureSource{bars: []moex.Candle{bar}}
	root := t.TempDir()
	limits := storeLimits()
	lotDirectory := filepath.Join(root, "lot-days")
	journal := filepath.Join(root, "observations")
	store, err := OpenStore(ctx, journal, limits)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	makeSource := func(client lotDayHTTP) *DailyTQBRSandbox {
		t.Helper()
		v, err := NewDailyTQBRSandbox(source, strings.Repeat("c", 64), lotDirectory, client, store.Record)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	v := makeSource(client)
	var readers sync.WaitGroup
	for i := 0; i < 12; i++ {
		readers.Add(1)
		go func() {
			defer readers.Done()
			batch, err := v.ReadBatch(ctx, "A", 5, weekend, at.Add(5*time.Minute))
			if err != nil || len(batch.Candles) != 1 || batch.Candles[0].Volume != 50 {
				t.Errorf("active day or weekend handling failed: %+v %v", batch, err)
			}
		}()
	}
	readers.Wait()
	if requests[first.Format(time.DateOnly)] != 1 || requests[weekend.Format(time.DateOnly)] != 1 {
		t.Fatal("parallel market reads repeated the same daily metadata request", requests)
	}

	bar.Begin = at.AddDate(0, 0, 1)
	source.bars = append(source.bars, bar)
	through := bar.Begin.Add(5 * time.Minute)
	for i := 0; i < 2; i++ {
		var unavailable *Error
		if batch, err := v.ReadBatch(ctx, "A", 5, weekend, through); !errors.As(err, &unavailable) ||
			unavailable.Reason != "volume_causal_lot_period_unavailable" || len(batch.Candles) != 0 {
			t.Fatal("missing next day borrowed another day's lot", batch, err)
		}
	}
	if requests[next.Format(time.DateOnly)] != 1 {
		t.Fatal("an unpublished day was queried again immediately", requests)
	}
	ready = true
	v.dates[next] = cachedLotDate{}
	batch, err := v.ReadBatch(ctx, "A", 5, weekend, through)
	if err != nil || len(batch.Candles) != 2 || batch.Candles[0].Volume != 50 || batch.Candles[1].Volume != 500 {
		t.Fatal("new date did not switch the valid lot", batch, err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = OpenStore(ctx, journal, limits)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := store.Read(ctx, batch.ReceiptID)
	var receipt Receipt
	if err != nil || json.Unmarshal(raw, &receipt) != nil || len(receipt.Metadata) != 2 ||
		receipt.Normalization == nil || receipt.Normalization.ConvertedRows != 2 ||
		len(receipt.Normalization.Segments) != 2 || receipt.Normalization.Segments[1].Lot != 100 {
		t.Fatal("receipt lost the daily lot history after restart", err)
	}
	restarted := makeSource(lotDayHTTP(func(req *http.Request) (*http.Response, error) {
		return lotDayResponse(nil, weekend), nil
	}))
	after, err := restarted.ReadBatch(ctx, "A", 15, weekend, bar.Begin.Add(15*time.Minute))
	if err != nil || len(after.Candles) != 2 || after.Candles[1].Volume != 500 || after.PolicyID != batch.PolicyID {
		t.Fatal("restart did not reuse the same dated snapshots", after, err)
	}

	oldDay, err := os.ReadFile(filepath.Join(lotDirectory, first.Format(time.DateOnly)+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lotDirectory, next.Format(time.DateOnly)+".json"), oldDay, 0600); err != nil {
		t.Fatal(err)
	}
	repaired, err := makeSource(client).ReadBatch(ctx, "A", 5, weekend, through)
	if err != nil || len(repaired.Candles) != 2 || repaired.Candles[1].Volume != 500 ||
		requests[next.Format(time.DateOnly)] != 3 {
		t.Fatal("wrong cached date was not recovered from the official source", repaired, err, requests)
	}
	if retained, err := store.Read(ctx, batch.ReceiptID); err != nil || !bytes.Equal(raw, retained) {
		t.Fatal("cache repair changed the earlier receipt", err)
	}
}

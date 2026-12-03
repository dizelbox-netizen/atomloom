package ai2

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/rawdata"
)

// ISSHistoryCapture binds an offline replay to an already recorded endpoint
// and snapshot. Both the request and committed pages are checked on replay.
type ISSHistoryCapture struct {
	Root    string
	Request moex.CandleCaptureRequest
	Limits  moex.CandleLimits
	Receipt moex.CandleCapture
}

type ISSHistoryArchive struct {
	ISSHistoryResult
	RefusedDays map[string]string
}

// ReplayISSHistory publishes only days with matching minute and daily records.
// Absence in both captures leaves an empty day. Missing or inconsistent
// observations are reported per day. A bad capture invalidates the whole replay.
func ReplayISSHistory(ctx context.Context, csvDir string, from, through time.Time, minute, day ISSHistoryCapture) (ISSHistoryArchive, error) {
	ticker := minute.Request.Ticker
	out := ISSHistoryArchive{ISSHistoryResult: ISSHistoryResult{Ticker: ticker}, RefusedDays: map[string]string{}}
	if err := validateISSHistoryWindow(from, through, time.Now()); err != nil {
		return out, err
	}
	if csvDir == "" || !rawdata.ValidTicker(ticker) || ticker == "." || ticker == ".." || ticker != day.Request.Ticker ||
		minute.Request.Interval != 1 || day.Request.Interval != 1440 {
		return out, fmt.Errorf("minute and daily ISS captures for the same ticker are required")
	}
	load := func(source ISSHistoryCapture) ([]moex.Candle, error) {
		if !source.Receipt.Complete || source.Receipt.SnapshotID == "" ||
			issHistoryDay(source.Request.From).After(from) || issHistoryDay(source.Request.Through).Before(through) {
			return nil, fmt.Errorf("ISS capture receipt or requested date coverage incomplete")
		}
		rows, proof, err := moex.LoadCapturedCandles(ctx, source.Root, source.Request, source.Limits)
		if err != nil {
			return nil, err
		}
		if proof != source.Receipt || len(rows) != proof.Rows {
			return nil, fmt.Errorf("ISS capture snapshot differs from archived receipt")
		}
		return rows, nil
	}
	minutes, err := load(minute)
	if err != nil {
		return out, fmt.Errorf("minute replay: %w", err)
	}
	daily, err := load(day)
	if err != nil {
		return out, fmt.Errorf("daily replay: %w", err)
	}
	out.MinuteSnapshot, out.DailySnapshot = minute.Receipt.SnapshotID, day.Receipt.SnapshotID
	bars, count, refused := reconcileCapturedISSDays(minutes, daily, from, through)
	out.Days, out.Bars, out.RefusedDays = count, len(bars), refused
	if err := ctx.Err(); err != nil || len(bars) == 0 {
		return out, err
	}
	out.CSVSHA256, err = publishISSHistoryCSV(filepath.Join(csvDir, ticker+".csv"), bars, from, through)
	return out, err
}

func reconcileCapturedISSDays(minutes, daily []moex.Candle, from, through time.Time) ([]moex.Candle, int, map[string]string) {
	seek := func(rows []moex.Candle, at time.Time) int {
		return sort.Search(len(rows), func(i int) bool { return !rows[i].Begin.Before(at) })
	}
	minutes, daily = minutes[seek(minutes, from):], daily[seek(daily, from):]
	var bars []moex.Candle
	count := 0
	refused := map[string]string{}
	for date := from; !date.After(through); date = date.AddDate(0, 0, 1) {
		end := date.AddDate(0, 0, 1)
		mi, di := seek(minutes, end), seek(daily, end)
		if mi > 0 || di > 0 {
			verified, err := reconcileISSDays(minutes[:mi], daily[:di], date, date)
			if err != nil {
				refused[date.Format(time.DateOnly)] = err.Error()
			} else {
				count++
				bars = append(bars, verified...)
			}
		}
		minutes, daily = minutes[mi:], daily[di:]
	}
	return bars, count, refused
}

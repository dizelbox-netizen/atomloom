package ai2

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/rawdata"
	"tradertip/internal/researchstore"
)

const ISSHistoryCSVDir = "csv-iss-reconciled"
const ISSHistoryM15Prelude = "# tradertip-iss-daily-reconciled-m15-v1 sha256="

var issHistoryZone = time.FixedZone("MSK", 3*60*60)

type ISSHistoryResult struct {
	Ticker, MinuteSnapshot, DailySnapshot, CSVSHA256 string
	Days, Bars                                       int
}

// ExportISSHistory captures the complete minute and daily ISS responses for a
// closed date range, then checks the daily OHLC and share count before publishing.
func ExportISSHistory(ctx context.Context, client *moex.Client, captureDir, csvDir, ticker string, from, through time.Time) (ISSHistoryResult, error) {
	result := ISSHistoryResult{Ticker: ticker}
	if client == nil || captureDir == "" || csvDir == "" {
		return result, fmt.Errorf("ISS client, capture and output directories required")
	}
	if !rawdata.ValidTicker(ticker) || ticker == "." || ticker == ".." {
		return result, fmt.Errorf("invalid ISS ticker")
	}
	if err := validateISSHistoryWindow(from, through, time.Now()); err != nil {
		return result, err
	}
	requestKey, err := json.Marshal(struct {
		Schema, Ticker string
		From, Through  time.Time
	}{"ai2-iss-daily-history-v1", ticker, from, through})
	if err != nil {
		return result, err
	}
	// Bound each acquisition independently. The capture format resumes only the
	// same request and checks the committed terminal page again before replay.
	days := 1 + int(through.Sub(from)/(24*time.Hour))
	limits := moex.CandleLimits{MaxRows: days * 1440, MaxBytes: 96 << 20, MaxRequests: 512}
	request := moex.CandleCaptureRequest{Binding: researchstore.Hash(requestKey), Ticker: ticker, From: from, Through: through}
	load := func(interval int, name string) ([]moex.Candle, string, error) {
		request.Interval = interval
		folder := filepath.Join(captureDir, request.Binding, name)
		capture, err := client.CaptureCandles(ctx, folder, request, limits)
		if err != nil {
			return nil, "", err
		}
		bars, replay, err := moex.LoadCapturedCandles(ctx, folder, request, limits)
		if err == nil && (!replay.Complete || replay.SnapshotID != capture.SnapshotID) {
			err = fmt.Errorf("ISS capture changed before replay")
		}
		return bars, replay.SnapshotID, err
	}
	minutes, minuteID, err := load(1, "minutes")
	if err != nil {
		return result, fmt.Errorf("minute history: %w", err)
	}
	result.MinuteSnapshot = minuteID
	daily, dailyID, err := load(1440, "daily")
	if err != nil {
		return result, fmt.Errorf("daily history: %w", err)
	}
	result.DailySnapshot = dailyID
	bars, err := reconcileISSDays(minutes, daily, from, through)
	if err != nil || len(bars) == 0 {
		return result, err
	}
	result.Days, result.Bars = len(daily), len(bars)
	if err := ctx.Err(); err != nil {
		return result, err
	}
	path := filepath.Join(csvDir, ticker+".csv")
	result.CSVSHA256, err = publishISSHistoryCSV(path, bars, from, through)
	return result, err
}

func issHistoryDay(at time.Time) time.Time {
	local := at.In(issHistoryZone)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, issHistoryZone)
}

func validateISSHistoryWindow(from, through, now time.Time) error {
	if from.IsZero() || !from.Equal(issHistoryDay(from)) || !through.Equal(issHistoryDay(through)) ||
		through.Before(from) || !through.Before(issHistoryDay(now)) || !through.Before(from.AddDate(0, 0, 60)) {
		return fmt.Errorf("ISS history requires up to 60 completed Moscow calendar dates")
	}
	return nil
}

func reconcileISSDays(minutes, daily []moex.Candle, from, through time.Time) ([]moex.Candle, error) {
	until := through.AddDate(0, 0, 1)
	var previous time.Time
	for _, m := range minutes {
		if err := csvBarIssue(m, previous); err != nil || m.Begin.Before(from) || !m.Begin.Before(until) {
			return nil, fmt.Errorf("minute candle invalid at %s: %v", m.Begin, err)
		}
		previous = m.Begin
	}
	previous = time.Time{}
	var out []moex.Candle
	for _, day := range daily {
		if err := csvBarIssue(day, previous); err != nil || !day.Begin.Equal(issHistoryDay(day.Begin)) || day.Begin.Before(from) || day.Begin.After(through) {
			return nil, fmt.Errorf("daily candle invalid at %s: %v", day.Begin, err)
		}
		previous = day.Begin
		if len(minutes) == 0 || minutes[0].Begin.Before(day.Begin) || !minutes[0].Begin.Before(day.Begin.AddDate(0, 0, 1)) {
			return nil, fmt.Errorf("minute and daily date coverage differs at %s", day.Begin)
		}
		end := day.Begin.AddDate(0, 0, 1)
		count := 1
		total := minutes[0]
		for count < len(minutes) && minutes[count].Begin.Before(end) {
			m := minutes[count]
			total.Close = m.Close
			total.High = max(total.High, m.High)
			total.Low = min(total.Low, m.Low)
			total.AddVolume(m)
			count++
		}
		if total.Open != day.Open || total.Close != day.Close || total.High != day.High || total.Low != day.Low ||
			total.VolumeUnit != moex.VolumeShares || total.Volume != day.Volume {
			return nil, fmt.Errorf("minute and daily OHLC or share volume differs at %s", day.Begin)
		}
		out = append(out, Resample(minutes[:count], 15)...)
		minutes = minutes[count:]
	}
	if len(minutes) != 0 {
		return nil, fmt.Errorf("daily candle missing for minute history starting at %s", minutes[0].Begin)
	}
	return out, nil
}

func publishISSHistoryCSV(path string, bars []moex.Candle, from, through time.Time) (string, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	unlock, err := csvExportLock(dir)
	if err != nil {
		return "", err
	}
	defer unlock()
	raw, err := researchstore.ReadFile(path, CSVMaxBytes)
	if err == nil {
		loaded, readErr := DecodeCSV(raw)
		if readErr != nil || !bytes.HasPrefix(raw, []byte(ISSHistoryM15Prelude)) {
			return "", fmt.Errorf("existing CSV is not a verified ISS history export")
		}
		bars, err = mergeISSHistory(loaded, bars, from, through)
		if err != nil {
			return "", err
		}
		if len(loaded) == len(bars) {
			return researchstore.Hash(raw), nil
		}
	} else if !os.IsNotExist(err) {
		return "", err
	}
	if err := writeCSVWithPrelude(path, bars, ISSHistoryM15Prelude); err != nil {
		return "", err
	}
	raw, err = researchstore.ReadFile(path, CSVMaxBytes)
	if err != nil {
		return "", err
	}
	return researchstore.Hash(raw), nil
}

// The new range covers whole Moscow days. Compare all bars on every day
// already present in that range before adding anything to the published file.
func mergeISSHistory(old, bars []moex.Candle, from, through time.Time) ([]moex.Candle, error) {
	until := through.AddDate(0, 0, 1)
	start := sort.Search(len(old), func(i int) bool { return !old[i].Begin.Before(from) })
	end := sort.Search(len(old), func(i int) bool { return !old[i].Begin.Before(until) })
	checked := old[start:end]
	if len(checked) > 0 {
		days := make(map[time.Time]bool)
		for _, previous := range checked {
			days[issHistoryDay(previous.Begin)] = true
		}
		common := make([]moex.Candle, 0, len(checked))
		for _, next := range bars {
			if days[issHistoryDay(next.Begin)] {
				common = append(common, next)
			}
		}
		if len(checked) != len(common) || !sameTail(checked, common) {
			return nil, fmt.Errorf("ISS history differs on a previously published date")
		}
	}
	return mergeCompleteM15(old, bars), nil
}

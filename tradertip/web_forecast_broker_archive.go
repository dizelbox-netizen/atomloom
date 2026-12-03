package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"tradertip/internal/durablefile"
	"tradertip/internal/moex"
	"tradertip/internal/researchstore"
)

const brokerChartArchiveDays = 7
const brokerChartArchiveMaxBytes = 128 << 10

type brokerChartArchive struct {
	Version int           `json:"version"`
	Ticker  string        `json:"ticker"`
	Day     string        `json:"day"`
	Bars    []moex.Candle `json:"bars"`
}

func (d *dashboard) brokerChartArchivePath(ticker string, day, now time.Time) string {
	if d.snapPath == "" || len(ticker) > 32 || !behaviorTickerPattern.MatchString(ticker) {
		return ""
	}
	today := behaviorMidnight(now)
	if day.Before(today.AddDate(0, 0, 1-brokerChartArchiveDays)) || day.After(today) {
		return ""
	}
	// One file per ticker and slot. The bound date in the file prevents
	// a reused slot from supplying an earlier session's observations.
	slot := day.Unix() / int64((24*time.Hour)/time.Second) % brokerChartArchiveDays
	return filepath.Join(filepath.Dir(d.snapPath), "broker-chart-m5", ticker+"-"+strconv.FormatInt(slot, 10)+".json")
}

func validBrokerChartArchiveBars(bars []moex.Candle, day, through time.Time) bool {
	const step = brokerChartMinutes * time.Minute
	if len(bars) == 0 || len(bars) > int(24*time.Hour/step) {
		return false
	}
	var previous time.Time
	for _, c := range bars {
		if !c.Begin.After(previous) || c.Begin.Before(day) || !c.Begin.Equal(c.Begin.Truncate(step)) ||
			c.Begin.Add(step).After(through) || c.Volume < 0 || c.VolumeUnit != moex.VolumeLots ||
			!(c.Low > 0 && c.Low <= c.Open && c.Open <= c.High && c.Low <= c.Close && c.Close <= c.High) ||
			math.IsInf(c.High, 0) {
			return false
		}
		previous = c.Begin
	}
	return true
}

func readBrokerChartArchive(path, ticker string, day, through time.Time) []moex.Candle {
	raw, err := researchstore.ReadFile(path, brokerChartArchiveMaxBytes)
	if err != nil {
		return nil
	}
	var stored brokerChartArchive
	if err := decisionStrictJSON(raw, &stored); err != nil || stored.Version != 1 || stored.Ticker != ticker ||
		stored.Day != day.Format(time.DateOnly) || !validBrokerChartArchiveBars(stored.Bars, day, through) {
		return nil
	}
	return stored.Bars
}

func saveBrokerChartArchive(path, ticker string, day, through time.Time, bars []moex.Candle) {
	if !validBrokerChartArchiveBars(bars, day, through) {
		return
	}
	raw, err := json.Marshal(brokerChartArchive{Version: 1, Ticker: ticker, Day: day.Format(time.DateOnly), Bars: bars})
	if err != nil || len(raw) > brokerChartArchiveMaxBytes {
		return
	}
	previous, err := researchstore.ReadFile(path, brokerChartArchiveMaxBytes)
	if err != nil && !errors.Is(err, os.ErrNotExist) || bytes.Equal(previous, raw) {
		return
	}
	if err := durablefile.Write(path, raw, 0600); err != nil {
		log.Printf("[forecast-chart] сохранение свечей %s за %s: %v", ticker, day.Format(time.DateOnly), err)
	}
}

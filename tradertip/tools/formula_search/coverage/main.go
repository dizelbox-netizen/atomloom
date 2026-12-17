// Command coverage checks locally pinned minutes against the archived MOEX day.
// It never modifies source candles, the trading database or the active roster.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"tradertip/internal/labhistory"
	"tradertip/internal/moex"
	"tradertip/internal/rawdata"
)

const defaultReference = "ec5301d37642f8ec0af509a2bff41d61e911f67a77c94f48974c2fe12bbb55e8"

type evidence struct {
	DailySHA256 string
	Verified    map[string]map[string]string
	Missing     map[string]map[string]string
}

func main() {
	var reference string
	flag.StringVar(&reference, "daily", defaultReference, "SHA256 of a pinned daily MOEX archive")
	flag.Parse()
	if !labhistory.ValidDailyPin(reference) || flag.NArg() == 0 {
		panic("a valid daily pin and at least one symbol are required")
	}
	root, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	archive := rawdata.ProjectMinuteArchive(root)
	daily, err := labhistory.ReadDailyArchive(filepath.Join(root, "data/archive/lab-minute-panel/terms"), reference)
	if err != nil {
		panic(err)
	}
	var dates []string
	for _, period := range []string{"early", "late"} {
		raw, err := os.ReadFile(filepath.Join(root, "research/2026-12-12-breakout-two-periods", period+"-130.json"))
		if err != nil {
			panic(err)
		}
		var cal struct {
			WarmupDays, Days                  []string
			DataKind                          string
			ExecutionAuthorized, ValidatedOOS bool
		}
		if json.Unmarshal(raw, &cal) != nil || cal.DataKind != "PREVIOUSLY_VIEWED_HISTORY" || cal.ExecutionAuthorized || cal.ValidatedOOS {
			panic("wrong research calendar")
		}
		dates = append(dates, cal.WarmupDays...)
		dates = append(dates, cal.Days...)
	}
	slices.Sort(dates)
	dates = slices.Compact(dates)
	out := evidence{reference, map[string]map[string]string{}, map[string]map[string]string{}}
	for _, ticker := range flag.Args() {
		if !rawdata.ValidTicker(ticker) {
			panic("invalid ticker")
		}
		accepted, missing := map[string]string{}, map[string]string{}
		for _, day := range dates {
			date, err := time.ParseInLocation(time.DateOnly, day, time.FixedZone("MSK", 10800))
			if err != nil {
				panic(err)
			}
			ref := daily.History(ticker, date.AddDate(0, 0, 1), 1, "")
			if len(ref) != 1 || !ref[0].Begin.Equal(date) {
				missing[day] = "daily"
				continue
			}
			ref[0].VolumeUnit = moex.VolumeShares
			dir := filepath.Join(archive, "verified", date.Format("2006/01/02"))
			files, err := filepath.Glob(filepath.Join(dir, ticker+"-*.txt*"))
			if err != nil {
				panic(err)
			}
			issue := "pin"
			for _, path := range files {
				filename := strings.TrimSuffix(filepath.Base(path), ".gz")
				if !strings.HasSuffix(filename, ".txt") {
					continue
				}
				pin := strings.TrimSuffix(strings.TrimPrefix(filename, ticker+"-"), ".txt")
				if !labhistory.ValidDailyPin(pin) {
					continue
				}
				raw, err := rawdata.ReadPinnedMinuteDay(archive, day, ticker, pin)
				if err != nil {
					issue = "read"
					continue
				}
				if _, err := rawdata.CheckReconciledDay(context.Background(), ticker, ref[0], raw); err != nil {
					issue = "ohlcv"
					continue
				}
				accepted[day] = pin
				break
			}
			if accepted[day] == "" {
				missing[day] = issue
			}
		}
		out.Verified[ticker] = accepted
		if len(missing) > 0 {
			out.Missing[ticker] = missing
		}
		fmt.Fprintln(os.Stderr, ticker, len(accepted), "/", len(dates))
	}
	if err := json.NewEncoder(os.Stdout).Encode(out); err != nil {
		panic(err)
	}
}

package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"tradertip/internal/moex"
)

func TestSimulationRawInputContract(t *testing.T) {
	for _, scenario := range []string{"ordered_control", "producer_scientific_volume", "coarse_source_interval", "unordered", "duplicate", "masked_bad_price", "numeric_suffix", "fractional_volume", "negative_volume", "masked_bad_ohlc", "subminute", "wrong_source_day"} {
		t.Run(scenario, func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			previous := time.Now().In(rawMSK).AddDate(0, 0, -1)
			day := time.Date(previous.Year(), previous.Month(), previous.Day(), 0, 0, 0, 0, rawMSK)
			at := day.Add(10 * time.Hour)
			metadata := `@raw:{"schema":"raw_ohlcv_shares_v2","intervalMinutes":1}`
			rows := [][]string{
				{at.Format(time.RFC3339), "100", "101", "99", "100", "10", metadata},
				{at.Add(time.Minute).Format(time.RFC3339), "101", "103", "100", "102", "20", metadata},
				{at.Add(4 * time.Minute).Format(time.RFC3339), "102", "105", "101", "104", "30", metadata},
			}
			wantVolume := 60
			switch scenario {
			case "producer_scientific_volume":
				// Matches encodeRawObservation's exact FormatFloat('g', -1)
				// contract. The independently known share volume is 2,000,000.
				rows[0][5] = strconv.FormatFloat(2_000_000, 'g', -1, 64)
				if rows[0][5] != "2e+06" {
					t.Fatal("scientific producer control changed", rows[0][5])
				}
				wantVolume = 2_000_050
			case "coarse_source_interval":
				rows = rows[:1]
				rows[0][6] = `@raw:{"schema":"raw_ohlcv_shares_v2","intervalMinutes":10}`
			case "unordered":
				rows = [][]string{rows[2], rows[0], rows[1]}
			case "duplicate":
				rows = append(rows, append([]string(nil), rows[1]...))
			case "masked_bad_price":
				rows[0][4] = "invalid"
			case "numeric_suffix":
				rows[0][1] = "100junk"
			case "fractional_volume":
				rows[0][5] = "10.5"
			case "negative_volume":
				rows[0][5] = "-10"
			case "masked_bad_ohlc":
				rows[0][2] = "98"
			case "subminute":
				rows[0][0] = at.Add(30 * time.Second).Format(time.RFC3339)
			case "wrong_source_day":
				rows[0][0] = at.AddDate(0, 0, 1).Format(time.RFC3339)
			}
			var body strings.Builder
			for _, row := range rows {
				body.WriteString(strings.Join(row, "\t") + "\n")
			}
			path := filepath.Join(root, day.Format("2006/01/02"), "A.txt")
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(body.String()), 0600); err != nil {
				t.Fatal(err)
			}
			for _, reader := range []string{"simulation", "raw_source"} {
				t.Run(reader, func(t *testing.T) {
					var got []moex.Candle
					var err error
					if reader == "simulation" {
						got = simDayCandlesFrom(root, "A", 4)
					} else {
						got, err = (&rawSource{root: root}).Candles(context.Background(), "A", 5, day, day.AddDate(0, 0, 1))
					}
					positive := scenario == "ordered_control" || scenario == "producer_scientific_volume" || scenario == "unordered"
					if !positive {
						if len(got) != 0 || reader == "raw_source" && err == nil {
							t.Fatal("invalid raw input silently became candles", got, err)
						}
						return
					}
					if err != nil || len(got) != 1 {
						t.Fatal("valid raw hand-control rejected", got, err)
					}
					candle := got[0]
					if !candle.Begin.Equal(at) || candle.Open != 100 || candle.High != 105 || candle.Low != 99 || candle.Close != 104 || candle.Volume != wantVolume {
						t.Fatal("raw numeric control changed", candle, "wanted volume", wantVolume)
					}
				})
			}
		})
	}
}

func TestSimulationRawTemporalAndFailureContract(t *testing.T) {
	for _, scenario := range []string{"msk_two_hour_clock", "partial_tail", "unreadable_later_day", "aggregate_volume_overflow", "cancelled"} {
		t.Run(scenario, func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			day := time.Date(2024, 2, 5, 0, 0, 0, 0, rawMSK)
			at := day.Add(10 * time.Hour)
			metadata := `@raw:{"schema":"raw_ohlcv_shares_v2","intervalMinutes":1}`
			interval, volume := 5, "10"
			if scenario == "msk_two_hour_clock" {
				interval = 120
				metadata = `@raw:{"schema":"raw_ohlcv_shares_v2","intervalMinutes":120}`
			}
			if scenario == "aggregate_volume_overflow" {
				volume = strconv.Itoa(int(^uint(0)>>1)/2 + 1)
			}
			body := at.Format(time.RFC3339) + "\t100\t101\t99\t100\t" + volume + "\t" + metadata + "\n"
			if scenario == "aggregate_volume_overflow" {
				body += at.Add(time.Minute).Format(time.RFC3339) + "\t100\t101\t99\t100\t" + volume + "\t" + metadata + "\n"
			}
			if scenario == "partial_tail" {
				body = strings.TrimSuffix(body, "\n")
			}
			path := filepath.Join(root, day.Format("2006/01/02"), "A.txt")
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
			if scenario == "unreadable_later_day" {
				// A directory in place of the next file is a deterministic I/O
				// fault even on hosts where chmod permission tests are unreliable.
				if err := os.MkdirAll(filepath.Join(root, day.AddDate(0, 0, 1).Format("2006/01/02"), "A.txt"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if scenario == "cancelled" {
				cancel()
			}
			got, err := (&rawSource{root: root}).Candles(ctx, "A", interval, day, day.AddDate(0, 0, 2))
			if scenario == "msk_two_hour_clock" {
				if err != nil || len(got) != 1 || !got[0].Begin.Equal(at) || got[0].Volume != 10 {
					t.Fatal("source-aligned MSK bar was shifted", got, err)
				}
				return
			}
			if len(got) != 0 || err == nil {
				t.Fatal("uncertain/overflowed prefix was admitted", got, err)
			}
			if scenario == "cancelled" && !errors.Is(err, context.Canceled) {
				t.Fatal("cancellation identity was lost", err)
			}
		})
	}
}

func TestSimulationRawSupportedIntervals(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	day := time.Date(2024, 2, 5, 0, 0, 0, 0, rawMSK)
	at := day.Add(10 * time.Hour)
	body := at.Format(time.RFC3339) + "\t100\t101\t99\t100\t10\t@raw:{\"schema\":\"raw_ohlcv_shares_v2\",\"intervalMinutes\":1}\n" +
		at.Add(time.Minute).Format(time.RFC3339) + "\t101\t105\t100\t104\t20\t@raw:{\"schema\":\"raw_ohlcv_shares_v2\",\"intervalMinutes\":1}\n"
	path := filepath.Join(root, day.Format("2006/01/02"), "A.txt")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	for _, minutes := range []int{5, 10, 60, 1440} {
		t.Run(strconv.Itoa(minutes), func(t *testing.T) {
			bars, err := (&rawSource{root: root}).Candles(context.Background(), "A", minutes, day, day.AddDate(0, 0, 1))
			want := at
			if minutes == 1440 {
				want = day
			}
			if err != nil || len(bars) != 1 || !bars[0].Begin.Equal(want) || bars[0].Open != 100 || bars[0].High != 105 || bars[0].Low != 99 || bars[0].Close != 104 || bars[0].Volume != 30 {
				t.Fatal("supported raw interval changed the hand control", minutes, bars, err)
			}
		})
	}
}

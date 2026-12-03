package main

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"time"
	"tradertip/internal/moex"
	"tradertip/internal/rawdata"
	"tradertip/internal/researchstore"
)

func simulationRawTicker(ticker string) bool                  { return rawdata.ValidTicker(ticker) }
func simulationRawVolume(text string) (int, error)            { return rawdata.ShareVolume(text) }
func simulationRawInterval(parts []string) (int, error)       { return rawdata.SourceInterval(parts) }
func simulationRawBucket(at time.Time, minutes int) time.Time { return rawdata.Bucket(at, minutes) }
func readSimulationRawDay(ctx context.Context, path, ticker string, day time.Time, target int, checksum string) ([]moex.Candle, error) {
	if ctx == nil {
		return nil, fmt.Errorf("raw context required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	raw, err := researchstore.ReadFile(path, researchstore.ObjectMaxBytes)
	if err != nil {
		return nil, err
	}
	if checksum != "" && researchstore.Hash(raw) != checksum {
		return nil, fmt.Errorf("свечи отличаются от зарегистрированных")
	}
	return rawdata.ReadDay(ctx, raw, ticker, day, target)
}
func resampleSimulationRaw(bars []moex.Candle, minutes int) ([]moex.Candle, error) {
	if minutes <= 0 || minutes > 1440 || 1440%minutes != 0 {
		return nil, fmt.Errorf("unsupported raw aggregation interval")
	}
	var out []moex.Candle
	for _, bar := range bars {
		bucket := simulationRawBucket(bar.Begin, minutes)
		if len(out) == 0 || !out[len(out)-1].Begin.Equal(bucket) {
			bar.Begin = bucket
			out = append(out, bar)
			continue
		}
		current := &out[len(out)-1]
		if current.VolumeUnit != bar.VolumeUnit {
			return nil, fmt.Errorf("raw aggregation volume units differ")
		}
		if bar.Volume > int(^uint(0)>>1)-current.Volume {
			return nil, fmt.Errorf("raw aggregation share volume overflow")
		}
		current.Close = bar.Close
		current.High = math.Max(current.High, bar.High)
		current.Low = math.Min(current.Low, bar.Low)
		current.Volume += bar.Volume
	}
	return out, nil
}

func loadSimulationCandles(ctx context.Context, root, ticker string, days int, asOf time.Time) ([]moex.Candle, error) {
	if root == "" || days <= 0 || asOf.IsZero() {
		return nil, fmt.Errorf("explicit simulation period required")
	}
	last := asOf.In(rawMSK)
	first := last.AddDate(0, 0, -days)
	from := time.Date(first.Year(), first.Month(), first.Day(), 0, 0, 0, 0, rawMSK)
	return (&rawSource{root: filepath.Clean(root)}).Candles(ctx, ticker, 5, from, last)
}

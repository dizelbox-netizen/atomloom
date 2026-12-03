// archivecheck compares one ticker's local intraday archive to daily ISS data.
// The result is for historical research. It does not change source or model files.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/rawdata"
	"tradertip/internal/researchstore"
	"tradertip/internal/strictjson"
)

var msk = time.FixedZone("MSK", 3*3600)

type dayResult struct {
	Date          string                    `json:"date"`
	Status        string                    `json:"status"`
	ArchiveSHA256 string                    `json:"archiveSHA256,omitempty"`
	Archive       *rawdata.ArchiveDayTotals `json:"archive,omitempty"`
	Issue         string                    `json:"issue,omitempty"`
}

type report struct {
	Ticker          string         `json:"ticker"`
	Scope           string         `json:"scope"`
	From            string         `json:"from"`
	Until           string         `json:"until"`
	ReferenceSHA256 string         `json:"referenceSHA256"`
	Counts          map[string]int `json:"counts"`
	Days            []dayResult    `json:"days"`
}

func digest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func loadReference(path, expected string, from, until time.Time) (map[string]moex.Candle, error) {
	if len(expected) != 64 {
		return nil, fmt.Errorf("exact reference SHA256 required")
	}
	raw, err := researchstore.ReadFile(path, 5<<20)
	if err != nil {
		return nil, err
	}
	var data []moex.Candle
	if digest(raw) != expected || strictjson.Check(raw) != nil || json.Unmarshal(raw, &data) != nil || len(data) == 0 {
		return nil, fmt.Errorf("reference identity or candle data invalid")
	}
	dates := make(map[string]moex.Candle, len(data))
	var previous time.Time
	for _, row := range data {
		at := row.Begin.In(msk)
		if at.Before(from) || !at.Before(until) || !at.Equal(rawdata.Bucket(at, 1440)) || !at.After(previous) ||
			row.VolumeUnit != moex.VolumeShares || !moex.ValidShareVolume(row.Volume) ||
			!(row.Low > 0 && row.Low <= row.Open && row.Low <= row.Close && row.High >= row.Open && row.High >= row.Close && row.High <= math.MaxFloat64) {
			return nil, fmt.Errorf("reference day order, grid, price or volume invalid")
		}
		dates[at.Format(time.DateOnly)] = row
		previous = at
	}
	return dates, nil
}

func compareDay(root, ticker string, day time.Time, expected moex.Candle, hasReference bool) (dayResult, bool) {
	r := dayResult{Date: day.Format(time.DateOnly)}
	path := filepath.Join(root, day.Format("2006/01/02"), ticker+".txt")
	raw, err := researchstore.ReadFile(path, rawdata.MaxDayBytes)
	if errors.Is(err, os.ErrNotExist) {
		r.Status = "archive_day_absent"
		return r, hasReference
	}
	if err != nil {
		r.Status, r.Issue = "archive_day_unreadable", err.Error()
		return r, true
	}
	r.ArchiveSHA256 = digest(raw)
	archive, err := rawdata.SummarizeArchiveDay(raw, day)
	if err != nil {
		r.Status, r.Issue = "archive_day_invalid", err.Error()
		return r, true
	}
	r.Archive = &archive
	if !hasReference {
		r.Status = "reference_day_absent"
		return r, true
	}
	volumeMatches := archive.StoredVolume == uint64(expected.Volume)
	priceMatches := priceEqual(archive.Open, expected.Open) && priceEqual(archive.Close, expected.Close) &&
		priceEqual(archive.High, expected.High) && priceEqual(archive.Low, expected.Low)
	switch {
	case volumeMatches && priceMatches:
		r.Status = "daily_ohlcv_matches"
	case !volumeMatches && !priceMatches:
		r.Status = "daily_price_and_volume_differ"
	case !volumeMatches:
		r.Status = "daily_volume_differs"
	default:
		r.Status = "daily_price_differs"
	}
	return r, true
}

func priceEqual(a, b float64) bool {
	// Pre-schema raw rows were written with six decimal places. Allow one
	// rounding half-unit plus a small floating-point representation allowance.
	return math.Abs(a-b) <= 5e-7+4*math.Abs(math.Nextafter(b, math.Inf(1))-b)
}

func run(ctx context.Context, args []string, out, diag io.Writer) error {
	f := flag.NewFlagSet("archivecheck", flag.ContinueOnError)
	f.SetOutput(diag)
	root := f.String("raw", "", "explicit existing raw archive root")
	ticker := f.String("ticker", "", "explicit TQBR ticker")
	from := f.String("from", "", "inclusive MSK date YYYY-MM-DD")
	until := f.String("until", "", "exclusive MSK date YYYY-MM-DD")
	ref := f.String("daily-reference", "", "captured and replayed ISS daily candles JSON")
	refID := f.String("reference-sha256", "", "expected exact reference SHA256")
	if err := f.Parse(args); err != nil {
		return err
	}
	a, e1 := time.ParseInLocation(time.DateOnly, *from, msk)
	b, e2 := time.ParseInLocation(time.DateOnly, *until, msk)
	if f.NArg() != 0 || *root == "" || !rawdata.ValidTicker(*ticker) || e1 != nil || e2 != nil || !a.Before(b) || b.Sub(a) > 12*366*24*time.Hour {
		return fmt.Errorf("archive root, ticker, and bounded increasing MSK dates required")
	}
	refRows, err := loadReference(*ref, *refID, a, b)
	if err != nil {
		return err
	}
	r := report{Ticker: *ticker, Scope: "retrospective_daily_totals", From: *from, Until: *until,
		ReferenceSHA256: *refID, Counts: map[string]int{}, Days: []dayResult{}}
	for day := a; day.Before(b); day = day.AddDate(0, 0, 1) {
		if err := ctx.Err(); err != nil {
			return err
		}
		ref, ok := refRows[day.Format(time.DateOnly)]
		if result, include := compareDay(*root, *ticker, day, ref, ok); include {
			r.Days = append(r.Days, result)
			r.Counts[result.Status]++
		}
	}
	return json.NewEncoder(out).Encode(r)
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout, os.Stderr); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

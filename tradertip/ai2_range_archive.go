package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/researchstore"
	"tradertip/internal/risk"
)

func ai2RangeDirectories(path string, limit int) ([]string, error) {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("invalid AI2 journal directory")
	}
	fd, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer fd.Close()
	entries, err := fd.ReadDir(limit + 1)
	if err != nil && err != io.EOF {
		return nil, err
	}
	if len(entries) > limit {
		return nil, fmt.Errorf("AI2 journal directory exceeds budget")
	}
	var result []string
	for _, entry := range entries {
		if entry.IsDir() {
			result = append(result, entry.Name())
		}
	}
	return result, nil
}

func latestAI2ArchivedRange(root, ticker, day string, at time.Time) (*archivedAI2Range, bool) {
	versions, err := ai2RangeDirectories(root, 256)
	if err != nil {
		return nil, false
	}
	var selected *archivedAI2Range
	ambiguous := false
	for _, version := range versions {
		if !rangeSHA256(version) {
			continue
		}
		walkAI2RangePublications(root, ticker, version, day, at, func(value archivedAI2Range) bool {
			row := value.row
			if selected == nil || row.AsOf.After(selected.row.AsOf) ||
				row.AsOf.Equal(selected.row.AsOf) && row.PublishedAt.After(selected.row.PublishedAt) {
				selected, ambiguous = &value, false
			} else if row.AsOf.Equal(selected.row.AsOf) && row.PublishedAt.Equal(selected.row.PublishedAt) && value.id != selected.id {
				ambiguous = true
			}
			return false
		})
	}
	return selected, ambiguous
}

const (
	ai2RangeCloseSchema                 = "ai2-sandbox-range-closing-receipt-v1"
	ai2RangeCorrectedSchema             = "ai2-sandbox-range-corrected-input-v1"
	ai2RangeBrokerCloseSchema           = "ai2-sandbox-range-broker-closing-receipt-v1"
	ai2RangeBrokerCorrectedSchema       = "ai2-sandbox-range-broker-corrected-input-v1"
	ai2RangeBrokerWindowCloseSchema     = "ai2-sandbox-range-broker-window-closing-receipt-v1"
	ai2RangeBrokerWindowCorrectedSchema = "ai2-sandbox-range-broker-window-corrected-input-v1"
	ai2RangeEndpointCloseSchema         = "ai2-sandbox-range-endpoint-closing-receipt-v1"
	ai2RangeSettlementDays              = 4
	ai2RangeStartupSettlementDays       = 14
)

var errAI2RangeClosingReceipt = errors.New("invalid AI2 closing receipt")

type ai2RangeClose struct {
	Begin  time.Time
	Close  float64
	Volume int
}

type ai2RangeClosingReceipt struct {
	Schema, PublicationSHA256 string
	CSVSHA256                 string `json:",omitempty"`
	VolumeReceiptID           string `json:",omitempty"`
	PreviousSHA256            string `json:",omitempty"`
	ObservedAt                time.Time
	Candles                   []ai2RangeClose
}

func (r ai2RangeClosingReceipt) corrected() bool {
	return r.Schema == ai2RangeCorrectedSchema || r.Schema == ai2RangeBrokerCorrectedSchema || r.Schema == ai2RangeBrokerWindowCorrectedSchema
}

func (r ai2RangeClosingReceipt) validSource(row ai2RangePublication) bool {
	switch r.Schema {
	case ai2RangeBrokerCloseSchema, ai2RangeBrokerCorrectedSchema:
		return r.CSVSHA256 == "" && rangeSHA256(r.VolumeReceiptID) && row.closesCalendarWindow()
	case ai2RangeBrokerWindowCloseSchema, ai2RangeBrokerWindowCorrectedSchema:
		return r.CSVSHA256 == "" && rangeSHA256(r.VolumeReceiptID) && row.hasConfirmedCalendarWindow() && !row.closesCalendarWindow()
	case ai2RangeEndpointCloseSchema:
		return row.candleCount() == 3 && row.hasConfirmedCalendarWindow() &&
			(rangeSHA256(r.CSVSHA256) && r.VolumeReceiptID == "" || r.CSVSHA256 == "" && rangeSHA256(r.VolumeReceiptID))
	default:
		return rangeSHA256(r.CSVSHA256) && r.VolumeReceiptID == ""
	}
}

func ai2RangeReceiptPath(root string, value archivedAI2Range) string {
	row := value.row
	return filepath.Join(root, "outcomes", row.CandidateSHA256, row.AsOf.In(risk.MSK).Format(time.DateOnly), row.Ticker, value.name)
}

func readAI2RangeClosingReceipt(root string, value archivedAI2Range, now time.Time) (ai2RangeClosingReceipt, []byte, error) {
	var receipt ai2RangeClosingReceipt
	raw, err := researchstore.ReadFile(ai2RangeReceiptPath(root, value), 64<<10)
	if err != nil {
		return receipt, nil, err
	}
	if decisionStrictJSON(raw, &receipt) != nil ||
		receipt.PublicationSHA256 != value.id || !receipt.validSource(value.row) ||
		receipt.PreviousSHA256 != "" && !rangeSHA256(receipt.PreviousSHA256) ||
		receipt.ObservedAt.Before(value.row.TargetAt) || receipt.ObservedAt.After(now) || len(receipt.Candles) == 0 {
		return receipt, nil, errAI2RangeClosingReceipt
	}
	anchorMatches := receipt.Candles[0].Close == value.row.Anchor
	switch receipt.Schema {
	case ai2RangeCloseSchema, ai2RangeBrokerCloseSchema, ai2RangeBrokerWindowCloseSchema:
		if len(receipt.Candles) != value.row.candleCount() || !anchorMatches {
			return receipt, nil, errAI2RangeClosingReceipt
		}
	case ai2RangeEndpointCloseSchema:
		if len(receipt.Candles) != 2 || !anchorMatches {
			return receipt, nil, errAI2RangeClosingReceipt
		}
	case ai2RangeCorrectedSchema, ai2RangeBrokerCorrectedSchema, ai2RangeBrokerWindowCorrectedSchema:
		if len(receipt.Candles) != 1 || anchorMatches {
			return receipt, nil, errAI2RangeClosingReceipt
		}
	default:
		return receipt, nil, errAI2RangeClosingReceipt
	}
	for i, candle := range receipt.Candles {
		begin := value.row.SourceBar.Add(time.Duration(i) * ai2RangeStep)
		if receipt.Schema == ai2RangeEndpointCloseSchema && i == 1 {
			begin = value.row.TargetAt.Add(-ai2RangeStep)
		}
		if candle.Volume <= 0 || candle.Close <= 0 || !fillNumber(candle.Close) ||
			!candle.Begin.Equal(begin) {
			return receipt, nil, errAI2RangeClosingReceipt
		}
	}
	return receipt, raw, nil
}

type ai2RangeClosingSource struct {
	CSV, BrokerReceipt string
}

func ai2RangeOutcomeEligible(root string, row ai2RangePublication, day time.Time) bool {
	eveningJournal := strings.HasSuffix(root, "-evening")
	if row.RangeMethod == ai2EveningRangeMethod {
		return eveningJournal && len(row.Ticker) <= 32 && behaviorTickerPattern.MatchString(row.Ticker)
	}
	return !eveningJournal && m5RangeEligibleTicker(row.Ticker, day)
}

func saveAI2RangeClosingReceipt(root string, value archivedAI2Range, candles [3]ai2RangeClose, complete bool, source ai2RangeClosingSource, now time.Time) (bool, error) {
	corrected := candles[0].Close > 0 && candles[0].Close != value.row.Anchor
	endpoints := !complete && ai2RangeHasEndpoints(value.row, candles)
	if !corrected && !complete && !endpoints {
		return false, nil
	}
	previous, raw, err := readAI2RangeClosingReceipt(root, value, now)
	if err != nil && !os.IsNotExist(err) {
		if errors.Is(err, errAI2RangeClosingReceipt) {
			// An ambiguous entry must not replace its evidence or block other forecasts.
			return false, nil
		}
		return false, err
	}
	next := ai2RangeClosingReceipt{Schema: ai2RangeCloseSchema, PublicationSHA256: value.id,
		CSVSHA256: source.CSV, VolumeReceiptID: source.BrokerReceipt, ObservedAt: now.UTC(), Candles: candles[:value.row.candleCount()]}
	if corrected {
		next.Schema, next.Candles = ai2RangeCorrectedSchema, candles[:1]
	}
	if source.BrokerReceipt != "" {
		if row := value.row; row.closesCalendarWindow() {
			next.Schema = ai2RangeBrokerCloseSchema
			if corrected {
				next.Schema = ai2RangeBrokerCorrectedSchema
			}
		} else {
			next.Schema = ai2RangeBrokerWindowCloseSchema
			if corrected {
				next.Schema = ai2RangeBrokerWindowCorrectedSchema
			}
		}
	}
	if endpoints && !corrected {
		next.Schema, next.Candles = ai2RangeEndpointCloseSchema, []ai2RangeClose{candles[0], candles[2]}
	}
	if !next.validSource(value.row) {
		return false, errAI2RangeClosingReceipt
	}
	if len(raw) > 0 {
		sameCandle := func(a, b ai2RangeClose) bool { return a.Close == b.Close && a.Volume == b.Volume }
		sameEndpoints := next.Schema == ai2RangeEndpointCloseSchema && len(previous.Candles) == 3 &&
			sameCandle(previous.Candles[0], next.Candles[0]) && sameCandle(previous.Candles[2], next.Candles[1])
		// Once the verified input disagrees with the publication, it stays
		// excluded even if an earlier copy of the market CSV is restored.
		if previous.corrected() || !now.After(previous.ObservedAt) || sameEndpoints ||
			slices.EqualFunc(previous.Candles, next.Candles, sameCandle) {
			return false, nil
		}
		next.PreviousSHA256 = researchstore.Hash(raw)
		path := filepath.Join(root, "outcome-history", next.PreviousSHA256+".json")
		saved, err := researchstore.ReadFile(path, 64<<10)
		if os.IsNotExist(err) {
			err = writeJSONBytes(path, raw)
		} else if err == nil && researchstore.Hash(saved) != next.PreviousSHA256 {
			err = errAI2RangeClosingReceipt
		}
		if err != nil {
			return false, err
		}
	}
	err = writeJSONAtomic(ai2RangeReceiptPath(root, value), next)
	return err == nil, err
}

// Save outcomes while the rolling M15 cache still contains their original
// dates. It polls only local files and never infers a missing close.
func settleAI2RangeArchive(ctx context.Context, root, csvDir string, now time.Time, days int) (int, error) {
	versions, err := ai2RangeDirectories(root, 256)
	if err != nil {
		return 0, err
	}
	type input struct {
		bars []moex.Candle
		sha  string
	}
	inputs := map[string]input{}
	saved := 0
	day := behaviorMidnight(now)
	for _, version := range versions {
		if !rangeSHA256(version) {
			continue
		}
		for offset := 1 - days; offset <= 0; offset++ {
			date := day.AddDate(0, 0, offset)
			key := date.Format(time.DateOnly)
			tickers, err := ai2RangeDirectories(filepath.Join(root, version, key), 512)
			if err != nil {
				return saved, err
			}
			for _, ticker := range tickers {
				if ctx.Err() != nil {
					return saved, ctx.Err()
				}
				var storeErr error
				walkAI2RangePublications(root, ticker, version, key, now, func(entry archivedAI2Range) bool {
					if !ai2RangeOutcomeEligible(root, entry.row, date) || now.Before(entry.row.TargetAt) {
						return true
					}
					data, ok := inputs[ticker]
					if !ok {
						data.bars, data.sha = readAI2RangeCandles(filepath.Join(csvDir, ticker+".csv"))
						inputs[ticker] = data
					}
					candles, complete := ai2RangeTargetCandles(data.bars, entry.row)
					changed, err := saveAI2RangeClosingReceipt(root, entry, candles, complete, ai2RangeClosingSource{CSV: data.sha}, now)
					storeErr = err
					if changed {
						saved++
					}
					return storeErr == nil
				})
				if storeErr != nil {
					return saved, storeErr
				}
			}
		}
	}
	return saved, nil
}

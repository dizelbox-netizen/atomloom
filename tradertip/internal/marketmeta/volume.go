package marketmeta

import (
	"encoding/json"
	"fmt"
	"math"
	"time"

	"tradertip/internal/moex"
)

const VolumeNormalizationSchema = "research-causal-volume-normalization-v1"

// Segments describe observed rows, not continuous exchange coverage. Metadata
// periods remain declarations; these receipts grant no trading/model authority.
type VolumeSegment struct {
	FirstRow, Rows                   int
	From, Through                    time.Time
	InputUnit                        string
	Lot                              int
	MetadataID, MetadataSourceSHA256 string
}

type VolumeNormalization struct {
	Schema, Scope, Ticker                                   string
	IntervalMinutes, Rows, ConvertedRows                    int
	InputID, OutputID                                       string
	Segments                                                []VolumeSegment
	SourceIndependentlyAttested, HistoricalValidityVerified bool
	EconomicsValidated, ExecutionAuthorized, LiveAuthorized bool
}

type VolumeNormalizationError struct {
	Row    int
	Reason string
}

func (e *VolumeNormalizationError) Error() string {
	return fmt.Sprintf("volume row %d: %s", e.Row, e.Reason)
}

func volumeBarsID(bars []moex.Candle) string { raw, _ := json.Marshal(bars); return digest(raw) }

// NormalizeVolumes never infers a historical lot from today's reference. It
// copies input, performs exact integer conversion and returns nothing usable
// after any invalid row. Coverage checks knowledge at the candle beginning.
func NormalizeVolumes(ticker string, intervalMinutes int, bars []moex.Candle, snapshots []*Snapshot) ([]moex.Candle, VolumeNormalization, error) {
	fail := func(row int, reason string) ([]moex.Candle, VolumeNormalization, error) {
		return nil, VolumeNormalization{}, &VolumeNormalizationError{Row: row, Reason: reason}
	}
	if !tickerPattern.MatchString(ticker) || intervalMinutes <= 0 || intervalMinutes > 1440 || len(bars) == 0 || len(snapshots) > 256 {
		return fail(-1, "volume_input_identity_or_period_invalid")
	}
	step := time.Duration(intervalMinutes) * time.Minute
	input := append([]moex.Candle(nil), bars...)
	output := append([]moex.Candle(nil), bars...)
	audit := VolumeNormalization{Schema: VolumeNormalizationSchema, Scope: "declared_research_conversion_only", Ticker: ticker,
		IntervalMinutes: intervalMinutes, Rows: len(bars)}
	for row, bar := range bars {
		begin := bar.Begin.UTC().Round(0)
		end := begin.Add(step)
		if bar.Begin.IsZero() || begin.Year() < 1 || begin.Year() > 9999 || end.Year() > 9999 || bar.Begin.Second() != 0 || bar.Begin.Nanosecond() != 0 ||
			row > 0 && bar.Begin.Before(bars[row-1].Begin.Add(step)) {
			return fail(row, "volume_bar_clock_invalid_or_overlapping")
		}
		for _, v := range []float64{bar.Open, bar.High, bar.Low, bar.Close} {
			if v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
				return fail(row, "volume_bar_ohlc_invalid")
			}
		}
		if bar.Low > bar.Open || bar.Low > bar.Close || bar.High < bar.Open || bar.High < bar.Close || bar.High < bar.Low || bar.Volume < 0 {
			return fail(row, "volume_bar_ohlcv_invalid")
		}
		input[row].Begin, output[row].Begin = begin, begin
		segment := VolumeSegment{FirstRow: row, Rows: 1, From: input[row].Begin, Through: end.UTC().Round(0), InputUnit: "shares", Lot: 1}
		switch bar.VolumeUnit {
		case moex.VolumeShares:
			if !moex.ValidShareVolume(bar.Volume) {
				return fail(row, "volume_share_count_not_float_exact")
			}
		case moex.VolumeLots:
			matched := 0
			var selected Info
			for _, snapshot := range snapshots {
				info, issue := snapshot.Coverage(ticker, bar.Begin, end)
				if issue == "" {
					selected, matched = info, matched+1
				}
			}
			if matched == 0 {
				return fail(row, "volume_causal_lot_period_unavailable")
			}
			if matched != 1 {
				return fail(row, "volume_lot_period_ambiguous")
			}
			if selected.Lot <= 0 || bar.Volume > int(^uint(0)>>1)/selected.Lot {
				return fail(row, "volume_integer_conversion_overflow")
			}
			shares := bar.Volume * selected.Lot
			if !moex.ValidShareVolume(shares) {
				return fail(row, "volume_share_count_not_float_exact")
			}
			output[row].Volume, output[row].VolumeUnit = shares, moex.VolumeShares
			segment.InputUnit, segment.Lot = "lots", selected.Lot
			segment.MetadataID, segment.MetadataSourceSHA256 = selected.ID, selected.SourceSHA256
			audit.ConvertedRows++
		default:
			return fail(row, "volume_source_unit_unknown")
		}
		if n := len(audit.Segments); n > 0 {
			previous := &audit.Segments[n-1]
			if previous.InputUnit == segment.InputUnit && previous.Lot == segment.Lot && previous.MetadataID == segment.MetadataID {
				previous.Rows++
				previous.Through = segment.Through
				continue
			}
		}
		audit.Segments = append(audit.Segments, segment)
	}
	audit.InputID, audit.OutputID = volumeBarsID(input), volumeBarsID(output)
	return output, audit, nil
}

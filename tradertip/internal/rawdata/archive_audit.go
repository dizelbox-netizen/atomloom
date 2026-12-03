package rawdata

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"tradertip/internal/moex"
)

// ArchiveDayTotals is a retrospective summary. A timestamp grid and the
// archived volume counts alone establish neither minute coverage nor units.
type ArchiveDayTotals struct {
	Rows         int
	First        time.Time
	Last         time.Time
	Open         float64
	High         float64
	Low          float64
	Close        float64
	StoredVolume uint64
}

// SummarizeArchiveDay reads values without interpreting old indicator columns.
// It is deliberately separate from ReadDay, the admission path for model data.
func SummarizeArchiveDay(raw []byte, day time.Time) (ArchiveDayTotals, error) {
	return scanArchiveDay(raw, day, nil)
}

// ReadArchiveMinutes returns structurally checked rows for retrospective
// research. VolumeUnit remains unknown until independently established.
func ReadArchiveMinutes(raw []byte, day time.Time) ([]moex.Candle, error) {
	var rows []moex.Candle
	if _, err := scanArchiveDay(raw, day, func(row moex.Candle) { rows = append(rows, row) }); err != nil {
		return nil, err
	}
	return rows, nil
}

func scanArchiveDay(raw []byte, day time.Time, visit func(moex.Candle)) (ArchiveDayTotals, error) {
	var out ArchiveDayTotals
	if day.IsZero() || len(raw) == 0 || len(raw) > MaxDayBytes || raw[len(raw)-1] != '\n' {
		return out, fmt.Errorf("missing or incomplete archive day")
	}
	for len(raw) > 0 {
		var line []byte
		line, raw, _ = bytes.Cut(raw, []byte{'\n'})
		if len(line) == 0 {
			continue
		}
		if out.Rows >= 1440 {
			return ArchiveDayTotals{}, fmt.Errorf("more than one minute grid per day")
		}
		row, err := readArchiveMinute(string(line))
		if err != nil {
			return ArchiveDayTotals{}, fmt.Errorf("archive row %d: %w", out.Rows+1, err)
		}
		if !Bucket(row.Begin, 1440).Equal(Bucket(day, 1440)) || !row.Begin.After(out.Last) {
			return ArchiveDayTotals{}, fmt.Errorf("archive timestamps are outside the day or out of order")
		}
		if out.Rows == 0 {
			out.First, out.Open = row.Begin, row.Open
			out.High, out.Low = row.High, row.Low
		}
		out.High = math.Max(out.High, row.High)
		out.Low = math.Min(out.Low, row.Low)
		out.Close, out.Last = row.Close, row.Begin
		out.StoredVolume += uint64(row.Volume)
		out.Rows++
		if visit != nil {
			visit(row)
		}
	}
	if out.Rows == 0 {
		return out, fmt.Errorf("archive day has no rows")
	}
	return out, nil
}

func readArchiveMinute(line string) (moex.Candle, error) {
	var row moex.Candle
	var fields [6]string
	for i := 0; i < len(fields); i++ {
		var more bool
		fields[i], line, more = strings.Cut(line, "\t")
		if !more && i < len(fields)-1 {
			return row, fmt.Errorf("archive OHLCV fields are missing")
		}
	}
	at, err := time.Parse(time.RFC3339Nano, fields[0])
	if err != nil || !at.Equal(Bucket(at, 1)) {
		return row, fmt.Errorf("archive timestamp is off the minute grid")
	}
	row.Begin = at.In(msk)
	for i, target := range []*float64{&row.Open, &row.High, &row.Low, &row.Close} {
		text := fields[i+1]
		value, err := strconv.ParseFloat(text, 64)
		if err != nil || !(value > 0 && value <= math.MaxFloat64) || !json.Valid([]byte(text)) {
			return row, fmt.Errorf("archive price is invalid")
		}
		*target = value
	}
	if row.High < math.Max(row.Open, row.Close) || row.Low > math.Min(row.Open, row.Close) || row.High < row.Low {
		return row, fmt.Errorf("archive OHLC order is invalid")
	}
	volume, err := archiveVolume(fields[5])
	if err != nil {
		return row, err
	}
	row.Volume, row.VolumeUnit = volume, moex.VolumeUnknown
	if strings.Contains(line, "@") {
		if err := checkArchiveInterval(line); err != nil {
			return row, err
		}
	}
	return row, nil
}

func archiveVolume(field string) (int, error) {
	// Older minute files used six decimal digits even for integer counts.
	// Keep a fast path for their exact integer representation.
	text := strings.TrimSuffix(field, ".000000")
	value, err := strconv.ParseUint(text, 10, 53)
	if err == nil && (len(text) == 1 || text[0] != '0') {
		return int(value), nil
	}
	return ShareVolume(field)
}

func checkArchiveInterval(rest string) error {
	found := false
	for _, field := range strings.Split(rest, "\t") {
		if !strings.HasPrefix(field, "@") {
			continue
		}
		prefix, body, ok := strings.Cut(field, ":")
		var meta struct {
			Schema          string `json:"schema"`
			IntervalMinutes int    `json:"intervalMinutes"`
		}
		if found || !ok || json.Unmarshal([]byte(body), &meta) != nil || meta.IntervalMinutes != 1 {
			return fmt.Errorf("archive minute interval conflicts with its metadata")
		}
		valid := prefix == "@raw" && (meta.Schema == RawSharesSchema || meta.Schema == "raw_ohlcv_v1") ||
			prefix == "@obs" && (meta.Schema == DenseSharesSchema || meta.Schema == "dense_observation_v2")
		if !valid {
			return fmt.Errorf("unknown archive observation metadata")
		}
		found = true
	}
	return nil
}

// Package rawdata validates declared share-volume raw observations. A schema
// declaration identifies units; it does not authenticate a historical provider.
package rawdata

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"time"
	"tradertip/internal/moex"
	"tradertip/internal/strictjson"
)

const RawSharesSchema = "raw_ohlcv_shares_v2"
const DenseSharesSchema = "dense_observation_shares_v3"
const MaxDayBytes = 64 << 20

var msk = time.FixedZone("MSK", 3*3600)

type denseMetadata struct {
	Schema          string    `json:"schema"`
	IntervalMinutes int       `json:"intervalMinutes"`
	HasPrevious     bool      `json:"hasPrevious"`
	PreviousTime    time.Time `json:"previousTime"`
	PreviousClose   float64   `json:"previousClose"`
	PreviousVolume  float64   `json:"previousVolume"`
}

func ValidTicker(ticker string) bool {
	if ticker == "" || len(ticker) > 32 {
		return false
	}
	for _, ch := range ticker {
		if ch != '_' && ch != '-' && ch != '.' && (ch < 'A' || ch > 'Z') && (ch < '0' || ch > '9') {
			return false
		}
	}
	return true
}

func ShareVolume(text string) (int, error) {
	// Exact decimal/scientific integers; never a float-to-int truncation. The
	// representation/exponent limits match the existing MOEX numeric reader.
	if len(text) > 128 || !json.Valid([]byte(text)) {
		return 0, fmt.Errorf("invalid raw share volume")
	}
	if at := strings.LastIndexAny(text, "eE"); at >= 0 {
		exponent, err := strconv.Atoi(text[at+1:])
		if err != nil || exponent < -128 || exponent > 128 {
			return 0, fmt.Errorf("raw volume exponent exceeds boundary")
		}
	}
	number, ok := new(big.Rat).SetString(text)
	if !ok || !number.IsInt() || number.Sign() < 0 || !number.Num().IsInt64() || number.Num().Int64() > int64(^uint(0)>>1) {
		return 0, fmt.Errorf("raw share volume must be an exact nonnegative representable integer")
	}
	if number.Num().Int64() > 1<<53 {
		return 0, fmt.Errorf("raw share volume exceeds exact float boundary")
	}
	return int(number.Num().Int64()), nil
}

func SourceInterval(parts []string) (int, error) {
	if len(parts) < 7 {
		return 0, fmt.Errorf("raw share-volume schema missing")
	}
	interval, found := 0, false // a unit-bearing schema and clock are mandatory
	for index, field := range parts[6:] {
		if field != strings.TrimSpace(field) && strings.HasPrefix(strings.TrimSpace(field), "@") {
			return 0, fmt.Errorf("noncanonical raw observation metadata")
		}
		if !strings.HasPrefix(field, "@") {
			continue
		}
		if found {
			return 0, fmt.Errorf("duplicate raw observation metadata")
		}
		found = true
		var metadata denseMetadata
		var raw []byte
		switch {
		case strings.HasPrefix(field, "@raw:") && index == 0 && len(parts) == 7:
			raw = []byte(strings.TrimPrefix(field, "@raw:"))
			var observation struct {
				Schema          string `json:"schema"`
				IntervalMinutes int    `json:"intervalMinutes"`
			}
			decoder := json.NewDecoder(bytes.NewReader(raw))
			decoder.DisallowUnknownFields()
			if strictjson.Check(raw) != nil || decoder.Decode(&observation) != nil || observation.Schema != RawSharesSchema || observation.IntervalMinutes <= 0 {
				return 0, fmt.Errorf("invalid raw observation metadata")
			}
			metadata.Schema, metadata.IntervalMinutes = observation.Schema, observation.IntervalMinutes
		case strings.HasPrefix(field, "@obs:") && index+6 == len(parts)-1:
			raw = []byte(strings.TrimPrefix(field, "@obs:"))
			decoder := json.NewDecoder(bytes.NewReader(raw))
			decoder.DisallowUnknownFields()
			if strictjson.Check(raw) != nil || decoder.Decode(&metadata) != nil || metadata.Schema != DenseSharesSchema {
				return 0, fmt.Errorf("invalid dense observation metadata")
			}
		default:
			return 0, fmt.Errorf("unknown or misplaced raw observation metadata")
		}
		var keys map[string]json.RawMessage
		if json.Unmarshal(raw, &keys) != nil {
			return 0, fmt.Errorf("raw metadata object required")
		}
		allowed := map[string]bool{"schema": true, "intervalMinutes": true}
		if metadata.Schema == DenseSharesSchema {
			for _, key := range []string{"hasPrevious", "previousTime", "previousClose", "previousVolume"} {
				allowed[key] = true
			}
		}
		for key := range keys {
			if !allowed[key] {
				return 0, fmt.Errorf("noncanonical raw metadata field")
			}
		}
		if _, ok := keys["schema"]; !ok {
			return 0, fmt.Errorf("raw metadata schema required")
		}
		if _, ok := keys["intervalMinutes"]; !ok {
			return 0, fmt.Errorf("raw metadata clock required")
		}
		if metadata.IntervalMinutes <= 0 || metadata.IntervalMinutes > 1440 || metadata.IntervalMinutes > 0 && 1440%metadata.IntervalMinutes != 0 {
			return 0, fmt.Errorf("unsupported raw observation interval")
		}
		if metadata.IntervalMinutes > 0 {
			interval = metadata.IntervalMinutes
		}
	}
	if !found {
		return 0, fmt.Errorf("raw share-volume provenance missing; legacy source requires explicit conversion")
	}
	return interval, nil
}

func Bucket(at time.Time, minutes int) time.Time {
	t := at.In(msk)
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, msk)
	return day.Add(time.Duration((t.Hour()*60+t.Minute())/minutes*minutes) * time.Minute)
}

// One bounded day, with no source row silently dropped into an accepted bar.
// Empty/missing files remain data gaps; malformed or uncertain files are errors.
func ReadDay(ctx context.Context, raw []byte, ticker string, day time.Time, target int) ([]moex.Candle, error) {
	if ctx == nil || !ValidTicker(ticker) || target <= 0 || target > 1440 || 1440%target != 0 {
		return nil, fmt.Errorf("invalid raw reader request")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(raw) > MaxDayBytes {
		return nil, fmt.Errorf("raw day byte budget exceeded")
	}
	if len(raw) > 0 && raw[len(raw)-1] != '\n' {
		return nil, fmt.Errorf("incomplete raw source tail")
	}
	type observation struct {
		bar      moex.Candle
		interval int
	}
	var observations []observation
	seen := make(map[int64]bool)
	expectedDay := ""
	if !day.IsZero() {
		expectedDay = day.In(msk).Format("2006-01-02")
	}
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 0, 64*1024), 1<<20)
	index := 0
	for scanner.Scan() {
		line := scanner.Text()
		index++
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if line == "" {
			continue
		}
		if len(line) > 1<<20 {
			return nil, fmt.Errorf("raw line exceeds existing scanner boundary")
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 6 {
			return nil, fmt.Errorf("raw row %d has fewer than six fields", index)
		}
		at, err := time.Parse(time.RFC3339Nano, parts[0])
		if err != nil || at.Second() != 0 || at.Nanosecond() != 0 {
			return nil, fmt.Errorf("raw row %d is not a whole-minute observation", index)
		}
		at = at.In(msk)
		if expectedDay == "" {
			expectedDay = at.Format("2006-01-02")
		}
		if at.Format("2006-01-02") != expectedDay || seen[at.Unix()] {
			return nil, fmt.Errorf("raw source day mismatch or duplicate timestamp at row %d", index)
		}
		seen[at.Unix()] = true
		interval, err := SourceInterval(parts)
		if err != nil || interval > target || target%interval != 0 || !at.Equal(Bucket(at, interval)) {
			return nil, fmt.Errorf("raw row %d has invalid or incompatible source interval", index)
		}
		bar := moex.Candle{Begin: at}
		for i, value := range []*float64{&bar.Open, &bar.High, &bar.Low, &bar.Close} {
			text := parts[i+1]
			if len(text) > 128 || !json.Valid([]byte(text)) {
				return nil, fmt.Errorf("invalid raw price at row %d", index)
			}
			number, err := strconv.ParseFloat(text, 64)
			if err != nil || math.IsNaN(number) || math.IsInf(number, 0) || number <= 0 {
				return nil, fmt.Errorf("invalid raw price at row %d", index)
			}
			*value = number
		}
		if bar.High < math.Max(bar.Open, bar.Close) || bar.Low > math.Min(bar.Open, bar.Close) || bar.High < bar.Low {
			return nil, fmt.Errorf("invalid raw OHLC bounds at row %d", index)
		}
		bar.Volume, err = ShareVolume(parts[5])
		if err != nil {
			return nil, fmt.Errorf("invalid raw volume at row %d: %w", index, err)
		}
		observations = append(observations, observation{bar: bar, interval: interval})
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("raw scanner: %w", err)
	}
	sort.Slice(observations, func(i, j int) bool { return observations[i].bar.Begin.Before(observations[j].bar.Begin) })
	out := make([]moex.Candle, 0, len(observations))
	for index, record := range observations {
		if index > 0 && record.bar.Begin.Before(observations[index-1].bar.Begin.Add(time.Duration(observations[index-1].interval)*time.Minute)) {
			return nil, fmt.Errorf("overlapping raw observation intervals")
		}
		out = append(out, record.bar)
	}
	return out, nil
}

// Package history reads explicitly identified offline market snapshots. It has
// no broker, network, configuration discovery, strategy or trading authority.
package history

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/moex"
	"tradertip/internal/strictjson"
)

const Schema = "offline-compact-minute-audit-v1"
const Session = "weekdays-1000-1800-msk"
const MaxCompressedBytes = 64 << 20
const maxExpandedBytes = 512 << 20
const maxRows = 2000000
const maxExactVolume = 1<<53 - 1

var msk = time.FixedZone("MSK", 3*3600)
var tickerPattern = regexp.MustCompile(`^[A-Z0-9_]{1,32}$`)

// Config is an explicit data declaration, not historical source attestation.
// Until is exclusive; source bars must also have closed by that boundary.
type Config struct {
	Ticker, SHA256, VolumeUnit, Session string
	From, Until                         time.Time
	TargetMinutes                       int
}

type SessionAudit struct {
	Day                    string
	First, Last            time.Time
	Observed, MissingSlots int // relative to the declared 480-minute window
}

type IncompleteBucket struct {
	Begin    time.Time
	Observed int
}

type Audit struct {
	Schema, Status, Reason                              string
	Config                                              Config
	SourceSHA256, CandlesSHA256                         string
	CompressedBytes, SourceRows                         int
	BeforeWindow, AfterWindow, OutsideSession           int
	SelectedRows, CompleteBuckets, MissingObservedSlots int
	ExpectedBuckets, MissingWholeBuckets                int
	Sessions                                            []SessionAudit
	Incomplete                                          []IncompleteBucket
	Coverage                                            aistrat.BarCoverage
	Unverified                                          []string
	EconomicsValidated, LiveAuthorized                  bool
}

type compactRow struct {
	Begin  *string         `json:"b"`
	Open   *float64        `json:"o"`
	High   *float64        `json:"h"`
	Low    *float64        `json:"l"`
	Close  *float64        `json:"c"`
	Volume json.RawMessage `json:"v"`
}

func digest(raw []byte) string { sum := sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }
func finite(v float64) bool    { return !math.IsNaN(v) && !math.IsInf(v, 0) }

// Do not round fractional or oversized source quantities through float64.
func shares(raw json.RawMessage) (int64, bool) {
	if len(raw) == 0 || len(raw) > 64 || raw[0] == '"' {
		return 0, false
	}
	s := string(raw)
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		e, err := strconv.Atoi(s[i+1:])
		if err != nil || e < -18 || e > 18 {
			return 0, false
		}
	}
	v, ok := new(big.Rat).SetString(s)
	if !ok || v.Sign() < 0 || !v.IsInt() || !v.Num().IsInt64() {
		return 0, false
	}
	n := v.Num().Int64()
	return n, n <= maxExactVolume && n <= int64(int(^uint(0)>>1))
}
func midnight(t time.Time) bool {
	x := t.In(msk)
	return x.Hour() == 0 && x.Minute() == 0 && x.Second() == 0 && x.Nanosecond() == 0
}

func (c Config) validate() error {
	h, e := hex.DecodeString(c.SHA256)
	if e != nil || len(h) != sha256.Size || hex.EncodeToString(h) != c.SHA256 || !tickerPattern.MatchString(c.Ticker) {
		return fmt.Errorf("explicit ticker and compressed SHA256 required")
	}
	if c.VolumeUnit != "shares" || c.Session != Session {
		return fmt.Errorf("explicit shares and supported research session required")
	}
	if c.From.IsZero() || c.Until.IsZero() || !c.From.Before(c.Until) || !midnight(c.From) || !midnight(c.Until) {
		return fmt.Errorf("explicit increasing MSK date boundaries required")
	}
	if c.TargetMinutes <= 0 || c.TargetMinutes > 60 || 60%c.TargetMinutes != 0 {
		return fmt.Errorf("supported explicit target interval required")
	}
	return nil
}

// LoadCompactGzip verifies the compressed identity before decoding. Every row
// must be valid and strictly ordered; no sorting, deduplication, price repair,
// guessed lot or imputation is performed. Empty/invalid data returns no candles.
func LoadCompactGzip(input io.Reader, cfg Config) (candles []moex.Candle, audit Audit, err error) {
	audit = Audit{Schema: Schema, Status: "REJECTED", Config: cfg,
		Unverified: []string{"source_provenance_and_volume_units", "historical_lot_tick_and_corporate_actions", "exchange_calendar_halts_and_whole_missing_sessions", "point_in_time_universe", "execution_liquidity_and_latency"}}
	defer func() {
		if err != nil {
			candles = nil
			audit.Reason = err.Error()
		}
	}()
	if err = cfg.validate(); err != nil {
		return
	}
	if input == nil {
		err = fmt.Errorf("explicit snapshot reader required")
		return
	}
	raw, e := io.ReadAll(io.LimitReader(input, MaxCompressedBytes+1))
	if e != nil || len(raw) == 0 || len(raw) > MaxCompressedBytes {
		err = fmt.Errorf("snapshot read or compressed byte budget failed")
		return
	}
	audit.CompressedBytes, audit.SourceSHA256 = len(raw), digest(raw)
	if audit.SourceSHA256 != cfg.SHA256 {
		err = fmt.Errorf("compressed snapshot identity mismatch")
		return
	}
	gz, e := gzip.NewReader(bytes.NewReader(raw))
	if e != nil {
		err = fmt.Errorf("invalid gzip snapshot")
		return
	}
	defer gz.Close()
	limited := &io.LimitedReader{R: gz, N: maxExpandedBytes + 1}
	d := json.NewDecoder(limited)
	token, e := d.Token()
	if e != nil || token != json.Delim('[') {
		err = fmt.Errorf("compact snapshot must be a JSON array")
		return
	}
	var bars []aistrat.Bar
	var previous time.Time
	var bucket time.Time
	var bucketVolume int64
	bucketCount := 0
	flushBucket := func() {
		if bucketCount > 0 && bucketCount != cfg.TargetMinutes {
			audit.Incomplete = append(audit.Incomplete, IncompleteBucket{bucket, bucketCount})
		}
	}
	for d.More() {
		audit.SourceRows++
		if audit.SourceRows > maxRows {
			err = fmt.Errorf("snapshot row budget exceeded")
			return
		}
		var encoded json.RawMessage
		if d.Decode(&encoded) != nil || len(encoded) > 2048 || strictjson.Check(encoded) != nil {
			err = fmt.Errorf("invalid compact JSON row %d", audit.SourceRows)
			return
		}
		var r compactRow
		rowDecoder := json.NewDecoder(bytes.NewReader(encoded))
		rowDecoder.DisallowUnknownFields()
		if rowDecoder.Decode(&r) != nil || r.Begin == nil || r.Open == nil || r.High == nil || r.Low == nil || r.Close == nil || len(r.Volume) == 0 {
			err = fmt.Errorf("compact schema mismatch at row %d", audit.SourceRows)
			return
		}
		at, e := time.ParseInLocation("2006-01-02 15:04", *r.Begin, msk)
		if e != nil || at.Format("2006-01-02 15:04") != *r.Begin || !previous.IsZero() && !at.After(previous) {
			err = fmt.Errorf("invalid or unordered minute timestamp at row %d", audit.SourceRows)
			return
		}
		previous = at
		valid := true
		for _, price := range []float64{*r.Open, *r.High, *r.Low, *r.Close} {
			valid = valid && finite(price) && price > 0
		}
		v, validVolume := shares(r.Volume)
		if !valid || *r.High < math.Max(*r.Open, *r.Close) || *r.Low > math.Min(*r.Open, *r.Close) || *r.Low > *r.High || !validVolume {
			err = fmt.Errorf("invalid OHLCV at row %d", audit.SourceRows)
			return
		}
		if at.Before(cfg.From) {
			audit.BeforeWindow++
			continue
		}
		if !at.Before(cfg.Until) || at.Add(time.Minute).After(cfg.Until) {
			audit.AfterWindow++
			continue
		}
		minute := at.Hour()*60 + at.Minute()
		if at.Weekday() == time.Saturday || at.Weekday() == time.Sunday || minute < 600 || minute >= 1080 {
			audit.OutsideSession++
			continue
		}
		day := at.Format("2006-01-02")
		if len(audit.Sessions) == 0 || audit.Sessions[len(audit.Sessions)-1].Day != day {
			audit.Sessions = append(audit.Sessions, SessionAudit{Day: day, First: at})
		}
		s := &audit.Sessions[len(audit.Sessions)-1]
		s.Last, s.Observed = at, s.Observed+1
		key := at.Add(-time.Duration(minute%cfg.TargetMinutes) * time.Minute)
		if bucketCount == 0 || !key.Equal(bucket) {
			flushBucket()
			bucket, bucketCount, bucketVolume = key, 0, 0
		}
		if v > maxExactVolume-bucketVolume || v > int64(int(^uint(0)>>1))-bucketVolume {
			err = fmt.Errorf("aggregate share volume exceeds exact integer range")
			return
		}
		bucketVolume += v
		bucketCount++
		audit.SelectedRows++
		bars = append(bars, aistrat.Bar{Time: at, Open: *r.Open, High: *r.High, Low: *r.Low, Close: *r.Close, Volume: float64(v), DurationMinutes: 1})
	}
	flushBucket()
	end, e := d.Token()
	if e != nil || end != json.Delim(']') {
		err = fmt.Errorf("compact snapshot array truncated")
		return
	}
	// Reading EOF also checks gzip CRC/footer; a valid prefix is insufficient.
	var extra json.RawMessage
	if e = d.Decode(&extra); e != io.EOF || limited.N <= 0 {
		err = fmt.Errorf("snapshot trailing data, gzip checksum or expanded byte budget failed")
		return
	}
	if len(bars) == 0 {
		err = fmt.Errorf("no minute observations in declared window")
		return
	}
	for i := range audit.Sessions {
		s := &audit.Sessions[i]
		s.MissingSlots = 480 - s.Observed
		audit.MissingObservedSlots += s.MissingSlots
	}
	audit.ExpectedBuckets = len(audit.Sessions) * (480 / cfg.TargetMinutes)
	var aggregated []aistrat.Bar
	aggregated, audit.Coverage, err = aistrat.ResampleClosed(bars, 1, cfg.TargetMinutes, cfg.Until)
	if err != nil {
		return
	}
	if len(aggregated) == 0 || audit.Coverage.Incomplete != len(audit.Incomplete) {
		err = fmt.Errorf("complete bucket coverage unavailable or inconsistent")
		return
	}
	audit.MissingWholeBuckets = audit.ExpectedBuckets - len(aggregated) - len(audit.Incomplete)
	for _, b := range aggregated {
		candles = append(candles, moex.Candle{Begin: b.Time, Open: b.Open, High: b.High, Low: b.Low, Close: b.Close, Volume: int(b.Volume)})
	}
	encoded, e := json.Marshal(candles)
	if e != nil {
		err = fmt.Errorf("aggregate serialization failed")
		return
	}
	audit.CandlesSHA256, audit.CompleteBuckets, audit.Status = digest(encoded), len(candles), "TESTED_DATA_DIAGNOSTIC"
	return
}

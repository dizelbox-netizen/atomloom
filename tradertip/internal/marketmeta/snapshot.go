// Package marketmeta stores detached reference observations and explicitly
// declared research periods. It has no broker, risk overrides or authority.
package marketmeta

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"tradertip/internal/strictjson"
)

const Schema = "instrument-metadata-capture-v1"
const DeclaredSchema = "research-declared-instrument-period-v1"
const CurrentKind = "CURRENT_REFERENCE_OBSERVATION"
const DeclaredKind = "DECLARED_RESEARCH_PERIOD"
const MaxSourceBytes = 2 << 20
const MaxArtifactBytes = 4 << 20

var tickerPattern = regexp.MustCompile(`^[A-Z0-9_-]{1,32}$`)
var tickPattern = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?([eE][+-]?[0-9]{1,2})?$`)

// A declaration records a research assertion. These fields do not attest an
// official historical source or permit economic admission/real trading.
type Declaration struct {
	Schema         string    `json:"schema"`
	Ticker         string    `json:"ticker"`
	Board          string    `json:"board"`
	Lot            int       `json:"lot"`
	Tick           string    `json:"tick"`
	KnownAt        time.Time `json:"knownAt"`
	EffectiveFrom  time.Time `json:"effectiveFrom"`
	EffectiveUntil time.Time `json:"effectiveUntil"`
}

type artifact struct {
	Schema       string    `json:"schema"`
	Kind         string    `json:"kind"`
	Ticker       string    `json:"ticker"`
	StartedAt    time.Time `json:"startedAt"`
	CapturedAt   time.Time `json:"capturedAt"`
	SourceSHA256 string    `json:"sourceSha256"`
	SourceBase64 string    `json:"sourceBase64"`
	CalendarDate string    `json:"calendarDate,omitempty"`
	LastModified string    `json:"lastModified,omitempty"`
}

type Info struct {
	ID                          string    `json:"id"`
	Kind                        string    `json:"kind"`
	Ticker                      string    `json:"ticker"`
	Board                       string    `json:"board"`
	Lot                         int       `json:"lot"`
	Tick                        string    `json:"tick"`
	KnownAt                     time.Time `json:"knownAt"`
	CapturedAt                  time.Time `json:"capturedAt"`
	EffectiveFrom               time.Time `json:"effectiveFrom"`
	EffectiveUntil              time.Time `json:"effectiveUntil"`
	SourceSHA256                string    `json:"sourceSha256"`
	SourceURL                   string    `json:"sourceUrl"`
	SourceBytes                 int       `json:"sourceBytes"`
	DeclaredPeriod              bool      `json:"declaredPeriod"`
	SourceIndependentlyAttested bool      `json:"sourceIndependentlyAttested"`
	HistoricalValidityVerified  bool      `json:"historicalValidityVerified"`
	ExecutionAuthorized         bool      `json:"executionAuthorized"`
	LiveAuthorized              bool      `json:"liveAuthorized"`
}

type Snapshot struct {
	artifact string
	info     Info
	tick     *big.Rat
	daily    map[string]dailyLot
}

func digest(raw []byte) string { sum := sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }

func ReferenceURL(ticker string) (string, error) {
	if !tickerPattern.MatchString(ticker) {
		return "", fmt.Errorf("invalid metadata ticker")
	}
	q := url.Values{"iss.meta": {"off"}, "iss.only": {"securities"}, "securities.columns": {"SECID,LOTSIZE,MINSTEP"}}
	return "https://iss.moex.com/iss/engines/stock/markets/shares/boards/TQBR/securities/" + ticker + ".json?" + q.Encode(), nil
}

func tickValue(raw string) (*big.Rat, bool) {
	if len(raw) == 0 || len(raw) > 64 || !tickPattern.MatchString(raw) {
		return nil, false
	}
	if at := strings.IndexAny(raw, "eE"); at >= 0 {
		exponent, err := strconv.Atoi(raw[at+1:])
		if err != nil || exponent < -18 || exponent > 18 {
			return nil, false
		}
	}
	r, ok := new(big.Rat).SetString(raw)
	return r, ok && r.Sign() > 0
}

func decode(raw []byte, limit int, into interface{}) error {
	if len(raw) == 0 || len(raw) > limit || strictjson.Check(raw) != nil {
		return fmt.Errorf("invalid metadata JSON or byte budget")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(into) != nil {
		return fmt.Errorf("metadata schema mismatch")
	}
	return nil
}

func currentValues(raw []byte, ticker string) (int, string, error) {
	if len(raw) == 0 || len(raw) > MaxSourceBytes || strictjson.Check(raw) != nil {
		return 0, "", fmt.Errorf("invalid reference JSON")
	}
	var doc struct {
		Securities *struct {
			Columns []string            `json:"columns"`
			Data    [][]json.RawMessage `json:"data"`
		} `json:"securities"`
	}
	if json.Unmarshal(raw, &doc) != nil || doc.Securities == nil {
		return 0, "", fmt.Errorf("reference securities table missing")
	}
	indices := map[string]int{}
	for i, column := range doc.Securities.Columns {
		if _, exists := indices[column]; exists {
			return 0, "", fmt.Errorf("duplicate reference column")
		}
		indices[column] = i
	}
	for _, name := range []string{"SECID", "LOTSIZE", "MINSTEP"} {
		if _, ok := indices[name]; !ok {
			return 0, "", fmt.Errorf("required reference column missing")
		}
	}
	found, lot, tick := false, 0, ""
	for _, row := range doc.Securities.Data {
		if len(row) != len(doc.Securities.Columns) {
			return 0, "", fmt.Errorf("reference row width mismatch")
		}
		var name string
		if json.Unmarshal(row[indices["SECID"]], &name) != nil {
			return 0, "", fmt.Errorf("invalid reference ticker")
		}
		if name != ticker {
			continue
		}
		if found {
			return 0, "", fmt.Errorf("ambiguous reference rows")
		}
		found = true
		value, err := strconv.ParseInt(string(row[indices["LOTSIZE"]]), 10, 64)
		if err != nil || value <= 0 || int64(int(value)) != value {
			return 0, "", fmt.Errorf("invalid reference lot")
		}
		lot, tick = int(value), string(row[indices["MINSTEP"]])
		if _, ok := tickValue(tick); !ok {
			return 0, "", fmt.Errorf("invalid reference tick")
		}
	}
	if !found {
		return 0, "", fmt.Errorf("requested reference ticker missing")
	}
	return lot, tick, nil
}

func build(kind, ticker string, source []byte, started, captured time.Time) (*Snapshot, error) {
	if len(source) == 0 || len(source) > MaxSourceBytes || started.IsZero() || captured.IsZero() || captured.Before(started) {
		return nil, fmt.Errorf("invalid metadata capture timing or source budget")
	}
	doc := artifact{Schema: Schema, Kind: kind, Ticker: ticker, StartedAt: started.UTC().Round(0), CapturedAt: captured.UTC().Round(0),
		SourceSHA256: digest(source), SourceBase64: base64.StdEncoding.EncodeToString(source)}
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	return Parse(raw)
}

func Current(source []byte, ticker string, started, captured time.Time) (*Snapshot, error) {
	return build(CurrentKind, ticker, source, started, captured)
}

func Declared(source []byte, captured time.Time) (*Snapshot, error) {
	var d Declaration
	if err := decode(source, MaxSourceBytes, &d); err != nil {
		return nil, err
	}
	return build(DeclaredKind, d.Ticker, source, captured, captured)
}

func Parse(raw []byte) (*Snapshot, error) {
	var doc artifact
	if err := decode(raw, MaxArtifactBytes, &doc); err != nil {
		return nil, err
	}
	if doc.Schema != Schema || doc.StartedAt.IsZero() || doc.CapturedAt.IsZero() || doc.CapturedAt.Before(doc.StartedAt) {
		return nil, fmt.Errorf("invalid metadata artifact header")
	}
	source, err := base64.StdEncoding.Strict().DecodeString(doc.SourceBase64)
	if err != nil || len(source) == 0 || len(source) > MaxSourceBytes || digest(source) != doc.SourceSHA256 {
		return nil, fmt.Errorf("metadata source bytes differ")
	}
	if doc.Kind == DailyTQBRKind {
		return parseDailyTQBR(raw, source, doc)
	}
	if !tickerPattern.MatchString(doc.Ticker) || doc.CalendarDate != "" || doc.LastModified != "" {
		return nil, fmt.Errorf("invalid metadata artifact instrument or fields")
	}
	i := Info{ID: digest(raw), Kind: doc.Kind, Ticker: doc.Ticker, Board: "TQBR", CapturedAt: doc.CapturedAt,
		SourceSHA256: doc.SourceSHA256, SourceBytes: len(source)}
	switch doc.Kind {
	case CurrentKind:
		i.SourceURL, err = ReferenceURL(doc.Ticker)
		if err == nil {
			i.Lot, i.Tick, err = currentValues(source, doc.Ticker)
		}
		i.KnownAt = doc.CapturedAt
	case DeclaredKind:
		var d Declaration
		if err = decode(source, MaxSourceBytes, &d); err == nil {
			if d.Schema != DeclaredSchema || d.Ticker != doc.Ticker || d.Board != "TQBR" || d.Lot <= 0 || d.KnownAt.IsZero() ||
				d.KnownAt.After(doc.CapturedAt) || d.EffectiveFrom.IsZero() || !d.EffectiveUntil.After(d.EffectiveFrom) {
				err = fmt.Errorf("invalid declared metadata period")
			} else {
				i.Lot, i.Tick, i.KnownAt = d.Lot, d.Tick, d.KnownAt
				i.EffectiveFrom, i.EffectiveUntil, i.DeclaredPeriod = d.EffectiveFrom, d.EffectiveUntil, true
				i.SourceURL = "urn:tradertip:research-declared-instrument-period-v1"
			}
		}
	default:
		err = fmt.Errorf("unsupported metadata kind")
	}
	if err != nil {
		return nil, err
	}
	tick, ok := tickValue(i.Tick)
	if !ok {
		return nil, fmt.Errorf("invalid metadata tick")
	}
	return &Snapshot{artifact: string(raw), info: i, tick: tick}, nil
}

func (s *Snapshot) Info() Info {
	if s == nil {
		return Info{}
	}
	return s.info
}

func (s *Snapshot) Artifact() []byte {
	if s == nil {
		return nil
	}
	return []byte(s.artifact)
}

// Coverage proves only the declared temporal relation, not source authenticity.
// A current observation never invents a validity interval in either direction.
func (s *Snapshot) Coverage(ticker string, from, through time.Time) (Info, string) {
	if s == nil {
		return Info{}, "metadata_unavailable"
	}
	i := s.info
	if s.daily != nil {
		row, exists := s.daily[ticker]
		if !exists {
			return i, "metadata_ticker_mismatch"
		}
		i.Ticker, i.Lot, i.Tick = ticker, row.lot, row.tick
	}
	switch {
	case ticker != i.Ticker:
		return i, "metadata_ticker_mismatch"
	case from.IsZero() || !through.After(from):
		return i, "metadata_interval_unknown"
	case i.KnownAt.After(from):
		return i, "metadata_not_known_at_bar"
	case !i.DeclaredPeriod && s.daily == nil:
		return i, "metadata_current_has_no_period"
	case from.Before(i.EffectiveFrom) || through.After(i.EffectiveUntil):
		return i, "metadata_period_uncovered"
	}
	return i, ""
}

func (s *Snapshot) OnPriceGrid(price float64) bool {
	if s == nil || s.tick == nil || price <= 0 || math.IsNaN(price) || math.IsInf(price, 0) {
		return false
	}
	r, ok := new(big.Rat).SetString(strconv.FormatFloat(price, 'f', -1, 64))
	return ok && new(big.Rat).Quo(r, s.tick).IsInt()
}

// Package publicquotes reads saved public ISS observations. It has no network,
// broker, order or strategy dependencies and grants no trading authorization.
package publicquotes

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"tradertip/internal/strictjson"
)

const PolicySHA256 = "f4e7b1e2804e6b6ce66c3996146dac6776210f14f1a958ed5774e3fac0127371"

// This is an observation freshness interval, never an execution/risk limit.
const StaleAfterSeconds = 615 // two scheduled intervals plus HTTP timeout

var uuid = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)
var decimal = regexp.MustCompile(`^[0-9]{1,13}(\.[0-9]{1,9})?$`)
var symbols = []string{"GAZP", "LKOH", "SBER"}
var moscow = time.FixedZone("MSK", 3*60*60)

type Quote struct {
	Ticker                    string     `json:"ticker"`
	Bid                       *string    `json:"bid"`
	Ask                       *string    `json:"ask"`
	DisplayedSpreadRub        *string    `json:"displayedSpreadRub"`
	SourceTradingStatus       string     `json:"sourceTradingStatus"`
	SourceQuoteAt             *time.Time `json:"sourceQuoteAt"`
	SourceAgeAtCaptureSeconds *float64   `json:"sourceAgeAtCaptureSeconds"`
	Problems                  []string   `json:"problems"`
}

type View struct {
	Schema              string         `json:"schema"`
	ReadOnly            bool           `json:"readOnly"`
	Available           bool           `json:"available"`
	State               string         `json:"state"`
	CollectorStatus     string         `json:"collectorStatus,omitempty"`
	ObservedAt          *time.Time     `json:"observedAt"`
	CapturedAt          *time.Time     `json:"capturedAt"`
	CollectionStale     bool           `json:"collectionStale"`
	CaptureStale        bool           `json:"captureStale"`
	StaleAfterSeconds   int            `json:"staleAfterSeconds"`
	AttemptCounts       map[string]int `json:"attemptCounts,omitempty"`
	AttemptID           string         `json:"attemptID,omitempty"`
	SourceSHA256        string         `json:"sourceSHA256,omitempty"`
	PolicySHA256        string         `json:"policySHA256,omitempty"`
	RequestRTTMillis    *float64       `json:"requestRoundTripMillis"`
	Quotes              []Quote        `json:"quotes"`
	MissingSymbols      []string       `json:"missingSymbols"`
	ExecutionAuthorized bool           `json:"executionAuthorized"`
	ValidatedOOS        bool           `json:"validatedOOS"`
	LiveApproved        bool           `json:"liveApproved"`
}

func digest(raw []byte) string { sum := sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }

func read(root, name string, limit int64) ([]byte, error) {
	path, err := filepath.Abs(filepath.Join(root, "research/quote-observations", name))
	if err != nil {
		return nil, err
	}
	for p := path; ; p = filepath.Dir(p) {
		info, err := os.Lstat(p)
		if err != nil || strings.HasPrefix(filepath.Base(p), ".") || info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("public quote observation unavailable")
		}
		if p == path && (!info.Mode().IsRegular() || info.Size() > limit) {
			return nil, fmt.Errorf("quote file exceeds limit")
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || int64(len(raw)) > limit {
		return nil, fmt.Errorf("bounded quote file required")
	}
	return raw, nil
}

func doc(raw []byte, target any) error {
	if strictjson.Check(raw) != nil || json.Unmarshal(raw, target) != nil {
		return fmt.Errorf("invalid quote document")
	}
	return nil
}

func noAuthority(raw []byte) bool {
	var fields map[string]json.RawMessage
	if doc(raw, &fields) != nil {
		return false
	}
	for _, key := range []string{"executionAuthorized", "validatedOOS", "liveApproved"} {
		if strings.TrimSpace(string(fields[key])) != "false" {
			return false
		}
	}
	return true
}

func publicSource(value string) bool {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme != "https" || parsed.Host != "iss.moex.com" || parsed.User != nil || parsed.Fragment != "" || parsed.Path != "/iss/engines/stock/markets/shares/boards/TQBR/securities.json" {
		return false
	}
	query, err := url.ParseQuery(parsed.RawQuery)
	if err != nil {
		return false
	}
	expected := map[string]string{
		"iss.meta": "on", "iss.only": "securities,marketdata,dataversion", "securities": "SBER,GAZP,LKOH",
		"securities.columns": "SECID,BOARDID,LOTSIZE,MINSTEP",
		"marketdata.columns": "SECID,BOARDID,BID,OFFER,BIDDEPTHT,OFFERDEPTHT,SPREAD,LAST,UPDATETIME,SYSTIME,TRADINGSTATUS,TIME",
	}
	if len(query) != len(expected) {
		return false
	}
	for key, value := range expected {
		if len(query[key]) != 1 || query.Get(key) != value {
			return false
		}
	}
	return true
}

func sourceTable(raw json.RawMessage) ([]map[string]json.RawMessage, error) {
	var table struct {
		Columns []string
		Data    [][]json.RawMessage
	}
	if doc(raw, &table) != nil || len(table.Columns) == 0 || len(table.Columns) > 100 || len(table.Data) > 40 {
		return nil, fmt.Errorf("invalid ISS table")
	}
	seen := map[string]bool{}
	for _, column := range table.Columns {
		if column == "" || seen[column] {
			return nil, fmt.Errorf("duplicate ISS column")
		}
		seen[column] = true
	}
	rows := make([]map[string]json.RawMessage, 0, len(table.Data))
	for _, values := range table.Data {
		if len(values) != len(table.Columns) {
			return nil, fmt.Errorf("invalid ISS row")
		}
		row := map[string]json.RawMessage{}
		for i, column := range table.Columns {
			row[column] = values[i]
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func text(raw json.RawMessage) string {
	var result string
	_ = json.Unmarshal(raw, &result)
	return result
}

func price(raw json.RawMessage) (*string, *big.Rat, error) {
	if string(raw) == "null" {
		return nil, nil, nil
	}
	value := string(raw)
	if !decimal.MatchString(value) {
		return nil, nil, fmt.Errorf("bounded decimal price required")
	}
	number, ok := new(big.Rat).SetString(value)
	if !ok || number.Sign() <= 0 || number.Cmp(big.NewRat(1e12, 1)) > 0 {
		return nil, nil, fmt.Errorf("positive price required")
	}
	return &value, number, nil
}

func quotes(raw []byte, captured time.Time) ([]Quote, []string, error) {
	var source map[string]json.RawMessage
	if doc(raw, &source) != nil {
		return nil, nil, fmt.Errorf("invalid ISS source")
	}
	dates, err := sourceTable(source["dataversion"])
	if err != nil || len(dates) != 1 {
		return nil, nil, fmt.Errorf("ISS dates required")
	}
	date := text(dates[0]["trade_date"])
	if parsed, err := time.Parse("2006-01-02", date); err != nil || parsed.Format("2006-01-02") != date {
		return nil, nil, fmt.Errorf("ISS date invalid")
	}
	rows, err := sourceTable(source["marketdata"])
	if err != nil {
		return nil, nil, err
	}
	result := make([]Quote, 0, len(rows))
	seen := map[string]bool{}
	for _, row := range rows {
		ticker := text(row["SECID"])
		if (ticker != "GAZP" && ticker != "LKOH" && ticker != "SBER") || seen[ticker] || text(row["BOARDID"]) != "TQBR" {
			return nil, nil, fmt.Errorf("ISS symbol mismatch")
		}
		seen[ticker] = true
		bid, b, err := price(row["BID"])
		if err != nil {
			return nil, nil, err
		}
		ask, a, err := price(row["OFFER"])
		if err != nil {
			return nil, nil, err
		}
		quote := Quote{Ticker: ticker, Bid: bid, Ask: ask, SourceTradingStatus: text(row["TRADINGSTATUS"]), Problems: []string{}}
		if quote.SourceTradingStatus == "" || len(quote.SourceTradingStatus) > 8 {
			return nil, nil, fmt.Errorf("ISS trading phase required")
		}
		if b == nil || a == nil {
			quote.Problems = append(quote.Problems, "BBO_MISSING")
		} else if a.Cmp(b) <= 0 {
			quote.Problems = append(quote.Problems, "BBO_LOCKED_OR_CROSSED")
		} else {
			gap := strings.TrimRight(strings.TrimRight(new(big.Rat).Sub(a, b).FloatString(9), "0"), ".")
			quote.DisplayedSpreadRub = &gap
		}
		if quote.SourceTradingStatus != "T" {
			quote.Problems = append(quote.Problems, "SESSION_NOT_CONTINUOUS")
		}
		system, systemErr := time.ParseInLocation("2006-01-02 15:04:05", text(row["SYSTIME"]), moscow)
		at, quoteErr := time.ParseInLocation("2006-01-02 15:04:05", date+" "+text(row["UPDATETIME"]), moscow)
		if systemErr != nil || quoteErr != nil {
			quote.Problems = append(quote.Problems, "SOURCE_TIME_INVALID")
		} else if system.Format("2006-01-02") != date {
			quote.Problems = append(quote.Problems, "QUOTE_DATE_AMBIGUOUS")
		} else {
			quote.SourceQuoteAt = &at
			age := captured.Sub(at).Seconds()
			quote.SourceAgeAtCaptureSeconds = &age
			if at.After(system) || system.After(captured) {
				quote.Problems = append(quote.Problems, "SOURCE_CLOCK_INCONSISTENT")
			}
		}
		result = append(result, quote)
	}
	missing := []string{}
	for _, symbol := range symbols {
		if !seen[symbol] {
			missing = append(missing, symbol)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Ticker < result[j].Ticker })
	return result, missing, nil
}

// Load verifies saved raw/finished provenance and derives quotes from raw ISS,
// independently of the producer's normalized prices and problem counts.
func Load(root string, now time.Time) (View, error) {
	unknown := View{Schema: "public-quote-observation-view-v1", ReadOnly: true, State: "UNKNOWN", CollectionStale: true, CaptureStale: true, StaleAfterSeconds: StaleAfterSeconds, Quotes: []Quote{}, MissingSymbols: []string{}}
	view, err := load(root, now, unknown)
	if err != nil {
		return unknown, err
	}
	return view, nil
}

func load(root string, now time.Time, view View) (View, error) {
	fail := func() (View, error) { return view, fmt.Errorf("public quote provenance unavailable") }
	policy, err := read(root, "policy.json", 4096)
	if err != nil || digest(policy) != PolicySHA256 {
		return fail()
	}
	raw, err := read(root, "status.json", 64<<10)
	if err != nil || !noAuthority(raw) {
		return fail()
	}
	var status struct {
		Status               string
		AttemptID            string
		ObservedAt           time.Time
		PolicySHA256         string
		SourceSHA256         string
		ProducerSourceSHA256 map[string]string
		AttemptCounts        map[string]int
		LatestAttempt        []string
	}
	if doc(raw, &status) != nil || status.ObservedAt.IsZero() || status.ObservedAt.After(now.Add(5*time.Second)) || status.PolicySHA256 != PolicySHA256 ||
		len(status.ProducerSourceSHA256) != 2 || status.ProducerSourceSHA256["public_quotes.py"] != "fbd955b6803421b156584f825362b186a53cbe325b9adff21385ac2c906ea2b0" ||
		status.ProducerSourceSHA256["lab_supervisor.py"] != "74d1f77ad0c14ea0255a01e2860c425a1f0c7ef11719cf90b3d07b3d27cc8614" ||
		len(status.LatestAttempt) != 2 || !uuid.MatchString(status.LatestAttempt[0]) {
		return fail()
	}
	if status.Status != "RECORDED" && status.Status != "ALREADY_OBSERVED_BUCKET" && status.Status != "FAILED" && status.Status != "DAILY_REQUEST_BUDGET_EXHAUSTED" {
		return fail()
	}
	for state, count := range status.AttemptCounts {
		if count < 0 || count > 1e9 || state != "STARTED" && state != "RECORDED" && state != "FAILED" && state != "INTERRUPTED" {
			return fail()
		}
	}
	state, id := status.LatestAttempt[1], status.LatestAttempt[0]
	if status.AttemptCounts[state] < 1 {
		return fail()
	}
	if status.Status != "DAILY_REQUEST_BUDGET_EXHAUSTED" && status.AttemptID != id ||
		status.Status == "RECORDED" && state != "RECORDED" || status.Status == "FAILED" && state != "FAILED" {
		return fail()
	}
	view.Available = true
	view.State = state
	view.CollectorStatus = status.Status
	view.AttemptID = id
	view.ObservedAt = &status.ObservedAt
	view.CollectionStale = now.Sub(status.ObservedAt) > StaleAfterSeconds*time.Second
	view.PolicySHA256 = status.PolicySHA256
	view.AttemptCounts = status.AttemptCounts
	if state == "FAILED" || state == "INTERRUPTED" || state == "STARTED" {
		return view, nil
	}
	if state != "RECORDED" {
		return fail()
	}
	folder := filepath.Join("captures", id)
	finished, err := read(root, filepath.Join(folder, "finished.json"), 64<<10)
	var finish struct {
		Status                 string
		AttemptID              string
		SourceSHA256           string
		CapturedAt             time.Time
		RequestRoundTripMillis *float64
		QuoteCount             int
	}
	if err != nil || !noAuthority(finished) || doc(finished, &finish) != nil || finish.Status != "RECORDED" || finish.AttemptID != id ||
		finish.CapturedAt.IsZero() || finish.CapturedAt.After(status.ObservedAt) || finish.RequestRoundTripMillis == nil || *finish.RequestRoundTripMillis < 0 || *finish.RequestRoundTripMillis > 1e6 {
		return fail()
	}
	started, err := read(root, filepath.Join(folder, "started.json"), 64<<10)
	var start struct {
		AttemptID        string
		PolicySHA256     string
		RequestStartedAt time.Time
		URL              string
	}
	var startFields map[string]json.RawMessage
	if err != nil || doc(started, &start) != nil || doc(started, &startFields) != nil || string(startFields["executionAuthorized"]) != "false" ||
		!publicSource(start.URL) || start.AttemptID != id || start.PolicySHA256 != PolicySHA256 || start.RequestStartedAt.IsZero() || start.RequestStartedAt.After(finish.CapturedAt) {
		return fail()
	}
	source, err := read(root, filepath.Join(folder, "source.json"), 1<<20)
	if err != nil || digest(source) != finish.SourceSHA256 || (status.Status == "RECORDED" && status.SourceSHA256 != finish.SourceSHA256) {
		return fail()
	}
	rows, missing, err := quotes(source, finish.CapturedAt)
	if err != nil || len(rows) != finish.QuoteCount {
		return fail()
	}
	view.CapturedAt = &finish.CapturedAt
	view.SourceSHA256 = finish.SourceSHA256
	view.RequestRTTMillis = finish.RequestRoundTripMillis
	view.CaptureStale = now.Sub(finish.CapturedAt) > StaleAfterSeconds*time.Second
	view.Quotes = rows
	view.MissingSymbols = missing
	return view, nil
}

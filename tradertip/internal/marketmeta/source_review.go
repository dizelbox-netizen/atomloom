package marketmeta

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
)

const ArchiveReviewSchema = "causal-observed-source-fields-v1"

// Raw historical security identifiers include hyphenated codes such as NVDA-RM.
// Do not reuse the narrower current-reference Snapshot ticker selector.
var observedSecurityPattern = regexp.MustCompile(`^[A-Z0-9_-]{1,32}$`)

// SplitFields preserves reported source fields. Before/After have no assumed
// adjustment direction; ReportedTradeDate has no invented intraday boundary.
type SplitFields struct {
	Ticker            string `json:"ticker"`
	ReportedTradeDate string `json:"reportedTradeDate"`
	Before            int64  `json:"before"`
	After             int64  `json:"after"`
}

// ListingFields describes first/last trade dates and display precision. Neither
// a continuous listing interval nor a price tick can be derived from it.
type ListingFields struct {
	Ticker               string `json:"ticker"`
	Board                string `json:"board"`
	FirstTradeDate       string `json:"firstTradeDate"`
	LastTradeDate        string `json:"lastTradeDate"`
	DisplayDecimalPlaces int64  `json:"displayDecimalPlaces"`
}

// ArchiveReview is a detached diagnostic, not an admission/feature cache. Its
// availability is this archive's receipt time, not an event's publication time.
// Raw field evidence cannot authorize adjustment or satisfy Snapshot.Coverage.
type ArchiveReview struct {
	Schema                         string          `json:"schema"`
	Status                         string          `json:"status"`
	ArchiveID                      string          `json:"archiveId"`
	SourceSHA256                   string          `json:"sourceSha256"`
	Kind                           string          `json:"kind"`
	AvailableAt                    time.Time       `json:"availableAt"`
	AsOf                           time.Time       `json:"asOf"`
	Splits                         []SplitFields   `json:"splits,omitempty"`
	Listings                       []ListingFields `json:"listings,omitempty"`
	Limitations                    []string        `json:"limitations"`
	HistoricalAvailabilityVerified bool            `json:"historicalAvailabilityVerified"`
	HistoricalUniverseComplete     bool            `json:"historicalUniverseComplete"`
	AdjustmentAuthorized           bool            `json:"adjustmentAuthorized"`
	ExecutionAuthorized            bool            `json:"executionAuthorized"`
	LiveAuthorized                 bool            `json:"liveAuthorized"`
}

type ArchiveReviewError struct {
	Row  int
	Code string
}

func (e *ArchiveReviewError) Error() string {
	return fmt.Sprintf("archive review row %d: %s", e.Row, e.Code)
}

func archiveFieldString(raw json.RawMessage) (string, bool) {
	var result string
	if json.Unmarshal(raw, &result) != nil || len(result) == 0 {
		return "", false
	}
	return result, true
}

func archiveFieldDate(raw json.RawMessage) (string, bool) {
	value, ok := archiveFieldString(raw)
	if !ok || len(value) != 10 {
		return "", false
	}
	parsed, err := time.Parse("2006-01-02", value)
	return value, err == nil && parsed.Year() >= 1 && parsed.Format("2006-01-02") == value
}

func archiveFieldCount(raw json.RawMessage) (int64, bool) {
	var value *int64
	if json.Unmarshal(raw, &value) != nil || value == nil {
		return 0, false
	}
	return *value, *value >= 0
}

// ReviewAt returns no fields after any invalid row or before source receipt.
// Event dates describe the response; they never backdate availability. Empty
// tables remain incomplete observations, not evidence of absent past events.
func (a *Archive) ReviewAt(asOf time.Time) (*ArchiveReview, error) {
	fail := func(row int, code string) (*ArchiveReview, error) {
		return nil, &ArchiveReviewError{Row: row, Code: code}
	}
	if a == nil || a.info.ID == "" {
		return fail(-1, "archive_review_observation_unavailable")
	}
	if asOf.IsZero() || asOf.Year() < 1 || asOf.Year() > 9999 {
		return fail(-1, "archive_review_clock_invalid")
	}
	if asOf.Before(a.info.CapturedAt) {
		return fail(-1, "archive_review_not_yet_available")
	}
	if !a.info.StructureOK || !a.info.SourceComplete {
		return fail(-1, "archive_review_source_rejected")
	}
	table, issue := parseArchiveTable(a.Source(), a.info.Kind)
	if issue != "" {
		return fail(-1, "archive_review_source_rejected")
	}
	indices := map[string]int{}
	for index, name := range table.Columns {
		for _, ch := range name {
			if ch > 127 {
				return fail(-1, "archive_review_column_invalid")
			}
		}
		folded := strings.ToUpper(name)
		if _, exists := indices[folded]; exists {
			return fail(-1, "archive_review_column_ambiguous")
		}
		indices[folded] = index
	}
	var required []string
	switch a.info.Kind {
	case ArchiveSplits:
		required = []string{"SECID", "TRADEDATE", "BEFORE", "AFTER"}
	case ArchiveListing:
		required = []string{"SECID", "BOARDID", "HISTORY_FROM", "HISTORY_TILL", "DECIMALS"}
	default:
		return fail(-1, "archive_review_kind_unsupported")
	}
	for _, name := range required {
		if _, exists := indices[name]; !exists {
			return fail(-1, "archive_review_column_missing")
		}
	}
	review := &ArchiveReview{Schema: ArchiveReviewSchema, Status: "PARSED_OBSERVATIONS_NO_HISTORICAL_AUTHORITY",
		ArchiveID: a.info.ID, SourceSHA256: a.info.SourceSHA256, Kind: a.info.Kind,
		AvailableAt: a.info.CapturedAt, AsOf: asOf.UTC().Round(0),
		Limitations: []string{"capture_time_only_no_historical_publication", "no_completeness_or_absent_event_attestation", "no_economic_or_execution_admission"}}
	seen := map[string]bool{}
	for index, row := range table.Data {
		field := func(name string) json.RawMessage { return row[indices[name]] }
		ticker, ok := archiveFieldString(field("SECID"))
		if !ok || !observedSecurityPattern.MatchString(ticker) {
			return fail(index, "archive_review_ticker_invalid")
		}
		if a.info.Kind == ArchiveSplits {
			date, ok := archiveFieldDate(field("TRADEDATE"))
			if !ok {
				return fail(index, "archive_review_split_date_invalid")
			}
			before, validBefore := archiveFieldCount(field("BEFORE"))
			after, validAfter := archiveFieldCount(field("AFTER"))
			if !validBefore || !validAfter || before == 0 || after == 0 {
				return fail(index, "archive_review_split_counts_invalid")
			}
			key := ticker + "/" + date
			if seen[key] {
				return fail(index, "archive_review_split_duplicate")
			}
			seen[key] = true
			review.Splits = append(review.Splits, SplitFields{Ticker: ticker, ReportedTradeDate: date, Before: before, After: after})
		} else {
			board, ok := archiveFieldString(field("BOARDID"))
			if !ok || board != "TQBR" {
				return fail(index, "archive_review_listing_board_invalid")
			}
			first, validFirst := archiveFieldDate(field("HISTORY_FROM"))
			last, validLast := archiveFieldDate(field("HISTORY_TILL"))
			if !validFirst || !validLast || last < first {
				return fail(index, "archive_review_listing_dates_invalid")
			}
			decimals, ok := archiveFieldCount(field("DECIMALS"))
			if !ok {
				return fail(index, "archive_review_listing_precision_invalid")
			}
			if seen[ticker] {
				return fail(index, "archive_review_listing_duplicate")
			}
			seen[ticker] = true
			review.Listings = append(review.Listings, ListingFields{Ticker: ticker, Board: board,
				FirstTradeDate: first, LastTradeDate: last, DisplayDecimalPlaces: decimals})
		}
	}
	if a.info.Kind == ArchiveSplits {
		review.Limitations = append(review.Limitations, "before_after_direction_not_verified", "no_intraday_effective_time_or_price_adjustment")
	} else {
		review.Limitations = append(review.Limitations, "display_precision_is_not_price_tick", "first_last_trade_dates_do_not_attest_continuous_membership")
	}
	return review, nil
}

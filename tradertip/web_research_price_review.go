package main

import (
	"encoding/json"
	"fmt"
	"math/big"
	"reflect"
	"regexp"
	"strings"
	"time"
)

const researchPriceReviewPath = "research/execution-parameters-2025-step-2026-11-05/audit01/price-review.json"
const researchPriceReviewSHA256 = "ec8982e245cfa5e011d31df1f06a42b519325ecd0cc4fccaec3df277fbbaa629"
const researchPriceReferenceSHA256 = "ef65b17e043bc97a24d9c8d471533818c64b3460a76c22b5b8ea2f2dd3462dab"
const researchPriceDataID = "fae4ece6dba691cfbe5ef9fbe145adc02a7e35a76c811ca7ffdd404cd4ddcb7b"
const researchPricePolicySHA256 = "3ab3938e0a9b82ecdf3d54a2f40628607ac57ffad89da68c66edcb4b8a6e2e7a"
const researchPriceReviewScope = "conditional_single_scenario_prices_vs_observed_calendar_day_ticks_only"

var priceReviewStatuses = map[string]bool{
	"PRICE_REVIEW_REQUIRED": true, "PRICE_EVIDENCE_INCOMPLETE": true, "PRICE_BASIS_UNATTESTED": true,
	"DAILY_PRICE_REFERENCE_PARTIAL_COVERAGE": true, "BINARY64_REPRESENTATION_UNCERTAIN": true,
	"NO_PRICE_MISMATCH_IN_REVIEW_SCOPE": true, "NO_SAVED_PRICE_EVENTS": true, "NO_COMPARABLE_DAILY_OBSERVATIONS": true,
	"NO_COMPLETED_RESULT": true, "SUMMARY_WITHOUT_FILL_LEDGER": true, "NOT_AN_INTRADAY_PORTFOLIO": true,
	"ANCILLARY_NOT_AN_INDEPENDENT_PORTFOLIO": true,
}
var priceCounterKeys = []string{"saved_events", "resolved_clock_events", "outside_ticker_scope", "no_daily_reference_events",
	"partial_reference_windows", "different_tick_windows", "unknown_price_basis_events", "missing_or_invalid_price_events",
	"compared_price_events", "on_grid_literal_events", "binary64_representation_uncertain_events", "off_grid_literal_events"}
var exactReviewPrice = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+)?(?:[Ee][+-]?[0-9]{1,2})?$`)

type priceBasis struct {
	Kind     string `json:"kind"`
	Producer string `json:"producer_sha256"`
	Numeric  string `json:"numeric_basis"`
	Journal  string `json:"journal_basis"`
}
type priceReviewFinding struct {
	Pointer        string      `json:"pointer"`
	EventPointer   string      `json:"event_pointer"`
	Ticker         string      `json:"ticker"`
	Action         string      `json:"action"`
	Shares         int         `json:"shares"`
	Price          string      `json:"price_literal"`
	Tick           string      `json:"observed_tick"`
	Ratio          string      `json:"price_in_tick_units"`
	Classification string      `json:"classification"`
	Begin          string      `json:"begin"`
	End            *string     `json:"end"`
	Clock          string      `json:"clock_evidence"`
	Basis          *priceBasis `json:"price_basis"`
	ExecutionMode  *bool       `json:"execution_mode_attested"`
	FullDay        *bool       `json:"full_day_validity_attested"`
	Historical     *bool       `json:"historical_availability_attested"`
	Monetary       *bool       `json:"monetary_correction_inferred"`
	References     []struct {
		ID       string `json:"id"`
		Ticker   string `json:"ticker"`
		Tick     string `json:"tick"`
		Currency string `json:"currency"`
	} `json:"references"`
}
type researchPriceReviewRecord struct {
	lotReviewAuthority
	ID             string                 `json:"id"`
	Kind           string                 `json:"kind"`
	NativeID       string                 `json:"native_id"`
	Cycle          string                 `json:"cycle"`
	Canonical      bool                   `json:"canonical_portfolio"`
	OriginalStatus string                 `json:"original_status"`
	OriginalSHA256 string                 `json:"original_record_sha256"`
	Status         string                 `json:"status"`
	Result         *researchArchiveResult `json:"result"`
	Counts         map[string]int         `json:"counts"`
	Clocks         map[string]int         `json:"clock_evidence"`
	Journal        string                 `json:"journal_evidence"`
	Basis          *priceBasis            `json:"price_basis"`
	Findings       []priceReviewFinding   `json:"findings"`
	Gaps           []string               `json:"gaps"`
	Uncertain      []struct {
		Reason string `json:"reason"`
	} `json:"uncertain"`
	raw json.RawMessage
}
type researchPriceReview struct {
	researchLotReview        // Common read-only review envelope, never a lot-review replacement.
	PolicySHA         string `json:"price_policy_sha256"`
}

func priceReviewStatus(row researchPriceReviewRecord) string {
	c := row.Counts
	switch {
	case len(row.Findings) > 0:
		return "PRICE_REVIEW_REQUIRED"
	case len(row.Gaps) > 0 || c["missing_or_invalid_price_events"] > 0:
		return "PRICE_EVIDENCE_INCOMPLETE"
	case c["unknown_price_basis_events"] > 0:
		return "PRICE_BASIS_UNATTESTED"
	case c["partial_reference_windows"] > 0 || c["different_tick_windows"] > 0 || c["compared_price_events"] > 0 && c["no_daily_reference_events"] > 0:
		return "DAILY_PRICE_REFERENCE_PARTIAL_COVERAGE"
	case c["binary64_representation_uncertain_events"] > 0:
		return "BINARY64_REPRESENTATION_UNCERTAIN"
	case c["compared_price_events"] > 0:
		return "NO_PRICE_MISMATCH_IN_REVIEW_SCOPE"
	case c["saved_events"] == 0:
		return "NO_SAVED_PRICE_EVENTS"
	default:
		return "NO_COMPARABLE_DAILY_OBSERVATIONS"
	}
}

func priceFindingValid(f priceReviewFinding, row researchPriceReviewRecord) bool {
	if !archiveFalse(f.ExecutionMode) || !archiveFalse(f.FullDay) || !archiveFalse(f.Historical) || !archiveFalse(f.Monetary) || f.Shares <= 0 || (f.Ticker != "SBER" && f.Ticker != "GAZP" && f.Ticker != "LKOH") || (f.Action != "ENTRY" && f.Action != "EXIT") || row.Clocks[f.Clock] < 1 || f.Classification != "REPORTED_SINGLE_SCENARIO_PRICE_OFF_OBSERVED_TICK" {
		return false
	}
	for _, value := range []string{f.Pointer, f.EventPointer} {
		if !strings.HasPrefix(value, "/") || len(value) > 512 {
			return false
		}
	}
	for _, value := range []string{f.Price, f.Tick} {
		if len(value) > 80 || !exactReviewPrice.MatchString(value) {
			return false
		}
	}
	price, pok := new(big.Rat).SetString(f.Price)
	tick, tok := new(big.Rat).SetString(f.Tick)
	if !pok || !tok || price.Sign() <= 0 || tick.Sign() <= 0 {
		return false
	}
	ratio := new(big.Rat).Quo(price, tick)
	if ratio.IsInt() || ratio.RatString() != f.Ratio {
		return false
	}
	begin, err := time.Parse(time.RFC3339Nano, f.Begin)
	if err != nil || begin.Year() < 2000 {
		return false
	}
	if f.End == nil {
		if f.Clock == "EXPLICIT_WINDOW" {
			return false
		}
	} else {
		end, err := time.Parse(time.RFC3339Nano, *f.End)
		if err != nil || !end.After(begin) || f.Clock != "EXPLICIT_WINDOW" {
			return false
		}
	}
	expected := priceBasis{"SINGLE_SIMULATED_FILL_EX_COMMISSION", "9ef140cb1d29ba6b07528d63419f55d67aeaffe84e7ee65f8e11546a887f8590", "BINARY64_SERIALIZED_AS_JSON", "SAVED_FILL_EVENT"}
	if row.Kind == "LEGACY_PORTFOLIO" {
		expected = priceBasis{"SINGLE_MODEL_PRICE_AT_CLOSED_TRADE_ENDPOINT", "387b330fcbd3240453535f9b3f7ec29e054c76121614abb31c2cee4e19488962", "BINARY64_SERIALIZED_AS_JSON", "CLOSED_TRADE_ENDPOINTS_ONLY"}
	}
	if f.Basis == nil || row.Basis == nil || *f.Basis != expected || *row.Basis != expected || len(f.References) == 0 {
		return false
	}
	for _, ref := range f.References {
		if !strings.HasPrefix(ref.ID, "MDR-") || !validResearchHash(strings.TrimPrefix(ref.ID, "MDR-")) || ref.Ticker != f.Ticker || ref.Tick != f.Tick || ref.Currency != "RUB" {
			return false
		}
	}
	return true
}

func loadResearchPriceReview(source researchArchiveSource, indexSHA string, originals []researchArchiveRecord) (researchPriceReview, map[string]researchPriceReviewRecord, error) {
	var doc researchPriceReview
	bad := fmt.Errorf("price review unavailable")
	raw, err := readExecutionReview(source)
	if err != nil || json.Unmarshal(raw, &doc) != nil {
		return doc, nil, bad
	}
	if doc.Schema != "archive-price-parameter-review-v1" || doc.Scope != researchPriceReviewScope || doc.IndexSHA != indexSHA || doc.ReferenceSHA != researchPriceReferenceSHA256 || doc.DataID != researchPriceDataID || doc.PolicySHA != researchPricePolicySHA256 || !doc.lotReviewAuthority.valid() || doc.Runs == nil || *doc.Runs != 0 || doc.RecordCount != len(originals) || len(doc.Records) != len(originals) || len(doc.Limitations) == 0 {
		return doc, nil, bad
	}
	// Derived view counters must never be initialized by fields in a JSON file.
	doc.ComparedFills, doc.ComparedEndpoints, doc.ComparedRecords = 0, 0, 0
	byID := map[string]researchArchiveRecord{}
	for _, row := range originals {
		byID[row.ID] = row
	}
	rows := map[string]researchPriceReviewRecord{}
	totals, statuses := map[string]int{}, map[string]int{}
	results := map[researchArchiveResult]bool{}
	completed, canonical, affected, affectedCanonical, findings := 0, 0, 0, 0, 0
	for _, raw := range doc.Records {
		var row researchPriceReviewRecord
		if json.Unmarshal(raw, &row) != nil {
			return doc, nil, bad
		}
		original, found := byID[row.ID]
		_, duplicate := rows[row.ID]
		if !found || duplicate || !row.lotReviewAuthority.valid() || row.Kind != original.Kind || row.Canonical != original.Canonical || row.OriginalStatus != original.Status || row.OriginalSHA256 != original.RecordSHA256 || !priceReviewStatuses[row.Status] {
			return doc, nil, bad
		}
		if row.Canonical {
			canonical++
		}
		target := row.Kind == "PY_PORTFOLIO_ATTEMPT" || row.Kind == "GO_BASKET" || row.Kind == "LEGACY_PORTFOLIO"
		if target && original.Result != nil {
			if row.Result == nil || *row.Result != *original.Result || row.NativeID != original.NativeID || row.Cycle != original.Cycle || len(row.Counts) != len(priceCounterKeys) {
				return doc, nil, bad
			}
			c := row.Counts
			for _, key := range priceCounterKeys {
				n, ok := c[key]
				if !ok || n < 0 || n > 1<<30 {
					return doc, nil, bad
				}
				if n > 0 {
					totals[key] += n
				}
			}
			partition := 0
			for _, key := range []string{"outside_ticker_scope", "no_daily_reference_events", "partial_reference_windows", "different_tick_windows", "unknown_price_basis_events", "missing_or_invalid_price_events", "compared_price_events"} {
				partition += c[key]
			}
			if c["resolved_clock_events"] > c["saved_events"] || c["resolved_clock_events"] != partition || c["compared_price_events"] != c["on_grid_literal_events"]+c["off_grid_literal_events"]+c["binary64_representation_uncertain_events"] || len(row.Findings) != c["off_grid_literal_events"] || c["resolved_clock_events"] != c["saved_events"] && len(row.Gaps) == 0 {
				return doc, nil, bad
			}
			clockTotal := 0
			for key, n := range row.Clocks {
				if n < 0 || (key != "EXPLICIT_WINDOW" && key != "REPORTED_POINT_CLOCK_ONLY" && key != "CLOSED_TRADE_ENDPOINT_ONLY" && key != "BAR_BEGIN_POINT_ONLY") {
					return doc, nil, bad
				}
				clockTotal += n
			}
			if clockTotal != c["resolved_clock_events"] {
				return doc, nil, bad
			}
			for _, gap := range row.Gaps {
				if gap == "" {
					return doc, nil, bad
				}
			}
			for _, finding := range row.Findings {
				if !priceFindingValid(finding, row) {
					return doc, nil, bad
				}
			}
			uncertain := map[string]int{}
			for _, u := range row.Uncertain {
				if u.Reason != "MISSING_DAILY_OBSERVATION" && u.Reason != "DIFFERENT_OBSERVED_TICKS" && u.Reason != "SAME_BINARY64_AS_NEARBY_GRID_UNCERTAIN" {
					return doc, nil, bad
				}
				uncertain[u.Reason]++
			}
			if uncertain["MISSING_DAILY_OBSERVATION"] != c["partial_reference_windows"] || uncertain["DIFFERENT_OBSERVED_TICKS"] != c["different_tick_windows"] || uncertain["SAME_BINARY64_AS_NEARBY_GRID_UNCERTAIN"] != c["binary64_representation_uncertain_events"] || row.Status != priceReviewStatus(row) || row.Journal != map[string]string{"PY_PORTFOLIO_ATTEMPT": "PY_REPORTED_FILL_CLOCKS", "GO_BASKET": "GO_EVENT_JOURNALS", "LEGACY_PORTFOLIO": "LEGACY_CLOSED_TRADE_ENDPOINTS_ONLY"}[row.Kind] {
				return doc, nil, bad
			}
			completed++
			findings += len(row.Findings)
			results[*row.Result] = true
			if c["compared_price_events"] > 0 {
				doc.ComparedRecords++
			}
			if row.Kind == "LEGACY_PORTFOLIO" {
				doc.ComparedEndpoints += c["compared_price_events"]
			} else {
				doc.ComparedFills += c["compared_price_events"]
			}
		} else {
			expected := "ANCILLARY_NOT_AN_INDEPENDENT_PORTFOLIO"
			switch {
			case target:
				expected = "NO_COMPLETED_RESULT"
			case row.Kind == "LEGACY_TRAINING_FOLD_SUMMARY":
				expected = "SUMMARY_WITHOUT_FILL_LEDGER"
			case row.Kind == "LEGACY_PORTFOLIO_DAILY_NOT_INTRADAY" || row.Kind == "LEGACY_EVENT_STUDY_NOT_PORTFOLIO":
				expected = "NOT_AN_INTRADAY_PORTFOLIO"
			}
			if row.Status != expected || row.Counts != nil || row.Result != nil || row.Findings != nil {
				return doc, nil, bad
			}
		}
		if row.Status == "PRICE_REVIEW_REQUIRED" {
			affected++
			if row.Canonical {
				affectedCanonical++
			}
		}
		statuses[row.Status]++
		row.raw = raw
		rows[row.ID] = row
	}
	if !reflect.DeepEqual(totals, doc.Counts) || !reflect.DeepEqual(statuses, doc.Statuses) || doc.Completed != completed || doc.Canonical != canonical || doc.UniqueResults != len(results) || doc.Affected != affected || doc.AffectedCanonical != affectedCanonical || doc.Findings != findings {
		return doc, nil, bad
	}
	return doc, rows, nil
}

func unknownPriceReview(id string) map[string]any {
	return map[string]any{"id": id, "status": "UNKNOWN", "conditional_comparison_only": true, "training_eligible": false, "execution_authorized": false, "validated_oos": false, "live_authorized": false}
}
func priceReviewSummary(source researchArchiveSource, doc researchPriceReview, available bool) map[string]any {
	result := lotReviewSummary(source, doc.researchLotReview, available)
	if !available {
		result["errorCode"] = "PRICE_REVIEW_UNAVAILABLE"
	} else {
		result["pricePolicySHA256"] = doc.PolicySHA
	}
	return result
}

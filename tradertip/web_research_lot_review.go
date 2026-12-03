package main

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"time"
)

const researchLotReviewPath = "research/archive-lot-review-step-2026-11-05/audit02/review.json"
const researchLotReviewSHA256 = "f3382af73111c9f25c569621c8b27712ee96741487b3ecbf9b2928c76a2bda01"
const researchLotReferenceSHA256 = "aab1aba382c4a3b2c795768eb2f4997041396fa228fccef43bbf0612b6981729"
const researchLotDataID = "abe9742cf936111082e37d0473b31fa8019326dbf236bfdf03ac9371e305abec"
const researchLotReviewScope = "conditional_saved_quantities_vs_observed_calendar_days_only"

var lotReviewStatuses = map[string]bool{
	"LOT_REVIEW_REQUIRED": true, "CLOCK_OR_LEDGER_EVIDENCE_INCOMPLETE": true,
	"LOT_REFERENCE_WINDOW_AMBIGUOUS": true, "DAILY_REFERENCE_PARTIAL_COVERAGE": true,
	"NO_QUANTITY_MISMATCH_IN_REVIEW_SCOPE": true, "NO_SAVED_EXECUTIONS": true,
	"NO_COMPARABLE_DAILY_OBSERVATIONS": true, "NO_COMPLETED_RESULT": true,
	"SUMMARY_WITHOUT_FILL_LEDGER": true, "NOT_AN_INTRADAY_PORTFOLIO": true,
	"ANCILLARY_NOT_AN_INDEPENDENT_PORTFOLIO": true,
}

var lotCounterKeys = []string{"saved_events", "resolved_events", "quantity_compared_events", "outside_ticker_scope",
	"no_daily_reference_events", "partial_reference_windows", "different_lot_windows"}

type lotReviewAuthority struct {
	Conditional *bool `json:"conditional_comparison_only"`
	Training    *bool `json:"training_eligible"`
	Execution   *bool `json:"execution_authorized"`
	OOS         *bool `json:"validated_oos"`
	Live        *bool `json:"live_authorized"`
}

func (a lotReviewAuthority) valid() bool {
	return a.Conditional != nil && *a.Conditional && archiveFalse(a.Training) && archiveFalse(a.Execution) && archiveFalse(a.OOS) && archiveFalse(a.Live)
}

type lotReviewFinding struct {
	Pointer        string  `json:"pointer"`
	Ticker         string  `json:"ticker"`
	Shares         int     `json:"shares"`
	Lot            int     `json:"observed_lot"`
	Remainder      int     `json:"remainder"`
	Begin          string  `json:"begin"`
	End            *string `json:"end"`
	Clock          string  `json:"clock_evidence"`
	Basis          string  `json:"quantity_basis"`
	Classification string  `json:"classification"`
	ExecutionMode  *bool   `json:"execution_mode_attested"`
	FullDay        *bool   `json:"full_day_validity_attested"`
	Historical     *bool   `json:"historical_availability_attested"`
	Monetary       *bool   `json:"monetary_correction_inferred"`
	References     []struct {
		ID       string `json:"id"`
		Ticker   string `json:"ticker"`
		Lot      int    `json:"lot"`
		Currency string `json:"currency"`
	} `json:"references"`
}

func lotFindingValid(f lotReviewFinding, kind string, clocks map[string]int) bool {
	if f.Shares <= 0 || f.Lot <= 0 || f.Remainder <= 0 || f.Remainder != f.Shares%f.Lot || !strings.HasPrefix(f.Pointer, "/") || len(f.Pointer) > 512 || f.Ticker == "" || len(f.Ticker) > 32 || clocks[f.Clock] < 1 || f.Classification != "REPORTED_QUANTITY_NOT_MULTIPLE_OF_OBSERVED_LOT" || !archiveFalse(f.ExecutionMode) || !archiveFalse(f.FullDay) || !archiveFalse(f.Historical) || !archiveFalse(f.Monetary) {
		return false
	}
	basis := "SAVED_FILL_EVENT"
	if kind == "LEGACY_PORTFOLIO" {
		basis = "CLOSED_TRADE_AGGREGATE"
	}
	begin, err := time.Parse(time.RFC3339Nano, f.Begin)
	if f.Basis != basis || err != nil || begin.Year() < 2000 {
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
	if len(f.References) == 0 {
		return false
	}
	for _, r := range f.References {
		if !strings.HasPrefix(r.ID, "MDR-") || !validResearchHash(strings.TrimPrefix(r.ID, "MDR-")) || r.Ticker != f.Ticker || r.Lot != f.Lot || r.Currency != "RUB" {
			return false
		}
	}
	return true
}

type lotUncertainWindow struct {
	Pointer  string   `json:"pointer"`
	Reason   string   `json:"reason"`
	Begin    string   `json:"begin"`
	End      string   `json:"end"`
	Observed []string `json:"observed_days"`
	Missing  []string `json:"missing_days"`
}

type researchLotReviewRecord struct {
	lotReviewAuthority
	ID             string                 `json:"id"`
	Kind           string                 `json:"kind"`
	Canonical      bool                   `json:"canonical_portfolio"`
	OriginalStatus string                 `json:"original_status"`
	OriginalSHA256 string                 `json:"original_record_sha256"`
	Status         string                 `json:"status"`
	Published      []string               `json:"published_ids"`
	Result         *researchArchiveResult `json:"result"`
	Counts         map[string]int         `json:"counts"`
	Clocks         map[string]int         `json:"clock_evidence"`
	Journal        string                 `json:"journal_evidence"`
	Findings       []lotReviewFinding     `json:"findings"`
	Gaps           []string               `json:"gaps"`
	Windows        []lotUncertainWindow   `json:"uncertain_windows"`
	raw            json.RawMessage
}

func lotReviewStatus(row researchLotReviewRecord) string {
	c := row.Counts
	switch {
	case len(row.Findings) > 0:
		return "LOT_REVIEW_REQUIRED"
	case len(row.Gaps) > 0:
		return "CLOCK_OR_LEDGER_EVIDENCE_INCOMPLETE"
	case c["different_lot_windows"] > 0:
		return "LOT_REFERENCE_WINDOW_AMBIGUOUS"
	case c["partial_reference_windows"] > 0 || c["quantity_compared_events"] > 0 && c["no_daily_reference_events"] > 0:
		return "DAILY_REFERENCE_PARTIAL_COVERAGE"
	case c["quantity_compared_events"] > 0:
		return "NO_QUANTITY_MISMATCH_IN_REVIEW_SCOPE"
	case c["saved_events"] == 0:
		return "NO_SAVED_EXECUTIONS"
	default:
		return "NO_COMPARABLE_DAILY_OBSERVATIONS"
	}
}

type researchLotReview struct {
	lotReviewAuthority
	Schema                                            string            `json:"schema"`
	Scope                                             string            `json:"scope"`
	IndexSHA                                          string            `json:"index_sha256"`
	ReferenceSHA                                      string            `json:"reference_sha256"`
	DataID                                            string            `json:"reference_data_id"`
	RecordCount                                       int               `json:"record_count"`
	Completed                                         int               `json:"completed_portfolio_records"`
	UniqueResults                                     int               `json:"unique_result_files"`
	Canonical                                         int               `json:"canonical_portfolio_records"`
	Affected                                          int               `json:"affected_portfolio_records"`
	AffectedCanonical                                 int               `json:"affected_canonical_records"`
	Findings                                          int               `json:"findings"`
	Counts                                            map[string]int    `json:"counts"`
	Statuses                                          map[string]int    `json:"statuses"`
	Records                                           []json.RawMessage `json:"records"`
	Limitations                                       []string          `json:"limitations"`
	Runs                                              *int              `json:"new_financial_runs"`
	ComparedFills, ComparedEndpoints, ComparedRecords int
}

func loadResearchLotReview(source researchArchiveSource, indexSHA string, originals []researchArchiveRecord) (researchLotReview, map[string]researchLotReviewRecord, error) {
	var doc researchLotReview
	bad := fmt.Errorf("lot review unavailable")
	raw, err := readExecutionReview(source)
	if err != nil || json.Unmarshal(raw, &doc) != nil {
		return doc, nil, bad
	}
	if doc.Schema != "archive-lot-review-v1" || doc.Scope != researchLotReviewScope || doc.IndexSHA != indexSHA || doc.ReferenceSHA != researchLotReferenceSHA256 || doc.DataID != researchLotDataID || !doc.lotReviewAuthority.valid() || doc.Runs == nil || *doc.Runs != 0 || doc.RecordCount != len(originals) || len(doc.Records) != len(originals) || len(doc.Limitations) == 0 {
		return doc, nil, bad
	}
	byID := map[string]researchArchiveRecord{}
	for _, row := range originals {
		byID[row.ID] = row
	}
	rows := map[string]researchLotReviewRecord{}
	totals, statuses, results := map[string]int{}, map[string]int{}, map[researchArchiveResult]bool{}
	completed, canonical, affected, affectedCanonical, findings := 0, 0, 0, 0, 0
	for _, raw := range doc.Records {
		var row researchLotReviewRecord
		if json.Unmarshal(raw, &row) != nil {
			return doc, nil, bad
		}
		original, found := byID[row.ID]
		if _, duplicate := rows[row.ID]; !found || duplicate || !row.lotReviewAuthority.valid() || row.Kind != original.Kind || row.Canonical != original.Canonical || row.OriginalStatus != original.Status || row.OriginalSHA256 != original.RecordSHA256 || !lotReviewStatuses[row.Status] {
			return doc, nil, bad
		}
		if row.Canonical {
			canonical++
		}
		target := row.Kind == "PY_PORTFOLIO_ATTEMPT" || row.Kind == "GO_BASKET" || row.Kind == "LEGACY_PORTFOLIO"
		if target && original.Result != nil {
			if row.Result == nil || *row.Result != *original.Result || !reflect.DeepEqual(row.Published, original.PublishedIDs) || len(row.Counts) != len(lotCounterKeys) {
				return doc, nil, bad
			}
			for _, key := range lotCounterKeys {
				n, ok := row.Counts[key]
				if !ok || n < 0 || n > 1<<30 {
					return doc, nil, bad
				}
				if n > 0 {
					totals[key] += n
				}
			}
			c := row.Counts
			if c["resolved_events"] > c["saved_events"] || c["resolved_events"] != c["quantity_compared_events"]+c["outside_ticker_scope"]+c["no_daily_reference_events"]+c["partial_reference_windows"]+c["different_lot_windows"] || c["resolved_events"] != c["saved_events"] && len(row.Gaps) == 0 || len(row.Findings) > c["quantity_compared_events"] {
				return doc, nil, bad
			}
			clockCount := 0
			for key, n := range row.Clocks {
				if n < 0 || (key != "EXPLICIT_WINDOW" && key != "REPORTED_POINT_CLOCK_ONLY" && key != "CLOSED_TRADE_ENDPOINT_ONLY" && key != "BAR_BEGIN_POINT_ONLY") {
					return doc, nil, bad
				}
				clockCount += n
			}
			if clockCount != c["resolved_events"] {
				return doc, nil, bad
			}
			for _, gap := range row.Gaps {
				if gap == "" {
					return doc, nil, bad
				}
			}
			for _, f := range row.Findings {
				if !lotFindingValid(f, row.Kind, row.Clocks) {
					return doc, nil, bad
				}
			}
			partial, different := 0, 0
			for _, window := range row.Windows {
				begin, e1 := time.Parse(time.RFC3339Nano, window.Begin)
				end, e2 := time.Parse(time.RFC3339Nano, window.End)
				if e1 != nil || e2 != nil || !end.After(begin) || !strings.HasPrefix(window.Pointer, "/") || len(window.Observed) == 0 {
					return doc, nil, bad
				}
				switch window.Reason {
				case "MISSING_OBSERVATION_INSIDE_WINDOW":
					if len(window.Missing) == 0 {
						return doc, nil, bad
					}
					partial++
				case "DIFFERENT_OBSERVED_LOTS_INSIDE_WINDOW":
					if len(window.Missing) != 0 {
						return doc, nil, bad
					}
					different++
				default:
					return doc, nil, bad
				}
			}
			journal := map[string]string{"PY_PORTFOLIO_ATTEMPT": "PY_REPORTED_FILL_CLOCKS", "GO_BASKET": "GO_EVENT_JOURNALS", "LEGACY_PORTFOLIO": "LEGACY_CLOSED_TRADE_ENDPOINTS_ONLY"}[row.Kind]
			if partial != c["partial_reference_windows"] || different != c["different_lot_windows"] || row.Journal != journal || row.Status != lotReviewStatus(row) {
				return doc, nil, bad
			}
			completed++
			findings += len(row.Findings)
			results[*row.Result] = true
			if c["quantity_compared_events"] > 0 {
				doc.ComparedRecords++
			}
			if row.Kind == "LEGACY_PORTFOLIO" {
				doc.ComparedEndpoints += c["quantity_compared_events"]
			} else {
				doc.ComparedFills += c["quantity_compared_events"]
			}
		} else {
			want := "ANCILLARY_NOT_AN_INDEPENDENT_PORTFOLIO"
			switch {
			case target:
				want = "NO_COMPLETED_RESULT"
			case row.Kind == "LEGACY_TRAINING_FOLD_SUMMARY":
				want = "SUMMARY_WITHOUT_FILL_LEDGER"
			case row.Kind == "LEGACY_PORTFOLIO_DAILY_NOT_INTRADAY" || row.Kind == "LEGACY_EVENT_STUDY_NOT_PORTFOLIO":
				want = "NOT_AN_INTRADAY_PORTFOLIO"
			}
			if row.Status != want || row.Counts != nil || row.Result != nil || len(row.Findings) != 0 {
				return doc, nil, bad
			}
		}
		if row.Status == "LOT_REVIEW_REQUIRED" {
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

func unknownLotReview(id string) map[string]any {
	return map[string]any{"id": id, "status": "UNKNOWN", "conditional_comparison_only": true, "training_eligible": false, "execution_authorized": false, "validated_oos": false, "live_authorized": false}
}

func lotReviewSummary(source researchArchiveSource, doc researchLotReview, available bool) map[string]any {
	result := map[string]any{"available": available, "readOnly": true, "conditionalComparisonOnly": true, "trainingEligible": false, "executionAuthorized": false, "validatedOOS": false, "liveApproved": false, "independentlyAttested": false, "newFinancialRuns": 0}
	if !available {
		result["status"] = "UNKNOWN"
		result["errorCode"] = "LOT_REVIEW_UNAVAILABLE"
		return result
	}
	result["schema"], result["scope"] = doc.Schema, doc.Scope
	result["sha256"], result["indexSHA256"], result["referenceSHA256"], result["referenceDataID"] = source.sha256, doc.IndexSHA, doc.ReferenceSHA, doc.DataID
	result["recordCount"], result["completedPortfolioRecords"], result["canonicalPortfolioRecords"] = doc.RecordCount, doc.Completed, doc.Canonical
	result["affectedPortfolioRecords"], result["affectedCanonicalRecords"], result["findings"] = doc.Affected, doc.AffectedCanonical, doc.Findings
	result["counts"], result["statuses"], result["limitations"] = doc.Counts, doc.Statuses, doc.Limitations
	result["comparedFillEvents"], result["comparedLegacyEndpoints"], result["comparedRecords"] = doc.ComparedFills, doc.ComparedEndpoints, doc.ComparedRecords
	return result
}

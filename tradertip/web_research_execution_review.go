package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"tradertip/internal/strictjson"
)

// This is evidence about saved results, never a strategy or trading release.
const researchExecutionReviewPath = "research/archive-execution-review-step-2026-11-05/audit01/review.json"
const researchExecutionReviewSHA256 = "e2a3321246e46a1bd48fda2ec8e82c6e62e5f4c52321e4b2a3bc1bd4a7283414"
const researchExecutionReviewScope = "saved_execution_clocks_in_four_declared_2024_main_sessions_only"
const researchExecutionCalendarSHA256 = "2ad550fb79ea13977f0a1d04725e23ae28e664916d69a19f827e7a5bf8df56a6"

var executionReviewStatuses = map[string]bool{
	"REVIEW_REQUIRED": true, "CLOCK_EVIDENCE_INCOMPLETE": true, "NO_MATCH_IN_REVIEW_SCOPE": true,
	"NO_COMPLETED_RESULT": true, "SUMMARY_WITHOUT_FILL_LEDGER": true,
	"NOT_AN_INTRADAY_PORTFOLIO": true, "ANCILLARY_NOT_AN_INDEPENDENT_PORTFOLIO": true,
}

type researchArchiveResult struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
}

type executionRestriction struct {
	Day   string `json:"day"`
	From  string `json:"from_time"`
	Until string `json:"until_time"`
	Mode  string `json:"mode"`
}

type executionReviewFinding struct {
	Pointer        string                 `json:"pointer"`
	Ticker         string                 `json:"ticker"`
	Action         string                 `json:"action"`
	Shares         int                    `json:"shares"`
	Begin          string                 `json:"begin"`
	End            *string                `json:"end"`
	ClockEvidence  string                 `json:"clock_evidence"`
	Classification string                 `json:"classification"`
	Restrictions   []executionRestriction `json:"restrictions"`
}

type researchExecutionReviewRecord struct {
	ID             string                   `json:"id"`
	Kind           string                   `json:"kind"`
	Canonical      bool                     `json:"canonical_portfolio"`
	PublishedIDs   []string                 `json:"published_ids"`
	OriginalStatus string                   `json:"original_status"`
	OriginalSHA256 string                   `json:"original_record_sha256"`
	Status         string                   `json:"status"`
	Coverage       string                   `json:"coverage"`
	Saved          *int                     `json:"saved_events"`
	Resolved       *int                     `json:"resolved_events"`
	ClockEvidence  map[string]int           `json:"clock_evidence"`
	Findings       []executionReviewFinding `json:"findings"`
	Gaps           []string                 `json:"gaps"`
	Result         *researchArchiveResult   `json:"result"`
	Training       *bool                    `json:"training_eligible"`
	ValidatedOOS   *bool                    `json:"validated_oos"`
	LiveApproved   *bool                    `json:"live_authorized"`
	raw            json.RawMessage
}

type researchExecutionReview struct {
	Schema            string            `json:"schema"`
	Scope             string            `json:"scope"`
	IndexSHA256       string            `json:"index_sha256"`
	CalendarSHA256    string            `json:"calendar_sha256"`
	RecordCount       int               `json:"record_count"`
	Completed         int               `json:"completed_portfolio_records"`
	UniqueResults     int               `json:"unique_result_files"`
	Canonical         int               `json:"canonical_portfolio_records"`
	Affected          int               `json:"affected_portfolio_records"`
	AffectedCanonical int               `json:"affected_canonical_records"`
	AffectedPublished int               `json:"affected_published_records"`
	Saved             int               `json:"saved_events"`
	Resolved          int               `json:"resolved_events"`
	Statuses          map[string]int    `json:"statuses"`
	Records           []json.RawMessage `json:"records"`
	Limitations       []string          `json:"limitations"`
	FinancialRuns     *int              `json:"new_financial_runs"`
	Training          *bool             `json:"training_eligible"`
	Attested          *bool             `json:"independently_attested"`
	ValidatedOOS      *bool             `json:"validated_oos"`
	LiveApproved      *bool             `json:"live_authorized"`
}

func readExecutionReview(source researchArchiveSource) ([]byte, error) {
	bad := fmt.Errorf("execution review unavailable")
	abs, err := filepath.Abs(source.path)
	if err != nil || !validResearchHash(source.sha256) {
		return nil, bad
	}
	for p := abs; ; p = filepath.Dir(p) {
		info, err := os.Lstat(p)
		if err != nil || info.Mode()&os.ModeSymlink != 0 || (p == abs && !info.Mode().IsRegular()) {
			return nil, bad
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	f, err := os.Open(abs)
	if err != nil {
		return nil, bad
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 4<<20 {
		return nil, bad
	}
	raw, err := io.ReadAll(io.LimitReader(f, (4<<20)+1))
	digest := sha256.Sum256(raw)
	if err != nil || len(raw) > 4<<20 || hex.EncodeToString(digest[:]) != source.sha256 || strictjson.Check(raw) != nil {
		return nil, bad
	}
	return raw, nil
}

func executionFindingValid(f executionReviewFinding, evidence map[string]int) bool {
	begin, err := time.Parse(time.RFC3339Nano, f.Begin)
	if err != nil || begin.Year() < 2000 || f.Shares <= 0 || f.Ticker == "" || len(f.Ticker) > 32 || len(f.Pointer) > 512 || !strings.HasPrefix(f.Pointer, "/") || evidence[f.ClockEvidence] < 1 || len(f.Restrictions) == 0 {
		return false
	}
	end := begin
	if f.End != nil {
		end, err = time.Parse(time.RFC3339Nano, *f.End)
		if err != nil || !end.After(begin) || f.ClockEvidence != "EXPLICIT_WINDOW" || f.Classification != "SOURCE_WINDOW_OVERLAP" {
			return false
		}
	} else if f.ClockEvidence == "EXPLICIT_WINDOW" || f.Classification != "REPORTED_POINT_IN_UNSUPPORTED_INTERVAL" {
		return false
	}
	msk := time.FixedZone("MSK", 3*60*60)
	for _, block := range f.Restrictions {
		if block.Day != "2024-02-13" && block.Day != "2024-02-14" && block.Day != "2024-08-14" && block.Day != "2024-11-07" {
			return false
		}
		from, e1 := time.Parse(time.RFC3339Nano, block.From)
		until, e2 := time.Parse(time.RFC3339Nano, block.Until)
		lo, e3 := time.ParseInLocation("2006-01-02 15:04", block.Day+" 10:00", msk)
		if e1 != nil || e2 != nil || e3 != nil || !until.After(from) || from.Before(lo) || until.After(lo.Add(8*time.Hour)) || block.Mode == "" || block.Mode == "CONTINUOUS" {
			return false
		}
		if f.End == nil && (begin.Before(from) || !begin.Before(until)) || f.End != nil && (!begin.Before(until) || !end.After(from)) {
			return false
		}
	}
	return true
}

func loadResearchExecutionReview(source researchArchiveSource, indexSHA string, originals []researchArchiveRecord) (researchExecutionReview, map[string]researchExecutionReviewRecord, error) {
	var doc researchExecutionReview
	bad := fmt.Errorf("execution review unavailable")
	raw, err := readExecutionReview(source)
	if err != nil || json.Unmarshal(raw, &doc) != nil {
		return doc, nil, bad
	}
	if doc.Schema != "archive-execution-review-v1" || doc.Scope != researchExecutionReviewScope || doc.IndexSHA256 != indexSHA || doc.CalendarSHA256 != researchExecutionCalendarSHA256 || !archiveFalse(doc.Training) || !archiveFalse(doc.Attested) || !archiveFalse(doc.ValidatedOOS) || !archiveFalse(doc.LiveApproved) || doc.FinancialRuns == nil || *doc.FinancialRuns != 0 || doc.RecordCount != len(originals) || len(doc.Records) != len(originals) || len(doc.Limitations) == 0 {
		return doc, nil, bad
	}
	byID := make(map[string]researchArchiveRecord, len(originals))
	for _, row := range originals {
		byID[row.ID] = row
	}
	rows := make(map[string]researchExecutionReviewRecord, len(originals))
	counts, results := map[string]int{}, map[researchArchiveResult]bool{}
	completed, canonical, affected, affectedCanonical, affectedPublished, saved, resolved := 0, 0, 0, 0, 0, 0, 0
	for _, raw := range doc.Records {
		var row researchExecutionReviewRecord
		if json.Unmarshal(raw, &row) != nil {
			return doc, nil, bad
		}
		original, found := byID[row.ID]
		if _, duplicate := rows[row.ID]; !found || duplicate || row.Kind != original.Kind || row.Canonical != original.Canonical || row.OriginalStatus != original.Status || row.OriginalSHA256 != original.RecordSHA256 || !archiveFalse(row.Training) || !archiveFalse(row.ValidatedOOS) || !archiveFalse(row.LiveApproved) || !executionReviewStatuses[row.Status] {
			return doc, nil, bad
		}
		if row.Canonical {
			canonical++
		}
		target := row.Kind == "PY_PORTFOLIO_ATTEMPT" || row.Kind == "GO_BASKET" || row.Kind == "LEGACY_PORTFOLIO"
		if target && original.Result != nil {
			if row.Result == nil || *row.Result != *original.Result || row.Saved == nil || row.Resolved == nil || *row.Saved < 0 || *row.Resolved < 0 || *row.Resolved > *row.Saved || row.Coverage == "" || !reflect.DeepEqual(row.PublishedIDs, original.PublishedIDs) {
				return doc, nil, bad
			}
			clockCount := 0
			for key, n := range row.ClockEvidence {
				if n < 0 || (key != "EXPLICIT_WINDOW" && key != "REPORTED_POINT_CLOCK_ONLY" && key != "CLOSED_TRADE_ENDPOINT_ONLY" && key != "BAR_BEGIN_POINT_ONLY") {
					return doc, nil, bad
				}
				clockCount += n
			}
			if clockCount != *row.Resolved || len(row.Findings) > *row.Resolved {
				return doc, nil, bad
			}
			for _, finding := range row.Findings {
				if !executionFindingValid(finding, row.ClockEvidence) {
					return doc, nil, bad
				}
			}
			want := "NO_MATCH_IN_REVIEW_SCOPE"
			if len(row.Gaps) > 0 {
				want = "CLOCK_EVIDENCE_INCOMPLETE"
			}
			if len(row.Findings) > 0 {
				want = "REVIEW_REQUIRED"
			}
			if row.Status != want || (*row.Resolved != *row.Saved && len(row.Gaps) == 0) {
				return doc, nil, bad
			}
			completed++
			results[*row.Result] = true
			saved += *row.Saved
			resolved += *row.Resolved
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
			if row.Status != want || row.Saved != nil || row.Resolved != nil || row.Result != nil || len(row.Findings) != 0 {
				return doc, nil, bad
			}
		}
		if row.Status == "REVIEW_REQUIRED" {
			affected++
			if row.Canonical {
				affectedCanonical++
			}
			if len(row.PublishedIDs) > 0 {
				affectedPublished++
			}
		}
		counts[row.Status]++
		row.raw = raw
		rows[row.ID] = row
	}
	if !reflect.DeepEqual(counts, doc.Statuses) || doc.Completed != completed || doc.UniqueResults != len(results) || doc.Canonical != canonical || doc.Affected != affected || doc.AffectedCanonical != affectedCanonical || doc.AffectedPublished != affectedPublished || doc.Saved != saved || doc.Resolved != resolved {
		return doc, nil, bad
	}
	return doc, rows, nil
}

func unknownExecutionReview(id string) map[string]any {
	return map[string]any{"id": id, "status": "UNKNOWN", "training_eligible": false, "validated_oos": false, "live_authorized": false}
}

func executionReviewSummary(source researchArchiveSource, doc researchExecutionReview, available bool) map[string]any {
	result := map[string]any{"available": available, "readOnly": true, "trainingEligible": false, "validatedOOS": false, "liveApproved": false, "independentlyAttested": false, "newFinancialRuns": 0}
	if !available {
		result["status"] = "UNKNOWN"
		result["errorCode"] = "REVIEW_UNAVAILABLE"
		return result
	}
	result["schema"], result["scope"] = doc.Schema, doc.Scope
	result["sha256"], result["indexSHA256"], result["calendarSHA256"] = source.sha256, doc.IndexSHA256, doc.CalendarSHA256
	result["recordCount"], result["completedPortfolioRecords"], result["canonicalPortfolioRecords"] = doc.RecordCount, doc.Completed, doc.Canonical
	result["affectedPortfolioRecords"], result["affectedCanonicalRecords"], result["affectedPublishedRecords"] = doc.Affected, doc.AffectedCanonical, doc.AffectedPublished
	result["statuses"], result["limitations"] = doc.Statuses, doc.Limitations
	result["savedEvents"], result["resolvedEvents"] = doc.Saved, doc.Resolved
	return result
}

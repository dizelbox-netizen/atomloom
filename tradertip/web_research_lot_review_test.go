package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func lotReviewTestSource(t *testing.T, mutate func(map[string]any)) researchArchiveSource {
	t.Helper()
	raw, err := os.ReadFile(researchLotReviewPath)
	if err != nil {
		t.Fatal(err)
	}
	if mutate != nil {
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		mutate(doc)
		raw, err = json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
	}
	folder, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(folder, "review.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(raw)
	return researchArchiveSource{path, hex.EncodeToString(digest[:])}
}

func TestResearchLotReviewExactScopeAndOriginalEvidence(t *testing.T) {
	_, originals, err := loadResearchArchive(researchArchiveSource{researchArchivePath, researchArchiveSHA256})
	if err != nil {
		t.Fatal(err)
	}
	doc, rows, err := loadResearchLotReview(researchArchiveSource{researchLotReviewPath, researchLotReviewSHA256}, researchArchiveSHA256, originals)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1692 || doc.Completed != 666 || doc.ComparedFills != 4643 || doc.ComparedEndpoints != 10 || doc.ComparedRecords != 11 || doc.Findings != 0 || doc.Statuses["DAILY_REFERENCE_PARTIAL_COVERAGE"] != 9 {
		t.Fatal("lot scope or quantity basis changed")
	}
	result := archiveRequest(t, &dashboard{}, "?lotReview=DAILY_REFERENCE_PARTIAL_COVERAGE&limit=2")
	meta := result["lotReview"].(map[string]any)
	if result["totalMatched"] != float64(9) || meta["sha256"] != researchLotReviewSHA256 || meta["referenceDataID"] != researchLotDataID || meta["conditionalComparisonOnly"] != true || meta["executionAuthorized"] != false || meta["comparedFillEvents"] != float64(4643) || meta["comparedLegacyEndpoints"] != float64(10) {
		t.Fatal("lot summary loses scope or grants authority")
	}
	byID := map[string]map[string]any{}
	for _, row := range originals {
		var value map[string]any
		if err := json.Unmarshal(row.raw, &value); err != nil {
			t.Fatal(err)
		}
		byID[row.ID] = value
	}
	for _, item := range result["items"].([]any) {
		row := item.(map[string]any)
		id := row["id"].(string)
		if !reflect.DeepEqual(row, byID[id]) {
			t.Fatal("overlay changed original metrics or status")
		}
		if result["lotReviews"].(map[string]any)[id].(map[string]any)["original_record_sha256"] != row["record_sha256"] {
			t.Fatal("lost original binding")
		}
	}
}

func TestResearchLotReviewCombinedFiltersAndPagination(t *testing.T) {
	d := &dashboard{}
	for query, want := range map[string]float64{
		"?lotReview=CLOCK_OR_LEDGER_EVIDENCE_INCOMPLETE":                                    64,
		"?lotReview=NO_COMPARABLE_DAILY_OBSERVATIONS":                                       467,
		"?lotReview=NO_SAVED_EXECUTIONS":                                                    126,
		"?lotReview=LOT_REVIEW_REQUIRED":                                                    0,
		"?lotReview=UNKNOWN":                                                                0,
		"?lotReview=DAILY_REFERENCE_PARTIAL_COVERAGE&view=canonical":                        9,
		"?lotReview=NO_COMPARABLE_DAILY_OBSERVATIONS&review=REVIEW_REQUIRED&view=canonical": 28,
	} {
		if got := archiveRequest(t, d, query)["totalMatched"]; got != want {
			t.Fatalf("%s: %v != %v", query, got, want)
		}
	}
	a := archiveRequest(t, d, "?lotReview=DAILY_REFERENCE_PARTIAL_COVERAGE&limit=2")
	b := archiveRequest(t, d, "?lotReview=DAILY_REFERENCE_PARTIAL_COVERAGE&limit=2&offset=2")
	if a["nextOffset"] != float64(2) || len(a["lotReviews"].(map[string]any)) != 2 {
		t.Fatal("wrong page size")
	}
	for _, item := range b["items"].([]any) {
		id := item.(map[string]any)["id"].(string)
		if a["lotReviews"].(map[string]any)[id] != nil || b["lotReviews"].(map[string]any)[id] == nil {
			t.Fatal("overlay crossed page boundary")
		}
	}
}

func TestResearchLotReviewUnavailablePreservesArchiveAndSessionReview(t *testing.T) {
	source := lotReviewTestSource(t, nil)
	raw, _ := os.ReadFile(source.path)
	if err := os.WriteFile(source.path, append(raw, ' '), 0600); err != nil {
		t.Fatal(err)
	}
	d := &dashboard{researchLotReviewSource: source}
	result := archiveRequest(t, d, "?limit=2")
	if result["lotReview"].(map[string]any)["available"] != false || result["executionReview"].(map[string]any)["available"] != true || result["totalMatched"] != float64(1692) {
		t.Fatal("failed lot evidence hid archive or session review")
	}
	for _, row := range result["lotReviews"].(map[string]any) {
		if row.(map[string]any)["status"] != "UNKNOWN" {
			t.Fatal("missing lot review shown as passing")
		}
	}
	if archiveRequest(t, d, "?lotReview=UNKNOWN")["totalMatched"] != float64(1692) {
		t.Fatal("unknown filter lost records")
	}
	w := httptest.NewRecorder()
	d.apiResearchArchiveHandler(w, httptest.NewRequest("GET", "/api/research/archive?lotReview=LOT_REVIEW_REQUIRED", nil))
	if w.Code != 503 || !strings.Contains(w.Body.String(), `"errorCode":"LOT_REVIEW_UNAVAILABLE"`) || strings.Contains(w.Body.String(), source.path) {
		t.Fatal("false zero or path disclosure")
	}
	link := source.path + "-link"
	if err := os.Symlink(source.path, link); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{source.path + "-missing", filepath.Dir(source.path), link} {
		d.researchLotReviewSource.path = path
		if archiveRequest(t, d, "")["lotReview"].(map[string]any)["available"] != false {
			t.Fatal("unsafe lot file accepted")
		}
	}
}

func TestResearchLotReviewRejectsSemanticForgeryWithUpdatedDigest(t *testing.T) {
	_, originals, err := loadResearchArchive(researchArchiveSource{researchArchivePath, researchArchiveSHA256})
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []string{"authority", "missing flag", "conditional", "index", "reference", "data id", "duplicate", "drop", "original status", "original hash", "result", "counts", "clock", "summary", "status", "bool count", "journal", "findings"} {
		t.Run(change, func(t *testing.T) {
			source := lotReviewTestSource(t, func(doc map[string]any) {
				values := doc["records"].([]any)
				var row map[string]any
				for _, value := range values {
					r := value.(map[string]any)
					if r["status"] == "DAILY_REFERENCE_PARTIAL_COVERAGE" {
						row = r
						break
					}
				}
				switch change {
				case "authority":
					doc["execution_authorized"] = true
				case "missing flag":
					delete(row, "execution_authorized")
				case "conditional":
					doc["conditional_comparison_only"] = false
				case "index":
					doc["index_sha256"] = strings.Repeat("0", 64)
				case "reference":
					doc["reference_sha256"] = strings.Repeat("0", 64)
				case "data id":
					doc["reference_data_id"] = strings.Repeat("0", 64)
				case "duplicate":
					values[1] = values[0]
				case "drop":
					doc["records"] = values[1:]
				case "original status":
					row["original_status"] = "VALIDATED_OOS"
				case "original hash":
					row["original_record_sha256"] = strings.Repeat("0", 64)
				case "result":
					row["result"].(map[string]any)["sha256"] = strings.Repeat("0", 64)
				case "counts":
					c := row["counts"].(map[string]any)
					c["quantity_compared_events"] = c["quantity_compared_events"].(float64) + 1
				case "clock":
					row["clock_evidence"] = map[string]any{}
				case "summary":
					doc["counts"].(map[string]any)["quantity_compared_events"] = 0
				case "status":
					row["status"] = "NO_QUANTITY_MISMATCH_IN_REVIEW_SCOPE"
				case "bool count":
					row["counts"].(map[string]any)["partial_reference_windows"] = false
				case "journal":
					row["journal_evidence"] = "LEGACY_CLOSED_TRADE_ENDPOINTS_ONLY"
				case "findings":
					row["findings"] = []any{map[string]any{"shares": 25, "observed_lot": 10, "remainder": 0}}
				}
			})
			if _, _, err := loadResearchLotReview(source, researchArchiveSHA256, originals); err == nil {
				t.Fatal("forgery accepted")
			}
		})
	}
}

func TestResearchLotReviewDoesNotCallBrokerOrWriteState(t *testing.T) {
	eng, br := inspectionEngine(t)
	before := inspectionFiles(t, eng.statePath)
	d := &dashboard{eng: eng, br: br}
	archiveRequest(t, d, "?lotReview=DAILY_REFERENCE_PARTIAL_COVERAGE")
	if !reflect.DeepEqual(before, inspectionFiles(t, eng.statePath)) || br.reads != 0 || len(br.requests) != 0 {
		t.Fatal("read-only lot request touched broker or state")
	}
}

func TestResearchLotReviewRejectsInvalidOrRepeatedFilters(t *testing.T) {
	for _, query := range []string{"?lotReview=LIVE_APPROVED", "?lotReview=VALIDATED_OOS", "?lotReview=PASSED", "?lotReview=UNKNOWN&lotReview=LOT_REVIEW_REQUIRED"} {
		w := httptest.NewRecorder()
		(&dashboard{}).apiResearchArchiveHandler(w, httptest.NewRequest("GET", "/api/research/archive"+query, nil))
		if w.Code != 400 {
			t.Fatal("bad lot filter accepted", query)
		}
	}
}

func TestResearchLotReviewHandCalculatedFinding(t *testing.T) {
	var valid lotReviewFinding
	raw := `{"pointer":"/fills/0","ticker":"SBER","shares":25,"observed_lot":10,"remainder":5,"begin":"2025-07-31T12:00:00+03:00","end":null,"clock_evidence":"REPORTED_POINT_CLOCK_ONLY","quantity_basis":"SAVED_FILL_EVENT","classification":"REPORTED_QUANTITY_NOT_MULTIPLE_OF_OBSERVED_LOT","execution_mode_attested":false,"full_day_validity_attested":false,"historical_availability_attested":false,"monetary_correction_inferred":false,"references":[{"id":"MDR-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","ticker":"SBER","lot":10,"currency":"RUB"}]}`
	if err := json.Unmarshal([]byte(raw), &valid); err != nil {
		t.Fatal(err)
	}
	clocks := map[string]int{"REPORTED_POINT_CLOCK_ONLY": 1}
	if !lotFindingValid(valid, "PY_PORTFOLIO_ATTEMPT", clocks) {
		t.Fatal("25 shares at lot 10 must retain remainder 5")
	}
	for _, change := range []string{"remainder", "authority", "basis", "reference", "clock"} {
		var f lotReviewFinding
		if err := json.Unmarshal([]byte(raw), &f); err != nil {
			t.Fatal(err)
		}
		switch change {
		case "remainder":
			f.Remainder = 0
		case "authority":
			yes := true
			f.Monetary = &yes
		case "basis":
			f.Basis = "CLOSED_TRADE_AGGREGATE"
		case "reference":
			f.References[0].Lot = 1
		case "clock":
			end := "2025-07-31T11:59:00+03:00"
			f.End = &end
		}
		if lotFindingValid(f, "PY_PORTFOLIO_ATTEMPT", clocks) {
			t.Fatal("invalid finding accepted", change)
		}
	}
}

func TestResearchLotReviewExportContextFixtures(t *testing.T) {
	fixtures := map[string]any{}
	for name, query := range map[string]string{"default": "?limit=25", "partial": "?lotReview=DAILY_REFERENCE_PARTIAL_COVERAGE&limit=100", "legacy": "?lotReview=CLOCK_OR_LEDGER_EVIDENCE_INCOMPLETE&limit=100", "combined": "?lotReview=NO_COMPARABLE_DAILY_OBSERVATIONS&review=REVIEW_REQUIRED&view=canonical&limit=100", "empty": "?lotReview=LOT_REVIEW_REQUIRED&limit=100", "missing": "?limit=2"} {
		d := &dashboard{}
		if name == "missing" {
			folder, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			d.researchLotReviewSource = researchArchiveSource{filepath.Join(folder, "missing.json"), researchLotReviewSHA256}
		}
		fixtures[name] = archiveRequest(t, d, query)
	}
	raw, err := json.Marshal(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("ALV25_FIXTURES=" + string(raw))
}

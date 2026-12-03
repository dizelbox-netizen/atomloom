package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func priceReviewTestSource(t *testing.T, mutate func(map[string]any)) researchArchiveSource {
	t.Helper()
	raw, err := os.ReadFile(researchPriceReviewPath)
	if err != nil {
		t.Fatal(err)
	}
	if mutate != nil {
		var doc map[string]any
		if err = json.Unmarshal(raw, &doc); err != nil {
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
	path := filepath.Join(folder, "price.json")
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(raw)
	return researchArchiveSource{path, hex.EncodeToString(digest[:])}
}

func TestResearchPriceReviewExactScopeAndOriginalEvidence(t *testing.T) {
	_, originals, err := loadResearchArchive(researchArchiveSource{researchArchivePath, researchArchiveSHA256})
	if err != nil {
		t.Fatal(err)
	}
	doc, rows, err := loadResearchPriceReview(researchArchiveSource{researchPriceReviewPath, researchPriceReviewSHA256}, researchArchiveSHA256, originals)
	if err != nil || len(rows) != 1692 || doc.Findings != 20 || doc.Affected != 2 || doc.AffectedCanonical != 0 || doc.ComparedFills != 18732 || doc.ComparedEndpoints != 20 {
		t.Fatalf("scope mismatch: %v", err)
	}
	preseeded := priceReviewTestSource(t, func(value map[string]any) {
		value["ComparedFills"], value["ComparedEndpoints"], value["ComparedRecords"] = 999, 999, 999
	})
	if copied, _, err := loadResearchPriceReview(preseeded, researchArchiveSHA256, originals); err != nil || copied.ComparedFills != doc.ComparedFills || copied.ComparedEndpoints != doc.ComparedEndpoints || copied.ComparedRecords != doc.ComparedRecords {
		t.Fatal("derived counters trusted JSON input")
	}
	result := archiveRequest(t, &dashboard{}, "?priceReview=PRICE_REVIEW_REQUIRED&limit=1")
	meta := result["priceReview"].(map[string]any)
	if result["totalMatched"] != float64(2) || meta["referenceDataID"] != researchPriceDataID || meta["pricePolicySHA256"] != researchPricePolicySHA256 || meta["executionAuthorized"] != false || meta["comparedFillEvents"] != float64(18732) {
		t.Fatal("wrong projection")
	}
	for _, item := range result["items"].([]any) {
		row := item.(map[string]any)
		price := result["priceReviews"].(map[string]any)[row["id"].(string)].(map[string]any)
		if row["status"] != "TESTED_LEGACY_NOT_CERTIFIED" || price["original_record_sha256"] != row["record_sha256"] {
			t.Fatal("original evidence changed")
		}
	}
}

func TestResearchPriceReviewComposedFiltersAndPagination(t *testing.T) {
	d := &dashboard{}
	for query, want := range map[string]float64{
		"?priceReview=PRICE_REVIEW_REQUIRED":                                               2,
		"?priceReview=DAILY_PRICE_REFERENCE_PARTIAL_COVERAGE":                              8,
		"?priceReview=PRICE_EVIDENCE_INCOMPLETE":                                           62,
		"?priceReview=PRICE_REVIEW_REQUIRED&view=canonical":                                0,
		"?priceReview=PRICE_REVIEW_REQUIRED&lotReview=CLOCK_OR_LEDGER_EVIDENCE_INCOMPLETE": 2,
		"?priceReview=UNKNOWN":                                                             0,
	} {
		if got := archiveRequest(t, d, query)["totalMatched"]; got != want {
			t.Fatalf("%s: %v != %v", query, got, want)
		}
	}
	a := archiveRequest(t, d, "?priceReview=PRICE_REVIEW_REQUIRED&limit=1")
	b := archiveRequest(t, d, "?priceReview=PRICE_REVIEW_REQUIRED&limit=1&offset=1")
	if a["nextOffset"] != float64(1) || b["nextOffset"] != nil || a["items"].([]any)[0].(map[string]any)["id"] == b["items"].([]any)[0].(map[string]any)["id"] {
		t.Fatal("pagination changed")
	}
}

func TestResearchPriceReviewUnavailableIsUnknownAndConcreteFilterIs503(t *testing.T) {
	folder, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(folder, "missing.json")
	d := &dashboard{researchPriceReviewSource: researchArchiveSource{path, researchPriceReviewSHA256}}
	result := archiveRequest(t, d, "?priceReview=UNKNOWN&limit=2")
	if result["totalMatched"] != float64(1692) || result["priceReview"].(map[string]any)["available"] != false || result["lotReview"].(map[string]any)["available"] != true || result["executionReview"].(map[string]any)["available"] != true {
		t.Fatal("unknown replaced archive or other reviews")
	}
	for _, raw := range result["priceReviews"].(map[string]any) {
		if raw.(map[string]any)["status"] != "UNKNOWN" {
			t.Fatal("false clear status")
		}
	}
	w := httptest.NewRecorder()
	d.apiResearchArchiveHandler(w, httptest.NewRequest("GET", "/api/research/archive?priceReview=PRICE_REVIEW_REQUIRED", nil))
	if w.Code != 503 || !strings.Contains(w.Body.String(), `"errorCode":"PRICE_REVIEW_UNAVAILABLE"`) || strings.Contains(w.Body.String(), path) {
		t.Fatalf("false empty page or path disclosure: %d", w.Code)
	}
	source := priceReviewTestSource(t, nil)
	if err = os.WriteFile(source.path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	d.researchPriceReviewSource = source
	if archiveRequest(t, d, "")["priceReview"].(map[string]any)["available"] != false {
		t.Fatal("digest forgery accepted")
	}
	link := filepath.Join(folder, "link")
	if err = os.Symlink(source.path, link); err != nil {
		t.Fatal(err)
	}
	d.researchPriceReviewSource.path = link
	if archiveRequest(t, d, "")["priceReview"].(map[string]any)["available"] != false {
		t.Fatal("symlink accepted")
	}
}

func TestResearchPriceReviewRejectsSemanticForgeryWithUpdatedDigest(t *testing.T) {
	_, originals, err := loadResearchArchive(researchArchiveSource{researchArchivePath, researchArchiveSHA256})
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []string{"authority", "missing_flag", "conditional", "row_authority", "index", "reference", "data_id", "policy", "duplicate", "original", "original_hash", "result", "counts", "clock", "summary", "status", "journal", "ratio", "price", "tick", "basis", "finding_authority", "finding_reference", "bool_count"} {
		t.Run(change, func(t *testing.T) {
			source := priceReviewTestSource(t, func(doc map[string]any) {
				var row map[string]any
				for _, item := range doc["records"].([]any) {
					candidate := item.(map[string]any)
					if candidate["status"] == "PRICE_REVIEW_REQUIRED" {
						row = candidate
						break
					}
				}
				finding := row["findings"].([]any)[0].(map[string]any)
				switch change {
				case "authority":
					doc["execution_authorized"] = true
				case "missing_flag":
					delete(row, "execution_authorized")
				case "conditional":
					doc["conditional_comparison_only"] = false
				case "row_authority":
					row["validated_oos"] = true
				case "index":
					doc["index_sha256"] = strings.Repeat("0", 64)
				case "reference":
					doc["reference_sha256"] = strings.Repeat("0", 64)
				case "data_id":
					doc["reference_data_id"] = strings.Repeat("0", 64)
				case "policy":
					doc["price_policy_sha256"] = strings.Repeat("0", 64)
				case "duplicate":
					doc["records"].([]any)[1] = doc["records"].([]any)[0]
				case "original":
					row["original_status"] = "VALIDATED_OOS"
				case "original_hash":
					row["original_record_sha256"] = strings.Repeat("0", 64)
				case "result":
					row["result"].(map[string]any)["sha256"] = strings.Repeat("0", 64)
				case "counts":
					row["counts"].(map[string]any)["compared_price_events"] = float64(0)
				case "clock":
					row["clock_evidence"] = map[string]any{}
				case "summary":
					doc["counts"].(map[string]any)["compared_price_events"] = float64(0)
				case "status":
					row["status"] = "NO_PRICE_MISMATCH_IN_REVIEW_SCOPE"
				case "journal":
					row["journal_evidence"] = "GO_EVENT_JOURNALS"
				case "ratio":
					finding["price_in_tick_units"] = "1/2"
				case "price":
					finding["price_literal"] = "7279.0"
				case "tick":
					finding["observed_tick"] = "0"
				case "basis":
					finding["price_basis"].(map[string]any)["kind"] = "AVERAGE_PRICE"
				case "finding_authority":
					finding["monetary_correction_inferred"] = true
				case "finding_reference":
					finding["references"].([]any)[0].(map[string]any)["tick"] = "0.01"
				case "bool_count":
					row["counts"].(map[string]any)["partial_reference_windows"] = false
				}
			})
			if _, _, err := loadResearchPriceReview(source, researchArchiveSHA256, originals); err == nil {
				t.Fatal("forged review accepted")
			}
		})
	}
}

func TestResearchPriceReviewDoesNotCallBrokerOrWriteState(t *testing.T) {
	e, br := inspectionEngine(t)
	before := inspectionFiles(t, e.statePath)
	archiveRequest(t, &dashboard{eng: e, br: br}, "?priceReview=PRICE_REVIEW_REQUIRED")
	if after := inspectionFiles(t, e.statePath); len(after) != len(before) {
		t.Fatal("state changed")
	} else {
		for k, v := range before {
			if after[k] != v {
				t.Fatal("state changed")
			}
		}
	}
	if br.reads != 0 || len(br.requests) != 0 {
		t.Fatal("review called broker")
	}
}

func TestResearchPriceReviewRejectsInvalidFilters(t *testing.T) {
	for _, query := range []string{"?priceReview=PASSED", "?priceReview=LIVE_APPROVED", "?priceReview=VALIDATED_OOS", "?priceReview=UNKNOWN&priceReview=PRICE_REVIEW_REQUIRED"} {
		w := httptest.NewRecorder()
		(&dashboard{}).apiResearchArchiveHandler(w, httptest.NewRequest("GET", "/api/research/archive"+query, nil))
		if w.Code != 400 {
			t.Fatal("invalid filter accepted")
		}
	}
}

func TestResearchPriceReviewExportContextFixtures(t *testing.T) {
	fixtures := map[string]any{}
	for name, query := range map[string]string{"default": "?limit=25", "flagged": "?priceReview=PRICE_REVIEW_REQUIRED&limit=25", "partial": "?priceReview=DAILY_PRICE_REFERENCE_PARTIAL_COVERAGE&limit=25", "combined": "?priceReview=PRICE_REVIEW_REQUIRED&lotReview=CLOCK_OR_LEDGER_EVIDENCE_INCOMPLETE&limit=25", "empty": "?priceReview=PRICE_REVIEW_REQUIRED&view=canonical&limit=25", "second": "?priceReview=PRICE_REVIEW_REQUIRED&offset=1&limit=1", "missing": "?priceReview=UNKNOWN&limit=2"} {
		d := &dashboard{}
		if name == "missing" {
			folder, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			d.researchPriceReviewSource = researchArchiveSource{filepath.Join(folder, "missing.json"), researchPriceReviewSHA256}
		}
		fixtures[name] = archiveRequest(t, d, query)
	}
	raw, err := json.Marshal(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("PRV25_FIXTURES=%s", raw)
}

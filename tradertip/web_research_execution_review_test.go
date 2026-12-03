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

func executionReviewTestSource(t *testing.T, mutate func(map[string]any)) researchArchiveSource {
	t.Helper()
	raw, err := os.ReadFile(researchExecutionReviewPath)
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

func TestResearchExecutionReviewPinnedScopeAndOriginalEvidence(t *testing.T) {
	_, originals, err := loadResearchArchive(researchArchiveSource{researchArchivePath, researchArchiveSHA256})
	if err != nil {
		t.Fatal(err)
	}
	doc, rows, err := loadResearchExecutionReview(researchArchiveSource{researchExecutionReviewPath, researchExecutionReviewSHA256}, researchArchiveSHA256, originals)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1692 || doc.Completed != 666 || doc.Affected != 37 || doc.AffectedCanonical != 28 || doc.Statuses["CLOCK_EVIDENCE_INCOMPLETE"] != 55 {
		t.Fatal("scope changed")
	}
	d := &dashboard{}
	result := archiveRequest(t, d, "?review=REVIEW_REQUIRED&limit=100")
	if result["totalMatched"] != float64(37) {
		t.Fatal("review filter lost records")
	}
	meta := result["executionReview"].(map[string]any)
	if meta["available"] != true || meta["sha256"] != researchExecutionReviewSHA256 || meta["indexSHA256"] != researchArchiveSHA256 || meta["scope"] != researchExecutionReviewScope || meta["trainingEligible"] != false || meta["validatedOOS"] != false || meta["liveApproved"] != false {
		t.Fatal("review grants authority or loses provenance")
	}
	originalByID := map[string]map[string]any{}
	for _, row := range originals {
		var value map[string]any
		if err := json.Unmarshal(row.raw, &value); err != nil {
			t.Fatal(err)
		}
		originalByID[row.ID] = value
	}
	reviews := result["executionReviews"].(map[string]any)
	for _, item := range result["items"].([]any) {
		row := item.(map[string]any)
		id := row["id"].(string)
		if !reflect.DeepEqual(row, originalByID[id]) {
			t.Fatal("overlay replaced original status, metrics or provenance")
		}
		review := reviews[id].(map[string]any)
		if review["status"] != "REVIEW_REQUIRED" || review["original_status"] != row["status"] || review["original_record_sha256"] != row["record_sha256"] || len(review["findings"].([]any)) == 0 {
			t.Fatal("review not bound to original")
		}
	}
}

func TestResearchExecutionReviewFiltersAndPageBinding(t *testing.T) {
	d := &dashboard{}
	for query, want := range map[string]float64{
		"?review=CLOCK_EVIDENCE_INCOMPLETE":        55,
		"?review=NO_MATCH_IN_REVIEW_SCOPE":         574,
		"?review=REVIEW_REQUIRED&view=canonical":   28,
		"?review=REVIEW_REQUIRED&view=published":   28,
		"?review=REVIEW_REQUIRED&view=unpublished": 0,
		"?review=UNKNOWN":                          0,
	} {
		if got := archiveRequest(t, d, query)["totalMatched"]; got != want {
			t.Fatalf("%s: got %v, want %v", query, got, want)
		}
	}
	a := archiveRequest(t, d, "?review=REVIEW_REQUIRED&limit=2")
	b := archiveRequest(t, d, "?review=REVIEW_REQUIRED&limit=2&offset=2")
	if a["nextOffset"] != float64(2) || len(a["executionReviews"].(map[string]any)) != 2 {
		t.Fatal("review pagination mismatch")
	}
	for _, item := range b["items"].([]any) {
		id := item.(map[string]any)["id"].(string)
		if a["executionReviews"].(map[string]any)[id] != nil || b["executionReviews"].(map[string]any)[id] == nil {
			t.Fatal("review page crossed original page")
		}
	}
}

func TestResearchExecutionReviewUnavailableIsUnknownAndFilterFailsExplicitly(t *testing.T) {
	source := executionReviewTestSource(t, nil)
	raw, _ := os.ReadFile(source.path)
	if err := os.WriteFile(source.path, append(raw, ' '), 0600); err != nil {
		t.Fatal(err)
	}
	d := &dashboard{researchExecutionReviewSource: source}
	result := archiveRequest(t, d, "?limit=2")
	if result["executionReview"].(map[string]any)["available"] != false || result["totalMatched"] != float64(1692) || len(result["items"].([]any)) != 2 {
		t.Fatal("missing review hid original archive or claimed availability")
	}
	for _, row := range result["executionReviews"].(map[string]any) {
		if row.(map[string]any)["status"] != "UNKNOWN" {
			t.Fatal("unknown review became a successful check")
		}
	}
	if archiveRequest(t, d, "?review=UNKNOWN")["totalMatched"] != float64(1692) {
		t.Fatal("unknown filter lost archive")
	}
	w := httptest.NewRecorder()
	d.apiResearchArchiveHandler(w, httptest.NewRequest("GET", "/api/research/archive?review=REVIEW_REQUIRED", nil))
	if w.Code != 503 || !strings.Contains(w.Body.String(), `"archiveAvailable":true`) || !strings.Contains(w.Body.String(), `"errorCode":"REVIEW_UNAVAILABLE"`) || strings.Contains(w.Body.String(), source.path) {
		t.Fatal("unknown review returned a false zero or leaked a path")
	}
	for _, path := range []string{source.path + "-missing", filepath.Dir(source.path)} {
		d.researchExecutionReviewSource.path = path
		if archiveRequest(t, d, "")["executionReview"].(map[string]any)["available"] != false {
			t.Fatal("unsafe input accepted")
		}
	}
	link := source.path + "-link"
	if err := os.Symlink(source.path, link); err != nil {
		t.Fatal(err)
	}
	d.researchExecutionReviewSource.path = link
	if archiveRequest(t, d, "")["executionReview"].(map[string]any)["available"] != false {
		t.Fatal("symlink accepted")
	}
}

func TestResearchExecutionReviewRejectsSemanticForgeryWithUpdatedHash(t *testing.T) {
	_, originals, err := loadResearchArchive(researchArchiveSource{researchArchivePath, researchArchiveSHA256})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := loadResearchExecutionReview(executionReviewTestSource(t, nil), researchArchiveSHA256, originals); err != nil {
		t.Fatal("valid temporary source rejected", err)
	}
	for _, mutation := range []string{"authority", "missing authority", "row authority", "index", "calendar", "original status", "original hash", "duplicate", "missing row", "summary", "clear finding", "clear status", "clock", "result", "continuous", "outside scope"} {
		t.Run(mutation, func(t *testing.T) {
			source := executionReviewTestSource(t, func(doc map[string]any) {
				values := doc["records"].([]any)
				var row map[string]any
				for _, value := range values {
					candidate := value.(map[string]any)
					if candidate["status"] == "REVIEW_REQUIRED" {
						row = candidate
						break
					}
				}
				switch mutation {
				case "authority":
					doc["live_authorized"] = true
				case "missing authority":
					delete(row, "training_eligible")
				case "row authority":
					row["validated_oos"] = true
				case "index":
					doc["index_sha256"] = strings.Repeat("0", 64)
				case "calendar":
					doc["calendar_sha256"] = strings.Repeat("0", 64)
				case "original status":
					row["original_status"] = "VALIDATED_OOS"
				case "original hash":
					row["original_record_sha256"] = strings.Repeat("0", 64)
				case "duplicate":
					values[1] = values[0]
				case "missing row":
					doc["records"] = values[1:]
				case "summary":
					doc["affected_portfolio_records"] = 0
				case "clear finding":
					row["findings"] = []any{}
				case "clear status":
					row["status"] = "NO_MATCH_IN_REVIEW_SCOPE"
				case "clock":
					row["findings"].([]any)[0].(map[string]any)["begin"] = "2024-08-14T18:00:00+03:00"
				case "result":
					row["result"].(map[string]any)["sha256"] = strings.Repeat("0", 64)
				case "continuous":
					row["findings"].([]any)[0].(map[string]any)["restrictions"].([]any)[0].(map[string]any)["mode"] = "CONTINUOUS"
				case "outside scope":
					row["findings"].([]any)[0].(map[string]any)["restrictions"].([]any)[0].(map[string]any)["until_time"] = "2024-08-14T18:01:00+03:00"
				}
			})
			if _, _, err := loadResearchExecutionReview(source, researchArchiveSHA256, originals); err == nil {
				t.Fatal("forgery accepted")
			}
		})
	}
}

func TestResearchExecutionReviewDoesNotCallBrokerOrWriteState(t *testing.T) {
	eng, broker := inspectionEngine(t)
	before := inspectionFiles(t, eng.statePath)
	d := &dashboard{eng: eng, br: broker}
	archiveRequest(t, d, "?review=REVIEW_REQUIRED")
	archiveRequest(t, d, "?review=CLOCK_EVIDENCE_INCOMPLETE")
	if !reflect.DeepEqual(before, inspectionFiles(t, eng.statePath)) || broker.reads != 0 || len(broker.requests) != 0 {
		t.Fatal("read-only review changed execution state or called broker")
	}
}

func TestResearchExecutionReviewRejectsUnknownOrRepeatedFilters(t *testing.T) {
	d := &dashboard{}
	for _, query := range []string{"?review=VALIDATED_OOS", "?review=LIVE_APPROVED", "?review=UNKNOWN&review=REVIEW_REQUIRED", "?review=PASSED"} {
		w := httptest.NewRecorder()
		d.apiResearchArchiveHandler(w, httptest.NewRequest("GET", "/api/research/archive"+query, nil))
		if w.Code != 400 {
			t.Fatal("invalid review filter accepted", query)
		}
	}
}

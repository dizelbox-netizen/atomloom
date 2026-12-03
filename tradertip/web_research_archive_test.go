package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func archiveTestSource(t *testing.T, change func(map[string]any)) researchArchiveSource {
	t.Helper()
	raw, err := os.ReadFile(researchArchivePath)
	if err != nil {
		t.Fatal(err)
	}
	if change != nil {
		var value map[string]any
		if err := json.Unmarshal(raw, &value); err != nil {
			t.Fatal(err)
		}
		change(value)
		raw, err = json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
	}
	folder, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(folder, "archive.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(raw)
	return researchArchiveSource{path, hex.EncodeToString(digest[:])}
}

func archiveRequest(t *testing.T, d *dashboard, query string) map[string]any {
	t.Helper()
	w := httptest.NewRecorder()
	d.apiResearchArchiveHandler(w, httptest.NewRequest("GET", "/api/research/archive"+query, nil))
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	if w.Header().Get("Cache-Control") == "" {
		t.Fatal("missing cache policy")
	}
	var result map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestResearchArchivePinnedSnapshotAndScope(t *testing.T) {
	index, rows, err := loadResearchArchive(researchArchiveSource{researchArchivePath, researchArchiveSHA256})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1692 || index.Coverage.Canonical != 600 || index.Coverage.Published != 491 || len(index.Coverage.Unpublished) != 109 || index.Statuses["NO_TERMINAL"] != 2 || index.Coverage.FullyIndexed {
		t.Fatal("scope or counters changed")
	}
	d := &dashboard{}
	for query, want := range map[string]float64{"": 1692, "?view=unpublished": 109, "?view=canonical": 600, "?view=published": 491, "?status=NO_TERMINAL": 2, "?kind=LEGACY_TRAINING_FOLD_SUMMARY": 616} {
		result := archiveRequest(t, d, query)
		if result["totalMatched"] != want || result["totalRecords"] != float64(1692) || result["decision"] != "NO_TRADE" || result["trainingEligible"] != false || result["validatedOOS"] != false || result["liveApproved"] != false {
			t.Fatalf("wrong view %s: %v", query, result["totalMatched"])
		}
	}
}

func TestResearchArchivePaginationSearchAndRawEvidence(t *testing.T) {
	d := &dashboard{}
	a := archiveRequest(t, d, "?limit=2")
	b := archiveRequest(t, d, "?limit=2&offset=2")
	ai, bi := a["items"].([]any), b["items"].([]any)
	if len(ai) != 2 || len(bi) != 2 || a["nextOffset"] != float64(2) || ai[1].(map[string]any)["id"] == bi[0].(map[string]any)["id"] {
		t.Fatal("pagination lost order")
	}
	row := ai[0].(map[string]any)
	if row["record_sha256"] == nil || row["provenance"] == nil || row["gaps"] == nil || row["live_authorized"] != false {
		t.Fatal("original evidence lost")
	}
	if n := archiveRequest(t, d, "?q=CUSUM")["totalMatched"].(float64); n == 0 {
		t.Fatal("case-insensitive search failed")
	}
	if n := archiveRequest(t, d, "?q=does-not-exist-unique-42")["totalMatched"].(float64); n != 0 {
		t.Fatal("search ignored")
	}
	if len(archiveRequest(t, d, "?offset=10000")["items"].([]any)) != 0 {
		t.Fatal("out of range page")
	}
}

func TestResearchArchiveDoesNotTouchBrokerOrTradingState(t *testing.T) {
	e, br := inspectionEngine(t)
	before := inspectionFiles(t, e.statePath)
	d := &dashboard{eng: e, br: br}
	archiveRequest(t, d, "?view=unpublished")
	after := inspectionFiles(t, e.statePath)
	for k, v := range before {
		if after[k] != v {
			t.Fatal("archive changed trading state")
		}
	}
	if br.reads != 0 || len(br.requests) != 0 {
		t.Fatal("archive called broker")
	}
}

func TestResearchArchiveRejectsInvalidFiltersAndMutations(t *testing.T) {
	d := &dashboard{}
	for _, query := range []string{"?limit=0", "?limit=101", "?offset=-1", "?offset=+1", "?offset=99999999999999999999", "?kind=unknown", "?status=LIVE_APPROVED", "?q=a&q=b", "?view=training", "?path=secret", "?q=%ff", "?q=%GG", "?q=" + strings.Repeat("x", 513)} {
		w := httptest.NewRecorder()
		d.apiResearchArchiveHandler(w, httptest.NewRequest("GET", "/api/research/archive"+query, nil))
		if w.Code != 400 {
			t.Fatalf("filter %s accepted: %d", query, w.Code)
		}
	}
	for _, method := range []string{"POST", "PUT", "DELETE", "HEAD"} {
		w := httptest.NewRecorder()
		d.apiResearchArchiveHandler(w, httptest.NewRequest(method, "/api/research/archive", nil))
		if w.Code != 405 || w.Header().Get("Allow") != "GET" {
			t.Fatal("mutation accepted")
		}
	}
}

func TestResearchArchiveRejectsSemanticForgeriesEvenWithUpdatedHash(t *testing.T) {
	for _, kind := range []string{"promotion", "row promotion", "missing authority", "duplicate", "count", "facet", "coverage", "unpublished duplicate", "orphan parent", "global completeness"} {
		t.Run(kind, func(t *testing.T) {
			source := archiveTestSource(t, func(x map[string]any) {
				rows := x["records"].([]any)
				row := rows[0].(map[string]any)
				coverage := x["coverage"].(map[string]any)
				switch kind {
				case "promotion":
					x["live_authorized"] = true
				case "row promotion":
					row["validated_oos"] = true
				case "missing authority":
					delete(row, "live_authorized")
				case "duplicate":
					rows[1] = rows[0]
				case "count":
					x["record_count"] = 1
				case "facet":
					x["kinds"].(map[string]any)["GO_BASKET"] = 1
				case "coverage":
					coverage["canonical_portfolio_runs"] = 0
				case "unpublished duplicate":
					ids := coverage["canonical_not_published_ids"].([]any)
					ids[1] = ids[0]
				case "orphan parent":
					row["parent"] = "missing-parent"
				case "global completeness":
					coverage["archive_fully_indexed"] = true
				}
			})
			if _, _, err := loadResearchArchive(source); err == nil {
				t.Fatal("forged evidence accepted")
			}
		})
	}
}

func TestResearchArchiveRejectsSubstitutionAndUnsafeFiles(t *testing.T) {
	source := archiveTestSource(t, nil)
	raw, _ := os.ReadFile(source.path)
	if err := os.WriteFile(source.path, append(raw, ' '), 0600); err != nil {
		t.Fatal(err)
	}
	d := &dashboard{researchArchiveSource: source}
	w := httptest.NewRecorder()
	d.apiResearchArchiveHandler(w, httptest.NewRequest("GET", "/api/research/archive", nil))
	if w.Code != 503 || strings.Contains(w.Body.String(), source.path) || strings.Contains(w.Body.String(), "records") {
		t.Fatal("substitution accepted or path leaked")
	}
	if err := os.WriteFile(source.path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	link := source.path + "-link"
	if err := os.Symlink(source.path, link); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{link, filepath.Dir(source.path), source.path + "-missing"} {
		if _, _, err := loadResearchArchive(researchArchiveSource{path, source.sha256}); err == nil {
			t.Fatal("unsafe source accepted")
		}
	}
	folderLink := filepath.Join(filepath.Dir(source.path), "parent-link")
	if err := os.Symlink(filepath.Dir(source.path), folderLink); err != nil {
		t.Fatal(err)
	}
	if _, _, err := loadResearchArchive(researchArchiveSource{filepath.Join(folderLink, "archive.json"), source.sha256}); err == nil {
		t.Fatal("symlink parent accepted")
	}
}

func TestResearchArchiveSurvivesSeparateDailyReportReplacement(t *testing.T) {
	d := &dashboard{researchReportPath: filepath.Join(t.TempDir(), "daily.json")}
	before := archiveRequest(t, d, "?view=unpublished")
	if err := os.WriteFile(d.researchReportPath, []byte(`{"version":"future-daily-export"}`), 0600); err != nil {
		t.Fatal(err)
	}
	after := archiveRequest(t, d, "?view=unpublished")
	if before["indexSHA256"] != after["indexSHA256"] || after["totalMatched"] != float64(109) {
		t.Fatal("daily export replaced archive")
	}
}

func TestResearchArchivePageAndRouteCompatibility(t *testing.T) {
	d := &dashboard{}
	h := d.handler()
	for _, path := range []string{"/research", "/api/research/archive?status=NO_TERMINAL", "/assets/research_archive.js"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != 200 {
			t.Fatalf("route %s: %d", path, w.Code)
		}
		if path == "/research" && (!strings.Contains(w.Body.String(), "archiveFilters") || !strings.Contains(w.Body.String(), "researchContent")) {
			t.Fatal("old or new interface missing")
		}
	}
}

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"tradertip/internal/strictjson"
)

// A new archive version requires an explicit reviewed code change. Daily
// portfolio exports cannot replace this separate immutable evidence catalogue.
const researchArchiveSHA256 = "3ef4d93f7aa370d904dc959d611c7e0509bdca13ab23a726dca40053aaa67cf7"
const researchArchivePath = "research/archive-coverage-step-2026-11-05/index01/index.json"

type researchArchiveSource struct{ path, sha256 string }

type researchArchiveCoverage struct {
	Canonical       int      `json:"canonical_portfolio_runs"`
	Published       int      `json:"published_rows"`
	MappedPublished int      `json:"mapped_published"`
	CanonicalMapped int      `json:"canonical_published_runs"`
	Unpublished     []string `json:"canonical_not_published_ids"`
	Unmatched       []string `json:"unmatched_published_ids"`
	FullyIndexed    bool     `json:"archive_fully_indexed"`
	Scope           string   `json:"scope"`
}

type researchArchiveRecord struct {
	ID           string                 `json:"id"`
	NativeID     string                 `json:"native_id"`
	Kind         string                 `json:"kind"`
	Cycle        string                 `json:"cycle"`
	Status       string                 `json:"status"`
	Candidate    string                 `json:"candidate"`
	Source       string                 `json:"source"`
	Canonical    bool                   `json:"canonical_portfolio"`
	PublishedIDs []string               `json:"published_ids"`
	Reasons      []string               `json:"reasons"`
	Gaps         []string               `json:"gaps"`
	ValidatedOOS *bool                  `json:"validated_oos"`
	LiveApproved *bool                  `json:"live_authorized"`
	RecordSHA256 string                 `json:"record_sha256"`
	Parent       string                 `json:"parent"`
	Result       *researchArchiveResult `json:"result"`
	raw          json.RawMessage
}

type researchArchiveIndex struct {
	Schema        string                  `json:"schema"`
	Status        string                  `json:"status"`
	RecordCount   int                     `json:"record_count"`
	Records       []json.RawMessage       `json:"records"`
	Kinds         map[string]int          `json:"kinds"`
	Statuses      map[string]int          `json:"statuses"`
	Coverage      researchArchiveCoverage `json:"coverage"`
	FinancialRuns *int                    `json:"new_financial_runs"`
	ValidatedOOS  *bool                   `json:"validated_oos"`
	LiveApproved  *bool                   `json:"live_authorized"`
}

func archiveFalse(value *bool) bool { return value != nil && !*value }

func loadResearchArchive(source researchArchiveSource) (researchArchiveIndex, []researchArchiveRecord, error) {
	var index researchArchiveIndex
	bad := fmt.Errorf("reviewed archive unavailable")
	abs, err := filepath.Abs(source.path)
	if err != nil {
		return index, nil, bad
	}
	for p := abs; ; p = filepath.Dir(p) {
		info, err := os.Lstat(p)
		if err != nil || info.Mode()&os.ModeSymlink != 0 || (p == abs && !info.Mode().IsRegular()) {
			return index, nil, bad
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	f, err := os.Open(abs)
	if err != nil {
		return index, nil, bad
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 12<<20 {
		return index, nil, bad
	}
	raw, err := io.ReadAll(io.LimitReader(f, (12<<20)+1))
	digest := sha256.Sum256(raw)
	if err != nil || len(raw) > 12<<20 || hex.EncodeToString(digest[:]) != source.sha256 || strictjson.Check(raw) != nil || json.Unmarshal(raw, &index) != nil {
		return index, nil, bad
	}
	if index.Schema != "research-archive-index-v1" || index.Status != "INDEXED_NOT_STRATEGY_VALIDATION" || !archiveFalse(index.ValidatedOOS) || !archiveFalse(index.LiveApproved) || index.FinancialRuns == nil || *index.FinancialRuns != 0 || index.RecordCount != len(index.Records) || index.RecordCount < 1 || index.RecordCount > 10000 || index.Coverage.FullyIndexed {
		return index, nil, bad
	}
	rows := make([]researchArchiveRecord, 0, len(index.Records))
	seen, published := map[string]bool{}, map[string]bool{}
	kinds, statuses := map[string]int{}, map[string]int{}
	unpublished := map[string]bool{}
	canonical, mapped := 0, 0
	for _, raw := range index.Records {
		var row researchArchiveRecord
		if json.Unmarshal(raw, &row) != nil || row.ID == "" || seen[row.ID] || row.Kind == "" || row.Cycle == "" || row.Source == "" || row.Status == "" || !archiveFalse(row.ValidatedOOS) || !archiveFalse(row.LiveApproved) || !validResearchHash(row.RecordSHA256) {
			return index, nil, bad
		}
		seen[row.ID] = true
		kinds[row.Kind]++
		statuses[row.Status]++
		if row.Canonical {
			canonical++
			if len(row.PublishedIDs) == 0 {
				unpublished[row.ID] = true
			} else {
				mapped++
			}
		}
		for _, id := range row.PublishedIDs {
			if id == "" || published[id] || !row.Canonical {
				return index, nil, bad
			}
			published[id] = true
		}
		row.raw = raw
		rows = append(rows, row)
	}
	for _, row := range rows {
		if row.Parent != "" && !seen[row.Parent] {
			return index, nil, bad
		}
	}
	countsMatch := func(actual, declared map[string]int) bool {
		if len(actual) != len(declared) {
			return false
		}
		for k, n := range actual {
			if declared[k] != n {
				return false
			}
		}
		return true
	}
	if !countsMatch(kinds, index.Kinds) || !countsMatch(statuses, index.Statuses) || canonical != index.Coverage.Canonical || len(published) != index.Coverage.Published || len(published) != index.Coverage.MappedPublished || mapped != index.Coverage.CanonicalMapped || len(unpublished) != len(index.Coverage.Unpublished) || len(index.Coverage.Unmatched) != 0 {
		return index, nil, bad
	}
	for _, id := range index.Coverage.Unpublished {
		if !unpublished[id] {
			return index, nil, bad
		}
		delete(unpublished, id)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].ID < rows[j].ID })
	return index, rows, nil
}

// Only local immutable evidence is read. This handler has no broker, engine,
// experiment-runner, learning or release-control calls.
func (d *dashboard) apiResearchArchiveHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "GET required", http.StatusMethodNotAllowed)
		return
	}
	query, err := parseArchiveQuery(r)
	if err != nil {
		http.Error(w, "invalid archive filter", http.StatusBadRequest)
		return
	}
	source := d.researchArchiveSource
	if source.path == "" {
		source = researchArchiveSource{researchArchivePath, researchArchiveSHA256}
	}
	index, rows, err := loadResearchArchive(source)
	if err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]any{"readOnly": true, "available": false, "decision": "NO_TRADE", "error": "reviewed archive unavailable"})
		return
	}
	if query.kind != "" && index.Kinds[query.kind] == 0 || query.status != "" && index.Statuses[query.status] == 0 {
		http.Error(w, "unknown archive facet", http.StatusBadRequest)
		return
	}
	reviewSource := d.researchExecutionReviewSource
	if reviewSource.path == "" {
		reviewSource = researchArchiveSource{researchExecutionReviewPath, researchExecutionReviewSHA256}
	}
	review, reviewRows, reviewErr := loadResearchExecutionReview(reviewSource, source.sha256, rows)
	reviewSummary := executionReviewSummary(reviewSource, review, reviewErr == nil)
	lotSource := d.researchLotReviewSource
	if lotSource.path == "" {
		lotSource = researchArchiveSource{researchLotReviewPath, researchLotReviewSHA256}
	}
	lot, lotRows, lotErr := loadResearchLotReview(lotSource, source.sha256, rows)
	lotSummary := lotReviewSummary(lotSource, lot, lotErr == nil)
	priceSource := d.researchPriceReviewSource
	if priceSource.path == "" {
		priceSource = researchArchiveSource{researchPriceReviewPath, researchPriceReviewSHA256}
	}
	price, priceRows, priceErr := loadResearchPriceReview(priceSource, source.sha256, rows)
	priceSummary := priceReviewSummary(priceSource, price, priceErr == nil)
	if query.review != "" && query.review != "UNKNOWN" && reviewErr != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]any{"readOnly": true, "archiveAvailable": true, "decision": "NO_TRADE", "executionReview": reviewSummary, "errorCode": "REVIEW_UNAVAILABLE"})
		return
	}
	if query.lotReview != "" && query.lotReview != "UNKNOWN" && lotErr != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]any{"readOnly": true, "archiveAvailable": true, "decision": "NO_TRADE", "lotReview": lotSummary, "errorCode": "LOT_REVIEW_UNAVAILABLE"})
		return
	}
	if query.priceReview != "" && query.priceReview != "UNKNOWN" && priceErr != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]any{"readOnly": true, "archiveAvailable": true, "decision": "NO_TRADE", "priceReview": priceSummary, "errorCode": "PRICE_REVIEW_UNAVAILABLE"})
		return
	}
	cycles := map[string]bool{}
	items := []json.RawMessage{}
	reviews := map[string]any{}
	lots := map[string]any{}
	prices := map[string]any{}
	matched := 0
	for _, row := range rows {
		cycles[row.Cycle] = true
		if query.kind != "" && row.Kind != query.kind || query.status != "" && row.Status != query.status || query.cycle != "" && row.Cycle != query.cycle {
			continue
		}
		isPublished := len(row.PublishedIDs) > 0
		if query.view == "canonical" && !row.Canonical || query.view == "unpublished" && (!row.Canonical || isPublished) || query.view == "published" && !isPublished {
			continue
		}
		reviewStatus := "UNKNOWN"
		if reviewErr == nil {
			reviewStatus = reviewRows[row.ID].Status
		}
		if query.review != "" && reviewStatus != query.review {
			continue
		}
		lotStatus := "UNKNOWN"
		if lotErr == nil {
			lotStatus = lotRows[row.ID].Status
		}
		if query.lotReview != "" && lotStatus != query.lotReview {
			continue
		}
		priceStatus := "UNKNOWN"
		if priceErr == nil {
			priceStatus = priceRows[row.ID].Status
		}
		if query.priceReview != "" && priceStatus != query.priceReview {
			continue
		}
		text := strings.Join([]string{row.ID, row.NativeID, row.Candidate, row.Cycle, row.Source, row.Kind, row.Status, strings.Join(row.Reasons, " "), strings.Join(row.Gaps, " ")}, " ")
		if !strings.Contains(strings.ToLower(text), strings.ToLower(query.text)) {
			continue
		}
		if matched >= query.offset && len(items) < query.limit {
			items = append(items, row.raw)
			if reviewErr == nil {
				reviews[row.ID] = reviewRows[row.ID].raw
			} else {
				reviews[row.ID] = unknownExecutionReview(row.ID)
			}
			if lotErr == nil {
				lots[row.ID] = lotRows[row.ID].raw
			} else {
				lots[row.ID] = unknownLotReview(row.ID)
			}
			if priceErr == nil {
				prices[row.ID] = priceRows[row.ID].raw
			} else {
				prices[row.ID] = unknownPriceReview(row.ID)
			}
		}
		matched++
	}
	cycleNames := make([]string, 0, len(cycles))
	for cycle := range cycles {
		cycleNames = append(cycleNames, cycle)
	}
	sort.Strings(cycleNames)
	var next *int
	if query.offset+query.limit < matched {
		n := query.offset + query.limit
		next = &n
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"version": "research-archive-view-v1", "readOnly": true, "decision": "NO_TRADE",
		"trainingEligible": false, "validatedOOS": false, "liveApproved": false,
		"indexSHA256": source.sha256, "snapshotDate": "2026-11-05",
		"totalRecords": index.RecordCount, "totalMatched": matched, "items": items,
		"offset": query.offset, "limit": query.limit, "nextOffset": next,
		"kinds": index.Kinds, "statuses": index.Statuses, "cycles": cycleNames, "coverage": index.Coverage,
		"executionReview": reviewSummary, "executionReviews": reviews,
		"lotReview": lotSummary, "lotReviews": lots,
		"priceReview": priceSummary, "priceReviews": prices,
	})
}

type archiveQuery struct {
	text, kind, status, cycle, view, review, lotReview, priceReview string
	offset, limit                                                   int
}

func urlParseArchiveQuery(raw string) (map[string]string, error) {
	if len(raw) > 4096 {
		return nil, fmt.Errorf("oversized query")
	}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return nil, err
	}
	result := map[string]string{}
	for key, values := range values {
		if len(values) != 1 || len(values[0]) > 512 || !utf8.ValidString(values[0]) {
			return nil, fmt.Errorf("invalid query value")
		}
		result[key] = values[0]
	}
	return result, nil
}

func parseArchiveQuery(r *http.Request) (archiveQuery, error) {
	q := archiveQuery{limit: 25, view: "all"}
	values, err := urlParseArchiveQuery(r.URL.RawQuery)
	if err != nil {
		return q, err
	}
	for key, value := range values {
		switch key {
		case "q":
			q.text = value
		case "kind":
			q.kind = value
		case "status":
			q.status = value
		case "cycle":
			q.cycle = value
		case "view":
			q.view = value
		case "review":
			q.review = value
		case "lotReview":
			q.lotReview = value
		case "priceReview":
			q.priceReview = value
		case "offset", "limit":
			if value == "" || strings.IndexFunc(value, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
				return q, fmt.Errorf("invalid pagination")
			}
			n, err := strconv.Atoi(value)
			if err != nil || n > 10000 {
				return q, fmt.Errorf("invalid pagination")
			}
			if key == "offset" {
				q.offset = n
			} else {
				q.limit = n
			}
		default:
			return q, fmt.Errorf("unknown filter")
		}
	}
	if q.limit < 1 || q.limit > 100 || (q.view != "all" && q.view != "canonical" && q.view != "unpublished" && q.view != "published") {
		return q, fmt.Errorf("invalid filter")
	}
	if q.review != "" && q.review != "UNKNOWN" && !executionReviewStatuses[q.review] {
		return q, fmt.Errorf("unknown execution review filter")
	}
	if q.lotReview != "" && q.lotReview != "UNKNOWN" && !lotReviewStatuses[q.lotReview] {
		return q, fmt.Errorf("unknown lot review filter")
	}
	if q.priceReview != "" && q.priceReview != "UNKNOWN" && !priceReviewStatuses[q.priceReview] {
		return q, fmt.Errorf("unknown price review filter")
	}
	return q, nil
}

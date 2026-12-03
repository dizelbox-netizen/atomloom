package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"tradertip/internal/researchactivity"
)

type activityArchiveJoin struct {
	Available                bool   `json:"available"`
	CanonicalRuns            int    `json:"canonicalRuns"`
	ObservedActivityRuns     int    `json:"observedActivityRuns"`
	Primary                  int    `json:"primary"`
	Replays                  int    `json:"replays"`
	Overlap                  int    `json:"overlap"`
	Added                    int    `json:"added"`
	KnownUniqueRuns          int    `json:"knownUniqueRuns"`
	Conflicts                int    `json:"conflicts"`
	CompleteActivityCoverage bool   `json:"completeActivityCoverage"`
	EntireArchiveComplete    bool   `json:"entireArchiveComplete"`
	Scope                    string `json:"scope"`
	IndexSHA256              string `json:"indexSHA256,omitempty"`
}

func joinActivityArchive(view researchactivity.View, source researchArchiveSource) activityArchiveJoin {
	j := activityArchiveJoin{Scope: "PAGE_LOWER_BOUND", CompleteActivityCoverage: view.CompletePageCoverage}
	_, rows, err := loadResearchArchive(source)
	if err != nil {
		return j
	}
	ids := map[string]bool{}
	for _, r := range rows {
		if r.Canonical {
			if r.NativeID == "" || ids[r.NativeID] {
				return j
			}
			ids[r.NativeID] = true
		}
	}
	j.Available = true
	j.CanonicalRuns = len(ids)
	j.IndexSHA256 = source.sha256
	seen := map[string]researchactivity.Run{}
	for _, e := range view.Items {
		if e.Facts == nil {
			continue
		}
		for _, run := range e.Facts.Runs {
			if old, ok := seen[run.ID]; ok {
				if old != run {
					j.Conflicts++
				}
				continue
			}
			seen[run.ID] = run
			j.ObservedActivityRuns++
			if run.Replay {
				j.Replays++
			} else {
				j.Primary++
			}
			if ids[run.ID] {
				j.Overlap++
			} else {
				j.Added++
			}
		}
	}
	j.KnownUniqueRuns = j.CanonicalRuns + j.Added
	if view.CompletePageCoverage {
		j.Scope = "PUBLISHED_ACTIVITY_AND_PINNED_ARCHIVE_ONLY"
	}
	return j
}
func (d *dashboard) apiResearchActivityHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "GET required", http.StatusMethodNotAllowed)
		return
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		http.Error(w, "invalid activity query", 400)
		return
	}
	if len(r.URL.RawQuery) > 300 {
		http.Error(w, "invalid activity query", 400)
		return
	}
	for key, values := range q {
		if (key != "offset" && key != "limit" && key != "kind") || len(values) != 1 {
			http.Error(w, "invalid activity query", 400)
			return
		}
	}
	offset, limit := 0, 20
	if s := q.Get("offset"); s != "" {
		offset, err = strconv.Atoi(s)
		if err != nil {
			http.Error(w, "invalid offset", 400)
			return
		}
	}
	if s := q.Get("limit"); s != "" {
		limit, err = strconv.Atoi(s)
		if err != nil {
			http.Error(w, "invalid limit", 400)
			return
		}
	}
	kind := q.Get("kind")
	if offset < 0 || offset > researchactivity.MaxRecords || limit < 1 || limit > 50 || kind != "" && kind != "ENGINEERING" && kind != "BACKTEST" && kind != "DIAGNOSTIC" {
		http.Error(w, "invalid activity query", 400)
		return
	}
	view, err := researchactivity.Load(d.researchRoot, offset, limit, kind, time.Now().UTC())
	if err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
	}
	result := struct {
		researchactivity.View
		Archive activityArchiveJoin `json:"archive"`
	}{view, joinActivityArchive(view, d.researchArchiveSource)}
	if result.Archive.Conflicts > 0 {
		result.State = "PARTIAL"
		result.Issues += result.Archive.Conflicts
		result.CompletePageCoverage = false
		result.Archive.CompleteActivityCoverage = false
		result.Archive.Scope = "CONFLICTING_ATTEMPTS"
	}
	_ = json.NewEncoder(w).Encode(result)
}

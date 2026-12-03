package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"time"

	"tradertip/internal/strictjson"
)

const (
	forwardCollectionDir = "data/sandbox-tests/SFB1/forward-reserve-one-20261203"
	forwardFirstDate     = "2026-12-03"
	forwardLastDate      = "2027-02-28"
	forwardReceiptMax    = time.Minute * 15
)

var forwardEvaluationAt = time.Date(2027, 3, 1, 0, 0, 0, 0, time.FixedZone("MSK", 3*60*60))

type forwardCollectionView struct {
	Phase        string                 `json:"phase"`
	Collector    string                 `json:"collector"`
	Index        string                 `json:"index"`
	FirstDate    string                 `json:"firstDate"`
	LastDate     string                 `json:"lastDate"`
	EvaluateAt   time.Time              `json:"evaluateAt"`
	CalendarDays int                    `json:"calendarDays"`
	ObservedAt   *time.Time             `json:"observedAt,omitempty"`
	Coverage     *forwardDayCounts      `json:"coverage,omitempty"`
	Diagnostics  []forwardDayDiagnostic `json:"diagnostics,omitempty"`
}

type forwardDayCounts struct {
	Sessions int `json:"sessions"`
	Closed   int `json:"closed"`
}

type forwardDayDiagnostic struct {
	Date           string   `json:"date"`
	Classification string   `json:"classification,omitempty"`
	Publications   *int     `json:"publications,omitempty"`
	MissingInputs  []string `json:"missingInputs,omitempty"`
	Retrying       []string `json:"retrying,omitempty"`
}

type forwardCollectorReceipt struct {
	Schema              string                         `json:"schema"`
	State               string                         `json:"state"`
	ObservedAt          time.Time                      `json:"observedAt"`
	IndexedDays         *int                           `json:"indexedDays"`
	ExecutionAuthorized *bool                          `json:"executionAuthorized"`
	Current             map[string]forwardCollectorDay `json:"current"`
}

type forwardCollectorStage struct {
	State   string   `json:"state"`
	Missing []string `json:"missing"`
}

type forwardCollectorDay struct {
	Classification       string                `json:"classification"`
	RetainedPublications *int                  `json:"retainedPublications"`
	Missing              []string              `json:"missing"`
	Morning              forwardCollectorStage `json:"morning"`
	Daily                forwardCollectorStage `json:"daily"`
	Terms                forwardCollectorStage `json:"terms.json"`
	Minutes              forwardCollectorStage `json:"minutes"`
	Decision             forwardCollectorStage `json:"sealed"`
	Tape                 forwardCollectorStage `json:"core"`
}

type forwardCollectorIndex struct {
	Schema string `json:"schema"`
	Days   map[string]struct {
		Status string `json:"status"`
	} `json:"days"`
}

func (d *dashboard) apiResearchForwardCollection(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "GET required", http.StatusMethodNotAllowed)
		return
	}
	if r.URL.RawQuery != "" {
		http.Error(w, "This endpoint accepts no parameters", http.StatusBadRequest)
		return
	}
	root := d.researchRoot
	if root == "" && d.researchReportPath != "" {
		root = filepath.Dir(filepath.Dir(d.researchReportPath))
	}
	writeJSON(w, readForwardCollection(root, time.Now()))
}

func forwardCollectionPhase(at time.Time) string {
	if at.In(forwardEvaluationAt.Location()).Format(time.DateOnly) < forwardFirstDate {
		return "awaiting-start"
	}
	if at.Before(forwardEvaluationAt) {
		return "collecting"
	}
	return "ready-for-validation"
}

func readForwardCollection(root string, now time.Time) forwardCollectionView {
	start, _ := time.ParseInLocation(time.DateOnly, forwardFirstDate, forwardEvaluationAt.Location())
	view := forwardCollectionView{
		Phase: forwardCollectionPhase(now), Collector: "missing", Index: "missing",
		FirstDate: forwardFirstDate, LastDate: forwardLastDate, EvaluateAt: forwardEvaluationAt,
		CalendarDays: int(forwardEvaluationAt.Sub(start) / (24 * time.Hour)),
	}
	if root == "" {
		return view
	}
	dir := filepath.Join(root, forwardCollectionDir)
	var receipt forwardCollectorReceipt
	view.Collector = readForwardCollectionFile(filepath.Join(dir, "status.json"), &receipt)
	if view.Collector == "available" {
		if receipt.Schema != "registered-forward-collector-v1" || receipt.ObservedAt.IsZero() ||
			receipt.ObservedAt.After(now) || receipt.State != forwardCollectionPhase(receipt.ObservedAt) ||
			receipt.IndexedDays == nil || *receipt.IndexedDays < 0 || *receipt.IndexedDays > view.CalendarDays ||
			receipt.ExecutionAuthorized == nil || *receipt.ExecutionAuthorized || receipt.Current == nil || len(receipt.Current) > 2 {
			view.Collector = "invalid"
		} else {
			view.ObservedAt = &receipt.ObservedAt
			if now.Sub(receipt.ObservedAt) > forwardReceiptMax {
				view.Collector = "stale"
			}
		}
	}

	var index forwardCollectorIndex
	view.Index = readForwardCollectionFile(filepath.Join(dir, "index.json"), &index)
	switch view.Index {
	case "available":
		counts, ok := countForwardDays(index, now)
		if !ok || (view.ObservedAt != nil && len(index.Days) < *receipt.IndexedDays) {
			view.Index = "invalid"
		} else {
			view.Coverage = &counts
		}
	case "missing":
		if view.Phase == "awaiting-start" && view.ObservedAt != nil && *receipt.IndexedDays == 0 {
			view.Index = "awaiting-start"
			view.Coverage = &forwardDayCounts{}
		}
	}
	if view.ObservedAt != nil {
		today := receipt.ObservedAt.In(forwardEvaluationAt.Location()).Format(time.DateOnly)
		for date, day := range receipt.Current {
			if !isForwardDate(date, today) {
				continue
			}
			if _, covered := index.Days[date]; view.Index == "available" && covered {
				continue
			}
			view.Diagnostics = append(view.Diagnostics, forwardDiagnostic(date, day))
		}
		sort.Slice(view.Diagnostics, func(i, j int) bool { return view.Diagnostics[i].Date > view.Diagnostics[j].Date })
	}
	return view
}

func countForwardDays(index forwardCollectorIndex, now time.Time) (forwardDayCounts, bool) {
	counts := forwardDayCounts{}
	local := now.In(forwardEvaluationAt.Location())
	closeCheck := time.Date(local.Year(), local.Month(), local.Day(), 18, 20, 0, 0, local.Location())
	if local.Before(closeCheck) {
		local = local.AddDate(0, 0, -1)
	}
	latest := local.Format(time.DateOnly)
	if index.Schema != "registered-forward-market-index-v1" || index.Days == nil {
		return counts, false
	}
	for date, day := range index.Days {
		if !isForwardDate(date, latest) {
			return counts, false
		}
		switch day.Status {
		case "session":
			counts.Sessions++
		case "closed":
			counts.Closed++
		default:
			return counts, false
		}
	}
	return counts, true
}

func isForwardDate(date, through string) bool {
	_, err := time.Parse(time.DateOnly, date)
	return err == nil && date >= forwardFirstDate && date <= forwardLastDate && date <= through
}

func forwardDiagnostic(date string, day forwardCollectorDay) forwardDayDiagnostic {
	row := forwardDayDiagnostic{Date: date}
	switch day.Classification {
	case "official_publication_missing", "session_missing_inputs", "official_evidence_unverified", "evidence_unavailable":
		row.Classification = day.Classification
	}
	if value := day.RetainedPublications; value != nil && *value >= 0 && *value <= 1440 {
		row.Publications = value
	}
	for _, input := range []struct {
		label, morningKey, indexKey string
		stage                       forwardCollectorStage
	}{
		{"terms", "terms.json", "termsSHA256", day.Terms},
		{"daily", "daily", "", day.Daily},
		{"minutes", "", "", day.Minutes},
		{"decision", "", "decisionSHA256", day.Decision},
		{"tape", "", "tapeSHA256", day.Tape},
	} {
		if input.stage.State == "retry" {
			row.Retrying = append(row.Retrying, input.label)
		}
		missingMorning := input.morningKey != "" && day.Morning.State == "point_in_time_inputs_missing" &&
			slices.Contains(day.Morning.Missing, input.morningKey)
		missingSession := input.indexKey != "" && row.Classification == "session_missing_inputs" &&
			slices.Contains(day.Missing, input.indexKey)
		if missingMorning || missingSession {
			row.MissingInputs = append(row.MissingInputs, input.label)
		}
	}
	return row
}

func readForwardCollectionFile(path string, dst any) string {
	const maxSize = 64 << 10
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return "missing"
	}
	if err != nil {
		return "unavailable"
	}
	if !info.Mode().IsRegular() || info.Size() > maxSize {
		return "invalid"
	}
	file, err := os.Open(path)
	if err != nil {
		return "unavailable"
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxSize+1))
	if err != nil {
		return "unavailable"
	}
	if len(data) > maxSize || strictjson.Check(data) != nil || json.Unmarshal(data, dst) != nil {
		return "invalid"
	}
	return "available"
}

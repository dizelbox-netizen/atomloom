package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"time"

	"tradertip/internal/ai2runtime"
	"tradertip/internal/release"
	"tradertip/internal/researchstore"
	"tradertip/internal/risk"
)

type ai2ArchivedPublication struct {
	Ticker string `json:"ticker"`
	Record AI2Rec `json:"record"`
}

// Trade recommendations continue to use the current publication exclusively.
// The chart can inspect the closed M15 slots that were still valid at selection time.
func (a *AI2) findArchivedChartRecommendation(ticker string, at time.Time, accept func(*AI2Rec) bool) (*AI2Rec, string) {
	if a == nil || a.path == "" || len(ticker) > 32 || !behaviorTickerPattern.MatchString(ticker) {
		return nil, ""
	}
	const step = 15 * time.Minute
	day := at.In(risk.MSK).Format(time.DateOnly)
	var issue string
	for slot := at.Truncate(step); at.Sub(slot) <= ai2runtime.MaxAge; slot = slot.Add(-step) {
		if !sameChartDay(slot, at) {
			break
		}
		if rec := a.archivedChartSlot(ticker, day, slot); rec != nil {
			reason := chartRecommendationIssue(rec, at)
			if reason == "" && (accept == nil || accept(rec)) {
				return rec, ""
			}
			if issue == "" {
				issue = reason
			}
		}
	}
	return nil, issue
}

func (a *AI2) archivedChartSlot(ticker, day string, slot time.Time) *AI2Rec {
	if a == nil || a.path == "" || len(ticker) > 32 || !behaviorTickerPattern.MatchString(ticker) {
		return nil
	}
	bucket := slot.In(risk.MSK)
	if bucket.Format(time.DateOnly) != day {
		return nil
	}
	dir := strings.TrimSuffix(a.path, filepath.Ext(a.path)) + ".history"
	name := filepath.Join(dir, day, ticker, bucket.Format("1504")+".json")
	raw, err := researchstore.ReadFile(name, 16<<20)
	if err != nil || release.CheckJSON(raw) != nil {
		return nil
	}
	var publication ai2ArchivedPublication
	if json.Unmarshal(raw, &publication) != nil || publication.Ticker != ticker {
		return nil
	}
	rec := publication.Record
	if rec.ExecutionApproval != "research_only" || rec.ExecutionReleaseID != "" ||
		!rec.AsOf.Equal(slot) || rec.PublishedAt == nil || !sameChartDay(*rec.PublishedAt, slot) {
		return nil
	}
	rec.publishedAt = *rec.PublishedAt
	rec.archived = true
	return &rec
}

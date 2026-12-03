package main

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"tradertip/internal/trades"
)

func TestAdaptiveCanonicalIdentityMatchesPersistedDuplicate(t *testing.T) {
	for _, kind := range []string{"empty-slice", "time-location"} {
		t.Run(kind, func(t *testing.T) {
			original := admittedLearningTrade("same-source", -10, time.Now().Add(-time.Minute))
			if kind == "time-location" {
				entry, _ := time.Parse(time.RFC3339Nano, original.EntryTime)
				d, err := trades.SealEntryDecision(trades.EntryDecision{At: entry, Ticker: "A", Buy: true, ReferencePrice: 100})
				if err != nil {
					t.Fatal(err)
				}
				original.EntryDecision = d
			}
			duplicate := trades.CopyTrade(original)
			if kind == "empty-slice" {
				duplicate.Ind = []float64{}
			} else {
				duplicate.EntryDecision.At = duplicate.EntryDecision.At.In(time.FixedZone("same-offset", 0))
			}
			left, _ := json.Marshal(original)
			right, _ := json.Marshal(duplicate)
			if !bytes.Equal(left, right) || trades.LearningOutcomeExclusion(original, time.Now()) != "" || trades.LearningOutcomeExclusion(duplicate, time.Now()) != "" {
				t.Fatal("fixture must have identical, eligible persisted records")
			}
			a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .5})
			a.account(original)
			a.account(duplicate)
			if a.status().NeedsRebuild || a.status().Admission.Accepted != 1 || a.status().Admission.Excluded["duplicate"] != 1 {
				t.Fatal("non-persisted Go representation changed the original financial decision", a.status())
			}
			rows, report := trades.PrepareLearningOutcomes([]trades.Trade{original, duplicate}, time.Now())
			if len(rows) != 1 || report.Excluded["duplicate"] != 1 {
				t.Fatal("serialized-identical history cannot be replayed as one admitted outcome", report)
			}
		})
	}
}

package main

import (
	"time"

	"tradertip/internal/trades"
	"tradertip/internal/tune"
)

type tuneFinancialIntake struct {
	Status            string   `json:"status"`
	HistoryRecords    int      `json:"historyRecords"`
	CountedInLedger   int      `json:"countedInLedger"`
	OutsideLedger     int      `json:"outsideLedger"`
	Excluded          int      `json:"excluded"`
	ExclusionReasons  []string `json:"exclusionReasons,omitempty"`
	UnmatchedInLedger int      `json:"unmatchedInLedger"`
	ObservedDays      int      `json:"observedDays"`
	RequiredDays      int      `json:"requiredDays"`
}

func (d *dashboard) tuneFinancialIntake(financial tune.FinancialSnapshot, at time.Time) *tuneFinancialIntake {
	view := &tuneFinancialIntake{Status: "history_unavailable", RequiredDays: tune.RollingWindow}
	if d.tr == nil {
		return view
	}
	// Read the account history after the provider snapshot. A close can reach
	// the history before the provider, so that intermediate state is visible.
	rows, err := d.tr.All()
	if err != nil {
		return view
	}
	eligible, admission := trades.PrepareLearningOutcomes(rows, at)
	view.Status = "verified"
	view.HistoryRecords = admission.InputRecords
	view.Excluded = admission.InputRecords - admission.Accepted
	view.ExclusionReasons = learningExclusionSummary(admission.Excluded)
	byID := make(map[string]trades.Trade, len(eligible))
	for _, row := range eligible {
		byID[row.ID] = row
	}
	for _, accounted := range financial.Outcomes {
		if original, exists := byID[accounted.ID]; exists && trades.SameLearningRecord(original, accounted) {
			view.CountedInLedger++
			delete(byID, accounted.ID)
		} else {
			view.UnmatchedInLedger++
		}
	}
	view.OutsideLedger = len(byID)
	if financial.Unreconciled || view.UnmatchedInLedger != 0 {
		view.Status = "reconciliation_required"
	} else {
		view.ObservedDays = financial.ObservedDays
	}
	return view
}

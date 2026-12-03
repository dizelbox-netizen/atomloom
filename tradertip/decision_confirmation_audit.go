package main

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

// Confirmation happens before an execution candidate can be recorded. Keep
// the observations on the same audit record, including cycles with no order.
type decisionAuditConfirmation struct {
	Ticker   string                 `json:"ticker"`
	Awaiting []obsInfo              `json:"awaiting,omitempty"`
	Ended    []cycleConfirmationEnd `json:"ended,omitempty"`
	Refused  []cycleActionView      `json:"refused,omitempty"`
}

func (b *cycleDecisionBuilder) auditConfirmations() []decisionAuditConfirmation {
	if b == nil {
		return nil
	}
	var rows []decisionAuditConfirmation
	for _, symbol := range b.symbols {
		row := decisionAuditConfirmation{Ticker: symbol.Ticker, Ended: symbol.ConfirmationEnds}
		for _, waiting := range symbol.Awaiting {
			if waiting.ClosedBars {
				row.Awaiting = append(row.Awaiting, waiting)
			}
		}
		for _, action := range symbol.Execution {
			if action.Entry && strings.HasPrefix(action.Outcome, "confirmation_") {
				row.Refused = append(row.Refused, action)
			}
		}
		if len(row.Awaiting)+len(row.Ended)+len(row.Refused) > 0 {
			rows = append(rows, row)
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Ticker < rows[j].Ticker })
	return rows
}

func validateDecisionAuditConfirmations(record decisionAuditRecord) error {
	if len(record.Confirmations) > 0 && (record.Stage != "execution_candidates" || record.ActionIndex != -1) {
		return fmt.Errorf("confirmation evidence outside execution candidates")
	}
	previous := ""
	for _, row := range record.Confirmations {
		if row.Ticker <= previous || row.Ticker == "*" || restrictionScope(row.Ticker) != row.Ticker ||
			len(row.Awaiting)+len(row.Ended)+len(row.Refused) == 0 {
			return fmt.Errorf("invalid confirmation evidence ticker or empty row")
		}
		previous = row.Ticker
		if slices.ContainsFunc(row.Awaiting, func(waiting obsInfo) bool {
			return waiting.Ticker != row.Ticker || !waiting.ClosedBars ||
				(waiting.Kind != "enterLong" && waiting.Kind != "enterShort") || waiting.Streak < 1 || waiting.Need < 1
		}) {
			return fmt.Errorf("invalid waiting confirmation")
		}
		if slices.ContainsFunc(row.Ended, func(ended cycleConfirmationEnd) bool {
			hasDeadline := ended.Outcome == confirmationAfterEntryCutoff || ended.Outcome == confirmationEntryWindowClosed || ended.Outcome == confirmationRestartExpired
			return ended.LastBar.IsZero() || ended.Streak < 1 || ended.Need < 1 ||
				!strings.HasPrefix(ended.Outcome, "confirmation_") ||
				hasDeadline != (ended.EntryDeadline != nil) ||
				ended.EntryDeadline != nil && !ended.LastBar.Before(*ended.EntryDeadline)
		}) {
			return fmt.Errorf("invalid ended confirmation")
		}
		if slices.ContainsFunc(row.Refused, func(action cycleActionView) bool {
			return !action.Entry || !strings.HasPrefix(action.Outcome, "confirmation_") ||
				(action.Outcome == confirmationEntryWindowClosed) != (action.EntryDeadline != nil) ||
				action.EntryDeadline != nil && action.EntryDeadline.IsZero() ||
				(action.EntryDecisionID != "" && !decisionValidHash(action.EntryDecisionID))
		}) {
			return fmt.Errorf("invalid refused confirmation")
		}
	}
	return nil
}

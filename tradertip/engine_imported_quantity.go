package main

import (
	"context"

	"tradertip/internal/filljournal"
)

// VerifyImportedJournalQuantity establishes only current reduction capacity for
// a legacy heuristic incident. Original financial restrictions remain latched.
// A genuinely unknown native submission is never eligible for this operation.
func (e *Engine) VerifyImportedJournalQuantity(ctx context.Context, ticker, account string) error {
	return e.reconcileJournalQuantity(ctx, ticker, account, 2)
}

func importedQuantityPositionEligible(p *ledgerPos) bool {
	return p != nil && p.qty > 0 && p.qty == p.opened && p.entryTime.IsZero() && p.lastAdd.IsZero() &&
		p.commissionEstimated && p.commission == 0 && p.realized == 0 && p.cashFlow == nil &&
		!p.entryCaptured && p.entryDecision == nil && len(p.buyers) == 0
}

func importedQuantitySourcesMatch(ticker string, history []submissionHistoryRecord, local filljournal.Journal) bool {
	if local.LegacyRecords != 0 {
		return false // an unbound local execution may belong to this holding
	}
	for _, row := range history {
		if row.Completion == nil || row.Intent.Ticker == ticker {
			return false
		}
	}
	for _, fill := range local.Orders {
		if fill.Ticker == ticker {
			return false
		}
	}
	return true
}

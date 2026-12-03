package main

// Pure reconciliation of captured native fills, account observations and the
// exact checkpoint watermark. It neither reads files nor modifies the ledger.
import (
	"context"
	"fmt"
	"sort"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/filljournal"
	"tradertip/internal/researchstore"
)

func reconcileRuntimeFills(in runtimeChainInputs, order []string, cycles map[string]*runtimeCycle, history []submissionHistoryRecord, linked map[string]string, benchmarks map[string]entryPreflightBinding, result *runtimeChainResult, gaps map[string]bool, opening *runtimeOpeningState) error {
	fills, err := filljournal.Parse(context.Background(), in.Fills)
	if err != nil {
		return err
	}
	if len(in.Checkpoint) > engineCheckpointMaxBytes {
		return fmt.Errorf("runtime checkpoint exceeds native budget")
	}
	state, err := decodeEngineCheckpoint(in.Checkpoint)
	if err != nil {
		return err
	}
	if state.AccountingVersion < 2 || state.FillJournal == nil || state.FillJournal.Version != 1 || state.FillJournal.Bytes != int64(len(in.Fills)) || state.FillJournal.SHA256 != researchstore.Hash(in.Fills) {
		return fmt.Errorf("runtime checkpoint does not acknowledge exact fill bytes")
	}
	result.CheckpointFillCursorMatched = true
	if fills.LegacyRecords != 0 {
		return fmt.Errorf("runtime fill lineage has legacy records")
	}
	if opening != nil {
		if err := opening.checkCurrentIdentities(history, linked); err != nil {
			return err
		}
	}
	first, last := cycles[order[0]].account, cycles[order[len(order)-1]].account
	// Native write caching preserves SavedAt when nothing changed. The exact
	// consumed fill watermark and the closing account establish consistency;
	// a newer HOLD observation does not require rewriting an unchanged file.
	if state.SavedAt.IsZero() {
		return fmt.Errorf("runtime checkpoint observation time is unknown")
	}
	if opening != nil && state.SavedAt.Before(opening.state.SavedAt) {
		return fmt.Errorf("closing checkpoint predates original opening checkpoint")
	}
	if first.Snapshot.AccountID == "" || first.Snapshot.AccountID != last.Snapshot.AccountID {
		return fmt.Errorf("runtime account identity changed or unknown")
	}
	for _, id := range order {
		if cycles[id].account.Snapshot.AccountID != first.Snapshot.AccountID {
			return fmt.Errorf("runtime cycle belongs to another account")
		}
	}
	positions := map[string]int{}
	for ticker, p := range first.Ledger {
		positions[ticker] = p.Quantity
	}
	cash := first.Snapshot.Cash
	var commissions float64
	indices := map[string]*runtimeActionBinding{}
	originals := map[string]Action{}
	for i := range result.Cycles {
		for j := range result.Cycles[i].Actions {
			a := &result.Cycles[i].Actions[j]
			indices[a.ActionID] = a
			original, err := runtimeActionOutcome(cycles[result.Cycles[i].CycleID].outcomes[j])
			if err != nil {
				return err
			}
			originals[a.ActionID] = original.Actions[0]
		}
	}
	ids := make([]string, 0, len(fills.Orders))
	for id := range fills.Orders {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		f := fills.Orders[id]
		archived := false
		prior := filljournal.OrderTotals{}
		if opening != nil {
			_, archived = opening.archive[id]
			prior = opening.prefix.Orders[id]
		}
		if linked[id] == "" && !archived || !f.CoverageComplete || f.Overfilled || f.CumulativeShares < prior.CumulativeShares {
			return fmt.Errorf("runtime fill has no original request or complete prefix")
		}
		if !f.FeesConfirmed || f.HasFeeAdjustments {
			gaps["fill_commission_unconfirmed"] = true
		}
		if f.LastRecordedAt.After(state.SavedAt) {
			return fmt.Errorf("runtime fill follows closing checkpoint clock")
		}
		added := f.CumulativeShares - prior.CumulativeShares
		notional, fees := f.CumulativeNotional-prior.CumulativeNotional, f.CumulativeCommission-prior.CumulativeCommission
		if !finiteReplay(notional) || !finiteReplay(fees) || added > 0 && notional <= 0 || added == 0 && (!filljournal.SameAmount(notional, 0) || !filljournal.SameAmount(fees, 0)) {
			return fmt.Errorf("invalid post-boundary execution deltas")
		}
		if archived {
			if err := opening.verifyCarriedFill(id, f, added, notional, fees, gaps); err != nil {
				return err
			}
		}
		if added == 0 {
			continue
		} // cash/fees in the opening account are already consumed
		delta := added
		if !f.Buy {
			delta = -delta
		}
		maxInt := int(^uint(0) >> 1)
		minInt := -maxInt - 1
		quantity := positions[f.Ticker]
		if delta > 0 && quantity > maxInt-delta || delta < 0 && quantity < minInt-delta {
			return fmt.Errorf("runtime position quantity overflows")
		}
		positions[f.Ticker] += delta
		if f.Buy {
			cash -= notional
		} else {
			cash += notional
		}
		cash -= fees
		commissions += fees
		if !finiteReplay(cash) || !finiteReplay(commissions) || f.LastRecordedAt.After(state.SavedAt) {
			return fmt.Errorf("runtime fill cash or checkpoint clock invalid")
		}
		if a := indices[linked[id]]; a != nil {
			if a.Ticker != f.Ticker {
				return fmt.Errorf("runtime fill ticker differs from original action")
			}
			original := originals[a.ActionID]
			if entryDecisionID(original.EntryDecision) != entryDecisionID(f.EntryDecision) || original.PolicyID != f.PolicyID || original.PolicyContextID != f.PolicyContextID {
				return fmt.Errorf("runtime fill lost original entry decision or policy")
			}
			a.FilledShares = f.CumulativeShares
			a.FilledNotionalRub = f.CumulativeNotional
			a.CommissionRub = f.CumulativeCommission
			if b, ok := benchmarks[id]; !ok {
				a.ExecutionCostsIssue = "order_book_not_captured"
			} else if b.request.RequestID != a.RequestID {
				return fmt.Errorf("runtime execution benchmark belongs to another request")
			} else if b.ExecutionCostsIssue != "" {
				a.ExecutionCostsIssue = b.ExecutionCostsIssue
			} else if b.Outcome != "adapter_returned_ok" {
				a.ExecutionCostsIssue = "submission_not_confirmed"
			} else {
				a.ExecutionCosts, a.ExecutionCostsIssue = b.measureExecutionCost(f)
			}
		}
		result.OrderFills++
		// The native account read first reconciles newly observed partial fills.
		// Such a fill can occur after StartedAt and still be included in the
		// completed account/ledger observation verified by verifyCycleInputs.
		if f.LastRecordedAt.After(last.CompletedAt) {
			gaps["closing_account_precedes_last_fill"] = true
		}
	}
	sortRuntimeCarriedFills(opening)
	for _, row := range history {
		if row.Completion == nil || row.Completion.At.After(last.CompletedAt) {
			gaps["closing_account_precedes_dispatch_resolution"] = true
		}
		if row.Completion != nil {
			if f, ok := fills.Orders[row.Completion.BrokerOrderID]; ok {
				req := row.Intent.Request
				if req == nil || f.Ticker != req.Ticker || f.Buy != req.IsBuy || f.RequestedShares != req.Shares {
					return fmt.Errorf("runtime fill request identity differs")
				}
				if f.LastRecordedAt.Before(row.Intent.At) {
					return fmt.Errorf("runtime fill predates original intent")
				}
			}
		}
	}
	for id, benchmark := range benchmarks {
		response := benchmark.response
		f := fills.Orders[id]
		if f.CumulativeShares < response.FilledShares {
			return fmt.Errorf("runtime fill journal omits fills already reported by adapter")
		}
		if f.CumulativeShares == response.FilledShares && response.FilledShares > 0 {
			if !filljournal.SameAmount(f.CumulativeNotional, float64(response.FilledShares)*submittedObservation(response).Price) {
				return fmt.Errorf("runtime fills differ from original adapter notional")
			}
			if response.Commission != nil && f.FeesConfirmed && !f.HasFeeAdjustments && !filljournal.SameAmount(f.CumulativeCommission, *response.Commission) {
				return fmt.Errorf("runtime fill commission differs from original adapter observation")
			}
		}
	}
	for ticker, qty := range positions {
		if state.Ledger[ticker].Qty != qty {
			return fmt.Errorf("runtime checkpoint quantity differs from acknowledged fills")
		}
		if qty != 0 {
			result.ReconciledPositions++
		}
	}
	for ticker, p := range state.Ledger {
		if positions[ticker] != p.Qty {
			return fmt.Errorf("runtime checkpoint has an unexplained position")
		}
	}
	if !gaps["closing_account_precedes_last_fill"] && !gaps["closing_account_precedes_dispatch_resolution"] {
		for ticker, qty := range positions {
			if last.Ledger[ticker].Quantity != qty {
				return fmt.Errorf("runtime closing account positions differ from fills")
			}
		}
		for ticker, p := range last.Ledger {
			if positions[ticker] != p.Quantity {
				return fmt.Errorf("runtime closing account has an unexplained position")
			}
		}
		if !filljournal.SameAmount(cash, last.Snapshot.Cash) {
			return fmt.Errorf("runtime cash does not reconcile; external cash operations require explicit evidence")
		}
		result.ClosingAccountMatched = true
	}
	result.CashReturn, result.CashReturnIssue = measureRuntimeCashReturn(first.Snapshot, last.Snapshot, state, result, gaps, commissions)
	if len(first.Snapshot.Positions)+len(last.Snapshot.Positions) > 0 {
		result.MarketReturn, result.MarketReturnIssue = measureRuntimeMarketReturn(first.Snapshot, last.Snapshot, state, result, gaps, commissions)
	}
	return nil
}

type runtimeCapitalReturn struct {
	From              time.Time `json:"from"`
	Until             time.Time `json:"until"`
	OpeningCapitalRub float64   `json:"openingCapitalRub"`
	ClosingCapitalRub float64   `json:"closingCapitalRub"`
	NetPnLRub         float64   `json:"netPnLRub"`
	Return            float64   `json:"return"`
	CommissionRub     float64   `json:"commissionRub"`
}

type runtimeMarketReturn struct {
	runtimeCapitalReturn
	OpeningCashRub   float64 `json:"openingCashRub"`
	ClosingCashRub   float64 `json:"closingCashRub"`
	OpeningPositions int     `json:"openingPositions"`
	ClosingPositions int     `json:"closingPositions"`
	Valuation        string  `json:"valuation"`
}

func runtimeCapitalReconciliationIssue(state *engineStateJSON, result *runtimeChainResult, gaps map[string]bool) string {
	switch {
	case !result.ClosingAccountMatched || !result.RecordedExecutionLinked:
		return "account_or_execution_not_reconciled"
	case result.Opening == nil || !result.Opening.OriginalCaptureBound:
		return "original_opening_capture_not_supplied"
	case gaps["unresolved_archived_submission"] || gaps["archived_order_terminal_state_unavailable"]:
		return "opening_order_status_unresolved"
	case gaps["fill_commission_unconfirmed"] || state.AccountingSafety != nil && len(state.AccountingSafety.Issues) > 0:
		return "accounting_or_fees_unresolved"
	}
	return ""
}

func runtimeWorkingOrder(state *engineStateJSON) bool {
	for _, order := range state.Pending {
		if order.OrderID != "" && (order.Status == statusWorking || order.Status == statusPartial) {
			return true
		}
	}
	return false
}

func measureRuntimeCashReturn(first, last broker.AccountSnapshot, state *engineStateJSON, result *runtimeChainResult, gaps map[string]bool, commissions float64) (*runtimeCapitalReturn, string) {
	if !result.ClosingAccountMatched || !result.RecordedExecutionLinked {
		return nil, "account_or_execution_not_reconciled"
	}
	if len(first.Positions)+len(last.Positions) > 0 {
		return nil, "positions_open_at_period_boundary"
	}
	if issue := runtimeCapitalReconciliationIssue(state, result, gaps); issue != "" {
		return nil, issue
	}
	if first.Valuation != "broker_market" || last.Valuation != "broker_market" || !last.RetrievedAt.After(first.RetrievedAt) ||
		first.Cash <= 0 || first.BlockedCash > 0 || last.BlockedCash > 0 ||
		!sameFillAmount(first.Cash, first.Equity) || !sameFillAmount(last.Cash, last.Equity) {
		return nil, "complete_cash_capital_unavailable"
	}
	if runtimeWorkingOrder(state) {
		return nil, "broker_order_still_working"
	}
	report := runtimeCapitalChange(first.RetrievedAt, last.RetrievedAt, first.Cash, last.Cash, commissions)
	if report == nil {
		return nil, "cash_return_outside_numeric_range"
	}
	return report, ""
}

func measureRuntimeMarketReturn(first, last broker.AccountSnapshot, state *engineStateJSON, result *runtimeChainResult, gaps map[string]bool, commissions float64) (*runtimeMarketReturn, string) {
	if issue := runtimeCapitalReconciliationIssue(state, result, gaps); issue != "" {
		return nil, issue
	}
	if !first.ReconcileMarkedEquity() {
		return nil, "opening_market_equity_not_reconciled"
	}
	if !last.ReconcileMarkedEquity() {
		return nil, "closing_market_equity_not_reconciled"
	}
	if !last.RetrievedAt.After(first.RetrievedAt) || first.Equity <= 0 || first.BlockedCash > 0 || last.BlockedCash > 0 {
		return nil, "complete_market_capital_unavailable"
	}
	if runtimeWorkingOrder(state) {
		return nil, "broker_order_still_working"
	}
	capital := runtimeCapitalChange(first.RetrievedAt, last.RetrievedAt, first.Equity, last.Equity, commissions)
	if capital == nil {
		return nil, "market_return_outside_numeric_range"
	}
	return &runtimeMarketReturn{runtimeCapitalReturn: *capital, OpeningCashRub: first.Cash, ClosingCashRub: last.Cash,
		OpeningPositions: len(first.Positions), ClosingPositions: len(last.Positions), Valuation: "broker_reported_rub_marks"}, ""
}

func runtimeCapitalChange(from, until time.Time, opening, closing, commissions float64) *runtimeCapitalReturn {
	net := closing - opening
	ratio := net / opening
	if !finiteReplay(net) || !finiteReplay(ratio) {
		return nil
	}
	return &runtimeCapitalReturn{From: from, Until: until, OpeningCapitalRub: opening, ClosingCapitalRub: closing,
		NetPnLRub: net, Return: ratio, CommissionRub: commissions}
}

package reconciliation

// Read-only reconciliation of observed position lifecycles. It cannot settle
// broker operations, alter history, clear a hold, train a model or place orders.
import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"tradertip/internal/filljournal"
	"tradertip/internal/trades"
)

type OutcomeAuditRow struct {
	ID, Ticker                                                                            string
	Available, CashSourceMatched, FinancialEligible, ContextEligible, InitialRiskVerified bool
	Exclusion, SourceIssue                                                                string
	ReportedNetRub                                                                        *float64         `json:",omitempty"`
	Evidence                                                                              *OutcomeEvidence `json:",omitempty"`
}

type OutcomeAudit struct {
	Schema, Scope, HistorySHA256, FillsSHA256                                                                            string
	AsOf                                                                                                                 time.Time
	InputRecords, AvailableRecords, SourceMatched, Eligible, LegacyFillRecords, FutureFillRecords, OpenObservedPositions int
	AvailableReportedNetRub                                                                                              float64
	Admission                                                                                                            trades.LearningAdmission
	Rows                                                                                                                 []OutcomeAuditRow
	Evidence                                                                                                             *OutcomeEvidenceSummary `json:",omitempty"`
	// These are deliberately explicit invariants, never inferred from matches.
	ExecutionAuthorized, LiveApproved, ValidatedOOS bool
}

type auditLifecycle struct {
	quantity int
	cash     *trades.LifecycleCash
	issue    string
	entries  []observedEntry
}

// AuditOutcomes reconstructs cumulative cash solely from the captured journal,
// then matches the exact sealed lifecycle consumed by each recorded outcome.
// A matching complete observed lifecycle is not evidence of initial account
// balances, broker authenticity, settlement, or trading advantage.
func AuditOutcomes(ctx context.Context, history []trades.Trade, fills []byte, asOf time.Time) (OutcomeAudit, error) {
	return auditOutcomes(ctx, history, fills, asOf, false)
}

func auditOutcomes(ctx context.Context, history []trades.Trade, fills []byte, asOf time.Time, evidence bool) (OutcomeAudit, error) {
	var empty OutcomeAudit
	if asOf.IsZero() || len(history) > 10000 {
		return empty, fmt.Errorf("outcome audit requires a cutoff and a bounded complete history")
	}
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	raw, err := json.Marshal(history)
	if err != nil {
		return empty, fmt.Errorf("outcome history contains nonfinite or invalid values")
	}
	journal, err := filljournal.Parse(ctx, fills)
	if err != nil {
		return empty, err
	}
	result := OutcomeAudit{Schema: "observed-outcome-audit-v1", Scope: "captured_lifecycle_cash_only_not_account_settlement", AsOf: asOf,
		InputRecords: len(history), LegacyFillRecords: journal.LegacyRecords, FillsSHA256: journal.SourceSHA256, Rows: make([]OutcomeAuditRow, 0, len(history))}
	if evidence {
		result.Schema, result.Scope = "observed-outcome-evidence-v2", "captured_cash_entry_risk_and_decision_not_account_settlement_or_release"
		result.Evidence = &OutcomeEvidenceSummary{}
	}
	hash := sha256.Sum256(raw)
	result.HistorySHA256 = hex.EncodeToString(hash[:])
	positions := map[string]*auditLifecycle{}
	completed := map[string]*trades.LifecycleCash{}
	completedEntries := map[string][]observedEntry{}
	completedIssues, incompleteOrders := map[string]string{}, map[string]bool{}
	seenOrders := map[string]bool{}
	var previousAt time.Time
	for _, line := range bytes.Split(bytes.TrimSuffix(fills, []byte{'\n'}), []byte{'\n'}) {
		if len(line) == 0 {
			continue
		}
		if err := ctx.Err(); err != nil {
			return empty, err
		}
		var r filljournal.Record
		if err := json.Unmarshal(line, &r); err != nil {
			return empty, fmt.Errorf("invalid previously validated fill")
		}
		if evidence && r.At.Before(previousAt) {
			return empty, fmt.Errorf("outcome evidence journal clock moved backwards")
		}
		previousAt = r.At
		if r.At.After(asOf) {
			result.FutureFillRecords++
			continue
		}
		sourceIssue := ""
		if r.Order == nil {
			sourceIssue = "unattributed_execution"
		} else {
			id := r.Order.OrderID
			if !seenOrders[id] {
				incompleteOrders[id] = r.Order.CumulativeShares != r.Shares
				seenOrders[id] = true
			}
			if incompleteOrders[id] {
				sourceIssue = "incomplete_execution_prefix"
			}
		}
		if r.FeeSource != "broker" {
			sourceIssue = "unconfirmed_execution_fees"
		}
		if r.Fee < 0 {
			sourceIssue = "execution_fee_adjustment_requires_reconciliation"
		}
		st := positions[r.Ticker]
		if st == nil {
			st = &auditLifecycle{}
			positions[r.Ticker] = st
		}
		left := r.Shares
		if st.quantity != 0 && (st.quantity > 0) != r.Buy {
			if st.issue == "" {
				st.issue = sourceIssue
			}
			close := st.quantity
			if close < 0 {
				close = -close
			}
			if close > left {
				close = left
			}
			fee := r.Fee * float64(close) / float64(r.Shares)
			if err := auditCashDelta(st.cash, r, false, close, fee); err != nil {
				return empty, err
			}
			if st.quantity > 0 {
				st.quantity -= close
			} else {
				st.quantity += close
			}
			left -= close
			if st.quantity == 0 {
				if _, exists := completed[st.cash.Digest]; exists {
					return empty, fmt.Errorf("ambiguous repeated lifecycle source")
				}
				completed[st.cash.Digest] = trades.CopyLifecycleCash(st.cash)
				if evidence {
					completedEntries[st.cash.Digest] = st.entries
				}
				completedIssues[st.cash.Digest] = st.issue
				st.cash = nil
				st.issue = ""
				st.entries = nil
			}
		}
		if left > 0 {
			if st.issue == "" {
				st.issue = sourceIssue
			}
			if st.cash == nil {
				st.cash = trades.NewLifecycleCash(r.Ticker, !r.Buy, 0, 0)
			}
			qty := st.quantity
			if qty < 0 {
				qty = -qty
			}
			if left > int(^uint(0)>>1)-qty {
				return empty, fmt.Errorf("observed position quantity overflow")
			}
			fee := r.Fee * float64(left) / float64(r.Shares)
			// Match the engine's exact allocation convention for a long->short
			// reversal; subtraction and proportional multiplication can differ.
			if !r.Buy && left < r.Shares {
				fee = r.Fee - r.Fee*float64(r.Shares-left)/float64(r.Shares)
			}
			if err := auditCashDelta(st.cash, r, true, left, fee); err != nil {
				return empty, err
			}
			if evidence {
				st.entries = append(st.entries, observedEntry{record: r, shares: left})
			}
			if r.Buy {
				st.quantity += left
			} else {
				st.quantity -= left
			}
		}
	}
	for _, st := range positions {
		if st.quantity != 0 {
			result.OpenObservedPositions++
		}
	}
	accepted, admission := trades.PrepareLearningOutcomes(history, asOf)
	result.Admission = admission
	eligible := map[string]bool{}
	for _, tr := range accepted {
		eligible[tr.ID] = true
	}
	used := map[string]bool{}
	for _, tr := range history {
		if err := ctx.Err(); err != nil {
			return empty, err
		}
		exit, parseErr := time.Parse(time.RFC3339Nano, tr.ExitTime)
		row := OutcomeAuditRow{ID: tr.ID, Ticker: tr.Ticker, Available: parseErr == nil && !exit.After(asOf)}
		if !row.Available {
			row.Exclusion = "outcome_not_available_or_invalid_time"
			result.Rows = append(result.Rows, row)
			continue
		}
		value := tr.PnL
		row.ReportedNetRub = &value
		result.AvailableRecords++
		result.AvailableReportedNetRub += value
		if !filljournal.Finite(result.AvailableReportedNetRub) {
			return empty, fmt.Errorf("reported amount sum overflow")
		}
		row.ContextEligible = trades.ContextLearningExclusion(tr) == ""
		row.InitialRiskVerified = trades.VerifyInitialRisk(tr, asOf) == nil
		row.Exclusion = trades.LearningOutcomeExclusion(tr, asOf)
		if tr.CashFlow != nil && trades.VerifyLifecycleCash(tr, asOf) == nil {
			if source := completed[tr.CashFlow.Digest]; source != nil {
				row.CashSourceMatched = true
				row.SourceIssue = completedIssues[tr.CashFlow.Digest]
				result.SourceMatched++
			} else {
				row.SourceIssue = "complete_recorded_lifecycle_not_found"
			}
		} else {
			row.SourceIssue = "complete_lifecycle_cash_unavailable"
		}
		row.FinancialEligible = eligible[tr.ID] && !used[tr.ID] && row.CashSourceMatched && row.SourceIssue == ""
		if evidence {
			var entries []observedEntry
			if tr.CashFlow != nil && row.CashSourceMatched {
				entries = completedEntries[tr.CashFlow.Digest]
			}
			proof := matchOutcomeEvidence(tr, entries, asOf)
			row.Evidence = &proof
			if row.FinancialEligible {
				if proof.InitialRiskMatched {
					result.Evidence.FinancialAndRiskEligible++
				}
				if proof.EntryDecisionMatched {
					result.Evidence.FinancialAndDecisionEligible++
				}
				if proof.InitialRiskMatched && proof.EntryDecisionMatched {
					result.Evidence.FinancialRiskAndDecisionEligible++
				}
			}
		}
		if row.FinancialEligible {
			result.Eligible++
			used[tr.ID] = true
		}
		if row.Exclusion == "" && !eligible[tr.ID] {
			row.Exclusion = "history_identity_or_execution_conflict"
		}
		if row.Exclusion == "" && !row.CashSourceMatched {
			row.Exclusion = "execution_source_unmatched"
		}
		if row.Exclusion == "" && row.SourceIssue != "" {
			row.Exclusion = row.SourceIssue
		}
		result.Rows = append(result.Rows, row)
	}
	return result, nil
}

func auditCashDelta(c *trades.LifecycleCash, r filljournal.Record, entry bool, shares int, fee float64) error {
	e := trades.LifecycleCashEvent{Entry: entry, Shares: shares, OriginalShares: r.Shares, Price: r.Price, Fee: fee, OriginalFee: r.Fee, FeeSource: r.FeeSource, At: r.At.Format(time.RFC3339Nano)}
	if r.Order != nil {
		e.OrderID, e.RequestedShares, e.CumulativeShares, e.CumulativeNotional = r.Order.OrderID, r.Order.RequestedShares, r.Order.CumulativeShares, r.Order.CumulativeNotional
	}
	return c.Record(e)
}

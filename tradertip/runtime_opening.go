package main

// An opening boundary names native bytes already consumed before the first
// account read. It is a declared observation, not an initial deposit, broker
// signature, new risk allowance, recovery replay or deployment authority.
import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"tradertip/internal/filljournal"
	"tradertip/internal/researchstore"
)

const runtimeOpeningSchema = "recorded-runtime-opening-v2-cycle-bound"

type runtimeOpeningEvidence struct {
	Schema, Session, AccountObservationID string
	CapturedAt                            time.Time
	Checkpoint, Submissions, Preflights   string // original exact native bytes
	Issue                                 string `json:",omitempty"`
}

type runtimeCarriedFill struct {
	RequestID, BrokerOrderID, Ticker     string
	OpeningShares, AddedShares           int
	AddedNotionalRub, AddedCommissionRub float64
	OriginalPendingPlanMatched           bool
}

type runtimeOpeningBinding struct {
	Scope, AccountObservationID, CheckpointID, PrefixFillsID, ArchivedSubmissionsID, ArchivedPreflightsID string
	PrefixBytes                                                                                           int64
	PrefixOrders, ArchivedRequests, ArchivedPreflights, OpeningPending                                    int
	CapturedAt, CheckpointSavedAt                                                                         time.Time
	AccountLedgerMatched, PrefixMatched                                                                   bool
	OriginalCaptureBound                                                                                  bool
	CarriedFills                                                                                          []runtimeCarriedFill
}

type runtimeOpeningState struct {
	state                   *engineStateJSON
	prefix                  filljournal.Journal
	archive                 map[string]submissionHistoryRecord // native broker order -> intent
	pending                 map[string]pendingOrderJSON
	submissions, preflights []byte // exact suffixes, never synthetic records
	checks                  map[string]entryPreflightPair
	firstAt                 time.Time
	binding                 *runtimeOpeningBinding
	gaps                    map[string]bool
}

func openingLedgerMatches(state *engineStateJSON, observed cycleAccountObservation) bool {
	if len(state.Ledger) != len(observed.Ledger) {
		return false
	}
	for ticker, p := range observed.Ledger {
		r, ok := state.Ledger[ticker]
		if !ok || r.Qty != p.Quantity || !filljournal.SameAmount(r.Avg, p.Average) || !filljournal.SameAmount(r.Commission, p.Commission) || !filljournal.SameAmount(r.Realized, p.Realized) {
			return false
		}
	}
	return true
}

func openingAccountID(account cycleAccountObservation) string {
	account.OpeningID = "" // attach the exact capture hash after encoding, avoiding a circular digest
	return cycleValueID(account)
}

func prepareRuntimeOpening(in runtimeChainInputs, session string, first *runtimeCycle) (*runtimeOpeningState, error) {
	if in.Opening == nil {
		return nil, nil
	}
	var document runtimeOpeningEvidence
	if decisionStrictJSON(in.Opening, &document) != nil || document.Schema != runtimeOpeningSchema || document.Issue != "" || document.Session != session || first == nil ||
		document.AccountObservationID != openingAccountID(first.account) || first.account.OpeningID != researchstore.Hash(in.Opening) || document.CapturedAt.Before(first.account.CompletedAt) || document.CapturedAt.After(first.decision.At) {
		return nil, fmt.Errorf("opening evidence does not bind the original first account read")
	}
	if len(document.Checkpoint) > engineCheckpointMaxBytes {
		return nil, fmt.Errorf("opening checkpoint exceeds native budget")
	}
	state, err := decodeEngineCheckpoint([]byte(document.Checkpoint))
	if err != nil {
		return nil, err
	}
	if state.AccountingVersion < 2 || state.FillJournal == nil || state.FillJournal.Version != 1 || state.SavedAt.IsZero() || state.SavedAt.After(first.account.CompletedAt) || !openingLedgerMatches(state, first.account) {
		return nil, fmt.Errorf("opening checkpoint differs from original observed account ledger or clocks")
	}
	cursor := state.FillJournal
	if cursor.Bytes < 0 || cursor.Bytes > int64(len(in.Fills)) {
		return nil, fmt.Errorf("opening fill prefix is outside final journal")
	}
	prefixRaw := in.Fills[:int(cursor.Bytes)]
	if researchstore.Hash(prefixRaw) != cursor.SHA256 {
		return nil, fmt.Errorf("opening checkpoint does not acknowledge the exact archived fill prefix")
	}
	prefix, err := filljournal.Parse(context.Background(), prefixRaw)
	if err != nil {
		return nil, err
	}
	if prefix.LegacyRecords != 0 {
		return nil, fmt.Errorf("opening fill prefix contains unattributed legacy records")
	}
	if !bytes.HasPrefix(in.Submissions, []byte(document.Submissions)) || !bytes.HasPrefix(in.Preflights, []byte(document.Preflights)) {
		return nil, fmt.Errorf("opening native journal prefixes differ from supplied complete journals")
	}
	archive, err := parseSubmissionHistory([]byte(document.Submissions))
	if err != nil {
		return nil, err
	}
	current, err := parseSubmissionHistory(in.Submissions[len(document.Submissions):])
	if err != nil {
		return nil, err
	}
	currentIDs := map[string]bool{}
	for _, r := range current {
		currentIDs[r.Intent.ID] = true
	}
	s := &runtimeOpeningState{state: state, prefix: prefix, archive: map[string]submissionHistoryRecord{}, pending: map[string]pendingOrderJSON{}, checks: map[string]entryPreflightPair{},
		submissions: in.Submissions[len(document.Submissions):], preflights: in.Preflights[len(document.Preflights):], firstAt: first.account.CompletedAt,
		gaps: map[string]bool{"initial_funding_and_external_cash_history": true, "archived_decision_profile_replay": true},
		binding: &runtimeOpeningBinding{Scope: "recorded_first_account_ledger_native_prefix_and_post_boundary_cash_not_initial_funding_or_release", AccountObservationID: document.AccountObservationID,
			CheckpointID: researchstore.Hash([]byte(document.Checkpoint)), PrefixFillsID: cursor.SHA256, ArchivedSubmissionsID: researchstore.Hash([]byte(document.Submissions)), ArchivedPreflightsID: researchstore.Hash([]byte(document.Preflights)),
			PrefixBytes: cursor.Bytes, PrefixOrders: len(prefix.Orders), ArchivedRequests: len(archive), CapturedAt: document.CapturedAt, CheckpointSavedAt: state.SavedAt, AccountLedgerMatched: true, PrefixMatched: true, OriginalCaptureBound: true, CarriedFills: []runtimeCarriedFill{}}}
	byRequest := map[string]submissionHistoryRecord{}
	account := researchstore.Hash([]byte(first.account.Snapshot.AccountID))
	for _, r := range archive {
		x := r.Intent
		if x.Version != 1 || !x.BrokerBound || x.Request == nil || x.At.After(first.account.CompletedAt) || currentIDs[x.ID] {
			return nil, fmt.Errorf("archived intent is legacy, future or reuses a current identity")
		}
		if x.AccountSHA256 != "" && x.AccountSHA256 != account {
			return nil, fmt.Errorf("archived submission belongs to another account")
		}
		byRequest[x.ID] = r
		if r.Completion == nil {
			s.gaps["unresolved_archived_submission"] = true
			continue
		}
		if r.Completion.At.After(first.account.CompletedAt) {
			return nil, fmt.Errorf("archived completion follows opening account boundary")
		}
		if r.Completion.BrokerOrderID == "" {
			continue
		} // captured unsent/rejected attempt, not an execution
		id := r.Completion.BrokerOrderID
		if _, exists := s.archive[id]; exists {
			return nil, fmt.Errorf("archived broker order identity reused")
		}
		s.archive[id] = r
	}
	if document.Preflights != "" {
		pairs, err := readEntryPreflights(bytes.NewReader([]byte(document.Preflights)), maxEntryPreflightJournalBytes)
		if err != nil {
			return nil, err
		}
		for _, p := range pairs {
			r, ok := byRequest[p.Prepared.Request.RequestID]
			if !ok || r.Intent.Request == nil || *r.Intent.Request != p.Prepared.Request || r.Intent.CycleID != p.Prepared.CycleID || r.Intent.DecisionActionID != p.Prepared.ActionID || r.Intent.At.After(p.Prepared.At) ||
				p.Concluded.At.After(first.account.CompletedAt) || p.Prepared.Preflight.Account.AccountID != first.account.Snapshot.AccountID {
				return nil, fmt.Errorf("archived preflight does not bind original request, account or clocks")
			}
			if r.Completion != nil && (!submissionCompletionWithinPreflight(r, p.Prepared, p.Concluded) || p.Concluded.Response != nil && r.Completion.BrokerOrderID != p.Concluded.Response.ID) {
				return nil, fmt.Errorf("archived preflight completion identity differs")
			}
			if response := p.Concluded.Response; response != nil && response.FilledShares > 0 {
				f := prefix.Orders[response.ID]
				if f.CumulativeShares < response.FilledShares {
					return nil, fmt.Errorf("opening prefix omits execution already reported by archived adapter")
				}
				if f.CumulativeShares == response.FilledShares && (!filljournal.SameAmount(f.CumulativeNotional, float64(response.FilledShares)*submittedObservation(response).Price) || response.Commission != nil && f.FeesConfirmed && !f.HasFeeAdjustments && !filljournal.SameAmount(f.CumulativeCommission, *response.Commission)) {
					return nil, fmt.Errorf("opening prefix differs from archived adapter financial response")
				}
			}
			s.checks[p.Prepared.Request.RequestID] = p
		}
		s.binding.ArchivedPreflights = len(pairs)
	}
	for _, p := range state.Pending {
		if p.Status == statusProposed {
			continue
		} // still an unsubmitted proposal; never used as original request evidence
		if !validOpeningPending(p) || p.Created.After(first.account.CompletedAt) || p.Updated.After(first.account.CompletedAt) {
			return nil, fmt.Errorf("opening pending execution state is unsupported or ambiguous")
		}
		if _, exists := s.pending[p.OrderID]; exists {
			return nil, fmt.Errorf("opening pending order repeated")
		}
		r, ok := s.archive[p.OrderID]
		if !ok || !sameOpeningRequest(p, r) {
			return nil, fmt.Errorf("opening pending order has no matching original request")
		}
		f := prefix.Orders[p.OrderID]
		if p.Filled != f.CumulativeShares || !filljournal.SameAmount(p.FilledNotional, f.CumulativeNotional) || !filljournal.SameAmount(p.FilledCommission, f.CumulativeCommission) {
			return nil, fmt.Errorf("opening pending watermark differs from acknowledged fills")
		}
		if p.Filled > 0 && !sameOpeningPendingSource(p, f) {
			return nil, fmt.Errorf("opening pending plan differs from archived execution source")
		}
		s.pending[p.OrderID] = p
	}
	s.binding.OpeningPending = len(s.pending)
	for id, f := range prefix.Orders {
		r, ok := s.archive[id]
		if !ok || !sameOpeningFillRequest(f, r) || !f.CoverageComplete || f.Overfilled || f.LastRecordedAt.After(state.SavedAt) {
			return nil, fmt.Errorf("archived fill has no complete original request prefix")
		}
		if f.CumulativeShares < f.RequestedShares {
			if _, ok := s.pending[id]; !ok {
				s.gaps["archived_order_terminal_state_unavailable"] = true
			}
		}
	}
	// Clock and phase checks use each observed delta, not just a last-order
	// timestamp which could hide an earlier impossible execution.
	var prior time.Time
	position := 0
	for _, line := range bytes.Split(bytes.TrimSuffix(in.Fills, []byte{'\n'}), []byte{'\n'}) {
		if len(line) == 0 {
			continue
		}
		var r filljournal.Record
		if json.Unmarshal(line, &r) != nil || r.Validate() != nil || r.At.Before(prior) {
			return nil, fmt.Errorf("opening fill stream has invalid or reversed clocks")
		}
		prior = r.At
		before := int64(position) < cursor.Bytes
		position += len(line) + 1
		if before && r.At.After(state.SavedAt) || !before && r.At.Before(first.account.CompletedAt) {
			return nil, fmt.Errorf("execution is on the wrong side of the original account boundary")
		}
		if r.Order != nil {
			if a, ok := s.archive[r.Order.OrderID]; ok && r.At.Before(a.Intent.At) {
				return nil, fmt.Errorf("archived execution predates original intent")
			}
		}
	}
	return s, nil
}

func sameOpeningRequest(p pendingOrderJSON, r submissionHistoryRecord) bool {
	x := r.Intent.Request
	return x != nil && p.Ticker == x.Ticker && p.IsBuy == x.IsBuy && p.Shares == x.Shares && p.Price == x.Limit && p.CycleID == r.Intent.CycleID && p.DecisionActionID == r.Intent.DecisionActionID
}

func sameOpeningFillRequest(f filljournal.OrderTotals, r submissionHistoryRecord) bool {
	x := r.Intent.Request
	return x != nil && x.Ticker == f.Ticker && x.IsBuy == f.Buy && x.Shares == f.RequestedShares
}

func validOpeningPending(p pendingOrderJSON) bool {
	view := &PendingOrder{CycleID: p.CycleID, DecisionActionID: p.DecisionActionID, Ticker: p.Ticker, Price: p.Price, StopDist: p.StopDist, Shares: p.Shares, Filled: p.Filled,
		FilledNotional: p.FilledNotional, FilledCommission: p.FilledCommission, ProactMul: p.ProactMul, OrderID: p.OrderID, Status: p.Status}
	if pendingStateError(view) != nil || p.Status != statusWorking && p.Status != statusPartial || p.Created.IsZero() || p.Filled >= p.Shares ||
		p.Filled == 0 && (p.FilledNotional != 0 || p.FilledCommission != 0) || p.Filled > 0 && p.FilledNotional <= 0 || !validProactiveAttribution(p.ProactBranch, p.ProactMul) || !validProactiveMCID(p.ProactMCID) {
		return false
	}
	if d := p.EntryDecision; d != nil && (d.Validate() != nil || d.Ticker != p.Ticker || d.Buy != p.IsBuy || d.PolicyID != p.PolicyID || d.PolicyContextID != p.PolicyContextID || d.At.After(p.Created)) {
		return false
	}
	if x := p.ProactExit; x != nil && !x.Matches(p.Ticker, p.ProactBranch, p.IsBuy, p.Created) {
		return false
	}
	return true
}

func sameOpeningPendingSource(p pendingOrderJSON, f filljournal.OrderTotals) bool {
	if entryDecisionID(p.EntryDecision) != entryDecisionID(f.EntryDecision) || p.PolicyID != f.PolicyID || p.PolicyContextID != f.PolicyContextID ||
		p.ProactBranch != f.ProactBranch || p.ProactMul != f.ProactMul || p.ProactMCID != f.ProactMCID {
		return false
	}
	if p.StopDist > 0 {
		if p.Price != f.SizingLimitPrice || p.StopDist != f.SizingStopDist {
			return false
		}
	} else if f.SizingLimitPrice != 0 || f.SizingStopDist != 0 {
		return false
	}
	oldExit, newExit := "", ""
	if p.ProactExit != nil {
		oldExit = p.ProactExit.ID
	}
	if f.ProactExit != nil {
		newExit = f.ProactExit.ID
	}
	return oldExit == newExit
}

func (s *runtimeOpeningState) verifyCarriedFill(id string, f filljournal.OrderTotals, delta int, notional, fees float64, gaps map[string]bool) error {
	r, ok := s.archive[id]
	if !ok || !sameOpeningFillRequest(f, r) {
		return fmt.Errorf("post-boundary inherited fill has no original archived request")
	}
	if delta == 0 {
		return nil
	}
	p, ok := s.pending[id]
	if !ok || !validOpeningPending(p) || !sameOpeningPendingSource(p, f) {
		return fmt.Errorf("inherited execution differs from original opening pending plan")
	}
	if p.EntryDecision == nil {
		gaps["inherited_order_entry_decision_unavailable"] = true
	}
	if pair, ok := s.checks[r.Intent.ID]; ok {
		a := pair.Prepared.Preflight.Action
		if a.Price != p.Price || a.StopDist != p.StopDist || a.Short != p.Short || a.Cover != p.Cover {
			return fmt.Errorf("opening pending plan differs from original archived preflight")
		}
	} else {
		gaps["inherited_order_original_preflight_unavailable"] = true
	}
	s.binding.CarriedFills = append(s.binding.CarriedFills, runtimeCarriedFill{RequestID: r.Intent.ID, BrokerOrderID: id, Ticker: f.Ticker, OpeningShares: p.Filled, AddedShares: delta, AddedNotionalRub: notional, AddedCommissionRub: fees, OriginalPendingPlanMatched: true})
	return nil
}

func (s *runtimeOpeningState) checkCurrentIdentities(history []submissionHistoryRecord, linked map[string]string) error {
	for _, r := range history {
		if r.Completion != nil {
			if _, exists := s.archive[r.Completion.BrokerOrderID]; exists && r.Completion.BrokerOrderID != "" {
				return fmt.Errorf("current request reused an archived broker order identity")
			}
		}
	}
	for id := range linked {
		if _, exists := s.prefix.Orders[id]; exists {
			return fmt.Errorf("current request reuses archived execution identity")
		}
	}
	return nil
}

func sortRuntimeCarriedFills(s *runtimeOpeningState) {
	if s != nil {
		sort.Slice(s.binding.CarriedFills, func(i, j int) bool {
			return s.binding.CarriedFills[i].BrokerOrderID < s.binding.CarriedFills[j].BrokerOrderID
		})
	}
}

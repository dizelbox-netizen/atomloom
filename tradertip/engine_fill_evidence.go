package main

import (
	"context"
	"time"
	"tradertip/internal/broker"
	"tradertip/internal/filljournal"
	"tradertip/internal/proactive"
	"tradertip/internal/trades"
)

// Root aliases preserve native writer/checkpoint and diagnostic contracts.
type orderFillEvidence = filljournal.OrderEvidence
type fillJournalRecord filljournal.Record

func (r fillJournalRecord) validate() error { return filljournal.Record(r).Validate() }
func fillNumber(x float64) bool             { return filljournal.Finite(x) }
func sameFillAmount(a, b float64) bool      { return filljournal.SameAmount(a, b) }

func orderFillEvidenceLocked(p *PendingOrder) *orderFillEvidence {
	o := &orderFillEvidence{EntryDecision: trades.CopyEntryDecision(p.EntryDecision), PolicyID: p.PolicyID, PolicyContextID: p.PolicyContextID, OrderID: p.OrderID, Ticker: p.Ticker, Buy: p.IsBuy, RequestedShares: p.Shares,
		CumulativeShares: p.Filled, CumulativeNotional: p.FilledNotional, CumulativeCommission: p.FilledCommission, ProactMCID: p.ProactMCID, ProactBranch: p.ProactBranch, ProactMul: p.ProactMul}
	o.ProactExit = proactive.CopyEntryExit(p.ProactExit)
	if p.StopDist != 0 {
		o.SizingLimitPrice, o.SizingStopDist = p.Price, p.StopDist
	}
	return o
}

type localOrderFills struct {
	orderFillEvidence
	RecordedDeltas         int       `json:"recordedDeltas"`
	CoverageComplete       bool      `json:"coverageComplete"`
	SizingCoverageComplete bool      `json:"sizingCoverageComplete"`
	FeesConfirmed          bool      `json:"feesConfirmed"`
	HasFeeAdjustments      bool      `json:"hasFeeAdjustments,omitempty"`
	Overfilled             bool      `json:"overfilled"`
	LastRecordedAt         time.Time `json:"lastRecordedAt"`
}

type orderFillJournal struct {
	SourceSHA256  string
	Available     bool
	LegacyRecords int
	Orders        map[string]localOrderFills
}

func readOrderFillJournal(ctx context.Context, path string) (orderFillJournal, error) {
	j, err := filljournal.Read(ctx, path)
	if err != nil {
		return orderFillJournal{}, err
	}
	return summarizeOrderFillJournal(j), nil
}

func summarizeOrderFillJournal(j filljournal.Journal) orderFillJournal {
	out := orderFillJournal{SourceSHA256: j.SourceSHA256, Available: j.Available, LegacyRecords: j.LegacyRecords}
	if j.Orders != nil {
		out.Orders = make(map[string]localOrderFills, len(j.Orders))
		for id, row := range j.Orders {
			out.Orders[id] = localOrderFills{orderFillEvidence: row.OrderEvidence, RecordedDeltas: row.RecordedDeltas, CoverageComplete: row.CoverageComplete, SizingCoverageComplete: row.SizingCoverageComplete, FeesConfirmed: row.FeesConfirmed, HasFeeAdjustments: row.HasFeeAdjustments, Overfilled: row.Overfilled, LastRecordedAt: row.LastRecordedAt}
		}
	}
	return out
}

// Equality describes two observations at different times. It cannot prove that
// the checkpoint consumed the journal, settle fees or authorise another order.
func compareOrderFills(local localOrderFills, observed broker.Order) string {
	if local.OrderID != observed.ID || local.Ticker != observed.Ticker || local.Buy != observed.IsBuy || local.RequestedShares != observed.Shares {
		return "local_identity_mismatch"
	}
	if !local.CoverageComplete || local.Overfilled {
		return "incomplete_or_disputed_local_history"
	}
	if local.CumulativeShares < observed.FilledShares {
		return "broker_ahead_of_local_snapshot"
	}
	if local.CumulativeShares > observed.FilledShares {
		return "local_ahead_of_broker_observation"
	}
	if !sameFillAmount(local.CumulativeNotional, float64(observed.FilledShares)*observed.FilledPrice) {
		return "notional_mismatch"
	}
	if observed.Commission == nil {
		return "broker_fee_unavailable"
	}
	if !local.FeesConfirmed || local.HasFeeAdjustments {
		return "local_fees_unverified"
	}
	if !sameFillAmount(local.CumulativeCommission, *observed.Commission) {
		return "commission_mismatch"
	}
	return "quantities_prices_fees_match_snapshot"
}

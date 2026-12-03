package reconciliation

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/filljournal"
	"tradertip/internal/trades"
)

func evidencedOutcome(t *testing.T) (trades.Trade, []byte, time.Time) {
	t.Helper()
	tr, raw, at := outcomeAuditFixture(t)
	entry, _ := time.Parse(time.RFC3339Nano, tr.EntryTime)
	d, err := trades.SealEntryDecision(trades.EntryDecision{At: entry.Add(-time.Second), Ticker: tr.Ticker, Buy: true, ReferencePrice: 100})
	if err != nil {
		t.Fatal(err)
	}
	tr.ContextSource, tr.EntryDecision = "snapshot", d
	basis := &trades.InitialRiskBasis{Schema: trades.InitialRiskSchema, Convention: trades.InitialRiskConvention, Ticker: tr.Ticker, OpenedShares: tr.Qty}
	var out []byte
	for _, line := range splitOutcomeRecords(raw) {
		var r filljournal.Record
		if err := json.Unmarshal(line, &r); err != nil {
			t.Fatal(err)
		}
		if r.Buy {
			r.Order.EntryDecision = trades.CopyEntryDecision(d)
			r.Order.SizingLimitPrice, r.Order.SizingStopDist = r.Price, .05
			leg := trades.InitialRiskLeg{OrderID: r.Order.OrderID, At: r.At.Format(time.RFC3339Nano), Shares: r.Shares,
				RequestedShares: r.Order.RequestedShares, CumulativeShares: r.Order.CumulativeShares,
				CumulativeNotional: r.Order.CumulativeNotional, FillPrice: r.Price, LimitPrice: r.Price, StopDist: .05}
			value, err := leg.NominalRisk()
			if err != nil {
				t.Fatal(err)
			}
			basis.Legs = append(basis.Legs, leg)
			basis.NominalRub += value
		}
		encoded, _ := json.Marshal(r)
		out = append(out, append(encoded, '\n')...)
	}
	if err := basis.Seal(); err != nil {
		t.Fatal(err)
	}
	tr.InitialRisk, tr.RMultiple = basis, tr.PnL/basis.NominalRub
	return tr, out, at
}

func TestOutcomeEvidenceMatchesEachEntryWithoutUpgradingLegacyAudit(t *testing.T) {
	tr, raw, at := evidencedOutcome(t)
	before, _ := json.Marshal(tr)
	r, err := AuditOutcomeEvidence(context.Background(), []trades.Trade{tr}, raw, at)
	if err != nil || r.Schema != "observed-outcome-evidence-v2" || r.Eligible != 1 {
		t.Fatal(r, err)
	}
	e := r.Rows[0].Evidence
	if e == nil || e.EntryExecutions != 2 || !e.InitialRiskMatched || !e.EntryDecisionMatched || tr.InitialRisk.NominalRub != 72 {
		t.Fatal(e)
	}
	old, err := AuditOutcomes(context.Background(), []trades.Trade{tr}, raw, at)
	if err != nil || old.Schema != "observed-outcome-audit-v1" || old.Rows[0].Evidence != nil {
		t.Fatal("legacy output changed", old, err)
	}
	after, _ := json.Marshal(tr)
	if !reflect.DeepEqual(before, after) || r.ExecutionAuthorized || r.LiveApproved || r.ValidatedOOS {
		t.Fatal("audit changed state or granted authority")
	}
}

func TestOutcomeEvidenceResealedRiskCannotReplaceOriginalSizing(t *testing.T) {
	for _, change := range []string{"stop", "order", "clock", "limit", "split", "coverage"} {
		t.Run(change, func(t *testing.T) {
			tr, raw, at := evidencedOutcome(t)
			b := tr.InitialRisk
			switch change {
			case "stop":
				b.Legs[0].StopDist = .1
			case "order":
				b.Legs[0].OrderID = "different-original-order"
			case "clock":
				b.Legs[1].At = at.Add(-30 * time.Second).Format(time.RFC3339Nano)
			case "limit":
				b.Legs[0].LimitPrice = 99
			case "split":
				first := b.Legs[0]
				first.Shares = 5
				first.CumulativeShares = 5
				first.CumulativeNotional = 500
				second := b.Legs[0]
				second.Shares = 5
				b.Legs = append([]trades.InitialRiskLeg{first, second}, b.Legs[1:]...)
			case "coverage":
				b.Legs[0].Shares, b.Legs[0].RequestedShares, b.Legs[0].CumulativeShares, b.Legs[0].CumulativeNotional = 14, 14, 14, 1400
				b.Legs = b.Legs[:1]
			}
			b.NominalRub = 0
			for _, leg := range b.Legs {
				amount, err := leg.NominalRisk()
				if err != nil {
					t.Fatal(err)
				}
				b.NominalRub += amount
			}
			if err := b.Seal(); err != nil {
				t.Fatal(err)
			}
			tr.RMultiple = tr.PnL / b.NominalRub
			if trades.VerifyInitialRisk(tr, at) != nil {
				t.Fatal("negative control is not internally valid")
			}
			r, err := AuditOutcomeEvidence(context.Background(), []trades.Trade{tr}, raw, at)
			if err != nil || r.Eligible != 1 || !r.Rows[0].InitialRiskVerified || r.Rows[0].Evidence.InitialRiskMatched || !r.Rows[0].Evidence.EntryDecisionMatched {
				t.Fatal("resealed denominator acquired source proof", r, err)
			}
		})
	}
}

func TestOutcomeEvidenceResealedDecisionCannotReplaceExecutionContext(t *testing.T) {
	tr, raw, at := evidencedOutcome(t)
	d := *tr.EntryDecision
	d.Score = .8
	tr.EntryDecision, _ = trades.SealEntryDecision(d)
	tr.Score = .8
	if trades.ContextLearningExclusion(tr) != "" {
		t.Fatal("negative control is not internally valid")
	}
	r, err := AuditOutcomeEvidence(context.Background(), []trades.Trade{tr}, raw, at)
	if err != nil || !r.Rows[0].ContextEligible || r.Rows[0].Evidence.EntryDecisionMatched || !r.Rows[0].Evidence.InitialRiskMatched {
		t.Fatal(r, err)
	}
}

func TestOutcomeEvidenceChecksEveryAddedEntryAndKeepsMissingSourcesExplicit(t *testing.T) {
	tr, raw, at := evidencedOutcome(t)
	var out []byte
	for i, line := range splitOutcomeRecords(raw) {
		var r filljournal.Record
		_ = json.Unmarshal(line, &r)
		if i == 2 {
			r.Order.EntryDecision = nil
			r.Order.SizingLimitPrice, r.Order.SizingStopDist = 0, 0
		}
		encoded, _ := json.Marshal(r)
		out = append(out, append(encoded, '\n')...)
	}
	r, err := AuditOutcomeEvidence(context.Background(), []trades.Trade{tr}, out, at)
	if err != nil || r.Eligible != 1 || r.Rows[0].Evidence.EntryDecisionMatched || r.Rows[0].Evidence.InitialRiskMatched {
		t.Fatal(r, err)
	}
	r, err = AuditOutcomeEvidence(context.Background(), []trades.Trade{tr}, nil, at)
	if err != nil || r.Eligible != 0 || r.Rows[0].Evidence.InitialRiskIssue != "lifecycle_source_unavailable" {
		t.Fatal(r, err)
	}
}

func TestOutcomeEvidenceFutureRecordsNeverRevealOutcomeOrSources(t *testing.T) {
	tr, raw, at := evidencedOutcome(t)
	r, err := AuditOutcomeEvidence(context.Background(), []trades.Trade{tr}, raw, at.Add(-time.Second))
	if err != nil || r.AvailableRecords != 0 || r.Rows[0].Evidence != nil || r.Rows[0].ReportedNetRub != nil {
		t.Fatal(r, err)
	}
}

func TestOutcomeEvidenceRejectsReorderedSourceClocks(t *testing.T) {
	tr, raw, at := evidencedOutcome(t)
	lines := splitOutcomeRecords(raw)
	lines[1], lines[2] = lines[2], lines[1]
	var out []byte
	for _, line := range lines {
		out = append(out, append(line, '\n')...)
	}
	if _, err := AuditOutcomeEvidence(context.Background(), []trades.Trade{tr}, out, at); err == nil {
		t.Fatal("reordered journal accepted")
	}
}

func TestOutcomeEvidenceActualPartialEntryWatermarksMatchOnce(t *testing.T) {
	tr, raw, at := evidencedOutcome(t)
	var records []filljournal.Record
	for i, line := range splitOutcomeRecords(raw) {
		var r filljournal.Record
		_ = json.Unmarshal(line, &r)
		if i == 0 {
			first := r
			first.Shares, first.Fee = 4, .4
			first.Order = new(filljournal.OrderEvidence)
			*first.Order = *r.Order
			first.Order.CumulativeShares, first.Order.CumulativeNotional, first.Order.CumulativeCommission = 4, 400, .4
			records = append(records, first)
			r.Shares, r.Fee, r.At = 6, .6, r.At.Add(time.Nanosecond)
		}
		records = append(records, r)
	}
	tr.CashFlow = trades.NewLifecycleCash(tr.Ticker, false, 0, 0)
	tr.InitialRisk.Legs = nil
	tr.InitialRisk.NominalRub = 0
	var out []byte
	for _, r := range records {
		if err := auditCashDelta(tr.CashFlow, r, r.Buy, r.Shares, r.Fee); err != nil {
			t.Fatal(err)
		}
		if r.Buy {
			o := r.Order
			leg := trades.InitialRiskLeg{OrderID: o.OrderID, At: r.At.Format(time.RFC3339Nano), Shares: r.Shares, RequestedShares: o.RequestedShares, CumulativeShares: o.CumulativeShares, CumulativeNotional: o.CumulativeNotional, LimitPrice: o.SizingLimitPrice, StopDist: o.SizingStopDist, FillPrice: r.Price}
			amount, err := leg.NominalRisk()
			if err != nil {
				t.Fatal(err)
			}
			tr.InitialRisk.Legs = append(tr.InitialRisk.Legs, leg)
			tr.InitialRisk.NominalRub += amount
		}
		encoded, _ := json.Marshal(r)
		out = append(out, append(encoded, '\n')...)
	}
	_ = tr.InitialRisk.Seal()
	tr.RMultiple = tr.PnL / tr.InitialRisk.NominalRub
	r, err := AuditOutcomeEvidence(context.Background(), []trades.Trade{tr}, out, at)
	if err != nil || r.Eligible != 1 || r.Evidence.FinancialRiskAndDecisionEligible != 1 || r.Rows[0].Evidence.EntryExecutions != 3 {
		t.Fatal(r, err)
	}
}

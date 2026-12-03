package reconciliation

import (
	"context"
	"encoding/json"
	"math"
	"testing"
	"time"

	"tradertip/internal/filljournal"
	"tradertip/internal/trades"
)

func outcomeAuditFixture(t *testing.T) (trades.Trade, []byte, time.Time) {
	t.Helper()
	at := time.Date(2026, 9, 1, 10, 0, 0, 0, time.UTC)
	c := trades.NewLifecycleCash("A", false, 0, 0)
	var raw []byte
	for i, leg := range []struct {
		buy        bool
		shares     int
		price, fee float64
		id         string
	}{{true, 10, 100, 1, "b1"}, {false, 4, 101, .4, "s1"}, {true, 4, 110, .44, "b2"}, {false, 10, 100, 1, "s2"}} {
		when := at.Add(time.Duration(i) * time.Minute)
		r := filljournal.Record{Version: 1, Ticker: "A", Buy: leg.buy, Shares: leg.shares, Price: leg.price, Fee: leg.fee, FeeSource: "broker", At: when,
			Order: &filljournal.OrderEvidence{OrderID: leg.id, Ticker: "A", Buy: leg.buy, RequestedShares: leg.shares, CumulativeShares: leg.shares, CumulativeNotional: float64(leg.shares) * leg.price, CumulativeCommission: leg.fee}}
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		raw = append(raw, append(b, '\n')...)
		if err := c.Record(trades.LifecycleCashEvent{Entry: leg.buy, Shares: leg.shares, OriginalShares: leg.shares, Price: leg.price, Fee: leg.fee, OriginalFee: leg.fee, FeeSource: "broker", At: when.Format(time.RFC3339Nano), OrderID: leg.id, RequestedShares: leg.shares, CumulativeShares: leg.shares, CumulativeNotional: float64(leg.shares) * leg.price}); err != nil {
			t.Fatal(err)
		}
	}
	exit := at.Add(3 * time.Minute)
	tr := trades.Trade{ID: "declared", Ticker: "A", Qty: 14, EntryPrice: 1440.0 / 14, ExitPrice: 1404.0 / 14, Commission: 2.84, CommissionSource: "broker", PnL: -38.84, PnLPct: -38.84 / 1440 * 100, EntryTime: at.Format(time.RFC3339Nano), ExitTime: exit.Format(time.RFC3339Nano), CashFlow: c, PnLPctBasis: trades.LifecycleNotionalReturn}
	return tr, raw, exit
}

func TestOutcomeAuditMatchesRecordedCashWithoutBrokerAuthority(t *testing.T) {
	tr, raw, at := outcomeAuditFixture(t)
	r, err := AuditOutcomes(context.Background(), []trades.Trade{tr}, raw, at)
	if err != nil || r.SourceMatched != 1 || r.Eligible != 1 || r.OpenObservedPositions != 0 || math.Abs(r.AvailableReportedNetRub+38.84) > 1e-10 {
		t.Fatal(r, err)
	}
	if r.Rows[0].ContextEligible || r.Rows[0].InitialRiskVerified || r.ExecutionAuthorized || r.LiveApproved || r.ValidatedOOS {
		t.Fatal("cash arithmetic became context, risk, or execution authority", r)
	}
	if tr.CashFlow.ExitNotionalRub != 1404 {
		t.Fatal("audit mutated the source")
	}
}

func TestOutcomeAuditMissingExecutionCannotMatchClaimedOutcome(t *testing.T) {
	tr, raw, at := outcomeAuditFixture(t)
	var records []filljournal.Record
	for _, line := range splitOutcomeRecords(raw) {
		var r filljournal.Record
		_ = json.Unmarshal(line, &r)
		records = append(records, r)
	}
	var missing []byte
	for i, r := range records {
		if i == 1 {
			continue
		}
		b, _ := json.Marshal(r)
		missing = append(missing, append(b, '\n')...)
	}
	r, err := AuditOutcomes(context.Background(), []trades.Trade{tr}, missing, at)
	if err != nil || r.SourceMatched != 0 || r.Eligible != 0 || r.Rows[0].SourceIssue != "complete_recorded_lifecycle_not_found" || r.AvailableReportedNetRub != tr.PnL {
		t.Fatal("missing fill was inferred or reported loss was erased", r, err)
	}
}

func TestOutcomeAuditFutureAndDuplicateSourcesAreNotIndependentEvidence(t *testing.T) {
	tr, raw, at := outcomeAuditFixture(t)
	copy := trades.CopyTrade(tr)
	copy.ID = "copy"
	r, err := AuditOutcomes(context.Background(), []trades.Trade{tr, copy}, raw, at)
	if err != nil || r.Eligible != 0 || r.Admission.Excluded["conflicting_execution_source"] != 2 {
		t.Fatal("renamed executions counted twice", r, err)
	}
	r, err = AuditOutcomes(context.Background(), []trades.Trade{tr}, raw, at.Add(-time.Second))
	if err != nil || r.Eligible != 0 || r.AvailableRecords != 0 || r.AvailableReportedNetRub != 0 || r.FutureFillRecords != 1 || r.Rows[0].ReportedNetRub != nil {
		t.Fatal("future P/L entered past audit", r, err)
	}
}

func TestOutcomeAuditRejectsMalformedAndCancelledInputs(t *testing.T) {
	tr, raw, at := outcomeAuditFixture(t)
	for _, bad := range [][]byte{raw[:len(raw)-1], append(append([]byte(nil), raw...), []byte("bad\n")...)} {
		if _, err := AuditOutcomes(context.Background(), []trades.Trade{tr}, bad, at); err == nil {
			t.Fatal("valid prefix hid incomplete evidence")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := AuditOutcomes(ctx, []trades.Trade{tr}, raw, at); err == nil {
		t.Fatal("cancelled audit continued")
	}
}

func TestOutcomeAuditMatchingCashCannotConcealMissingOrderPrefix(t *testing.T) {
	tr, raw, at := outcomeAuditFixture(t)
	cash := trades.NewLifecycleCash("A", false, 0, 0)
	var incomplete []byte
	for i, line := range splitOutcomeRecords(raw) {
		var r filljournal.Record
		if err := json.Unmarshal(line, &r); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			r.Order.RequestedShares, r.Order.CumulativeShares, r.Order.CumulativeNotional = 11, 11, 1100
		}
		// The declared source matches exactly, yet lacks an earlier share.
		if err := auditCashDelta(cash, r, r.Buy, r.Shares, r.Fee); err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(r)
		incomplete = append(incomplete, append(b, '\n')...)
	}
	tr.CashFlow = cash
	r, err := AuditOutcomes(context.Background(), []trades.Trade{tr}, incomplete, at)
	if err != nil || r.SourceMatched != 1 || r.Eligible != 0 || r.Rows[0].SourceIssue != "incomplete_execution_prefix" {
		t.Fatal("matching cash disguised incomplete native order history", r, err)
	}
}

func splitOutcomeRecords(raw []byte) [][]byte {
	var out [][]byte
	start := 0
	for i, b := range raw {
		if b == '\n' {
			out = append(out, raw[start:i])
			start = i + 1
		}
	}
	return out
}

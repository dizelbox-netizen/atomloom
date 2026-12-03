package trades

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"
	"time"
)

func cashTestEvent(entry bool, shares int, price, fee float64, at time.Time) LifecycleCashEvent {
	return LifecycleCashEvent{Entry: entry, Shares: shares, OriginalShares: shares, Price: price, Fee: fee, OriginalFee: fee, FeeSource: "broker", At: at.Format(time.RFC3339Nano)}
}

func TestLifecycleCashHandComputedPartialExitAndAddition(t *testing.T) {
	at := time.Date(2026, 9, 1, 10, 0, 0, 0, time.UTC)
	for _, short := range []bool{false, true} {
		c := NewLifecycleCash("A", short, 0, 0)
		for i, e := range []LifecycleCashEvent{
			cashTestEvent(true, 10, 100, 1, at), cashTestEvent(false, 4, 101, .4, at.Add(time.Minute)),
			cashTestEvent(true, 4, 110, .44, at.Add(2*time.Minute)), cashTestEvent(false, 10, 100, 1, at.Add(3*time.Minute)),
		} {
			if err := c.Record(e); err != nil {
				t.Fatal(i, err)
			}
		}
		gross := -36.0
		if short {
			gross = 36
		}
		entry, exit, pct, err := c.Closed("A", short, 14, gross, 2.84, at.Add(3*time.Minute))
		if err != nil || !CashAmountEqual(entry, 1440.0/14) || !CashAmountEqual(exit, 1404.0/14) || !CashAmountEqual(pct, (gross-2.84)/1440*100) {
			t.Fatal("cash identity failed", short, entry, exit, pct, err)
		}
		tr := Trade{Ticker: "A", Qty: 14, IsShort: short, CashFlow: c, PnLPctBasis: LifecycleNotionalReturn, EntryPrice: entry, ExitPrice: exit, PnLPct: pct, PnL: gross - 2.84, Commission: 2.84, CommissionSource: "broker"}
		if err := VerifyLifecycleCash(tr, at.Add(3*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLifecycleCashConservesOpenPositionCostBasis(t *testing.T) {
	at := time.Now()
	c := NewLifecycleCash("A", false, 0, 0)
	for _, e := range []LifecycleCashEvent{cashTestEvent(true, 10, 100, 1, at), cashTestEvent(false, 4, 101, .4, at), cashTestEvent(true, 4, 110, .44, at)} {
		if err := c.Record(e); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.Position("A", false, 14, 10, 104, 4, 1.84, at); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := c.Closed("A", false, 14, 4, 1.84, at); err == nil {
		t.Fatal("open position became a completed outcome")
	}
}

func TestLifecycleCashInvalidEventsAreAtomic(t *testing.T) {
	at := time.Now()
	c := NewLifecycleCash("A", false, 0, 0)
	if err := c.Record(cashTestEvent(true, 10, 100, 1, at)); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"time", "future prefix", "fee allocation", "nonfinite", "overclose", "order watermark", "quantity"} {
		t.Run(kind, func(t *testing.T) {
			e := cashTestEvent(false, 10, 100, 1, at)
			switch kind {
			case "time":
				e.At = "invalid"
			case "future prefix":
				e.At = at.Add(-time.Second).Format(time.RFC3339Nano)
			case "fee allocation":
				e.Fee = 2
			case "nonfinite":
				e.Price = math.Inf(1)
			case "overclose":
				e.Shares, e.OriginalShares = 11, 11
			case "order watermark":
				e.OrderID, e.RequestedShares, e.CumulativeShares, e.CumulativeNotional = "order", 10, 11, 1000
			case "quantity":
				e.Shares = 0
			}
			before := *c
			if err := c.Record(e); err == nil || !reflect.DeepEqual(before, *c) {
				t.Fatal("invalid event modified captured cash", kind)
			}
		})
	}
	var missing *LifecycleCash
	if err := missing.Record(cashTestEvent(true, 1, 100, 0, at)); err == nil {
		t.Fatal("nil source accepted")
	}
}

func TestLifecycleCashLegacyPrefixRemainsUnverified(t *testing.T) {
	at := time.Now()
	c := NewLifecycleCash("A", false, 6, 10)
	c.SeedFeesRub = 1.4
	if err := c.Seal(); err != nil {
		t.Fatal(err)
	}
	if err := c.Record(cashTestEvent(false, 6, 100, .6, at)); err != nil {
		t.Fatal(err)
	}
	if err := c.Position("A", false, 10, 0, 0, -7, 2, at); err != nil {
		t.Fatal("known saved totals lost", err)
	}
	if _, _, _, err := c.Closed("A", false, 10, -7, 2, at); err == nil {
		t.Fatal("missing entry and partial exits were manufactured")
	}
}

func TestLifecycleCashCopyPersistenceAndLearningAdmission(t *testing.T) {
	at := time.Now().Add(-time.Minute)
	tr := learningFixture("cash", at)
	c := syntheticOutcomeCash(tr).CashFlow
	tr.CashFlow, tr.PnLPctBasis = c, LifecycleNotionalReturn
	if got := LearningOutcomeExclusion(tr, at); got != "" {
		t.Fatal("valid hand-computed outcome rejected", got)
	}
	raw, err := json.Marshal(tr)
	if err != nil {
		t.Fatal(err)
	}
	var restored Trade
	if err := json.Unmarshal(raw, &restored); err != nil || VerifyLifecycleCash(restored, at) != nil {
		t.Fatal("cash identity changed on persistence", err)
	}
	for _, kind := range []string{"digest", "return", "entry average", "exit average", "basis", "missing source", "fee provenance"} {
		changed := CopyTrade(tr)
		switch kind {
		case "digest":
			changed.CashFlow.EntryNotionalRub++
		case "return":
			changed.PnLPct++
		case "entry average":
			changed.EntryPrice++
		case "exit average":
			changed.ExitPrice++
		case "basis":
			changed.PnLPctBasis = LegacyUnverifiedReturn
		case "missing source":
			changed.CashFlow = nil
		case "fee provenance":
			changed.CashFlow.UnconfirmedFees = true
			_ = changed.CashFlow.Seal()
		}
		if got := LearningOutcomeExclusion(changed, at); got != "unverified_lifecycle_cash" {
			t.Fatal("inconsistent cash entered learning", kind, got)
		}
		if VerifyLifecycleCash(tr, at) != nil {
			t.Fatal("copy aliases original cash source")
		}
	}
}

package trades

import (
	"encoding/json"
	"math"
	"testing"
	"time"
)

func initialRiskTestBasis(t *testing.T) (*InitialRiskBasis, time.Time) {
	t.Helper()
	at := time.Date(2026, 11, 11, 10, 0, 0, 0, time.UTC)
	b := &InitialRiskBasis{Schema: InitialRiskSchema, Convention: InitialRiskConvention, Ticker: "A", OpenedShares: 10, NominalRub: 20,
		Legs: []InitialRiskLeg{
			{OrderID: "first", At: at.Format(time.RFC3339Nano), Shares: 5, RequestedShares: 5, CumulativeShares: 5, CumulativeNotional: 500, LimitPrice: 100, StopDist: .02, FillPrice: 100},
			{OrderID: "second", At: at.Add(time.Minute).Format(time.RFC3339Nano), Shares: 5, RequestedShares: 5, CumulativeShares: 5, CumulativeNotional: 510, LimitPrice: 102, StopDist: 2.0 / 102, FillPrice: 102},
		}}
	if err := b.Seal(); err != nil {
		t.Fatal(err)
	}
	return b, at
}

func TestInitialRiskManualNominalSumAndNetR(t *testing.T) {
	b, at := initialRiskTestBasis(t)
	end := at.Add(2 * time.Minute)
	if amount, err := b.Denominator("A", 10, end); err != nil || amount != 20 {
		t.Fatal(amount, err)
	}
	tr := Trade{Ticker: "A", Qty: 10, PnL: -12, RMultiple: -.6, EntryTime: at.Format(time.RFC3339Nano), ExitTime: end.Format(time.RFC3339Nano), InitialRisk: b}
	if err := VerifyInitialRisk(tr, end); err != nil {
		t.Fatal("net PnL after two RUB fees not respected", err)
	}
	tr.RMultiple = -.5 // gross PnL cannot replace the net numerator
	if VerifyInitialRisk(tr, end) == nil {
		t.Fatal("gross R accepted in place of net R")
	}
}

func TestInitialRiskIntegrityRejectsChangedSourceAndFuture(t *testing.T) {
	original, at := initialRiskTestBasis(t)
	for name, edit := range map[string]func(*InitialRiskBasis){
		"amount":    func(b *InitialRiskBasis) { b.NominalRub = 10 },
		"price":     func(b *InitialRiskBasis) { b.Legs[0].FillPrice = 101 },
		"stop":      func(b *InitialRiskBasis) { b.Legs[0].StopDist = .01 },
		"shares":    func(b *InitialRiskBasis) { b.OpenedShares++ },
		"ticker":    func(b *InitialRiskBasis) { b.Ticker = "B" },
		"duplicate": func(b *InitialRiskBasis) { b.Legs[1] = b.Legs[0] },
		"future":    func(b *InitialRiskBasis) { b.Legs[1].At = at.Add(time.Hour).Format(time.RFC3339Nano) },
	} {
		t.Run(name, func(t *testing.T) {
			b := CopyInitialRisk(original)
			edit(b)
			if b.Integrity("A", 10, at.Add(2*time.Minute)) == nil {
				t.Fatal("unsealed changed source accepted")
			}
			if err := b.Seal(); err != nil {
				t.Fatal(err)
			}
			if name == "amount" || name == "shares" || name == "ticker" || name == "duplicate" || name == "future" {
				if b.Integrity("A", 10, at.Add(2*time.Minute)) == nil {
					t.Fatal("resealed inconsistent source accepted", name)
				}
			}
		})
	}
}

func TestInitialRiskUnknownAndSerializationNeverInventCoverage(t *testing.T) {
	b, at := initialRiskTestBasis(t)
	b.Issue = "prior_entry_risk_unavailable"
	b.OpenedShares = 15
	_ = b.Seal()
	if b.Integrity("A", 15, at.Add(time.Hour)) != nil {
		t.Fatal("explicitly incomplete source lost known legs")
	}
	if _, err := b.Denominator("A", 15, at.Add(time.Hour)); err == nil {
		t.Fatal("partial source supplied a complete risk denominator")
	}
	raw, _ := json.Marshal(b)
	var saved InitialRiskBasis
	_ = json.Unmarshal(raw, &saved)
	if saved.Issue == "" || saved.NominalRub != 20 || saved.Integrity("A", 15, at.Add(time.Hour)) != nil {
		t.Fatal("serialization erased uncertainty")
	}
	copy := CopyTrade(Trade{InitialRisk: b})
	b.Legs[0].FillPrice = 999
	if copy.InitialRisk.Legs[0].FillPrice != 100 {
		t.Fatal("caller mutation changed copied historical source")
	}
}

func TestInitialRiskNonpositiveAndNonfiniteAreUnknown(t *testing.T) {
	b, _ := initialRiskTestBasis(t)
	for _, value := range []float64{0, -1, math.NaN(), math.Inf(1), math.MaxFloat64} {
		leg := b.Legs[0]
		leg.FillPrice = value
		if _, err := leg.NominalRisk(); err == nil {
			t.Fatal("invalid or overflowing execution admitted", value)
		}
	}
	leg := b.Legs[0]
	leg.FillPrice = 97 // fill below original stop 98 has no positive nominal R basis
	if _, err := leg.NominalRisk(); err == nil {
		t.Fatal("better fill below stop invented positive risk")
	}
}

func TestInitialRiskLongConventionCannotValidateShortOutcome(t *testing.T) {
	b, at := initialRiskTestBasis(t)
	tr := Trade{Ticker: "A", Qty: 10, IsShort: true, PnL: -10, RMultiple: -.5, EntryTime: at.Format(time.RFC3339Nano), ExitTime: at.Add(2 * time.Minute).Format(time.RFC3339Nano), InitialRisk: b}
	if VerifyInitialRisk(tr, at.Add(time.Hour)) == nil {
		t.Fatal("long-only original risk accepted a short outcome")
	}
}

func TestInitialRiskCopyPreservesEmptySourceIdentity(t *testing.T) {
	b := &InitialRiskBasis{Schema: InitialRiskSchema, Convention: InitialRiskConvention, Ticker: "A", OpenedShares: 10, Legs: []InitialRiskLeg{}, Issue: "original_order_sizing_unavailable"}
	if err := b.Seal(); err != nil {
		t.Fatal(err)
	}
	copy := CopyInitialRisk(b)
	if copy.Legs == nil || copy.Integrity("A", 10, time.Now()) != nil || copy.Digest != b.Digest {
		t.Fatal("copy converted an empty source to null and changed its identity")
	}
}

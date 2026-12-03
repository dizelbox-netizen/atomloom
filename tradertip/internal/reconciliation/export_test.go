package reconciliation

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"
)

func fixture() Export {
	start := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	at := start.Add(time.Hour)
	return Export{Version: 1, Account: "fixture", Currency: "RUB", FeeConvention: "SEPARATE", CoverageComplete: true, FeesFinal: true, SourceSHA256: []string{strings.Repeat("a", 64)},
		Opening: Snapshot{At: start, Cash: "10000", Positions: map[string]int64{}}, Closing: Snapshot{At: start.Add(24 * time.Hour), Cash: "9549.225", Positions: map[string]int64{"instrument-A": 5}},
		Operations: []Operation{
			{ID: "fill1", At: at, Kind: "BUY", Instrument: "instrument-A", OrderID: "buy", Quantity: 4, Price: "100", CashDelta: "-400"},
			{ID: "fill2", At: at, Kind: "BUY", Instrument: "instrument-A", OrderID: "buy", Quantity: 6, Price: "100", CashDelta: "-600"},
			{ID: "fee1", At: at, Kind: "FEE", OrderID: "buy", CashDelta: "-0.5"},
			{ID: "fill3", At: at.Add(time.Hour), Kind: "SELL", Instrument: "instrument-A", OrderID: "sell", Quantity: 5, Price: "110", CashDelta: "550"},
			{ID: "fee2", At: at.Add(time.Hour), Kind: "FEE", OrderID: "sell", CashDelta: "-0.275"},
		}, LocalOrders: []LocalOrder{{OrderID: "buy", Instrument: "instrument-A", Side: "BUY", Quantity: 10, Notional: "1000", Fee: "0.5"}, {OrderID: "sell", Instrument: "instrument-A", Side: "SELL", Quantity: 5, Notional: "550", Fee: "0.275"}}}
}

func TestExactCashPositionsAndPartialFills(t *testing.T) {
	x := fixture()
	before, _ := json.Marshal(x)
	r, err := Check(x)
	if err != nil || r.Status != "EXPORT_CONSISTENT" || r.ExpectedCash != "9549.225000000" || r.ExpectedPositions["instrument-A"] != 5 || r.Orders != 2 {
		t.Fatalf("manual calculation mismatch: %+v %v", r, err)
	}
	after, _ := json.Marshal(x)
	if string(before) != string(after) {
		t.Fatal("input modified")
	}
	if r.MayClearHolds || !r.ReadOnly {
		t.Fatal("export comparison authorised execution")
	}
}

func TestLateFeesAndMissingExecutionRemainDifferences(t *testing.T) {
	x := fixture()
	x.LocalOrders[0].Fee = "0.3"
	x.LocalOrders[0].Quantity = 4
	x.LocalOrders[0].Notional = "400"
	r, err := Check(x)
	if err != nil || r.Status != "REQUIRES_RECONCILIATION" || len(r.Differences) != 3 {
		t.Fatalf("late fee/partial fill hidden: %+v %v", r, err)
	}
	if r.Differences[1].Kind != "local_fee" || r.Differences[1].Expected != "0.500000000" {
		t.Fatal(r.Differences)
	}
}

func TestMissingEvidenceCannotCertifyZeroFeesOrCompleteness(t *testing.T) {
	for _, change := range []func(*Export){
		func(x *Export) { x.CoverageComplete = false }, func(x *Export) { x.FeesFinal = false }, func(x *Export) { x.SourceSHA256 = nil }, func(x *Export) { x.LocalOrders = nil },
		func(x *Export) {
			x.Operations = append(x.Operations[:2], x.Operations[3:]...)
			x.Closing.Cash = "9549.725"
		},
	} {
		x := fixture()
		change(&x)
		r, err := Check(x)
		if err != nil || r.Status != "REQUIRES_RECONCILIATION" || len(r.Blockers) == 0 {
			t.Fatal("incomplete evidence accepted", r, err)
		}
	}
}

func TestInvalidExportsFailClosed(t *testing.T) {
	for _, change := range []func(*Export){
		func(x *Export) { x.Operations = append(x.Operations, x.Operations[0]) },
		func(x *Export) { x.Opening.Positions = nil },
		func(x *Export) { x.Operations = nil },
		func(x *Export) { x.Opening.Positions["instrument-A"] = math.MaxInt64 },
		func(x *Export) { x.Operations[0].CashDelta = "-400.5" }, // already embedded fee must not be charged again
		func(x *Export) { x.Operations[0].At = x.Closing.At },
		func(x *Export) { x.Operations[0].Price = "NaN" }, func(x *Export) { x.Opening.Cash = "1/3" },
		func(x *Export) { x.Operations[0].Kind = "TRANSFER" }, func(x *Export) { x.Currency = "USD" },
		func(x *Export) { x.Operations[0].Quantity = math.MaxInt64 },
		func(x *Export) { x.Operations[0].CashDelta = "-400.0000000001" },
		func(x *Export) { x.Operations[0].OrderID = "sell" },
		func(x *Export) { x.Operations[2].CashDelta = "0.5" },
		func(x *Export) { x.Operations[0].Kind = "SELL"; x.Operations[0].CashDelta = "400" },
	} {
		x := fixture()
		change(&x)
		if _, err := Check(x); err == nil {
			t.Fatal("invalid export accepted")
		}
	}
}

func TestDepositWithdrawalDividendAndTaxReconcileWithoutTradingPnLClaim(t *testing.T) {
	x := fixture()
	at := x.Opening.At
	x.Operations = append(x.Operations, Operation{ID: "deposit", At: at, Kind: "DEPOSIT", CashDelta: "100"}, Operation{ID: "withdraw", At: at, Kind: "WITHDRAWAL", CashDelta: "-40"}, Operation{ID: "dividend", At: at, Kind: "DIVIDEND", CashDelta: "10"}, Operation{ID: "tax", At: at, Kind: "TAX", CashDelta: "-1.3"})
	x.Closing.Cash = "9617.925"
	r, err := Check(x)
	if err != nil || r.Status != "EXPORT_CONSISTENT" {
		t.Fatal(r, err)
	}
}

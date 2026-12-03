package broker

import (
	"errors"
	"testing"
)

func TestReductionPreflightRequiresOrderService(t *testing.T) {
	pf, _, names := snapshotFixture()
	api := &fakeAccountOperations{pf: pf}
	b := &Tinkoff{accID: "selected", operations: api, byFigi: names}
	// No client, token or order service exists. A position-only read must not
	// declare a LIVE reduction safe when competing orders cannot be read.
	if err := b.checkLiveCapital("SBER", 5, 100, false); err == nil {
		t.Fatal("reduction bypassed unavailable working-order service")
	}
}

type reductionReadBroker struct {
	*Tinkoff
	orders        []Order
	ordersErr     error
	positionLists [][]Position
	positionReads int
}

func (b *reductionReadBroker) WorkingOrders() ([]Order, error) { return b.orders, b.ordersErr }
func (b *reductionReadBroker) Positions() ([]Position, error) {
	if b.positionLists != nil {
		i := b.positionReads
		b.positionReads++
		if i >= len(b.positionLists) {
			i = len(b.positionLists) - 1
		}
		return b.positionLists[i], nil
	}
	return b.Tinkoff.Positions()
}

func TestReductionCapacityUsesUnfilledRemainder(t *testing.T) {
	for _, tc := range []struct {
		name          string
		held          int
		buy, orderBuy bool
		ticker        string
		want          int
	}{
		{"partial sale", 10, false, false, "A", 6},
		{"partial cover", -10, true, true, "A", 6},
		{"opposite direction", 10, false, true, "A", 10},
		{"another instrument", 10, false, false, "B", 10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := Order{ID: "working", Ticker: tc.ticker, IsBuy: tc.orderBuy, Shares: 8, FilledShares: 4, FilledPrice: 100, Price: 100, Status: StatusPartial}
			got, err := ReductionCapacity("A", tc.buy, tc.held, []Order{o})
			if err != nil || got != tc.want {
				t.Fatalf("capacity=%d want=%d error=%v", got, tc.want, err)
			}
		})
	}
}

func TestReductionPreflightRejectsReservedOrUnknownOrders(t *testing.T) {
	for _, kind := range []string{"outage", "fully reserved", "partial reserved", "duplicate", "unknown status", "missing ID"} {
		t.Run(kind, func(t *testing.T) {
			o := Order{ID: "external", Ticker: "A", Shares: 10, Price: 100, Status: StatusWorking}
			b := &reductionReadBroker{positionLists: [][]Position{{{Ticker: "A", Qty: 10, AvgPrice: 100}}}, orders: []Order{o}}
			switch kind {
			case "outage":
				b.ordersErr = errors.New("orders offline")
			case "partial reserved":
				b.orders[0].FilledShares = 3
				b.orders[0].FilledPrice = 100
				b.orders[0].Status = StatusPartial
			case "duplicate":
				b.orders = append(b.orders, o)
			case "unknown status":
				b.orders[0].Status = "future-status"
			case "missing ID":
				b.orders[0].ID = ""
			}
			if err := checkCapitalWithBroker(b, 10000, "A", 5, 100, false); err == nil {
				t.Fatal("unsafe adapter reduction admitted")
			}
		})
	}
}

func TestReductionPreflightAllowsExactUncommittedResidual(t *testing.T) {
	for _, buy := range []bool{false, true} {
		held := 10
		if buy {
			held = -10
		}
		b := &reductionReadBroker{positionLists: [][]Position{{{Ticker: "A", Qty: held, AvgPrice: 100}}}, orders: []Order{{ID: "working", Ticker: "A", IsBuy: buy, Shares: 8, FilledShares: 4, FilledPrice: 100, Price: 100, Status: StatusPartial}}}
		if err := checkCapitalWithBroker(b, 10000, "A", 6, 100, buy); err != nil {
			t.Fatalf("available residual rejected: %v", err)
		}
		if err := checkCapitalWithBroker(b, 10000, "A", 7, 100, buy); err == nil {
			t.Fatal("overcommitted residual admitted")
		}
	}
}

func TestReductionPreflightRejectsPositionChangeBetweenEndpoints(t *testing.T) {
	b := &reductionReadBroker{positionLists: [][]Position{{{Ticker: "A", Qty: 10, AvgPrice: 100}}, {{Ticker: "A", Qty: 6, AvgPrice: 100}}}}
	if err := checkCapitalWithBroker(b, 10000, "A", 5, 100, false); err == nil {
		t.Fatal("position changed during preflight but reduction admitted")
	}
}

func TestReductionPreflightCashOutageDoesNotBlockVerifiedExit(t *testing.T) {
	pf, _, names := snapshotFixture()
	api := &fakeAccountOperations{pf: pf, err: errors.New("cash offline")}
	b := &reductionReadBroker{Tinkoff: &Tinkoff{accID: "selected", operations: api, byFigi: names}}
	if err := checkCapitalWithBroker(b, 10000, "SBER", 5, 0, false); err != nil || api.cashReads != 0 {
		t.Fatalf("verified exit depends on cash/quotes: %v", err)
	}
}

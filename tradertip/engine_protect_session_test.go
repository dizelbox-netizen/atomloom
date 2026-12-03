package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
)

type protectionSessionBroker struct {
	fakeBroker
	availabilityErr   error
	limitErr          error
	availabilityCalls int
	marketChecks      []bool
}

func (b *protectionSessionBroker) OrderState(string) (*broker.OrderState, error) {
	return &broker.OrderState{Status: statusCanceled}, nil
}

type marketProtectionSessionBroker struct {
	*protectionSessionBroker
}

func (b *marketProtectionSessionBroker) MarketOrderSupported() bool { return true }

func (b *marketProtectionSessionBroker) Sell(ticker string, shares int, price float64) (*broker.Order, error) {
	order, err := b.fakeBroker.Sell(ticker, shares, price)
	if err == nil && price == 0 {
		order.Status, order.FilledShares = broker.StatusWorking, 0
	}
	return order, err
}

func (b *protectionSessionBroker) TradingAvailableContext(ctx context.Context, ticker string, market bool) error {
	b.availabilityCalls++
	b.marketChecks = append(b.marketChecks, market)
	if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > broker.OperationTimeout {
		return errors.New("availability read requires the operation deadline")
	}
	if ticker != "SBER" {
		return errors.New("unexpected instrument")
	}
	if !market && b.limitErr != nil {
		return b.limitErr
	}
	return b.availabilityErr
}

func protectionSessionEngine(b *protectionSessionBroker) *Engine {
	e := newExecutionTestEngine(EngineConfig{ProtectTake: true, ProtectPct: .015},
		b, broker.NewJournal(""), nil, execution.CostModel{}, false)
	e.ledger["SBER"] = &ledgerPos{qty: 100, avg: 100}
	e.prevPrice["SBER"] = 100
	e.sessionOpen = func() bool { return false }
	return e
}

func TestProtectSessionAvailableInstrumentReachesNormalMaintenance(t *testing.T) {
	b := &protectionSessionBroker{fakeBroker: fakeBroker{
		positions: []broker.Position{{Ticker: "SBER", Qty: 100, AvgPrice: 100}}, balance: 10000,
	}}
	e := protectionSessionEngine(b)
	e.ensureProtectsContext(context.Background())
	if b.availabilityCalls == 0 || b.sells != 1 || b.buys != 0 {
		t.Fatalf("instrument availability did not drive protective maintenance: reads=%d sells=%d buys=%d",
			b.availabilityCalls, b.sells, b.buys)
	}
}

func TestProtectSessionClosedInstrumentPreservesExistingCover(t *testing.T) {
	b := &protectionSessionBroker{availabilityErr: errors.New("instrument auction")}
	e := protectionSessionEngine(b)
	p := protectOrder(e, "SBER")
	p.Price = 99 // A replacement would be required during normal trading.
	e.maintainPositionProtectsContext(context.Background())
	if b.availabilityCalls != 1 || b.cancels != 0 || b.sells != 0 || p.Status != statusWorking {
		t.Fatalf("closed instrument changed protective cover: reads=%d cancels=%d sells=%d order=%+v",
			b.availabilityCalls, b.cancels, b.sells, p)
	}
	if e.protectStreakCount("SBER") != 0 {
		t.Fatal("availability refusal advanced the rejection escalation")
	}
}

func TestProtectSessionOrphanCancellationRemainsReachable(t *testing.T) {
	b := &protectionSessionBroker{availabilityErr: errors.New("market closed")}
	e := protectionSessionEngine(b)
	delete(e.ledger, "SBER")
	p := protectOrder(e, "SBER")
	e.ensureProtectsContext(context.Background())
	if b.cancels != 1 || b.sells != 0 || b.availabilityCalls != 0 || p.Status != statusCanceled {
		t.Fatalf("orphan cancellation depended on a trading session: cancels=%d sells=%d reads=%d order=%+v",
			b.cancels, b.sells, b.availabilityCalls, p)
	}
}

func TestProtectSessionUnavailableStatusCreatesNoRejectionOrSubmission(t *testing.T) {
	for _, market := range []bool{false, true} {
		t.Run(map[bool]string{false: "limit", true: "market"}[market], func(t *testing.T) {
			b := &protectionSessionBroker{availabilityErr: errors.New("status service unavailable")}
			e := protectionSessionEngine(b)
			if market {
				e.protectStreak["SBER"] = protectMarketFallbackN
			}
			before := e.protectStreakCount("SBER")
			e.placeProtectContext(context.Background(), "SBER", 100)
			if b.availabilityCalls != 1 || b.sells != 0 || len(e.Orders()) != 0 || e.protectStreakCount("SBER") != before {
				t.Fatalf("unknown session mutated execution state: reads=%d sells=%d orders=%+v",
					b.availabilityCalls, b.sells, e.Orders())
			}
			if len(b.marketChecks) != 1 || b.marketChecks[0] != market {
				t.Fatal("availability checked the wrong order type", b.marketChecks)
			}
		})
	}
}

func TestProtectSessionExistingCoverAndCanceledContextAvoidReads(t *testing.T) {
	b := &protectionSessionBroker{availabilityErr: errors.New("unused")}
	e := protectionSessionEngine(b)
	protectOrder(e, "SBER")
	e.ensureProtectsContext(context.Background())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	e.ensureProtectsContext(ctx)
	if b.availabilityCalls != 0 || b.cancels != 0 || b.sells != 0 {
		t.Fatalf("covered or canceled operation performed work: reads=%d cancels=%d sells=%d",
			b.availabilityCalls, b.cancels, b.sells)
	}
}

func TestProtectSessionRetryBackoffPreservesCoverWithoutStatusRead(t *testing.T) {
	b := &protectionSessionBroker{availabilityErr: errors.New("unused")}
	e := protectionSessionEngine(b)
	p := protectOrder(e, "SBER")
	p.Price = 99
	e.protectErr["SBER"] = time.Now()
	e.ensureProtectsContext(context.Background())
	if b.availabilityCalls != 0 || b.cancels != 0 || b.sells != 0 || p.Status != statusWorking {
		t.Fatalf("retry backoff changed cover or requested status: reads=%d cancels=%d sells=%d",
			b.availabilityCalls, b.cancels, b.sells)
	}
}

func TestProtectSessionFreshMarketAvailabilityOverridesLegacyClock(t *testing.T) {
	base := &protectionSessionBroker{fakeBroker: fakeBroker{
		positions: []broker.Position{{Ticker: "SBER", Qty: 100, AvgPrice: 100}}, balance: 10000,
	}}
	b := &marketProtectionSessionBroker{protectionSessionBroker: base}
	e := newExecutionTestEngine(EngineConfig{ProtectTake: true, ProtectPct: .015},
		b, broker.NewJournal(""), nil, execution.CostModel{}, false)
	e.ledger["SBER"] = &ledgerPos{qty: 100, avg: 100}
	e.prevPrice["SBER"] = 100
	e.sessionOpen = func() bool { return false }
	e.protectStreak["SBER"] = protectMarketFallbackN
	e.placeProtectContext(context.Background(), "SBER", 100)
	orders := e.Orders()
	if base.availabilityCalls != 1 || base.sells != 1 || base.buys != 0 || len(orders) != 1 || orders[0].Status != statusWorking {
		t.Fatalf("fresh market availability was overridden: reads=%d sells=%d orders=%+v",
			base.availabilityCalls, base.sells, orders)
	}
	if len(base.marketChecks) != 1 || !base.marketChecks[0] {
		t.Fatal("market escalation used limit availability", base.marketChecks)
	}
}

func TestProtectSessionMaintenanceChecksEscalatedOrderType(t *testing.T) {
	base := &protectionSessionBroker{fakeBroker: fakeBroker{
		positions: []broker.Position{{Ticker: "SBER", Qty: 100, AvgPrice: 100}}, balance: 10000,
	}, limitErr: errors.New("limit orders unavailable")}
	b := &marketProtectionSessionBroker{protectionSessionBroker: base}
	e := newExecutionTestEngine(EngineConfig{ProtectTake: true, ProtectPct: .015},
		b, broker.NewJournal(""), nil, execution.CostModel{}, false)
	e.ledger["SBER"] = &ledgerPos{qty: 100, avg: 100}
	e.prevPrice["SBER"] = 100
	e.sessionOpen = func() bool { return false }
	e.protectStreak["SBER"] = protectMarketFallbackN
	e.ensureProtectsContext(context.Background())
	if base.availabilityCalls != 2 || base.sells != 1 || len(base.marketChecks) != 2 || !base.marketChecks[0] || !base.marketChecks[1] {
		t.Fatalf("maintenance checked limit availability before a market reduction: reads=%v sells=%d",
			base.marketChecks, base.sells)
	}
}

package backtest

import (
	"testing"
	"time"

	"tradertip/internal/marketmeta"
)

func TestBasketDeclaredLimitRoundedWithoutExceedingPriceBound(t *testing.T) {
	fine := clockTape(10)
	stock := clockStock("A", fine)
	stock.Metadata = tickStockFixture(t, "A", fine, "0.05").Metadata
	p := clockParams()
	p.Liquidity.EntryPriceBoundPct = .0103
	r := RunBasket(&clockControl{Buy: map[int]bool{1: true}}, []BasketStock{stock}, p)
	if r.Full.InputError != "" || r.Clock == nil || len(r.Clock.Orders) != 1 || len(r.LiquidityExecution.Requests) != 1 {
		t.Fatal("expected one bounded entry", r.Full.InputError, r.Clock)
	}
	order, request := r.Clock.Orders[0], r.LiquidityExecution.Requests[0]
	if order.PriceBound != 101 || request.PriceBound != 101 || !stock.Metadata[0].OnPriceGrid(request.PriceBound) ||
		request.CashReserved != 101*float64(request.Submitted) ||
		order.LimitTick != "0.05" || request.LimitTick != order.LimitTick ||
		order.LimitMetadataID != stock.Metadata[0].Info().ID || request.LimitMetadataID != order.LimitMetadataID {
		t.Fatal("limit outside price grid or cash reserved at a different price", order, request)
	}
}

func TestBasketEntryMinimumUsesSubmittedLimit(t *testing.T) {
	for _, tc := range []struct {
		name       string
		short      bool
		minimum    float64
		wantLimit  float64
		wantShares int
		signal     float64
		opening    float64
	}{
		{"buy_at_minimum_with_partial_fill", false, 909, 101, 9, 100, 100},
		{"buy_below_minimum_after_tick_rounding", false, 909.10, 0, 0, 100, 100},
		{"buy_above_minimum_only_after_open_gap", false, 999, 111.10, 9, 99, 110},
		{"short_below_minimum_at_limit", true, 995, 0, 0, 100, 100},
		{"short_at_minimum_with_partial_fill", true, 990, 99, 10, 100, 100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			candles := liquidityRegressionTape()[:2]
			candles[0] = entryCausalCandle(candles[0].Begin, tc.signal, tc.signal)
			candles[1] = entryCausalCandle(candles[1].Begin, tc.opening, tc.opening)
			candles[1].Volume = 30
			stock := tickStockFixture(t, "A", candles, "0.05")
			p := liquidityRegressionParams(t, 0)
			p.Short, p.Risk.MaxShortShare = tc.short, .1
			p.MinPositionRub = tc.minimum
			p.Liquidity.EntryPriceBoundPct = .0103
			r := RunBasket(tickDirectionControl{short: tc.short}, []BasketStock{stock}, p)
			if r.Full.InputError != "" {
				t.Fatal(r.Full.InputError)
			}
			requests := r.LiquidityExecution.Requests
			if tc.wantShares == 0 {
				if len(requests) != 0 || len(r.Positions) != 0 || r.EntryExecution.Rejected["minimum_position"] != 1 {
					t.Fatalf("order below minimum reached submission: requests=%+v rejection=%+v", requests, r.EntryExecution.Rejected)
				}
				return
			}
			if len(requests) != 1 || requests[0].Submitted != tc.wantShares || requests[0].PriceBound != tc.wantLimit {
				t.Fatalf("valid order missed submission: requests=%+v rejection=%+v", requests, r.EntryExecution.Rejected)
			}
			attempts := r.LiquidityExecution.Attempts
			wantPosition := 3
			if tc.short {
				wantPosition = -3
			}
			if len(attempts) != 1 || attempts[0].Filled != 3 || attempts[0].Cancelled != tc.wantShares-3 ||
				len(r.Positions) != 1 || r.Positions[0].Shares != wantPosition {
				t.Fatalf("partial fill below the minimum changed: attempts=%+v positions=%+v", attempts, r.Positions)
			}
		})
	}
}

func TestBasketWorkingLimitChecksTheTickInEffect(t *testing.T) {
	for _, tc := range []struct {
		name          string
		pct           float64
		cancel        bool
		partialBefore bool
	}{
		{"off_grid_after_tick_change", .0103, true, false},
		{"valid_under_both_ticks", .01, false, false},
		{"cancel_remainder_after_partial_execution", .0103, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fine := clockTape(15)
			for i := 5; i < 10; i++ {
				fine[i].High = 101.5 // possible window execution exceeds the working limit
			}
			wantFilled := 0
			if tc.partialBefore {
				fine[5].High, fine[5].Volume = 100, 10 // the 10% participation quota offers one share
				wantFilled = 1
			}
			stock := clockStock("A", fine)
			stock.Metadata = []*marketmeta.Snapshot{
				tickStockFixture(t, "A", fine[:10], "0.01").Metadata[0],
				tickStockFixture(t, "A", fine[10:], "0.05").Metadata[0],
			}
			p := clockParams()
			p.Liquidity.EntryPriceBoundPct = tc.pct
			p.Liquidity.EntryTTLMinutes = 10
			r := RunBasket(&clockControl{Buy: map[int]bool{1: true}}, []BasketStock{stock}, p)
			if r.Full.InputError != "" || r.Clock == nil || len(r.Clock.Orders) != 1 {
				t.Fatal("metadata sequence failed before order submission", r.Full.InputError, r.Clock)
			}
			order := r.Clock.Orders[0]
			if tc.cancel {
				if order.Status != "CANCELLED" || order.Reason != "entry_limit_off_current_tick_grid" ||
					!order.ClosedAt.Equal(fine[10].Begin) || order.Filled != wantFilled ||
					order.Cancelled != order.Submitted-wantFilled ||
					r.Clock.ReservedCashAtDataEnd != 0 || r.Cash != p.Initial-100*float64(wantFilled) {
					t.Fatal("an incompatible working limit reached execution or kept its cash reserved", order, r.Cash)
				}
				if tc.partialBefore && (len(r.Positions) != 1 || r.Positions[0].Shares != wantFilled) {
					t.Fatal("cancelling the remainder changed the open position", r.Positions)
				}
			} else if order.Status != "FILLED" || order.Filled == 0 || order.ClosedAt.Before(fine[10].Begin.Add(time.Minute)) {
				t.Fatal("working limit remained valid after a rule change", order)
			}
		})
	}
}

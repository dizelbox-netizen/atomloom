package backtest

import (
	"math"
	"testing"
	"time"

	"tradertip/internal/moex"
)

func dataContractStocks() []BasketStock {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	return []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: []moex.Candle{
		entryCausalCandle(at, 100, 100),
		entryCausalCandle(at.Add(time.Minute), 100, 110),
		entryCausalCandle(at.Add(2*time.Minute), 110, 110),
	}}}
}

func requireDataRejectedLegacyAPI(t *testing.T, stocks []BasketStock, p BasketParams) {
	t.Helper()
	r := RunBasket(entryOnceCausal{}, stocks, p)
	if r.EntryExecution.Filled != 0 || len(r.Positions) != 0 || len(r.Trades) != 0 || !math.IsInf(r.Full.TotalRetPct, -1) {
		t.Fatalf("contradictory input became an ordinary simulation: fills=%d trades=%d capital=%v return=%v", r.EntryExecution.Filled, len(r.Trades), r.Full.Capital, r.Full.TotalRetPct)
	}
}

func TestBasketDataRegressionDuplicateTimestampIsRejected(t *testing.T) {
	s := dataContractStocks()
	s[0].Candles[1].Begin = s[0].Candles[0].Begin
	requireDataRejectedLegacyAPI(t, s, entryCausalParams())
}

func TestBasketDataRegressionDisorderCannotReassignAlignedAI(t *testing.T) {
	s := dataContractStocks()
	s[0].Candles[0], s[0].Candles[1] = s[0].Candles[1], s[0].Candles[0]
	s[0].AI = []float64{-1, 1, 0}
	requireDataRejectedLegacyAPI(t, s, entryCausalParams())
}

func TestBasketDataRegressionDuplicateTickerCannotMergeSources(t *testing.T) {
	s := dataContractStocks()
	s = append(s, s[0])
	requireDataRejectedLegacyAPI(t, s, entryCausalParams())
}

func TestBasketDataRegressionNegativeVolumeCannotEnterIndicators(t *testing.T) {
	s := dataContractStocks()
	s[0].Candles[1].Volume = -1
	requireDataRejectedLegacyAPI(t, s, entryCausalParams())
}

func TestBasketDataRegressionInvalidRangeCannotBePriced(t *testing.T) {
	s := dataContractStocks()
	s[0].Candles[1].High = 90
	requireDataRejectedLegacyAPI(t, s, entryCausalParams())
}

func TestBasketDataRegressionNegativeCostCannotCreateRebates(t *testing.T) {
	p := entryCausalParams()
	p.Cost.CommissionPct = -.01
	requireDataRejectedLegacyAPI(t, dataContractStocks(), p)
}

func TestBasketDataRegressionMissingLotCannotBecomeOneShare(t *testing.T) {
	s := dataContractStocks()
	s[0].Lot = 0
	requireDataRejectedLegacyAPI(t, s, entryCausalParams())
}

func TestBasketDataRegressionOverflowIntervalCannotBypassAvailability(t *testing.T) {
	s := dataContractStocks()
	s[0].IntervalMinutes = int(^uint(0) >> 1)
	requireDataRejectedLegacyAPI(t, s, entryCausalParams())
}

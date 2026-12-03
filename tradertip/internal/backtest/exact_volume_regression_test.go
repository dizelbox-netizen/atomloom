package backtest

import (
	"strconv"
	"testing"
)

func TestHistoricalVolumeUnrepresentableCountCannotReachStrategy(t *testing.T) {
	if strconv.IntSize < 64 {
		t.Skip("volume above float64 exact range requires64-bit int")
	}
	stocks := dataContractStocks()
	oversized := int64(1<<53) + 1
	stocks[0].Candles[0].Volume = int(oversized)
	calls := 0
	result := RunBasket(dataCountingStrategy{called: &calls}, stocks, entryCausalParams())
	if result.InputAudit.FailureCodes["volume_share_count_not_float_exact"] != 1 || result.Full.InputError == "" || calls != 0 || result.EntryExecution.Filled != 0 || result.Cash != 10000 {
		t.Fatal("non-exact volume entered financial simulation", calls, result.InputAudit, result.Cash, result.EntryExecution)
	}
}

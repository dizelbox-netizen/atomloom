package backtest

import (
	"reflect"
	"testing"
	"tradertip/internal/moex"
)

func volumeContractMark(c moex.Candle, unit string) moex.Candle {
	if f := reflect.ValueOf(&c).Elem().FieldByName("VolumeUnit"); f.IsValid() {
		f.SetString(unit)
	}
	return c
}

func TestVolumeContractBasketRejectsUnconvertedLots(t *testing.T) {
	for _, unit := range []string{"lots", "unknown"} {
		s := dataContractStocks()
		s[0].Candles[1] = volumeContractMark(s[0].Candles[1], unit)
		a := ValidateBasketInputs(s, entryCausalParams())
		if a.FatalCount == 0 || a.FailureCodes["volume_unit_not_shares"] != 1 {
			t.Errorf("%s volume admitted to fills/indicators: %+v", unit, a)
		}
	}
}

func TestVolumeContractBasketCacheBindsUnits(t *testing.T) {
	s := dataContractStocks()
	before := signalCacheDataID(s)
	s[0].Candles[0] = volumeContractMark(s[0].Candles[0], "lots")
	if before == signalCacheDataID(s) {
		t.Fatal("lot/share substitution retained cache identity")
	}
}

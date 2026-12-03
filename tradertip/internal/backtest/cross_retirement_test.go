package backtest

import (
	"encoding/json"
	"math"
	"testing"
)

func TestLegacyCrossRangeCannotCreateValidOOSOrNonfiniteReport(t *testing.T) {
	for _, initial := range []float64{0, -1, 10000, math.NaN(), math.Inf(1)} {
		r := CrossOnRange(nil, CSCfg{Initial: initial}, math.NaN(), math.Inf(1))
		if r.Full.InputError != LegacyCrossSectionalError || r.OOS.InputError != LegacyCrossSectionalError || len(r.Trades) != 0 || len(r.OOSTrades) != 0 {
			t.Fatal("range supplied a missing research contract")
		}
		if _, err := json.Marshal(r); err != nil {
			t.Fatal("rejection is not serializable", err)
		}
	}
}

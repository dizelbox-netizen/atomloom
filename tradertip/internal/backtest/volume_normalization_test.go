package backtest

import (
	"encoding/json"
	"testing"
	"time"

	"tradertip/internal/marketmeta"
	"tradertip/internal/moex"
)

func TestCausalVolumeNormalizedSharesReachActualLotCapacity(t *testing.T) {
	cs := liquidityRegressionTape()[:2]
	for i := range cs {
		cs[i].Volume, cs[i].VolumeUnit = 10, moex.VolumeLots
		// One10-share lot at10RUB fits the existing synthetic allocation,
		// including the1% adverse entry bound, without changing any risk limit.
		cs[i].Open, cs[i].High, cs[i].Low, cs[i].Close = 10, 10, 10, 10
	}
	at := cs[0].Begin
	d := marketmeta.Declaration{Schema: marketmeta.DeclaredSchema, Ticker: "A", Board: "TQBR", Lot: 10, Tick: "0.01", KnownAt: at.Add(-time.Hour), EffectiveFrom: at, EffectiveUntil: at.Add(time.Hour)}
	raw, _ := json.Marshal(d)
	snapshot, err := marketmeta.Declared(raw, at.AddDate(0, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	converted, audit, err := marketmeta.NormalizeVolumes("A", 1, cs, []*marketmeta.Snapshot{snapshot})
	if err != nil || converted[0].Volume != 100 {
		t.Fatal("declared10lots*10shares conversion failed", converted, audit, err)
	}
	p := liquidityRegressionParams(t, 0)
	// Preserve the first failed fixture as an explicit negative control:
	// a10-share lot at the101RUB bound exceeds the1000RUB position cap.
	expensive := append([]moex.Candle(nil), converted...)
	for i := range expensive {
		expensive[i].Open, expensive[i].High, expensive[i].Low, expensive[i].Close = 100, 100, 100, 100
	}
	blocked := RunBasket(&clockControl{Buy: map[int]bool{1: true}}, []BasketStock{{Ticker: "A", Lot: 10, IntervalMinutes: 1, Candles: expensive}}, p)
	if len(blocked.Positions) != 0 || blocked.EntryExecution.Rejected["liquidity_prior_capacity_or_reserved_risk"] != 1 {
		t.Fatal("independent adverse-bound size control changed", blocked.Positions, blocked.EntryExecution)
	}
	r := RunBasket(&clockControl{Buy: map[int]bool{1: true}}, []BasketStock{{Ticker: "A", Lot: 10, IntervalMinutes: 1, Candles: converted}}, p)
	if r.Full.InputError != "" || len(r.Positions) != 1 || r.Positions[0].Shares != 10 || r.LiquidityExecution.CapacityCertified || r.LiquidityExecution.EconomicsValidated {
		t.Fatal("normalized100shares at10% participation did not fill exactly one10-share lot", r.Full.InputError, r.Positions, r.LiquidityExecution)
	}
	if cs[0].Volume != 10 || cs[0].VolumeUnit != moex.VolumeLots || audit.SourceIndependentlyAttested || audit.LiveAuthorized {
		t.Fatal("conversion changed source or invented admission")
	}
}

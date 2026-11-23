// Package-level compatibility for the retired unbound cross-sectional model.
package backtest

import "math"

// CSCfg preserves source compatibility. No configuration enables this model.
// Deprecated: use a versioned RELATIVE candidate in a registered Basket task.
type CSCfg struct {
	Lookback      int     // баров для расчёта силы (trailing return); 0 → 20
	Rebalance     int     // через сколько баров ребаланс; 0 → 5
	TopK          int     // сколько сильнейших держать в лонге; 0 → 5
	BottomK       int     // сколько слабейших держать в шорте; 0 → без шортов
	LongW         float64 // доля капитала в лонге; <=0 → 0.5
	ShortW        float64 // доля капитала в шорте; <=0 → 0.5
	CommissionPct float64 // издержки на один (вход или выход)
	SpreadPct     float64
	SlippagePct   float64
	Initial       float64
}

// LegacyCrossSectionalError is shared by API rejection and native preflight.
const LegacyCrossSectionalError = "legacy cross-sectional simulation retired: use --research-basket-task with an explicit versioned RELATIVE candidate and registered RunBasket execution; legacy weights and ranges are not converted automatically"

// Deprecated: this API has no instrument metadata, execution tape, risk or
// research declaration. It cannot produce an admissible financial result.
func RunCrossSectional(_ []BasketStock, cfg CSCfg) *Result {
	capital := cfg.Initial
	if !finiteBasketValue(capital) || capital < 0 {
		capital = 0
	}
	full := Report{Label: "rejected legacy cross-sectional simulation", Capital: capital, InputError: LegacyCrossSectionalError,
		Research: &BasketResearchInfo{Schema: BasketResearchSchema, Mode: "BACKTEST", Model: "retired_unbound_cross_sectional_model"}}
	oos := full
	oos.Label = "out-of-sample"
	return &Result{Full: full, OOS: oos}
}

// Deprecated: slicing cannot supply the missing execution/research contract.
func CrossOnRange(_ []BasketStock, cfg CSCfg, _, _ float64) *Result {
	return RunCrossSectional(nil, cfg)
}

// Descriptive daily-return statistic retained for overnight decomposition.
func sliceSharpe(rets []float64) float64 {
	if len(rets) < 2 {
		return 0
	}
	m, v := 0.0, 0.0
	for _, r := range rets {
		m += r
	}
	m /= float64(len(rets))
	for _, r := range rets {
		v += (r - m) * (r - m)
	}
	v /= float64(len(rets) - 1)
	sd := math.Sqrt(v)
	if sd <= 0 {
		return 0
	}
	return m / sd * math.Sqrt(252)
}

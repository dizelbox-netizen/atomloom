package backtest

import (
	"encoding/json"
	"math"
)

// Internal numerical interfaces keep their existing +Inf convention. JSON
// cannot encode infinity; undefined ratios are explicit nulls with reasons.
// Other invalid financial numbers still make encoding fail rather than being
// silently converted to zero.
func (r Report) MarshalJSON() ([]byte, error) {
	type alias Report
	if r.InputError != "" {
		// An invalid experiment has no measured return or capital result.
		// Cash in BasketResult still describes the untouched initial funds.
		return json.Marshal(struct {
			alias
			Capital, TotalRetPct, BuyHoldPct, WinRate, MaxDrawdown *float64
			ProfitFactor, Sharpe, Calmar                           *float64
			MetricStatus                                           map[string]string
		}{alias: alias(r), MetricStatus: map[string]string{"simulation": "input_rejected"}})
	}
	statuses := map[string]string{}
	finite := func(name string, value float64) *float64 {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			statuses[name] = "non_finite"
			return nil
		}
		return &value
	}
	pf := finite("ProfitFactor", r.ProfitFactor)
	state := r.ProfitFactorState
	if state == "" {
		if r.Trades == 0 {
			state = "no_closed_trades"
		} else if math.IsInf(r.ProfitFactor, 1) {
			state = "no_losses"
		}
	}
	if state != "" && state != "finite" {
		pf = nil
		statuses["ProfitFactor"] = state
	}
	sharpe, calmar := finite("Sharpe", r.Sharpe), finite("Calmar", r.Calmar)
	if calmar == nil && r.MaxDrawdown == 0 {
		statuses["Calmar"] = "undefined_zero_drawdown"
	}
	return json.Marshal(struct {
		alias
		ProfitFactor, Sharpe, Calmar *float64
		MetricStatus                 map[string]string `json:",omitempty"`
	}{alias(r), pf, sharpe, calmar, statuses})
}

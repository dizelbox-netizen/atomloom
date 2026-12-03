package main

import "math"

// Missing measurements cannot disable an enabled safety condition. This is
// entry-only: position pricing and existing protective reductions do not use it.
func quoteLiquidityIssue(cfg EngineConfig, q *Quote) string {
	if q.VolumeDataIssue != "" {
		return q.VolumeDataIssue
	}
	positive := func(v float64) bool { return v > 0 && !math.IsNaN(v) && !math.IsInf(v, 0) }
	if cfg.MaxOrderShare > 0 && !positive(q.DayTurnover) {
		return "day_turnover_unavailable_for_order_share_cap"
	}
	if cfg.MinTurnover > 0 && !positive(q.TurnoverPM) {
		return "turnover_unavailable_for_liquidity_floor"
	}
	return ""
}

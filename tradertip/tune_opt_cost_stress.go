package main

import (
	"context"

	"tradertip/internal/backtest"
	"tradertip/internal/strategy"
)

type optCostStress struct {
	Multiplier float64         `json:"multiplier"`
	NetRub     *float64        `json:"netRub,omitempty"`
	Reason     string          `json:"reason,omitempty"`
	Folds      []optFoldResult `json:"folds,omitempty"`
}

func optEvaluateCostStress(ctx context.Context, cfg optCfg, stocks []backtest.BasketStock, folds []wfFold, selected optRes, ind *strategy.Set, run optBasketRunner) *optCostStress {
	stress := &optCostStress{Multiplier: 2}
	if budget := optimizerControl(ctx); budget == nil || !budget.canRunFinalStress(len(folds)) {
		stress.Reason = "После финального отбора осталось недостаточно расчётов для повторной проверки всех окон."
		return stress
	}
	_, tested := optEvaluateFolds(ctx, cfg, stocks, folds, []optRes{selected}, ind, run, "final_cost_stress", stress.Multiplier)
	stress.Folds = tested[0].Validation
	net := 0.0
	for _, row := range stress.Folds {
		if row.Status == "CANCELLED" || row.Metrics == nil ||
			!optCapitalMeasured(row.Research, row.ResearchArtifact) || !fillNumber(row.Metrics.EquityPnL) ||
			len(row.Positions) > 0 || len(row.Pending) > 0 || row.OvernightCarryViolations > 0 {
			stress.Reason = "Для части окон нет подтверждённого результата с закрытыми позициями."
			return stress
		}
		net += row.Metrics.EquityPnL
	}
	if !fillNumber(net) {
		stress.Reason = "Сумма чистых результатов окон недоступна."
		return stress
	}
	stress.NetRub = &net
	return stress
}

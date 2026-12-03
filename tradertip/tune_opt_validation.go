package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"

	"tradertip/internal/backtest"
	"tradertip/internal/strategy"
)

type optFoldMetrics struct {
	Initial, Capital, Cash, ClosedPnL, EquityPnL, Drawdown float64
	Trades                                                 int
	Execution                                              *optCapitalExecution `json:"execution,omitempty"`
	EntryDecisions                                         *optEntryDecisions   `json:"entryDecisions,omitempty"`
	CapitalHorizon                                         *optCapitalHorizon   `json:"capitalHorizon,omitempty"`
}

type optFoldResult struct {
	Window                   wfFold                       `json:"window"`
	Status                   string                       `json:"status"`
	Reason                   string                       `json:"reason,omitempty"`
	Metrics                  *optFoldMetrics              `json:"metrics"`
	Research                 *backtest.BasketResearchInfo `json:"research,omitempty"`
	ResearchArtifact         json.RawMessage              `json:"researchArtifact,omitempty"`
	Positions                []backtest.BasketPosition    `json:"positions,omitempty"`
	Pending                  []backtest.BasketPendingExit `json:"pending,omitempty"`
	OvernightCarryViolations int                          `json:"overnightCarryViolations,omitempty"`
}

type optBasketRunner func(interface{}, []backtest.BasketStock, backtest.BasketParams) *backtest.BasketResult

// Capital after costs ranks the shortlist. Prefer distinct observed paths
// within each group, keeping profitable candidates ahead of diagnostics.
func optForwardCandidates(valids []optRes, top int, version string) []optRes {
	sort.SliceStable(valids, func(i, j int) bool {
		a, b := valids[i], valids[j]
		aMeasured, bMeasured := fillNumber(a.CapitalPnL), fillNumber(b.CapitalPnL)
		if aMeasured != bMeasured {
			return aMeasured
		}
		if aMeasured && a.CapitalPnL != b.CapitalPnL {
			return a.CapitalPnL > b.CapitalPnL
		}
		return a.Fitness > b.Fitness
	})
	if version != optDistinctTradePaths || len(valids) <= top {
		return topN(valids, top)
	}
	positive := 0
	for positive < len(valids) && fillNumber(valids[positive].CapitalPnL) && valids[positive].CapitalPnL > 0 {
		positive++
	}
	result := make([]optRes, 0, top)
	for _, group := range [][]optRes{valids[:positive], valids[positive:]} {
		seen := make(map[string]bool, len(group))
		var repeated []optRes
		for _, candidate := range group {
			path := candidate.DevelopmentPathSHA256
			if path != "" && seen[path] {
				repeated = append(repeated, candidate)
				continue
			}
			seen[path] = true
			result = append(result, candidate)
			if len(result) == top {
				return result
			}
		}
		result = append(result, topN(repeated, top-len(result))...)
		if len(result) == top {
			return result
		}
	}
	return result
}

func optForwardValidation(cfg optCfg, bsp []backtest.BasketStock, folds []wfFold, cands []optRes, sigInd *strategy.Set, run optBasketRunner, contexts ...context.Context) (stable, tested []optRes) {
	ctx := optimizerContext(contexts)
	stage := "validation"
	if ctx != nil {
		if final, _ := ctx.Value(optimizerFinalStageKey{}).(bool); final {
			stage = "final_validation"
		}
	}
	return optEvaluateFolds(ctx, cfg, bsp, folds, cands, sigInd, run, stage, 1)
}

func optEvaluateFolds(ctx context.Context, cfg optCfg, bsp []backtest.BasketStock, folds []wfFold, cands []optRes, sigInd *strategy.Set, run optBasketRunner, stage string, costMultiplier float64) (stable, tested []optRes) {
	run = optimizerBudgetRunner(ctx, stage, run)
	windowErr := optCheckForwardWindows(folds)
	limits := optimizerLimitsFrom(ctx)
	for _, cand := range cands {
		a := cand
		a.Cfg = limits.combo(a.Cfg)
		a.TestPnL, a.NTest, a.FoldsOK = 0, 0, 0
		a.ValidationScope = "independent_flat_fold_sum_not_portfolio_return"
		a.Stable, a.WFInsufficient = false, false
		a.WFFoldN, a.Validation = nil, nil
		a.WFNote = "validation used for selection; independent final test not performed"
		for _, f := range folds {
			evidence := optFoldResult{Window: f, Status: "REJECTED"}
			var r *backtest.BasketResult
			err := windowErr
			if err == nil {
				err = optimizerContextErr(ctx)
			}
			var slice []backtest.BasketStock
			if err == nil {
				slice, err = optWindowSlice(bsp, f.ValStart, f.ValEnd, 240)
			}
			if err == nil && !a.Valid {
				err = fmt.Errorf("development candidate rejected")
			}
			if err == nil && run == nil {
				err = fmt.Errorf("validation runner unavailable")
			}
			if err == nil {
				p := limits.params(a.Cfg, cfg.InitialCapital)
				p.Cost.CommissionPct *= costMultiplier
				p.Cost.SpreadPct *= costMultiplier
				p.Cost.SlippagePct *= costMultiplier
				p.Signals = optimizerSignals(ctx, stage+"_signals", sigInd, slice, p)
				p.RecordSessionEquity = true
				if p.Signals == nil {
					err = fmt.Errorf("validation signal cache unavailable")
				} else {
					if err = optimizerContextErr(ctx); err != nil {
						evidence.Status = "CANCELLED"
					} else {
						r = run(optimizerStrategySet(cfg.Strategies), slice, p)
						validationFit := cfg.Fit
						validationFit.NMin = maxInt(cfg.Fit.NMinTest, cfg.WFMinTrades)
						evaluated := fitToOptRes(r, p.Initial, (&evalCtx{dayTimes: optDayOfTimes(slice)}).dayOf, "", validationFit)
						if r != nil && r.Full.InputError == "" {
							evidence.Metrics = &optFoldMetrics{Initial: p.Initial, Capital: r.Full.Capital, Cash: r.Cash, ClosedPnL: evaluated.PnL, EquityPnL: evaluated.CapitalPnL, Drawdown: evaluated.DD, Trades: evaluated.N, Execution: evaluated.Execution,
								EntryDecisions: evaluated.EntryDecisions, CapitalHorizon: optObservedCapitalHorizon(r, f.ValStart, f.ValEnd, p.Initial)}
							evidence.Research = r.Full.Research
							evidence.ResearchArtifact = r.Full.ResearchArtifact
							evidence.Positions = append([]backtest.BasketPosition(nil), r.Positions...)
							evidence.Pending = append([]backtest.BasketPendingExit(nil), r.ExitExecution.Pending...)
							evidence.OvernightCarryViolations = evaluated.OvernightCarryViolations
						}
						if !evaluated.Valid {
							err = fmt.Errorf("%s", evaluated.Reason)
						}
						if cancelled := optimizerContextErr(ctx); cancelled != nil {
							err = cancelled
						}
					}
				}
			}
			if err != nil {
				if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
					evidence.Status = "CANCELLED"
				}
				evidence.Reason = err.Error()
				a.WFInsufficient = true
			} else {
				evidence.Status = "TESTED"
				if evidence.Metrics.EquityPnL > 0 {
					a.FoldsOK++
				}
			}
			n := 0
			if evidence.Metrics != nil {
				n = evidence.Metrics.Trades
				// Retain every observed loss, including rejected/insufficient folds.
				a.TestPnL += evidence.Metrics.EquityPnL
			}
			a.NTest += n
			a.WFFoldN = append(a.WFFoldN, n)
			a.Validation = append(a.Validation, evidence)
		}
		if len(folds) == 0 {
			a.WFInsufficient = true
		}
		if a.WFInsufficient {
			a.WFNote = "incomplete/rejected forward validation; no independent trading approval"
		}
		need := int(math.Ceil(cfg.MinTestFrac * float64(len(folds))))
		if cfg.MinTestFrac <= 0 || cfg.MinTestFrac > 1 || math.IsNaN(cfg.MinTestFrac) || math.IsInf(cfg.MinTestFrac, 0) {
			a.WFInsufficient = true
			a.WFNote = "invalid declared validation threshold"
		}
		a.Stable = a.Valid && fillNumber(a.CapitalPnL) && a.CapitalPnL > 0 &&
			!a.WFInsufficient && len(folds) > 0 && a.FoldsOK >= need && fillNumber(a.TestPnL) && a.TestPnL > 0
		tested = append(tested, a)
		if a.Stable {
			stable = append(stable, a)
		}
	}
	sort.SliceStable(stable, func(i, j int) bool { return stable[i].TestPnL > stable[j].TestPnL })
	sort.SliceStable(tested, func(i, j int) bool {
		if tested[i].WFInsufficient != tested[j].WFInsufficient {
			return !tested[i].WFInsufficient
		}
		return tested[i].TestPnL > tested[j].TestPnL
	})
	return stable, tested
}

// Tested results are ordered by completeness and the sum of forward P/L.
func optChooseFinal(mode string, stable, tested []optRes, evaluateVote func(gridCombo) optRes) (optRes, string) {
	if len(stable) == 0 {
		return tested[0], "измеренный набор для диагностики"
	}
	best := stable[0]
	if mode == "best" || len(stable) == 1 {
		return best, "устойчивый набор с лучшей суммой P/L проверочных окон"
	}
	voted := evaluateVote(optVoteCombo(stable))
	if !voted.Stable {
		return best, "голосование отклонено, выбран ранее проверенный устойчивый набор"
	}
	if voted.TestPnL < best.TestPnL {
		return best, fmt.Sprintf("голосование уступило лучшему набору на %.2f ₽ по суммарному результату проверочных окон", best.TestPnL-voted.TestPnL)
	}
	return voted, fmt.Sprintf("проверено голосование %d устойчивых наборов", len(stable))
}

func optFinancialVerdict(result optRes) string {
	switch {
	case result.Stable:
		return "Финансовый отбор пройден на участке подбора и проверочных окнах."
	case !fillNumber(result.CapitalPnL):
		return "Финансовый отбор отклонён. Итоговый капитал на участке подбора недоступен."
	case result.CapitalPnL <= 0:
		return "Финансовый отбор отклонён. На участке подбора деньги без сделок дали такой же или лучший результат."
	default:
		return "Финансовый отбор отклонён по результатам проверочных окон."
	}
}

type optCandidateReview struct {
	Status string `json:"status"`
	Reason string `json:"reason"`
}

func optimizerCandidateReview(st optState) optCandidateReview {
	best := st.Best
	switch {
	case st.Running:
		return optCandidateReview{"pending", "Подбор ещё выполняется."}
	case st.Error != "" || st.Cancelled || st.Interrupted || best == nil:
		return optCandidateReview{"unavailable", "Для независимой проверки нужен завершённый отчёт подбора."}
	case best.OvernightCarryViolations > 0:
		return optCandidateReview{"declined", "Кандидат отклонён. На участке подбора " + optUnplannedCarryReason + "."}
	case !best.Valid:
		return optCandidateReview{"declined", "Кандидат отклонён. " + best.Reason}
	case !fillNumber(best.CapitalPnL):
		return optCandidateReview{"declined", "Кандидат отклонён. Нет подтверждённого итога на участке подбора."}
	case best.CapitalPnL >= 0 && best.ValidationScope == "" && len(best.Validation) == 0:
		return optCandidateReview{"legacy", "В архивном отчёте нет финансовой проверки. Доступно сохранение исследовательской версии."}
	case best.CapitalPnL <= 0:
		return optCandidateReview{"declined", "Кандидат отклонён. На участке подбора деньги без сделок дали такой же или лучший результат."}
	}
	incomplete := optCandidateReview{"declined", "Кандидат отклонён. Результаты проверочных окон не подтверждены."}
	if optCheckForwardWindows(st.Folds) != nil || len(best.Validation) != len(st.Folds) ||
		st.Configuration == nil || !decisionValidHash(st.ReportSHA256) || !validOptimizerRunID(st.RunID) {
		return incomplete
	}
	required := st.Configuration.MinTestFrac
	if !fillNumber(required) || required <= 0 || required > 1 {
		return incomplete
	}
	net, positive := 0.0, 0
	forwardIncomplete := best.WFInsufficient
	for i, row := range best.Validation {
		if row.Window != st.Folds[i] {
			return incomplete
		}
		measured := row.Metrics != nil && fillNumber(row.Metrics.EquityPnL)
		if measured && row.OvernightCarryViolations > 0 {
			return optCandidateReview{"declined", "Кандидат отклонён. В проверочном окне " + optUnplannedCarryReason + "."}
		}
		if row.Status != "TESTED" || !measured {
			forwardIncomplete = true
			continue
		}
		net += row.Metrics.EquityPnL
		if row.Metrics.EquityPnL > 0 {
			positive++
		}
	}
	if forwardIncomplete || !fillNumber(net) || net != best.TestPnL || positive != best.FoldsOK {
		return incomplete
	}
	if net <= 0 {
		return optCandidateReview{"declined", "Кандидат отклонён. Суммарный результат проверочных окон после расходов не выше нуля."}
	}
	if !best.Stable || positive < int(math.Ceil(required*float64(len(st.Folds)))) {
		return optCandidateReview{"declined", "Кандидат отклонён. Набор не прошёл финансовый отбор на проверочных окнах."}
	}
	return optCandidateReview{"eligible", "Финансовый отбор пройден. Кандидата можно сохранить для независимой проверки на новых данных."}
}

// A voted configuration is evaluated with its own parameters and lineage.
func optFinalizeResult(ec *evalCtx, c gridCombo, cfg optCfg, stocks []backtest.BasketStock, folds []wfFold, sigInd *strategy.Set, run optBasketRunner, contexts ...context.Context) optRes {
	ctx := optimizerContext(contexts)
	if err := optimizerContextErr(ctx); err != nil {
		return optRes{Cfg: c, Fitness: FitInvalid, Reason: err.Error()}
	}
	result := optEvalWith(ec, c, optimizerBudgetRunner(ctx, "final", run))
	finalCtx := context.WithValue(ctx, optimizerFinalStageKey{}, true)
	_, tested := optForwardValidation(cfg, stocks, folds, []optRes{result}, sigInd, run, finalCtx)
	if len(tested) == 1 {
		return tested[0]
	}
	return result
}

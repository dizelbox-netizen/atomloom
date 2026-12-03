package main

import (
	"tradertip/internal/backtest"
	"tradertip/internal/execution"
	"tradertip/internal/risk"
)

var regimeSizeScaleGlobal float64 // --regime-size-scale: зеркало в корзину (фаза 4)
// gridParamsOf — база параметров корзины из комбинации грида: все перебираемые
// оси + фиксированные риск-инварианты ТЗ + портфель 10М. Единая точка для
// картезианского грида и слоёного оптимизатора (синхронизировать оси с gridCombo).
func gridParamsOf(c gridCombo) backtest.BasketParams {
	return backtest.BasketParams{
		Initial: gridPortfolio,
		Cost:    execution.CostModel{CommissionPct: 0.0005, SpreadPct: 0.0005, SlippagePct: 0.0005},
		Risk: risk.Config{PerTradeRisk: c.PerTradeRisk, MaxPosShare: c.MaxPosShare,
			MaxShortShare: 0.05, UseVolStop: c.UseVolStop, MaxDailyLoss: c.MaxDailyLoss,
			StopPct: c.MinStopPct},
		Trailing: c.Trailing, MinStopPct: c.MinStopPct,
		TakeProfit: c.TakeProfit, ManageWinners: c.ManageWinners, ManageWinPct: c.ManageWinPct,
		ScaleOut: c.ScaleOut, ScaleFirst: c.ScaleFirst, Intraday: c.Intraday,
		GrindPct: c.GrindPct, GrindMins: c.GrindMins,
		Cooldown: c.Cooldown, TrendBars: c.TrendBars, RVOLMin: c.RVOLMin, MinScore: c.MinScore,
		Short: false, Rebalance: c.Rebalance, TrimThresh: 1.5,
		LastEntryMinute: c.LastEntryMinute, NoEntryFirstMin: c.NoEntryFirstMin,
		MinEntryPrice: c.MinEntryPrice, MinTurnover: c.MinTurnover, MaxOrderShare: 0.10,
		PanicStopPct: c.PanicStopPct, MaxVol: c.MaxVol, RegimeSizeScale: regimeSizeScaleGlobal,
		StopVetoComp: c.StopVetoComp, StopVetoDepth: 0.3,
		KnifePct: c.KnifePct, PeakPct: c.PeakPct, MinExitProfit: c.MinExitProfit, EarlyExitLoss: c.EarlyExitLoss,
		LossCooldown: c.LossCooldown, MinPositionRub: 1000,
		ContradictThr: c.ContradictThr, CompositeGate: c.CompGate, BounceRelaxGate: 0,
		RvolCompGate: c.RvolCompGate, RvolCompRvol: 3.0, RvolCompComp: 0,
		MomentumGate: c.MomentumGate, BreadthMin: c.BreadthMin, VWAPFilter: c.VWAPFilter,
		MaxPositions: c.MaxPositions,
		// Зеркало блока адаптации live-движка (анти-мартингейл, блокировка
		// убыточных тикеров, пробный вход — перебираются гридом).
		AdvStreak: c.AdvStreak, AdvScale: c.AdvScale,
		AdvBlockWR: c.AdvBlockWR, AdvMinTrades: c.AdvMinTrades,
		AdvTrialScore: c.AdvTrialScore, AdvTrialSize: c.AdvTrialSize,
		// Внутридневной режим: пороги (0 — дефолт движка).
		IntradayEntryCutoffMin: c.IntradayCutoffMin,
		IntradayProfitExitMin:  c.IntradayProfitMin,
		IntradayExitMin:        c.IntradayExitMin,
		// Окно оценки стратегий — последние 400 баров (стратегиям достаточно;
		// без капа пересчёт всей истории O(n²) делал перебор неосуществимым).
		EvalWindow: 400,
		// Зеркало live-фильтров ИИ-входов (ai-min-composite/rvol): нейросеть
		// не ведёт в позицию против нейтрального фона и без объёма.
		AIScoreMin: 0.6, AIMinComp: 0, AIMinRvol: c.AIMinRvol,
		AIMinRvolEarly: c.AIMinRvolEarly,
		// «Явный консенсус против» — зеркало live --ai-early-conflict-n 2 (GAZP 06.10).
		AIHardConflictN: 2,
		ATRStopK:        c.ATRStopK, ATRTakeK: c.ATRTakeK, ATRTrailK: c.ATRTrailK,
		MarketRegimeGate: c.MarketRegimeGate, AIEarlyRelaxSize: c.AIEarlyRelaxSize,
		ExitSignalStrong: c.ExitSignalStrong, ExitSignalProfit: c.ExitSignalProfit,
	}
}

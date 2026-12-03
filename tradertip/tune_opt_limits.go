package main

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"tradertip/internal/adaptation"
	"tradertip/internal/backtest"
	"tradertip/internal/execution"
	"tradertip/internal/intraday"
	"tradertip/internal/proactive"
	"tradertip/internal/risk"
)

const sandboxOptimizerSimulationVersion = 1

// The optimizer snapshots the controls it models when the run is registered.
// A zero simulation version preserves the settings of archived runs.
type optimizerSandboxLimits struct {
	SimulationVersion    int                 `json:"simulationVersion,omitempty"`
	LossRecoverPct       float64             `json:"lossRecoverPct,omitempty"`
	OrderCapitalShare    float64             `json:"orderCapitalShare"`
	PositionCapitalShare float64             `json:"positionCapitalShare"`
	RiskPerTrade         float64             `json:"riskPerTrade"`
	DailyLoss            float64             `json:"dailyLoss"`
	MaxDrawdown          float64             `json:"maxDrawdown"`
	MinOrderRub          float64             `json:"minOrderRub"`
	TurnoverShare        float64             `json:"turnoverShare"`
	MaxPositions         int                 `json:"maxPositions"`
	EntriesPerDay        int                 `json:"entriesPerDay"`
	MaxDailyLosingCloses int                 `json:"maxDailyLosingCloses,omitempty"`
	UseVolStop           bool                `json:"useVolStop"`
	AdaptiveStreak       int                 `json:"adaptiveStreak"`
	AdaptiveScale        float64             `json:"adaptiveScale"`
	AdaptiveBlockWR      float64             `json:"adaptiveBlockWR"`
	AdaptiveMinTrades    int                 `json:"adaptiveMinTrades"`
	AdaptiveTrialScore   float64             `json:"adaptiveTrialScore"`
	AdaptiveTrialSize    float64             `json:"adaptiveTrialSize"`
	Cost                 execution.CostModel `json:"cost"`
}

func sandboxOptimizerLimits(e *Engine) (*optimizerSandboxLimits, error) {
	if e == nil || executionEnvironment(e.br) != "SANDBOX" {
		return nil, nil
	}
	e.mu.Lock()
	cfg, cost := e.cfg, e.cost
	e.mu.Unlock()
	if e.rk == nil {
		return nil, fmt.Errorf("настройки риска песочницы недоступны")
	}
	var plan *proactive.Cfg
	if cfg.Proactive != nil {
		snapshot := cfg.Proactive.Config()
		plan = &snapshot
	}
	var adaptive *adaptation.Config
	if ad := e.adaptiveSource(); ad != nil {
		ad.mu.Lock()
		params, invalid := ad.cfg, ad.configInvalid
		ad.mu.Unlock()
		if invalid {
			return nil, fmt.Errorf("настройки адаптивного размера песочницы требуют проверки")
		}
		adaptive = &adaptation.Config{Streak: params.Streak, Scale: params.Scale, BlockWR: params.BlockWR, MinTrades: params.MinTrades}
	}
	l := projectOptimizerSandboxLimits(cfg, e.rk.Config(), cost, plan, adaptive)
	l.SimulationVersion = sandboxOptimizerSimulationVersion
	if !l.valid() {
		return nil, fmt.Errorf("некорректные лимиты песочницы для архивного подбора")
	}
	return &l, nil
}

// The two projections use the same effective settings from the running
// engine at registration and from the signed configuration at release.
func projectOptimizerSandboxLimits(cfg EngineConfig, riskCfg risk.Config, cost execution.CostModel, plan *proactive.Cfg, adaptive *adaptation.Config) optimizerSandboxLimits {
	l := optimizerSandboxLimits{
		OrderCapitalShare: cfg.MaxShare, PositionCapitalShare: riskCfg.MaxPosShare,
		RiskPerTrade: riskCfg.PerTradeRisk, DailyLoss: riskCfg.MaxDailyLoss, MaxDrawdown: riskCfg.MaxDrawdown,
		MinOrderRub: cfg.MinPositionValue, TurnoverShare: cfg.MaxOrderShare, MaxPositions: cfg.MaxPositions,
		EntriesPerDay: cfg.MaxEntriesDay, MaxDailyLosingCloses: cfg.MaxDailyLosers, UseVolStop: riskCfg.UseVolStop,
		AdaptiveScale: 1, AdaptiveTrialScore: cfg.AdvTrialScore, AdaptiveTrialSize: cfg.AdvTrialSize, Cost: cost,
		LossRecoverPct: cfg.LossRecoverPct,
	}
	if plan != nil {
		l.EntriesPerDay = proactive.EffectiveEntryLimit(l.EntriesPerDay, plan.Enabled, plan.MaxTradesPerDay)
	}
	if adaptive != nil {
		l.AdaptiveStreak, l.AdaptiveBlockWR, l.AdaptiveMinTrades = adaptive.Streak, adaptive.BlockWR, adaptive.MinTrades
		if adaptive.Streak > 0 {
			l.AdaptiveScale = adaptive.Scale
		}
	}
	return l
}

func reviewedOptimizerSandboxLimits(configuration, adaptiveRule []byte) (optimizerSandboxLimits, error) {
	var snapshot struct {
		Engine    *EngineConfig        `json:"engine"`
		Risk      *risk.Config         `json:"risk"`
		Costs     *execution.CostModel `json:"costs"`
		Proactive *struct {
			Enabled         bool
			MaxTradesPerDay int
		} `json:"activeProactiveConfig"`
	}
	if json.Unmarshal(configuration, &snapshot) != nil || snapshot.Engine == nil || snapshot.Risk == nil || snapshot.Costs == nil {
		return optimizerSandboxLimits{}, fmt.Errorf("лимиты и издержки подписанного профиля недоступны")
	}
	var rule struct {
		Config *adaptation.Config `json:"config"`
	}
	if len(adaptiveRule) != 0 && (json.Unmarshal(adaptiveRule, &rule) != nil || rule.Config == nil) {
		return optimizerSandboxLimits{}, fmt.Errorf("лимиты адаптации подписанного профиля недоступны")
	}
	// Execution configuration records Go field names rather than JSON tags.
	var plan *proactive.Cfg
	if snapshot.Proactive != nil {
		plan = &proactive.Cfg{Enabled: snapshot.Proactive.Enabled, MaxTradesPerDay: snapshot.Proactive.MaxTradesPerDay}
	}
	limits := projectOptimizerSandboxLimits(*snapshot.Engine, *snapshot.Risk, *snapshot.Costs, plan, rule.Config)
	if !limits.valid() {
		return optimizerSandboxLimits{}, fmt.Errorf("некорректные лимиты или издержки подписанного профиля")
	}
	return limits, nil
}

func (l *optimizerSandboxLimits) valid() bool {
	return l == nil || (l.SimulationVersion == 0 || l.SimulationVersion == sandboxOptimizerSimulationVersion) &&
		fillNumber(l.LossRecoverPct) && validFractionFlag(l.OrderCapitalShare, true) && validFractionFlag(l.PositionCapitalShare, false) &&
		validFractionFlag(l.RiskPerTrade, false) && validFractionFlag(l.DailyLoss, false) && l.DailyLoss < 1 &&
		validFractionFlag(l.MaxDrawdown, true) && l.MaxDrawdown < 1 && nonnegativeEntryAmount(l.MinOrderRub) &&
		validFractionFlag(l.TurnoverShare, true) && l.MaxPositions >= 0 && l.EntriesPerDay >= 0 && l.MaxDailyLosingCloses >= 0 &&
		l.AdaptiveStreak >= 0 && validFractionFlag(l.AdaptiveScale, false) &&
		validFractionFlag(l.AdaptiveBlockWR, true) && l.AdaptiveMinTrades >= 0 &&
		nonnegativeEntryAmount(l.AdaptiveTrialScore) && validFractionFlag(l.AdaptiveTrialSize, true) &&
		validFractionFlag(l.Cost.CommissionPct, true) && l.Cost.CommissionPct < 1 &&
		validFractionFlag(l.Cost.SpreadPct, true) && l.Cost.SpreadPct < 1 &&
		validFractionFlag(l.Cost.SlippagePct, true) && l.Cost.SlippagePct < 1
}

func optimizerIntradayMargins(c gridCombo) gridCombo {
	if c.Intraday && c.IntradayCutoffMin >= 0 && c.IntradayProfitMin >= 0 && c.IntradayExitMin >= 0 {
		c.IntradayProfitMin = max(c.IntradayProfitMin, int(intraday.DefaultProfitExitBefore/time.Minute))
		c.IntradayExitMin = max(c.IntradayExitMin, int(intraday.DefaultExitBefore/time.Minute))
		c.IntradayCutoffMin = max(c.IntradayCutoffMin, int(intraday.DefaultEntryCutoff/time.Minute), c.IntradayProfitMin, c.IntradayExitMin)
	}
	return c
}

func (l *optimizerSandboxLimits) combo(c gridCombo) gridCombo {
	c = optimizerIntradayMargins(c)
	if l == nil {
		return c
	}
	c.MaxPosShare, c.PerTradeRisk, c.MaxDailyLoss, c.UseVolStop = l.PositionCapitalShare, l.RiskPerTrade, l.DailyLoss, l.UseVolStop
	c.AdvStreak, c.AdvScale, c.AdvBlockWR, c.AdvMinTrades = l.AdaptiveStreak, l.AdaptiveScale, l.AdaptiveBlockWR, l.AdaptiveMinTrades
	c.AdvTrialScore, c.AdvTrialSize = l.AdaptiveTrialScore, l.AdaptiveTrialSize
	if l.MaxPositions > 0 {
		c.MaxPositions = l.MaxPositions
	}
	if l.SimulationVersion != 0 {
		c.ATRStopK, c.ATRTakeK, c.ATRTrailK, c.MarketRegimeGate = 0, 0, 0, 0
	}
	return c
}

func (l *optimizerSandboxLimits) axes(defs []gridAxisDef) []gridAxisDef {
	if l == nil {
		return defs
	}
	var out []gridAxisDef
	for _, d := range defs {
		switch d.Name {
		case "кап позиции от капитала", "риск на сделку", "дневной лимит убытка", "вол-стоп",
			"адаптация: серия убытков", "адаптация: масштаб серии", "адаптация: порог WR блока",
			"адаптация: мин. сливов", "адаптация: пробный вход", "адаптация: размер пробного":
			continue
		case "макс-позиций":
			if l.MaxPositions > 0 {
				continue
			}
		case "стоп ×ATR", "тейк ×ATR", "трейл ×ATR", "гейт режима рынка":
			if l.SimulationVersion != 0 {
				continue
			}
		}
		out = append(out, d)
	}
	return out
}

func (l *optimizerSandboxLimits) params(c gridCombo, initial float64) backtest.BasketParams {
	p := optimizerParams(l.combo(c), initial)
	if l != nil {
		p.MaxLongOrderCapitalShare, p.MaxAcceptedEntriesDay = l.OrderCapitalShare, l.EntriesPerDay
		p.MaxDailyLosingCloses = l.MaxDailyLosingCloses
		p.MinPositionRub, p.MaxOrderShare = l.MinOrderRub, l.TurnoverShare
		p.Risk.MaxDrawdown, p.Cost = l.MaxDrawdown, l.Cost
		if l.SimulationVersion != 0 {
			p.EntryCooldownTime = time.Duration(p.Cooldown) * optimizerCandleDuration
			p.LossCooldownTime = time.Duration(p.LossCooldown) * optimizerCandleDuration
			p.Cooldown, p.LossCooldown = 0, 0
			p.LossRecoverPct = l.LossRecoverPct
		}
	}
	return p
}

type optimizerSandboxLimitsKey struct{}

func optimizerLimitsFrom(ctx context.Context) *optimizerSandboxLimits {
	if ctx == nil {
		return nil
	}
	l, _ := ctx.Value(optimizerSandboxLimitsKey{}).(*optimizerSandboxLimits)
	return l
}

// Файл engine_stream.go — запись «потока решений»: после каждого decide()
// движок складывает в internal/replay снимок котировок (все входы решения),
// состояния позиций/капитала и итоговых действий. Назначение: детерминистический
// реплей (валидатор совпадения живых и повторных решений) и перебор альтернативных
// конфигураций на реальной истории — без пересчёта индикаторов и допущений симуляции.
package main

import (
	"strings"
	"time"

	"tradertip/internal/replay"
)

// SetStreamRecorder подключает запись потока решений (nil — выключено).
func (e *Engine) SetStreamRecorder(w *replay.Writer) {
	e.mu.Lock()
	e.stream = w
	e.mu.Unlock()
}

// cfgToF/cfgToB/cfgToS — снимок порогов конфигурации, которые читает decide()
// (файл engine_decide.go): числовые, булевы и строковые поля EngineConfig.
// Один и тот же набор используется при записи и при восстановлении в реплее.
func cfgToF(c EngineConfig) map[string]float64 {
	return map[string]float64{
		"MinEntryScore": c.MinEntryScore, "RVOLMin": c.RVOLMin, "MinTurnover": c.MinTurnover,
		"MaxShare": c.MaxShare, "MinEntryPrice": c.MinEntryPrice, "MaxVol": c.MaxVol,
		"KnifePct": c.KnifePct, "PeakPct": c.PeakPct, "CompositeGate": c.CompositeGate,
		"ContradictThr": c.ContradictThr, "BreadthMin": c.BreadthMin,
		"TrendBars": float64(c.TrendBars), "HTFBars": float64(c.HTFBars), "H1Bars": float64(c.H1Bars),
		"H1ConfirmRvol":  c.H1ConfirmRvol,
		"AIMinComposite": c.AIMinComposite, "AIMinRvol": c.AIMinRvol, "AIMaxVol": c.AIMaxVol,
		"MinAIConfirm": float64(c.MinAIConfirm), "AIEarlyEntry": c.AIEarlyEntry, "AIEarlyMinRvol": c.AIEarlyMinRvol,
		"AIEarlyRevVeto": c.AIEarlyRevVeto, "AIGateVeto": float64(c.AIGateVeto),
		"GateVetoWindow":  c.GateVetoWindow.Seconds(),
		"LastEntryMinute": float64(c.LastEntryMinute), "NoEntryFirstMin": float64(c.NoEntryFirstMin),
		"WeakRvol": c.WeakRvol, "WeakComposite": c.WeakComposite, "RevMinRvol": c.RevMinRvol,
		"BounceRelaxGate": c.BounceRelaxGate, "RvolCompRvol": c.RvolCompRvol,
		"RvolCompComp": c.RvolCompComp, "RangeMinScore": c.RangeMinScore,
		"ActiveLongOrders": float64(c.ActiveLongOrders), "ActiveShortOrders": float64(c.ActiveShortOrders),
		"Leverage": c.Leverage, "TrimThresh": c.TrimThresh,
		"MinExitProfit": c.MinExitProfit, "EarlyExitLoss": c.EarlyExitLoss,
		"GrindPct": c.GrindPct, "GrindMins": float64(c.GrindMins), "PanicStopPct": c.PanicStopPct,
		"ManageWinPct": c.ManageWinPct, "ScaleFirst": c.ScaleFirst, "ProfitLockAfterHour": float64(c.ProfitLockAfterHour),
	}
}

func cfgToB(c EngineConfig) map[string]bool {
	return map[string]bool{
		"TakeProfit": c.TakeProfit, "ManageWinners": c.ManageWinners, "ScaleOut": c.ScaleOut,
		"MomentumGate": c.MomentumGate, "AvoidSideways": c.AvoidSideways, "RangeGuard": c.RangeGuard,
		"Rebalance": c.Rebalance,
	}
}

func cfgToS(c EngineConfig) map[string]string {
	blocked := make([]string, 0, len(c.BlockedTickers))
	for tk, on := range c.BlockedTickers {
		if on {
			blocked = append(blocked, tk)
		}
	}
	return map[string]string{
		"H1Mode":         c.H1Mode,
		"BlockedTickers": strings.Join(blocked, ","),
	}
}

// actionKind — метка итогового решения для снимка.
func actionKind(a Action) string {
	switch {
	case a.IsBuy && a.Short:
		return "SHORT"
	case a.IsBuy && a.Cover:
		return "COVER"
	case a.IsBuy:
		return "BUY"
	default:
		return "SELL"
	}
}

// streamWindowOK — записывать цикл только в окне 10:00–00:00 МСК: вне торгового
// дня (ночь) решения всё равно не принимаются, а файлы дня не раздувает холостой
// ночной цикл (одинаковые котировки до открытия).
func streamWindowOK(now time.Time) bool {
	msk := now.In(time.FixedZone("MSK", 3*60*60))
	return msk.Hour() >= 10
}

// recordCycle — снимок цикла в поток решений. Вызывается после decide()
// (и фильтра ребаланса): на запись идут финальные действия.
func (e *Engine) recordCycle(quotes []Quote, acts []Action, pos map[string]int,
	spendable, total, hurdle float64, avgp, winPk map[string]float64,
	scaledB map[string]bool, lastTrade map[string]time.Time, now time.Time) {

	if !streamWindowOK(now) {
		return
	}
	e.mu.Lock()
	w := e.stream
	breadth := e.prevBreadth
	e.mu.Unlock()
	if w == nil {
		return
	}
	snap := replay.CycleSnap{
		Ts: now, Total: total, Free: spendable, Hurdle: hurdle, Breadth: breadth,
		CfgF: cfgToF(e.cfg), CfgB: cfgToB(e.cfg), CfgS: cfgToS(e.cfg),
		Ticks: make([]replay.TickSnap, 0, len(quotes)),
	}
	actBy := map[string]Action{}
	for _, a := range acts {
		if _, ok := actBy[a.Ticker]; !ok {
			actBy[a.Ticker] = a
		}
	}
	for _, q := range quotes {
		t := replay.TickSnap{
			Ticker: q.Ticker, Price: q.Price, Score: q.Score,
			Signal: string(q.Signal), Raw: string(q.Raw), Reason: q.Reason,
			BuyLimit: q.BuyLimit, SellLimit: q.SellLimit,
			StopLoss: q.StopLoss, TakeProfit: q.TakeProfit,
			ShortStop: q.ShortStop, ShortCover: q.ShortCover,
			Regime: q.Regime, Volatility: q.Volatility, RVOL: q.RVOL,
			TurnoverPM: q.TurnoverPM, DayTurnover: q.DayTurnover,
			Vwap: q.Vwap, VwapPct: q.VwapPct, DropPct: q.DropPct, GrindDrop: q.GrindDrop,
			Indicators: q.Indicators, Strats: q.Strats, StratsMap: q.StratsMap,
			Strategy: q.Strategy, ModelFactor: q.ModelFactor,
			MomUp: q.MomUp, TrendOK: q.TrendOK, TrendDown: q.TrendDown,
			HTFOK: q.HTFOK, HTFDown: q.HTFDown, H1Down: q.H1Down,
			AIStrongBuy: q.AIStrongBuy, Priority: q.Priority,
			Error: q.Error, SanityBad: q.SanityBad,
			Held: pos[q.Ticker], AvgCost: avgp[q.Ticker],
			Scaled: scaledB[q.Ticker], WinPeak: winPk[q.Ticker],
		}
		if cd, ok := lastTrade[q.Ticker]; ok {
			t.Cooldown = cd.Format(time.RFC3339)
		}
		if gc := e.gateSnapshot(q.Ticker); gc != nil {
			t.GatePeak, t.GateKnife, t.GateWall = gc.peak, gc.knife, gc.wall
		}
		if a, ok := actBy[q.Ticker]; ok {
			t.Action, t.Qty = actionKind(a), a.Shares
		} else {
			t.Action = "HOLD"
		}
		snap.Ticks = append(snap.Ticks, t)
	}
	_ = w.Write(snap)
}

// gateSnapshot — снимок счётчиков гейт-контекста тикера (nil — нет записей).
func (e *Engine) gateSnapshot(ticker string) *gateCounts {
	e.gateMu.Lock()
	defer e.gateMu.Unlock()
	gc := e.gateCtx[ticker]
	if gc == nil {
		return nil
	}
	cp := *gc
	return &cp
}

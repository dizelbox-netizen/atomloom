// Файл replay_stream.go — режим --replay-stream: детерминистический реплей
// торговли по записанному «потоку решений». Каждый цикл дня восстанавливается
// из снимка (котировки, позиции, капитал, конфигурация) и решается ЗАНОВО той
// же функцией decide(), что и в живой торговле. Сравнение с записанными живыми
// действиями даёт только диагностику: legacy-снимок неполон и не может
// сертифицировать исполнение или отбор стратегии. --replay-config показывает
// изменения решений и событийное изменение цены, а не доходность портфеля.
package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"tradertip/internal/console"
	"tradertip/internal/replay"
	"tradertip/internal/strategy"
)

// snapToQuote restores only recorded legacy fields; absent inputs are unknown.
func snapToQuote(t replay.TickSnap) Quote {
	q := Quote{
		Ticker: t.Ticker, Price: t.Price, Score: t.Score,
		Signal: strategySignal(t.Signal), Raw: strategySignal(t.Raw), Reason: t.Reason,
		BuyLimit: t.BuyLimit, SellLimit: t.SellLimit,
		StopLoss: t.StopLoss, TakeProfit: t.TakeProfit,
		ShortStop: t.ShortStop, ShortCover: t.ShortCover,
		Regime: t.Regime, Volatility: t.Volatility, RVOL: t.RVOL,
		RVOLIssue:  t.RVOLIssue,
		TurnoverPM: t.TurnoverPM, DayTurnover: t.DayTurnover,
		Vwap: t.Vwap, VwapPct: t.VwapPct, DropPct: t.DropPct, GrindDrop: t.GrindDrop,
		Indicators: t.Indicators, Strats: t.Strats, StratsMap: t.StratsMap,
		Strategy: t.Strategy, ModelFactor: t.ModelFactor,
		MomUp: t.MomUp, TrendOK: t.TrendOK, TrendDown: t.TrendDown,
		HTFOK: t.HTFOK, HTFDown: t.HTFDown, H1Down: t.H1Down,
		AIStrongBuy: t.AIStrongBuy, Priority: t.Priority,
		Error: t.Error, SanityBad: t.SanityBad,
	}
	return q
}

func strategySignal(s string) strategy.Signal { return strategy.Signal(s) }

// applyCfgOverride — применить JSON {"Поле": значение} к EngineConfig по имени
// ключа из снимка конфигурации (те же имена, что в cfgToF/cfgToB/cfgToS).
func applyCfgOverride(c *EngineConfig, raw string) error {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var m map[string]float64
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return fmt.Errorf("--replay-config: %w", err)
	}
	for k, v := range m {
		switch k {
		case "MinEntryScore":
			c.MinEntryScore = v
		case "RVOLMin":
			c.RVOLMin = v
		case "MinTurnover":
			c.MinTurnover = v
		case "MaxShare":
			c.MaxShare = v
		case "MinEntryPrice":
			c.MinEntryPrice = v
		case "MaxVol":
			c.MaxVol = v
		case "KnifePct":
			c.KnifePct = v
		case "PeakPct":
			c.PeakPct = v
		case "CompositeGate":
			c.CompositeGate = v
		case "ContradictThr":
			c.ContradictThr = v
		case "BreadthMin":
			c.BreadthMin = v
		case "TrendBars":
			c.TrendBars = int(v)
		case "HTFBars":
			c.HTFBars = int(v)
		case "H1Bars":
			c.H1Bars = int(v)
		case "H1ConfirmRvol":
			c.H1ConfirmRvol = v
		case "AIMinComposite":
			c.AIMinComposite = v
		case "AIMinRvol":
			c.AIMinRvol = v
		case "AIMaxVol":
			c.AIMaxVol = v
		case "MinAIConfirm":
			c.MinAIConfirm = int(v)
		case "AIEarlyEntry":
			c.AIEarlyEntry = v
		case "AIEarlyMinRvol":
			c.AIEarlyMinRvol = v
		case "AIEarlyRevVeto":
			c.AIEarlyRevVeto = v
		case "AIGateVeto":
			c.AIGateVeto = int(v)
		case "GateVetoWindow":
			c.GateVetoWindow = time.Duration(v) * time.Second
		case "LastEntryMinute":
			c.LastEntryMinute = int(v)
		case "NoEntryFirstMin":
			c.NoEntryFirstMin = int(v)
		case "WeakRvol":
			c.WeakRvol = v
		case "WeakComposite":
			c.WeakComposite = v
		case "RevMinRvol":
			c.RevMinRvol = v
		case "BounceRelaxGate":
			c.BounceRelaxGate = v
		case "RvolCompRvol":
			c.RvolCompRvol = v
		case "RvolCompComp":
			c.RvolCompComp = v
		case "RangeMinScore":
			c.RangeMinScore = v
		case "ActiveLongOrders":
			c.ActiveLongOrders = int(v)
		case "ActiveShortOrders":
			c.ActiveShortOrders = int(v)
		case "Leverage":
			c.Leverage = v
		case "TrimThresh":
			c.TrimThresh = v
		case "MinExitProfit":
			c.MinExitProfit = v
		case "EarlyExitLoss":
			c.EarlyExitLoss = v
		case "GrindPct":
			c.GrindPct = v
		case "GrindMins":
			c.GrindMins = int(v)
		case "PanicStopPct":
			c.PanicStopPct = v
		case "ManageWinPct":
			c.ManageWinPct = v
		case "ScaleFirst":
			c.ScaleFirst = v
		case "ProfitLockAfterHour":
			c.ProfitLockAfterHour = int(v)
		case "TakeProfit":
			c.TakeProfit = v != 0
		case "ManageWinners":
			c.ManageWinners = v != 0
		case "ScaleOut":
			c.ScaleOut = v != 0
		case "MomentumGate":
			c.MomentumGate = v != 0
		case "AvoidSideways":
			c.AvoidSideways = v != 0
		case "RangeGuard":
			c.RangeGuard = v != 0
		case "Rebalance":
			c.Rebalance = v != 0
		default:
			return fmt.Errorf("--replay-config: неизвестное поле %q", k)
		}
	}
	return nil
}

// runReplayStream — основной сценарий --replay-stream.
func runReplayStream(dataDir, account, rangeStr, cfgOverride string) error {
	root := filepath.Join(dataDir, sanitizeAccount(account), "quotes")
	allDays := replay.ListDays(root)
	if len(allDays) == 0 {
		return fmt.Errorf("нет записанных дней в %s (включите --record-stream на живом прогоне)", root)
	}
	days, err := filterDays(allDays, rangeStr)
	if err != nil {
		return err
	}
	var baseCfg EngineConfig // нулевая конфигурация — поля приходят из снимка каждого цикла
	if err := applyCfgOverride(&baseCfg, cfgOverride); err != nil {
		return err
	}
	counterfactual := strings.TrimSpace(cfgOverride) != ""

	console.Section(fmt.Sprintf("Реплей потока решений · дни %d (%s)", len(days),
		map[bool]string{true: "диагностический сценарий: " + cfgOverride, false: "диагностика legacy-записи"}[counterfactual]))
	console.Status("warn", "LEGACY_INCOMPLETE: лот 1 — допущение; совпадения не подтверждают воспроизводимость. Допуск к торговле запрещён.")

	totCycles, totMatch, totCnt, totNew := 0, 0, 0, 0
	var estRet []float64
	for _, day := range days {
		snaps, err := replay.ReadDay(root, day)
		if err != nil {
			return fmt.Errorf("%s: неполный/повреждённый поток; оценка прервана: %w", day, err)
		}
		want := map[string]bool{}
		if len(snaps) > 0 {
			for _, t := range snaps[0].Ticks {
				want[t.Ticker] = true
			}
		}
		cov := replay.CoverageOf(snaps, want)

		match, mismatch, cnt, flipped := 0, 0, 0, 0
		newSeen := map[string]bool{}
		var samples []string
		priceIdx := map[string][]struct {
			ts time.Time
			p  float64
		}{}
		// Future prices are used only for outcome labels, never passed to decide.
		for _, s := range snaps {
			for _, t := range s.Ticks {
				priceIdx[t.Ticker] = append(priceIdx[t.Ticker], struct {
					ts time.Time
					p  float64
				}{s.Ts, t.Price})
			}
		}
		for _, s := range snaps {
			acts, err := evaluateLegacyDecision(s, cfgOverride)
			if err != nil {
				return fmt.Errorf("%s: %w", s.Ts.Format(time.RFC3339Nano), err)
			}
			liveActs := map[string]string{}
			for _, t := range s.Ticks {
				liveActs[t.Ticker] = t.Action
			}
			for _, a := range acts {
				k := actionKind(a)
				// Контрфактика: новый вход, которого не было в живой торговле.
				if counterfactual && k == "BUY" && liveActs[a.Ticker] != "BUY" {
					if newSeen[a.Ticker] {
						continue
					}
					newSeen[a.Ticker] = true
					flipped++
					if r, ok := forwardEventNet(priceIdx[a.Ticker], s.Ts, 4*time.Hour, 5*time.Minute, 0.3); ok {
						estRet = append(estRet, r)
					}
					if len(samples) < 8 {
						samples = append(samples, fmt.Sprintf("%s %s → BUY %d шт (%s)", s.Ts.Format("15:04"), a.Ticker, a.Shares, a.Reason))
					}
				}
			}
			comparison := compareReplayActions(s.Ticks, acts)
			cnt += comparison.Compared + comparison.ExtraActions
			match += comparison.ExactMatches
			mismatch += comparison.Compared - comparison.ExactMatches + comparison.ExtraActions
			for _, detail := range comparison.Details {
				if !counterfactual && len(samples) < 8 {
					samples = append(samples, s.Ts.Format("15:04")+" "+detail)
				}
			}
		}
		totCycles += cov.Cycles
		totMatch += match
		totCnt += cnt
		totNew += flipped
		rows := [][]console.Cell{
			{console.Str("циклов записано"), console.Str(fmt.Sprintf("%d", cov.Cycles))},
			{console.Str("бумаг в цикле (среднее)"), console.Str(fmt.Sprintf("%.0f", cov.AvgTicks))},
			{console.Str("циклов с полным набором"), console.Str(fmt.Sprintf("%.0f%%", cov.FullPct))},
			{console.Str("решений сверено"), console.Str(fmt.Sprintf("%d", cnt))},
		}
		if counterfactual {
			rows = append(rows,
				[]console.Cell{console.Str("новых входов в контрфактике"), console.Str(fmt.Sprintf("%d", flipped))},
			)
		} else {
			rows = append(rows,
				[]console.Cell{console.Str("совпало направление + количество (лот 1 условный)"), console.Str(fmt.Sprintf("%d (%.1f%%)", match, streamPct(cnt, match)))},
				[]console.Cell{console.Str("расошлось"), console.Str(fmt.Sprintf("%d", mismatch))},
			)
		}
		console.Table([]string{"РЕПЛЕЙ " + day, "ЗНАЧЕНИЕ"}, []bool{false, true}, rows)
		for _, s := range samples {
			fmt.Println("   · " + s)
		}
	}

	if counterfactual && len(estRet) > 0 {
		var sum float64
		for _, r := range estRet {
			sum += r
		}
		console.Status("info", fmt.Sprintf("событийная диагностика: наблюдений %d из %d сигналов; среднее изменение за 4ч %+.3f%% после сценарных 0.3 п.п. расходов",
			len(estRet), totNew, sum/float64(len(estRet))))
		console.Hint("Это не P/L портфеля: без общего капитала, исполнений и стопов. Наблюдения могут зависеть друг от друга; отсутствующие исходы исключены, не заменены нулём.")
	}
	if totCnt > 0 && !counterfactual {
		verdict := "LEGACY_INCOMPLETE: диагностика направления и количества; точный replay и прибыльность не подтверждены"
		console.Status("info", fmt.Sprintf("итог: совпадение %d/%d (%.2f%%) — %s", totMatch, totCnt, streamPct(totCnt, totMatch), verdict))
	}
	return nil
}

// cfgEngine — восстановить EngineConfig из снимка цикла.
func snapCfg(s replay.CycleSnap) EngineConfig {
	var c EngineConfig
	g := func(k string) float64 { return s.CfgF[k] }
	b := func(k string) bool { return s.CfgB[k] }
	c.MinEntryScore, c.RVOLMin, c.MinTurnover = g("MinEntryScore"), g("RVOLMin"), g("MinTurnover")
	c.MaxShare, c.MinEntryPrice, c.MaxVol = g("MaxShare"), g("MinEntryPrice"), g("MaxVol")
	c.KnifePct, c.PeakPct, c.CompositeGate = g("KnifePct"), g("PeakPct"), g("CompositeGate")
	c.ContradictThr, c.BreadthMin = g("ContradictThr"), g("BreadthMin")
	c.TrendBars, c.HTFBars, c.H1Bars = int(g("TrendBars")), int(g("HTFBars")), int(g("H1Bars"))
	c.H1ConfirmRvol = g("H1ConfirmRvol")
	c.AIMinComposite, c.AIMinRvol, c.AIMaxVol = g("AIMinComposite"), g("AIMinRvol"), g("AIMaxVol")
	c.MinAIConfirm, c.AIGateVeto = int(g("MinAIConfirm")), int(g("AIGateVeto"))
	c.AIEarlyEntry, c.AIEarlyMinRvol, c.AIEarlyRevVeto = g("AIEarlyEntry"), g("AIEarlyMinRvol"), g("AIEarlyRevVeto")
	c.GateVetoWindow = time.Duration(g("GateVetoWindow")) * time.Second
	c.LastEntryMinute, c.NoEntryFirstMin = int(g("LastEntryMinute")), int(g("NoEntryFirstMin"))
	c.WeakRvol, c.WeakComposite, c.RevMinRvol = g("WeakRvol"), g("WeakComposite"), g("RevMinRvol")
	c.BounceRelaxGate, c.RvolCompRvol, c.RvolCompComp, c.RangeMinScore = g("BounceRelaxGate"), g("RvolCompRvol"), g("RvolCompComp"), g("RangeMinScore")
	c.ActiveLongOrders, c.ActiveShortOrders = int(g("ActiveLongOrders")), int(g("ActiveShortOrders"))
	c.Leverage, c.TrimThresh = g("Leverage"), g("TrimThresh")
	c.MinExitProfit, c.EarlyExitLoss = g("MinExitProfit"), g("EarlyExitLoss")
	c.GrindPct, c.GrindMins, c.PanicStopPct = g("GrindPct"), int(g("GrindMins")), g("PanicStopPct")
	c.ManageWinPct, c.ScaleFirst, c.ProfitLockAfterHour = g("ManageWinPct"), g("ScaleFirst"), int(g("ProfitLockAfterHour"))
	c.TakeProfit, c.ManageWinners, c.ScaleOut = b("TakeProfit"), b("ManageWinners"), b("ScaleOut")
	c.MomentumGate, c.AvoidSideways, c.RangeGuard, c.Rebalance = b("MomentumGate"), b("AvoidSideways"), b("RangeGuard"), b("Rebalance")
	c.H1Mode = s.CfgS["H1Mode"]
	c.BlockedTickers = map[string]bool{}
	for _, tk := range strings.Split(s.CfgS["BlockedTickers"], ",") {
		if tk = strings.TrimSpace(tk); tk != "" {
			c.BlockedTickers[tk] = true
		}
	}
	return c
}

// estForward — изменение цены тикера за horiz вперёд по записанным котировкам.
func estForward(series []struct {
	ts time.Time
	p  float64
}, from time.Time, horiz time.Duration) (float64, bool) {
	var p0, p1 float64
	var t1 time.Time
	for _, x := range series {
		if p0 == 0 && !x.ts.Before(from) {
			p0 = x.p
		}
		if !x.ts.Before(from.Add(horiz)) {
			p1, t1 = x.p, x.ts
			break
		}
	}
	if p0 <= 0 || p1 <= 0 || t1.IsZero() {
		return 0, false
	}
	return (p1/p0 - 1) * 100, true
}

func filterDays(all []string, rng string) ([]string, error) {
	rng = strings.TrimSpace(rng)
	if rng == "" {
		return all, nil
	}
	if !strings.Contains(rng, ":") {
		for _, d := range all {
			if d == rng {
				return []string{d}, nil
			}
		}
		return nil, fmt.Errorf("день %s не записан (доступно: %s…%s)", rng, all[0], all[len(all)-1])
	}
	parts := strings.SplitN(rng, ":", 2)
	var out []string
	for _, d := range all {
		if d >= parts[0] && d <= parts[1] {
			out = append(out, d)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("в диапазоне %s нет записанных дней (доступно: %s…%s)", rng, all[0], all[len(all)-1])
	}
	sort.Strings(out)
	return out, nil
}

func streamPct(total, part int) float64 {
	if total == 0 {
		return 0
	}
	return 100 * float64(part) / float64(total)
}

func orHold(s string) string {
	if s == "" {
		return "HOLD"
	}
	return s
}

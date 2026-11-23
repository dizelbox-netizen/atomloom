package proactive

import (
	"fmt"
	"math"
	"sort"

	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

// DayAggs — агрегаты по календарным дням из 5-м свечей бумаги: экстремумы,
// VWAP, ATR(14) последнего дня, медианный объём бара (для гейтов объёма).
func DayAggs(candles []moex.Candle) map[string]DayAgg {
	byDay := map[string][]moex.Candle{}
	for _, c := range candles {
		d := c.Begin.In(msk).Format("2006-01-02")
		byDay[d] = append(byDay[d], c)
	}
	out := map[string]DayAgg{}
	for d, cs := range byDay {
		agg := DayAgg{}
		vwapNum, vwapDen := 0.0, 0.0
		vols := make([]float64, 0, len(cs))
		for _, c := range cs {
			if c.High > agg.High {
				agg.High = c.High
			}
			if agg.Low == 0 || c.Low < agg.Low {
				agg.Low = c.Low
			}
			vwapNum += c.Close * float64(c.Volume)
			vwapDen += float64(c.Volume)
			vols = append(vols, float64(c.Volume))
		}
		sort.Float64s(vols)
		agg.MedianVol = vols[len(vols)/2]
		if vwapDen > 0 {
			agg.VWAP = vwapNum / vwapDen
		}
		agg.Close = cs[len(cs)-1].Close
		sc := make([]strategy.Candle, len(cs))
		for i, c := range cs {
			sc[i] = strategy.Candle{High: c.High, Low: c.Low, Close: c.Close, Volume: float64(c.Volume)}
		}
		agg.ATR = strategy.ATR(sc, 14)
		if math.IsNaN(agg.ATR) {
			agg.ATR = 0
		}
		agg.Nodes = volumeNodes(cs, 24, 1.5)
		out[d] = agg
	}
	return out
}

// volumeNodes — кластеры объёма дня (B1 v2, бэклог шага 4): цена-объёмный
// профиль разбивается на bins бинов по [Low, High]; бин с объёмом ≥ mult ×
// среднего — узел (уровень = объёмно-взвешенная средняя цена бина). Возврат —
// не более 3 узлов по возрастанию цены.
func volumeNodes(cs []moex.Candle, bins int, mult float64) []float64 {
	if len(cs) == 0 || bins <= 0 {
		return nil
	}
	lo, hi := cs[0].Low, cs[0].High
	for _, c := range cs {
		if c.Low < lo {
			lo = c.Low
		}
		if c.High > hi {
			hi = c.High
		}
	}
	if hi <= lo {
		return nil
	}
	step := (hi - lo) / float64(bins)
	vol := make([]float64, bins)
	psum := make([]float64, bins)
	for _, c := range cs {
		idx := int((c.Close - lo) / step)
		if idx >= bins {
			idx = bins - 1
		}
		if idx < 0 {
			idx = 0
		}
		vol[idx] += float64(c.Volume)
		psum[idx] += c.Close * float64(c.Volume)
	}
	mean := 0.0
	for _, v := range vol {
		mean += v
	}
	mean /= float64(bins)
	type node struct {
		price, vol float64
	}
	var all []node
	for i, v := range vol {
		if mean > 0 && v >= mult*mean && psum[i] > 0 {
			all = append(all, node{psum[i] / v, v})
		}
	}
	// Топ-3 по объёму, затем по возрастанию цены (для выбора «ближайшего узла»).
	sort.Slice(all, func(i, j int) bool { return all[i].vol > all[j].vol })
	if len(all) > 3 {
		all = all[:3]
	}
	sort.Slice(all, func(i, j int) bool { return all[i].price < all[j].price })
	out := make([]float64, 0, len(all))
	for _, n := range all {
		out = append(out, math.Round(n.price*1000)/1000)
	}
	return out
}

// PriorityOf — приоритет бумаги в плане (B1): оборот × стабильность (обратная
// относительная вола); чем больше — тем раньше бумага попадает в списки.
func PriorityOf(agg DayAgg, dayTurn float64) float64 {
	if agg.Close <= 0 {
		return 0
	}
	stab := 1.0
	if rng := agg.High - agg.Low; rng > 0 {
		stab = 1.0 / (1.0 + rng/agg.Close)
	}
	return dayTurn * stab
}

// BuildDay — план сессии по одной бумаге (B1) + ветки уровней (B2).
// prev — агрегаты ПРЕДЫДУЩЕГО торгового дня; priorities — карта приоритетов
// всех бумаг (для суженного режима); prevDayPnL — результат прошлого дня
// портфеля (суженный режим после убытка).
func BuildDay(cfg Cfg, ticker, date string, prev DayAgg, rank int, prevDayPnL, equity float64) *PlanDay {
	prev.Nodes = append([]float64(nil), prev.Nodes...)
	pl := &PlanDay{Date: date, Ticker: ticker, DayAgg: prev}
	if prev.High <= 0 || prev.Low <= 0 {
		return nil // нет данных предыдущего дня — бумага вне плана
	}
	// Суженный режим дня (B1): после сильной дневной просадки портфеля.
	pl.Mode = "обычный"
	if cfg.NarrowLossPct > 0 && equity > 0 && prevDayPnL <= -cfg.NarrowLossPct*equity {
		pl.Mode = "суженный"
		if cfg.NarrowTopN > 0 && rank >= cfg.NarrowTopN {
			return nil // в суженном режиме торгуем только топ-N бумаг
		}
	}
	// Уровни (B1): вчерашние max/min, VWAP предыдущего дня и кластеры объёма.
	pl.Levels = []Level{
		{Kind: "prevHigh", Price: prev.High},
		{Kind: "prevLow", Price: prev.Low},
	}
	if prev.VWAP > 0 {
		pl.Levels = append(pl.Levels, Level{Kind: "prevVWAP", Price: prev.VWAP})
	}
	for _, n := range prev.Nodes {
		pl.Levels = append(pl.Levels, Level{Kind: "node", Price: n})
	}
	// Ветки уровней (B2): не более BranchCap на бумагу (включая «ничего не делать»).
	add := func(kind string, dir int, lv Level, sizeMul float64) {
		if len(pl.Branches) >= cfg.BranchCap-1 {
			return
		}
		pl.Branches = append(pl.Branches, &Branch{
			// ID с ценой уровня: две node-ветки (узел ниже VWAP — лонг, узел выше —
			// шорт) с прежним форматом ticker|kind|lv.Kind получали ОДИН ID
			// (lv.Kind обоих — "node"), и реестр веток смешивал их срабатывания.
			ID: fmt.Sprintf("%s|%s|%s|%g", ticker, kind, lv.Kind, lv.Price), Ticker: ticker, Kind: kind, Dir: dir,
			Level: lv, SizeMul: sizeMul,
			Exit: ExitPlan{
				StopATR: cfg.StopATR, TakeATR: cfg.TakeATR, TrailATR: cfg.TrailATR,
				BreakEvenFrac: cfg.BreakEvenFrac, FlatMins: cfg.FlatMins,
				VolSpikeMult: cfg.VolSpikeMult,
			},
			Active: true,
		})
	}
	// Разворотные ветки (полный размер): откат к поддержке (лонг) и к
	// сопротивлению (шорт) на КАЖДОМ уровне плана — VWAP, узлы объёма ниже/выше
	// VWAP, вчерашние экстремумы. Пробойные ветки (продолжение) — урезанный
	// размер (данные A/B: пробои анти-отбирают входы).
	addPB := func(dir int, lv Level) { add("pullbackLevel", dir, lv, 1.0) }
	if prev.VWAP > 0 {
		addPB(+1, Level{Kind: "prevVWAP", Price: prev.VWAP})
	} else {
		addPB(+1, Level{Kind: "prevLow", Price: prev.Low})
	}
	var nodeBelow, nodeAbove float64
	for _, n := range prev.Nodes {
		if (prev.VWAP > 0 && n < prev.VWAP) || (prev.VWAP <= 0 && n < prev.Close) {
			nodeBelow = n
			break // Nodes отсортированы по возрастанию — первый подходящий
		}
	}
	for i := len(prev.Nodes) - 1; i >= 0; i-- {
		n := prev.Nodes[i]
		if (prev.VWAP > 0 && n > prev.VWAP) || (prev.VWAP <= 0 && n > prev.Close) {
			nodeAbove = n
			break
		}
	}
	if nodeBelow > 0 {
		addPB(+1, Level{Kind: "node", Price: nodeBelow})
	}
	if nodeAbove > 0 {
		addPB(-1, Level{Kind: "node", Price: nodeAbove})
	}
	addPB(-1, Level{Kind: "prevHigh", Price: prev.High})
	add("breakoutHigh", +1, Level{Kind: "prevHigh", Price: prev.High}, cfg.BreakoutSizeMul)
	add("breakoutLow", -1, Level{Kind: "prevLow", Price: prev.Low}, cfg.BreakoutSizeMul)
	// Ветка «ничего не делать» — обязательна (B2): её отсутствие — ошибка.
	pl.Branches = append(pl.Branches, &Branch{
		ID: ticker + "|none", Ticker: ticker, Kind: "none", Dir: 0,
		Level:  Level{Kind: "none"},
		Active: true,
	})
	return pl
}

// TriggerOK — предикат срабатывания ветки (B2) на доступных в моменте данных.
// recent — последние бары бумаги (включая текущий).
//   - продолжение (breakout*): удержание уровня HoldBars подряд закрытий по
//     нужную сторону + объёмное подтверждение;
//   - разворот (pullbackLevel): цена вернулась К уровню с ходом (за последние
//     PullLook баров отходила от уровня ≥ PullMinATR×ATR), близко к нему и
//     держится по нужную сторону HoldBars баров; объём НЕ требуется
//     (объёмный всплеск на откате — признак раздачи, а не отскока).
func (br *Branch) TriggerOK(cfg Cfg, recent []barCtx) (bool, string) {
	if br.Kind == "none" || len(recent) == 0 {
		return false, ""
	}
	last := recent[len(recent)-1]
	atr := br.atr
	if atr <= 0 || br.Level.Price <= 0 {
		return false, ""
	}
	need := cfg.HoldBars
	if need < 1 {
		need = 1
	}
	if len(recent) < need {
		return false, "мало баров для удержания"
	}
	if br.Kind == "pullbackLevel" {
		return br.pullbackOK(cfg, recent, need)
	}
	// Расстояние от уровня не больше MaxDistATR (ситуация «не ушла»).
	dist := math.Abs(last.c - br.Level.Price)
	if dist > cfg.MaxDistATR*atr {
		return false, "далеко от уровня"
	}
	// Удержание уровня: последние HoldBars закрытий по нужную сторону.
	for i := len(recent) - need; i < len(recent); i++ {
		if br.Dir > 0 && recent[i].c <= br.Level.Price {
			return false, "цена не удержалась выше уровня"
		}
		if br.Dir < 0 && recent[i].c >= br.Level.Price {
			return false, "цена не удержалась ниже уровня"
		}
	}
	// Объёмное подтверждение пробоя.
	if br.medianVol > 0 && last.v < cfg.VolMult*br.medianVol {
		return false, "объём не подтвердил"
	}
	return true, ""
}

// pullbackOK — предикат разворотной ветки: откат к уровню с удержанием.
func (br *Branch) pullbackOK(cfg Cfg, recent []barCtx, need int) (bool, string) {
	last := recent[len(recent)-1]
	atr := br.atr
	lv := br.Level.Price
	// Лонг: цена ВЫШЕ поддержки (уровень не пробит) и не дальше MaxDistATR.
	// Шорт: цена НИЖЕ сопротивления и не дальше MaxDistATR.
	var dist float64
	if br.Dir > 0 {
		dist = last.c - lv
	} else {
		dist = lv - last.c
	}
	if dist < 0 {
		return false, "уровень пробит против ветки"
	}
	if dist > cfg.MaxDistATR*atr {
		return false, "далеко от уровня"
	}
	// Удержание по нужную сторону уровня последние HoldBars баров.
	for i := len(recent) - need; i < len(recent); i++ {
		if br.Dir > 0 && recent[i].c < lv {
			return false, "цена не удержалась над уровнем"
		}
		if br.Dir < 0 && recent[i].c > lv {
			return false, "цена не удержалась под уровнем"
		}
	}
	// Был ход от уровня: за последние PullLook баров (до окна удержания)
	// цена отходила от уровня не меньше чем на PullMinATR×ATR — возвращение
	// к уровню осмысленно (есть откат, а не флэт у уровня).
	look := cfg.PullLook
	if look <= 0 {
		look = 12
	}
	from := len(recent) - need - look
	if from < 0 {
		from = 0
	}
	swung := false
	for i := from; i < len(recent)-need; i++ {
		if br.Dir > 0 && recent[i].c >= lv+cfg.PullMinATR*atr {
			swung = true
			break
		}
		if br.Dir < 0 && recent[i].c <= lv-cfg.PullMinATR*atr {
			swung = true
			break
		}
	}
	if !swung {
		return false, "нет отката к уровню (флэт у уровня)"
	}
	return true, ""
}

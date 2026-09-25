package aistrat

import (
	"fmt"
	"time"
)

// forecast_trade.go — стратегия «ИИ-прогноз»: по предсказанной ИИ-сетью кривой остатка
// торгового дня находим потенциальные внутридневные точки входа/выхода (покупка в дне
// прогноза, продажа выше на той же кривой — прибыль в рамках текущей сессии) и сводим их
// в рекомендацию BUY/SELL/HOLD. Используется одновременно как новая стратегия набора
// (влияет на решение движка о рекомендации) и для отрисовки точек на графике прогноза
// в блоке «ГРАФИК · ЦЕНА + ИНДИКАТОРЫ».

// ForecastTradePoint — одна точка планируемой прогнозной сделки (для отрисовки и UI).
type ForecastTradePoint struct {
	Time   string  `json:"time"`   // RFC 3339 точки на прогнозной кривой
	Price  float64 `json:"price"`  // прогнозная цена
	Action string  `json:"action"` // направление сделки в этой точке: "BUY" | "SELL"
	Kind   string  `json:"kind"`   // "entry" (вход) | "exit" (выход)
}

// ForecastTradePlan — план внутридневной сделки по прогнозной кривой ИИ-сети.
type ForecastTradePlan struct {
	Signal    string               `json:"signal"`           // BUY | SELL | HOLD
	Score     float64              `json:"score"`            // сила в [-1,1] (для набора стратегий)
	ReturnPct float64              `json:"returnPct"`        // ожидаемая доходность выбранного сетапа, %
	Reason    string               `json:"reason,omitempty"` // человекочитаемое обоснование
	Entry     ForecastTradePoint   `json:"entry,omitempty"`  // выбранная точка входа
	Exit      ForecastTradePoint   `json:"exit,omitempty"`   // выбранная точка выхода
	Points    []ForecastTradePoint `json:"points,omitempty"` // все прибыльные пары (до 5) для отрисовки
}

// minRoundTripPct — минимальная ожидаемая доходность кругосветки (вход→выход) по прогнозу,
// ниже которой сетуп ИИ-прогноза не считаем прибыльным (доля цены, ~0.4%).
const minRoundTripPct = 0.004

// fpair — одна найденная прибыльная кругосветка на прогнозной кривой.
type fpair struct {
	ei, xi int     // индексы входа/выхода в массиве прогнозных точек
	side   string  // "BUY" (вход в дне) | "SELL" (вход в верху)
	ret    float64 // ожидаемая доходность (доля)
}

// ForecastTradePlan строит план внутридневных точек по прогнозной кривой остатка дня.
// Возвращает план с Signal=HOLD, если прибыльного сетапа на прогнозе не найдено,
// и nil, если прогноза нет или он слишком короток.
//
// Дополнительно применяется реверс-фильтр (ReversalPlan): прогнозная кривая
// экстраполирует сложившийся тренд и не видит точку внутридневного разворота, поэтому
// live-детекция отскока от свежего дна/пика (reversal.go) перекрывает прогноз при
// конфликте направлений — так ловятся отскоки типа SBER 18:05→18:58.
func (s *AIStrategy) ForecastTradePlan(day time.Time, ticker string) *ForecastTradePlan {
	return mergePlans(forecastTradePlanFrom(s.Forecast(day, ticker)), s.ReversalPlan(day, ticker))
}

// ReversalPlan — live-разворотный сетуп по реальным барам текущего дня (см. reversal.go).
// Возвращает план с Signal=BUY/SELL, если в «сейчас» детектирован внутридневный разворот
// тренда с прибыльной целью, иначе nil (фильтр молчит, план кроет только прогнозная кривая).
func (s *AIStrategy) ReversalPlan(day time.Time, ticker string) *ForecastTradePlan {
	s.mu.RLock()
	defer s.mu.RUnlock()
	bars := s.DayBars(day, ticker)
	if len(bars) == 0 {
		return nil
	}
	step := s.cfg.AnalysisIntervalMin
	opens, closes, highs, lows := analysisOHLC(bars, step)
	rev := DetectReversal(opens, closes, highs, lows, s.cfg.Reversal)
	if rev == nil {
		return nil
	}
	// Точки входа/выхода на оси дня: вход = сейчас, выход = прогнозная цель через
	// горизонт разметки (lookahead_bars×step), как у обычного сетапа кривой.
	last := bars[0]
	for _, b := range bars {
		if b.Bar.Time.After(last.Bar.Time) {
			last = b
		}
	}
	entryT := last.Bar.Time
	exitT := entryT.Add(time.Duration(s.cfg.Labeling.LookaheadBars*step) * time.Minute)
	if exitT.After(SessionEnd(day)) {
		exitT = SessionEnd(day).Add(-time.Minute)
	}
	pEntry := ForecastTradePoint{Time: entryT.Format(time.RFC3339), Price: rev.Entry, Action: rev.Side, Kind: "entry"}
	pExit := ForecastTradePoint{Time: exitT.Format(time.RFC3339), Price: rev.Target, Action: rev.Side, Kind: "exit"}
	score := rev.ReturnPct / 100 / 0.012
	if score > 0.9 {
		score = 0.9
	}
	if score < 0.05 {
		score = 0.05
	}
	return &ForecastTradePlan{
		Signal:    rev.Side,
		Score:     score,
		ReturnPct: rev.ReturnPct,
		Reason:    rev.Reason,
		Entry:     pEntry,
		Exit:      pExit,
		Points:    []ForecastTradePoint{pEntry, pExit},
	}
}

// mergePlans — выбор между прогнозной кривой и live-реверсом. В точке разворота
// экстраполированная кривая чаще всего неверна, поэтому реверс перекрывает прогноз
// при конфликте направлений или когда прогноз бездействует (HOLD); при совпадении
// направлений берём сетап с большей ожидаемой доходностью.
func mergePlans(forecast, rev *ForecastTradePlan) *ForecastTradePlan {
	if rev == nil {
		return forecast
	}
	if forecast == nil {
		return rev
	}
	if forecast.Signal == "HOLD" || forecast.Signal == "" {
		return rev
	}
	if forecast.Signal != rev.Signal {
		return rev // live-импульс сильнее экстраполяции в точке разворота
	}
	if rev.ReturnPct > forecast.ReturnPct {
		return rev
	}
	return forecast
}

// forecastTradePlanFrom — чистая логика поиска внутридневных точек по прогнозной кривой
// (выделена из ForecastTradePlan для тестируемости без нейросети).
func forecastTradePlanFrom(fc []ForecastPoint) *ForecastTradePlan {
	if len(fc) < 4 {
		return nil
	}

	type ft struct {
		close float64
		t     string
	}
	n := len(fc)
	pts := make([]ft, n)
	for i, f := range fc {
		pts[i] = ft{close: f.Price, t: f.Time}
	}
	w := 2 // окно свинга: локальная точка = экстремум среди ±w соседей
	isMin := func(i int) bool {
		for k := 1; k <= w; k++ {
			if i-k >= 0 && pts[i].close > pts[i-k].close {
				return false
			}
			if i+k < n && pts[i].close > pts[i+k].close {
				return false
			}
		}
		return true
	}
	isMax := func(i int) bool {
		for k := 1; k <= w; k++ {
			if i-k >= 0 && pts[i].close < pts[i-k].close {
				return false
			}
			if i+k < n && pts[i].close < pts[i+k].close {
				return false
			}
		}
		return true
	}

	// Собираем все прибыльные кругосветки обоих направлений.
	var pairs []fpair
	collect := func(side string) {
		for i := 1; i < n-1; i++ {
			entry := (side == "BUY" && isMin(i)) || (side == "SELL" && isMax(i))
			if !entry {
				continue
			}
			best, br := -1, 0.0
			for j := i + 1; j < n; j++ {
				cond := (side == "BUY" && isMax(j)) || (side == "SELL" && isMin(j))
				if !cond {
					continue
				}
				var r float64
				if side == "BUY" {
					r = pts[j].close/pts[i].close - 1
				} else {
					r = pts[i].close/pts[j].close - 1
				}
				if r > br {
					br, best = r, j
				}
			}
			if best >= 0 && br >= minRoundTripPct {
				pairs = append(pairs, fpair{ei: i, xi: best, side: side, ret: br})
			}
		}
	}
	collect("BUY")
	collect("SELL")
	if len(pairs) == 0 {
		return &ForecastTradePlan{Signal: "HOLD", Score: 0}
	}

	// Лучший сетуп по доходности; при равенстве отдаём предпочтение BUY (не пере-шортить).
	best := pairs[0]
	for _, p := range pairs[1:] {
		if p.ret > best.ret+1e-9 || (p.ret == best.ret && p.side == "BUY") {
			best = p
		}
	}

	retPct := best.ret * 100
	score := best.ret / 0.012
	if score > 0.9 {
		score = 0.9
	}
	if score < 0.05 {
		score = 0.05
	}

	// Точки: выбранный сетап плюс остальные прибыльные пары того же направления (до 5).
	type fpt struct {
		ei, xi int
		ret    float64
	}
	var sameSide []fpt
	for _, p := range pairs {
		if p.side == best.side {
			sameSide = append(sameSide, fpt{p.ei, p.xi, p.ret})
		}
	}
	limit := len(sameSide)
	if limit > 5 {
		limit = 5
	}
	points := make([]ForecastTradePoint, 0, limit*2)
	for k := 0; k < limit; k++ {
		e, x := sameSide[k].ei, sameSide[k].xi
		points = append(points,
			ForecastTradePoint{Time: pts[e].t, Price: pts[e].close, Action: best.side, Kind: "entry"},
			ForecastTradePoint{Time: pts[x].t, Price: pts[x].close, Action: best.side, Kind: "exit"},
		)
	}

	entryT := pts[best.ei].t[11:16]
	exitT := pts[best.xi].t[11:16]
	reason := fmt.Sprintf("ИИ-прогноз: %s %.2f%% (%s → %s)", best.side, retPct, entryT, exitT)

	return &ForecastTradePlan{
		Signal:    best.side,
		Score:     score,
		ReturnPct: retPct,
		Reason:    reason,
		Entry:     ForecastTradePoint{Time: pts[best.ei].t, Price: pts[best.ei].close, Action: best.side, Kind: "entry"},
		Exit:      ForecastTradePoint{Time: pts[best.xi].t, Price: pts[best.xi].close, Action: best.side, Kind: "exit"},
		Points:    points,
	}
}

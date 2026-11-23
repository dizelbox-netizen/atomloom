package aistrat

import (
	"fmt"
	"math"
	"strings"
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
	// Source — источник плана: "" — жёлтая нейросеть «ИИ-прогноз», "ai2" —
	// python-ансамбль ИИ2 (розовый путь). Для отрисовки маркеров (у ИИ2 — розовый
	// ободок) и различения источников в буфере заявок.
	Source string `json:"source,omitempty"`
}

// ft — точка прогнозной кривой для поиска свингов (цена закрытия + время).
type ft struct {
	close float64
	t     string
}

// ForecastTradePlan — план внутридневной сделки по прогнозной кривой ИИ-сети.
type ForecastTradePlan struct {
	Issue     string               `json:"issue,omitempty"`  // checked source refusal; cannot be masked by reversal
	Signal    string               `json:"signal"`           // BUY | SELL | HOLD
	Score     float64              `json:"score"`            // сила в [-1,1] (для набора стратегий)
	ReturnPct float64              `json:"returnPct"`        // ожидаемая доходность выбранного сетапа, %
	Reason    string               `json:"reason,omitempty"` // человекочитаемое обоснование
	Entry     ForecastTradePoint   `json:"entry,omitempty"`  // выбранная точка входа
	Exit      ForecastTradePoint   `json:"exit,omitempty"`   // выбранная точка выхода
	Points    []ForecastTradePoint `json:"points,omitempty"` // все прибыльные пары (до 5) для отрисовки
}

// minRoundTripPct — минимальная ожидаемая доходность кругосветки (вход→выход) по прогнозу,
// ниже которой сетуп ИИ-прогноза не считаем прибыльным (доля цены, ~0.25%). Порог снижен
// с 0.4% до 0.25% по требованию пользователя (30.09): узкие, но реальные прогнозные ходы
// типа SBER «покупка 13:20 → продажа 18:40» (+~0.3%) раньше не проходили порог и не давали
// точек; теперь такие сетапы попадают в план. Компромисс: больше «шумовых» мелких пар,
// зато алгоритм строит точки там, где прогноз уверенно рисует характер движения.
const minRoundTripPct = 0.0025

// flatTol — толерантность «одинаковых по уровню» баров плоского дна/вершины (доля цены):
// бары в пределах ±flatTol от уровня экстремума считаем одним уровнем. Нужна, чтобы точку
// покупки ставить в САМЫЙ РАННИЙ бар плоского дна, а не в одиночный минимум: в плоской
// впадине вход раньше по времени при той же (самой низкой) цене — больше прибыли, чем
// маркер на последнем баре плато.
const flatTol = 0.0008

// flatBottom — плоский диапазон баров вокруг локального минимума i: сплошные бары, чьи
// цены лежат в пределах ±flatTol от уровня дна (одинаково низкие). Возвращает индекс
// САМОГО РАННЕГО бара диапазона (самую левую точку плато) и уровень дна (минимум закрытий
// по диапазону). Точка покупки в самом раннем баре диапазона даёт ту же самую низкую цену,
// но раньше, чем одиночный экстремум.
func flatBottom(pts []ft, i int) (int, float64) {
	lvl := pts[i].close
	tol := math.Max(lvl*flatTol, 1e-9)
	mn := lvl
	lo, hi := i, i
	for lo-1 >= 0 && math.Abs(pts[lo-1].close-lvl) <= tol {
		lo--
		if pts[lo].close < mn {
			mn = pts[lo].close
		}
	}
	for hi+1 < len(pts) && math.Abs(pts[hi+1].close-lvl) <= tol {
		hi++
		if pts[hi].close < mn {
			mn = pts[hi].close
		}
	}
	return lo, mn
}

// flatTop — зеркало flatBottom для локального максимума: плоский диапазон баров в пределах
// ±flatTol от уровня вершины (одинаково высокие). Возвращает индекс САМОГО РАННЕГО бара
// плато и уровень вершины (максимум закрытий по диапазону) — самая ранняя продажа по той же
// самой высокой цене.
func flatTop(pts []ft, i int) (int, float64) {
	lvl := pts[i].close
	tol := math.Max(lvl*flatTol, 1e-9)
	mx := lvl
	lo, hi := i, i
	for lo-1 >= 0 && math.Abs(pts[lo-1].close-lvl) <= tol {
		lo--
		if pts[lo].close > mx {
			mx = pts[lo].close
		}
	}
	for hi+1 < len(pts) && math.Abs(pts[hi+1].close-lvl) <= tol {
		hi++
		if pts[hi].close > mx {
			mx = pts[hi].close
		}
	}
	return lo, mx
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
	return s.ForecastViewAt(day, ticker, time.Time{}).DecisionPlan()
}

// ForecastTradePlanAt — план внутридневных точек входа/выхода «на момент at»: строится по
// прогнозной кривой ForecastAt (только бары ≤ at) и live-развороту ReversalPlanAt в точку at.
// Нулевой at совпадает с ForecastTradePlan. Используется страницей «ИИ-прогноз» для ползунка —
// при перемещении на время T пересчитываются потенциальные точки покупки/продажи так, как
// их увидел бы алгоритм ровно в ту минуту.
//
// Рекомендуемую пару выбираем БЛИЖАЙШЕЙ к at (selectPlanNear), а не первой парой цепочки дня:
// иначе при перетаскивании ползунка точка покупки «прыгала» бы между парами всего дня и не
// показывала полезный вход у выбранного времени.
func (s *AIStrategy) ForecastTradePlanAt(day time.Time, ticker string, at time.Time) *ForecastTradePlan {
	return s.ForecastViewAt(day, ticker, at).DecisionPlan()
}

// selectPlanNear — выбирает из плана пару (entry→exit), чей ВХОД ближайший к at и не раньше
// at (т.е. «ближайшая точка покупки в будущем» — действуемая сейчас рекомендация). Раньше
// план всегда показывал points[0] — первую пару глобально лучшей цепочки за день: при смене
// at пере-ранжирование argmax «перескакивало» рекомендованный вход между парами всего дня и
// не давало полезной точки у выбранного времени. Если ни одного входа в будущем нет — берём
// последнюю (ближайшую) пару. Пары в плане идут строго как (entry,exit),(entry,exit),….
func selectPlanNear(p *ForecastTradePlan, at time.Time) *ForecastTradePlan {
	if p == nil || len(p.Points) < 2 || at.IsZero() {
		return p
	}
	best := -1
	bestFuture := -1
	if !at.IsZero() {
		bestFuture = -1
	}
	for k := 0; k+1 < len(p.Points); k += 2 {
		e, err := time.Parse(time.RFC3339, p.Points[k].Time)
		if err != nil {
			continue
		}
		if best == -1 {
			best = k // ближайшая к началу цепочки (запасной вариант — не будущий вход)
		}
		if !e.Before(at) {
			bestFuture = k // первый вход в будущем (или ровно at)
			break
		}
	}
	if bestFuture != -1 {
		best = bestFuture
	}
	if best < 0 {
		return p
	}
	en, ex := p.Points[best], p.Points[best+1]
	ret := (ex.Price/en.Price - 1) * 100
	score := ret / 100 / 0.012
	if score > 0.9 {
		score = 0.9
	}
	if score < 0.05 {
		score = 0.05
	}
	return &ForecastTradePlan{
		Signal:    p.Signal,
		Score:     score,
		ReturnPct: ret,
		Reason:    "ИИ-прогноз: вход " + en.Time[11:16] + " → выход " + ex.Time[11:16] + " (≈ " + fmt.Sprintf("%.2f%%", ret) + ")",
		Entry:     en,
		Exit:      ex,
		Points:    []ForecastTradePoint{en, ex},
	}
}

// ReversalPlan — live-разворотный сетуп по реальным барам текущего дня (см. reversal.go).
// Возвращает план с Signal=BUY/SELL, если в «сейчас» детектирован внутридневный разворот
// тренда с прибыльной целью, иначе nil (фильтр молчит, план кроет только прогнозная кривая).
// Это синоним ReversalPlanAt с нулевой точкой отсечки (по всем барам дня).
func (s *AIStrategy) ReversalPlan(day time.Time, ticker string) *ForecastTradePlan {
	return s.ReversalPlanAt(day, ticker, time.Time{})
}

// ReversalPlanAt — live-разворотный сетуп «на момент at» (cм. ReversalPlan): разворот
// детектируется по барам дня ≤ at, т.е. по состоянию рынка ровно в точку at. Нужен странице
// «ИИ-прогноз» вместе с ForecastAt для пересчёта прогноза по ползунку без «подглядывания»
// в будущие бары дня.
func (s *AIStrategy) ReversalPlanAt(day time.Time, ticker string, at time.Time) *ForecastTradePlan {
	s.forecastMu.RLock()
	defer s.forecastMu.RUnlock()
	at = forecastClock(day, at)
	closed := s.forecastInputAt(day, s.DayBars(day, ticker), at)
	if issue := s.reversalInputIssue(closed, at); issue != nil {
		return forecastPlanWithoutReversal(nil, issue, at)
	}
	return s.reversalPlanLocked(closed, day, ticker, at)
}

const ForecastReversalWindowShort = "forecast_reversal_window_short"
const ForecastReversalInputStale = "forecast_reversal_input_stale"

func (s *AIStrategy) reversalInputIssue(closed []BarRecord, at time.Time) *ForecastInputIssue {
	cfg := s.cfg.Reversal
	if !cfg.Enabled || cfg.LookbackBars < 4 {
		return nil
	}
	stepMin := s.cfg.AnalysisIntervalMin
	step := time.Duration(stepMin) * time.Minute
	// Both detectors require lookback+2 closes before examining extrema.
	count, lastClose := recentClosedWindow(closed, step, min(len(closed), cfg.LookbackBars)+2)
	if count < 2 || count-2 < cfg.LookbackBars {
		return &ForecastInputIssue{ForecastReversalWindowShort,
			fmt.Sprintf("Для поиска разворота нужно %d закрытых %d-минутных свечей подряд. Доступно %d.", uint64(cfg.LookbackBars)+2, stepMin, count)}
	}
	if !at.IsZero() && !at.Before(lastClose.Add(step)) {
		return &ForecastInputIssue{ForecastReversalInputStale,
			fmt.Sprintf("Поиск разворота ждёт свежую %d-минутную свечу. Последняя закрылась в %s МСК.", stepMin, lastClose.In(mskZone).Format("15:04"))}
	}
	return nil
}

func forecastPlanWithoutReversal(curve *ForecastTradePlan, issue *ForecastInputIssue, at time.Time) *ForecastTradePlan {
	if curve != nil && (curve.Signal == "BUY" || curve.Signal == "SELL") {
		return selectPlanNear(curve, at)
	}
	return &ForecastTradePlan{Signal: "HOLD", Issue: issue.Issue, Reason: issue.Detail}
}

// reversalPlanLocked — тело ReversalPlan/ReversalPlanAt на уже срезанных барах (RLock
// сам-загда удерживается вызывающим).
func (s *AIStrategy) reversalPlanLocked(bars []BarRecord, day time.Time, ticker string, observedAt time.Time) *ForecastTradePlan {
	if s.forecastStoreError != "" || !s.shapeHistoryAvailable() {
		return nil
	}
	day = day.In(mskZone)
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
	entryT := last.Bar.Time.Add(time.Duration(forecastSourceMinutes(last)) * time.Minute)
	if observedAt.After(entryT) {
		entryT = observedAt
	}
	if !entryT.Before(SessionEnd(day).Add(-time.Minute)) || s.cfg.Labeling.LookaheadBars <= 0 {
		return nil
	}
	exitT := entryT.Add(time.Duration(s.cfg.Labeling.LookaheadBars*step) * time.Minute)
	if !exitT.Before(SessionEnd(day)) {
		exitT = SessionEnd(day).Add(-time.Minute)
	}
	if !exitT.After(entryT) {
		return nil
	}
	pEntry := ForecastTradePoint{Time: entryT.Format(time.RFC3339Nano), Price: rev.Entry, Action: rev.Side, Kind: "entry"}
	pExit := ForecastTradePoint{Time: exitT.Format(time.RFC3339Nano), Price: rev.Target, Action: rev.Side, Kind: "exit"}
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
	if forecast != nil && forecast.Issue != "" {
		return forecast
	}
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

// forecastTradePlanFrom — чистая логика поиска внутридневных пар по прогнозной кривой
// (выделена из ForecastTradePlan для тестируемости без нейросети).
//
// Строит строго ЧЕРЕДУЮЩУЮСЯ непересекающуюся цепочку «покупка→продажа» по прогнозной
// кривой через optimalPairs (та же разметка, что и в датасете):
//
//	BUY(минимум) → SELL(максимум) → BUY(минимум) → SELL(максимум) → …
//
// Вход — локальный МИНИМУМ цены, выход — последующий локальный МАКСИМУМ; пары идут строго
// по времени без перекрытий, суммарная прибыль максимизируется. Так на графике нет
// «нескольких точек входа подряд»: после каждой покупки идёт продажа, и наоборот.
// ForecastTradePlanFromAI2 — план свинг-цепочки по кривой прогноза ИИ2 (python-ансамбль,
// розовый путь). Планировщик тот же, что у жёлтой «ИИ-прогноз» (forecastTradePlanFrom):
// вход в локальном минимуме, выход в максимуме, чередующаяся цепочка, порог
// minRoundTripPct на пару. Точки помечаются source="ai2" (отрисовка/буфер), Reason —
// префикс «ИИ2:». nil/HOLD — прибыльного сетапа на пути нет.
func ForecastTradePlanFromAI2(fc []ForecastPoint) *ForecastTradePlan {
	p := forecastTradePlanFrom(fc)
	if p == nil {
		return nil
	}
	if p.Signal == "HOLD" || p.Signal == "" {
		return p
	}
	for i := range p.Points {
		p.Points[i].Source = "ai2"
	}
	p.Entry.Source = "ai2"
	p.Exit.Source = "ai2"
	if p.Reason != "" {
		p.Reason = strings.Replace(p.Reason, "ИИ-прогноз:", "ИИ2-прогноз:", 1)
		if !strings.HasPrefix(p.Reason, "ИИ2") {
			p.Reason = "ИИ2: " + p.Reason
		}
	} else {
		p.Reason = "ИИ2: свинг-план по пути python-ансамбля"
	}
	return p
}

func forecastTradePlanFrom(fc []ForecastPoint) *ForecastTradePlan {
	if len(fc) < 4 {
		return nil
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

	// Кандидаты пар прямо на прогнозной кривой: вход — локальный минимум (минимальная
	// цена свинга), выход — локальный максимум. Точку ставим в САМЫЙ РАННИЙ бар плоского
	// диапазона «одинаковых по уровню» баров вокруг экстремума (±flatTol): в плоском дне
	// покупка по той же самой низкой цене, но раньше по времени; в плоской вершине —
	// самая ранняя продажа по той же самой высокой цене. Так маркеры не прыгают на
	// последний бар плато и вход/выход ловит больший ход. optimalPairs сам отбирает
	// чередующуюся цепочку с макс. суммарной прибылью и порогом minRoundTripPct на пару.
	var buys, sells []LabeledBar
	lastBuyStart, lastSellStart := -1, -1
	for i := 0; i < n; i++ {
		if isMin(i) {
			k, lvl := flatBottom(pts, i)
			if k == lastBuyStart {
				continue // тот же плоский минимум — не плодим дубликаты
			}
			lastBuyStart = k
			t, _ := time.Parse(time.RFC3339, pts[k].t)
			base := Bar{Time: t, Low: lvl, High: lvl, Close: lvl}
			buys = append(buys, LabeledBar{BarRecord: BarRecord{Bar: base}})
		}
		if isMax(i) {
			k, lvl := flatTop(pts, i)
			if k == lastSellStart {
				continue // тот же плоский максимум — не плодим дубликаты
			}
			lastSellStart = k
			t, _ := time.Parse(time.RFC3339, pts[k].t)
			base := Bar{Time: t, Low: lvl, High: lvl, Close: lvl}
			sells = append(sells, LabeledBar{BarRecord: BarRecord{Bar: base}})
		}
	}
	// Потолок пар на графике — 5 (вход+выход × 5 точек); минимальная прибыль пары — minRoundTripPct.
	chain := optimalPairs(buys, sells, 5, minRoundTripPct*100)
	if len(chain) == 0 {
		return &ForecastTradePlan{Signal: "HOLD", Score: 0, Reason: "NO_TRADE: на центральной линии нет движения выше порога планировщика"}
	}

	// Точки отрисовки: все с Action=BUY (направление длинной цепочки), а вход/выход различает
	// Kind — «entry» (зелёная покупка в минимуме) / «exit» (красная продажа в максимуме).
	// Рендер marketChart различает маркер именно по связке (action, kind): BUY&entry — покупка,
	// BUY&exit — продажа; а для шорт-сетапов ReversalPlan Action=SELL и та же связка даёт
	// покупку внизу/продажу вверху. Поэтому Action у всех точек плана держим однонаправленным.
	points := make([]ForecastTradePoint, 0, len(chain))
	totalRet := 0.0
	for k, lb := range chain {
		var kind string
		price := lb.Bar.Low
		if k%2 == 0 {
			kind = "entry"
		} else {
			kind = "exit"
			price = lb.Bar.High
			totalRet += lb.Bar.High/chain[k-1].Bar.Low - 1
		}
		points = append(points, ForecastTradePoint{
			Time: lb.Bar.Time.Format(time.RFC3339), Price: price, Action: "BUY", Kind: kind,
		})
	}

	retPct := totalRet * 100
	score := totalRet / 0.012
	if score > 0.9 {
		score = 0.9
	}
	if score < 0.05 {
		score = 0.05
	}
	reason := fmt.Sprintf("ИИ-прогноз: %d пар покупка→продажа, суммарно ≈ %.2f%%",
		len(points)/2, retPct)

	return &ForecastTradePlan{
		Signal:    "BUY", // цепочка всегда начинается с покупки в минимуме
		Score:     score,
		ReturnPct: retPct,
		Reason:    reason,
		Entry:     points[0],
		Exit:      points[1],
		Points:    points,
	}
}

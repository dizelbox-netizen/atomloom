// web_forecast_consensus.go — третья линия прогноза «Консенсус»: агрегат жёлтого
// «ИИ-прогноз» (pathvec/shape, Go) и розового «ИИ2-прогноз» (python-ансамбль).
//
// Зачем: обе модели честно показывают ≈ random walk (замер OOS: dir ≈ 0.52, skill ≈ 0
// — поминутный ход дня не прогнозируется в принципе), но их РАСХОЖДЕНИЕ — полезный
// сигнал недоверия, а согласие — повод считать общую форму более надёжной. На графике
// две независимые линии, разошедшиеся в разные стороны, читаются как «прогноз сломан»;
// консенсусная линия показывает агрегированный наиболее правдоподобный путь, а метрика
// расхождения честно говорит, насколько моделям можно верить в этой точке дня.
//
// Агрегация — в ПРОСТРАНСТВЕ ОТНОСИТЕЛЬНЫХ ДОХОДНОСТЕЙ (лог-отклонений от якоря):
//   - каждая линия нормируется к своей стартовой цене (rel = ln(p_t/p_0)) — устраняет
//     расхождение якорей (жёлтая стартует от цены бара at, розовая — от последнего бара);
//   - путь розовой интерполируется на минутные точки жёлтой (кусок между её точками);
//   - веса точек — обратно-дисперсионные по ШИРИНЕ КОНУСОВ неопределённости (чем уже
//     конус модели, тем она «увереннее» и весомее; кап ±0.75 против вырождения);
//   - конус консенсуса — взвешенное среднее конусов обеих моделей в относительных
//     единицах (ширина между ними, без раздувания);
//   - divergence — среднее |relИИ − relИИ2| по общим точкам, п.п. (процентных пункта
//     доходности): 0 — линии совпадают, 1+ — существенно разные направления.
package main

import (
	"math"
	"sort"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/risk"
)

// timeFromUnix — время точки консенсуса в МСК (зона — как у баров дня).
func timeFromUnix(sec int64) *time.Time {
	t := time.Unix(sec, 0).In(risk.MSK)
	return &t
}

// consensusWeightCap — кап веса одной модели в консенсусе [0.25..0.75]: даже при
// нулевой ширине чужого конуса своя модель сохраняет четверть голоса (конусы калиброваны
// по разным остаткам и «уверенность» одной не должна замолчать другую целиком).
const consensusWeightCap = 0.75

// ForecastConsensus — третья линия прогноза (консенсус ИИ + ИИ2) и метрика расхождения.
type ForecastConsensus struct {
	Points        []AI2Point `json:"forecast3,omitempty"`          // консенсусный путь (циановая линия)
	DivergencePct float64    `json:"forecastDivergence,omitempty"` // среднее расхождение доходностей, п.п.
}

// consensusRelSeries — точки линии в относительных log-доходностях от якоря.
type consensusRelPoint struct {
	t            float64 // unix-секунды
	rel          float64 // ln(p_t/p_0)
	loRel, hiRel float64
	halfWidth    float64 // полуширина конуса в log-единицах (0 — конуса нет)
}

// consensusSeriesYellow конвертирует линию прогноза ИИ в ряд относительных
// log-доходностей (Time — строка RFC3339).
func consensusSeriesYellow(fc []aistrat.ForecastPoint) []consensusRelPoint {
	out := make([]consensusRelPoint, 0, len(fc))
	base := 0.0
	for _, p := range fc {
		t, err := time.Parse(time.RFC3339, p.Time)
		if err != nil || p.Price <= 0 {
			continue
		}
		if base == 0 {
			base = p.Price
		}
		out = append(out, consensusRelPoint{
			t:         float64(t.Unix()),
			rel:       math.Log(p.Price / base),
			loRel:     consensusNanOr(p.Lo, base),
			hiRel:     consensusNanOr(p.Hi, base),
			halfWidth: consensusHalfWidth(p.Lo, p.Hi),
		})
	}
	return out
}

func consensusSeriesPink(fc []AI2Point) []consensusRelPoint {
	out := make([]consensusRelPoint, 0, len(fc))
	base := 0.0
	for _, p := range fc {
		if p.Price <= 0 || p.Time.IsZero() {
			continue
		}
		if base == 0 {
			base = p.Price
		}
		out = append(out, consensusRelPoint{
			t:         float64(p.Time.Unix()),
			rel:       math.Log(p.Price / base),
			loRel:     consensusNanOr(p.Lo, base),
			hiRel:     consensusNanOr(p.Hi, base),
			halfWidth: consensusHalfWidth(p.Lo, p.Hi),
		})
	}
	return out
}

// consensusNanOr — относительная граница конуса (NaN, если конуса нет/цена бита).
func consensusNanOr(v, base float64) float64 {
	if v <= 0 || base <= 0 {
		return math.NaN()
	}
	return math.Log(v / base)
}

// consensusHalfWidth — полуширина конуса в log-единицах (0 — конуса нет).
func consensusHalfWidth(lo, hi float64) float64 {
	if lo <= 0 || hi <= 0 || hi <= lo {
		return 0
	}
	return math.Log(hi/lo) / 2
}

// interpRel — линейная интерполяция относительной доходности ряда s в момент t.
// ok=false — t вне диапазона ряда.
func interpRel(s []consensusRelPoint, t float64) (v, lo, hi, half float64, ok bool) {
	if len(s) == 0 || t < s[0].t || t > s[len(s)-1].t {
		return 0, 0, 0, 0, false
	}
	i := sort.Search(len(s), func(i int) bool { return s[i].t >= t })
	if i == 0 {
		return s[0].rel, s[0].loRel, s[0].hiRel, s[0].halfWidth, true
	}
	a, b := s[i-1], s[i]
	if b.t == a.t {
		return b.rel, b.loRel, b.hiRel, b.halfWidth, true
	}
	w := (t - a.t) / (b.t - a.t)
	lerp := func(u, vv float64) float64 {
		if math.IsNaN(u) || math.IsNaN(vv) {
			return math.NaN()
		}
		return u + (vv-u)*w
	}
	return lerp(a.rel, b.rel), lerp(a.loRel, b.loRel), lerp(a.hiRel, b.hiRel), lerp(a.halfWidth, b.halfWidth), true
}

// forecastConsensus строит консенсусную линию двух прогнозов и метрику расхождения.
// Жёлтая (ИИ) задаёт сетку времени; розовая (ИИ2) интерполируется на неё. Точка
// консенсуса существует только там, где есть ОБЕ линии (вне перекрытия консенсуса нет —
// каждая модель продолжает свою линию как есть). nil — общего участка нет.
func forecastConsensus(yellow []aistrat.ForecastPoint, pink []AI2Point) *ForecastConsensus {
	y := consensusSeriesYellow(yellow)
	p := consensusSeriesPink(pink)
	if len(y) < 2 || len(p) < 2 {
		return nil
	}
	anchor := yellow[0].Price
	if anchor <= 0 {
		return nil
	}
	out := make([]AI2Point, 0, len(y))
	var divSum float64
	var divN int
	for _, yp := range y {
		pr, pl, ph, pw, ok := interpRel(p, yp.t)
		if !ok {
			continue
		}
		// Обратно-дисперсионные веса по ширине конусов (неуверенная модель — тише).
		wy, wp := 0.5, 0.5
		if yp.halfWidth > 1e-9 && pw > 1e-9 {
			iy, ip := 1/(yp.halfWidth*yp.halfWidth), 1/(pw*pw)
			wy = iy / (iy + ip)
			if wy > consensusWeightCap {
				wy = consensusWeightCap
			} else if wy < 1-consensusWeightCap {
				wy = 1 - consensusWeightCap
			}
			wp = 1 - wy
		}
		rel := wy*yp.rel + wp*pr
		pt := AI2Point{Price: anchor * math.Exp(rel)}
		if t := timeFromUnix(int64(yp.t)); t != nil {
			pt.Time = *t
		} else {
			continue
		}
		// Конус консенсуса: взвешенное среднее нижних/верхних краёв в log-единицах
		// (есть у обеих/одной — иначе край отсутствует).
		if !math.IsNaN(yp.loRel) && !math.IsNaN(pl) {
			pt.Lo = anchor * math.Exp(wy*yp.loRel+wp*pl)
		}
		if !math.IsNaN(yp.hiRel) && !math.IsNaN(ph) {
			pt.Hi = anchor * math.Exp(wy*yp.hiRel+wp*ph)
		}
		out = append(out, pt)
		divSum += math.Abs(yp.rel - pr)
		divN++
	}
	if len(out) < 2 {
		return nil
	}
	c := &ForecastConsensus{Points: out}
	if divN > 0 {
		c.DivergencePct = divSum / float64(divN) * 100
	}
	return c
}

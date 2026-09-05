package strategy

import (
	"fmt"
	"math"
)

// ADX — стратегия на ADX/DMI (среднем индексе направленного движения Уайлдера).
// ADX измеряет силу тренда (не его направление), +DI/−DI — направление
// (бычье/медвежье давление). Покупка — сильный восходящий тренд (ADX выше порога
// и +DI > −DI); продажа — сильный нисходящий (ADX выше порога и −DI > +DI).
type ADX struct {
	Period int     // период DMI (по умолчанию 14)
	Thresh float64 // порог силы тренда ADX (по умолчанию 25)
}

// NewADX создаёт стратегию со значениями по умолчанию.
func NewADX() *ADX {
	return &ADX{Period: 14, Thresh: 25}
}

func (s *ADX) need() int { return s.Period*2 + 1 }

// adxDMI возвращает ADX, +DI и −DI (в %, от 0 до 100) для последнего бара.
func adxDMI(c []Candle, period int) (adx, pdi, ndi float64) {
	n := len(c)
	if n < period*2+1 || period <= 0 {
		return math.NaN(), math.NaN(), math.NaN()
	}
	// Сглаживание Уайлдера (EMA с коэффициентом 1/period) рядов TrueRange, +DM, −DM.
	tr := make([]float64, n)
	pdm := make([]float64, n)
	ndm := make([]float64, n)
	for i := 1; i < n; i++ {
		prev := c[i-1]
		tr[i] = TrueRange(c, i)
		hiDelta := c[i].High - prev.High
		loDelta := prev.Low - c[i].Low
		if hiDelta > loDelta && hiDelta > 0 {
			pdm[i] = hiDelta
		}
		if loDelta > hiDelta && loDelta > 0 {
			ndm[i] = loDelta
		}
	}
	// Первое сглаженное значение — простая сумма за первый период.
	sTR, sPDM, sNDM := 0.0, 0.0, 0.0
	for i := 1; i <= period; i++ {
		sTR += tr[i]
		sPDM += pdm[i]
		sNDM += ndm[i]
	}
	mult := 1.0 / float64(period)
	// Ряды DI и DX, начиная с бара period.
	dx := make([]float64, n)
	smTR, smPDM, smNDM := sTR, sPDM, sNDM
	for i := period; i < n; i++ {
		if i > period {
			smTR = smTR - smTR*mult + tr[i]
			smPDM = smPDM - smPDM*mult + pdm[i]
			smNDM = smNDM - smNDM*mult + ndm[i]
		}
		if smTR == 0 {
			continue
		}
		pdiT := smPDM / smTR * 100.0
		ndiT := smNDM / smTR * 100.0
		if pdiT+ndiT > 0 {
			dx[i] = math.Abs(pdiT-ndiT) / (pdiT + ndiT) * 100.0
		}
	}
	// ADX — среднее DX за последний период.
	sumDX := 0.0
	for i := n - period; i < n; i++ {
		sumDX += dx[i]
	}
	adx = sumDX / float64(period)
	pdi = smPDM / smTR * 100.0
	ndi = smNDM / smTR * 100.0
	return adx, pdi, ndi
}

func (s *ADX) SignalCandles(candles []Candle) (Signal, string) {
	if len(candles) < s.need() {
		return Hold, fmt.Sprintf("недостаточно данных для расчёта (нужно >= %d свечей, есть %d)", s.need(), len(candles))
	}
	adx, pdi, ndi := adxDMI(candles, s.Period)
	reason := fmt.Sprintf("ADX %.1f | +DI %.1f | −DI %.1f | порог силы %.0f", adx, pdi, ndi, s.Thresh)
	switch {
	case adx >= s.Thresh && pdi > ndi:
		return Buy, reason + " | сильный восходящий тренд (+DI над −DI)"
	case adx >= s.Thresh && ndi > pdi:
		return Sell, reason + " | сильный нисходящий тренд (−DI над +DI)"
	default:
		return Hold, reason + " | тренд слабый или отсутствует"
	}
}

func (s *ADX) ScoreCandles(candles []Candle) float64 {
	if len(candles) < s.need() {
		return 0
	}
	_, pdi, ndi := adxDMI(candles, s.Period)
	if pdi+ndi == 0 {
		return 0
	}
	return clamp((pdi-ndi)/(pdi+ndi)*2, -1, 1)
}

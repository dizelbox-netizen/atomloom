package strategy

import (
	"fmt"
	"math"
)

// Файл connorsrsi.go — стратегия «ConnorsRSI» (Larry Connors, «Short-Term Trading
// Strategies That Work»). Это НЕ простой RSI(2) Ларри Уильямса (он уже есть в rsi2.go),
// а трёхкомпонентный осциллятор на [0,100]:
//
//	CRSI = (RSI(2) цены + RSI(2) серии + перцентильный ранг) / 3
//
// Серия (streak) — счётчик подряд идущих закрытий вверх/вниз; перцентильный ранг —
// доля последних RankPct закрытий, оказавшихся ниже текущего. Вход на перепроданность
// (CRSI низкий) ТОЛЬКО при цене над долгой SMA (откат в восходящем тренде) — иначе
// «падающий нож». Это SELECTABLE-стратегия, в дефолтный набор движка не входит.

// connorsRSI — трёхкомпонентная мин-реверсия по ConnorsRSI.
type connorsRSI struct {
	RsiPeriod  int     // RSI период цены (2)
	StrkPeriod int     // RSI период серии (2)
	RankPct    int     // окно перцентильного ранга (100)
	SMA        int     // фильтр-тренд (200)
	BuyThr     float64 // CRSI ниже этого — перепроданность (10)
	SellThr    float64 // CRSI выше этого — перекупленность (90)
}

func (s connorsRSI) Name() string { return "коннорс-rsi" }

// Evaluate считает CRSI и подаёт сигнал разворота при цене по тренду.
func (s connorsRSI) Evaluate(cs []Candle) Result {
	r := Result{Name: s.Name(), Signal: Hold}
	n := len(cs)
	if n < s.SMA+2 || n < s.RankPct+1 {
		return r
	}
	p := Closes(cs)
	last := p[n-1]

	// 1) RSI(2) закрытий.
	rClose := RSIArr(p, s.RsiPeriod)[n-1]

	// 2) RSI(2) серии (streak): подряд идущие вверх(+)/вниз(−) закрытия, сброс на 0 при раже.
	streak := make([]float64, n)
	cnt := 0.0
	for i := 1; i < n; i++ {
		switch {
		case p[i] > p[i-1]:
			cnt++
		case p[i] < p[i-1]:
			cnt--
		default:
			cnt = 0
		}
		streak[i] = cnt
	}
	rsArr := RSIArr(streak, s.StrkPeriod)
	rStreak := 0.0
	if len(rsArr) > 0 {
		rStreak = rsArr[len(rsArr)-1]
	}

	// 3) Перцентильный ранг: доля последних RankPct закрытий ниже текущей цены (0..1).
	start := n - s.RankPct
	if start < 0 {
		start = 0
	}
	below := 0
	for i := start; i < n; i++ {
		if p[i] < last {
			below++
		}
	}
	denom := n - start
	if denom <= 0 {
		denom = 1
	}
	rank := float64(below) / float64(denom)

	crs := (rClose + rStreak + rank*100) / 3
	sma := SMA(p, s.SMA)
	if math.IsNaN(sma) {
		return r
	}

	if crs < s.BuyThr && last > sma {
		// Перепроданность в рамках восходящего тренда — «подбираем откат».
		sc := clamp((s.BuyThr-crs)/s.BuyThr, 0, 1)
		r.Signal, r.Fired, r.Score = Buy, true, sc
		r.Detail = fmt.Sprintf("коннорс-rsi: CRSI %.1f (<%.0f), цена над SMA%d", crs, s.BuyThr, s.SMA)
		return r
	}
	if crs > s.SellThr && last < sma {
		sc := clamp(-(crs-s.SellThr)/(100-s.SellThr), -1, 0)
		r.Signal, r.Fired, r.Score = Sell, true, sc
		r.Detail = fmt.Sprintf("коннорс-rsi: CRSI %.1f (>%.0f), цена под SMA%d (медвежий)", crs, s.SellThr, s.SMA)
		return r
	}
	return r
}

// NewConnorsRSI создаёт стратегию со значениями Connors по умолчанию.
func NewConnorsRSI() NamedStrategy {
	return connorsRSI{RsiPeriod: 2, StrkPeriod: 2, RankPct: 100, SMA: 200, BuyThr: 10, SellThr: 90}
}

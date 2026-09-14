package strategy

import (
	"testing"
)

// mkMomentumCandles строит свечи с лёгкими тенями вокруг Close и заданными объёмами.
func mkMomentumCandles(prices, volumes []float64) []Candle {
	out := make([]Candle, len(prices))
	for i, p := range prices {
		out[i] = Candle{High: p + 0.5, Low: p - 0.5, Close: p, Volume: volumes[i]}
	}
	return out
}

// volumeOf — константный объём.
func volumeOf(n int, v float64) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = v
	}
	return out
}

// testMomentum — экземпляр стратегии с теми же параметрами, что в наборе.
func testMomentum() momentum {
	return momentum{Slow: 30, Fast: 10, MomWindow: 10, MomMin: 0.01, RVOL: 1.2, MaxStretch: 3, PullBars: 3}
}

// TestMomentumBuysPullbackResume — устойчивый восходящий тренд, откат к быстрой EMA и
// её восстановление с ростом объёма должны давать сигнал Buy.
func TestMomentumBuysPullbackResume(t *testing.T) {
	// база: ровный рост со 100 до ~140.
	var prices []float64
	x := 100.0
	for i := 0; i < 40; i++ {
		prices = append(prices, x)
		x += 1.0
	}
	// откат на три бара вниз, затем возобновление вверх с резким ростом объёма.
	base := len(prices)
	dip := []float64{prices[base-1] - 1.0, prices[base-1] - 2.0, prices[base-1] - 3.0}
	resume := prices[base-1] - 2.5
	prices = append(append(prices, dip...), resume)
	vols := volumeOf(base, 100_000)
	vols = append(vols, 100_000, 100_000, 100_000, 400_000)

	r := testMomentum().Evaluate(mkMomentumCandles(prices, vols))
	if r.Signal != Buy || !r.Fired {
		t.Fatalf("ожидали Buy (fired), получили Signal=%s Fired=%v Score=%.3f Detail=%s", r.Signal, r.Fired, r.Score, r.Detail)
	}
	if r.Score <= 0 {
		t.Fatalf("балл Buy должен быть положительным, got %.3f", r.Score)
	}
}

// TestMomentumNoBuyInDowntrend — падающий тренд не должен давать Buy.
func TestMomentumNoBuyInDowntrend(t *testing.T) {
	n := 50
	var prices []float64
	x := 150.0
	vols := make([]float64, n)
	for i := 0; i < n; i++ {
		prices = append(prices, x)
		x -= 1.0
		vols[i] = 100_000
	}
	// финальный всплеск объёма не должен превратить падение в Buy.
	vols[n-1] = 500_000
	vols[n-2] = 500_000
	r := testMomentum().Evaluate(mkMomentumCandles(prices, vols))
	if r.Signal == Buy {
		t.Fatalf("в нисходящем тренде не должно быть Buy: %+v", r)
	}
}

// TestMomentumSellsOnTrendBreak — закрытие ниже медленного среднего с падением даёт Sell.
func TestMomentumSellsOnTrendBreak(t *testing.T) {
	// рост до уровня, затем обвал закрытием ниже медленного среднего.
	var prices []float64
	x := 100.0
	for i := 0; i < 45; i++ {
		prices = append(prices, x)
		x += 1.0
	}
	last := prices[len(prices)-1]
	prices = append(prices, last-18.0, last-20.0) // резкое падение ниже медленного среднего
	vols := volumeOf(len(prices), 100_000)

	r := testMomentum().Evaluate(mkMomentumCandles(prices, vols))
	if r.Signal != Sell || !r.Fired {
		t.Fatalf("ожидали Sell (fired) при развороте тренда, получили Signal=%s Fired=%v Score=%.3f",
			r.Signal, r.Fired, r.Score)
	}
}

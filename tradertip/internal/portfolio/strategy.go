package portfolio

import "math"

// All inputs are closed bars available at decision time. No strategy receives
// a slice of future bars, even during replay.
type setup struct {
	buy, exit       bool
	score, distance float64
	veto            string
}

func indicators(h []Bar) (sma, atr, turnover, volume float64) {
	n := len(h)
	for _, b := range h[n-200:] {
		sma += b.Close / 200
	}
	for i := n - 14; i < n; i++ {
		b, prev := h[i], h[i-1].Close
		atr += math.Max(b.High-b.Low, math.Max(math.Abs(b.High-prev), math.Abs(b.Low-prev))) / 14
	}
	for _, b := range h[n-20:] {
		turnover += b.Volume * b.Close / 20
		volume += b.Volume / 20
	}
	return
}

func decide(c Config, h []Bar, held bool) setup {
	if len(h) < 201 {
		return setup{veto: "warmup: fewer than 201 closed sessions"}
	}
	n := len(h)
	b := h[n-1]
	sma, atr, turnover, _ := indicators(h)
	r := setup{distance: 2 * atr}
	if turnover < c.MinTurnover {
		r.veto = "insufficient trailing liquidity"
	}
	if atr <= 0 || atr/b.Close > .08 {
		r.veto = "invalid or extreme volatility"
	}
	if c.RegimeFilter && b.Close < sma {
		r.veto = "downtrend: close below SMA200"
	}
	if c.RegimeFilter && math.Abs(b.Close/h[n-2].Close-1) > .15 {
		r.veto = "price discontinuity: verify corporate action"
	}
	switch c.Strategy {
	case "breakout":
		hi, lo := 0., math.Inf(1)
		for _, v := range h[n-56 : n-1] {
			hi = math.Max(hi, v.High)
		}
		for _, v := range h[n-21 : n-1] {
			lo = math.Min(lo, v.Low)
		}
		r.buy = b.Close > hi && b.Close > sma
		r.exit = b.Close < lo
		r.score = b.Close/hi - 1
	case "momentum":
		r.score = h[n-22].Close/h[n-127].Close - 1 // 126 minus most recent 21 sessions
		r.buy = r.score > 0 && b.Close > sma
		r.exit = r.score <= 0 || b.Close < sma
	case "pullback":
		up, down := 0., 0.
		for i := n - 2; i < n; i++ {
			d := h[i].Close - h[i-1].Close
			up += math.Max(d, 0)
			down += math.Max(-d, 0)
		}
		rsi := 50.
		if up+down > 0 {
			rsi = 100 * up / (up + down)
		}
		avg5 := 0.
		for _, v := range h[n-5:] {
			avg5 += v.Close / 5
		}
		r.buy = rsi < 10 && b.Close > sma
		r.exit = b.Close > avg5 || b.Close < sma
		r.score = (10 - rsi) / 10
	}
	if r.veto != "" {
		r.buy = false
	}
	return r
}

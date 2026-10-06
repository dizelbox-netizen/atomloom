package main

import (
	"testing"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/backtest"
	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

// Временная трасса: что видел движок по тикерам в запрошенные минуты.
func TestTrace3(t *testing.T) {
	aiCfg, err := aistrat.Load("")
	if err != nil {
		t.Skipf("конфиг ИИ недоступен: %v", err)
	}
	ai := aistrat.NewAIStrategy(aiCfg, func(string) {})
	if err := ai.LoadModelOnly(); err != nil {
		t.Skipf("модель не загружена: %v", err)
	}
	msk := time.FixedZone("MSK", 3*3600)
	cases := map[string][]string{
		"T":    {"14:05", "14:10", "14:15"},
		"VKCO": {"13:00", "13:05", "13:10"},
		"SVCB": {"12:20", "12:25", "12:30"},
	}
	for tk, times := range cases {
		minutes := parseRawMinutes(tk, 1)
		candles := aggregate5mBars(minutes)
		var today []moex.Candle
		for _, c := range candles {
			if c.Begin.In(msk).Format("2006-01-02") == "2026-10-06" {
				today = append(today, c)
			}
		}
		if len(today) == 0 {
			t.Logf("%s: нет баров", tk)
			continue
		}
		bsp := []backtest.BasketStock{{Ticker: tk, Lot: 1, Candles: today}}
		ind := strategy.NewSet(strategy.SetConfig{Enabled: nil})
		cache := backtest.PrecomputeSignals(ind, bsp, backtest.BasketParams{EvalWindow: 400})
		aiArr := aiSignalsFromMinutes(ai, tk, minutes, candles)
		offset := len(candles) - len(today)
		for i, c := range today {
			tt := c.Begin.In(msk)
			hm := tt.Hour()*60 + tt.Minute()
			want := false
			for _, s := range times {
				h, m := s[0:2], s[3:5]
				wh := int((s[0]-'0')*10 + s[1] - '0')
				wm := int((s[3]-'0')*10 + s[4] - '0')
				_ = h
				_ = m
				if hm == wh*60+wm {
					want = true
				}
			}
			if !want {
				continue
			}
			var cb backtest.CachedBar
			if i < len(cache.ByTk[tk]) {
				cb = cache.ByTk[tk][i]
			}
			aiSig := 0.0
			if j := i + offset; j >= 0 && j < len(aiArr) {
				aiSig = aiArr[j]
			}
			rvol := 0.0
			if i >= 9 {
				var rec, ear float64
				for _, cc := range today[i-4 : i+1] {
					rec += float64(cc.Volume)
				}
				for _, cc := range today[i-9 : i-4] {
					ear += float64(cc.Volume)
				}
				if ear > 0 {
					rvol = rec / ear
				}
			}
			t.Logf("%s %02d:%02d close=%.2f rvol=%.2f | sig=%d score=%.2f минПрод=%.2f сильнПрод=%d | ИИ=%.2f",
				tk, tt.Hour(), tt.Minute(), c.Close, rvol, cb.Sig, cb.Score, cb.MinOppSell, cb.NStrongSell, aiSig)
		}
	}
}

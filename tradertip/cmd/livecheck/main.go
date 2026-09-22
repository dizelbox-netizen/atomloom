// livecheck — независимый снимок сигналов по голубым фишкам с живыми данными MOEX,
// не читающий работающий процесс. Считает те же композит/фильтры, что и движок
// (internal/strategy), чтобы можно было сравнить с работой программы.
package main

import (
	"context"
	"fmt"
	"math"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/regime"
	"tradertip/internal/strategy"
)

var tickers = []struct{ T, N string }{
	{"SBER", "Сбербанк"}, {"GAZP", "Газпром"}, {"LKOH", "Лукойл"},
	{"GMKN", "Норникель"}, {"ROSN", "Роснефть"}, {"NVTK", "Новатэк"},
	{"TATN", "Татнефть"}, {"SNGS", "Сургутнефтегаз"}, {"CHMF", "Северсталь"},
	{"PLZL", "Полюс"}, {"MTSS", "МТС"}, {"MGNT", "Магнит"},
	{"MOEX", "Мосбиржа"}, {"IRAO", "Интер РАО"}, {"PHOR", "ФосАгро"},
}

func main() {
	ctx := context.Background()
	client := moex.New(30 * time.Second)
	now := time.Now()
	from := now.AddDate(0, 0, -9)
	set := strategy.NewSet(strategy.SetConfig{})

	fmt.Printf("Снимок %s МСК (интервал 5м, окно с %s)\n", now.Format("15:04:05"), from.Format("02.01"))
	fmt.Println("ТИКЕР | ЦЕНА | дн.изм% | SCORE | СИГНАЛ | тренд(SMA20) | имнульс10% | RVOL | режим | сильнейшая стратегия")

	up, tot := 0, 0
	for _, s := range tickers {
		candles, err := client.Candles(ctx, s.T, 5, from, now)
		if err != nil || len(candles) == 0 {
			fmt.Printf("%-6s | ОШИБКА: %v\n", s.T, err)
			continue
		}
		prices := make([]float64, len(candles))
		cs := make([]strategy.Candle, len(candles))
		for i, c := range candles {
			prices[i] = c.Close
			cs[i] = strategy.Candle{High: c.High, Low: c.Low, Close: c.Close, Volume: float64(c.Volume)}
		}
		last := prices[len(prices)-1]
		chg := (last/prices[0] - 1) * 100

		rs := set.EvaluateAll(cs)
		raw, score, _ := set.AggregateFrom(rs)
		win := set.WinningFrom(rs)

		upN := len(cs)
		_ = upN
		// тренд-фильтр: цена выше SMA(20)
		trendOK := true
		if sma := strategy.SMA(prices, 20); !math.IsNaN(sma) {
			trendOK = last > sma
		} else {
			// Если цены не хватило — помечаем как "нет данных"
			trendOK = len(prices) >= 20
		}
		// имнульс за 10 свечей
		drop := 0.0
		if len(prices) > 10 {
			if b := prices[len(prices)-11]; b > 0 {
				drop = (last/b - 1) * 100
			}
		}
		// RVOL: объём последних 5 к предыдущим 5
		rvol := 0.0
		if len(cs) >= 12 {
			recent, earlier := 0.0, 0.0
			for _, c := range cs[len(cs)-5:] {
				recent += c.Volume
			}
			for _, c := range cs[len(cs)-10 : len(cs)-5] {
				earlier += c.Volume
			}
			if earlier > 0 {
				rvol = recent / earlier
			}
		}
		vol := strategy.RecentVol(prices) * 100
		rg := regime.Detect(prices).Mode.String()
		// широта: доля выше SMA(20)
		tot++
		if trendOK {
			up++
		}
		trendS := "вверх"
		if !trendOK {
			trendS = "НИЖЕ SMA20"
		}
		fmt.Printf("%-6s | %8.2f | %7.2f | %6.2f | %-9s | %s | %7.2f | %5.2f | %s | %s | волатильность %.2f%%\n",
			s.T, last, chg, score, string(raw), trendS, drop, rvol, rg, win, vol)
	}
	fmt.Printf("\nШирота (доля выше SMA20): %d/%d = %.0f%%\n", up, tot, float64(up)/float64(tot)*100)
}

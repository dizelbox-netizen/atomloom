package backtest

import (
	"testing"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

var msk = time.FixedZone("MSK", 3*60*60)

// flipInd — наивная стратегия: первые 10 баров Buy, потом Sell (для теста).
type flipInd struct{}

func (flipInd) Signal(prices []float64) (strategy.Signal, string) {
	if len(prices)%20 < 10 {
		return strategy.Buy, ""
	}
	return strategy.Sell, ""
}

// mkCandles строит свечи из цен закрытия (ежедневно с start, по МСК).
func mkCandles(prices []float64, start time.Time) []moex.Candle {
	out := make([]moex.Candle, len(prices))
	for i, p := range prices {
		out[i] = moex.Candle{Begin: start.AddDate(0, 0, i), Close: p, Volume: 1_000_000}
	}
	return out
}

func TestBasketTradesAndProfit(t *testing.T) {
	var prices []float64
	px := 100.0
	for i := 0; i < 40; i++ { // монотонный рост: любые Buy затем Sell дают прибыль
		prices = append(prices, px)
		px += 2
	}
	start := time.Date(2025, 1, 1, 10, 0, 0, 0, msk)
	stocks := []BasketStock{{Ticker: "GAZP", Lot: 1, Candles: mkCandles(prices, start)}}

	res := RunBasket(flipInd{}, stocks, BasketParams{
		Initial:    100_000,
		Cost:       execution.Default(),
		Risk:       risk.DefaultConfig(),
		Trailing:   true,
		MinStopPct: 0.005,
		BuyBias:    0.002,
		SellBias:   0.002,
	})
	if res.Full.Trades == 0 {
		t.Fatalf("ожидали сделки, got 0 (capital=%.2f)", res.Full.Capital)
	}
	// Монотонный рост и чередование Buy/Sell должны дать прибыль после издержек.
	if res.Full.Capital <= 100_000 {
		t.Fatalf("при росте стратегия должна быть прибыльной, capital=%.2f", res.Full.Capital)
	}
	if res.Full.TotalRetPct <= 0 {
		t.Fatalf("доходность должна быть положительной, got %.2f%%", res.Full.TotalRetPct)
	}
	if res.Dates != 40 {
		t.Fatalf("просимуллировано баров = %d, ожидали 40", res.Dates)
	}
}

// buyOnce — стратегия для теста режима: держится, на 46-м баре покупает один раз
// и дальше держит (без продаж), чтобы мерить размер открытой позиции по equity.
type buyOnce struct{}

func (buyOnce) Signal(prices []float64) (strategy.Signal, string) {
	switch {
	case len(prices) < 46:
		return strategy.Hold, ""
	case len(prices) == 46:
		return strategy.Buy, ""
	}
	return strategy.Hold, ""
}

// TestBasketRegimeCutsSize проверяет, что флаг Regime режет размер позиции в
// «волатильном» режиме (SizeFactor 0.5), как это делает движок (engine.go),
// — а не игнорируется корзинным бэктестом (бывший пробел верности).
// Сценарий: сперва спокойный участок, затем бурный (высокая реализованная
// волатильность → режим «волатильность»), покупка на 46-м баре, дальше крутой
// рост. Меньший размер позиции (Regime=true) даёт строго меньшую финальную
// стоимость при том же росте цены.
func TestBasketRegimeCutsSize(t *testing.T) {
	var prices []float64
	for i := 0; i < 34; i++ { // спокойный участок: плавный подъём, низкая волатильность
		prices = append(prices, 100+float64(i))
	}
	for i := 0; i < 12; i++ { // бурный участок: резкие качели 134/146
		if i%2 == 0 {
			prices = append(prices, 134)
		} else {
			prices = append(prices, 146)
		}
	}
	px := 130.0
	for i := 0; i < 14; i++ { // крутой рост после точки покупки
		px += 5
		prices = append(prices, px)
	}
	start := time.Date(2025, 1, 1, 10, 0, 0, 0, msk)
	stocks := []BasketStock{{Ticker: "SBER", Lot: 1, Candles: mkCandles(prices, start)}}
	base := BasketParams{
		Initial:  100_000,
		Cost:     execution.Default(),
		Risk:     risk.DefaultConfig(),
		BuyBias:  0.002,
		SellBias: 0.002,
	}

	off := RunBasket(buyOnce{}, stocks, base)
	withRegime := RunBasket(buyOnce{}, stocks, func() BasketParams {
		p := base
		p.Regime = true
		return p
	}())

	if off.Full.Capital <= 100_000 {
		t.Fatalf("при росте и полном размере позиция должна быть прибыльной, capital=%.2f", off.Full.Capital)
	}
	// Режим режет размер → при том же росте меньше сделанный капитал.
	if withRegime.Full.Capital >= off.Full.Capital {
		t.Fatalf("Regime:true должен сократить вложенный капитал в волатильном режиме: off=%.2f on=%.2f",
			off.Full.Capital, withRegime.Full.Capital)
	}
}

func TestBasketIntradayExitsDaily(t *testing.T) {
	prices := []float64{100, 101, 102, 103, 104} // каждый день +1
	start := time.Date(2025, 1, 1, 10, 0, 0, 0, msk)
	stocks := []BasketStock{{Ticker: "SBER", Lot: 1, Candles: mkCandles(prices, start)}}

	res := RunBasket(flipInd{}, stocks, BasketParams{
		Initial:  100_000,
		Cost:     execution.Default(),
		Risk:     risk.DefaultConfig(),
		Trailing: true,
		Intraday: true, // позиции должны закрываться в конце каждого дня
		BuyBias:  0.002,
		SellBias: 0.002,
	})
	if res.Full.Trades == 0 {
		t.Fatalf("внутридневной прогон должен дать сделки, got 0")
	}
}

// sellThenBuyC — свечная стратегия: Sell первые nSell баров, дальше Buy (для теста
// шорта в корзине; в корзине стратегия оценивается через Evaluate со свечами).
type sellThenBuyC struct{ nSell int }

func (s sellThenBuyC) SignalCandles(cs []strategy.Candle) (strategy.Signal, string) {
	if len(cs) <= s.nSell {
		return strategy.Sell, "коротко"
	}
	return strategy.Buy, "покрытие"
}

func (s sellThenBuyC) ScoreCandles(cs []strategy.Candle) float64 {
	if len(cs) <= s.nSell {
		return -1 // сильная рекомендация шорта
	}
	return 1
}

// TestBasketShortEntryAndCover — на падающем рынке с включающим шорты настройком
// короткая позиция открывается по Sell и покрывается по Buy (прибыль на снижении).
func TestBasketShortEntryAndCover(t *testing.T) {
	prices := []float64{100, 98, 96, 94, 92, 90, 88, 86}
	start := time.Date(2025, 1, 1, 10, 0, 0, 0, msk)
	stocks := []BasketStock{{Ticker: "SBER", Lot: 1, Candles: mkCandles(prices, start)}}
	res := RunBasket(sellThenBuyC{nSell: 3}, stocks, BasketParams{
		Initial:  100_000,
		Cost:     execution.Default(),
		Risk:     risk.DefaultConfig(),
		Short:    true,
		Leverage: 1,
		BuyBias:  0.001,
		SellBias: 0.001,
	})
	if res.Full.Trades == 0 {
		t.Fatalf("с шортами должны быть сделки, got 0")
	}
	// В прогоне должна быть как минимум одна КОРОТКАЯ сделка (шорт был открыт и покрыт).
	hasShort := false
	for _, tr := range res.Trades {
		if tr.Short {
			hasShort = true
			break
		}
	}
	if !hasShort {
		t.Fatalf("должна быть хотя бы одна шорт-сделка, got %+v", res.Trades)
	}
}

// TestBasketShortClosedAtEOD — шорт, не покрытый сигналом, принудительно закрывается
// внутридневным выходом в конце дня (не тащится через ночь).
func TestBasketShortClosedAtEOD(t *testing.T) {
	// Падение в первый день: шорт открылся. Во второй день был бы рост — но позиция
	// при внутридневном режиме закрывается в конце первого дня.
	prices := []float64{110, 100, 101, 102, 103}
	start := time.Date(2025, 1, 1, 10, 0, 0, 0, msk)
	stocks := []BasketStock{{Ticker: "SBER", Lot: 1, Candles: mkCandles(prices, start)}}
	// Стратегия всегда Sell: в конце первого дня (после 2 баров) шорт должен закрыться eod.
	res := RunBasket(alwaysSellC{}, stocks, BasketParams{
		Initial:  100_000,
		Cost:     execution.Default(),
		Risk:     risk.DefaultConfig(),
		Short:    true,
		Leverage: 1,
		Intraday: true,
		BuyBias:  0.001,
		SellBias: 0.001,
	})
	if res.Full.Trades == 0 {
		t.Fatalf("шорт должен закрываться внутридневно, got 0 сделок")
	}
}

// alwaysSellC — свечная стратегия «всегда продавать».
type alwaysSellC struct{}

func (alwaysSellC) SignalCandles(_ []strategy.Candle) (strategy.Signal, string) {
	return strategy.Sell, "всегда"
}

func (alwaysSellC) ScoreCandles(_ []strategy.Candle) float64 { return -1 }

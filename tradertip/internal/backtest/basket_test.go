package backtest

import (
	"math"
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

// mkCandles supplies a continuous synthetic path: each open equals the previous
// close, so code tests never rely on a production fallback for missing opens.
func mkCandles(prices []float64, start time.Time) []moex.Candle {
	out := make([]moex.Candle, len(prices))
	for i, p := range prices {
		open := p
		if i > 0 {
			open = prices[i-1]
		}
		out[i] = moex.Candle{Begin: start.AddDate(0, 0, i), Open: open,
			High: math.Max(open, p), Low: math.Min(open, p), Close: p, Volume: 1_000_000}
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
	// Each day includes an observed 22:40 opening for the predeclared hard exit.
	prices := []float64{100, 101, 101, 102, 103, 103}
	hours := []int{10, 11, 22, 10, 11, 22}
	days := []int{1, 1, 1, 2, 2, 2}
	candles := make([]moex.Candle, len(prices))
	for i, p := range prices {
		minute := 0
		if hours[i] == 22 {
			minute = 40
		}
		candles[i] = moex.Candle{
			Begin:  time.Date(2025, 1, days[i], hours[i], minute, 0, 0, msk),
			Open:   prices[max(0, i-1)],
			Close:  p,
			High:   math.Max(prices[max(0, i-1)], p),
			Low:    math.Min(prices[max(0, i-1)], p),
			Volume: 1_000_000,
		}
	}
	stocks := []BasketStock{{Ticker: "SBER", Lot: 1, Candles: candles}}

	res := RunBasket(flipInd{}, stocks, BasketParams{
		Initial:  100_000,
		Cost:     execution.Default(),
		Risk:     risk.DefaultConfig(),
		Trailing: true,
		Intraday: true, // позиции должны закрываться в конце каждого дня
		BuyBias:  0.002,
		SellBias: 0.002,
	})
	if res.Full.Trades != 2 || res.ExitExecution.OvernightCarryViolations != 0 || len(res.Positions) != 0 {
		t.Fatalf("expected two scheduled daily exits without overnight carry: %+v", res)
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
	// Падение в первый день: шорт открылся на первом баре. Последний бар дня не
	// генерирует новый вход; позиция закрывается EOD.
	prices := []float64{110, 100, 100}
	hours := []int{10, 11, 22}
	candles := make([]moex.Candle, len(prices))
	for i, p := range prices {
		minute := 0
		if hours[i] == 22 {
			minute = 40
		}
		candles[i] = moex.Candle{
			Begin:  time.Date(2025, 1, 1, hours[i], minute, 0, 0, msk),
			Open:   prices[max(0, i-1)],
			Close:  p,
			High:   math.Max(prices[max(0, i-1)], p),
			Low:    math.Min(prices[max(0, i-1)], p),
			Volume: 1_000_000,
		}
	}
	stocks := []BasketStock{{Ticker: "SBER", Lot: 1, Candles: candles}}
	// Стратегия всегда Sell: шорт должен открыться на первом баре и закрыться EOD.
	res := RunBasket(sellThenBuyC{nSell: 3}, stocks, BasketParams{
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

// alwaysBuyC — свечная стратегия «всегда покупать» с сильным баллом; используется
// для детерминированных проверок корзинного бэктеста.
type alwaysBuyC struct{}

func (alwaysBuyC) SignalCandles(_ []strategy.Candle) (strategy.Signal, string) {
	return strategy.Buy, "всегда"
}

func (alwaysBuyC) ScoreCandles(_ []strategy.Candle) float64 { return 1 }

// buyFirstBarC — стратегия, дающая сигнал покупки только на первом баре истории.
// Используется для проверки того, что сигнал предыдущей сессии не «переезжает»
// на следующий день во внутридневном режиме.
type buyFirstBarC struct{}

func (buyFirstBarC) SignalCandles(cs []strategy.Candle) (strategy.Signal, string) {
	if len(cs) == 1 {
		return strategy.Buy, "первый бар"
	}
	return strategy.Hold, ""
}

func (buyFirstBarC) ScoreCandles(_ []strategy.Candle) float64 { return 1 }

// buyThenSellC — лонг на первом баре и разворотная продажа со второго.
type buyThenSellC struct{}

func (buyThenSellC) SignalCandles(cs []strategy.Candle) (strategy.Signal, string) {
	if len(cs) == 1 {
		return strategy.Buy, "вход"
	}
	return strategy.Sell, "разворот"
}

func (buyThenSellC) ScoreCandles(cs []strategy.Candle) float64 {
	if len(cs) == 1 {
		return 1
	}
	return -1
}

// TestBasketUsesSpreadAndSlippage проверяет, что корзинный прогон применяет не
// только комиссию, но и спред/проскальзывание к входу, выходу и триммингу.
func TestBasketUsesSpreadAndSlippage(t *testing.T) {
	var prices []float64
	for i := 0; i < 80; i++ {
		prices = append(prices, 100+float64(i))
	}
	start := time.Date(2025, 1, 1, 10, 0, 0, 0, msk)
	stocks := []BasketStock{{Ticker: "SBER", Lot: 1, Candles: mkCandles(prices, start)}}
	base := BasketParams{
		Initial:  100_000,
		Risk:     risk.DefaultConfig(),
		Trailing: true,
		BuyBias:  0.001,
		SellBias: 0.001,
	}

	zero := RunBasket(alwaysBuyC{}, stocks, base)
	withCost := RunBasket(alwaysBuyC{}, stocks, func() BasketParams {
		p := base
		p.Cost = execution.CostModel{SpreadPct: 0.005, SlippagePct: 0.005}
		return p
	}())

	if zero.Full.Capital <= 100_000 {
		t.Fatalf("чистый восходящий тренд должен быть прибыльным без издержек, capital=%.2f", zero.Full.Capital)
	}
	if withCost.Full.Capital >= zero.Full.Capital {
		t.Fatalf("спред/проскальзывание должны снижать результат: zero=%.2f, withCost=%.2f",
			zero.Full.Capital, withCost.Full.Capital)
	}
}

// priceScored — свечная стратегия с баллом, зависящим от уровня цены. Она нужна
// для детерминированной проверки топ-N: слабый сигнал должен идти первым по тикеру,
// но проигрывать по баллу сильному.
type priceScored struct{}

func (priceScored) SignalCandles(cs []strategy.Candle) (strategy.Signal, string) {
	if len(cs) < 2 {
		return strategy.Buy, "вход"
	}
	return strategy.Sell, "выход"
}

func (priceScored) ScoreCandles(cs []strategy.Candle) float64 {
	if len(cs) == 0 {
		return 0
	}
	if cs[len(cs)-1].Close < 150 {
		return 0.6
	}
	return 0.9
}

// TestBasketTopNRanksByScore проверяет, что при одновременных сигналах лимит
// позиций выбирает сильнейший балл, а не первый тикер по алфавиту.
func TestBasketTopNRanksByScore(t *testing.T) {
	start := time.Date(2025, 1, 1, 10, 0, 0, 0, msk)
	stocks := []BasketStock{
		// A — первый по порядку, но слабый по баллу.
		{Ticker: "A", Lot: 1, Candles: mkCandles([]float64{100, 101, 101}, start)},
		// B — второй по порядку и сильный по баллу.
		{Ticker: "B", Lot: 1, Candles: mkCandles([]float64{200, 220, 220}, start)},
	}
	res := RunBasket(priceScored{}, stocks, BasketParams{
		Initial:      100_000,
		Risk:         risk.Config{MaxPosShare: 0.95, PerTradeRisk: 0.5},
		MaxPositions: 1,
		BuyBias:      0.001,
		SellBias:     0.001,
	})
	if res.Full.Trades != 1 {
		t.Fatalf("топ-N должен открыть одну сделку, got %+v", res.Trades)
	}
	// Позиция B выросла на 10%, поэтому итог не может быть результатом позиции A (+1%).
	if res.Full.Capital < 105_000 {
		t.Fatalf("топ-N должен выбрать B по score=0.9, capital=%.2f, trades=%+v",
			res.Full.Capital, res.Trades)
	}
}

// priceShortScored — зеркальная стратегия для проверки топ-N по шортам: чем сильнее
// медвежий сигнал, тем более отрицательный балл. Слабый тикер идёт по алфавиту первым.
type priceShortScored struct{}

func (priceShortScored) SignalCandles(cs []strategy.Candle) (strategy.Signal, string) {
	if len(cs) < 2 {
		return strategy.Sell, "шорт"
	}
	return strategy.Buy, "покрытие"
}

func (priceShortScored) ScoreCandles(cs []strategy.Candle) float64 {
	if len(cs) == 0 {
		return 0
	}
	if cs[len(cs)-1].Close < 150 {
		return -0.6
	}
	return -0.9
}

// haltAware — стратегия для проверки портфельного circuit breaker: дешевая бумага
// входит и immediately попадает под стоп, дорогая дает вход только на следующем баре.
type haltAware struct{}

func (haltAware) SignalCandles(cs []strategy.Candle) (strategy.Signal, string) {
	if len(cs) == 0 {
		return strategy.Hold, ""
	}
	p := cs[len(cs)-1].Close
	if p < 150 {
		if len(cs) == 1 {
			return strategy.Buy, "вход"
		}
		return strategy.Hold, ""
	}
	if len(cs) == 2 {
		return strategy.Buy, "вход"
	}
	if len(cs) >= 3 {
		return strategy.Sell, "выход"
	}
	return strategy.Hold, ""
}

func (haltAware) ScoreCandles(cs []strategy.Candle) float64 {
	if len(cs) == 0 {
		return 0
	}
	if cs[len(cs)-1].Close < 150 {
		return 1
	}
	if len(cs) == 2 {
		return 0.8
	}
	return -0.8
}

// TestBasketDailyBreakerBlocksOtherTickers проверяет, что стоп-убыток одной бумаги
// включает дневной breaker для всех кандидатов этого же бара, а не только со следующего.
func TestBasketDailyBreakerBlocksOtherTickers(t *testing.T) {
	start := time.Date(2025, 1, 1, 10, 0, 0, 0, msk)
	stocks := []BasketStock{
		{Ticker: "LOSER", Lot: 1, Candles: mkCandles([]float64{100, 90, 91}, start)},
		{Ticker: "OTHER", Lot: 1, Candles: mkCandles([]float64{200, 200, 200}, start)},
	}
	// All three bars belong to the same session; daily fixtures would reset the
	// daily breaker before OTHER's next-open order, testing a different rule.
	for si := range stocks {
		for ci := range stocks[si].Candles {
			stocks[si].Candles[ci].Begin = start.Add(time.Duration(ci) * time.Minute)
		}
	}
	riskCfg := risk.DefaultConfig()
	riskCfg.MaxDailyLoss = 0.005
	riskCfg.MaxPosShare = 0.95
	riskCfg.PerTradeRisk = 0.50
	res := RunBasket(haltAware{}, stocks, BasketParams{
		Initial:    100_000,
		Risk:       riskCfg,
		MinStopPct: 0.05,
		BuyBias:    0,
		SellBias:   0,
	})
	if res.Full.Trades != 1 {
		t.Fatalf("breaker должен запретить вход OTHER, trades=%+v", res.Trades)
	}
}

// TestBasketTopNAllowsFullLimit проверяет счетчик топ-N: существующие позиции
// не должны дважды складываться с только что открытыми, иначе лимит 5 фактически
// разрешает один вход за бар.
func TestBasketTopNAllowsFullLimit(t *testing.T) {
	start := time.Date(2025, 1, 1, 10, 0, 0, 0, msk)
	stocks := []BasketStock{
		{Ticker: "WEAK", Lot: 1, Candles: mkCandles([]float64{100, 101, 101}, start)},
		{Ticker: "GOOD", Lot: 1, Candles: mkCandles([]float64{200, 220, 220}, start)},
		{Ticker: "BEST", Lot: 1, Candles: mkCandles([]float64{300, 330, 330}, start)},
	}
	res := RunBasket(priceScored{}, stocks, BasketParams{
		Initial:      1_000_000,
		Risk:         risk.Config{MaxPosShare: 0.20, PerTradeRisk: 0.02},
		MaxPositions: 2,
		BuyBias:      0.001,
		SellBias:     0.001,
	})
	if res.Full.Trades != 2 {
		t.Fatalf("топ-2 должен открыть две сделки, got %+v", res.Trades)
	}
}

// TestBasketTopNRanksShortsByStrength проверяет, что для шортов сила — модуль
// отрицательного балла, а не порядок бумаг.
func TestBasketTopNRanksShortsByStrength(t *testing.T) {
	start := time.Date(2025, 1, 1, 10, 0, 0, 0, msk)
	stocks := []BasketStock{
		{Ticker: "A", Lot: 1, Candles: mkCandles([]float64{100, 99, 99}, start)},
		{Ticker: "B", Lot: 1, Candles: mkCandles([]float64{200, 160, 160}, start)},
	}
	res := RunBasket(priceShortScored{}, stocks, BasketParams{
		Initial:   100_000,
		Risk:      risk.Config{MaxShortShare: 0.95, PerTradeRisk: 0.5, ShortLeverage: 1},
		Short:     true,
		MaxShorts: 1,
		BuyBias:   0.001,
		SellBias:  0.001,
	})
	if res.Full.Trades != 1 {
		t.Fatalf("топ-N должен открыть один шорт, got %+v", res.Trades)
	}
	// B даёт заметно больший денежный результат при том же лимите маржи, поэтому
	// порог отделяет выбор B от алфавитного выбора A.
	if res.Full.Capital < 105_000 {
		t.Fatalf("топ-N должен выбрать сильный шорт B, capital=%.2f, trades=%+v",
			res.Full.Capital, res.Trades)
	}
}

// TestBasketShortMarginAndCommission проверяет учет маржи и полной комиссии входа
// при плече: капитал после шорта «в ноль» должен отличаться только двумя комиссиями.
func TestBasketShortMarginAndCommission(t *testing.T) {
	start := time.Date(2025, 1, 1, 10, 0, 0, 0, msk)
	stocks := []BasketStock{{Ticker: "SBER", Lot: 1, Candles: mkCandles([]float64{100, 100, 100}, start)}}
	res := RunBasket(priceShortScored{}, stocks, BasketParams{
		Initial:  100_000,
		Cost:     execution.CostModel{CommissionPct: 0.001},
		Risk:     risk.Config{MaxShortShare: 1, PerTradeRisk: 1, ShortLeverage: 2},
		Short:    true,
		Leverage: 2,
		BuyBias:  0,
		SellBias: 0,
	})
	// Объем шорта 100 000, комиссия входа/выхода по 100 ₽; маржа полностью возвращается.
	if math.Abs(res.Full.Capital-99_800) > 1e-6 {
		t.Fatalf("капитал после шорта в ноль = %.2f, ожидали 99800.00", res.Full.Capital)
	}
}

// TestBasketAffordabilityKeepsEntry проверяет, что при нехватке средств только на
// комиссию заявка ужимается, а не отбрасывается целиком.
func TestBasketAffordabilityKeepsEntry(t *testing.T) {
	start := time.Date(2025, 1, 1, 10, 0, 0, 0, msk)
	stocks := []BasketStock{{Ticker: "SBER", Lot: 1, Candles: mkCandles([]float64{100, 100, 100}, start)}}
	res := RunBasket(priceScored{}, stocks, BasketParams{
		Initial: 1_000,
		Cost:    execution.CostModel{CommissionPct: 0.01},
		Risk:    risk.Config{MaxPosShare: 1, PerTradeRisk: 1},
		BuyBias: 0, SellBias: 0,
	})
	if res.Full.Trades == 0 {
		t.Fatalf("комиссия не должна отбрасывать всю заявку, trades=%+v", res.Trades)
	}
	if math.Abs(res.Full.Capital-982) > 1e-6 {
		t.Fatalf("после покупки/продажи 9 шт ожидали 982, got %.2f", res.Full.Capital)
	}
}

// TestBasketStopUsesSpread проверяет, что защитный выход исполняется по худшей
// стороне цены, а не по идеальному close.
func TestBasketStopUsesSpread(t *testing.T) {
	start := time.Date(2025, 1, 1, 10, 0, 0, 0, msk)
	stocks := []BasketStock{{Ticker: "SBER", Lot: 1, Candles: mkCandles([]float64{100, 90, 90}, start)}}
	res := RunBasket(alwaysBuyC{}, stocks, BasketParams{
		Initial:    100_000,
		Cost:       execution.CostModel{SpreadPct: 0.01},
		Risk:       risk.DefaultConfig(),
		Trailing:   false,
		MinStopPct: 0.05,
		BuyBias:    0,
		SellBias:   0,
	})
	// The 5% position ceiling is rechecked at actual fill=101: floor(5000/101)
	// is 49 shares, not the signal-time 50. Exit costs apply once at 89.1.
	if math.Abs(res.Full.Capital-99_416.9) > 1e-6 {
		t.Fatalf("стоп должен учитывать спред, capital=%.2f, trades=%+v", res.Full.Capital, res.Trades)
	}
}

// TestBreakoutOpenWindow проверяет, что корзинный бэктест включает пробой-ретест
// только в том же 30-минутном окне, что и живой движок.
func TestBreakoutOpenWindow(t *testing.T) {
	cases := []struct {
		hh, mm int
		want   bool
	}{
		{9, 59, false},
		{10, 0, true},
		{10, 29, true},
		{10, 30, false},
		{18, 0, false},
	}
	for _, c := range cases {
		got := breakoutOpenWindow(time.Date(2025, 1, 2, c.hh, c.mm, 0, 0, msk))
		if got != c.want {
			t.Fatalf("breakoutOpenWindow(%02d:%02d) = %v, ожидали %v", c.hh, c.mm, got, c.want)
		}
	}
}

// TestBasketBuyAndHoldBaseline проверяет, что корзина даёт базу сравнения
// Buy&Hold: среднюю доходность buy-and-hold по бумагам.
func TestBasketBuyAndHoldBaseline(t *testing.T) {
	start := time.Date(2025, 1, 1, 10, 0, 0, 0, msk)
	stocks := []BasketStock{
		{Ticker: "A", Lot: 1, Candles: mkCandles([]float64{100, 110}, start)},
		{Ticker: "B", Lot: 1, Candles: mkCandles([]float64{100, 90, 90}, start)},
	}
	res := RunBasket(alwaysBuyC{}, stocks, BasketParams{Initial: 100_000, Risk: risk.DefaultConfig()})
	// Ожидаем среднее от +10% и −10% = 0%.
	if math.Abs(res.Full.BuyHoldPct) > 1e-9 {
		t.Fatalf("Buy&Hold корзины = %.2f%%, ожидали 0%%", res.Full.BuyHoldPct)
	}
}

// TestBasketDailyCircuitBreakerBlocksNewEntries проверяет, что дневной лимит
// просадки в корзине блокирует только новые входы: защитный выход на том же
// дне работает, повторный вход до конца дня запрещён, на новом дне лимит сбрасывается.
func TestBasketDailyCircuitBreakerBlocksNewEntries(t *testing.T) {
	// Движение задаем достаточно резким, чтобы волатильностный стоп реально
	// срабатывал до следующего сигнала: иначе кандидат на повторный вход
	// корректно не создается, потому что первая позиция еще открыта.
	prices := []float64{100, 80, 81, 100, 70, 72, 40, 40}
	hours := []int{10, 11, 12, 10, 11, 12, 13, 14}
	days := []int{1, 1, 1, 2, 2, 2, 2, 2}
	candles := make([]moex.Candle, len(prices))
	for i, p := range prices {
		minute := 0
		if hours[i] == 22 {
			minute = 40
		}
		candles[i] = moex.Candle{
			Begin:  time.Date(2025, 1, days[i], hours[i], minute, 0, 0, msk),
			Open:   prices[max(0, i-1)],
			Close:  p,
			High:   math.Max(prices[max(0, i-1)], p),
			Low:    math.Min(prices[max(0, i-1)], p),
			Volume: 1_000_000,
		}
	}
	stocks := []BasketStock{{Ticker: "SBER", Lot: 1, Candles: candles}}
	base := BasketParams{
		Initial:    100_000,
		Trailing:   false,
		MinStopPct: 0.05,
		Intraday:   true,
		BuyBias:    0,
		SellBias:   0,
		Cooldown:   0,
		Risk: func() risk.Config {
			c := risk.DefaultConfig()
			c.MaxPosShare = 0.95
			c.PerTradeRisk = 0.50
			return c
		}(),
	}

	withBreaker := RunBasket(alwaysBuyC{}, stocks, base)
	withoutBreaker := RunBasket(alwaysBuyC{}, stocks, func() BasketParams {
		p := base
		p.Risk.MaxDailyLoss = 0
		return p
	}())

	if withBreaker.Full.Trades != 2 {
		t.Fatalf("с дневным breaker должно быть 2 сделки (стоп в первый день + вход на новом дне), got %d",
			withBreaker.Full.Trades)
	}
	if withoutBreaker.Full.Trades != 3 {
		t.Fatalf("без breaker должно быть 3 сделки (стоп и два входа со стопами), got %d",
			withoutBreaker.Full.Trades)
	}
}

// TestBasketExitBandHoldsSmallProfit проверяет полосу выхода: разворотный сигнал
// не закрывает позицию с прибылью ниже порога, как это делает live-движок.
func TestBasketExitBandHoldsSmallProfit(t *testing.T) {
	prices := []float64{100, 100.5, 101}
	start := time.Date(2025, 1, 1, 10, 0, 0, 0, msk)
	stocks := []BasketStock{{Ticker: "SBER", Lot: 1, Candles: mkCandles(prices, start)}}
	base := BasketParams{Initial: 100_000, MinStopPct: 0.02, Risk: risk.DefaultConfig()}

	withoutBand := RunBasket(buyThenSellC{}, stocks, base)
	withBand := RunBasket(buyThenSellC{}, stocks, func() BasketParams {
		p := base
		p.MinExitProfit = 0.02
		return p
	}())
	if withoutBand.Full.Trades != 1 {
		t.Fatalf("без полосы разворот должен закрыть сделку, got %+v", withoutBand.Trades)
	}
	if withBand.Full.Trades != 0 {
		t.Fatalf("прибыль ниже порога не должна резаться сигналом, got %+v", withBand.Trades)
	}
}

// TestBasketTakeProfitClosesAtTarget проверяет, что корзинный бэктест учитывает
// тейк-профит live-движка, а не только сигнал/стоп.
func TestBasketTakeProfitClosesAtTarget(t *testing.T) {
	prices := []float64{100, 111, 105}
	start := time.Date(2025, 1, 1, 10, 0, 0, 0, msk)
	stocks := []BasketStock{{Ticker: "SBER", Lot: 1, Candles: mkCandles(prices, start)}}
	base := BasketParams{
		Initial:    100_000,
		MinStopPct: 0.05,
		Risk:       risk.DefaultConfig(),
	}
	without := RunBasket(alwaysBuyC{}, stocks, base)
	with := RunBasket(alwaysBuyC{}, stocks, func() BasketParams {
		p := base
		p.TakeProfit = true
		return p
	}())
	if without.Full.Trades != 0 {
		t.Fatalf("без тейка позиция должна остаться открытой, got %+v", without.Trades)
	}
	if with.Full.Trades != 1 {
		t.Fatalf("тейк-профит должен закрыть позицию, got %+v", with.Trades)
	}
}

// TestBasketScaleOutTradeReturnIncludesPartialProfit защищает метрику сделки:
// частичная фиксация должна входить в ReturnPct итоговой сделки, а не теряться
// в агрегате и не искажать Monte Carlo.
func TestBasketScaleOutTradeReturnIncludesPartialProfit(t *testing.T) {
	prices := []float64{100, 120, 110, 90, 90}
	start := time.Date(2025, 1, 1, 10, 0, 0, 0, msk)
	stocks := []BasketStock{{Ticker: "SBER", Lot: 1, Candles: mkCandles(prices, start)}}
	res := RunBasket(alwaysBuyC{}, stocks, BasketParams{
		Initial:    100_000,
		MinStopPct: 0.05,
		TakeProfit: true,
		ScaleOut:   true,
		ScaleFirst: 0.5,
		Risk:       risk.Config{MaxPosShare: 1, PerTradeRisk: 1},
	})
	if len(res.Trades) != 1 {
		t.Fatalf("ожидали одну итоговую сделку после частичной фиксации, got %+v", res.Trades)
	}
	if res.Trades[0].ReturnPct <= 0 {
		t.Fatalf("ReturnPct должен включать прибыль первой части, got %.2f%%: %+v",
			res.Trades[0].ReturnPct, res.Trades[0])
	}
}

// holdShort открывает шорт на первом баре и держит его, чтобы проверить ребаланс.
type holdShort struct{}

func (holdShort) SignalCandles(cs []strategy.Candle) (strategy.Signal, string) {
	if len(cs) == 1 {
		return strategy.Sell, "шорт"
	}
	return strategy.Hold, ""
}

func (holdShort) ScoreCandles(cs []strategy.Candle) float64 {
	if len(cs) == 0 {
		return 0
	}
	return -1
}

// TestBasketRebalanceUsesShortShareLimit проверяет, что перевес шорта триммится
// по MaxShortShare, а не по более широкому лимиту длинных позиций.
func TestBasketRebalanceUsesShortShareLimit(t *testing.T) {
	start := time.Date(2025, 1, 1, 10, 0, 0, 0, msk)
	candles := mkCandles([]float64{100, 200, 200, 200}, start)
	stocks := []BasketStock{{Ticker: "SBER", Lot: 1, Candles: candles}}
	base := BasketParams{
		Initial:    100_000,
		Short:      true,
		Leverage:   1,
		Rebalance:  true,
		TrimThresh: 1,
		Risk:       risk.Config{PerTradeRisk: 1, MaxPosShare: 1, MaxShortShare: 0.05, ShortLeverage: 1},
		BuyBias:    0,
		SellBias:   0,
	}
	capped := RunBasket(holdShort{}, stocks, base)
	uncapped := RunBasket(holdShort{}, stocks, func() BasketParams {
		p := base
		p.Risk.MaxShortShare = 1
		return p
	}())
	if len(capped.Trades) != 1 || len(uncapped.Trades) != 1 {
		t.Fatalf("ожидали по одному шорту: capped=%+v uncapped=%+v", capped.Trades, uncapped.Trades)
	}
	// Маржа открытого шорта — прямая проверка объема: отдельный лимит шорта
	// ограничивает его сильнее, чем общий лимит длинной позиции.
	if capped.Trades[0].Margin >= uncapped.Trades[0].Margin {
		t.Fatalf("MaxShortShare должен ограничить объем шорта: capped=%.2f uncapped=%.2f",
			capped.Trades[0].Margin, uncapped.Trades[0].Margin)
	}
}

// finalBuyC подает Buy только на последнем баре истории.
type finalBuyC struct{ total int }

func (s finalBuyC) SignalCandles(cs []strategy.Candle) (strategy.Signal, string) {
	if len(cs) == s.total {
		return strategy.Buy, "финальный сигнал"
	}
	return strategy.Hold, ""
}

func (s finalBuyC) ScoreCandles(cs []strategy.Candle) float64 {
	if len(cs) == s.total {
		return 1
	}
	return 0
}

// TestBasketDoesNotExecuteFinalBarSignal защищает от скрытого lookahead:
// сигнал по close последнего бара не должен исполняться этим же close.
func TestBasketDoesNotExecuteFinalBarSignal(t *testing.T) {
	start := time.Date(2025, 1, 1, 10, 0, 0, 0, msk)
	stocks := []BasketStock{{Ticker: "SBER", Lot: 1, Candles: mkCandles([]float64{100, 110}, start)}}
	res := RunBasket(finalBuyC{total: 2}, stocks, BasketParams{
		Initial: 100_000,
		Risk:    risk.Config{MaxPosShare: 1, PerTradeRisk: 1},
		BuyBias: 0, SellBias: 0,
	})
	if res.Full.Trades != 0 {
		t.Fatalf("финальный сигнал не должен открывать сделку, trades=%+v", res.Trades)
	}
	if math.Abs(res.Full.Capital-100_000) > 1e-9 {
		t.Fatalf("финальный сигнал не должен менять капитал, got %.2f", res.Full.Capital)
	}
}

// TestBasketShortScaleOutLeavesRemainder защищает каскадный тейк для шорта:
// первая часть закрывается, но остаток должен продолжать работать, а не
// закрываться целиком из-за неверного знака targetQty.
func TestBasketShortScaleOutLeavesRemainder(t *testing.T) {
	start := time.Date(2025, 1, 1, 10, 0, 0, 0, msk)
	// Шорт по ~100; первое касание тейка (90), возврат к 95, затем стоп по 99.9.
	candles := []moex.Candle{
		{Begin: start, Open: 100, Close: 100, High: 100, Low: 100, Volume: 1_000_000},
		{Begin: start.Add(time.Hour), Open: 100, Close: 89, High: 100, Low: 89, Volume: 1_000_000},
		{Begin: start.Add(2 * time.Hour), Open: 89, Close: 95, High: 95, Low: 89, Volume: 1_000_000},
		{Begin: start.Add(3 * time.Hour), Open: 95, Close: 99, High: 99, Low: 95, Volume: 1_000_000},
		{Begin: start.Add(4 * time.Hour), Open: 99, Close: 99, High: 99, Low: 99, Volume: 1_000_000},
	}
	stocks := []BasketStock{{Ticker: "SBER", Lot: 1, Candles: candles}}
	res := RunBasket(sellThenBuyC{nSell: 3}, stocks, BasketParams{
		Initial:    100_000,
		Short:      true,
		Leverage:   1,
		MinStopPct: 0.005,
		TakeProfit: true,
		ScaleOut:   true,
		ScaleFirst: 0.5,
		Trailing:   true,
		Risk:       risk.Config{PerTradeRisk: 1, MaxShortShare: 1, ShortLeverage: 1},
		BuyBias:    0,
		SellBias:   0,
	})
	if len(res.Trades) != 1 {
		t.Fatalf("ожидали одну итоговую шорт-сделку, got %+v", res.Trades)
	}
	// При ошибке прежней логики вся позиция закрывалась на первом тейке и
	// вторая фаза (возврат к 95) терялась. Теперь частичная фиксация оставляет остаток.
	if res.Full.Capital <= 100_000 {
		t.Fatalf("каскадный тейк шорта должен зафиксировать прибыль, capital=%.2f", res.Full.Capital)
	}
}

func TestMomUp(t *testing.T) {
	// Восходящий ряд: цена > SMA(30), SMA растёт, EMA(10) > EMA(30) → true.
	var up []float64
	x := 100.0
	for i := 0; i < 60; i++ {
		up = append(up, x)
		x += 1.0
	}
	if !momUp(up) {
		t.Fatalf("ожидали MomUp=true на восходящем ряде")
	}
	// Нисходящий ряд: цена ниже SMA(30), EMA(10) < EMA(30) → false.
	var down []float64
	x = 200.0
	for i := 0; i < 60; i++ {
		down = append(down, x)
		x -= 1.0
	}
	if momUp(down) {
		t.Fatalf("ожидали MomUp=false на нисходящем ряде")
	}
	// Недостаток данных → true (гейт не блокирует).
	if !momUp([]float64{100, 101, 102}) {
		t.Fatalf("при недостатке данных MomUp должен быть true")
	}
}

func TestBreadthOK(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	stock := func(start float64, change float64, interval int) BasketStock {
		s := BasketStock{IntervalMinutes: interval}
		for i := 0; i < 30; i++ {
			price := start + float64(i)*change
			s.Candles = append(s.Candles, entryCausalCandle(at.Add(time.Duration(i*interval)*time.Minute), price, price))
		}
		return s
	}
	decision := at.Add(30 * time.Minute)
	up := stock(100, 1, 1)
	down := stock(200, -1, 1)
	if !breadthOK([]BasketStock{up, up}, decision, .5) {
		t.Fatalf("ожидали true при всей восходящей корзине")
	}
	if breadthOK([]BasketStock{down, down, up}, decision, .5) {
		t.Fatalf("ожидали false при 1/3 бумаг выше тренда")
	}
	if !breadthOK(nil, decision, .5) {
		t.Fatalf("пустая корзина не должна блокировать входы")
	}

	slow := stock(200, -1, 5)
	bar := &slow.Candles[29]
	bar.Close = 220
	// The newest M5 cannot count just because it opened before the decision.
	cutoff := bar.Begin.Add(5 * time.Minute)
	stocks := []BasketStock{slow, up}
	if breadthOK(stocks, cutoff.Add(-time.Minute), 1) || !breadthOK(stocks, cutoff, 1) {
		t.Fatal("M5 entered the breadth snapshot before its close or remained missing at the close")
	}
}

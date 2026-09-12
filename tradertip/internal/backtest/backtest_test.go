package backtest

import (
	"math"
	"testing"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

// uptrendStrategy — тривиальная стратегия «всегда покупать», для детерминированных
// тестов на синтетическом тренде.
type alwaysBuy struct{}

func (alwaysBuy) Signal([]float64) (strategy.Signal, string) { return strategy.Buy, "всегда" }

// alwaysSell — стратегия «всегда продавать»: открывает шорт по самой первой свече
// (Score<0), т.е. идеальный вход в начале падения.
type alwaysSell struct{}

func (alwaysSell) Signal([]float64) (strategy.Signal, string) { return strategy.Sell, "всегда" }

// TestSimulateShortSellProfit — на падающем рынке с included Short стратегия «всегда
// продавать» должна открыть шорт и заработать на снижении цены. Без Short сделок нет.
func TestSimulateShortSellProfit(t *testing.T) {
	candles := dailyCandles(100, -1, 30) // 100 → 71 падение
	with := Run(alwaysSell{}, candles, Params{Initial: 100_000, Short: true, Leverage: 1.5})
	if with.Full.Trades == 0 {
		t.Fatalf("с шортами должны быть сделки, got 0")
	}
	if with.Full.Capital <= 100_000 {
		t.Fatalf("на падении шорт должен дать прибыль, capital=%.2f", with.Full.Capital)
	}
	got := with.Full.TotalRetPct
	if got <= 0 {
		t.Fatalf("доходность шорта на падении должна быть положительной, got %.2f%%", got)
	}
	// Все сделки — шорты.
	for _, tr := range with.Trades {
		if !tr.Short {
			t.Fatalf("все сделки должны быть помечены как шорт, got %+v", tr)
		}
	}
	// Без разрешения шортов «всегда продавать» не даёт сделок (лонгом торговали бы на покупку).
	without := Run(alwaysSell{}, candles, Params{Initial: 100_000})
	if without.Full.Trades != 0 {
		t.Fatalf("без шортов и без Buy-сигналов сделок быть не должно, got %d", without.Full.Trades)
	}
}

// TestSimulateShortLosing — шорт в убыток: вход по высокому (Sell), затем рост цены
// и покрытие (Buy) дороже входа → P/L<0.
func TestSimulateShortLosing(t *testing.T) {
	// Sell-окно на 3 первых барах (вход по 100), затем резкий рост и Buy (покрытие дороже).
	prices := []float64{100, 99, 98, 150, 160, 170, 180}
	candles := make([]moex.Candle, len(prices))
	tm := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	for i, p := range prices {
		candles[i] = moex.Candle{Close: p, Begin: tm}
		tm = tm.AddDate(0, 0, 1)
	}
	s := sellThenBuy{nSell: 3}
	rep := Run(s, candles, Params{Initial: 100_000, Short: true, Intraday: false, Leverage: 1})
	if rep.Full.Capital >= 100_000 {
		t.Fatalf("шорт, покрытый дороже входа, должен дать убыток, capital=%.2f", rep.Full.Capital)
	}
}

// sellThenBuy — Sell первые nSell баров, дальше Buy (для теста покрытия шорта).
type sellThenBuy struct{ nSell int }

func (s sellThenBuy) Signal(prices []float64) (strategy.Signal, string) {
	if len(prices) <= s.nSell {
		return strategy.Sell, "коротко"
	}
	return strategy.Buy, "покрытие"
}

// TestCollectTradesUsesExecutionCosts защищает список сделок для Monte Carlo от
// расхождения с основным прогоном: вход тоже должен быть по fill-цене, а шорт —
// с комиссиями и маржой.
func TestCollectTradesUsesExecutionCosts(t *testing.T) {
	cost := execution.CostModel{CommissionPct: 0.01, SpreadPct: 0.01, SlippagePct: 0.01}

	longTrades := collectTrades(alwaysBuy{}, dailyCandles(100, 10, 2), Params{Cost: cost})
	if len(longTrades) != 1 {
		t.Fatalf("ожидали одну лонг-сделку, got %+v", longTrades)
	}
	entry := 100 * 1.02
	exit := 110 * 0.98
	want := ((exit*0.99)/(entry*1.01) - 1) * 100
	if math.Abs(longTrades[0].ReturnPct-want) > 1e-9 {
		t.Fatalf("лонг ReturnPct=%.6f, ожидали %.6f", longTrades[0].ReturnPct, want)
	}

	shortTrades := collectTrades(alwaysSell{}, dailyCandles(100, -10, 2), Params{Cost: cost, Short: true, Leverage: 2})
	if len(shortTrades) != 1 || !shortTrades[0].Short {
		t.Fatalf("ожидали одну шорт-сделку, got %+v", shortTrades)
	}
	entry = 100 * 0.98
	exit = 90 * 1.02
	want = (entry*0.99 - exit*1.01) / (entry / 2) * 100
	if math.Abs(shortTrades[0].ReturnPct-want) > 1e-9 {
		t.Fatalf("шорт ReturnPct=%.6f, ожидали %.6f", shortTrades[0].ReturnPct, want)
	}
}

func dailyCandles(start float64, step float64, n int) []moex.Candle {
	out := make([]moex.Candle, n)
	t := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	price := start
	for i := 0; i < n; i++ {
		out[i] = moex.Candle{Close: price, Begin: t}
		price += step
		t = t.AddDate(0, 0, 1)
	}
	return out
}

func TestRunUptrendProfit(t *testing.T) {
	// Чистый восходящий тренд 100 → 200 за 100 дней: всегдаBuy должен дать прибыль.
	candles := dailyCandles(100, 1, 100)
	rep := Run(alwaysBuy{}, candles, Params{Initial: 100_000, Cost: execution.CostModel{CommissionPct: 0.001}})
	if rep.Full.Capital <= 100_000 {
		t.Fatalf("на чистом тренде капитал должен расти, got %.2f", rep.Full.Capital)
	}
	if rep.Full.Trades == 0 {
		t.Fatal("должна быть хотя бы одна сделка")
	}
	if !(rep.Full.MaxDrawdown >= 0 && rep.Full.MaxDrawdown < 1) {
		t.Fatalf("просадка должна быть в [0,1), got %v", rep.Full.MaxDrawdown)
	}
}

type twoCycle struct{}

func (twoCycle) Signal(prices []float64) (strategy.Signal, string) {
	switch len(prices) {
	case 1, 3:
		return strategy.Buy, "вход"
	case 2, 4:
		return strategy.Sell, "выход"
	}
	return strategy.Hold, ""
}

// TestProfitFactorUsesMoney проверяет, что profit factor считается по денежному P/L,
// а не по средним процентам (это важно при изменении капитала и плече).
func TestProfitFactorUsesMoney(t *testing.T) {
	candles := dailyCandles(100, 0, 4)
	candles[1].Close = 110
	candles[2].Close = 100
	candles[3].Close = 95
	rep := Run(twoCycle{}, candles, Params{Initial: 100_000})
	if rep.Full.Trades != 2 || rep.Full.Wins != 1 {
		t.Fatalf("ожидали 2 сделки и 1 победу, got %+v", rep.Full)
	}
	if math.Abs(rep.Full.ProfitFactor-20.0/11.0) > 1e-9 {
		t.Fatalf("profit factor = %.6f, ожидали %.6f", rep.Full.ProfitFactor, 20.0/11.0)
	}
}

func TestRunEmpty(t *testing.T) {
	rep := Run(alwaysBuy{}, nil, Params{Initial: 100_000})
	if rep.Full.Capital != 100_000 {
		t.Fatal("пустой прогон не должен менять капитал")
	}
}

func TestRunHasOOS(t *testing.T) {
	candles := dailyCandles(100, 1, 200)
	rep := Run(alwaysBuy{}, candles, Params{Initial: 100_000, OOSFrac: 0.2})
	if rep.OOS.Label != "out-of-sample" || rep.OOS.Trades == 0 {
		t.Fatalf("OOS-отчёт должен быть построен, got %+v", rep.OOS)
	}
}

// intradayCandles строит внутридневные свечи: days торговых дней по perDay баров.
func intradayCandles(start, step float64, days, perDay int) []moex.Candle {
	var out []moex.Candle
	price := start
	for d := 0; d < days; d++ {
		t := time.Date(2020, 1, 1, 10, 0, 0, 0, time.UTC).AddDate(0, 0, d)
		for k := 0; k < perDay; k++ {
			out = append(out, moex.Candle{Close: price, Begin: t})
			price += step
			t = t.Add(30 * time.Minute)
		}
	}
	return out
}

func TestIntradayForceCloseAtEndOfDay(t *testing.T) {
	// 3 торговых дня по 4 свечи. alwaysBuy открывает позицию утром; внутридневной
	// режим закрывает её в конце каждого дня → по одной сделке на день.
	candles := intradayCandles(100, 1, 3, 4)
	p := Params{Initial: 100_000, Cost: execution.CostModel{CommissionPct: 0.001}, Intraday: true}
	rep := Run(alwaysBuy{}, candles, p)
	if rep.Full.Trades != 3 {
		t.Fatalf("внутридневной режим должен дать по одной сделке на день, got %d", rep.Full.Trades)
	}
	// Позиция, открытая в последней свече дня, не должна закрываться в том же баре
	// (вырожденная сделка «купил-продал» с двойной комиссией).
	// Без внутридневного режима — одна сквозная сделка на весь период.
	rep2 := Run(alwaysBuy{}, candles, Params{Initial: 100_000, Cost: execution.CostModel{CommissionPct: 0.001}})
	if rep2.Full.Trades != 1 {
		t.Fatalf("без внутридневного режима одна сделка на период, got %d", rep2.Full.Trades)
	}
}

func TestIntradayVSCountMatchesCollect(t *testing.T) {
	candles := intradayCandles(100, 1, 3, 4)
	p := Params{Initial: 100_000, Cost: execution.CostModel{CommissionPct: 0.001}, Intraday: true}
	tr := collectTrades(alwaysBuy{}, candles, p)
	if len(tr) != 3 {
		t.Fatalf("внутридневной выход должен дать по одной сделке на день, got %d", len(tr))
	}
	// Сделка не должна открываться и закрываться в одном и том же баре.
	for _, trd := range tr {
		if trd.ExitTime == trd.EntryTime {
			t.Fatalf("сделка открыта и закрыта в одном баре: %d", trd.EntryTime)
		}
	}
}

func TestEndOfDayIndices(t *testing.T) {
	candles := dailyCandles(100, 1, 5) // 5 отдельных дней
	eod := endOfDayIndices(candles)
	if len(eod) != 5 {
		t.Fatalf("ожидали 5 концов дней, got %v", eod)
	}
	for i, v := range eod {
		if v != i {
			t.Fatalf("индекс %d должен быть %d, got %d", i, i, v)
		}
	}
}

// TestMonteCarloUsesPositionMargin проверяет, что сделки на половину маржи
// влияют на equity вдвое слабее полнослизовых: иначе корзинный Monte Carlo
// завышал риск маленьких позиций.
func TestMonteCarloUsesPositionMargin(t *testing.T) {
	full := MonteCarlo([]Trade{{ReturnPct: 10}}, 100_000, 1000, 0.3, 42)
	half := MonteCarlo([]Trade{{ReturnPct: 10, Margin: 50_000}}, 100_000, 1000, 0.3, 42)
	if math.Abs(full.MedRet-10) > 1e-9 {
		t.Fatalf("полнослизовая сделка ожидалась +10%%, got %.4f%%", full.MedRet)
	}
	if math.Abs(half.MedRet-5) > 1e-9 {
		t.Fatalf("сделка на 50%% маржи ожидалась +5%%, got %.4f%%", half.MedRet)
	}
}

func TestMonteCarloDeterministicAndBounds(t *testing.T) {
	trades := make([]Trade, 40)
	for i := range trades {
		trades[i] = Trade{ReturnPct: 1.0} // все сделки +1%
	}
	mc := MonteCarlo(trades, 100_000, 5000, 0.3, 42)
	if mc.RuinPct != 0 {
		t.Fatalf("при всех прибыльных сделках сливов быть не должно, got %.2f", mc.RuinPct)
	}
	if !(mc.MCDD5 <= mc.MCDD95) {
		t.Fatalf("5-й перцентиль просадки должен быть <= 95-го: %.3f vs %.3f", mc.MCDD5, mc.MCDD95)
	}
	// Воспроизводимость при фикс. seed.
	mc2 := MonteCarlo(trades, 100_000, 5000, 0.3, 42)
	if math.Abs(mc.RuinPct-mc2.RuinPct) >= 1e-9 {
		t.Fatal("Monte Carlo должен быть воспроизводим при фикс. seed")
	}
}

// Calmar — отношение годовой доходности (CAGR) к максимальной просадке. Удвоение
// капитала за год (год. доходность 100%) при просадке 20% даёт Calmar = 5.
func TestCalmarComputed(t *testing.T) {
	got := calmar(100_000, 200_000, 252, 0.2)
	if got < 4.99 || got > 5.01 {
		t.Fatalf("calmar удвоения капитала за год при просадке 20%% ожидали ≈5, got %.3f", got)
	}
	// Просадки нет при прибыли — это лучший риск-профиль, оптимизатор должен
	// видеть его как +Inf, а не как «нулевой» результат.
	if v := calmar(100_000, 150_000, 252, 0); !math.IsInf(v, 1) {
		t.Fatalf("при нулевой просадке и прибыли calmar должен быть +Inf, got %v", v)
	}
}

// TestRunUsesSpreadAndSlippage проверяет, что одиночный прогон применяет модель
// исполнения полностью, а не только комиссию.
func TestRunUsesSpreadAndSlippage(t *testing.T) {
	candles := dailyCandles(100, 2, 80)
	zero := Run(alwaysBuy{}, candles, Params{Initial: 100_000})
	withCost := Run(alwaysBuy{}, candles, Params{
		Initial: 100_000,
		Cost:    execution.CostModel{SpreadPct: 0.005, SlippagePct: 0.005},
	})
	if zero.Full.Capital <= 100_000 {
		t.Fatalf("чистый восходящий тренд должен быть прибыльным без издержек, capital=%.2f", zero.Full.Capital)
	}
	if withCost.Full.Capital >= zero.Full.Capital {
		t.Fatalf("спред/проскальзывание должны снижать результат: zero=%.2f, withCost=%.2f",
			zero.Full.Capital, withCost.Full.Capital)
	}
}

// TestRunBuyHoldUsesFirstCandle проверяет, что база Buy&Hold берётся от первого
// доступного закрытия, а не от первой рекомендации после прогрева индикаторов.
func TestRunBuyHoldUsesFirstCandle(t *testing.T) {
	candles := dailyCandles(100, 1, 4)
	rep := Run(alwaysBuy{}, candles, Params{Initial: 100_000})
	if diff := math.Abs(rep.Full.BuyHoldPct - 3.0); diff > 1e-9 {
		t.Fatalf("Buy&Hold = %.4f%%, ожидали 3.0000%%", rep.Full.BuyHoldPct)
	}
}

// TestOOSWarmupAndBaseline проверяет два важных свойства OOS:
// индикаторы получают прогрев до cut, но Buy&Hold считается от первого OOS-бара.
func TestOOSWarmupAndBuyHoldStart(t *testing.T) {
	candles := dailyCandles(100, 1, 200)
	rep := Run(alwaysBuy{}, candles, Params{Initial: 100_000, OOSFrac: 0.2})
	// cut = 160, цена на первом OOS-баре = 260, финал = 299.
	want := (299.0/260.0 - 1) * 100
	if diff := math.Abs(rep.OOS.BuyHoldPct - want); diff > 1e-9 {
		t.Fatalf("OOS Buy&Hold = %.4f%%, ожидали %.4f%%", rep.OOS.BuyHoldPct, want)
	}
	if rep.OOS.Trades == 0 {
		t.Fatal("после прогрева OOS должен торговать")
	}
}

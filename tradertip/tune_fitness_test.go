package main

import (
	"math"
	"testing"

	"tradertip/internal/backtest"
)

func TestFitnessZeroTrades(t *testing.T) {
	cfg := defaultFitCfg()
	res := &backtest.BasketResult{}
	out := fitnessOf(res, 10_000_000, nil, "", cfg)
	if out.Valid || out.Fitness != FitInvalid {
		t.Fatalf("прогон без сделок должен быть невалидным с FitInvalid, got %+v", out)
	}
	if out.Reason == "" {
		t.Fatal("должна быть причина невалидности")
	}
}

func TestFitnessValidity(t *testing.T) {
	cfg := defaultFitCfg()
	dayOf := func(tr backtest.Trade) string { return tr.Ticker } // заглушка-дата
	mk := func(n int, pnl float64, dd float64) *backtest.BasketResult {
		res := &backtest.BasketResult{Trades: make([]backtest.Trade, n)}
		for i := range res.Trades {
			res.Trades[i] = backtest.Trade{ReturnPct: 0.5, Margin: 200_000, Ticker: "2026-01-05"}
		}
		// dd подменяем через отчёт (структура BasketResult.Full).
		res.Full.MaxDrawdown = dd
		return res
	}
	// Валидный: 60 сделок × +0.5% от 200 000 ₽ = +1000 ₽/сделку, DD 2%.
	out := fitnessOf(mk(60, 1000, 0.02), 10_000_000, dayOf, "", cfg)
	if !out.Valid || out.N != 60 || math.Abs(out.Expect-1000) > 1e-6 {
		t.Fatalf("валидный прогон испорчен: %+v", out)
	}
	want := 1000 * math.Sqrt(60)
	if math.Abs(out.Fitness-want) > 1e-6 {
		t.Fatalf("fitness = %v, хочу %v (DD 2%% < DD_SOFT 3%% — без штрафа)", out.Fitness, want)
	}
	// Мало сделок — невалидно.
	if out := fitnessOf(mk(30, 1000, 0.02), 10_000_000, dayOf, "", cfg); out.Valid {
		t.Fatalf("30 сделок < N_MIN 50 не должно быть валидным: %+v", out)
	}
	// Просадка выше жёсткого капа — невалидно при любом P/L.
	if out := fitnessOf(mk(60, 1000, 0.06), 10_000_000, dayOf, "", cfg); out.Valid {
		t.Fatalf("DD 6%% > DD_MAX 5%% не должно быть валидным: %+v", out)
	}
	// Штраф за DD между мягким и жёстким: DD 4.5% → excess 1.5%.
	out = fitnessOf(mk(60, 1000, 0.045), 10_000_000, dayOf, "", cfg)
	lambda := 40 * 1000 / (0.03 * 10_000_000)
	want = 1000*math.Sqrt(60) - lambda*0.015*10_000_000
	if math.Abs(out.Fitness-want) > 1e-6 {
		t.Fatalf("штраф DD: fitness=%v, хочу %v", out.Fitness, want)
	}
}

// TestFitnessLambdaCalibration — калибровка штрафа: DD = DD_SOFT·1.5 эквивалентен
// потере 20 сделок ожидания.
func TestFitnessLambdaCalibration(t *testing.T) {
	cfg, initial := defaultFitCfg(), 10_000_000.0
	lambda := lambdaOf(cfg, initial)
	penalty := lambda * (0.5 * 0.03) * initial // превышение мягкого порога в 1.5 раза
	if math.Abs(penalty-20*1000) > 1e-6 {
		t.Fatalf("штраф при DD_SOFT×1.5 = %v, хочу 20×expect = %v", penalty, 20*1000)
	}
}

func TestFitnessDayLossAndTest(t *testing.T) {
	cfg := defaultFitCfg()
	dayOf := func(tr backtest.Trade) string { return tr.Ticker }
	mk := func() *backtest.BasketResult {
		res := &backtest.BasketResult{Trades: make([]backtest.Trade, 60)}
		for i := range res.Trades {
			res.Trades[i] = backtest.Trade{ReturnPct: 0.5, Margin: 200_000, Ticker: "2026-01-05"}
		}
		res.Full.MaxDrawdown = 0.02
		return res
	}
	// 60 сделок в один день по −0.5% от 200к = −100к = 1% портфеля: выше дефолта
	// 3% нет, поэтому лимит задаём явно (проверка механики, не дефолта).
	cfgLoss := defaultFitCfg()
	cfgLoss.DailyLossMax = 0.005
	res := mk()
	for i := range res.Trades {
		res.Trades[i].ReturnPct = -0.5
	}
	if out := fitnessOf(res, 10_000_000, dayOf, "", cfgLoss); out.Valid {
		t.Fatalf("дневной убыток 1%% > 0.5%% должен отбраковывать: %+v", out)
	}
	// Тестовое окно: 10 сделок после cutDay < NMinTest 15.
	res = mk()
	for i := range res.Trades {
		if i < 50 {
			res.Trades[i].Ticker = "2026-01-04"
		}
	}
	out := fitnessOf(res, 10_000_000, dayOf, "2026-01-05", cfg)
	if out.Valid || out.NTest != 10 {
		t.Fatalf("тестовое окно должно отбраковывать (NTest=%d): %+v", out.NTest, out)
	}
}

func TestQuantileOf(t *testing.T) {
	sorted := []float64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}
	cases := []struct {
		q    float64
		want float64
	}{
		{0, 1}, {1, 10}, {0.5, 5.5}, {0.9, 9.1}, {0.1, 1.9},
	}
	for _, c := range cases {
		if got := quantileOf(sorted, c.q); math.Abs(got-c.want) > 1e-9 {
			t.Fatalf("quantile(%v) = %v, хочу %v", c.q, got, c.want)
		}
	}
	// Квантиль 90% на 100 точках 1..100 = 90.1
	var arr []float64
	for i := 1; i <= 100; i++ {
		arr = append(arr, float64(i))
	}
	if got := quantileOf(arr, 0.9); math.Abs(got-90.1) > 1e-9 {
		t.Fatalf("quantile 0.9 = %v, хочу 90.1", got)
	}
}

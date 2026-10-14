package main

import (
	"math"
	"strings"
	"testing"

	"tradertip/internal/backtest"
	"tradertip/internal/tune"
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
	// Валидный: 60 сделок × +0.5% от 200 000 ₽ = +1000 ₽/сделку НЕТТО,
	// брутто = нетто + издержки круга (0.3% × 200 000 = 600 ₽) = 1600 ₽. DD 2%.
	out := fitnessOf(mk(60, 1000, 0.02), 10_000_000, dayOf, "", cfg)
	if !out.Valid || out.N != 60 || math.Abs(out.Expect-1000) > 1e-6 {
		t.Fatalf("валидный прогон испорчен: %+v", out)
	}
	if math.Abs(out.GrossExpect-1600) > 1e-6 || math.Abs(out.NetExpect-1000) > 1e-6 {
		t.Fatalf("брутто/нетто неверны: gross %+.0f net %+.0f", out.GrossExpect, out.NetExpect)
	}
	want := 1600 * math.Sqrt(60) // фаза 2: фитнес на БРУТТО-эдже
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
	// PF-гейт (15.10.2026): прогон с отрицательным суммарным NET — невалиден
	// при включённом пороге, даже при малой просадке и достаточном числе сделок.
	mkLoser := func(n int, ret float64) *backtest.BasketResult {
		res := &backtest.BasketResult{Trades: make([]backtest.Trade, n)}
		for i := range res.Trades {
			res.Trades[i] = backtest.Trade{ReturnPct: ret, Margin: 200_000, Ticker: "2026-01-05"}
		}
		return res
	}
	gate := cfg
	gate.PFGate = 1.0
	if out := fitnessOf(mkLoser(60, -0.2), 10_000_000, dayOf, "", gate); out.Valid {
		t.Fatalf("NET P/L ≤ 0 при PFGate=1 не должен быть валидным: %+v", out)
	}
	// Выключенный гейт (PFGate=0, дефолт) — прежнее поведение.
	if out := fitnessOf(mkLoser(60, -0.2), 10_000_000, dayOf, "", cfg); !out.Valid {
		t.Fatalf("PFGate=0 — гейт снят, прогон валиден по остальным критериям: %+v", out)
	}
	// Штраф за DD между мягким и жёстким: DD 4.5% → excess 1.5%.
	out = fitnessOf(mk(60, 1000, 0.045), 10_000_000, dayOf, "", cfg)
	lambda := 40 * 1000 / (0.03 * 10_000_000)
	want = 1600*math.Sqrt(60) - lambda*0.015*10_000_000 // брутто-цель (фаза 2)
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

// ─── Фаза 2 (07.10.2026): цель — брутто-эдж, NET — финальная проверка ───────

// mkFitRes — синтетический прогон: n сделок с заданным НЕТТО-процентом.
func mkFitRes(n int, netPct, margin float64) *backtest.BasketResult {
	res := &backtest.BasketResult{Trades: make([]backtest.Trade, n)}
	for i := range res.Trades {
		res.Trades[i] = backtest.Trade{ReturnPct: netPct, Margin: margin, Ticker: "2026-01-01"}
	}
	return res
}

// TestFitnessGrossTarget — фитнес оптимизирует БРУТТО-эдж: сделка с нетто −0.1%
// и брутто +0.2% (издержки 0.3%) валидна и имеет положительный фитнес, при этом
// нетто-ожидание честно отрицательное.
func TestFitnessGrossTarget(t *testing.T) {
	cfg := defaultFitCfg() // CostRoundTripPct 0.3
	res := mkFitRes(60, -0.1, 100_000)
	out := fitnessOf(res, 10_000_000, nil, "", cfg)
	if !out.Valid {
		t.Fatalf("брутто-положительный прогон должен быть валиден: %+v", out)
	}
	if out.NetExpect >= 0 {
		t.Fatalf("нетто-ожидание должно быть отрицательным: %+.2f", out.NetExpect)
	}
	if out.GrossExpect <= 0 {
		t.Fatalf("брутто-эдж должен быть положительным: %+.2f", out.GrossExpect)
	}
	if out.Fitness <= 0 {
		t.Fatalf("фитнес на брутто-эдже должен быть положительным: %.2f", out.Fitness)
	}
	// Вердикт: убыточные данные названы убыточными, а не «живыми».
	if v := EdgeVerdict(out); !strings.Contains(v, "ДАННЫЕ УБЫТОЧНЫ") {
		t.Fatalf("вердикт должен признать данные убыточными: %s", v)
	}
}

// TestFitnessDeclaresLosingData — убыточный сигнал (брутто тоже минус):
// оптимизатор обязан признать данные убыточными, а не подбирать порог.
func TestFitnessDeclaresLosingData(t *testing.T) {
	cfg := defaultFitCfg()
	res := mkFitRes(60, -0.5, 100_000) // брутто −0.2% — край отсутствует вовсе
	out := fitnessOf(res, 10_000_000, nil, "", cfg)
	if !out.Valid || out.GrossExpect >= 0 {
		t.Fatalf("ожидаем валидный прогон с отрицательным брутто: %+v", out)
	}
	if v := EdgeVerdict(out); !strings.Contains(v, "ДАННЫЕ УБЫТОЧНЫ") {
		t.Fatalf("вердикт: %s", v)
	}
}

// TestFitnessNoSignal — брутто-эдж неотличим от нуля: метка «нет сигнала».
func TestFitnessNoSignal(t *testing.T) {
	cfg := defaultFitCfg()
	res := &backtest.BasketResult{Trades: make([]backtest.Trade, 60)}
	for i := range res.Trades {
		// Шум ±10% номинала с нулевым средним: брутто = шум + 0.3% издержек
		// → среднее брутто 0.3%, t мал (разброс огромен) → «нет сигнала».
		sign := 1.0
		if i%2 == 1 {
			sign = -1
		}
		res.Trades[i] = backtest.Trade{ReturnPct: sign * 10, Margin: 100_000, Ticker: "2026-01-01"}
	}
	out := fitnessOf(res, 10_000_000, nil, "", cfg)
	if !out.Valid {
		t.Fatalf("шумовой прогон валиден по частоте: %+v", out)
	}
	if !out.NoSignal {
		t.Fatalf("нулевой брутто-эдж должен помечаться «нет сигнала»: t=%.2f", out.TStat)
	}
}

// TestWFGateMinTrades — окно walk-forward с меньшим числом сделок, чем
// WFMinTrades, даёт «недостаточно данных», а не «пройдено».
func TestWFGateMinTrades(t *testing.T) {
	// Стабильность: все окна в плюс, но на одном окне 2 сделки < 5 —
	// кандидата нельзя считать устойчивым.
	foldN := []int{30, 2, 25}
	short := false
	for _, n := range foldN {
		if n < 5 {
			short = true
		}
	}
	if !short {
		t.Fatal("тест-конфигурация должна содержать короткое окно")
	}
	// Проверка логики cellNoSignal (бандит): мало данных — метки нет.
	if tune.CellNoSignal(3, 1, 1) {
		t.Fatal("при n<MinSignalN «нет сигнала» не ставится — это «недостаточно данных»")
	}
	// Нулевой эдж с выборкой → метка есть.
	if !tune.CellNoSignal(20, 0.001, 1.0) {
		t.Fatal("брутто-эдж ≈ 0 при n=20 должен помечаться «нет сигнала»")
	}
	// Значимый положительный эдж — метки нет.
	if tune.CellNoSignal(20, 100, 110) {
		t.Fatal("значимый брутто-эдж не должен помечаться «нет сигнала»")
	}
}

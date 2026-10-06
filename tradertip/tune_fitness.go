package main

import (
	"fmt"
	"math"

	"tradertip/internal/backtest"
)

// Фитнес валидных прогонов (06.10.2026, переработка автонастройки).
// Дефект прежнего отбора: лучшим признавался прогон с 0 сделок («0 убытка лучше
// −74 712 ₽»). Теперь прогон без сделок — худший возможный и в топ не попадает
// никогда; валидность проверяется до сравнения.

// FitCfg — пороги валидности и штрафы (файл data/tune/optimizer.json).
type FitCfg struct {
	NMin            int     `json:"n_min"`             // мин. сделок на периоде оптимизации
	NMinTest        int     `json:"n_min_test"`        // мин. сделок в тестовом окне
	DDMax           float64 `json:"dd_max"`            // жёсткий кап просадки, доля портфеля
	DDSoft          float64 `json:"dd_soft"`           // мягкий порог (начало штрафа)
	DailyLossMax    float64 `json:"daily_loss_max"`    // кап убытка за один день, доля портфеля
	Lambda          float64 `json:"lambda"`            // штраф просадки; 0 — авто-калибровка
	LambdaRefExpect float64 `json:"lambda_ref_expect"` // ₽/сделку для калибровки Lambda
	ExpectR         bool    `json:"expect_r"`          // false — expectancy в ₽/сделку, true — в долях риска
	RiskFrac        float64 `json:"risk_frac"`         // риск на сделку (для R-метрики), доля портфеля
}

// defaultFitCfg — значения по умолчанию согласно ТЗ (opt 30 д / N_MIN 50 /
// test ≥ 15 / DD_MAX 5% / DD_SOFT 3%).
func defaultFitCfg() FitCfg {
	// Дневной лимит 3% = верх оси «дневной лимит убытка» эмуляции (жёстче —
	// все прогоны отбраковываются: эмуляция сама режет день на 1–3%).
	return FitCfg{NMin: 50, NMinTest: 15, DDMax: 0.05, DDSoft: 0.03,
		DailyLossMax: 0.03, Lambda: 0, LambdaRefExpect: 1000, ExpectR: false, RiskFrac: 0.01}
}

// FitInvalid — фитнес невалидного прогона: хуже любого валидного, в топ не попадает.
const FitInvalid = -1e18

// FitOut — результат оценки прогона.
type FitOut struct {
	Valid      bool    `json:"valid"`
	Reason     string  `json:"reason,omitempty"` // почему невалиден (для отчёта «НЕТ ВАЛИДНОЙ КОНФИГУРАЦИИ»)
	Fitness    float64 `json:"fitness"`
	Expect     float64 `json:"expect"` // средний P/L на сделку (₽ или R)
	TStat      float64 `json:"t_stat"` // mean/std·√n — значимость ожидания
	DD         float64 `json:"dd"`     // макс. просадка, доля портфеля
	N, NTest   int     // сделок всего / в тестовом окне
	MaxDayLoss float64 // худший день, доля портфеля
	PF, WinPct float64
}

// lambdaOf — калибровка штрафа: при DD = DD_SOFT·1.5 штраф должен быть
// эквивалентен потере 20 сделок ожидания (по умолчанию):
//
//	Lambda · (0.5·DD_SOFT·CAP) = 20 · ExpectRef  →  Lambda = 40·ExpectRef/(DD_SOFT·CAP).
func lambdaOf(cfg FitCfg, initial float64) float64 {
	if cfg.Lambda > 0 {
		return cfg.Lambda
	}
	ref, soft := cfg.LambdaRefExpect, cfg.DDSoft
	if ref <= 0 || soft <= 0 || initial <= 0 {
		return 0
	}
	return 40 * ref / (soft * initial)
}

// fitnessOf — оценка прогона эмуляции. dayOf — дата ВХОДА сделки (для дневного
// лимита и тестового окна; nil — обе проверки выключены); testCutDay — первый
// день тестового окна ("" — счётчик тестовых сделок не ведётся).
func fitnessOf(res *backtest.BasketResult, initial float64, dayOf func(backtest.Trade) string, testCutDay string, cfg FitCfg) FitOut {
	out := FitOut{Fitness: FitInvalid}
	if res == nil {
		out.Reason = "нет результата прогона"
		return out
	}
	n := len(res.Trades)
	out.N = n
	out.DD = res.Full.MaxDrawdown
	out.PF = res.Full.ProfitFactor
	out.WinPct = res.Full.WinRate
	if n == 0 {
		out.Reason = "0 сделок — худший возможный результат"
		return out
	}
	if n < cfg.NMin {
		out.Reason = fmt.Sprintf("сделок %d < N_MIN %d", n, cfg.NMin)
	}
	pnls := make([]float64, 0, n)
	sum := 0.0
	for _, t := range res.Trades {
		pnl := t.ReturnPct * t.Margin / 100
		sum += pnl
		pnls = append(pnls, pnl)
	}
	out.Expect = sum / float64(n)
	if cfg.ExpectR {
		risk := cfg.RiskFrac * initial
		if risk > 0 {
			out.Expect /= risk
		}
	}
	// t-статистика ожидания.
	var s2 float64
	for _, p := range pnls {
		d := p - sum/float64(n)
		s2 += d * d
	}
	if n > 1 && s2 > 0 {
		out.TStat = out.Expect / math.Sqrt(s2/float64(n-1)) * math.Sqrt(float64(n))
	}
	// Тестовое окно + дневной лимит убытка.
	if dayOf != nil {
		if testCutDay != "" && cfg.NMinTest > 0 {
			for _, t := range res.Trades {
				if d := dayOf(t); d >= testCutDay {
					out.NTest++
				}
			}
			if out.NTest < cfg.NMinTest {
				out.Reason = fmt.Sprintf("в тестовом окне %d сделок < %d", out.NTest, cfg.NMinTest)
			}
		}
		dayPnl := map[string]float64{}
		for _, t := range res.Trades {
			dayPnl[dayOf(t)] += t.ReturnPct * t.Margin / 100
		}
		for _, v := range dayPnl {
			if frac := -v / initial; frac > out.MaxDayLoss {
				out.MaxDayLoss = frac
			}
		}
		if cfg.DailyLossMax > 0 && out.MaxDayLoss > cfg.DailyLossMax {
			out.Reason = fmt.Sprintf("убыток дня %.2f%% > лимита %.2f%%", out.MaxDayLoss*100, cfg.DailyLossMax*100)
		}
	}
	if out.DD > cfg.DDMax {
		out.Reason = fmt.Sprintf("просадка %.1f%% > DD_MAX %.1f%%", out.DD*100, cfg.DDMax*100)
	}
	if out.Reason != "" {
		return out
	}
	out.Valid = true
	lambda := lambdaOf(cfg, initial)
	excess := out.DD - cfg.DDSoft
	penalty := 0.0
	if excess > 0 {
		penalty = lambda * excess * initial
	}
	out.Fitness = out.Expect*math.Sqrt(float64(n)) - penalty
	return out
}

// quantileOf — перцентиль отсортированного массива (линейная интерполяция).
func quantileOf(sorted []float64, q float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	if len(sorted) == 1 || q <= 0 {
		return sorted[0]
	}
	if q >= 1 {
		return sorted[len(sorted)-1]
	}
	pos := q * float64(len(sorted)-1)
	lo := int(pos)
	hi := lo + 1
	if hi >= len(sorted) {
		return sorted[len(sorted)-1]
	}
	return sorted[lo] + (pos-float64(lo))*(sorted[hi]-sorted[lo])
}

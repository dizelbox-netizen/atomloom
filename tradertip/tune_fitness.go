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
	// Фаза 2 (07.10.2026): цель оптимизации — БРУТТО-эдж на сделку (до издержек),
	// частота — отдельный бюджет, NET — только финальная проверка. При
	// отрицательном эдже NET-цель вырождается: оптимизатор монотонно ужесточает
	// до нуля сделок («лучший конфиг — 0 сделок»).
	CostRoundTripPct float64 `json:"cost_round_trip_pct"` // круг издержек, % номинала позиции (брутто = нетто + это)
	MinFreqWindow    int     `json:"min_freq_window"`     // мин. сделок на окно оценки (частота)
	NoSignalT        float64 `json:"no_signal_t"`         // |t| брутто-эджа ниже порога → «нет сигнала»
	// PFGate — минимальная требуемая прибыльность (15.10.2026,
	// «максимизировать прибыль»): при PFGate > 0 конфигурация с суммарным
	// NET P/L ≤ 0 невалидна, и оптимизатор либо находит прибыльную, либо
	// честно отвечает «НЕТ ВАЛИДНОЙ КОНФИГУРАЦИИ». Дефолт 0 — выкл (фаза 2
	// оптимизирует брутто-эдж); включается в optimizer.json ключом «pf_gate».
	PFGate float64 `json:"pf_gate"`
}

// defaultFitCfg — значения по умолчанию согласно ТЗ (opt 30 д / N_MIN 50 /
// test ≥ 15 / DD_MAX 5% / DD_SOFT 3%).
func defaultFitCfg() FitCfg {
	// Дневной лимит 3% = верх оси «дневной лимит убытка» эмуляции (жёстче —
	// все прогоны отбраковываются: эмуляция сама режет день на 1–3%).
	return FitCfg{NMin: 50, NMinTest: 15, DDMax: 0.05, DDSoft: 0.03,
		DailyLossMax: 0.03, Lambda: 0, LambdaRefExpect: 1000, ExpectR: false, RiskFrac: 0.01,
		CostRoundTripPct: 0.3, MinFreqWindow: 5, NoSignalT: 1.0, PFGate: 0}
}

// FitInvalid — фитнес невалидного прогона: хуже любого валидного, в топ не попадает.
const FitInvalid = -1e18

// FitOut — результат оценки прогона.
type FitOut struct {
	Valid       bool    `json:"valid"`
	Reason      string  `json:"reason,omitempty"` // почему невалиден (для отчёта «НЕТ ВАЛИДНОЙ КОНФИГУРАЦИИ»)
	Fitness     float64 `json:"fitness"`
	Expect      float64 `json:"expect"`       // средний нетто P/L на сделку (₽ или R)
	GrossExpect float64 `json:"gross_expect"` // брутто-эдж на сделку (цель оптимизации, фаза 2)
	NetExpect   float64 `json:"net_expect"`   // нетто-ожидание (финальная проверка)
	TStat       float64 `json:"t_stat"`       // mean/std·√n — значимость ожидания
	DD          float64 `json:"dd"`           // макс. просадка, доля портфеля
	N, NTest    int     // сделок всего / в тестовом окне
	MaxDayLoss  float64 // худший день, доля портфеля
	PF, WinPct  float64
	NoSignal    bool `json:"no_signal,omitempty"` // брутто-эдж статистически неотличим от нуля
}

// EdgeVerdict — честный вердикт по прогону (фаза 2): NET — финальная проверка,
// а не цель. Убыточные данные должны быть названы убыточными, а не «лучшим
// из худших».
func EdgeVerdict(out FitOut) string {
	switch {
	case !out.Valid:
		return "невалидно: " + out.Reason
	case out.NetExpect > 0 && !out.NoSignal:
		return "диагностический NET положителен; независимая статистическая проверка не выполнена"
	case out.NetExpect > 0:
		return "нет сигнала (нетто > 0, но брутто-эдж неотличим от нуля)"
	case out.GrossExpect > 0:
		return "ДАННЫЕ УБЫТОЧНЫ в проверенном прогоне: положительный gross не покрывает модельные расходы"
	default:
		return "ДАННЫЕ УБЫТОЧНЫ в проверенном прогоне: gross отрицателен; преимущество других правил этим не опровергнуто"
	}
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

func optimizerDrawdownPenalty(cfg FitCfg, initial, drawdown float64) float64 {
	excess := drawdown - cfg.DDSoft
	if excess > 0 {
		return lambdaOf(cfg, initial) * excess * initial
	}
	return 0
}

func optimizerMinimumTradesReason(count, minimum int) string {
	return fmt.Sprintf("сделок %d < N_MIN %d", count, minimum)
}

// fitnessOf — оценка одного изолированного прогона. dayOf — дата доступности исхода (для дневного
// лимита и тестового окна; nil — обе проверки выключены); testCutDay — первый
// день тестового окна ("" — счётчик тестовых сделок не ведётся).
func fitnessOf(res *backtest.BasketResult, initial float64, dayOf func(backtest.Trade) string, testCutDay string, cfg FitCfg) FitOut {
	out := FitOut{Fitness: FitInvalid}
	if res == nil {
		out.Reason = "нет результата прогона"
		return out
	}
	if res.Full.InputError != "" {
		out.Reason = res.Full.InputError
		return out
	}
	if dayOf != nil {
		for _, tr := range res.Trades {
			if dayOf(tr) == "" {
				out.Reason = "invalid or unavailable trade outcome clock"
				return out
			}
		}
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
		out.Reason = optimizerMinimumTradesReason(n, cfg.NMin)
	}
	if cfg.MinFreqWindow > 0 && n < cfg.MinFreqWindow {
		out.Reason = fmt.Sprintf("частота ниже бюджета: %d сделок на окно < %d", n, cfg.MinFreqWindow)
	}
	pnls := make([]float64, 0, n)
	gross := make([]float64, 0, n)
	sum := 0.0
	grossSum := 0.0
	for _, t := range res.Trades {
		pnl := t.ReturnPct * t.Margin / 100
		sum += pnl
		pnls = append(pnls, pnl)
		// Брутто = нетто + издержки круга (CostRoundTripPct % номинала позиции).
		g := pnl
		if cfg.CostRoundTripPct > 0 {
			g += t.Margin * cfg.CostRoundTripPct / 100
		}
		grossSum += g
		gross = append(gross, g)
	}
	out.Expect = sum / float64(n)
	out.NetExpect = out.Expect
	out.GrossExpect = grossSum / float64(n)
	if cfg.ExpectR {
		risk := cfg.RiskFrac * initial
		if risk > 0 {
			out.Expect /= risk
			out.NetExpect = out.Expect
		}
	}
	// t-статистика ожидания — по БРУТТО-значениям (цель оптимизации; фаза 2):
	// значимость ищем у эджа до издержек, NET — финальная проверка.
	var s2 float64
	for _, g := range gross {
		d := g - out.GrossExpect
		s2 += d * d
	}
	if n > 1 && s2 > 0 {
		out.TStat = out.GrossExpect / math.Sqrt(s2/float64(n-1)) * math.Sqrt(float64(n))
	}
	// «Нет сигнала»: брутто-эдж статистически неотличим от нуля (фаза 2) —
	// такая ячейка/конфигурация помечается честно, без надежды на лучшее.
	if cfg.NoSignalT > 0 && n >= cfg.MinFreqWindow && math.Abs(out.TStat) < cfg.NoSignalT {
		out.NoSignal = true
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
	// PF-гейт прибыльности (15.10.2026): при PFGate > 0 конфигурация с
	// отрицательным суммарным NET P/L невалидна — «наименее убыточный» конфиг
	// больше не выдаётся за оптимум. Дефолт 0 (выкл): фаза 2 оптимизирует
	// БРУТТО-эдж, NET-прибыльность включается в optimizer.json («pf_gate»: 1).
	if cfg.PFGate > 0 && sum <= 0 {
		out.Reason = fmt.Sprintf("суммарный NET P/L %+.0f ≤ 0 (порог прибыльности)", sum)
	}
	if out.Reason != "" {
		return out
	}
	out.Valid = true
	// Фитнес — на БРУТТО-эдже (фаза 2): частота (√n) остаётся бюджетом в той же
	// формуле, издержки в цель не входят — их проверка отдельным нетто-вердиктом.
	out.Fitness = out.GrossExpect*math.Sqrt(float64(n)) - optimizerDrawdownPenalty(cfg, initial, out.DD)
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

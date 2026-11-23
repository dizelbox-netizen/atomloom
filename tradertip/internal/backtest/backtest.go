// Пакет backtest — блок бэктестинга и валидации стратегии. Прогоняет стратегию
// по историческим (обычно многолетним дневным) свечам с учётом комиссий и
// проскальзывания, считает метрики (доходность, Buy&Hold, win rate, max drawdown,
// Sharpe, profit factor), делает out-of-sample проверку на отложенном периоде и
// Monte Carlo симуляции (сколько раз стратегия «сольёт» депозит).
package backtest

import (
	"encoding/json"
	"math"

	"tradertip/internal/execution"
	"tradertip/internal/moex"
)

// Params is retained for compile compatibility with the retired single model.
// Deprecated: pass explicit BasketStock and BasketParams to RunBasket.
type Params struct {
	Initial     float64             // стартовый капитал
	Cost        execution.CostModel // комиссии/спред/проскальзывание
	OOSFrac     float64             // доля истории, откладываемая для out-of-sample (0..1)
	MaxDrawdown float64             // «готовый» порог просадки (для справки)
	// Intraday — внутридневной режим: открытая позиция принудительно закрывается
	// на последней свече торгового дня, чтобы не тащить её через ночь.
	Intraday bool
	// HoldOvernight — если внутридневной режим включён, а значение true, то нашу
	// (единственную) бумагу разрешено держать через ночь, принудительный выход
	// не применяется.
	HoldOvernight bool
	// Short — разрешена ли маржинальная торговля/шорты: по сильной рекомендации
	// продажи (Score<0) без позиции открывается короткая позиция и покрывается к
	// закрытию дня. P/L шорта — при падении цены.
	Short bool
	// Leverage — плечо при открытии шорта (маржа = notional/Leverage). 0 → 1.
	Leverage float64
}

// Trade — одна закрытая сделка.
type Trade struct {
	EntryTime, ExitTime int
	ReturnPct           float64 // чистая доходность сделки, % (с комиссиями)
	Short               bool    // открыта как короткая позиция (шорт)
	Ticker              string  // бумага (заполняется корзинным бэктестом; в одиночном пусто)
	// Margin — маржа/вложенный капитал сделки. Для лонга это номинал, для шорта —
	// номинал/плечо. Если 0, Monte Carlo считает сделку полнослизовой (совместимость
	// со старым одиночным бэктестом).
	Margin float64
	// Score/AIStrat — балл входа и признак ИИ-входа (заполняет корзинный бэктест):
	// пер-ячеечный контрфакт грида самонастройки («Подобрать сейчас»).
	Score      float64
	AIStrat    bool
	Financials *TradeFinancials `json:",omitempty"`
}

// Report — набор метрик одного прогона.
type Report struct {
	Research          *BasketResearchInfo `json:",omitempty"`
	ResearchArtifact  json.RawMessage     `json:",omitempty"`
	Label             string              // "полный" | "out-of-sample"
	InputError        string              `json:",omitempty"` // rejected observations are not an ordinary no-trade result
	Capital           float64             // финальный капитал
	TotalRetPct       float64             // общая доходность, %
	BuyHoldPct        float64             // Buy&Hold за тот же период, %
	Trades            int
	Wins              int
	WinRate           float64 // %
	MaxDrawdown       float64 // доля (0.2 => 20%)
	Sharpe            float64 // годовая, по дневным изменениям капитала
	ProfitFactor      float64
	ProfitFactorState string  `json:",omitempty"`
	Calmar            float64 // годовая доходность (CAGR) к максимальной просадке
}

// Result — итог прогона: полный отчёт + OOS-валидация + список сделок.
type Result struct {
	Full   Report
	OOS    Report
	Trades []Trade
	// OOSTrades belongs to its own cash-funded chronological evaluation. It is
	// never concatenated with development trades into a shared-capital result.
	OOSTrades []Trade `json:",omitempty"`
}

// Deprecated: Run lacks instrument, clock and research declarations. It cannot
// represent executable MOEX positions. Use RunBasket with one BasketStock and
// explicit BasketParams; application callers must use their registered boundary.
func Run(_ interface{}, _ []moex.Candle, p Params) *Result {
	capital := p.Initial
	if !finiteBasketValue(capital) || capital < 0 {
		capital = 0
	}
	const reason = "legacy single simulation retired: use RunBasket with an explicit instrument, source clock and registered research execution"
	full := Report{Label: "rejected legacy single simulation", Capital: capital, InputError: reason,
		Research: &BasketResearchInfo{Schema: BasketResearchSchema, Mode: "BACKTEST", Model: "retired_same_close_fractional_model"}}
	oos := full
	oos.Label = "out-of-sample"
	return &Result{Full: full, OOS: oos}
}

// endOfDayIndices возвращает индексы последних свечей каждого торгового дня
// (в хронологическом порядке). При дневных свечах каждая свеча — отдельный день.
func endOfDayIndices(candles []moex.Candle) []int {
	var out []int
	var lastDay string
	for i, c := range candles {
		d := c.Begin.Format("2006-01-02")
		if d != lastDay {
			if i > 0 {
				out = append(out, i-1) // закрываем предыдущий день его последней свечой
			}
			lastDay = d
		}
	}
	if len(candles) > 0 {
		out = append(out, len(candles)-1) // последняя свеча истории
	}
	return out
}

// roe — доходность сделки на капитал (с учётом комиссии на вход и выход).
func roe(entry, exit, commission float64) float64 {
	costIn := entry * (1 + commission)
	proceeds := exit * (1 - commission)
	return (proceeds/costIn - 1) * 100
}

func sharpe(logRets []float64) float64 {
	if len(logRets) < 2 {
		return 0
	}
	m := 0.0
	for _, r := range logRets {
		m += r
	}
	m /= float64(len(logRets))
	v := 0.0
	for _, r := range logRets {
		d := r - m
		v += d * d
	}
	std := math.Sqrt(v / float64(len(logRets)-1))
	if std <= 0 {
		return 0
	}
	return m / std * math.Sqrt(252)
}

func ratio(profit, loss float64) float64 {
	if loss <= 0 {
		if profit > 0 {
			return math.Inf(1)
		}
		return 0
	}
	return profit / loss
}

// calmar считает отношение годовой доходности (CAGR) к максимальной просадке.
// bars — число свечей; годы аппроксимируем как bars/252 (торговых дней в году).
func calmar(initial, final float64, bars int, maxDD float64) float64 {
	if initial <= 0 || final <= 0 || bars <= 0 {
		return 0
	}
	// Профит без просадки — лучший риск-скорректированный результат. Возвращаем
	// +Inf, чтобы оптимизатор не предпочитал ему конечный Calmar с просадкой.
	if maxDD <= 0 {
		if final > initial {
			return math.Inf(1)
		}
		return 0
	}
	years := float64(bars) / 252
	if years <= 0 {
		return 0
	}
	cagr := math.Pow(final/initial, 1/years) - 1
	return cagr / maxDD
}

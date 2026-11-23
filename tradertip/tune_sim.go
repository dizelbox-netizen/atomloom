// Offline --tune-sim-days research uses local observations, accepted basket
// attempts and settled accounting. Complete reports are stored under
// data/tune/simulation-reports: one immutable bundle and one durable selection.
// The legacy flat files are retained as legacy input, never overwritten by a
// new report. ContextSource=sim remains excluded from live learning/release.

package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

const simRawRoot = "ai_strategy_data/raw"

// simDayCandles — 1-минутные raw-бары тикера, агрегированные в 5-минутные свечи.
func simDayCandles(ticker string, days int) []moex.Candle {
	return simDayCandlesFrom(simRawRoot, ticker, days)
}

func simDayCandlesFrom(root, ticker string, days int) []moex.Candle {
	bars, _ := loadSimulationCandles(context.Background(), root, ticker, days, time.Now())
	return bars
}

// simHistory — сводка для карточки «По истории (симуляция)» на /auto-tune.
type simHistory struct {
	Window           *tuneSimulationWindow           `json:"window,omitempty"`
	Evaluation       *backtest.BasketEvaluationAudit `json:"evaluation,omitempty"`
	Error            string                          `json:"error,omitempty"`
	PublicationID    string                          `json:"publicationId,omitempty"`
	PublicationState string                          `json:"publicationState,omitempty"`
	Status           string                          `json:"status,omitempty"`
	InitialCapital   float64                         `json:"initialCapital,omitempty"`
	Research         *backtest.BasketResearchInfo    `json:"research,omitempty"`
	Attempt          *backtest.BasketAttempt         `json:"attempt,omitempty"`
	BuiltAt          string                          `json:"builtAt"`
	From             string                          `json:"from"` // первый торговый день в прогоне
	To               string                          `json:"to"`   // последний
	Days             int                             `json:"days"` // торговых дней
	Trades           int                             `json:"trades"`
	PnL              float64                         `json:"pnl"` // NET P/L fully closed lifecycles, RUB
	PF               *float64                        `json:"pf"`  // undefined ratios remain null
	PFState          string                          `json:"pfState"`
	Win              float64                         `json:"win"`      // % прибыльных
	MaxDD            float64                         `json:"maxDD"`    // просадка кривой дневных P/L, ₽
	WindowsN         int                             `json:"windowsN"` // скользящих 20-дневных окон
	OkPct            float64                         `json:"okPct"`    // % окон с P/L≥0 и PF≥1 («окупается»)
	Median           float64                         `json:"median"`   // медианный P/L окна, ₽
	WorstPnl         float64                         `json:"worstPnl"` // худшее окно, ₽
	WorstPF          *float64                        `json:"worstPF"`
	WorstPFState     string                          `json:"worstPFState"`
	Daily            []simDay                        `json:"daily"` // кривая по дням (для графика, если понадобится)
	FinalCapital     float64                         `json:"finalCapital"`
	Cash             float64                         `json:"cash"`
	EquityReturnPct  float64                         `json:"equityReturnPct"`
	EquityMaxDDPct   float64                         `json:"equityMaxDDPct"`
	Accounting       backtest.BasketAccounting       `json:"accounting"`
	OpenPositions    []backtest.BasketPosition       `json:"openPositions"`
	ContextMissing   int                             `json:"contextMissing"`
	DayBasis         string                          `json:"dayBasis"`
	MaxDDBasis       string                          `json:"maxDDBasis"`
	TimestampBasis   string                          `json:"timestampBasis"`
}

type simDay struct {
	Day       string  `json:"day"`
	PnL       float64 `json:"pnl"`
	N         int     `json:"n"`
	NetGains  float64 `json:"netGains"`
	NetLosses float64 `json:"netLosses"`
}

// runTuneSim — основной сценарий флага --tune-sim-days.
func runTuneSim(dataRoot string, days int) error {
	return runTuneSimAt(dataRoot, days, time.Now())
}

func runTuneSimAt(dataRoot string, days int, captured time.Time) error {
	if err := requireBasketResearchDeclaration(); err != nil {
		return err
	}
	if days <= 0 || days > 3660 {
		return fmt.Errorf("tune-sim: completed historical window must be within 1..3660 days")
	}
	window, err := makeTuneSimulationWindow(flag.CommandLine, days, captured)
	if err != nil {
		return err
	}
	inputs, err := captureTuneSimulationInputs(flag.CommandLine, dataRoot)
	if err != nil {
		return err
	}
	stocks, err := readTuneSimulationStocks(inputs.Config)
	if err != nil {
		return err
	}
	lots, err := readTuneSimulationLots(inputs.Cache)
	if err != nil {
		return err
	}

	// Read once; result accounting and causal context share these exact inputs.
	candlesByTk := map[string][]moex.Candle{}
	for _, stock := range stocks {
		candles, err := loadTuneSimulationCandles(context.Background(), inputs.Raw, stock.Ticker, window)
		if err != nil {
			return fmt.Errorf("tune-sim raw input for %s: %w", stock.Ticker, err)
		}
		if len(candles) >= 500 {
			candlesByTk[stock.Ticker] = candles
		}
	}
	log.Printf("[tune-sim] бумаг с данными: %d, дней %d", len(candlesByTk), days)

	var bsp []backtest.BasketStock
	evaluationRows := 0
	for _, s := range stocks {
		candles := candlesByTk[s.Ticker]
		if len(candles) < 500 {
			continue
		}
		lot := s.Lot
		if lot == 0 {
			lot = lots[s.Ticker] // zero remains absent for the research rejection
		}
		for _, c := range candles {
			if !c.Begin.Before(window.Evaluation.From) {
				evaluationRows++
			}
		}
		bsp = append(bsp, backtest.BasketStock{Ticker: s.Ticker, Lot: lot, Candles: candles, IntervalMinutes: 5, WarmupBars: 240})
	}
	if evaluationRows == 0 {
		return fmt.Errorf("tune-sim: no closed evaluation observations in [%s,%s); warmup-only history cannot be published", window.Evaluation.From.Format(time.RFC3339), window.Evaluation.Until.Format(time.RFC3339))
	}

	ind := strategy.NewSet(strategy.SetConfig{Enabled: nil})
	p := backtest.BasketParams{
		EvaluationWindow: &window.Evaluation,
		Initial:          1_000_000,
		Cost:             inputs.Cost,
		Risk:             inputs.Risk, Trailing: true, MinStopPct: inputs.MinStopPct,
		MaxPositions: inputs.MaxPositions,
		TakeProfit:   true, ManageWinners: true, ManageWinPct: 0.008,
		ScaleOut: true, ScaleFirst: 0.5, Intraday: true,
		GrindPct: 0.003, GrindMins: 30,
		Cooldown: 2, TrendBars: 20, RVOLMin: 0.9, MinScore: 0.75,
		Short: false, Rebalance: true, TrimThresh: 1.5,
		LastEntryMinute: 1080, NoEntryFirstMin: 60,
		MinEntryPrice: 1.0, MinTurnover: 20000, MaxOrderShare: inputs.MaxOrderShare,
		PanicStopPct: 0.02, MaxVol: 0.2,
		KnifePct: 0.05, PeakPct: 0.12, MinExitProfit: 0.01, EarlyExitLoss: 0.01,
		LossCooldown: 12, MinPositionRub: 1000,
		ContradictThr: 0.35, CompositeGate: 0.15, BounceRelaxGate: 0,
		RvolCompGate: true, RvolCompRvol: 3.0, RvolCompComp: 0,
		MomentumGate: false, BreadthMin: 0.45, VWAPFilter: false,
	}
	res := runBasketExperiment(ind, bsp, p)
	if res == nil {
		return fmt.Errorf("tune-sim: research result unavailable; previous outputs preserved")
	}
	if res.Full.InputError != "" {
		return fmt.Errorf("tune-sim: %s", res.Full.InputError)
	}
	if !basketResearchReportUsable(res.Full) || res.Attempt == nil || !res.Attempt.Recorded || res.Attempt.State != "TESTED" || res.Attempt.TerminalHash == "" ||
		res.Attempt.ID != res.Full.Research.AttemptID || res.Attempt.CodeID != res.Full.Research.DeclaredCodeID {
		return fmt.Errorf("tune-sim: research result is not bound to a completed recorded attempt")
	}
	r := res.Full
	log.Printf("[tune-sim] прогон завершён: %+.1f%% капитала, сделок %d, PF %.2f, DD %.1f%%",
		r.TotalRetPct, r.Trades, r.ProfitFactor, r.MaxDrawdown*100)

	// Validate settled receipts and attribution before touching published files.
	all, h, err := buildTuneSimulationHistory(res, bsp, p.Initial, time.Now())
	if err != nil {
		return fmt.Errorf("tune-sim accounting: %w; previous outputs preserved", err)
	}
	h.Window = &window

	return publishTuneSimulationArtifacts(dataRoot, all, h)
}

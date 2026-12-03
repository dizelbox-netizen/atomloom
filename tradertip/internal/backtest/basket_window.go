package backtest

import "time"

// BasketEvaluationWindow separates causal feature history from a cash-funded
// evaluation started with no positions. Input bars must be fully closed by
// Until; no decision from a bar beginning before From may open a position.
// This declares scope, not source completeness or statistical validation.
type BasketEvaluationWindow struct {
	From, Until time.Time
}

type BasketEvaluationAudit struct {
	Scope                                                             string
	Window                                                            BasketEvaluationWindow
	WarmupRows, EvaluationRows, ObservedDays, DailyReturnObservations int
	FirstBegin, LastAvailable                                         time.Time
	AnnualizationBasis                                                string
}

func evaluationContains(w *BasketEvaluationWindow, at time.Time) bool {
	return w == nil || (!at.Before(w.From) && at.Before(w.Until))
}

func validateBasketEvaluation(a *BasketInputAudit, stocks []BasketStock, p BasketParams) {
	w := p.EvaluationWindow
	if w == nil {
		return
	}
	if w.From.IsZero() || w.Until.IsZero() || !w.From.Before(w.Until) {
		a.note("", -1, "invalid_evaluation_period", true)
		return
	}
	rows := 0
	for _, stock := range stocks {
		if stock.IntervalMinutes <= 0 {
			a.note(stock.Ticker, -1, "evaluation_requires_source_clock", true)
			continue
		}
		for i, c := range stock.Candles {
			if c.Begin.Add(time.Duration(stock.IntervalMinutes) * time.Minute).After(w.Until) {
				a.note(stock.Ticker, i, "evaluation_source_after_cutoff", true)
			}
		}
		cs, minutes := stock.Candles, stock.IntervalMinutes
		if basketHasExecutionClock(p.Liquidity) {
			cs, minutes = stock.ExecutionCandles, p.Liquidity.ExecutionIntervalMinutes
		}
		for i, c := range cs {
			if c.Begin.Add(time.Duration(minutes) * time.Minute).After(w.Until) {
				a.note(stock.Ticker, i, "evaluation_execution_after_cutoff", true)
			}
			if evaluationContains(w, c.Begin) {
				rows++
			}
		}
	}
	// Profile parsing has no source; observation admission performs this check.
	if len(stocks) > 0 && rows == 0 {
		a.note("", -1, "no_evaluation_observations", true)
	}
}

package main

import (
	"maps"
	"math"
	"time"

	"tradertip/internal/backtest"
)

type optCapitalComparison struct {
	Periods         []optCapitalPeriod `json:"periods"`
	WorstValidation *optCapitalPeriod  `json:"worstValidation,omitempty"`
}

type optCapitalPeriod struct {
	Scope   string             `json:"scope"`
	From    string             `json:"from,omitempty"`
	Through string             `json:"through,omitempty"`
	Status  string             `json:"status"`
	Reason  string             `json:"reason,omitempty"`
	Metrics *optCapitalReadout `json:"metrics,omitempty"`
}

type optCapitalReadout struct {
	Initial        float64              `json:"initial"`
	Ending         float64              `json:"ending"`
	NoTrades       float64              `json:"noTrades"`
	Net            float64              `json:"net"`
	ReturnPct      float64              `json:"returnPct"`
	DrawdownPct    float64              `json:"drawdownPct"`
	Trades         int                  `json:"trades"`
	Sessions       int                  `json:"sessions,omitempty"`
	AnnualizedPct  *float64             `json:"annualizedPct,omitempty"`
	WorstSession   *optCapitalChange    `json:"worstSession,omitempty"`
	WorstMonth     *optCapitalChange    `json:"worstMonth,omitempty"`
	Execution      *optCapitalExecution `json:"execution,omitempty"`
	EntryDecisions *optEntryDecisions   `json:"entryDecisions,omitempty"`
}

type optEntryDecisions struct {
	Evaluated        int            `json:"evaluated"`
	Scheduled        int            `json:"scheduled"`
	Opened           int            `json:"opened"`
	AdmissionRefused map[string]int `json:"admissionRefused,omitempty"`
	ExecutionRefused map[string]int `json:"executionRefused,omitempty"`
}

func reasonsAccountFor(counts map[string]int, expected int) bool {
	for reason, n := range counts {
		if reason == "" || n <= 0 || n > expected {
			return false
		}
		expected -= n
	}
	return expected == 0
}

func (d *optEntryDecisions) matches(closed int) bool {
	return d != nil && closed >= 0 && d.Evaluated >= d.Scheduled && d.Scheduled >= d.Opened && d.Opened >= closed &&
		reasonsAccountFor(d.AdmissionRefused, d.Evaluated-d.Scheduled) && reasonsAccountFor(d.ExecutionRefused, d.Scheduled-d.Opened)
}

func optObservedEntryDecisions(r *backtest.BasketResult) *optEntryDecisions {
	if r.Full.InputError != "" || r.Admission == nil || r.Admission.Schema != "basket-entry-admission-v1" ||
		r.Clock != nil || r.Admission.Scheduled != r.EntryExecution.Candidates {
		return nil
	}
	switch r.EntryExecution.Scope {
	case "next_observed_open_entries_only_diagnostic", "closed_window_capacity_entries_diagnostic":
	default:
		return nil
	}
	// Next-open and IOC execution give each candidate one terminal result.
	// Models with repeated attempts can count several refusals for one candidate.
	a, e := r.Admission, r.EntryExecution
	d := &optEntryDecisions{Evaluated: a.Evaluated, Scheduled: a.Scheduled, Opened: e.Filled,
		AdmissionRefused: a.Rejected, ExecutionRefused: e.Rejected}
	if !d.matches(len(r.Trades)) {
		return nil
	}
	d.AdmissionRefused = maps.Clone(d.AdmissionRefused)
	d.ExecutionRefused = maps.Clone(d.ExecutionRefused)
	return d
}

type optCapitalChange struct {
	Period string  `json:"period"`
	Net    float64 `json:"net"`
}

type optCapitalHorizon struct {
	From         string           `json:"from"`
	Through      string           `json:"through"`
	Sessions     int              `json:"sessions"`
	WorstSession optCapitalChange `json:"worstSession"`
	WorstMonth   optCapitalChange `json:"worstMonth"`
}

// The simulator records daily balances before the next day's market effects.
// Ignore feature warmup and reconcile the measured slice to both equity boundaries.
func optObservedCapitalHorizon(r *backtest.BasketResult, from, through string, initial float64) *optCapitalHorizon {
	if r == nil || r.Full.InputError != "" || !optCapitalDates(from, through) || !fillNumber(initial) || initial <= 0 {
		return nil
	}
	balances := r.SessionEquity
	for len(balances) > 0 && balances[0].Date < from {
		balances = balances[1:]
	}
	if len(balances) == 0 || balances[0].Date != from || balances[len(balances)-1].Date != through {
		return nil
	}
	horizon := &optCapitalHorizon{From: from, Through: through, Sessions: len(balances)}
	previous, monthOpen := initial, initial
	var previousDate string
	for i, day := range balances {
		if !optCapitalDates(day.Date, through) || day.Date <= previousDate ||
			!nonnegativeEntryAmount(day.Open) || !nonnegativeEntryAmount(day.Close) || !simClose(previous, day.Open) {
			return nil
		}
		net := day.Close - day.Open
		if i == 0 || net < horizon.WorstSession.Net {
			horizon.WorstSession = optCapitalChange{Period: day.Date, Net: net}
		}
		month := day.Date[:7]
		if i+1 == len(balances) || len(balances[i+1].Date) < 7 || balances[i+1].Date[:7] != month {
			net := day.Close - monthOpen
			if horizon.WorstMonth.Period == "" || net < horizon.WorstMonth.Net {
				horizon.WorstMonth = optCapitalChange{Period: month, Net: net}
			}
			monthOpen = day.Close
		}
		previous, previousDate = day.Close, day.Date
	}
	if !simClose(previous, r.Full.Capital) {
		return nil
	}
	return horizon
}

func (h *optCapitalHorizon) matches(from, through string) bool {
	if h == nil || h.Sessions <= 0 || h.From != from || h.Through != through || !optCapitalDates(from, through) {
		return false
	}
	_, monthErr := time.Parse("2006-01", h.WorstMonth.Period)
	return monthErr == nil && h.WorstMonth.Period >= from[:7] && h.WorstMonth.Period <= through[:7] &&
		h.WorstSession.Period >= from && optCapitalDates(h.WorstSession.Period, through) &&
		fillNumber(h.WorstSession.Net) && fillNumber(h.WorstMonth.Net)
}

type optCapitalExecution struct {
	EntryNotional float64 `json:"entryNotional"`
	Turnover      float64 `json:"turnover"`
	PriceMove     float64 `json:"priceMove"`
	Adjustment    float64 `json:"adjustment"`
	Commission    float64 `json:"commission"`
}

func (e *optCapitalExecution) matches(net float64) bool {
	return e != nil && fillNumber(e.EntryNotional) && fillNumber(e.Turnover) && fillNumber(e.PriceMove) &&
		fillNumber(e.Adjustment) && fillNumber(e.Commission) && e.EntryNotional >= 0 && e.Turnover >= 0 &&
		e.Commission >= 0 && (e.EntryNotional <= e.Turnover || simClose(e.EntryNotional, e.Turnover)) &&
		simClose(e.PriceMove-e.Adjustment-e.Commission, net)
}

// The account breakdown requires a fully settled ledger and priced fills.
// It remains optional for saved reports that predate the measurement.
func optExecutionTotals(r *backtest.BasketResult, net float64) *optCapitalExecution {
	a, priced := r.Accounting, r.PriceExecution
	if r.Full.InputError != "" || len(r.Positions) != 0 || len(r.ExitExecution.Pending) != 0 ||
		a.Scope == "" || a.Unattributed != 0 || a.Completed != len(r.Trades) ||
		!simClose(a.ReconciliationResidual, 0) || !simClose(a.ClosedNetPnL, net) ||
		!simClose(a.ClosedCommission, a.PaidCommission) || !simClose(priced.RecordedTurnover, a.Turnover) {
		return nil
	}
	e := &optCapitalExecution{Turnover: a.Turnover, PriceMove: a.ClosedGrossPnL + priced.PriceAdjustment,
		Adjustment: priced.PriceAdjustment, Commission: a.PaidCommission}
	for _, trade := range r.Trades {
		if trade.Financials == nil || !fillNumber(trade.Financials.EntryNotional) || trade.Financials.EntryNotional <= 0 {
			return nil
		}
		e.EntryNotional += trade.Financials.EntryNotional
	}
	if !e.matches(net) {
		return nil
	}
	return e
}

func optCapitalNumbers(initial, ending, dd float64, trades int, horizon *optCapitalHorizon, from, through string) *optCapitalReadout {
	if !fillNumber(initial) || !fillNumber(ending) || !fillNumber(dd) ||
		initial <= 0 || ending < 0 || dd < 0 || dd > 1 || trades < 0 {
		return nil
	}
	ratio := ending / initial
	pct := 100 * (ratio - 1)
	if !fillNumber(pct) {
		return nil
	}
	out := &optCapitalReadout{Initial: initial, Ending: ending, NoTrades: initial, Net: ending - initial,
		ReturnPct: pct, DrawdownPct: 100 * dd, Trades: trades}
	if horizon.matches(from, through) {
		out.Sessions = horizon.Sessions
		worstSession, worstMonth := horizon.WorstSession, horizon.WorstMonth
		out.WorstSession, out.WorstMonth = &worstSession, &worstMonth
		annual := 100 * (math.Pow(ratio, 252/float64(horizon.Sessions)) - 1)
		if fillNumber(annual) {
			out.AnnualizedPct = &annual
		}
	}
	return out
}

func optCapitalMeasured(research *backtest.BasketResearchInfo, artifact []byte) bool {
	return research != nil && research.BindingsConsistent && len(artifact) > 0
}

func optCapitalDates(from, through string) bool {
	_, first := time.Parse(time.DateOnly, from)
	_, last := time.Parse(time.DateOnly, through)
	return first == nil && last == nil && from <= through
}

// A projection of a verified report, never an update of the stored artifact.
// Every validation row starts separately and is compared with its own cash.
func optimizerCapitalComparison(st optState) *optCapitalComparison {
	if st.Best == nil {
		return nil
	}
	best := st.Best
	out := &optCapitalComparison{}
	dev := optCapitalPeriod{Scope: "development", Status: "UNAVAILABLE"}
	if len(st.Folds) > 0 && optCapitalDates(st.Folds[0].OptStart, st.Folds[0].OptEnd) {
		dev.From, dev.Through = st.Folds[0].OptStart, st.Folds[0].OptEnd
	}
	if st.Configuration != nil && optCapitalMeasured(best.Research, best.ResearchArtifact) {
		initial := st.Configuration.InitialCapital
		dev.Metrics = optCapitalNumbers(initial, initial+best.CapitalPnL, best.DD, best.N, best.CapitalHorizon, dev.From, dev.Through)
		if dev.Metrics != nil {
			if best.Execution.matches(dev.Metrics.Net) {
				dev.Metrics.Execution = best.Execution
			}
			if dev.From != "" && best.EntryDecisions.matches(dev.Metrics.Trades) {
				dev.Metrics.EntryDecisions = best.EntryDecisions
			}
			dev.Status = "TESTED"
			if !best.Valid {
				dev.Status = "REJECTED"
				dev.Reason = best.Reason
			}
		}
	}
	out.Periods = append(out.Periods, dev)
	for i, validation := range best.Validation {
		w := validation.Window
		p := optCapitalPeriod{Scope: "validation", Status: validation.Status, Reason: validation.Reason}
		if optCapitalDates(w.ValStart, w.ValEnd) {
			p.From, p.Through = w.ValStart, w.ValEnd
		}
		m := validation.Metrics
		if m != nil && fillNumber(m.EquityPnL) && math.Abs((m.Capital-m.Initial)-m.EquityPnL) <= 1e-6 &&
			optCapitalMeasured(validation.Research, validation.ResearchArtifact) {
			var horizon *optCapitalHorizon
			if i < len(st.Folds) && w == st.Folds[i] {
				horizon = m.CapitalHorizon
			}
			p.Metrics = optCapitalNumbers(m.Initial, m.Capital, m.Drawdown, m.Trades, horizon, p.From, p.Through)
			if p.Metrics != nil && m.Execution.matches(p.Metrics.Net) {
				p.Metrics.Execution = m.Execution
			}
			if p.Metrics != nil && p.From != "" && i < len(st.Folds) && w == st.Folds[i] &&
				(p.Status == "TESTED" || p.Status == "REJECTED") && m.EntryDecisions.matches(p.Metrics.Trades) {
				p.Metrics.EntryDecisions = m.EntryDecisions
			}
		}
		if p.Status == "TESTED" && p.Metrics == nil {
			p.Status = "UNAVAILABLE"
		}
		if (p.Status == "TESTED" || p.Status == "REJECTED") && p.Metrics != nil && p.From != "" && (out.WorstValidation == nil ||
			p.Metrics.ReturnPct < out.WorstValidation.Metrics.ReturnPct) {
			worst := p
			out.WorstValidation = &worst
		}
		out.Periods = append(out.Periods, p)
	}
	return out
}

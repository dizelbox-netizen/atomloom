package backtest

// Daily price decomposition is descriptive research, not an execution model.
// It cannot establish tradability, independent alpha or strategy admission.

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"tradertip/internal/execution"
)

var overnightMSK = time.FixedZone("MSK", 3*60*60)

// OVResult preserves the legacy fields; gross and net statistics are explicit.
// FullCap is a daily equal-weight close-to-close gross index, not buy-and-hold.
type OVResult struct {
	Label, Status, InputError                                                  string
	Limitations                                                                []string
	Initial, OverCap, IntrCap, FullCap                                         float64
	OverRetPct, IntrRetPct, FullRetPct                                         float64
	OverNetPct, IntrNetPct, CostPct                                            float64
	OverSharpe, IntrSharpe, OverDD, IntrDD, OverWinRate                        float64
	OverNetCap, IntrNetCap, OverNetSharpe, IntrNetSharpe, OverNetDD, IntrNetDD float64
	NDays                                                                      int
	Years                                                                      float64
	Costs                                                                      execution.CostModel
	RoundTripMultiplier                                                        float64
	FullBenchmark                                                              string
	MinConstituents, MaxConstituents, MaxObservedGapDays                       int
	Weekdays                                                                   []WeekdayOV
	ExecutionAuthorized, ValidatedOOS, LiveApproved                            bool
}

// Weekday is the MSK session of the exit open, not the prior entry close.
type WeekdayOV struct {
	Weekday          string
	GrossPct, NetPct float64
	NDays            int
}

func overnightSession(at time.Time) time.Time {
	local := at.In(overnightMSK)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, overnightMSK)
}

// RangeSlice uses one chronological MSK-session boundary for the whole input.
// These are descriptive subsamples, never an independent validation protocol.
func RangeSlice(stocks []BasketStock, a, b float64) []BasketStock {
	if !finiteBasketValue(a) || !finiteBasketValue(b) || a < 0 || a >= b || b > 1 {
		return nil
	}
	days := map[int64]bool{}
	for _, s := range stocks {
		for _, c := range s.Candles {
			if c.Begin.IsZero() {
				return nil
			}
			days[overnightSession(c.Begin).Unix()] = true
		}
	}
	dates := make([]int64, 0, len(days))
	for day := range days {
		dates = append(dates, day)
	}
	sort.Slice(dates, func(i, j int) bool { return dates[i] < dates[j] })
	low, high := int(float64(len(dates))*a), int(float64(len(dates))*b)
	if low >= high {
		return nil
	}
	selected := map[int64]bool{}
	for _, day := range dates[low:high] {
		selected[day] = true
	}
	out := make([]BasketStock, 0, len(stocks))
	for _, s := range stocks {
		copied := s
		copied.Candles, copied.ExecutionCandles, copied.AI = nil, nil, nil
		for i, c := range s.Candles {
			if selected[overnightSession(c.Begin).Unix()] {
				copied.Candles = append(copied.Candles, c)
				if len(s.AI) == len(s.Candles) {
					copied.AI = append(copied.AI, s.AI[i])
				}
			}
		}
		for _, c := range s.ExecutionCandles {
			if selected[overnightSession(c.Begin).Unix()] {
				copied.ExecutionCandles = append(copied.ExecutionCandles, c)
			}
		}
		if len(copied.Candles) > 0 {
			out = append(out, copied)
		}
	}
	return out
}

type overnightDay struct {
	at               time.Time
	over, intr, full float64
	count, gap       int
}

// Validate before aggregation. Missing sessions/calendar, corporate actions and
// point-in-time membership remain explicit limitations of descriptive inputs.
func overnightObservations(stocks []BasketStock) ([]overnightDay, error) {
	if len(stocks) == 0 {
		return nil, fmt.Errorf("daily observations required")
	}
	seen := map[string]bool{}
	byDay := map[int64]*overnightDay{}
	for _, s := range stocks {
		if s.Ticker == "" || s.Ticker != strings.TrimSpace(s.Ticker) || seen[s.Ticker] || s.IntervalMinutes != 1440 || len(s.Candles) < 2 {
			return nil, fmt.Errorf("unique instrument with at least two explicit 1440-minute daily observations required")
		}
		seen[s.Ticker] = true
		var previous time.Time
		for i, c := range s.Candles {
			day := overnightSession(c.Begin)
			if c.Begin.IsZero() || !finiteBasketValue(c.Open) || !finiteBasketValue(c.High) || !finiteBasketValue(c.Low) || !finiteBasketValue(c.Close) ||
				c.Low <= 0 || c.High < c.Low || c.Open < c.Low || c.Open > c.High || c.Close < c.Low || c.Close > c.High ||
				i > 0 && (!c.Begin.After(s.Candles[i-1].Begin) || !day.After(previous)) {
				return nil, fmt.Errorf("invalid, duplicate or unordered daily OHLC for %s", s.Ticker)
			}
			if i > 0 {
				prior := s.Candles[i-1]
				o, intr, full := c.Open/prior.Close-1, c.Close/c.Open-1, c.Close/prior.Close-1
				if !finiteBasketValue(o) || !finiteBasketValue(intr) || !finiteBasketValue(full) {
					return nil, fmt.Errorf("nonfinite daily ratio for %s", s.Ticker)
				}
				key := day.Unix()
				d := byDay[key]
				if d == nil {
					d = &overnightDay{at: day}
					byDay[key] = d
				}
				d.over += o
				d.intr += intr
				d.full += full
				d.count++
				gap := int(day.Sub(previous) / (24 * time.Hour))
				if gap > d.gap {
					d.gap = gap
				}
				if !finiteBasketValue(d.over) || !finiteBasketValue(d.intr) || !finiteBasketValue(d.full) {
					return nil, fmt.Errorf("nonfinite daily aggregate")
				}
			}
			previous = day
		}
	}
	days := make([]overnightDay, 0, len(byDay))
	for _, d := range byDay {
		d.over /= float64(d.count)
		d.intr /= float64(d.count)
		d.full /= float64(d.count)
		days = append(days, *d)
	}
	sort.Slice(days, func(i, j int) bool { return days[i].at.Before(days[j].at) })
	return days, nil
}

func rejectOvernight(initial float64, reason string) *OVResult {
	if !finiteBasketValue(initial) || initial < 0 {
		initial = 0
	}
	return &OVResult{Label: "daily price decomposition", Status: "REJECTED", InputError: reason, Initial: initial}
}

func overnightDrawdown(capital float64, peak, drawdown *float64) {
	if capital > *peak {
		*peak = capital
	}
	if dd := (*peak - capital) / (*peak); dd > *drawdown {
		*drawdown = dd
	}
}

// AnalyzeDailySessions uses the existing CostModel for a cash-funded fractional
// cost proxy. No lots, fills, calendar/halts or liquidity are simulated here.
func AnalyzeDailySessions(stocks []BasketStock, initial float64, cost execution.CostModel) *OVResult {
	if !finiteBasketValue(initial) || initial <= 0 || !finiteBasketValue(cost.CommissionPct) || cost.CommissionPct < 0 || cost.CommissionPct >= 1 ||
		!finiteBasketValue(cost.SpreadPct) || cost.SpreadPct < 0 || !finiteBasketValue(cost.SlippagePct) || cost.SlippagePct < 0 || cost.SpreadPct+cost.SlippagePct >= 1 {
		return rejectOvernight(initial, "finite positive reference capital and nonnegative bounded costs required")
	}
	days, err := overnightObservations(stocks)
	if err != nil {
		return rejectOvernight(initial, err.Error())
	}
	// Affordability uses buy notional plus its commission. Exit proceeds use
	// adverse sell fill minus its commission; neither cost is charged twice.
	buy, sell := cost.FillPrice(1, true), cost.FillPrice(1, false)
	factor := (sell - cost.Commission(sell)) / (buy + cost.Commission(buy))
	r := &OVResult{Label: "daily price decomposition", Status: "DIAGNOSTIC_NOT_VALIDATED", Initial: initial,
		OverCap: initial, IntrCap: initial, FullCap: initial, OverNetCap: initial, IntrNetCap: initial,
		Costs: cost, CostPct: cost.CommissionPct + cost.SpreadPct + cost.SlippagePct, RoundTripMultiplier: factor,
		FullBenchmark: "daily_equal_weight_close_to_close_gross_index",
		Limitations: []string{"descriptive_daily_price_ratios_not_executable_positions", "fractional_cost_proxy_no_lots_ticks_liquidity_or_order_timing",
			"calendar_halts_and_adjacent_session_completeness_unverified", "point_in_time_membership_and_corporate_action_adjustments_unverified",
			"available_constituent_means_may_change_by_date", "subsamples_are_not_independent_validation"}}
	overPeak, intrPeak, overNetPeak, intrNetPeak := initial, initial, initial, initial
	var over, intr, overNet, intrNet []float64
	wins, comparisons := 0, 0
	var weekdays [7][]overnightDay
	for _, d := range days {
		on, in := (1+d.over)*factor-1, (1+d.intr)*factor-1
		r.OverCap *= 1 + d.over
		r.IntrCap *= 1 + d.intr
		r.FullCap *= 1 + d.full
		r.OverNetCap *= 1 + on
		r.IntrNetCap *= 1 + in
		if !finiteBasketValue(r.OverCap) || !finiteBasketValue(r.IntrCap) || !finiteBasketValue(r.FullCap) || !finiteBasketValue(r.OverNetCap) || !finiteBasketValue(r.IntrNetCap) {
			return rejectOvernight(initial, "nonfinite compounded daily index")
		}
		overnightDrawdown(r.OverCap, &overPeak, &r.OverDD)
		overnightDrawdown(r.IntrCap, &intrPeak, &r.IntrDD)
		overnightDrawdown(r.OverNetCap, &overNetPeak, &r.OverNetDD)
		overnightDrawdown(r.IntrNetCap, &intrNetPeak, &r.IntrNetDD)
		over = append(over, d.over)
		intr = append(intr, d.intr)
		overNet = append(overNet, on)
		intrNet = append(intrNet, in)
		if d.over != d.intr {
			comparisons++
			if d.over > d.intr {
				wins++
			}
		}
		if r.MinConstituents == 0 || d.count < r.MinConstituents {
			r.MinConstituents = d.count
		}
		if d.count > r.MaxConstituents {
			r.MaxConstituents = d.count
		}
		if d.gap > r.MaxObservedGapDays {
			r.MaxObservedGapDays = d.gap
		}
		weekdays[int(d.at.Weekday())] = append(weekdays[int(d.at.Weekday())], d)
	}
	r.OverRetPct = (r.OverCap/initial - 1) * 100
	r.IntrRetPct = (r.IntrCap/initial - 1) * 100
	r.FullRetPct = (r.FullCap/initial - 1) * 100
	r.OverNetPct = (r.OverNetCap/initial - 1) * 100
	r.IntrNetPct = (r.IntrNetCap/initial - 1) * 100
	r.OverSharpe = sliceSharpe(over)
	r.IntrSharpe = sliceSharpe(intr)
	r.OverNetSharpe = sliceSharpe(overNet)
	r.IntrNetSharpe = sliceSharpe(intrNet)
	if !finiteBasketValue(r.OverRetPct) || !finiteBasketValue(r.IntrRetPct) || !finiteBasketValue(r.FullRetPct) ||
		!finiteBasketValue(r.OverNetPct) || !finiteBasketValue(r.IntrNetPct) || !finiteBasketValue(r.OverSharpe) || !finiteBasketValue(r.IntrSharpe) ||
		!finiteBasketValue(r.OverNetSharpe) || !finiteBasketValue(r.IntrNetSharpe) {
		return rejectOvernight(initial, "nonfinite daily index statistic")
	}
	r.NDays = len(days)
	if len(days) > 1 {
		r.Years = days[len(days)-1].at.Sub(days[0].at).Hours() / 24 / 365.25
	}
	if comparisons > 0 {
		r.OverWinRate = float64(wins) / float64(comparisons) * 100
	}
	names := [7]string{"\u0432\u0441", "\u043f\u043d", "\u0432\u0442", "\u0441\u0440", "\u0447\u0442", "\u043f\u0442", "\u0441\u0431"}
	for wd, observations := range weekdays {
		if len(observations) == 0 {
			continue
		}
		gross, net := 1., 1.
		for _, d := range observations {
			gross *= 1 + d.over
			net *= (1 + d.over) * factor
		}
		gp, np := (gross-1)*100, (net-1)*100
		if !finiteBasketValue(gp) || !finiteBasketValue(np) {
			return rejectOvernight(initial, "nonfinite weekday index")
		}
		r.Weekdays = append(r.Weekdays, WeekdayOV{Weekday: names[wd], GrossPct: gp, NetPct: np, NDays: len(observations)})
	}
	return r
}

// RunOvernight preserves the scalar API: costPct is a one-side equivalent
// commission proxy. Use AnalyzeDailySessions for separately declared costs.
func RunOvernight(stocks []BasketStock, initial, costPct float64) *OVResult {
	return AnalyzeDailySessions(stocks, initial, execution.CostModel{CommissionPct: costPct})
}

// Deprecated: the slice API cannot return a rejection reason. Use the combined
// AnalyzeDailySessions result and inspect InputError before reading Weekdays.
func RunOvernightByWeekday(stocks []BasketStock, initial, costPct float64) []WeekdayOV {
	r := RunOvernight(stocks, initial, costPct)
	if r.InputError != "" {
		return nil
	}
	return r.Weekdays
}

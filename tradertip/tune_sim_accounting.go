package main

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/regime"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
	"tradertip/internal/tune"
)

// This adapter exports diagnostic cash-long simulation outcomes. It cannot
// certify exchange fills, source completeness, an edge or learning admission.
// Entry/exit commissions and price penalties already belong to the receipts.
type simAccountingBar struct {
	ticker string
	begin  time.Time
}

func simFinite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
func simClose(a, b float64) bool {
	return simFinite(a) && simFinite(b) && math.Abs(a-b) <= 1e-8+1e-10*math.Max(math.Abs(a), math.Abs(b))
}

func simRatio(gains, losses float64, n int) (*float64, string) {
	switch {
	case n == 0:
		return nil, "no_closed_trades"
	case losses > 0:
		v := gains / losses
		if !simFinite(v) {
			return nil, "nonfinite_ratio"
		}
		return &v, "finite"
	case gains > 0:
		return nil, "no_losses"
	default:
		return nil, "no_nonzero_outcomes"
	}
}

func simRatioText(value *float64, state string) string {
	if value == nil {
		return state
	}
	return fmt.Sprintf("%.2f", *value)
}

func simObservationTime(begin, available time.Time) time.Time {
	if !available.IsZero() {
		return available
	}
	return begin
}

// Context is reconstructed exclusively from source candles whose physical
// close was available at the first entry request. Never read its fill window's
// future H/L/C/V. Missing context affects attribution, not financial totals.
func simEntryContext(stocks []backtest.BasketStock, closesByTicker map[string][]float64, ticker string, at time.Time) (vol, breadth, turnover float64, mode string, known bool) {
	var turns []float64
	up, total := 0, 0
	for _, stock := range stocks {
		if stock.IntervalMinutes <= 0 {
			continue
		}
		step := time.Duration(stock.IntervalMinutes) * time.Minute
		end := sort.Search(len(stock.Candles), func(i int) bool { return stock.Candles[i].Begin.Add(step).After(at) })
		if stock.Ticker == ticker && end > 0 {
			closes := closesByTicker[ticker][:end]
			vol = strategy.RecentVol(closes) * 100
			if rg := regime.Detect(closes); rg.Mode != regime.Unknown {
				mode = rg.Mode.String()
			}
		}
		// Do not present a prior session's last observation as current breadth.
		if end < 20 || !stock.Candles[end-1].Begin.Add(step).Equal(at) {
			continue
		}
		mean := 0.
		for _, c := range stock.Candles[end-20 : end] {
			mean += c.Close / 20
		}
		last := stock.Candles[end-1]
		if last.Close > mean {
			up++
		}
		total++
		turns = append(turns, last.Close*float64(last.Volume)/float64(stock.IntervalMinutes))
	}
	if total > 0 {
		sort.Float64s(turns)
		breadth, turnover = float64(up)/float64(total), turns[len(turns)/2]
		known = turnover > 0
	}
	return
}

func buildTuneSimulationHistory(res *backtest.BasketResult, stocks []backtest.BasketStock, initial float64, builtAt time.Time) ([]trades.Trade, simHistory, error) {
	fail := func(reason string) ([]trades.Trade, simHistory, error) {
		return nil, simHistory{}, fmt.Errorf("%s", reason)
	}
	if res == nil || res.Full.InputError != "" || !simFinite(initial) || initial <= 0 {
		return fail("missing accepted cash-long result/capital")
	}
	msk := time.FixedZone("MSK", 3*3600)
	var window *backtest.BasketEvaluationWindow
	if res.Evaluation != nil {
		w := res.Evaluation.Window
		if w.From.IsZero() || w.Until.IsZero() || !w.From.Before(w.Until) {
			return fail("invalid recorded evaluation scope")
		}
		window = &w
	}
	byDay := map[string]*simDay{}
	var bars []simAccountingBar
	seen := map[string]bool{}
	closesByTicker := map[string][]float64{}
	warmupRows, evaluationRows := 0, 0
	firstBegin, lastAvailable := time.Time{}, time.Time{}
	for _, stock := range stocks {
		if stock.Ticker == "" || seen[stock.Ticker] {
			return fail("empty/duplicate source ticker")
		}
		seen[stock.Ticker] = true
		for i, c := range stock.Candles {
			if c.Begin.IsZero() || !simFinite(c.Close) || c.Close <= 0 || (i > 0 && !c.Begin.After(stock.Candles[i-1].Begin)) {
				return fail("invalid signal/source observation order or close")
			}
			closesByTicker[stock.Ticker] = append(closesByTicker[stock.Ticker], c.Close)
		}
		cs := stock.Candles
		if res.Clock != nil && res.Clock.ExecutionMinutes > 0 {
			cs = stock.ExecutionCandles
			if len(cs) == 0 {
				return fail("execution clock has no bound source tape")
			}
		}
		for i, c := range cs {
			if c.Begin.IsZero() || (i > 0 && !c.Begin.After(cs[i-1].Begin)) {
				return fail("invalid source observation order")
			}
			bars = append(bars, simAccountingBar{stock.Ticker, c.Begin})
			if window != nil {
				minutes := stock.IntervalMinutes
				if res.Clock != nil && res.Clock.ExecutionMinutes > 0 {
					minutes = res.Clock.ExecutionMinutes
				}
				ready := c.Begin.Add(time.Duration(minutes) * time.Minute)
				if minutes <= 0 || ready.After(window.Until) {
					return fail("source clock escapes evaluation cutoff")
				}
				if c.Begin.Before(window.From) {
					warmupRows++
				} else {
					evaluationRows++
					if firstBegin.IsZero() || c.Begin.Before(firstBegin) {
						firstBegin = c.Begin
					}
					if ready.After(lastAvailable) {
						lastAvailable = ready
					}
				}
			}
			if window != nil && (c.Begin.Before(window.From) || !c.Begin.Before(window.Until)) {
				continue
			}
			day := c.Begin.In(msk).Format("2006-01-02")
			if byDay[day] == nil {
				byDay[day] = &simDay{Day: day}
			}
		}
	}
	if len(bars) == 0 || len(byDay) == 0 {
		return fail("no observed source days")
	}
	if window != nil && (res.Evaluation.WarmupRows != warmupRows || res.Evaluation.EvaluationRows != evaluationRows || res.Evaluation.ObservedDays != len(byDay) ||
		res.Evaluation.DailyReturnObservations != len(byDay) || !res.Evaluation.FirstBegin.Equal(firstBegin) || !res.Evaluation.LastAvailable.Equal(lastAvailable)) {
		return fail("evaluation audit does not match bound source observations")
	}
	sort.Slice(bars, func(i, j int) bool {
		if !bars[i].begin.Equal(bars[j].begin) {
			return bars[i].begin.Before(bars[j].begin)
		}
		return bars[i].ticker < bars[j].ticker
	})
	validBar := func(index int, ticker string, at time.Time) bool {
		return index >= 0 && index < len(bars) && bars[index].ticker == ticker && bars[index].begin.Equal(at)
	}
	type lifeKey struct {
		ticker string
		entry  int
	}
	entries := map[string][]backtest.BasketEntryEvent{}
	exits := map[lifeKey][]backtest.BasketExitEvent{}
	journalTurnover := 0.
	for _, e := range res.EntryEvents {
		if e.Reason != "filled" {
			continue
		}
		if e.Shares <= 0 || !simFinite(e.Price) || e.Price <= 0 || !validBar(e.ExecutionBar, e.Ticker, e.ExecutionBarBegin) ||
			!validBar(e.SignalBar, e.Ticker, e.SignalBarBegin) || e.SignalBar >= e.ExecutionBar ||
			(!e.AvailableAt.IsZero() && e.AvailableAt.Before(e.ExecutionBarBegin)) ||
			(!e.RequestAt.IsZero() && e.RequestAt.After(simObservationTime(e.ExecutionBarBegin, e.AvailableAt))) {
			return fail("entry journal is not bound to execution/source clocks")
		}
		entries[e.Ticker] = append(entries[e.Ticker], e)
		journalTurnover += e.Price * float64(e.Shares)
	}
	for ticker := range entries {
		sort.SliceStable(entries[ticker], func(i, j int) bool { return entries[ticker][i].ExecutionBar < entries[ticker][j].ExecutionBar })
	}
	for _, e := range res.ExitEvents {
		if e.Status != "filled" {
			continue
		}
		if e.Shares <= 0 || e.Remaining < 0 || !simFinite(e.Price) || e.Price <= 0 || !validBar(e.ExecutionBar, e.Ticker, e.ExecutionBarBegin) ||
			e.EntryBar < 0 || e.EntryBar > e.ExecutionBar || bars[e.EntryBar].ticker != e.Ticker ||
			(!e.AvailableAt.IsZero() && e.AvailableAt.Before(e.ExecutionBarBegin)) {
			return fail("exit journal is not bound to execution/source clocks")
		}
		key := lifeKey{e.Ticker, e.EntryBar}
		exits[key] = append(exits[key], e)
		journalTurnover += e.Price * float64(e.Shares)
	}
	h := simHistory{Status: "TESTED_NOT_VALIDATED_OOS", BuiltAt: builtAt.Format(time.RFC3339), InitialCapital: initial,
		Evaluation: res.Evaluation,
		Research:   res.Full.Research, Attempt: res.Attempt, FinalCapital: res.Full.Capital, Cash: res.Cash,
		EquityReturnPct: (res.Full.Capital/initial - 1) * 100, EquityMaxDDPct: res.Full.MaxDrawdown * 100,
		Accounting: res.Accounting, OpenPositions: res.Positions,
		DayBasis:       "observed_source_days_including_warmup_not_certified_exchange_sessions",
		MaxDDBasis:     "closed_lifecycle_pnl_by_final_exit_day_not_account_equity",
		TimestampBasis: "simulation_available_at_or_observed_bar_begin_not_exchange_fill"}
	if window != nil {
		h.DayBasis = "observed_evaluation_source_days_terminal_boundary_settlement_not_certified_exchange_sessions"
	}
	all := make([]trades.Trade, 0, len(res.Trades))
	closedGross, closedFees, netGains, netLosses := 0., 0., 0., 0.
	wins, losses, breakeven := 0, 0, 0
	used := map[lifeKey]bool{}
	lastExit := map[string]int{}
	for _, tr := range res.Trades {
		f := tr.Financials
		if tr.Short || f == nil || f.Shares <= 0 || !simFinite(f.EntryNotional) || f.EntryNotional <= 0 ||
			!simFinite(f.Commission) || f.Commission < 0 || !simClose(f.GrossPnL-f.Commission, f.NetPnL) ||
			!simClose(tr.Margin, f.EntryNotional) || !simClose(tr.ReturnPct*tr.Margin/100, f.NetPnL) || !simFinite(tr.Score) {
			return fail("missing/inconsistent settled cash-long financial receipt")
		}
		if tr.EntryTime < 0 || tr.ExitTime < tr.EntryTime || tr.ExitTime >= len(bars) ||
			bars[tr.EntryTime].ticker != tr.Ticker || bars[tr.ExitTime].ticker != tr.Ticker {
			return fail("trade indices do not identify this ticker on execution tape")
		}
		key := lifeKey{tr.Ticker, tr.EntryTime}
		if used[key] {
			return fail("duplicate settled lifecycle")
		}
		if previous, ok := lastExit[tr.Ticker]; ok && previous >= tr.EntryTime {
			return fail("overlapping settled lifecycles")
		}
		used[key], lastExit[tr.Ticker] = true, tr.ExitTime
		inShares, outShares, inNotional, outNotional := 0, 0, 0., 0.
		var first *backtest.BasketEntryEvent
		entryAt, exitAt := time.Time{}, time.Time{}
		es := entries[tr.Ticker]
		start := sort.Search(len(es), func(i int) bool { return es[i].ExecutionBar >= tr.EntryTime })
		for i := start; i < len(es) && es[i].ExecutionBar <= tr.ExitTime; i++ {
			e := &es[i]
			if first == nil {
				first = e
				entryAt = simObservationTime(e.ExecutionBarBegin, e.AvailableAt)
			}
			inShares += e.Shares
			inNotional += float64(e.Shares) * e.Price
		}
		finalExits := 0
		remaining := f.Shares
		for _, e := range exits[key] {
			if e.ExecutionBar > tr.ExitTime {
				return fail("exit execution occurs after settled lifecycle")
			}
			outShares += e.Shares
			remaining -= e.Shares
			if remaining != e.Remaining {
				return fail("partial exit remaining shares differ from lifecycle")
			}
			outNotional += float64(e.Shares) * e.Price
			at := simObservationTime(e.ExecutionBarBegin, e.AvailableAt)
			if at.After(exitAt) {
				exitAt = at
			}
			if e.Remaining == 0 {
				finalExits++
				if e.ExecutionBar != tr.ExitTime {
					return fail("final exit differs from settlement index")
				}
			}
		}
		if first == nil || first.ExecutionBar != tr.EntryTime || inShares != f.Shares || outShares != f.Shares || finalExits != 1 ||
			!simClose(inNotional, f.EntryNotional) || !simClose(outNotional-inNotional, f.GrossPnL) || exitAt.Before(entryAt) {
			return fail("settled quantity/notional/prices do not reconcile with execution journal")
		}
		requestAt := first.RequestAt
		if requestAt.IsZero() {
			requestAt = first.ExecutionBarBegin
		}
		if window != nil && (bars[first.SignalBar].begin.Before(window.From) || entryAt.Before(window.From) || exitAt.After(window.Until)) {
			return fail("trade/journal escapes recorded evaluation window")
		}
		vol, breadth, turnover, mode, known := simEntryContext(stocks, closesByTicker, tr.Ticker, requestAt)
		if !known {
			h.ContextMissing++
		}
		if !simFinite(vol) || !simFinite(turnover) || !simFinite(breadth) {
			return fail("nonfinite reconstructed context")
		}
		id := fmt.Sprintf("sim:%s:%d:%d", tr.Ticker, tr.EntryTime, tr.ExitTime)
		if res.Attempt != nil {
			id = "sim:" + res.Attempt.TerminalHash + ":" + id
		}
		all = append(all, trades.Trade{ID: id, Ticker: tr.Ticker, Qty: f.Shares, EntryPrice: inNotional / float64(inShares), ExitPrice: outNotional / float64(outShares),
			EntryTime: entryAt.In(msk).Format(time.RFC3339), ExitTime: exitAt.In(msk).Format(time.RFC3339),
			PnL: f.NetPnL, PnLPct: f.NetPnL / f.EntryNotional * 100, PnLPctBasis: "simulated_entry_notional", Commission: f.Commission,
			CommissionSource: "simulation_model", Reason: "симуляция", Score: tr.Score, Vol: vol, Regime: mode,
			EntryTurnover: turnover, EntryBreadth: breadth, ContextSource: "sim", Win: f.NetPnL > 0})
		day := exitAt.In(msk).Format("2006-01-02")
		if window != nil && exitAt.Equal(window.Until) {
			day = exitAt.Add(-time.Nanosecond).In(msk).Format("2006-01-02")
		}
		// An available-at timestamp can fall on the next MSK date. Keep it
		// explicitly even when the last source window began before midnight.
		if byDay[day] == nil {
			byDay[day] = &simDay{Day: day}
		}
		d := byDay[day]
		d.PnL += f.NetPnL
		d.N++
		if f.NetPnL > 0 {
			wins++
			netGains += f.NetPnL
			d.NetGains += f.NetPnL
		} else if f.NetPnL < 0 {
			losses++
			netLosses -= f.NetPnL
			d.NetLosses -= f.NetPnL
		} else {
			breakeven++
		}
		h.PnL += f.NetPnL
		closedGross += f.GrossPnL
		closedFees += f.Commission
	}
	a := res.Accounting
	if a.Unattributed != 0 || a.Completed != len(all) || a.Wins != wins || a.Losses != losses || a.Breakeven != breakeven || res.Full.Trades != len(all) ||
		!simClose(a.ClosedNetPnL, h.PnL) || !simClose(a.ClosedGrossPnL, closedGross) || !simClose(a.ClosedCommission, closedFees) ||
		!simClose(a.NetGains, netGains) || !simClose(a.NetLosses, netLosses) || !simClose(a.PaidCommission, a.ClosedCommission+a.OpenCommission) ||
		!simClose(a.EquityChange, res.Full.Capital-initial) || !simClose(a.EquityChange, a.ClosedNetPnL+a.OpenMarkedNetPnL) ||
		!simClose(a.ReconciliationResidual+initial, initial) || !simClose(a.Turnover, journalTurnover) {
		return fail("closed receipts/open mark/turnover do not reconcile with basket accounting")
	}
	portfolio := res.Cash
	for _, pos := range res.Positions {
		if pos.Shares <= 0 || !simFinite(pos.Mark) || pos.Mark <= 0 {
			return fail("unsupported/invalid open cash-long position")
		}
		portfolio += float64(pos.Shares) * pos.Mark
	}
	if !simClose(portfolio, res.Full.Capital) || !simFinite(h.EquityMaxDDPct) {
		return fail("cash plus marked positions differs from capital")
	}
	h.Trades = len(all)
	h.PF, h.PFState = simRatio(netGains, netLosses, len(all))
	if h.Trades > 0 {
		h.Win = 100 * float64(wins) / float64(h.Trades)
	}
	days := make([]string, 0, len(byDay))
	for day := range byDay {
		days = append(days, day)
	}
	sort.Strings(days)
	h.From, h.To, h.Days = days[0], days[len(days)-1], len(days)
	running, peak := 0., 0.
	for _, day := range days {
		d := *byDay[day]
		h.Daily = append(h.Daily, d)
		running += d.PnL
		peak = math.Max(peak, running)
		h.MaxDD = math.Max(h.MaxDD, peak-running)
	}
	h.WorstPFState = "no_windows"
	if len(days) >= tune.RollingWindow {
		var windowPnls []float64
		worstRatio := math.Inf(1)
		for start := 0; start+tune.RollingWindow <= len(days); start++ {
			sum, gain, loss, n := 0., 0., 0., 0
			for _, d := range h.Daily[start : start+tune.RollingWindow] {
				sum += d.PnL
				gain += d.NetGains
				loss += d.NetLosses
				n += d.N
			}
			pf, state := simRatio(gain, loss, n)
			if n > 0 && sum > 0 && ((pf != nil && *pf >= tune.PFFloor) || state == "no_losses") {
				h.OkPct++
			}
			rank := math.Inf(1)
			if pf != nil {
				rank = *pf
			} else if state != "no_losses" {
				rank = 0
			}
			if len(windowPnls) == 0 || rank < worstRatio {
				worstRatio = rank
				h.WorstPF, h.WorstPFState = pf, state
			}
			if len(windowPnls) == 0 || sum < h.WorstPnl {
				h.WorstPnl = sum
			}
			windowPnls = append(windowPnls, sum)
		}
		h.WindowsN = len(windowPnls)
		h.OkPct = h.OkPct / float64(h.WindowsN) * 100
		sort.Float64s(windowPnls)
		h.Median = windowPnls[len(windowPnls)/2]
	}
	// Also validate optional accounting fields before the caller writes any
	// monthly output. Cross-file crash consistency has its own release gate.
	if _, err := json.Marshal(h); err != nil {
		return fail("nonserializable simulation accounting: " + err.Error())
	}
	return all, h, nil
}

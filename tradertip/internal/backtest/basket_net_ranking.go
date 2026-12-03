package backtest

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"tradertip/internal/risk"
)

// BasketNetRanking freezes a historical estimate before the first evaluation
// decision. The receipt binds the training replay which produced the labels.
type BasketNetRanking struct {
	TrainedBefore       time.Time
	TrainingResultID    string
	MinimumSessions     int
	Estimates           []BasketNetEstimate
	SignalWindowMinutes int                       `json:",omitempty"`
	Windows             []BasketNetWindowEstimate `json:",omitempty"`
}

type BasketNetEstimate struct {
	Ticker        string
	Sessions      int
	ClosedTrades  int
	MeanNetReturn float64 // fractional after-cost return, equally weighted by session
}

// BasketNetWindowEstimate uses the Moscow clock of the closed signal bar.
// Submission delays cannot move a candidate to another window.
type BasketNetWindowEstimate struct {
	StartMinute int
	Estimate    BasketNetEstimate
}

func validNetEstimate(e BasketNetEstimate) bool {
	return e.Ticker != "" && strings.TrimSpace(e.Ticker) == e.Ticker &&
		e.Sessions > 0 && e.ClosedTrades >= e.Sessions && finiteBasketValue(e.MeanNetReturn)
}

func validNetWindow(minutes int) bool { return minutes >= 5 && 1440%minutes == 0 }

func netWindowStart(at time.Time, minutes int) int {
	at = at.In(risk.MSK)
	return (at.Hour()*60 + at.Minute()) / minutes * minutes
}

func netWindowLess(a, b BasketNetWindowEstimate) bool {
	return a.Estimate.Ticker < b.Estimate.Ticker || a.Estimate.Ticker == b.Estimate.Ticker && a.StartMinute < b.StartMinute
}

func (r *BasketNetRanking) valid() bool {
	if r == nil || r.TrainedBefore.IsZero() || !basketValidDigest(r.TrainingResultID) ||
		r.MinimumSessions < 2 || r.MinimumSessions > 250 {
		return false
	}
	if r.SignalWindowMinutes != 0 {
		if !validNetWindow(r.SignalWindowMinutes) || len(r.Estimates) != 0 || len(r.Windows) == 0 || len(r.Windows) > 5000 {
			return false
		}
		for i, row := range r.Windows {
			if !validNetEstimate(row.Estimate) || row.StartMinute < 0 || row.StartMinute >= 1440 ||
				row.StartMinute%r.SignalWindowMinutes != 0 || i > 0 && !netWindowLess(r.Windows[i-1], row) {
				return false
			}
		}
		return true
	}
	if len(r.Windows) != 0 || len(r.Estimates) == 0 || len(r.Estimates) > 1000 {
		return false
	}
	var previous string
	for _, e := range r.Estimates {
		if !validNetEstimate(e) || e.Ticker <= previous {
			return false
		}
		previous = e.Ticker
	}
	return true
}

func (r *BasketNetRanking) assess(event BasketQualityEvent) BasketQualityEvent {
	if event.At.Before(r.TrainedBefore) {
		event.Reason = "net_estimate_not_yet_available"
		return event
	}
	event.ObservationThrough = r.TrainedBefore
	estimate, ok := r.estimate(event.Ticker, event.At)
	if !ok {
		event.Reason = "net_estimate_missing"
		return event
	}
	event.NetEstimate = &estimate
	event.Measured = estimate.Sessions >= r.MinimumSessions
	switch {
	case !event.Measured:
		event.Reason = "insufficient_net_estimate_sessions"
	case estimate.MeanNetReturn <= 0:
		event.Reason = "nonpositive_net_expectation"
	default:
		event.Allowed, event.Reason = true, ""
	}
	return event
}

func (r *BasketNetRanking) estimate(ticker string, at time.Time) (BasketNetEstimate, bool) {
	if r.SignalWindowMinutes != 0 {
		key := BasketNetWindowEstimate{StartMinute: netWindowStart(at, r.SignalWindowMinutes), Estimate: BasketNetEstimate{Ticker: ticker}}
		i := sort.Search(len(r.Windows), func(i int) bool { return !netWindowLess(r.Windows[i], key) })
		if i < len(r.Windows) && !netWindowLess(key, r.Windows[i]) {
			return r.Windows[i].Estimate, true
		}
		return BasketNetEstimate{}, false
	}
	i := sort.Search(len(r.Estimates), func(i int) bool { return r.Estimates[i].Ticker >= ticker })
	if i < len(r.Estimates) && r.Estimates[i].Ticker == ticker {
		return r.Estimates[i], true
	}
	return BasketNetEstimate{}, false
}

// FitBasketNetRanking uses only complete long lifecycles with a matched
// window-close execution receipt. Incomplete and future closes are excluded;
// repeated observations of a terminal fill are rejected.
func FitBasketNetRanking(result *BasketResult, resultID string, cutoff time.Time, minimumSessions int) (BasketNetRanking, error) {
	return fitBasketNetRanking(result, resultID, cutoff, minimumSessions, 0)
}

// FitBasketWindowNetRanking learns distinct after-cost returns for each ticker
// and signal window. A missing window never falls back to the whole-day mean.
func FitBasketWindowNetRanking(result *BasketResult, resultID string, cutoff time.Time, minimumSessions, windowMinutes int) (BasketNetRanking, error) {
	if !validNetWindow(windowMinutes) || result == nil || result.Clock == nil {
		return BasketNetRanking{}, fmt.Errorf("training requires a declared window and execution clock")
	}
	return fitBasketNetRanking(result, resultID, cutoff, minimumSessions, windowMinutes)
}

func fitBasketNetRanking(result *BasketResult, resultID string, cutoff time.Time, minimumSessions, windowMinutes int) (BasketNetRanking, error) {
	r := BasketNetRanking{TrainedBefore: cutoff, TrainingResultID: resultID, MinimumSessions: minimumSessions, SignalWindowMinutes: windowMinutes}
	if result == nil || result.Full.InputError != "" || result.Accounting.Unattributed != 0 ||
		cutoff.IsZero() || !basketValidDigest(resultID) || minimumSessions < 2 || minimumSessions > 250 {
		return r, fmt.Errorf("training requires accounted basket results and a frozen cutoff")
	}
	type fillKey struct {
		ticker string
		bar    int
	}
	exits := make(map[fillKey]time.Time)
	for _, event := range result.ExitEvents {
		if event.Status != "filled" || event.Remaining != 0 || event.Shares <= 0 || event.AvailableAt.IsZero() {
			continue
		}
		key := fillKey{event.Ticker, event.ExecutionBar}
		if _, exists := exits[key]; exists {
			return r, fmt.Errorf("ambiguous training execution on %s", event.Ticker)
		}
		exits[key] = event.AvailableAt
	}
	entries := make(map[fillKey]BasketEntryEvent)
	if windowMinutes != 0 {
		for _, event := range result.EntryEvents {
			if event.Reason != "filled" || event.Shares <= 0 {
				continue
			}
			key := fillKey{event.Ticker, event.ExecutionBar}
			if _, exists := entries[key]; exists {
				return r, fmt.Errorf("ambiguous training entry on %s", event.Ticker)
			}
			entries[key] = event
		}
	}
	type session struct {
		returnSum float64
		trades    int
	}
	type cell struct {
		ticker string
		window int
	}
	byCell := map[cell]map[string]session{}
	for _, trade := range result.Trades {
		if trade.Short || trade.Ticker == "" {
			return r, fmt.Errorf("training requires long-only identified trades")
		}
		key := fillKey{trade.Ticker, trade.ExitTime}
		at, exists := exits[key]
		if !exists {
			return r, fmt.Errorf("training trade lacks a timed execution on %s", trade.Ticker)
		}
		delete(exits, key)
		if !at.Before(cutoff) {
			continue
		}
		f := trade.Financials
		if f == nil || !finiteBasketValue(f.EntryNotional) || f.EntryNotional <= 0 ||
			!finiteBasketValue(f.NetPnL) || !finiteBasketValue(f.Commission) || f.Commission < 0 ||
			!finiteBasketValue(f.GrossPnL) || math.Abs(f.GrossPnL-f.Commission-f.NetPnL) > math.Max(1e-8, math.Abs(f.NetPnL)*1e-12) {
			return r, fmt.Errorf("training trade has incomplete money evidence on %s", trade.Ticker)
		}
		bucket := cell{ticker: trade.Ticker}
		if windowMinutes != 0 {
			key := fillKey{trade.Ticker, trade.EntryTime}
			entry, ok := entries[key]
			minutes := result.Clock.SignalMinutes[trade.Ticker]
			signalAt := entry.SignalBarBegin.Add(time.Duration(minutes) * time.Minute)
			if !ok || minutes <= 0 || minutes >= 1440 || entry.SignalBarBegin.IsZero() ||
				entry.RequestAt.Before(signalAt) || !entry.AvailableAt.After(entry.RequestAt) || entry.AvailableAt.After(at) {
				return r, fmt.Errorf("training trade lacks causal entry evidence on %s", trade.Ticker)
			}
			delete(entries, key)
			bucket.window = netWindowStart(signalAt, windowMinutes)
		}
		days := byCell[bucket]
		if days == nil {
			days = map[string]session{}
			byCell[bucket] = days
		}
		day := at.In(risk.MSK).Format(time.DateOnly)
		label := days[day]
		label.returnSum += f.NetPnL / f.EntryNotional
		label.trades++
		days[day] = label
	}
	for bucket, sessions := range byCell {
		dates := make([]string, 0, len(sessions))
		for day := range sessions {
			dates = append(dates, day)
		}
		sort.Strings(dates)
		estimate := BasketNetEstimate{Ticker: bucket.ticker, Sessions: len(dates)}
		for _, day := range dates {
			label := sessions[day]
			estimate.MeanNetReturn += label.returnSum / float64(label.trades)
			estimate.ClosedTrades += label.trades
		}
		estimate.MeanNetReturn /= float64(estimate.Sessions)
		if windowMinutes == 0 {
			r.Estimates = append(r.Estimates, estimate)
		} else {
			r.Windows = append(r.Windows, BasketNetWindowEstimate{StartMinute: bucket.window, Estimate: estimate})
		}
	}
	sort.Slice(r.Estimates, func(i, j int) bool { return r.Estimates[i].Ticker < r.Estimates[j].Ticker })
	sort.Slice(r.Windows, func(i, j int) bool { return netWindowLess(r.Windows[i], r.Windows[j]) })
	if !r.valid() {
		return r, fmt.Errorf("no usable frozen net estimates")
	}
	return r, nil
}

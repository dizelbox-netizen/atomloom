package main

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"sort"
	"strings"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

// Primary price eligibility is independent of auxiliary strategy timeframes.
// A failed H1 request must not erase a valid primary observation for protection.
func sourceQuotePriceIssue(q Quote, now time.Time, requireTiming bool) string {
	if q.PriceDataIssue != "" {
		return q.PriceDataIssue
	}
	if q.Error != "" {
		return "source_price_error"
	}
	if q.SanityBad {
		return "source_price_sanity_guard"
	}
	if q.Price <= 0 || math.IsNaN(q.Price) || math.IsInf(q.Price, 0) {
		return "source_price_invalid"
	}
	if q.EntryMarket == nil {
		if requireTiming {
			return "source_price_time_missing"
		}
		return ""
	}
	primary := *q.EntryMarket
	primary.Dependencies = nil
	if err := primary.ValidateFreshness(now); err != nil {
		return err.Error()
	}
	return ""
}

// Unknown prices never become cached fallback prices. Source archives remain
// unchanged; rejected observations keep their explicit reason on the quote.
func (e *Engine) sanitizeSourceQuotes(quotes []Quote, now time.Time) {
	sanitizePriceQuotes(quotes, now, e.entryFreshnessRequired())
}

func sanitizePriceQuotes(quotes []Quote, now time.Time, requireTiming bool) {
	counts := map[string]int{}
	for _, q := range quotes {
		counts[q.Ticker]++
	}
	for i := range quotes {
		q := &quotes[i]
		stripUnusableSignal(q)
		issue := sourceQuotePriceIssue(*q, now, requireTiming)
		if counts[q.Ticker] > 1 {
			issue = "duplicate_source_price"
		}
		if issue == "" {
			sanitizeDerivedQuote(q)
			stripUnusableSignal(q)
			continue
		}
		entryIssue, sourceError := q.EntryDataIssue, q.Error
		if entryIssue == "" {
			entryIssue = issue
		}
		if sourceError == "" {
			sourceError = "Нет пригодной текущей цены: " + issue
		}
		// No derived metric from an invalid series is a usable observation. This
		// also prevents NaN/Inf from breaking decision/audit/API serialization.
		*q = Quote{Ticker: q.Ticker, Name: q.Name, Sector: q.Sector, Priority: q.Priority,
			EntryMarket: trades.CopyEntryMarketData(q.EntryMarket), EntryDataIssue: entryIssue, PriceDataIssue: issue,
			Error: sourceError, SanityBad: q.SanityBad, Raw: strategy.Hold, Signal: strategy.Hold}
	}
}

// Keep a valid primary price usable for protection while quarantining broken
// derived metrics. Zeroed metrics are explicitly marked, never training input.
func sanitizeDerivedQuote(q *Quote) {
	if q.RegimeIssue != "" {
		// Fetch may replace EntryDataIssue with the independent timestamp/data
		// observation outcome. Keep the closed-price classification failure
		// authoritative for signals, feature recording and stop recalculation.
		q.DerivedDataIssue, q.StopInputsIssue = q.RegimeIssue, q.RegimeIssue
		if q.EntryDataIssue == "" {
			q.EntryDataIssue = q.RegimeIssue
		}
		stripUnusableSignal(q)
	}
	bad := false
	if q.Volatility < 0 || math.IsNaN(q.Volatility) || math.IsInf(q.Volatility, 0) {
		q.StopInputsIssue = "stop_volatility_unavailable"
		bad = true
	}
	v := reflect.ValueOf(q).Elem()
	for i := 0; i < v.NumField(); i++ {
		f := v.Field(i)
		if f.CanSet() && f.Kind() == reflect.Float64 && (math.IsNaN(f.Float()) || math.IsInf(f.Float(), 0)) {
			f.SetFloat(0)
			bad = true
		}
	}
	for _, values := range [][]float64{q.Indicators, q.Strats} {
		for _, x := range values {
			if math.IsNaN(x) || math.IsInf(x, 0) {
				bad = true
			}
		}
	}
	for _, x := range q.StratsMap {
		if math.IsNaN(x) || math.IsInf(x, 0) {
			bad = true
		}
	}
	if bad {
		q.DerivedDataIssue = "nonfinite_or_invalid_derived_metrics"
		if q.EntryDataIssue == "" {
			q.EntryDataIssue = q.DerivedDataIssue
		}
		stripUnusableSignal(q)
	}
}

func stripUnusableSignal(q *Quote) {
	if q.EntryDataIssue == "" {
		return
	}
	q.Raw, q.Signal = strategy.Hold, strategy.Hold
	q.Score, q.AITarget, q.AIAcc = 0, 0, 0
	q.AIAccN = 0
	q.AIDriven, q.AIStrongBuy = false, false
	q.Indicators, q.Strats, q.StratsMap = nil, nil, nil
	q.ai2Observation, q.ai2ObservationID = "", ""
	q.aiObservation, q.aiObservationID, q.aiClassifierModel = "", "", ""
	q.forecastObservation, q.forecastObservationID, q.forecastParameters = "", "", ""
	q.Strategy = ""
	q.traceScore, q.traceModel, q.traceEdge = 0, 0, 0
	q.HTFOK, q.HTFDown, q.H1OK, q.H1Down = false, false, false, false
}

type positionPriceObservation struct {
	Price float64
	At    time.Time
	Basis string
}

func usablePositionObservation(m positionPriceObservation, held int, now time.Time, requireTiming bool) bool {
	if held == 0 || m.Price <= 0 || math.IsNaN(m.Price) || math.IsInf(m.Price, 0) {
		return false
	}
	switch m.Basis {
	case "source_bar":
	case "broker_l1_bid":
		if held <= 0 {
			return false
		}
	case "broker_l1_ask":
		if held >= 0 {
			return false
		}
	default:
		return false
	}
	if m.At.IsZero() {
		return m.Basis == "source_bar" && !requireTiming
	}
	return !m.At.After(now) && now.Sub(m.At) <= trades.EntrySignalTTL
}

func (e *Engine) projectedPositionExitNet(mark positionPriceObservation, qty int, average, bookedNet float64) (float64, bool) {
	cost := e.cost
	if mark.Basis != "source_bar" {
		// An observed bid or ask already includes the spread.
		cost.SpreadPct = 0
	}
	fill, fee := cost.TotalCost(mark.Price, max(qty, -qty), qty < 0)
	return execution.ProjectedExitNet(qty, average, bookedNet, fill, fee)
}

// L1 evidence is for bounded reductions. A wide spread must not prevent an
// established stop; depth and executable quantity are not established by L1.
func brokerPositionPrice(q broker.Quote, held int, now time.Time) (positionPriceObservation, bool) {
	if held == 0 || q.At.IsZero() || q.At.After(now) || now.Sub(q.At) > trades.EntrySignalTTL {
		return positionPriceObservation{}, false
	}
	for _, v := range []float64{q.Bid, q.Ask} {
		if v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
			return positionPriceObservation{}, false
		}
	}
	if q.Bid > 0 && q.Ask > 0 && q.Ask < q.Bid {
		return positionPriceObservation{}, false
	}
	if held > 0 && q.Bid > 0 {
		return positionPriceObservation{q.Bid, q.At, "broker_l1_bid"}, true
	}
	if held < 0 && q.Ask > 0 {
		return positionPriceObservation{q.Ask, q.At, "broker_l1_ask"}, true
	}
	return positionPriceObservation{}, false
}

func (e *Engine) positionPriceObservations(ctx context.Context, quotes []Quote, pos map[string]int) map[string]positionPriceObservation {
	marks := map[string]positionPriceObservation{}
	now := time.Now()
	counts := map[string]int{}
	for _, q := range quotes {
		counts[q.Ticker]++
	}
	for _, q := range quotes {
		if counts[q.Ticker] == 1 && pos[q.Ticker] != 0 && sourceQuotePriceIssue(q, now, e.entryFreshnessRequired()) == "" {
			at := time.Time{}
			if q.EntryMarket != nil {
				at = q.EntryMarket.ObservedAt
			}
			marks[q.Ticker] = positionPriceObservation{q.Price, at, "source_bar"}
		}
	}
	keys := make([]string, 0, len(pos))
	for ticker, qty := range pos {
		if qty != 0 {
			keys = append(keys, ticker)
		}
	}
	sort.Strings(keys)
	for _, ticker := range keys {
		if _, ok := marks[ticker]; ok {
			continue
		}
		if ctx.Err() != nil {
			break
		}
		q, err := broker.ReadQuote(ctx, e.br, ticker)
		if err != nil {
			continue
		}
		if m, ok := brokerPositionPrice(q, pos[ticker], time.Now()); ok {
			marks[ticker] = m
		}
	}
	for ticker, m := range marks {
		if !usablePositionObservation(m, pos[ticker], time.Now(), e.entryFreshnessRequired()) {
			delete(marks, ticker)
		}
	}
	for i := range quotes {
		q := &quotes[i]
		q.PositionRiskPrice, q.PositionPriceSource, q.PositionPriceTime, q.PositionPriceIssue = 0, "", "", ""
		if pos[q.Ticker] == 0 {
			continue
		}
		m, ok := marks[q.Ticker]
		if !ok {
			q.PositionPriceIssue = "current_position_price_unavailable"
			continue
		}
		q.PositionRiskPrice, q.PositionPriceSource = m.Price, m.Basis
		if !m.At.IsZero() {
			q.PositionPriceTime = m.At.UTC().Format(time.RFC3339Nano)
		}
	}
	return marks
}

func (e *Engine) agentProtectionActionsFromPrices(marks map[string]positionPriceObservation, pos map[string]int, acts []Action) []Action {
	prices := map[string]float64{}
	for ticker, m := range marks {
		if usablePositionObservation(m, pos[ticker], time.Now(), e.entryFreshnessRequired()) {
			prices[ticker] = m.Price
		}
	}
	out := e.agentProtectionActionsWithPrices(prices, pos, acts)
	for i := range out {
		if m, ok := marks[out[i].Ticker]; ok && m.Basis != "source_bar" && strings.HasPrefix(out[i].Reason, "ИИ-агент:") {
			out[i].Reason += fmt.Sprintf(" (%s %.8g, время %s)", m.Basis, m.Price, m.At.UTC().Format(time.RFC3339Nano))
		}
	}
	return out
}

// An admitted mark can trigger an established stop even when other derived
// metrics are unusable. This layer cannot ratchet stops or authorize entries.
func (e *Engine) positionPriceStopActions(marks map[string]positionPriceObservation, pos map[string]int, avgp map[string]float64, acts []Action) []Action {
	e.mu.Lock()
	triggered := map[string]Action{}
	for ticker, m := range marks {
		if !usablePositionObservation(m, pos[ticker], time.Now(), e.entryFreshnessRequired()) {
			continue
		}
		qty := pos[ticker]
		lp := e.ledger[ticker]
		if qty == 0 || lp == nil || lp.qty != qty {
			continue
		}
		stop := e.stops[ticker]
		if qty < 0 {
			stop = e.shortStops[ticker]
		}
		hit := stop > 0 && !math.IsNaN(stop) && !math.IsInf(stop, 0) && ((qty > 0 && m.Price <= stop) || (qty < 0 && m.Price >= stop))
		panicHit := qty > 0 && e.cfg.PanicStopPct > 0 && avgp[ticker] > 0 && m.Price <= avgp[ticker]*(1-e.cfg.PanicStopPct)
		if !hit && !panicHit {
			continue
		}
		n := qty
		if n < 0 {
			n = -n
		}
		reason := fmt.Sprintf("стоп-лосс: %s %.8g, исходный стоп %.8g, время %s", m.Basis, m.Price, stop, m.At.UTC().Format(time.RFC3339Nano))
		if panicHit && !hit {
			reason = fmt.Sprintf("панический стоп: %s %.8g, время %s", m.Basis, m.Price, m.At.UTC().Format(time.RFC3339Nano))
		}
		triggered[ticker] = Action{Ticker: ticker, IsBuy: qty < 0, Cover: qty < 0, Shares: n, Price: 0, EODExit: true, Reason: reason}
	}
	e.mu.Unlock()
	if len(triggered) == 0 {
		return acts
	}
	out := make([]Action, 0, len(acts)+len(triggered))
	for _, a := range acts {
		if _, closing := triggered[a.Ticker]; !closing {
			out = append(out, a)
		}
	}
	keys := make([]string, 0, len(triggered))
	for ticker := range triggered {
		keys = append(keys, ticker)
	}
	sort.Strings(keys)
	for _, ticker := range keys {
		out = append(out, triggered[ticker])
	}
	return out
}

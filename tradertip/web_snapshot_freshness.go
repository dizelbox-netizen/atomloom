package main

import (
	"time"

	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

// Publication rechecks eligibility at read time. A new HTTP/SSE response cannot
// renew an old observation. The underlying cycle/archive remains unchanged.
func publishedQuotes(quotes []Quote, now time.Time) []Quote {
	out := append([]Quote{}, quotes...)
	for i := range out {
		q := &out[i]
		q.EntryMarket = trades.CopyEntryMarketData(q.EntryMarket)
		q.Indicators = append([]float64(nil), q.Indicators...)
		q.Strats = append([]float64(nil), q.Strats...)
		q.ProviderIssues = append([]strategy.ProviderIssue(nil), q.ProviderIssues...)
		if q.StratsMap != nil {
			m := make(map[string]float64, len(q.StratsMap))
			for name, value := range q.StratsMap {
				m[name] = value
			}
			q.StratsMap = m
		}
		if q.EntryDataIssue == "" {
			if err := q.EntryMarket.ValidateFreshness(now); err != nil {
				q.EntryDataIssue = err.Error()
			}
		}
	}
	sanitizePriceQuotes(out, now, true)
	for i := range out {
		q := &out[i]
		if q.EntryDataIssue != "" {
			q.BuyBudget, q.ShortBudget, q.BuyLimit, q.SellLimit = 0, 0, 0, 0
			q.Reason = "Сигнал недоступен: " + q.EntryDataIssue
		}
	}
	return out
}

func signalCalculationIssue(q Quote) string {
	switch {
	case q.EntryDataIssue != "":
		return q.EntryDataIssue
	case q.PriceDataIssue != "":
		return q.PriceDataIssue
	case q.Error != "":
		return "source_price_error"
	case q.Price <= 0 || !fillNumber(q.Price):
		return "entry_data_missing"
	case q.Signal != strategy.Buy && q.Signal != strategy.Sell && q.Signal != strategy.Hold:
		return "strategy_signal_unavailable"
	}
	return ""
}

// Additive transport fields leave the engine/decision Quote schema unchanged.
type publishedQuote struct {
	Quote
	PriceValidUntil  string          `json:"priceValidUntil,omitempty"`
	SignalValidUntil string          `json:"signalValidUntil,omitempty"`
	LastMapPrice     *marketMapPrice `json:"lastMapPrice,omitempty"`
}

type marketMapPrice struct {
	Price    float64    `json:"price"`
	BarBegin time.Time  `json:"barBegin"`
	ClosedAt *time.Time `json:"closedAt,omitempty"`
}

func (p marketMapPrice) validAt(now time.Time, requireSandboxClose bool) bool {
	if !fillNumber(p.Price) || p.Price <= 0 || p.BarBegin.IsZero() || p.BarBegin.After(now) {
		return false
	}
	if p.ClosedAt == nil {
		return !requireSandboxClose
	}
	if !p.ClosedAt.After(p.BarBegin) || p.ClosedAt.After(now) {
		return false
	}
	return !requireSandboxClose || p.BarBegin.Equal(p.BarBegin.Truncate(5*time.Minute)) && p.ClosedAt.Equal(p.BarBegin.Add(5*time.Minute))
}

func marketValidity(m *trades.EntryMarketData, dependencies bool) string {
	if m == nil {
		return ""
	}
	copy := *m
	if !dependencies {
		copy.Dependencies = nil
	}
	if copy.Validate() != nil {
		return ""
	}
	expires := copy.ObservedAt.Add(trades.EntrySignalTTL)
	limit := func(observed, barUntil time.Time) {
		for _, at := range []time.Time{observed.Add(trades.EntrySignalTTL), barUntil} {
			if at.Before(expires) {
				expires = at
			}
		}
	}
	limit(copy.ObservedAt, copy.BarValidUntil())
	for _, dep := range copy.Dependencies {
		limit(dep.ObservedAt, dep.BarValidUntil())
	}
	return expires.UTC().Format(time.RFC3339Nano)
}

func quoteTransport(quotes []Quote) []publishedQuote {
	out := make([]publishedQuote, 0, len(quotes))
	for _, q := range quotes {
		p := publishedQuote{Quote: q}
		if q.PriceDataIssue == "" && q.Price > 0 {
			p.PriceValidUntil = marketValidity(q.EntryMarket, false)
		}
		if q.EntryDataIssue == "" {
			p.SignalValidUntil = marketValidity(q.EntryMarket, true)
		}
		out = append(out, p)
	}
	return out
}

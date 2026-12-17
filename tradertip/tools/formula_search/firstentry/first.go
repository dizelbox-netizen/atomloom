// Package firstentry tests delayed initial buys on an isolated historical account.
// It has no broker client. Calling Reason cannot place or modify an order.
package firstentry

import (
	"math"
	"sort"
	"time"

	"github.com/shopspring/decimal"
)

var moscow = time.FixedZone("MSK", 3*60*60)

type Sale struct {
	KnownAt  int64
	Strategy uint64
	Positive bool
}

type History map[string][]Sale

// Prior takes the last fully executed exit strictly before the signal.
// A partial sale, a later fill and a same-instant update cannot unlock entry.
func (h History) Prior(ticker string, at time.Time) (Sale, bool) {
	events := h[ticker]
	idx := sort.Search(len(events), func(i int) bool { return events[i].KnownAt >= at.Unix() })
	if idx == 0 {
		return Sale{}, false
	}
	sale := events[idx-1]
	t := time.Unix(sale.KnownAt, 0)
	return sale, sale.Strategy != 0 && sameDate(t, at) && at.Sub(t) <= 2*time.Hour
}

func sameDate(a, b time.Time) bool {
	return a.In(moscow).Format(time.DateOnly) == b.In(moscow).Format(time.DateOnly)
}

type probe struct {
	since, last time.Time
	price, low  decimal.Decimal
}

// One Book per account and execution scenario. A probe can be confirmed by
// any long strategy for that ticker. All prices refer to eligible signals.
type Book struct{ pending map[string]probe }

// Reason returns an empty string if the first-entry filter permits a candidate.
// Call only after the normal admission, cooldown and re-entry checks.
func (b *Book) Reason(mode, ticker string, strategy uint64, at time.Time, price float64, lastSale time.Time, history History) string {
	if mode == "limits" {
		return ""
	}
	if ticker == "" || strategy == 0 || at.IsZero() || lastSale.After(at) || price <= 0 || math.IsNaN(price) || math.IsInf(price, 0) {
		return "invalid"
	}
	switch mode {
	case "wait", "advance", "dip", "recover", "shadow", "winner", "same":
	default:
		return "invalid"
	}
	if !lastSale.IsZero() && sameDate(at, lastSale) {
		delete(b.pending, ticker)
		return ""
	}
	switch mode {
	case "shadow", "winner", "same":
		sale, ok := history.Prior(ticker, at)
		if !ok {
			return "noSale"
		}
		if mode != "shadow" && !sale.Positive {
			return "notPositive"
		}
		if mode == "same" && sale.Strategy != strategy {
			return "otherStrategy"
		}
		return ""
	}
	if b.pending == nil {
		b.pending = make(map[string]probe)
	}
	p, ok := b.pending[ticker]
	if ok && !at.After(p.last) {
		return "invalid"
	}
	mark := decimal.NewFromFloat(price)
	if !ok || !sameDate(p.since, at) || at.Sub(p.since) > 90*time.Minute {
		b.pending[ticker] = probe{at, at, mark, mark}
		return "observe"
	}
	before := p.low
	p.low = decimal.Min(p.low, mark)
	p.last = at
	b.pending[ticker] = p
	if at.Sub(p.since) < 15*time.Minute {
		return "tooSoon"
	}
	switch mode {
	case "advance":
		if mark.LessThan(p.price.Mul(decimal.New(1008, -3))) {
			return "noRise"
		}
	case "dip":
		if mark.GreaterThan(p.price.Mul(decimal.New(992, -3))) {
			return "noDip"
		}
	case "recover":
		if before.GreaterThan(p.price.Mul(decimal.New(992, -3))) {
			return "noDip"
		}
		if mark.GreaterThan(p.price) || mark.LessThan(before.Mul(decimal.New(1003, -3))) {
			return "noRecovery"
		}
	}
	return ""
}

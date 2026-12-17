// Package pairguard scores prior, fully settled long positions in an
// independent paper account. It is deliberately isolated from live orders.
package pairguard

import (
	"errors"
	"sort"
	"time"
)

type Pair struct {
	Number uint64
	Ticker string
}

// Settlement is an observation in the reference account, dated when the
// final fill became known. Return is net of costs, in 1e-8 of the entry debit.
type Settlement struct {
	Pair    Pair
	KnownAt int64
	Return  int64
}
type Book struct{ byPair map[Pair][]Settlement }
type Score struct {
	N                 int
	Total, Best, Last int64
}

const (
	maxReturn = 2_000_000
	window    = 90 * 24 * time.Hour
	maxTrades = 12
)

func New(rows []Settlement) (*Book, error) {
	if len(rows) == 0 {
		return nil, errors.New("missing reference ledger")
	}
	b := &Book{byPair: make(map[Pair][]Settlement)}
	for _, row := range rows {
		prior := b.byPair[row.Pair]
		if row.KnownAt <= 0 || row.Pair.Number == 0 || row.Pair.Ticker == "" || len(prior) > 0 && prior[len(prior)-1].KnownAt >= row.KnownAt {
			return nil, errors.New("invalid or unordered reference settlements")
		}
		row.Return = max(-maxReturn, min(maxReturn, row.Return))
		b.byPair[row.Pair] = append(prior, row)
	}
	return b, nil
}

// Before excludes a settlement in the decision second. Lookups do not mutate
// the ledger, so replay order, concurrency, and cache warming have no effect.
func (b *Book) Before(pair Pair, at time.Time) (Score, error) {
	if b == nil || len(b.byPair) == 0 || pair.Number == 0 || pair.Ticker == "" || at.Unix() <= 0 {
		return Score{}, errors.New("invalid decision or missing reference ledger")
	}
	series := b.byPair[pair]
	end := sort.Search(len(series), func(i int) bool { return series[i].KnownAt >= at.Unix() })
	from := at.Add(-window).Unix()
	var s Score
	for i := end - 1; i >= 0 && s.N < maxTrades; i-- {
		z := series[i]
		if z.KnownAt < from {
			break
		}
		if s.N == 0 {
			s.Last, s.Best = z.KnownAt, z.Return
		}
		s.N++
		s.Total += z.Return
		s.Best = max(s.Best, z.Return)
	}
	return s, nil
}

func (s Score) Allow(mode string) (bool, error) {
	switch mode {
	case "pause":
		return s.N < 5 || s.Total > 0, nil
	case "earned":
		return s.N >= 5 && s.Total > 0, nil
	case "robust":
		return s.N >= 5 && s.Total > s.Best && s.Total > 0, nil
	}
	return false, errors.New("unknown paper-account entry rule")
}

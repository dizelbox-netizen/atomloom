package broker

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"strings"
	"time"
)

// AccountSnapshot separates account valuation from spendable RUB. RetrievedAt
// is the local retrieval time, not an exchange timestamp. Broker endpoints are
// not transactional: adapters must reject conflicting/incomplete responses.
type AccountSnapshot struct {
	AccountID       string             `json:"account"`
	RetrievedAt     time.Time          `json:"retrievedAt"`
	Equity          float64            `json:"equity"`
	Cash            float64            `json:"cash"`
	BlockedCash     float64            `json:"blockedCash"`
	AvailableCash   float64            `json:"availableCash"`
	Positions       []Position         `json:"positions"`
	Valuation       string             `json:"valuation"`                 // broker_market or entry_cost (legacy adapters)
	MarketPricesRUB map[string]float64 `json:"marketPricesRub,omitempty"` // per-share current prices from the same portfolio response
}

type AccountSnapshotter interface {
	AccountSnapshot() (AccountSnapshot, error)
}

// AccountSnapshotTTL is a technical freshness bound, not a tunable risk limit.
const AccountSnapshotTTL = 15 * time.Second

// ErrAccountSnapshotStale means a structurally valid observation has expired.
var ErrAccountSnapshotStale = errors.New("account snapshot stale")

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func (s AccountSnapshot) Validate(now time.Time) error {
	if s.RetrievedAt.IsZero() || s.RetrievedAt.After(now.Add(time.Second)) {
		return fmt.Errorf("account snapshot timestamp missing or invalid")
	}
	if !finite(s.Equity) || !finite(s.Cash) || !finite(s.BlockedCash) || !finite(s.AvailableCash) ||
		s.BlockedCash < 0 || s.AvailableCash < 0 || s.AvailableCash > math.Max(0, s.Cash-s.BlockedCash)+.005 {
		return fmt.Errorf("invalid account cash or equity")
	}
	seen := make(map[string]bool)
	for _, p := range s.Positions {
		if strings.TrimSpace(p.Ticker) == "" || seen[p.Ticker] || p.Qty == 0 ||
			p.Qty == -int(^uint(0)>>1)-1 || p.AvgPrice <= 0 || !finite(p.AvgPrice) || !finite(float64(p.Qty)*p.AvgPrice) {
			return fmt.Errorf("invalid or duplicate account position")
		}
		seen[p.Ticker] = true
	}
	if now.Sub(s.RetrievedAt) > AccountSnapshotTTL {
		return ErrAccountSnapshotStale
	}
	return nil
}

// ReconcileMarkedEquity checks the broker's total against cash and signed
// position quantities at the broker's current RUB prices. RetrievedAt dates
// the portfolio read, rather than the exchange's underlying prices.
func (s AccountSnapshot) ReconcileMarkedEquity() bool {
	if s.Valuation != "broker_market" || s.Validate(s.RetrievedAt) != nil || len(s.MarketPricesRUB) != len(s.Positions) {
		return false
	}
	capital := s.Cash
	for _, position := range s.Positions {
		price := s.MarketPricesRUB[position.Ticker]
		if !finite(price) || price <= 0 {
			return false
		}
		capital += float64(position.Qty) * price
	}
	return finite(capital) && math.Abs(capital-s.Equity) <= .005
}

func (s AccountSnapshot) Clone() AccountSnapshot {
	s.Positions = append([]Position{}, s.Positions...)
	s.MarketPricesRUB = maps.Clone(s.MarketPricesRUB)
	return s
}

// ReadAccountSnapshot never falls back after an adapter snapshot error. Legacy
// adapters retain compatibility, but their cost valuation is explicitly marked
// and cannot stand in for a verified broker market valuation.
func ReadAccountSnapshot(b Broker) (AccountSnapshot, error) {
	if b == nil {
		return AccountSnapshot{}, fmt.Errorf("broker disconnected")
	}
	var s AccountSnapshot
	var err error
	if provider, ok := b.(AccountSnapshotter); ok {
		s, err = provider.AccountSnapshot()
	} else {
		s.RetrievedAt = time.Now()
		s.Valuation = "entry_cost"
		s.Positions, err = b.Positions()
		if err == nil {
			s.Cash, err = b.Balance()
		}
		s.AvailableCash, s.Equity = math.Max(0, s.Cash), s.Cash
		for _, p := range s.Positions {
			s.Equity += float64(p.Qty) * p.AvgPrice
		}
	}
	if err != nil {
		return AccountSnapshot{}, fmt.Errorf("account snapshot unavailable: %w", err)
	}
	if err := s.Validate(time.Now()); err != nil {
		return AccountSnapshot{}, err
	}
	return s.Clone(), nil
}

// ShortCollateral sums each short once, in a stable slice order. It is a
// conservative internal reserve, not the broker's margin requirement.
func ShortCollateral(positions []Position, prices map[string]float64, leverage float64) (notional, margin float64) {
	if !finite(leverage) || leverage < 1 {
		leverage = 1
	}
	for _, p := range positions {
		if p.Qty >= 0 {
			continue
		}
		price := math.Max(p.AvgPrice, prices[p.Ticker])
		if !finite(price) || price <= 0 {
			return math.Inf(1), math.Inf(1)
		}
		notional += -float64(p.Qty) * price
	}
	return notional, notional / leverage
}

// Spendable caps the internal risk budget by the broker RUB allowance. Broker
// blocked cash and locally tracked working orders may overlap: use the tighter
// limit instead of adding either reservation to account equity.
func (s AccountSnapshot) Spendable(localReserved, shortNotional, shortMargin float64) float64 {
	if !finite(localReserved) || localReserved < 0 || !finite(shortNotional) || !finite(shortMargin) || shortNotional < 0 || shortMargin < 0 {
		return 0
	}
	return math.Max(0, math.Min(s.AvailableCash, s.Cash-localReserved)-shortNotional-shortMargin)
}

package trades

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"
)

const InitialRiskSchema = "entry-execution-nominal-risk-v1"
const InitialRiskConvention = "sum_entry_fill_vs_original_declared_stop_before_costs"
const MaxInitialRiskLegs = 4096 // bounded evidence, never a trading/research window

func initialRiskFinite(x float64) bool { return !math.IsNaN(x) && !math.IsInf(x, 0) }

// InitialRiskLeg references a consumed execution watermark. It is a local
// observation, not a broker signature or proof of an accepted protective order.
type InitialRiskLeg struct {
	OrderID                                   string `json:"orderID"`
	At                                        string `json:"at"`
	Shares, RequestedShares, CumulativeShares int
	CumulativeNotional                        float64
	LimitPrice, StopDist, FillPrice           float64
}

type InitialRiskBasis struct {
	Schema, Convention, Ticker string
	OpenedShares               int
	NominalRub                 float64
	Legs                       []InitialRiskLeg
	Issue                      string `json:",omitempty"`
	Digest                     string
}

func CopyInitialRisk(b *InitialRiskBasis) *InitialRiskBasis {
	if b == nil {
		return nil
	}
	out := *b
	if b.Legs != nil {
		out.Legs = make([]InitialRiskLeg, len(b.Legs))
		copy(out.Legs, b.Legs)
	}
	return &out
}

func initialRiskAmountEqual(a, b float64) bool {
	return initialRiskFinite(a) && initialRiskFinite(b) && math.Abs(a-b) <= math.Max(.000001, math.Max(math.Abs(a), math.Abs(b))*1e-12)
}

func (l InitialRiskLeg) NominalRisk() (float64, error) {
	if strings.TrimSpace(l.OrderID) == "" || len(l.OrderID) > 1024 || l.Shares <= 0 || l.RequestedShares <= 0 || l.CumulativeShares < l.Shares || l.CumulativeShares > l.RequestedShares ||
		!initialRiskFinite(l.CumulativeNotional) || l.CumulativeNotional <= 0 || !initialRiskFinite(l.LimitPrice) || l.LimitPrice <= 0 || !initialRiskFinite(l.StopDist) || l.StopDist <= 0 || l.StopDist >= 1 || !initialRiskFinite(l.FillPrice) || l.FillPrice <= 0 {
		return 0, fmt.Errorf("initial-risk execution or sizing source invalid")
	}
	at, err := time.Parse(time.RFC3339Nano, l.At)
	if err != nil || at.IsZero() {
		return 0, fmt.Errorf("initial-risk execution time unavailable")
	}
	stop := l.LimitPrice - l.LimitPrice*l.StopDist
	notional, amount := l.FillPrice*float64(l.Shares), (l.FillPrice-stop)*float64(l.Shares)
	if !initialRiskFinite(stop) || stop <= 0 || !initialRiskFinite(notional) || !initialRiskFinite(amount) || amount <= 0 || l.CumulativeNotional < notional && !initialRiskAmountEqual(l.CumulativeNotional, notional) {
		return 0, fmt.Errorf("positive finite nominal risk unavailable")
	}
	return amount, nil
}

func (b *InitialRiskBasis) hash() (string, error) {
	copy := *b
	copy.Digest = ""
	raw, err := json.Marshal(copy)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func (b *InitialRiskBasis) Seal() error {
	if b == nil {
		return fmt.Errorf("initial risk unavailable")
	}
	digest, err := b.hash()
	if err != nil {
		return err
	}
	b.Digest = digest
	return nil
}

// Integrity validates even an explicitly incomplete record. An incomplete
// source never supplies an R denominator; it can retain the known legs.
func (b *InitialRiskBasis) Integrity(ticker string, opened int, availableAt time.Time) error {
	if b == nil || b.Schema != InitialRiskSchema || b.Convention != InitialRiskConvention || b.Ticker != ticker || opened <= 0 || b.OpenedShares != opened ||
		len(b.Legs) > MaxInitialRiskLegs || !initialRiskFinite(b.NominalRub) || b.NominalRub < 0 || len(b.Issue) > 256 {
		return fmt.Errorf("original initial-risk metadata unavailable")
	}
	digest, err := b.hash()
	if err != nil || b.Digest != digest {
		return fmt.Errorf("initial-risk source identity differs")
	}
	type watermark struct {
		shares, requested     int
		notional, limit, stop float64
	}
	orders := map[string]watermark{}
	qty, amount := 0, 0.0
	var prior time.Time
	for _, leg := range b.Legs {
		value, err := leg.NominalRisk()
		if err != nil {
			return err
		}
		at, _ := time.Parse(time.RFC3339Nano, leg.At)
		if at.Before(prior) || !availableAt.IsZero() && at.After(availableAt) || leg.Shares > int(^uint(0)>>1)-qty {
			return fmt.Errorf("initial-risk source not causally available or quantity overflow")
		}
		prior = at
		if old, exists := orders[leg.OrderID]; exists {
			if old.requested != leg.RequestedShares || old.limit != leg.LimitPrice || old.stop != leg.StopDist || leg.CumulativeShares-old.shares != leg.Shares || !initialRiskAmountEqual(leg.CumulativeNotional-old.notional, leg.FillPrice*float64(leg.Shares)) {
				return fmt.Errorf("initial-risk order watermark or original plan changed")
			}
		} else if leg.CumulativeShares == leg.Shares && !initialRiskAmountEqual(leg.CumulativeNotional, leg.FillPrice*float64(leg.Shares)) {
			return fmt.Errorf("initial-risk first execution notional differs")
		}
		orders[leg.OrderID] = watermark{leg.CumulativeShares, leg.RequestedShares, leg.CumulativeNotional, leg.LimitPrice, leg.StopDist}
		qty += leg.Shares
		amount += value
		if !initialRiskFinite(amount) {
			return fmt.Errorf("initial-risk amount overflow")
		}
	}
	if qty > opened || amount != b.NominalRub || b.Issue == "" && (qty != opened || amount <= 0) {
		return fmt.Errorf("initial-risk amount or entry coverage differs")
	}
	return nil
}

func (b *InitialRiskBasis) Denominator(ticker string, opened int, availableAt time.Time) (float64, error) {
	if err := b.Integrity(ticker, opened, availableAt); err != nil {
		return 0, err
	}
	if b.Issue != "" {
		return 0, fmt.Errorf("initial-risk source incomplete")
	}
	return b.NominalRub, nil
}

// R is tied to net PnL already admitted separately. This proves the local
// denominator arithmetic; full historical execution lineage remains distinct.
func VerifyInitialRisk(t Trade, at time.Time) error {
	if t.IsShort {
		return fmt.Errorf("long nominal-risk convention cannot validate a short outcome")
	}
	amount, err := t.InitialRisk.Denominator(t.Ticker, t.Qty, at)
	if err != nil {
		return err
	}
	entry, entryErr := time.Parse(time.RFC3339Nano, t.EntryTime)
	exit, exitErr := time.Parse(time.RFC3339Nano, t.ExitTime)
	if entryErr != nil || exitErr != nil || exit.Before(entry) || !at.IsZero() && exit.After(at) {
		return fmt.Errorf("initial-risk trade clocks invalid")
	}
	for _, leg := range t.InitialRisk.Legs {
		fill, _ := time.Parse(time.RFC3339Nano, leg.At)
		if fill.Before(entry) || fill.After(exit) {
			return fmt.Errorf("initial-risk execution outside trade lifetime")
		}
	}
	expected := t.PnL / amount
	if !initialRiskFinite(t.PnL) || !initialRiskFinite(expected) || t.RMultiple != expected {
		return fmt.Errorf("R differs from original nominal risk and net PnL")
	}
	return nil
}

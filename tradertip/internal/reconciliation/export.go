// Package reconciliation checks a normalized broker export offline. An
// internally consistent export is not authenticated broker evidence and cannot
// release an execution hold or repair a checkpoint by itself.
package reconciliation

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"math/big"
	"regexp"
	"sort"
	"strings"
	"time"
)

type Snapshot struct {
	At        time.Time        `json:"at"`
	Cash      string           `json:"cash"`
	Positions map[string]int64 `json:"positions"` // stable broker instrument IDs, shares, not lots
}

// Each fill is separate. Trade CashDelta excludes fees; every fee is a distinct
// operation. No amount may be inferred from a missing commission or a quote.
type Operation struct {
	ID         string    `json:"id"`
	At         time.Time `json:"at"`
	Kind       string    `json:"kind"` // BUY, SELL, FEE, DEPOSIT, WITHDRAWAL, DIVIDEND, TAX
	Instrument string    `json:"instrument,omitempty"`
	OrderID    string    `json:"orderId,omitempty"`
	Quantity   int64     `json:"quantity,omitempty"`
	Price      string    `json:"price,omitempty"`
	CashDelta  string    `json:"cashDelta"`
}

type LocalOrder struct {
	OrderID    string `json:"orderId"`
	Instrument string `json:"instrument"`
	Side       string `json:"side"`
	Quantity   int64  `json:"quantity"`
	Notional   string `json:"notional"`
	Fee        string `json:"fee"`
}

type Export struct {
	Version          int          `json:"version"`
	Account          string       `json:"account"`
	Currency         string       `json:"currency"`
	FeeConvention    string       `json:"feeConvention"` // SEPARATE only; no double charging
	CoverageComplete bool         `json:"coverageComplete"`
	FeesFinal        bool         `json:"feesFinal"`
	SourceSHA256     []string     `json:"sourceSHA256"` // retained source pages, not authenticity certificates
	Opening          Snapshot     `json:"opening"`
	Closing          Snapshot     `json:"closing"`
	Operations       []Operation  `json:"operations"`
	LocalOrders      []LocalOrder `json:"localOrders,omitempty"`
}

type Difference struct {
	Kind      string `json:"kind"`
	Reference string `json:"reference,omitempty"`
	Expected  string `json:"expected"`
	Observed  string `json:"observed"`
}

type Report struct {
	Status            string           `json:"status"`
	ReadOnly          bool             `json:"readOnly"`
	MayClearHolds     bool             `json:"mayClearHolds"`
	AccountSHA256     string           `json:"accountSHA256"`
	Operations        int              `json:"operations"`
	Orders            int              `json:"orders"`
	ExpectedCash      string           `json:"expectedCash"`
	ReportedCash      string           `json:"reportedCash"`
	ExpectedPositions map[string]int64 `json:"expectedPositions"`
	Differences       []Difference     `json:"differences"`
	Blockers          []string         `json:"blockers"`
}

var decimalPattern = regexp.MustCompile(`^-?[0-9]{1,24}(\.[0-9]{1,9})?$`)

func money(s string) (*big.Rat, error) {
	if !decimalPattern.MatchString(s) {
		return nil, fmt.Errorf("finite decimal with at most nine fractional digits required")
	}
	v, ok := new(big.Rat).SetString(s)
	if !ok {
		return nil, fmt.Errorf("invalid decimal")
	}
	return v, nil
}
func decimal(v *big.Rat) string { return v.FloatString(9) }
func addQuantity(a, b int64) (int64, error) {
	if b > 0 && a > math.MaxInt64-b || b < 0 && a < math.MinInt64-b {
		return 0, fmt.Errorf("quantity overflow")
	}
	return a + b, nil
}
func positions(s Snapshot) (map[string]int64, error) {
	if s.Positions == nil {
		return nil, fmt.Errorf("explicit position snapshot required; missing is not empty")
	}
	result := map[string]int64{}
	for id, q := range s.Positions {
		if strings.TrimSpace(id) == "" || q < 0 {
			return nil, fmt.Errorf("invalid instrument or short position")
		}
		if q > 0 {
			result[id] = q
		}
	}
	return result, nil
}

type orderTotals struct {
	instrument, side string
	quantity         int64
	notional, fee    *big.Rat
	feeObserved      bool
}

// Check uses the interval [opening.at, closing.at). Snapshots are the balances
// immediately before each boundary. It never contacts a broker or writes state.
func Check(x Export) (Report, error) {
	return check(x, nil)
}

func check(x Export, valuation *valuationReview) (Report, error) {
	r := Report{ReadOnly: true, Differences: []Difference{}, Blockers: []string{}}
	if x.Version != 1 || strings.TrimSpace(x.Account) == "" || x.Currency != "RUB" || x.FeeConvention != "SEPARATE" {
		return r, fmt.Errorf("unsupported export identity, currency or fee convention")
	}
	if x.Opening.At.IsZero() || !x.Closing.At.After(x.Opening.At) || x.Operations == nil || len(x.Operations) > 200000 {
		return r, fmt.Errorf("invalid bounded observation interval")
	}
	digest := sha256.Sum256([]byte(x.Account))
	r.AccountSHA256 = hex.EncodeToString(digest[:])
	if !x.CoverageComplete {
		r.Blockers = append(r.Blockers, "export_coverage_incomplete")
	}
	if !x.FeesFinal {
		r.Blockers = append(r.Blockers, "fees_not_final")
	}
	if len(x.SourceSHA256) == 0 {
		r.Blockers = append(r.Blockers, "source_pages_not_identified")
	}
	for _, s := range x.SourceSHA256 {
		b, err := hex.DecodeString(s)
		if err != nil || len(b) != 32 {
			return r, fmt.Errorf("invalid source digest")
		}
	}
	cash, err := money(x.Opening.Cash)
	if err != nil {
		return r, err
	}
	closing, err := money(x.Closing.Cash)
	if err != nil {
		return r, err
	}
	if cash.Sign() < 0 || closing.Sign() < 0 {
		return r, fmt.Errorf("negative RUB cash outside long-only reconciliation scope")
	}
	pos, err := positions(x.Opening)
	if err != nil {
		return r, err
	}
	end, err := positions(x.Closing)
	if err != nil {
		return r, err
	}
	seen := map[string]bool{}
	orders := map[string]*orderTotals{}
	ops := append([]Operation(nil), x.Operations...)
	// Source order breaks equal-timestamp ties; no favourable order is invented.
	sort.SliceStable(ops, func(i, j int) bool { return ops[i].At.Before(ops[j].At) })
	for _, op := range ops {
		if op.ID == "" || seen[op.ID] || op.At.Before(x.Opening.At) || !op.At.Before(x.Closing.At) {
			return r, fmt.Errorf("duplicate operation or operation outside declared interval")
		}
		seen[op.ID] = true
		if err := valuation.verifyBefore(op.At, cash, pos); err != nil {
			return r, err
		}
		delta, err := money(op.CashDelta)
		if err != nil {
			return r, err
		}
		switch op.Kind {
		case "BUY", "SELL":
			if op.Quantity <= 0 || strings.TrimSpace(op.Instrument) == "" || op.OrderID == "" {
				return r, fmt.Errorf("trade requires instrument, order and positive shares")
			}
			price, err := money(op.Price)
			if err != nil || price.Sign() <= 0 {
				return r, fmt.Errorf("invalid trade price")
			}
			notional := new(big.Rat).Mul(price, new(big.Rat).SetInt64(op.Quantity))
			expected := new(big.Rat).Set(notional)
			q := op.Quantity
			if op.Kind == "BUY" {
				expected.Neg(expected)
			} else {
				q = -q
			}
			if delta.Cmp(expected) != 0 {
				return r, fmt.Errorf("trade cash differs from quantity times price; fee convention or source must be resolved")
			}
			pos[op.Instrument], err = addQuantity(pos[op.Instrument], q)
			if err != nil {
				return r, err
			}
			if pos[op.Instrument] < 0 {
				return r, fmt.Errorf("sale exceeds observed position; event chronology or coverage unresolved")
			}
			if pos[op.Instrument] == 0 {
				delete(pos, op.Instrument)
			}
			o := orders[op.OrderID]
			if o == nil {
				o = &orderTotals{notional: new(big.Rat), fee: new(big.Rat)}
				orders[op.OrderID] = o
			}
			if o.side != "" && (o.side != op.Kind || o.instrument != op.Instrument) {
				return r, fmt.Errorf("order identity reused")
			}
			o.side, o.instrument = op.Kind, op.Instrument
			o.quantity, err = addQuantity(o.quantity, op.Quantity)
			if err != nil {
				return r, err
			}
			o.notional.Add(o.notional, notional)
		case "FEE", "TAX", "WITHDRAWAL", "DEPOSIT", "DIVIDEND":
			if op.Quantity != 0 || op.Price != "" {
				return r, fmt.Errorf("cash-only operation contains trade fields")
			}
			positive := op.Kind == "DEPOSIT" || op.Kind == "DIVIDEND"
			if positive && delta.Sign() < 0 || !positive && delta.Sign() > 0 {
				return r, fmt.Errorf("cash operation has wrong sign")
			}
			if op.Kind == "FEE" && op.OrderID != "" {
				o := orders[op.OrderID]
				if o == nil {
					o = &orderTotals{notional: new(big.Rat), fee: new(big.Rat)}
					orders[op.OrderID] = o
				}
				o.fee.Sub(o.fee, delta)
				o.feeObserved = true
			}
		default:
			return r, fmt.Errorf("unsupported operation kind; do not guess transfers or corporate actions")
		}
		cash.Add(cash, delta)
		if cash.Sign() < 0 {
			return r, fmt.Errorf("negative intermediate cash; chronology, settlement or leverage unresolved")
		}
	}
	for id, o := range orders {
		if o.side != "" && !o.feeObserved {
			r.Blockers = append(r.Blockers, "order_fee_evidence_missing:"+id)
		}
		if o.side == "" {
			r.Blockers = append(r.Blockers, "fee_order_execution_outside_export:"+id)
		}
	}
	if err := valuation.verifyBefore(time.Time{}, cash, pos); err != nil {
		return r, err
	}
	r.ExpectedCash, r.ReportedCash = decimal(cash), decimal(closing)
	r.ExpectedPositions = pos
	if cash.Cmp(closing) != 0 {
		r.Differences = append(r.Differences, Difference{Kind: "cash", Expected: r.ExpectedCash, Observed: r.ReportedCash})
	}
	ids := map[string]bool{}
	for id := range pos {
		ids[id] = true
	}
	for id := range end {
		ids[id] = true
	}
	for id := range ids {
		if pos[id] != end[id] {
			r.Differences = append(r.Differences, Difference{Kind: "position", Reference: id, Expected: fmt.Sprint(pos[id]), Observed: fmt.Sprint(end[id])})
		}
	}
	localIDs := map[string]bool{}
	if len(x.LocalOrders) == 0 {
		r.Blockers = append(r.Blockers, "local_execution_comparison_not_supplied")
	}
	for _, local := range x.LocalOrders {
		if local.OrderID == "" || localIDs[local.OrderID] || local.Quantity < 0 {
			return r, fmt.Errorf("invalid local order comparison")
		}
		localIDs[local.OrderID] = true
		o := orders[local.OrderID]
		if o == nil {
			r.Differences = append(r.Differences, Difference{Kind: "local_order_missing_at_broker", Reference: local.OrderID, Expected: "broker evidence", Observed: "absent"})
			continue
		}
		notional, err := money(local.Notional)
		if err != nil {
			return r, err
		}
		fee, err := money(local.Fee)
		if err != nil {
			return r, err
		}
		if notional.Sign() < 0 || fee.Sign() < 0 {
			return r, fmt.Errorf("negative local notional or fee")
		}
		if local.Quantity != o.quantity || local.Instrument != o.instrument || local.Side != o.side {
			r.Differences = append(r.Differences, Difference{Kind: "local_execution", Reference: local.OrderID, Expected: fmt.Sprintf("%s %s %d", o.instrument, o.side, o.quantity), Observed: fmt.Sprintf("%s %s %d", local.Instrument, local.Side, local.Quantity)})
		}
		for _, item := range []struct {
			kind               string
			expected, observed *big.Rat
		}{{"local_notional", o.notional, notional}, {"local_fee", o.fee, fee}} {
			if item.expected.Cmp(item.observed) != 0 {
				r.Differences = append(r.Differences, Difference{Kind: item.kind, Reference: local.OrderID, Expected: decimal(item.expected), Observed: decimal(item.observed)})
			}
		}
	}
	for id, o := range orders {
		if o.side != "" && !localIDs[id] {
			r.Blockers = append(r.Blockers, "broker_order_not_compared_locally:"+id)
		}
	}
	sort.Strings(r.Blockers)
	sort.Slice(r.Differences, func(i, j int) bool {
		a, b := r.Differences[i], r.Differences[j]
		if a.Kind == b.Kind {
			return a.Reference < b.Reference
		}
		return a.Kind < b.Kind
	})
	r.Operations, r.Orders = len(ops), len(orders)
	r.Status = "EXPORT_CONSISTENT"
	if len(r.Blockers) > 0 || len(r.Differences) > 0 {
		r.Status = "REQUIRES_RECONCILIATION"
	}
	return r, nil
}

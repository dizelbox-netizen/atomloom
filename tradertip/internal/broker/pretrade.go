package broker

import (
	"fmt"
	"github.com/russianinvestments/invest-api-go-sdk/investgo"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"math"
	"time"
)

// UncertainExecutionError retains the request identity after a transport error.
// Creating another request ID before reconciliation can duplicate a real order.
type UncertainExecutionError struct {
	RequestID string
	Cause     error
}

func (e *UncertainExecutionError) Error() string {
	return fmt.Sprintf("order request %s has an uncertain outcome; reconcile before resubmitting: %v", e.RequestID, e.Cause)
}
func (e *UncertainExecutionError) Unwrap() error { return e.Cause }
func uncertainSubmission(err error) bool {
	switch status.Code(err) {
	case codes.InvalidArgument, codes.PermissionDenied, codes.Unauthenticated, codes.FailedPrecondition, codes.NotFound, codes.ResourceExhausted:
		return false
	default:
		return true
	}
}

const EntryQuoteTTL = 2 * time.Minute

func validEntryQuote(q Quote, now time.Time) bool {
	return q.Bid > 0 && q.Ask >= q.Bid && !math.IsInf(q.Ask, 0) && !q.At.IsZero() &&
		!q.At.After(now.Add(time.Second)) && now.Sub(q.At) <= EntryQuoteTTL && (q.Ask/q.Bid-1) <= .02
}

// ValidEntryQuote applies the same freshness/spread bound in engine and adapter.
func ValidEntryQuote(q Quote, now time.Time) bool { return validEntryQuote(q, now) }

// checkLiveCapital is deliberately independent of AI signals. Called under
// tradeMu immediately before submission; unavailable snapshots reject entries.
func (t *Tinkoff) checkLiveCapital(ticker string, shares int, limit float64, buy bool) error {
	return checkCapitalWithBroker(t, t.liveCapitalLimit, ticker, shares, limit, buy)
}

// Run capital checks against the translated price that will reach the SDK.
// In particular a sell limit rounded upwards must not retain the lower,
// unexecutable price for its exposure calculation. No order is sent here.
func checkConstructedOrderCapital(b Broker, capitalLimit float64, input OrderRequest, req *investgo.PostOrderRequest) error {
	if req == nil {
		return fmt.Errorf("constructed order unavailable for capital check")
	}
	limit := 0.
	if req.Price != nil {
		limit = quotationToFloat(req.Price)
	}
	return checkCapitalWithBroker(b, capitalLimit, input.Ticker, input.Shares, limit, input.IsBuy)
}

// The same deterministic preflight can be tested through the broker contract
// with no SDK client, credentials or trade service.
func checkCapitalWithBroker(b Broker, capitalLimit float64, ticker string, shares int, limit float64, buy bool) error {
	// Keep verified reductions possible when only the cash-limits service fails.
	positions, err := b.Positions()
	if err != nil {
		return fmt.Errorf("pretrade positions: %w", err)
	}
	held := 0
	for _, p := range positions {
		if p.Ticker == ticker {
			held = p.Qty
		}
	}
	if (held > 0 && !buy && shares <= held) || (held < 0 && buy && shares <= -held) {
		started := time.Now()
		orders, err := b.WorkingOrders()
		if err != nil {
			return fmt.Errorf("pretrade reduction orders: %w", err)
		}
		// Orders can fill between endpoints; confirm the position again after
		// reading their remaining quantities. Never resize an exit into entry.
		latest, err := b.Positions()
		if err != nil {
			return fmt.Errorf("pretrade reduction position: %w", err)
		}
		if err := (AccountSnapshot{RetrievedAt: started, Positions: latest}).Validate(time.Now()); err != nil {
			return err
		}
		current := 0
		for _, p := range latest {
			if p.Ticker == ticker {
				current = p.Qty
			}
		}
		capacity, err := ReductionCapacity(ticker, buy, current, orders)
		if err != nil || current != held || shares > capacity {
			return fmt.Errorf("pretrade reduction exceeds verified uncommitted position")
		}
		return nil
	}
	if limit <= 0 {
		return fmt.Errorf("LIVE entry requires a limit price to bound exposure")
	}
	if buy && held < 0 || !buy && held > 0 {
		return fmt.Errorf("LIVE reversal must first close the existing position")
	}
	snapshot, err := ReadAccountSnapshot(b)
	if err != nil {
		return err
	}
	verifiedHeld := 0
	for _, p := range snapshot.Positions {
		if p.Ticker == ticker {
			verifiedHeld = p.Qty
		}
	}
	if verifiedHeld != held {
		return fmt.Errorf("pretrade position changed during account retrieval")
	}
	q, err := b.Quote(ticker)
	if err != nil || !validEntryQuote(q, time.Now()) {
		return fmt.Errorf("pretrade: fresh two-sided quote required")
	}
	exposure := 0.
	for _, p := range snapshot.Positions {
		quote, err := b.Quote(p.Ticker)
		if err != nil || !validEntryQuote(quote, time.Now()) {
			return fmt.Errorf("pretrade: cannot value position %s", p.Ticker)
		}
		exposure += math.Abs(float64(p.Qty)) * quote.Ask
	}
	orders, err := b.WorkingOrders()
	if err != nil {
		return fmt.Errorf("pretrade orders: %w", err)
	}
	for _, o := range orders {
		remaining := o.Shares - o.FilledShares
		if remaining <= 0 {
			continue
		}
		if o.Ticker == ticker && o.IsBuy == buy {
			return fmt.Errorf("same-side working order already exists")
		}
		quote, err := b.Quote(o.Ticker)
		if err != nil || !validEntryQuote(quote, time.Now()) {
			return fmt.Errorf("pretrade: cannot value working order")
		}
		// Count all outstanding orders conservatively, including protective sells.
		exposure += float64(remaining) * math.Max(o.Price, quote.Ask)
	}
	notional := float64(shares) * math.Max(limit, q.Ask)
	if err := snapshot.Validate(time.Now()); err != nil {
		return err
	}
	if !math.IsNaN(exposure+notional) && exposure+notional <= capitalLimit {
		free := snapshot.AvailableCash
		if math.IsNaN(free) || math.IsInf(free, 0) || free < notional*1.002 {
			return fmt.Errorf("pretrade: insufficient verified free cash including cost reserve")
		}
		return nil
	}
	return fmt.Errorf("LIVE gross exposure exceeds owner capital limit")
}

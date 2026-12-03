package broker

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/russianinvestments/invest-api-go-sdk/investgo"
	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
)

var errBrokerRejected = errors.New("broker rejected the order")

// Called under tradeMu after a successful RPC. A successful transport is not
// proof of a known execution outcome; retain the client ID on malformed data.
func (t *Tinkoff) submittedOrderFromResponse(resp *investgo.PostOrderResponse, req *investgo.PostOrderRequest, ticker string, info figiInfo) (*Order, error) {
	var response *pb.PostOrderResponse
	if resp != nil {
		response = resp.PostOrderResponse
	}
	order, err := decodePostedOrder(response, req, ticker, info)
	if err == nil {
		err = t.retainOrderReference(order.ID, ticker, info)
	}
	if err != nil && !errors.Is(err, errBrokerRejected) {
		t.uncertainOrder = req.OrderId
		return nil, &UncertainExecutionError{RequestID: req.OrderId, Cause: err}
	}
	return order, err
}

// A malformed successful submission reply is an uncertain outcome, not a
// definite rejection. The caller retains the original client request ID.
func decodePostedOrder(pr *pb.PostOrderResponse, req *investgo.PostOrderRequest, ticker string, info figiInfo) (*Order, error) {
	if pr == nil {
		return nil, fmt.Errorf("missing submission response")
	}
	if pr.OrderRequestId != "" && pr.OrderRequestId != req.OrderId {
		return nil, fmt.Errorf("submission request ID mismatch")
	}
	if pr.Figi != "" && pr.Figi != info.Figi {
		return nil, fmt.Errorf("submission instrument mismatch")
	}
	status, err := checkedOrderStatus(pr.ExecutionReportStatus)
	if err != nil {
		return nil, err
	}
	if pr.Direction != pb.OrderDirection_ORDER_DIRECTION_UNSPECIFIED && pr.Direction != req.Direction {
		return nil, fmt.Errorf("submission direction mismatch")
	}
	// A successful transport cannot reconcile a LIMIT request with a MARKET
	// acknowledgement (or another explicit type). Preserve legacy omitted
	// metadata, but never treat a known contradiction as a confirmed order.
	if pr.OrderType != pb.OrderType_ORDER_TYPE_UNSPECIFIED && pr.OrderType != req.OrderType {
		return nil, fmt.Errorf("submission order type mismatch")
	}
	if pr.LotsRequested != 0 && pr.LotsRequested != req.Quantity {
		return nil, fmt.Errorf("submission requested quantity mismatch")
	}
	if status == StatusRejected && pr.LotsExecuted == 0 {
		return nil, fmt.Errorf("%w: %s", errBrokerRejected, pr.Message)
	}
	if status == StatusRejected || strings.TrimSpace(pr.OrderId) == "" || pr.Figi != info.Figi || pr.Direction != req.Direction || pr.LotsRequested != req.Quantity {
		return nil, fmt.Errorf("submission identity or requested quantity mismatch")
	}
	n, filled, err := checkedOrderCounts(pr.LotsRequested, pr.LotsExecuted, info.Lot, status)
	if err != nil {
		return nil, err
	}
	price := quotationToFloat(req.Price)
	if filled > 0 {
		// PostOrderResponse uses UNIT price; OrderState uses TOTAL value.
		price, err = checkedRUB(pr.ExecutedOrderPrice)
		if err != nil || price <= 0 {
			return nil, fmt.Errorf("executed unit price unavailable in submission")
		}
		if req.OrderType == pb.OrderType_ORDER_TYPE_LIMIT && (req.Price == nil ||
			!withinLimit(pr.ExecutedOrderPrice, 1, req.Price, 1, req.Direction == pb.OrderDirection_ORDER_DIRECTION_BUY)) {
			return nil, fmt.Errorf("reported execution exceeds submitted limit: %w", ErrSubmissionMismatch)
		}
	}
	fee, err := checkedOrderFee(pr.ExecutedCommission)
	if err != nil {
		return nil, err
	}
	return &Order{ID: pr.OrderId, Ticker: ticker, IsBuy: req.Direction == pb.OrderDirection_ORDER_DIRECTION_BUY,
		Shares: n, FilledShares: filled, Price: price, Commission: fee, Status: validatedFillStatus(status, n, filled)}, nil
}

// The existing sandbox integration reports NEW even for immediate fills.
// Preserve those fills only AFTER validating all quantities, prices and fees;
// normalise the lagging active status from the verified cumulative quantity.
func validatedFillStatus(status string, requested, filled int) string {
	if (status == StatusWorking || status == StatusPartial) && filled > 0 {
		if filled == requested {
			return StatusFilled
		}
		return StatusPartial
	}
	return status
}

func checkedOrderStatus(status pb.OrderExecutionReportStatus) (string, error) {
	switch status {
	case pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_NEW,
		pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_PARTIALLYFILL,
		pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_FILL,
		pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_CANCELLED,
		pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_REJECTED:
		return orderStatus(status), nil
	default:
		return "", fmt.Errorf("missing or unsupported broker order status")
	}
}

// Bound before multiplying or converting. Downstream notional accounting uses
// float64, so integer share quantities must also be exactly representable there.
func checkedLotShares(lots int64, lot int) (int, error) {
	if lots < 0 || lot <= 0 || lots > int64(int(^uint(0)>>1))/int64(lot) || lots > (1<<53-1)/int64(lot) {
		return 0, fmt.Errorf("invalid or overflowing lot quantity")
	}
	return int(lots) * lot, nil
}

func checkedOrderCounts(requested, executed int64, lot int, status string) (int, int, error) {
	if requested <= 0 || executed < 0 || executed > requested ||
		(status == StatusFilled && executed != requested) ||
		(status == StatusPartial && executed == 0) ||
		(status == StatusRejected && executed != 0) {
		return 0, 0, fmt.Errorf("order status and cumulative quantities disagree")
	}
	n, err := checkedLotShares(requested, lot)
	if err != nil {
		return 0, 0, err
	}
	f, err := checkedLotShares(executed, lot)
	return n, f, err
}

func checkedRUB(m *pb.MoneyValue) (float64, error) {
	if m == nil || !strings.EqualFold(m.Currency, "rub") {
		return 0, fmt.Errorf("missing RUB amount")
	}
	return checkedMoney(m, m.Currency)
}

func checkedOrderFee(m *pb.MoneyValue) (*float64, error) {
	if m == nil {
		return nil, nil
	} // Unknown is not a confirmed zero.
	v, err := checkedRUB(m)
	if err != nil || v < 0 {
		return nil, fmt.Errorf("invalid cumulative broker fee")
	}
	return &v, nil
}

func checkedOrderFillPrice(s *pb.OrderState, lot, filled int) (float64, error) {
	if filled == 0 {
		if len(s.Stages) != 0 {
			return 0, fmt.Errorf("execution stages without executed quantity")
		}
		return 0, nil
	}
	var amount float64
	if len(s.Stages) != 0 {
		seen := map[string]bool{}
		shares := 0
		for _, stage := range s.Stages {
			if stage == nil || stage.Quantity <= 0 {
				return 0, fmt.Errorf("invalid execution stage")
			}
			if stage.TradeId != "" {
				if seen[stage.TradeId] {
					return 0, fmt.Errorf("duplicate execution stage")
				}
				seen[stage.TradeId] = true
			}
			n, err := checkedLotShares(stage.Quantity, lot)
			if err != nil || n > filled-shares {
				return 0, fmt.Errorf("execution stages exceed cumulative quantity")
			}
			price, err := checkedRUB(stage.Price)
			if err != nil || price <= 0 {
				return 0, fmt.Errorf("invalid execution stage price")
			}
			shares += n
			amount += float64(n) * price
		}
		if shares != filled {
			return 0, fmt.Errorf("incomplete execution stages")
		}
	}
	if s.ExecutedOrderPrice != nil {
		total, err := checkedRUB(s.ExecutedOrderPrice)
		if err != nil || total <= 0 {
			return 0, fmt.Errorf("invalid executed order value")
		}
		if amount > 0 && math.Abs(total-amount) > math.Max(.01, float64(filled)*1e-9) {
			return 0, fmt.Errorf("execution stages and cumulative value disagree")
		}
		amount = total
	}
	price := amount / float64(filled)
	if price <= 0 || !finite(price) {
		return 0, fmt.Errorf("executed unit price unavailable")
	}
	return price, nil
}

// One decoder for point lookups and working-order lists. A malformed member
// invalidates the list; otherwise a partial response could understate reserves.
func (t *Tinkoff) decodeOrderState(s *pb.OrderState, expectedID string) (Order, error) {
	return t.decodeOrderStateReference(s, expectedID, nil)
}

func (t *Tinkoff) decodeOrderStateReference(s *pb.OrderState, expectedID string, explicit *orderInstrumentReference) (Order, error) {
	if s == nil || strings.TrimSpace(s.OrderId) == "" || (expectedID != "" && s.OrderId != expectedID) {
		return Order{}, fmt.Errorf("missing or mismatched exchange order ID")
	}
	status, err := checkedOrderStatus(s.ExecutionReportStatus)
	if err != nil {
		return Order{}, err
	}
	if s.Direction != pb.OrderDirection_ORDER_DIRECTION_BUY && s.Direction != pb.OrderDirection_ORDER_DIRECTION_SELL {
		return Order{}, fmt.Errorf("unknown order direction")
	}
	t.mu.RLock()
	ticker := t.byFigi[s.Figi]
	info := t.figis[ticker]
	bound, knownOrder := t.orderReferences[s.OrderId]
	t.mu.RUnlock()
	if explicit != nil {
		bound, knownOrder = *explicit, true
	}
	if knownOrder {
		ticker, info = bound.ticker, bound.info
	}
	if ticker == "" || info.Figi != s.Figi || info.Lot <= 0 {
		return Order{}, fmt.Errorf("order outside supported instrument universe")
	}
	if !knownOrder && t.metadataMaxAge > 0 && (!referenceFresh(info, time.Now(), t.metadataMaxAge) || info.PreviousLot > 0) {
		return Order{}, fmt.Errorf("order lot reference expired or changed; original request reconciliation required")
	}
	n, filled, err := checkedOrderCounts(s.LotsRequested, s.LotsExecuted, info.Lot, status)
	convention := ""
	if err != nil {
		if normalized, ok := normalizeSandboxFullFill(s, info, t.sandbox && knownOrder); ok {
			s = normalized // retain the unmodified RPC response for diagnostics
			convention = sandboxFullFillShares
			n, filled, err = checkedOrderCounts(s.LotsRequested, s.LotsExecuted, info.Lot, status)
		}
	}
	if err != nil {
		return Order{}, err
	}
	fillPrice, err := checkedOrderFillPrice(s, info.Lot, filled)
	if err != nil {
		return Order{}, err
	}
	commission, err := checkedOrderFee(s.ExecutedCommission)
	if err != nil {
		return Order{}, err
	}
	price := 0.0
	if s.InitialSecurityPrice != nil {
		price, err = checkedRUB(s.InitialSecurityPrice)
	} else if s.InitialOrderPrice != nil {
		price, err = checkedRUB(s.InitialOrderPrice)
		price /= float64(n)
	}
	if err != nil || price < 0 || !finite(price) {
		return Order{}, fmt.Errorf("invalid order reference price")
	}
	if filled > 0 && s.OrderType == pb.OrderType_ORDER_TYPE_LIMIT && price > 0 {
		bound, boundShares := s.InitialSecurityPrice, 1
		if bound == nil {
			bound, boundShares = s.InitialOrderPrice, n
		}
		// In this documented sandbox full-fill convention the reference is the
		// execution price. LookupSubmission checks against the actual sent limit.
		executionReference := t.sandbox && filled == n && sandboxFullFillCashConsistent(s, n)
		if !executionReference && !stateFillsWithinLimit(s, filled, bound, boundShares) {
			return Order{}, ErrSubmissionMismatch
		}
	}
	return Order{ID: s.OrderId, Ticker: ticker, IsBuy: s.Direction == pb.OrderDirection_ORDER_DIRECTION_BUY,
		Shares: n, FilledShares: filled, FilledPrice: fillPrice, Commission: commission, Price: price, Status: validatedFillStatus(status, n, filled), QuantityConvention: convention}, nil
}

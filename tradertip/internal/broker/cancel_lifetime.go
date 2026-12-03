package broker

import (
	"context"
	"fmt"
	"strings"

	"github.com/russianinvestments/invest-api-go-sdk/investgo"
	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"github.com/russianinvestments/invest-api-go-sdk/retry"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Optional extensions preserve the existing Broker contract.
type ContextCancelBroker interface {
	CancelOrderContext(context.Context, string) error
}
type ContextDetailedOrderBroker interface {
	OrderStateContext(context.Context, string) (*OrderState, error)
}
type ContextPostCancelOrderBroker interface {
	OrderStateAfterCancelContext(context.Context, string) (*Order, error)
}
type CancellationReconciler interface {
	ReconcileCancellationContext(context.Context, string, func(Order) error) error
}

// No cancel RPC started. A pending exchange order still exists, but this local
// refusal alone is not evidence of a new ambiguous mutation.
type UnsentCancellationError struct{ Cause error }

func (e *UnsentCancellationError) Error() string {
	return fmt.Sprintf("cancellation not sent: %v", e.Cause)
}
func (e *UnsentCancellationError) Unwrap() error { return e.Cause }

// OrderID is an exchange ID, never a submission UUID or permission to retry.
type UncertainCancellationError struct {
	OrderID string
	Cause   error
}

func (e *UncertainCancellationError) Error() string {
	return fmt.Sprintf("cancellation of %s requires broker reconciliation: %v", e.OrderID, e.Cause)
}
func (e *UncertainCancellationError) Unwrap() error { return e.Cause }

type orderLifecycleAccess struct {
	cancel func(context.Context, *pb.CancelOrderRequest) (*pb.CancelOrderResponse, error)
}

// Use the existing authenticated connection. Never retry a mutation through
// the SDK interceptor or abandon an SDK goroutine with a lifetime context.
func newOrderLifecycleAccess(conn grpc.ClientConnInterface, sandbox bool) orderLifecycleAccess {
	if sandbox {
		client := pb.NewSandboxServiceClient(conn)
		return orderLifecycleAccess{cancel: func(ctx context.Context, r *pb.CancelOrderRequest) (*pb.CancelOrderResponse, error) {
			return client.CancelSandboxOrder(ctx, r, retry.WithMax(0))
		}}
	}
	client := pb.NewOrdersServiceClient(conn)
	return orderLifecycleAccess{cancel: func(ctx context.Context, r *pb.CancelOrderRequest) (*pb.CancelOrderResponse, error) {
		return client.CancelOrder(ctx, r, retry.WithMax(0))
	}}
}

func (t *Tinkoff) CancelOrderContext(parent context.Context, orderID string) error {
	unsent := func(err error) error { return &UnsentCancellationError{Cause: err} }
	if t == nil || parent == nil || t.accID == "" || strings.TrimSpace(orderID) == "" {
		return unsent(fmt.Errorf("cancellation requires a connected account, context and exchange ID"))
	}
	ctx, cancel, err := t.operationContext(parent)
	if err != nil {
		return unsent(err)
	}
	defer cancel()
	if err := t.tradeMu.LockContext(ctx); err != nil {
		return unsent(err)
	}
	defer t.tradeMu.Unlock()
	if !t.sandbox && !t.liveAuthorized {
		return unsent(fmt.Errorf("LIVE cancellation requires owner authorisation"))
	}
	if t.uncertainCancels[orderID] {
		return &UncertainCancellationError{OrderID: orderID, Cause: fmt.Errorf("previous cancellation has an unknown outcome")}
	}
	if t.lifecycle.cancel == nil {
		return unsent(fmt.Errorf("cancellation service unavailable"))
	}
	if err := t.waitRateLimit(ctx); err != nil {
		return unsent(err)
	}
	if err := ctx.Err(); err != nil {
		return unsent(err)
	}
	response, err := t.lifecycle.cancel(ctx, &pb.CancelOrderRequest{AccountId: t.accID, OrderId: orderID})
	if err == nil && (response == nil || response.Time == nil || response.Time.CheckValid() != nil) {
		err = fmt.Errorf("missing or invalid cancellation acknowledgement")
		return t.unknownCancellation(orderID, err)
	}
	if err != nil {
		if uncertainSubmission(err) {
			return t.unknownCancellation(orderID, err)
		}
		return fmt.Errorf("tinkoff: cancellation of %s: %w", orderID, err)
	}
	// A known valid acknowledgement survives late caller cancellation. It does
	// not describe fills: the engine must still query and validate final state.
	return nil
}

// Caller holds tradeMu. An observed terminal state never clears this hold by
// itself: quantities, execution prices and fees require explicit reconciliation.
func (t *Tinkoff) unknownCancellation(orderID string, cause error) error {
	if t.uncertainCancels == nil {
		t.uncertainCancels = make(map[string]bool)
	}
	t.uncertainCancels[orderID] = true
	return &UncertainCancellationError{OrderID: orderID, Cause: cause}
}

// ReconcileCancellationContext reads the same exchange order on the bound
// account. Only a terminal reply and a successful accounting commit can
// release this order's adapter hold. The commit must not call the adapter's
// mutation methods. No cancellation is sent here.
func (t *Tinkoff) ReconcileCancellationContext(parent context.Context, orderID string, commit func(Order) error) error {
	ctx, cancel, err := t.operationContext(parent)
	if err != nil {
		return err
	}
	defer cancel()
	if commit == nil {
		return fmt.Errorf("cancellation reconciliation requires an accounting commit")
	}
	if err := t.tradeMu.LockContext(ctx); err != nil {
		return err
	}
	defer t.tradeMu.Unlock()
	if !t.uncertainCancels[orderID] {
		return fmt.Errorf("no uncertain cancellation for this order")
	}
	order, status, err := t.readCancellationProgress(ctx, orderID)
	if err != nil {
		return err
	}
	switch status {
	case pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_CANCELLED, pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_FILL,
		pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_REJECTED:
	default:
		return fmt.Errorf("cancellation outcome is still unresolved")
	}
	if order.Commission == nil || order.FilledShares == 0 && *order.Commission != 0 {
		return fmt.Errorf("terminal cancellation fee is unverified")
	}
	if err := commit(order); err != nil {
		return err
	}
	delete(t.uncertainCancels, orderID)
	return nil
}

// An acknowledged cancellation can still return the previous active state.
// An interrupted reread leaves that already verified cumulative fill usable.
func (t *Tinkoff) OrderStateAfterCancelContext(parent context.Context, orderID string) (*Order, error) {
	ctx, cancel, err := t.operationContext(parent)
	if err != nil {
		return nil, err
	}
	defer cancel()
	order, _, err := t.readCancellationProgress(ctx, orderID)
	if order.ID == "" {
		return nil, err
	}
	return &order, nil
}

func (t *Tinkoff) readCancellationProgress(ctx context.Context, orderID string) (Order, pb.OrderExecutionReportStatus, error) {
	response, err := t.getOrderStateResponseContext(ctx, orderID)
	canRetry := t.sandbox
	if canRetry && status.Code(err) == codes.NotFound {
		// The exchange ID already exists locally. During cancellation its
		// Sandbox status can briefly be absent while the broker updates it.
		canRetry = false
		if err := waitSandboxOrderReadRetry(ctx); err != nil {
			return Order{}, 0, err
		}
		response, err = t.getOrderStateResponseContext(ctx, orderID)
	}
	if err != nil {
		return Order{}, 0, err
	}
	state := response.OrderState
	order, err := t.decodeOrderState(state, orderID)
	if err != nil && state != nil && state.OrderId == orderID {
		// An order restored from disk can require a fresh holding reference.
		if lookupErr := t.ensureHoldingReference(ctx, state.Figi); lookupErr == nil {
			order, err = t.decodeOrderState(state, orderID)
		}
	}
	if err != nil {
		return Order{}, 0, err
	}
	if canRetry && (order.Status == StatusWorking || order.Status == StatusPartial) {
		// The cancelled order can remain visible as active briefly. Read the
		// same order once more before committing its final cumulative fill.
		if err := waitSandboxOrderReadRetry(ctx); err != nil {
			return order, state.GetExecutionReportStatus(), err
		}
		fresh, err := t.getOrderStateResponseContext(ctx, orderID)
		if err != nil {
			return order, state.GetExecutionReportStatus(), err
		}
		next, err := t.decodeOrderState(fresh.OrderState, orderID)
		if err != nil {
			return Order{}, 0, err
		}
		if next.Ticker != order.Ticker || next.IsBuy != order.IsBuy || next.Shares != order.Shares ||
			fresh.OrderState.GetOrderType() != state.GetOrderType() || !cancellationFillProgresses(order, next) {
			return Order{}, 0, fmt.Errorf("cancellation order states disagree")
		}
		state, order = fresh.OrderState, next
	}
	return order, state.GetExecutionReportStatus(), nil
}

func cancellationFillProgresses(before, after Order) bool {
	if after.FilledShares < before.FilledShares {
		return false
	}
	if after.FilledShares == before.FilledShares {
		return after.FilledPrice == before.FilledPrice &&
			(before.Commission == nil || after.Commission != nil && *after.Commission == *before.Commission)
	}
	return float64(after.FilledShares)*after.FilledPrice > float64(before.FilledShares)*before.FilledPrice &&
		(before.Commission == nil || after.Commission != nil && *after.Commission >= *before.Commission)
}

func (t *Tinkoff) getOrderStateResponseContext(parent context.Context, orderID string) (*investgo.GetOrderStateResponse, error) {
	if t == nil || parent == nil || t.lookupOrderState == nil || t.accID == "" || strings.TrimSpace(orderID) == "" {
		return nil, fmt.Errorf("order-state service, account, context and exchange ID required")
	}
	ctx, cancel, err := t.operationContext(parent)
	if err != nil {
		return nil, err
	}
	defer cancel()
	if err := t.waitRateLimit(ctx); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	request := &pb.GetOrderStateRequest{AccountId: t.accID, OrderId: orderID}
	if !t.sandbox {
		request.PriceType = pb.PriceType_PRICE_TYPE_CURRENCY
	}
	state, err := t.lookupOrderState(ctx, request)
	if err != nil {
		return nil, err
	}
	// Preserve a valid known reply; caller cancellation cannot erase a fill.
	return &investgo.GetOrderStateResponse{OrderState: state}, nil
}

func (t *Tinkoff) OrderStateContext(ctx context.Context, orderID string) (*OrderState, error) {
	response, err := t.getOrderStateResponseContext(ctx, orderID)
	if err != nil {
		return nil, fmt.Errorf("tinkoff: order state %s: %w", orderID, err)
	}
	// Preserve an already decodable cumulative fill even if its caller was
	// canceled just after the RPC. Only unavailable reference data needs a new
	// bounded read; cancellation cannot invalidate existing fresh metadata.
	if state, err := t.orderStateFromResponse(orderID, response); err == nil {
		return state, nil
	}
	if response != nil && response.OrderState != nil {
		if err := t.ensureHoldingReference(ctx, response.Figi); err != nil {
			return nil, err
		}
	}
	return t.orderStateFromResponse(orderID, response)
}

var _ ContextCancelBroker = (*Tinkoff)(nil)
var _ ContextDetailedOrderBroker = (*Tinkoff)(nil)
var _ ContextPostCancelOrderBroker = (*Tinkoff)(nil)

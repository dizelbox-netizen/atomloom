package broker

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

var (
	ErrSubmissionNotLocated = errors.New("submission not located; absence is not a rejection")
	ErrSubmissionMismatch   = errors.New("broker state does not match the recorded submission")
)

// SubmissionObservation is evidence for review, not permission to clear a hold,
// book a fill or repeat an order. A terminal order can still have unsettled fees.
type SubmissionObservation struct {
	RequestID   string    `json:"requestId"`
	AccountID   string    `json:"accountId"`
	RetrievedAt time.Time `json:"retrievedAt"`
	Order       Order     `json:"order"`
}

type SubmissionReader interface {
	LookupSubmission(context.Context, OrderRequest) (SubmissionObservation, error)
}

type orderStateLookup func(context.Context, *pb.GetOrderStateRequest) (*pb.OrderState, error)

// The SDK sandbox convenience method omits OrderIdType. The generated official
// client exposes it, using the same connection, credentials and interceptors.
func newOrderStateLookup(conn grpc.ClientConnInterface, sandbox bool) orderStateLookup {
	if sandbox {
		client := pb.NewSandboxServiceClient(conn)
		return func(ctx context.Context, req *pb.GetOrderStateRequest) (*pb.OrderState, error) {
			return client.GetSandboxOrderState(ctx, req)
		}
	}
	client := pb.NewOrdersServiceClient(conn)
	return func(ctx context.Context, req *pb.GetOrderStateRequest) (*pb.OrderState, error) {
		return client.GetOrderState(ctx, req)
	}
}

func (t *Tinkoff) LookupSubmission(ctx context.Context, request OrderRequest) (SubmissionObservation, error) {
	return t.lookupSubmission(ctx, request, nil)
}

// The Sandbox request index can lag an accepted order. Give it one bounded
// reread under the submission context before recording an uncertain outcome.
func (t *Tinkoff) lookupSandboxSubmissionAfterPost(ctx context.Context, request OrderRequest, sent *orderInstrumentReference) (SubmissionObservation, error) {
	observation, err := t.lookupSubmission(ctx, request, sent)
	if !errors.Is(err, ErrSubmissionNotLocated) {
		return observation, err
	}
	if err := waitSandboxOrderReadRetry(ctx); err != nil {
		return SubmissionObservation{}, err
	}
	return t.lookupSubmission(ctx, request, sent)
}

func waitSandboxOrderReadRetry(ctx context.Context) error {
	timer := time.NewTimer(200 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
	return ctx.Err()
}

// During a submission, use the instrument reference that formed the outgoing
// order. An independent lookup after a restart still uses the retained reference.
func (t *Tinkoff) lookupSubmission(ctx context.Context, request OrderRequest, sent *orderInstrumentReference) (SubmissionObservation, error) {
	if err := request.Validate(); err != nil {
		return SubmissionObservation{}, err
	}
	if t == nil || t.lookupOrderState == nil || t.accID == "" {
		return SubmissionObservation{}, fmt.Errorf("submission lookup unavailable")
	}
	ctx, cancel, err := t.operationContextWithin(ctx, 10*time.Second)
	if err != nil {
		return SubmissionObservation{}, err
	}
	defer cancel()
	if err := t.waitRateLimit(ctx); err != nil {
		return SubmissionObservation{}, err
	}
	if err := ctx.Err(); err != nil {
		return SubmissionObservation{}, err
	}
	at := time.Now().UTC()
	kind := pb.OrderIdType_ORDER_ID_TYPE_REQUEST
	state, err := t.lookupOrderState(ctx, &pb.GetOrderStateRequest{AccountId: t.accID, OrderId: request.RequestID, OrderIdType: &kind, PriceType: pb.PriceType_PRICE_TYPE_CURRENCY})
	if err != nil {
		if status.Code(err) == codes.NotFound {
			return SubmissionObservation{}, ErrSubmissionNotLocated
		}
		return SubmissionObservation{}, fmt.Errorf("submission lookup failed: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return SubmissionObservation{}, err
	}
	if state == nil || state.OrderRequestId != request.RequestID {
		return SubmissionObservation{}, ErrSubmissionMismatch
	}
	var info figiInfo
	explicit := sent
	if sent != nil {
		info = sent.info
	} else {
		t.mu.RLock()
		info = t.figis[request.Ticker]
		bound, knownOrder := t.orderReferences[state.OrderId]
		t.mu.RUnlock()
		if knownOrder {
			if bound.ticker != request.Ticker {
				return SubmissionObservation{}, ErrSubmissionMismatch
			}
			info = bound.info
		}
		// Exact persisted shares plus the verified request ID constrain the
		// conversion. Only previously observed lot sizes are considered.
		if t.metadataMaxAge > 0 {
			if info.Figi != state.Figi {
				return SubmissionObservation{}, ErrSubmissionMismatch
			}
			shares, countErr := checkedLotShares(state.LotsRequested, info.Lot)
			if countErr != nil || shares != request.Shares {
				shares, countErr = checkedLotShares(state.LotsRequested, info.PreviousLot)
				if knownOrder || countErr != nil || shares != request.Shares {
					return SubmissionObservation{}, ErrSubmissionMismatch
				}
				info.Lot = info.PreviousLot
			}
			explicit = &orderInstrumentReference{ticker: request.Ticker, info: info}
		}
	}
	order, err := t.decodeOrderStateReference(state, "", explicit)
	if err != nil {
		return SubmissionObservation{}, fmt.Errorf("invalid submission state: %w", err)
	}
	expected, err := buildPostOrderRequest(request, info, t.accID)
	if err != nil {
		return SubmissionObservation{}, err
	}
	if state.OrderType != expected.OrderType {
		return SubmissionObservation{}, ErrSubmissionMismatch
	}
	if t.sandbox && order.Status == StatusFilled && order.FilledShares == request.Shares &&
		sandboxFullFillCashConsistent(state, order.FilledShares) && math.Abs(order.Price-order.FilledPrice) <= 1e-9 {
		order.ReferencePriceConvention = sandboxFullFillExecutionReference
	}
	if request.Limit > 0 {
		price := quotationToFloat(expected.Price)
		if order.FilledShares > 0 && !stateFillsWithinLimit(state, order.FilledShares, expected.Price, 1) {
			return SubmissionObservation{}, ErrSubmissionMismatch
		}
		if math.Abs(order.Price-price) > math.Max(1e-8, price*1e-12) {
			// This confirmed Sandbox full-fill format reports executed unit price
			// as InitialSecurityPrice. There is no outstanding limit obligation;
			// accept only a price that respects the persisted owner's boundary.
			if order.ReferencePriceConvention != sandboxFullFillExecutionReference || order.Status != StatusFilled ||
				order.FilledShares != request.Shares ||
				(request.IsBuy && order.FilledPrice > price+1e-9) || (!request.IsBuy && order.FilledPrice < price-1e-9) {
				return SubmissionObservation{}, ErrSubmissionMismatch
			}
		}
	}
	observation := SubmissionObservation{RequestID: request.RequestID, AccountID: t.accID, RetrievedAt: at, Order: order}
	if err := observation.Validate(request, time.Now()); err != nil {
		return SubmissionObservation{}, err
	}
	if err := t.retainOrderReference(order.ID, request.Ticker, info); err != nil {
		return SubmissionObservation{}, err
	}
	return observation, nil
}

// Validate at the consumer boundary as well, so another implementation cannot
// silently supply a stale, unpriced, mismatched or malformed observation.
func (o SubmissionObservation) Validate(r OrderRequest, now time.Time) error {
	if err := r.Validate(); err != nil {
		return err
	}
	if o.RequestID != r.RequestID || o.AccountID == "" || strings.TrimSpace(o.Order.ID) == "" ||
		o.Order.Ticker != r.Ticker || o.Order.IsBuy != r.IsBuy || o.Order.Shares != r.Shares {
		return ErrSubmissionMismatch
	}
	if o.Order.QuantityConvention != "" && (o.Order.QuantityConvention != sandboxFullFillShares ||
		o.Order.Status != StatusFilled || o.Order.FilledShares != r.Shares) {
		return ErrSubmissionMismatch
	}
	if o.Order.ReferencePriceConvention != "" && (o.Order.ReferencePriceConvention != sandboxFullFillExecutionReference ||
		o.Order.Status != StatusFilled || o.Order.FilledShares != r.Shares || math.Abs(o.Order.Price-o.Order.FilledPrice) > 1e-9) {
		return ErrSubmissionMismatch
	}
	if o.RetrievedAt.IsZero() || o.RetrievedAt.After(now.Add(time.Second)) || now.Sub(o.RetrievedAt) > 15*time.Second {
		return fmt.Errorf("submission observation is stale or undated")
	}
	switch o.Order.Status {
	case StatusWorking, StatusPartial, StatusFilled, StatusRejected, "отменена":
	default:
		return fmt.Errorf("unsupported observed order status")
	}
	if _, _, err := checkedOrderCounts(int64(o.Order.Shares), int64(o.Order.FilledShares), 1, o.Order.Status); err != nil {
		return err
	}
	if validatedFillStatus(o.Order.Status, o.Order.Shares, o.Order.FilledShares) != o.Order.Status {
		return fmt.Errorf("observed status has not been reconciled with filled quantity")
	}
	if !finite(o.Order.Price) || o.Order.Price < 0 || !finite(o.Order.FilledPrice) || o.Order.FilledPrice < 0 ||
		(o.Order.FilledShares > 0 && o.Order.FilledPrice <= 0) || (r.Limit > 0 && o.Order.Price <= 0) {
		return fmt.Errorf("invalid observed order price")
	}
	if r.Limit > 0 && (!r.AllowsPrice(o.Order.Price) || o.Order.FilledShares > 0 && !r.AllowsPrice(o.Order.FilledPrice)) {
		return ErrSubmissionMismatch
	}
	if o.Order.Commission != nil && (*o.Order.Commission < 0 || math.IsNaN(*o.Order.Commission) || math.IsInf(*o.Order.Commission, 0)) {
		return fmt.Errorf("invalid observed order commission")
	}
	return nil
}

var _ SubmissionReader = (*Tinkoff)(nil)

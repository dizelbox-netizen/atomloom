package broker

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/russianinvestments/invest-api-go-sdk/investgo"
	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
)

// OrderRequest identifies one submission, not an exchange order or execution.
// Persist it before calling SubmitOrder. Unknown outcomes require reconciliation;
// neither this interface nor the broker's idempotency window authorises retries.
type OrderRequest struct {
	RequestID string  `json:"requestId"`
	Ticker    string  `json:"ticker"`
	IsBuy     bool    `json:"isBuy"`
	Shares    int     `json:"shares"`
	Limit     float64 `json:"limit"` // zero is an explicitly requested market order
}

type RequestOrderBroker interface {
	SubmitOrder(OrderRequest) (*Order, error)
}

// ContextOrderBroker preserves the same persisted request while bounding the
// complete adapter operation. Unknown outcomes still require reconciliation.
type ContextOrderBroker interface {
	RequestOrderBroker
	SubmitOrderContext(context.Context, OrderRequest) (*Order, error)
}

func (r OrderRequest) Validate() error {
	id, err := uuid.Parse(r.RequestID)
	if err != nil || id == uuid.Nil || id.String() != r.RequestID {
		return fmt.Errorf("submission requires a canonical nonzero client UUID")
	}
	if strings.TrimSpace(r.Ticker) == "" || r.Shares <= 0 || r.Limit < 0 || !finite(r.Limit) {
		return fmt.Errorf("invalid submission instrument, quantity or price")
	}
	return nil
}

// Translation keeps the persisted client UUID unchanged. The configured broker
// owns account and instrument resolution; callers cannot supply another account.
func buildPostOrderRequest(r OrderRequest, info figiInfo, account string) (*investgo.PostOrderRequest, error) {
	if err := r.Validate(); err != nil {
		return nil, err
	}
	if account == "" || info.Figi == "" || info.Lot <= 0 || r.Shares%info.Lot != 0 {
		return nil, fmt.Errorf("submission requires an account, instrument and exact lot quantity")
	}
	if _, err := checkedLotShares(int64(r.Shares/info.Lot), info.Lot); err != nil {
		return nil, err
	}
	direction := pb.OrderDirection_ORDER_DIRECTION_SELL
	if r.IsBuy {
		direction = pb.OrderDirection_ORDER_DIRECTION_BUY
	}
	orderType := pb.OrderType_ORDER_TYPE_MARKET
	var price *pb.Quotation
	if r.Limit > 0 {
		var err error
		price, err = limitQuotation(r.Limit, info.MinStep, r.IsBuy)
		if err != nil {
			return nil, err
		}
		orderType = pb.OrderType_ORDER_TYPE_LIMIT
	}
	return &investgo.PostOrderRequest{InstrumentId: info.Figi, Quantity: int64(r.Shares / info.Lot),
		Price: price, Direction: direction, AccountId: account, OrderType: orderType, OrderId: r.RequestID}, nil
}

var _ RequestOrderBroker = (*Tinkoff)(nil)
var _ ContextOrderBroker = (*Tinkoff)(nil)

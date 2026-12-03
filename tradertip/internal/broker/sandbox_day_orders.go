package broker

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
	"tradertip/internal/risk"
)

// DayOrder preserves the venue status even when the instrument or its lot
// cannot be decoded, or the active status lags behind a cumulative fill.
type DayOrder struct {
	ID          string    `json:"id"`
	RequestID   string    `json:"requestId,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
	VenueStatus string    `json:"venueStatus"`
	VenueType   string    `json:"venueType,omitempty"`
	Order       *Order    `json:"order,omitempty"`
}

type SandboxDayOrders struct {
	From           time.Time  `json:"from"`
	Through        time.Time  `json:"through"`
	ReceivedAt     time.Time  `json:"receivedAt"`
	AccountSHA256  string     `json:"accountSHA256"`
	RequestSHA256  string     `json:"requestSHA256"`
	ResponseSHA256 string     `json:"responseSHA256"`
	Rows           []DayOrder `json:"rows"`
}

func moscowMidnight(at time.Time) time.Time {
	d := at.In(risk.MSK)
	return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, risk.MSK).UTC()
}

// Query today's created orders. GetSandboxOrders has no cursor or coverage
// guarantee. The returned rows describe observed orders only.
func (t *Tinkoff) ReadSandboxDayOrders(ctx context.Context, through time.Time) (SandboxDayOrders, error) {
	var out SandboxDayOrders
	now := time.Now()
	from := moscowMidnight(now)
	if t == nil || !t.sandbox || t.accID == "" || t.reads.orders == nil ||
		through.Before(from) || through.After(now) {
		return out, fmt.Errorf("current sandbox day and bound account required")
	}
	filters := &pb.GetOrdersRequest_GetOrdersRequestFilters{
		From: timestamppb.New(from), To: timestamppb.New(through),
		ExecutionStatus: []pb.OrderExecutionReportStatus{
			pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_NEW, pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_PARTIALLYFILL,
			pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_FILL, pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_CANCELLED,
			pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_REJECTED,
		},
	}
	request := &pb.GetOrdersRequest{AccountId: t.accID, AdvancedFilters: filters}
	res, err := brokerRead(t, ctx, func(c context.Context) (*pb.GetOrdersResponse, error) { return t.reads.orders(c, request) })
	received := time.Now().UTC()
	if err != nil {
		return out, fmt.Errorf("sandbox day orders unavailable: %w", err)
	}
	if res == nil || !from.Equal(moscowMidnight(received)) {
		return out, fmt.Errorf("sandbox day orders unavailable")
	}
	encode := proto.MarshalOptions{Deterministic: true}
	reqRaw, err := encode.Marshal(request)
	if err != nil {
		return out, err
	}
	raw, err := encode.Marshal(res)
	if err != nil {
		return out, err
	}
	seen, requests := map[string]bool{}, map[string]bool{}
	rows := make([]DayOrder, 0, len(res.Orders))
	for _, s := range res.Orders {
		if s == nil || s.OrderDate == nil || s.OrderDate.CheckValid() != nil || strings.TrimSpace(s.OrderId) == "" ||
			strings.TrimSpace(s.OrderId) != s.OrderId || strings.TrimSpace(s.OrderRequestId) != s.OrderRequestId || seen[s.OrderId] ||
			s.OrderRequestId != "" && requests[s.OrderRequestId] {
			return out, fmt.Errorf("ambiguous sandbox day order identity")
		}
		at := s.OrderDate.AsTime()
		if at.Before(from) || at.After(through) {
			return out, fmt.Errorf("sandbox returned an order outside the requested day interval")
		}
		if _, err := checkedOrderStatus(s.ExecutionReportStatus); err != nil {
			return out, err
		}
		seen[s.OrderId], requests[s.OrderRequestId] = true, true
		row := DayOrder{ID: s.OrderId, RequestID: s.OrderRequestId, CreatedAt: at, VenueStatus: s.ExecutionReportStatus.String(), VenueType: s.OrderType.String()}
		// Do not import instrument metadata into the trading process for a
		// diagnostic. An external or undecodable order is still evidence.
		if o, err := t.decodeOrderState(s, s.OrderId); err == nil {
			row.Order = &o
		}
		rows = append(rows, row)
	}
	return SandboxDayOrders{From: from, Through: through.UTC(), ReceivedAt: received, AccountSHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(t.accID))),
		RequestSHA256: fmt.Sprintf("%x", sha256.Sum256(reqRaw)), ResponseSHA256: fmt.Sprintf("%x", sha256.Sum256(raw)), Rows: rows}, nil
}

package broker

import (
	"context"
	"fmt"
	"strings"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/protobuf/encoding/protojson"
)

// ReadSandboxEntryReceipt retrieves the original terminal state by exchange ID.
// A broker rejection with zero fills returns admitted=false.
func (c *EvidenceClient) ReadSandboxEntryReceipt(ctx context.Context, exchangeID, requestID string) (doc EvidenceDocument, admitted bool, err error) {
	if c == nil || c.reader == nil || !c.reader.sandbox || c.reader.accID == "" || c.conn == nil || exchangeID == "" ||
		strings.TrimSpace(exchangeID) != exchangeID || requestID == "" {
		return doc, false, fmt.Errorf("нужен счёт Sandbox и идентификаторы покупки")
	}
	idType := pb.OrderIdType_ORDER_ID_TYPE_EXCHANGE
	request := &pb.GetOrderStateRequest{AccountId: c.reader.accID, OrderId: exchangeID, OrderIdType: &idType, PriceType: pb.PriceType_PRICE_TYPE_CURRENCY}
	client := pb.NewSandboxServiceClient(c.conn)
	state, err := brokerRead(c.reader, ctx, func(ctx context.Context) (*pb.OrderState, error) {
		doc.RequestedAt = time.Now().UTC()
		reply, err := client.GetSandboxOrderState(ctx, request)
		doc.ReceivedAt = time.Now().UTC()
		return reply, err
	})
	if err != nil {
		return EvidenceDocument{}, false, fmt.Errorf("брокер не вернул состояние покупки")
	}
	if state == nil || state.OrderId != exchangeID || state.Direction != pb.OrderDirection_ORDER_DIRECTION_BUY ||
		(state.OrderRequestId != "" && state.OrderRequestId != requestID) {
		return EvidenceDocument{}, false, fmt.Errorf("ответ брокера относится к другой заявке")
	}
	switch state.ExecutionReportStatus {
	case pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_REJECTED:
		if state.LotsExecuted != 0 {
			return EvidenceDocument{}, false, fmt.Errorf("у отклонённой покупки есть исполнение")
		}
		return EvidenceDocument{}, false, nil
	case pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_FILL, pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_CANCELLED:
	default:
		return EvidenceDocument{}, false, fmt.Errorf("покупка ещё не достигла конечного состояния")
	}
	doc.Request, err = protojson.Marshal(request)
	if err != nil {
		return EvidenceDocument{}, false, err
	}
	doc.Response, err = protojson.Marshal(state)
	if err != nil {
		return EvidenceDocument{}, false, err
	}
	doc.Kind = pb.SandboxService_GetSandboxOrderState_FullMethodName
	return doc, true, nil
}

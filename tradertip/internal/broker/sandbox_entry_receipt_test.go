package broker

import (
	"context"
	"errors"
	"testing"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func TestSandboxEntryReceiptRetainsOriginalTerminalReply(t *testing.T) {
	full := sandboxCapturedStates(t)[0]
	for _, tc := range []struct {
		name  string
		edit  func(*pb.OrderState)
		read  bool
		wants bool
	}{
		{name: "raw full fill", read: true, wants: true},
		{name: "zero-fill cancellation", edit: func(s *pb.OrderState) {
			s.ExecutionReportStatus = pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_CANCELLED
			s.LotsExecuted = 0
		}, read: true, wants: true},
		{name: "broker rejection", edit: func(s *pb.OrderState) {
			s.ExecutionReportStatus = pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_REJECTED
			s.LotsExecuted = 0
		}, read: true},
		{name: "rejection with fills", edit: func(s *pb.OrderState) {
			s.ExecutionReportStatus = pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_REJECTED
		}},
		{name: "open order", edit: func(s *pb.OrderState) {
			s.ExecutionReportStatus = pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_NEW
		}},
		{name: "other request", edit: func(s *pb.OrderState) { s.OrderRequestId = "different" }},
		{name: "other exchange ID", edit: func(s *pb.OrderState) { s.OrderId = "different" }},
		{name: "other side", edit: func(s *pb.OrderState) { s.Direction = pb.OrderDirection_ORDER_DIRECTION_SELL }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := proto.Clone(full).(*pb.OrderState)
			state.Direction = pb.OrderDirection_ORDER_DIRECTION_BUY
			if tc.edit != nil {
				tc.edit(state)
			}
			conn := &recordingLookupConn{response: state}
			client := &EvidenceClient{reader: &Tinkoff{sandbox: true, accID: "selected"}, conn: conn}
			doc, admitted, err := client.ReadSandboxEntryReceipt(context.Background(), full.OrderId, full.OrderRequestId)
			if (err == nil) != tc.read || admitted != tc.wants || conn.calls != 1 ||
				conn.method != pb.SandboxService_GetSandboxOrderState_FullMethodName ||
				conn.request.AccountId != "selected" || conn.request.OrderId != full.OrderId ||
				conn.request.GetOrderIdType() != pb.OrderIdType_ORDER_ID_TYPE_EXCHANGE {
				t.Fatal("wrong route or acceptance", admitted, err)
			}
			if admitted {
				var retained pb.OrderState
				if doc.RequestedAt.IsZero() || doc.ReceivedAt.Before(doc.RequestedAt) || doc.Kind != conn.method ||
					protojson.Unmarshal(doc.Response, &retained) != nil || !proto.Equal(&retained, state) {
					t.Fatal("altered original response")
				}
			}
		})
	}
	conn := &recordingLookupConn{err: errors.New("outage")}
	client := &EvidenceClient{reader: &Tinkoff{sandbox: true, accID: "selected"}, conn: conn}
	if _, ok, err := client.ReadSandboxEntryReceipt(context.Background(), full.OrderId, full.OrderRequestId); ok || err == nil {
		t.Fatal("failed read produced a receipt")
	}
	client.reader.sandbox = false
	if _, ok, err := client.ReadSandboxEntryReceipt(context.Background(), full.OrderId, full.OrderRequestId); ok || err == nil || conn.calls != 1 {
		t.Fatal("non-Sandbox account reached the transport")
	}
}

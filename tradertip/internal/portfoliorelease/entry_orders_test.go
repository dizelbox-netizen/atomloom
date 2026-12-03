package portfoliorelease

import (
	"encoding/json"
	"testing"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"
	"tradertip/internal/broker"
	"tradertip/internal/reconciliation"
	"tradertip/internal/risk"
)

func TestEntryOrderArchiveMatchesBuyFillsAndUsesCreationDay(t *testing.T) {
	start := time.Date(2026, 1, 10, 23, 30, 0, 0, risk.MSK)
	end := start.Add(48 * time.Hour)
	created := start.Add(29 * time.Minute)
	e := PortfolioEvaluation{
		Schema: PortfolioEvaluationSchema,
		Ledger: reconciliation.Export{
			Account: "account", Opening: reconciliation.Snapshot{At: start}, Closing: reconciliation.Snapshot{At: end},
			Operations: []reconciliation.Operation{
				{ID: "first", Kind: "BUY", At: created.Add(2 * time.Minute), OrderID: "a", Instrument: "UID-A", Quantity: 10, CashDelta: "-1000"},
				{ID: "second", Kind: "BUY", At: created.Add(3 * time.Minute), OrderID: "a", Instrument: "UID-A", Quantity: 10, CashDelta: "-1000"},
			},
		},
	}
	receipt := func(account, id, figi, uid string, lots int64, observed time.Time) broker.EvidenceDocument {
		t.Helper()
		request, err := protojson.Marshal(&pb.GetOrderStateRequest{AccountId: account, OrderId: id})
		if err != nil {
			t.Fatal(err)
		}
		response, err := protojson.Marshal(&pb.OrderState{
			OrderId: id, Figi: figi, InstrumentUid: uid, OrderDate: timestamppb.New(created),
			ExecutionReportStatus: pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_CANCELLED,
			Direction:             pb.OrderDirection_ORDER_DIRECTION_BUY, LotsRequested: 3, LotsExecuted: lots,
		})
		if err != nil {
			t.Fatal(err)
		}
		return broker.EvidenceDocument{Kind: pb.SandboxService_GetSandboxOrderState_FullMethodName,
			RequestedAt: observed, ReceivedAt: observed, Request: request, Response: response}
	}
	good := receipt("account", "a", "FIGI-A", "UID-A", 2, end)
	cancel := receipt("account", "b", "FIGI-B", "UID-B", 0, end)
	archive := func(docs ...broker.EvidenceDocument) []byte {
		t.Helper()
		raw, err := json.Marshal(docs)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	if err := e.AttachEntryOrders(archive(good, cancel)); err != nil {
		t.Fatal(err)
	}
	if counts, err := e.entryOrderCounts(); err != nil || len(counts) != 1 || counts["2026-01-10"] != 2 {
		t.Fatalf("both orders should count on the creation date: %+v, %v", counts, err)
	}
	for _, test := range []struct {
		name string
		docs []broker.EvidenceDocument
	}{
		{"missing funded order", []broker.EvidenceDocument{cancel}},
		{"duplicate order", []broker.EvidenceDocument{good, good}},
		{"other account", []broker.EvidenceDocument{receipt("another", "a", "FIGI-A", "UID-A", 2, end)}},
		{"another instrument", []broker.EvidenceDocument{receipt("account", "a", "FIGI-B", "UID-B", 2, end)}},
		{"fill outside ledger", []broker.EvidenceDocument{good, receipt("account", "b", "FIGI-B", "UID-B", 1, end)}},
		{"state read before period closed", []broker.EvidenceDocument{receipt("account", "a", "FIGI-A", "UID-A", 2, end.Add(-time.Second))}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := e.AttachEntryOrders(archive(test.docs...)); err == nil {
				t.Fatal("inconsistent archive accepted")
			}
			if counts, err := e.entryOrderCounts(); err != nil || counts["2026-01-10"] != 2 {
				t.Fatalf("failed attach replaced a verified archive: %+v, %v", counts, err)
			}
		})
	}
	t.Run("raw terminal full fill reports shares", func(t *testing.T) {
		var state pb.OrderState
		if err := protojson.Unmarshal(good.Response, &state); err != nil {
			t.Fatal(err)
		}
		state.ExecutionReportStatus = pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_FILL
		state.LotsRequested, state.LotsExecuted = 2, 20
		state.OrderRequestId = "9da3f705-4eac-42d1-989a-f924a30be261"
		state.InitialSecurityPrice = &pb.MoneyValue{Currency: "rub", Units: 100}
		state.AveragePositionPrice = &pb.MoneyValue{Currency: "rub", Units: 100}
		state.ExecutedOrderPrice = &pb.MoneyValue{Currency: "rub", Units: 2000}
		state.TotalOrderAmount = &pb.MoneyValue{Currency: "rub", Units: 2000}
		state.ExecutedCommission = &pb.MoneyValue{Currency: "rub", Units: 1}
		full := good
		var err error
		full.Response, err = protojson.Marshal(&state)
		if err != nil {
			t.Fatal(err)
		}
		draft := e
		if err := draft.AttachEntryOrders(archive(full, cancel)); err != nil {
			t.Fatal("verified share-unit response was refused", err)
		}
		draft.Ledger.Operations = append([]reconciliation.Operation(nil), e.Ledger.Operations...)
		draft.Ledger.Operations[1].CashDelta = "-999.99"
		if err := draft.AttachEntryOrders(archive(full, cancel)); err == nil {
			t.Fatal("accepted share-unit response despite different ledger cash")
		}
		draft.Ledger.Operations[1].CashDelta = "-1000"
		draft.Ledger.Operations[1].Quantity = 9
		if err := draft.AttachEntryOrders(archive(full, cancel)); err == nil {
			t.Fatal("accepted share-unit response despite different ledger quantity")
		}
	})
}

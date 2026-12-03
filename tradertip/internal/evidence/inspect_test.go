package evidence

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
	"tradertip/internal/broker"
)

func observationFixture() broker.AccountEvidence {
	at := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	c := broker.AccountEvidence{Version: 1, AccountID: "synthetic", Environment: "SANDBOX", From: at.Add(-time.Hour), To: at, StartedAt: at, FinishedAt: at, Complete: true}
	doc := func(kind string, req, res proto.Message) broker.EvidenceDocument {
		a, _ := protojson.Marshal(req)
		b, _ := protojson.Marshal(res)
		return broker.EvidenceDocument{Kind: kind, RequestedAt: at, ReceivedAt: at, Request: a, Response: b}
	}
	currency, limit := pb.PortfolioRequest_RUB, int32(500)
	portfolio := func(when string) broker.EvidenceDocument {
		return doc("portfolio_"+when, &pb.PortfolioRequest{AccountId: c.AccountID, Currency: &currency}, &pb.PortfolioResponse{AccountId: c.AccountID})
	}
	positions := func(when string) broker.EvidenceDocument {
		return doc("positions_"+when, &pb.PositionsRequest{AccountId: c.AccountID}, &pb.PositionsResponse{})
	}
	op := &pb.OperationItem{Id: "mutable-operation-id", BrokerAccountId: c.AccountID, Date: timestamppb.New(at.Add(-time.Minute)),
		Type: pb.OperationType_OPERATION_TYPE_BUY, State: pb.OperationState_OPERATION_STATE_EXECUTED,
		Payment: &pb.MoneyValue{Currency: "rub", Units: -100}, Price: &pb.MoneyValue{Currency: "rub", Units: 100},
		TradesInfo: &pb.OperationItemTrades{Trades: []*pb.OperationItemTrade{{Num: "fill", Date: timestamppb.New(at.Add(-time.Minute)), Quantity: 1, Price: &pb.MoneyValue{Currency: "rub", Units: 100}}}}}
	c.Documents = []broker.EvidenceDocument{portfolio("before"), positions("before"),
		doc("operations", &pb.GetOperationsByCursorRequest{AccountId: c.AccountID, From: timestamppb.New(c.From), To: timestamppb.New(c.To), Limit: &limit}, &pb.GetOperationsByCursorResponse{Items: []*pb.OperationItem{op}}),
		portfolio("after"), positions("after")}
	return c
}

func inspectFixture(t *testing.T, c broker.AccountEvidence) (Inspection, string) {
	t.Helper()
	p, err := Store(t.TempDir(), c)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Inspect(p)
	if err != nil {
		t.Fatal(err)
	}
	return r, p
}

func TestInspectCompleteObservationCannotCertifyAccounting(t *testing.T) {
	r, _ := inspectFixture(t, observationFixture())
	if r.Status != "OBSERVATION_COMPLETE" || r.Operations != 1 || r.TradeRecords != 1 || r.MissingTradeFees != 1 || r.Documents != 5 || len(r.Issues) != 0 {
		t.Fatalf("incorrect evidence quality: %+v", r)
	}
	if r.MayClearHolds || r.HistoricalBalances || r.BrokerAuthenticated || len(r.AccountingBlockers) < 7 {
		t.Fatal("local observations certified as account truth", r)
	}
}

func TestInspectZeroFeeIsDifferentFromMissingFee(t *testing.T) {
	c := observationFixture()
	var p pb.GetOperationsByCursorResponse
	if err := protojson.Unmarshal(c.Documents[2].Response, &p); err != nil {
		t.Fatal(err)
	}
	p.Items[0].Commission = &pb.MoneyValue{Currency: "rub"}
	c.Documents[2].Response, _ = protojson.Marshal(&p)
	r, _ := inspectFixture(t, c)
	if r.MissingTradeFees != 0 || r.Status != "OBSERVATION_COMPLETE" || len(r.AccountingBlockers) != 6 {
		t.Fatal(r)
	}
}

func TestInspectPartialCaptureIsNotAnEmptyTradingPeriod(t *testing.T) {
	c := observationFixture()
	c.Complete, c.Failure, c.Documents = false, "read_rpc_failed", c.Documents[:2]
	r, _ := inspectFixture(t, c)
	if r.Status != "INCOMPLETE" || r.Operations != 0 || len(r.Issues) != 0 {
		t.Fatal(r)
	}
}

func TestInspectRejectsForeignPositionsResponse(t *testing.T) {
	for _, index := range []int{1, 4} {
		c := observationFixture()
		c.Documents[index].Response, _ = protojson.Marshal(&pb.PositionsResponse{AccountId: "foreign"})
		r, _ := inspectFixture(t, c)
		if r.Status != "INCONSISTENT" || !slices.Contains(r.Issues, "positions_unverified") || r.MayClearHolds {
			t.Fatalf("foreign response at document %d passed inspection: %+v", index, r)
		}
	}
}

func TestInspectRejectsProtocolAndFinancialDataDefects(t *testing.T) {
	for _, scenario := range []string{"order", "empty-complete", "account", "time", "filter", "duplicate", "cursor", "nanos", "fill"} {
		t.Run(scenario, func(t *testing.T) {
			c := observationFixture()
			switch scenario {
			case "order":
				c.Documents[0], c.Documents[1] = c.Documents[1], c.Documents[0]
			case "empty-complete":
				c.Documents = nil
			case "account":
				c.AccountID = "different"
			case "time":
				c.Documents[2].RequestedAt = c.StartedAt.Add(-time.Second)
			case "filter":
				c.Documents[2].Request = json.RawMessage(`{"accountId":"synthetic","withoutCommissions":true}`)
			default:
				var p pb.GetOperationsByCursorResponse
				if err := protojson.Unmarshal(c.Documents[2].Response, &p); err != nil {
					t.Fatal(err)
				}
				switch scenario {
				case "duplicate":
					p.Items = append(p.Items, p.Items[0])
				case "cursor":
					p.HasNext = true
				case "nanos":
					p.Items[0].Payment.Nano = 1
				case "fill":
					p.Items[0].TradesInfo.Trades[0].Quantity = -1
				}
				c.Documents[2].Response, _ = protojson.Marshal(&p)
			}
			r, _ := inspectFixture(t, c)
			if r.Status != "INCONSISTENT" || len(r.Issues) == 0 {
				t.Fatal("defect accepted", r)
			}
		})
	}
}

func TestInspectRejectsTamperedObjectAndManifestAmbiguity(t *testing.T) {
	for _, scenario := range []string{"tamper", "symlink", "path", "duplicate-key", "extra-key", "certified"} {
		t.Run(scenario, func(t *testing.T) {
			_, p := inspectFixture(t, observationFixture())
			raw, _ := os.ReadFile(p)
			var m Manifest
			if err := json.Unmarshal(raw, &m); err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "tamper", "symlink":
				object := filepath.Join(filepath.Dir(filepath.Dir(p)), "objects", m.Documents[0].SHA256+".json")
				if scenario == "tamper" {
					if err := os.WriteFile(object, []byte(`{}`), 0600); err != nil {
						t.Fatal(err)
					}
				} else {
					if err := os.Remove(object); err != nil {
						t.Fatal(err)
					}
					if err := os.Symlink(p, object); err != nil {
						t.Fatal(err)
					}
				}
			case "path":
				m.Documents[0].SHA256 = "../../outside"
				raw, _ = json.Marshal(m)
			case "duplicate-key":
				raw = []byte(strings.Replace(string(raw), `"mayClearHolds": false`, `"mayClearHolds": false,"MAYCLEARHOLDS":true`, 1))
			case "extra-key":
				raw = append([]byte(`{"unexpected":true,`), raw[1:]...)
			case "certified":
				m.MayClearHolds = true
				raw, _ = json.Marshal(m)
			}
			if err := os.WriteFile(p, raw, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := Inspect(p); err == nil {
				t.Fatal("unsafe input accepted")
			}
		})
	}
}

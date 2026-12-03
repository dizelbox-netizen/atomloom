package reconciliation

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
	"tradertip/internal/broker"
	"tradertip/internal/evidence"
	"tradertip/internal/filljournal"
)

func sourceFixture(t *testing.T, edit func(*broker.AccountEvidence)) (Export, SourceBindings, string, string) {
	t.Helper()
	x := fixture()
	at := x.Opening.At.Add(time.Hour)
	observed := x.Closing.At.Add(time.Second)
	rub := func(units int64, nano int32) *pb.MoneyValue {
		return &pb.MoneyValue{Currency: "rub", Units: units, Nano: nano}
	}
	trade := func(num string, q, price int64, when time.Time) *pb.OperationItemTrade {
		return &pb.OperationItemTrade{Num: num, Quantity: q, Date: timestamppb.New(when), Price: rub(price, 0)}
	}
	buy := &pb.OperationItem{Id: "source-buy", BrokerAccountId: x.Account, Date: timestamppb.New(at), Type: pb.OperationType_OPERATION_TYPE_BUY, State: pb.OperationState_OPERATION_STATE_EXECUTED, InstrumentUid: "instrument-A", Payment: rub(-1000, 0), Price: rub(100, 0), Commission: rub(0, 500000000), Quantity: 10, QuantityDone: 10, TradesInfo: &pb.OperationItemTrades{Trades: []*pb.OperationItemTrade{trade("trade-1", 4, 100, at), trade("trade-2", 6, 100, at)}}}
	sell := &pb.OperationItem{Id: "source-sell", BrokerAccountId: x.Account, Date: timestamppb.New(at.Add(time.Hour)), Type: pb.OperationType_OPERATION_TYPE_SELL, State: pb.OperationState_OPERATION_STATE_EXECUTED, InstrumentUid: "instrument-A", Payment: rub(550, 0), Price: rub(110, 0), Commission: rub(0, 275000000), Quantity: 5, QuantityDone: 5, TradesInfo: &pb.OperationItemTrades{Trades: []*pb.OperationItemTrade{trade("trade-3", 5, 110, at.Add(time.Hour))}}}
	fee := func(id, parent string, when time.Time, nano int32) *pb.OperationItem {
		return &pb.OperationItem{Id: id, ParentOperationId: parent, BrokerAccountId: x.Account, Date: timestamppb.New(when), Type: pb.OperationType_OPERATION_TYPE_BROKER_FEE, State: pb.OperationState_OPERATION_STATE_EXECUTED, Payment: rub(0, -nano)}
	}
	c := broker.AccountEvidence{Version: 1, AccountID: x.Account, Environment: "SANDBOX", From: x.Opening.At, To: x.Closing.At, StartedAt: observed, FinishedAt: observed, Complete: true}
	doc := func(kind string, req, res proto.Message) broker.EvidenceDocument {
		a, _ := protojson.Marshal(req)
		b, _ := protojson.Marshal(res)
		return broker.EvidenceDocument{Kind: kind, RequestedAt: observed, ReceivedAt: observed, Request: a, Response: b}
	}
	currency, limit := pb.PortfolioRequest_RUB, int32(500)
	portfolio := func(label string) broker.EvidenceDocument {
		return doc("portfolio_"+label, &pb.PortfolioRequest{AccountId: x.Account, Currency: &currency}, &pb.PortfolioResponse{AccountId: x.Account})
	}
	positions := func(label string) broker.EvidenceDocument {
		return doc("positions_"+label, &pb.PositionsRequest{AccountId: x.Account}, &pb.PositionsResponse{})
	}
	c.Documents = []broker.EvidenceDocument{portfolio("before"), positions("before"), doc("operations", &pb.GetOperationsByCursorRequest{AccountId: x.Account, From: timestamppb.New(x.Opening.At), To: timestamppb.New(x.Closing.At), Limit: &limit}, &pb.GetOperationsByCursorResponse{Items: []*pb.OperationItem{buy, fee("source-buy-fee", "source-buy", at, 500000000), sell, fee("source-sell-fee", "source-sell", at.Add(time.Hour), 275000000)}}), portfolio("after"), positions("after")}
	if edit != nil {
		edit(&c)
	}
	path, err := evidence.Store(t.TempDir(), c)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := evidence.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	var pageHash string
	for _, d := range loaded.Documents {
		if d.Reference.Kind == "operations" {
			pageHash = d.Reference.SHA256
			break
		}
	}
	x.SourceSHA256 = []string{pageHash}
	bindings := SourceBindings{Version: 1, ManifestSHA256: loaded.Inspection.ManifestSHA256, Instruments: map[string]string{"SYNTH": "instrument-A"}, Links: []SourceLink{
		{ExportID: "fill1", OperationID: "source-buy", DocumentSHA256: pageHash, TradeNumber: "trade-1"}, {ExportID: "fill2", OperationID: "source-buy", DocumentSHA256: pageHash, TradeNumber: "trade-2"},
		{ExportID: "fee1", OperationID: "source-buy-fee", DocumentSHA256: pageHash}, {ExportID: "fill3", OperationID: "source-sell", DocumentSHA256: pageHash, TradeNumber: "trade-3"}, {ExportID: "fee2", OperationID: "source-sell-fee", DocumentSHA256: pageHash}}}
	journalPath := filepath.Join(t.TempDir(), "fills.jsonl")
	var journal []byte
	for i, row := range []struct {
		order                string
		buy                  bool
		n, cum               int
		price, fee, totalFee float64
	}{{"buy", true, 4, 4, 100, .2, .2}, {"buy", true, 6, 10, 100, .3, .5}, {"sell", false, 5, 5, 110, .275, .275}} {
		r := filljournal.Record{Version: 1, Ticker: "SYNTH", Buy: row.buy, Shares: row.n, Price: row.price, Fee: row.fee, FeeSource: "broker", At: observed.Add(time.Duration(i) * time.Second), Order: &filljournal.OrderEvidence{OrderID: row.order, Ticker: "SYNTH", Buy: row.buy, RequestedShares: row.cum, CumulativeShares: row.cum, CumulativeNotional: float64(row.cum) * row.price, CumulativeCommission: row.totalFee}}
		if row.order == "buy" {
			r.Order.RequestedShares = 10
		}
		b, _ := json.Marshal(r)
		journal = append(journal, append(b, '\n')...)
	}
	if err := os.WriteFile(journalPath, journal, 0600); err != nil {
		t.Fatal(err)
	}
	return x, bindings, path, journalPath
}

func editSourceOperations(t *testing.T, c *broker.AccountEvidence, edit func(*pb.GetOperationsByCursorResponse)) {
	t.Helper()
	var page pb.GetOperationsByCursorResponse
	if err := protojson.Unmarshal(c.Documents[2].Response, &page); err != nil {
		t.Fatal(err)
	}
	edit(&page)
	c.Documents[2].Response, _ = protojson.Marshal(&page)
}

func TestSourceComparisonExactManualCashAndNativeFillsNeverReleaseHolds(t *testing.T) {
	x, b, c, f := sourceFixture(t, nil)
	r, err := CheckSources(context.Background(), x, c, f, b)
	if err != nil || !r.SourceProjectionMatched || !r.NativeProjectionMatched || r.Arithmetic.ExpectedCash != "9549.225000000" || r.ComparedOperations != 5 || r.ObservedOperations != 4 || r.ObservedFills != 3 || r.NativeOrders != 2 || len(r.Differences) != 0 {
		t.Fatalf("incorrect source/native comparison: %+v %v", r, err)
	}
	if !r.ReadOnly || r.MayClearHolds || r.Status != "REQUIRES_RECONCILIATION" || r.Capture.BrokerAuthenticated || !strings.Contains(strings.Join(r.Blockers, " "), "order_operation_mapping_unverified") || !strings.Contains(strings.Join(r.Blockers, " "), "historical_boundary_balances_missing") {
		t.Fatal("locally matching projections were mistaken for final account evidence")
	}
}

func TestSourceComparisonRejectsTamperedIdentitiesAndBindingSchema(t *testing.T) {
	for _, kind := range []string{"manifest", "account", "period", "link-duplicate", "version"} {
		t.Run(kind, func(t *testing.T) {
			x, b, c, f := sourceFixture(t, nil)
			switch kind {
			case "manifest":
				b.ManifestSHA256 = strings.Repeat("0", 64)
			case "account":
				x.Account = "other"
			case "period":
				x.Closing.At = x.Closing.At.Add(time.Second)
			case "link-duplicate":
				b.Links = append(b.Links, b.Links[0])
			case "version":
				b.Version = 2
			}
			if _, err := CheckSources(context.Background(), x, c, f, b); err == nil {
				t.Fatal("invalid source identity accepted")
			}
		})
	}
}

func TestSourceComparisonDetectsIncorrectReferencesAndDuplicateConsumption(t *testing.T) {
	for _, kind := range []string{"page", "missing", "reused", "extra", "page-set", "trade-price", "instrument", "split-order"} {
		t.Run(kind, func(t *testing.T) {
			x, b, c, f := sourceFixture(t, nil)
			switch kind {
			case "page":
				b.Links[0].DocumentSHA256 = strings.Repeat("b", 64)
			case "missing":
				b.Links = b.Links[1:]
			case "reused":
				b.Links[1].TradeNumber = b.Links[0].TradeNumber
			case "extra":
				b.Links = append(b.Links, SourceLink{ExportID: "extra"})
			case "page-set":
				x.SourceSHA256 = []string{strings.Repeat("c", 64)}
			case "trade-price":
				x.Operations[0].Price = "99"
				x.Operations[0].CashDelta = "-396"
				x.Closing.Cash = "9553.225"
			case "instrument":
				for i := range x.Operations {
					if x.Operations[i].Kind == "BUY" || x.Operations[i].Kind == "SELL" {
						x.Operations[i].Instrument = "other"
					}
				}
				x.Closing.Positions = map[string]int64{"other": 5}
				for i := range x.LocalOrders {
					x.LocalOrders[i].Instrument = "other"
				}
			case "split-order":
				x.Operations[1].OrderID = "other"
			}
			r, err := CheckSources(context.Background(), x, c, f, b)
			if err != nil {
				t.Fatal(err)
			}
			if r.SourceProjectionMatched || len(r.Differences)+len(r.Blockers) == 0 {
				t.Fatal("incorrect projection accepted", r)
			}
		})
	}
}

func TestSourceComparisonDetectsDroppedCashAndFillRecords(t *testing.T) {
	for _, kind := range []string{"fee", "fill"} {
		t.Run(kind, func(t *testing.T) {
			x, b, c, f := sourceFixture(t, nil)
			if kind == "fee" {
				x.Operations = append(x.Operations[:2], x.Operations[3:]...)
				x.Closing.Cash = "9549.725"
				b.Links = append(b.Links[:2], b.Links[3:]...)
			} else {
				x.Operations = x.Operations[1:]
				x.Closing.Cash = "9949.225"
				x.Closing.Positions["instrument-A"] = 1
				b.Links = b.Links[1:]
			}
			r, err := CheckSources(context.Background(), x, c, f, b)
			if err != nil {
				t.Fatal(err)
			}
			if r.SourceProjectionMatched {
				t.Fatal("unprojected source record was hidden")
			}
		})
	}
}

func TestSourceComparisonRefusesInferredCashSemanticsAndFeeParent(t *testing.T) {
	for _, kind := range []string{"net-payment", "quantity", "parent", "unsupported", "children", "duplicate-fill", "wrong-state"} {
		t.Run(kind, func(t *testing.T) {
			x, b, c, f := sourceFixture(t, func(c *broker.AccountEvidence) {
				editSourceOperations(t, c, func(page *pb.GetOperationsByCursorResponse) {
					switch kind {
					case "net-payment":
						page.Items[0].Payment.Nano = -500000000
					case "quantity":
						page.Items[0].QuantityDone = 9
					case "parent":
						page.Items[1].ParentOperationId = "source-sell"
					case "unsupported":
						page.Items[1].Type = pb.OperationType_OPERATION_TYPE_MARGIN_FEE
					case "children":
						page.Items[0].ChildOperations = []*pb.ChildOperationItem{{}}
					case "duplicate-fill":
						page.Items[0].TradesInfo.Trades[1].Num = "trade-1"
					case "wrong-state":
						page.Items[0].State = pb.OperationState_OPERATION_STATE_CANCELED
					}
				})
			})
			r, err := CheckSources(context.Background(), x, c, f, b)
			if err != nil {
				t.Fatal(err)
			}
			if r.SourceProjectionMatched {
				t.Fatal("unverified source semantics accepted")
			}
		})
	}
}

func TestSourceComparisonNativeHistoryIsReadRatherThanTrustingExportedLocalTotals(t *testing.T) {
	for _, kind := range []string{"fee", "notional", "quantity", "alias", "missing-journal", "unscoped", "estimated", "legacy", "adjustment", "precision"} {
		t.Run(kind, func(t *testing.T) {
			x, b, c, f := sourceFixture(t, nil)
			switch kind {
			case "fee":
				x.LocalOrders[0].Fee = "0.3"
			case "notional":
				x.LocalOrders[0].Notional = "999"
			case "quantity":
				x.LocalOrders[0].Quantity = 9
			case "alias":
				b.Instruments["SYNTH"] = "other"
			case "missing-journal":
				f = filepath.Join(t.TempDir(), "absent")
			case "unscoped":
				x.LocalOrders = x.LocalOrders[:1]
			case "estimated":
				raw, _ := os.ReadFile(f)
				raw = []byte(strings.ReplaceAll(string(raw), `"fee_source":"broker"`, `"fee_source":"estimated"`))
				if err := os.WriteFile(f, raw, 0600); err != nil {
					t.Fatal(err)
				}
			case "adjustment", "precision":
				raw, _ := os.ReadFile(f)
				var updated []byte
				for i, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
					var row filljournal.Record
					if json.Unmarshal([]byte(line), &row) != nil {
						t.Fatal("invalid fixture")
					}
					if kind == "adjustment" {
						if i == 0 {
							row.Fee = 1
							row.Order.CumulativeCommission = 1
						}
						if i == 1 {
							row.Fee = -.5
						}
					}
					if kind == "precision" && i == 1 {
						row.Order.CumulativeNotional = 1000.0000000000001
					}
					b, _ := json.Marshal(row)
					updated = append(updated, append(b, '\n')...)
				}
				if err := os.WriteFile(f, updated, 0600); err != nil {
					t.Fatal(err)
				}
			case "legacy":
				fh, err := os.OpenFile(f, os.O_APPEND|os.O_WRONLY, 0600)
				if err != nil {
					t.Fatal(err)
				}
				raw, _ := json.Marshal(filljournal.Record{Ticker: "SYNTH", Buy: true, Shares: 1, Price: 100, At: time.Now()})
				_, _ = fh.Write(append(raw, '\n'))
				_ = fh.Close()
			}
			r, err := CheckSources(context.Background(), x, c, f, b)
			if err != nil {
				t.Fatal(err)
			}
			if !r.SourceProjectionMatched || r.NativeProjectionMatched {
				t.Fatal("native discrepancy not separated from source projection", r)
			}
		})
	}
}

func TestSourceComparisonIsDeterministicAndDoesNotModifyInputs(t *testing.T) {
	x, b, c, f := sourceFixture(t, nil)
	beforeX, _ := json.Marshal(x)
	beforeB, _ := json.Marshal(b)
	beforeFile, _ := os.ReadFile(f)
	r, err := CheckSources(context.Background(), x, c, f, b)
	if err != nil {
		t.Fatal(err)
	}
	r2, err := CheckSources(context.Background(), x, c, f, b)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(r)
	a2, _ := json.Marshal(r2)
	afterX, _ := json.Marshal(x)
	afterB, _ := json.Marshal(b)
	afterFile, _ := os.ReadFile(f)
	if string(a) != string(a2) || string(beforeX) != string(afterX) || string(beforeB) != string(afterB) || string(beforeFile) != string(afterFile) {
		t.Fatal("read-only deterministic comparison changed input or result")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := CheckSources(ctx, x, c, f, b); err == nil {
		t.Fatal("cancelled work proceeded")
	}
}

func TestSourceComparisonCashFlowsDoNotBecomeTradingProfitOrInventedFees(t *testing.T) {
	x, b, c, f := sourceFixture(t, func(c *broker.AccountEvidence) {
		editSourceOperations(t, c, func(page *pb.GetOperationsByCursorResponse) {
			for _, op := range []struct {
				id    string
				kind  pb.OperationType
				units int64
				nano  int32
			}{{"deposit", pb.OperationType_OPERATION_TYPE_INPUT, 100, 0}, {"withdraw", pb.OperationType_OPERATION_TYPE_OUTPUT, -40, 0}, {"dividend", pb.OperationType_OPERATION_TYPE_DIVIDEND, 10, 0}, {"tax", pb.OperationType_OPERATION_TYPE_TAX, -1, -300000000}} {
				at := c.From.Add(30 * time.Minute)
				item := &pb.OperationItem{Id: op.id, BrokerAccountId: c.AccountID, Date: timestamppb.New(at), Type: op.kind, State: pb.OperationState_OPERATION_STATE_EXECUTED, Payment: &pb.MoneyValue{Currency: "rub", Units: op.units, Nano: op.nano}}
				if op.kind == pb.OperationType_OPERATION_TYPE_INPUT {
					item.Figi = "RUB000UTSTOM"
					item.TradesInfo = &pb.OperationItemTrades{Trades: []*pb.OperationItemTrade{{
						Num: op.id, Date: timestamppb.New(at), Price: &pb.MoneyValue{},
					}}}
				}
				page.Items = append(page.Items, item)
			}
		})
	})
	for _, op := range []struct{ id, kind, delta string }{{"deposit", "DEPOSIT", "100"}, {"withdraw", "WITHDRAWAL", "-40"}, {"dividend", "DIVIDEND", "10"}, {"tax", "TAX", "-1.3"}} {
		x.Operations = append(x.Operations, Operation{ID: op.id, At: x.Opening.At.Add(30 * time.Minute), Kind: op.kind, CashDelta: op.delta})
		b.Links = append(b.Links, SourceLink{ExportID: op.id, OperationID: op.id, DocumentSHA256: x.SourceSHA256[0]})
	}
	x.Closing.Cash = "9617.925"
	r, err := CheckSources(context.Background(), x, c, f, b)
	if err != nil || !r.SourceProjectionMatched || !r.NativeProjectionMatched || r.ObservedFills != 3 || r.Arithmetic.ExpectedCash != "9617.925000000" {
		t.Fatal("cash flow projection differs", r, err)
	}
	// Matching operation flows do not validate a shifted, invented opening.
	x.Opening.Cash = "11000"
	x.Closing.Cash = "10617.925"
	r, err = CheckSources(context.Background(), x, c, f, b)
	if err != nil || !r.SourceProjectionMatched || r.MayClearHolds || r.Status != "REQUIRES_RECONCILIATION" || r.ProjectionScope != "operation_records_only" || !strings.Contains(strings.Join(r.Blockers, " "), "historical_boundary_balances_missing") {
		t.Fatal("unobserved opening balance certified by matching cash deltas")
	}
}

func TestSourceComparisonCashOperationWithExecutionsIsUnresolved(t *testing.T) {
	x, b, c, f := sourceFixture(t, func(c *broker.AccountEvidence) {
		editSourceOperations(t, c, func(page *pb.GetOperationsByCursorResponse) {
			at := c.From.Add(30 * time.Minute)
			page.Items = append(page.Items, &pb.OperationItem{
				Id: "mixed-deposit", BrokerAccountId: c.AccountID, Date: timestamppb.New(at),
				Type: pb.OperationType_OPERATION_TYPE_INPUT, State: pb.OperationState_OPERATION_STATE_EXECUTED,
				Payment: &pb.MoneyValue{Currency: "rub", Units: 100}, Figi: "RUB000UTSTOM",
				TradesInfo: &pb.OperationItemTrades{Trades: []*pb.OperationItemTrade{{
					Num: "mixed-deposit", Date: timestamppb.New(at), Quantity: 1,
					Price: &pb.MoneyValue{Currency: "rub", Units: 100},
				}}},
			})
		})
	})
	x.Operations = append(x.Operations, Operation{
		ID: "deposit", At: x.Opening.At.Add(30 * time.Minute), Kind: "DEPOSIT", CashDelta: "100",
	})
	b.Links = append(b.Links, SourceLink{ExportID: "deposit", OperationID: "mixed-deposit", DocumentSHA256: x.SourceSHA256[0]})
	x.Closing.Cash = "9649.225"
	r, err := CheckSources(context.Background(), x, c, f, b)
	if err != nil || r.SourceProjectionMatched || r.MayClearHolds || r.ObservedFills != 4 ||
		!strings.Contains(strings.Join(r.Blockers, " "), "source_cash_nested_trades_unresolved:mixed-deposit") {
		t.Fatal("cash projection silently discarded reported execution details", r, err)
	}
}

func TestSourceComparisonPreservesNanorubleSourceAmountsExactly(t *testing.T) {
	x, b, c, f := sourceFixture(t, func(c *broker.AccountEvidence) {
		editSourceOperations(t, c, func(page *pb.GetOperationsByCursorResponse) {
			page.Items = append(page.Items, &pb.OperationItem{Id: "nano-deposit", BrokerAccountId: c.AccountID, Date: timestamppb.New(c.From.Add(30 * time.Minute)), Type: pb.OperationType_OPERATION_TYPE_INPUT, State: pb.OperationState_OPERATION_STATE_EXECUTED, Payment: &pb.MoneyValue{Currency: "rub", Nano: 1}})
		})
	})
	x.Operations = append(x.Operations, Operation{ID: "nano", At: x.Opening.At.Add(30 * time.Minute), Kind: "DEPOSIT", CashDelta: "0.000000001"})
	x.Closing.Cash = "9549.225000001"
	b.Links = append(b.Links, SourceLink{ExportID: "nano", OperationID: "nano-deposit", DocumentSHA256: x.SourceSHA256[0]})
	r, err := CheckSources(context.Background(), x, c, f, b)
	if err != nil || !r.SourceProjectionMatched || r.Arithmetic.ExpectedCash != "9549.225000001" {
		t.Fatal("nanoruble source amount rounded", r, err)
	}
	x.Operations[len(x.Operations)-1].CashDelta = "0.000000002"
	x.Closing.Cash = "9549.225000002"
	r, err = CheckSources(context.Background(), x, c, f, b)
	if err != nil || r.SourceProjectionMatched {
		t.Fatal("one nanoruble mismatch lost")
	}
}

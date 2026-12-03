package portfoliorelease

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"
	"tradertip/internal/broker"
	"tradertip/internal/reconciliation"
)

func evaluationBook(t *testing.T, figi, uid, requestID string, received time.Time, bid, ask int64) broker.EvidenceDocument {
	t.Helper()
	level := func(nanos int64) *pb.Order {
		return &pb.Order{Price: &pb.Quotation{Units: nanos / 1e9, Nano: int32(nanos % 1e9)}, Quantity: 100}
	}
	request, err := protojson.Marshal(&pb.GetOrderBookRequest{InstrumentId: &requestID, Depth: 1})
	if err != nil {
		t.Fatal(err)
	}
	response, err := protojson.Marshal(&pb.GetOrderBookResponse{Figi: figi, InstrumentUid: uid, Depth: 1,
		OrderbookTs: timestamppb.New(received.Add(-time.Second)),
		Bids:        []*pb.Order{level(bid)}, Asks: []*pb.Order{level(ask)}})
	if err != nil {
		t.Fatal(err)
	}
	return broker.EvidenceDocument{Kind: orderBookMethod, Request: request,
		Response: response, RequestedAt: received.Add(-time.Second), ReceivedAt: received}
}

func gzipTape(t *testing.T, raw []byte) []byte {
	t.Helper()
	var compressed bytes.Buffer
	writer := gzip.NewWriter(&compressed)
	if _, err := writer.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return compressed.Bytes()
}

func TestBuildPortfolioEvaluationWithCompressedMultiSessionTape(t *testing.T) {
	base := evaluationFixture()
	x := base.Ledger
	x.Operations, x.LocalOrders = nil, nil
	x.Opening.At = time.Date(2026, 1, 12, 10, 0, 0, 0, time.UTC)
	x.Closing.At = x.Opening.At.AddDate(0, 0, 12).Add(8 * time.Hour)
	x.Closing.Cash = "10420"
	tape := PortfolioMarketTape{Schema: PortfolioMarketTapeSchema}
	const observationsPerSession = 2520 // seven hours with one receipt every ten seconds
	for day := 0; day < 10; day++ {
		start := x.Opening.At.AddDate(0, 0, day+2*(day/5)).Add(time.Minute)
		for point := 0; point < observationsPerSession; point++ {
			received := start.Add(time.Duration(point) * 10 * time.Second)
			bid := int64(99_500_000_000 + point*2_000_000)
			tape.OrderBook = append(tape.OrderBook, evaluationBook(t, "A", "instrument-a", "A", received, bid, bid+250_000_000))
		}
		for _, op := range base.Ledger.Operations {
			isExit := op.OrderID == "2"
			op.ID = fmt.Sprintf("%d-%s", day, op.ID)
			op.OrderID = fmt.Sprintf("%d-%s", day, op.OrderID)
			op.At = start.Add(2 * time.Second)
			if isExit {
				op.At = op.At.Add((observationsPerSession - 1) * 10 * time.Second)
			}
			x.Operations = append(x.Operations, op)
		}
		for _, order := range base.Ledger.LocalOrders {
			order.OrderID = fmt.Sprintf("%d-%s", day, order.OrderID)
			x.LocalOrders = append(x.LocalOrders, order)
		}
	}
	ledger, err := json.Marshal(x)
	if err != nil {
		t.Fatal(err)
	}
	rawTape, err := json.Marshal(tape)
	if err != nil || len(rawTape) <= PortfolioEvaluationMaxBytes {
		t.Fatalf("fixture must exceed the existing input limit: %d, %v", len(rawTape), err)
	}
	if _, err := BuildPortfolioEvaluation(ledger, rawTape, base.DefinitionSHA256, base.DataSHA256); err == nil {
		t.Fatal("uncompressed market book exceeded the input limit")
	}
	compressed := gzipTape(t, rawTape)
	draft, err := BuildPortfolioEvaluation(ledger, compressed, base.DefinitionSHA256, base.DataSHA256)
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := expandMarketTape([]byte(draft.MarketTape))
	if err != nil || !bytes.Equal(replayed, rawTape) {
		t.Fatal("market evidence bytes changed in the compressed report", err)
	}
	report, err := json.Marshal(draft)
	if err != nil || len(report) >= PortfolioEvaluationMaxBytes {
		t.Fatalf("the complete file must fit the original report limit: %d, %v", len(report), err)
	}
	performance, err := MeasurePortfolioEvaluation(report)
	if err != nil || performance.NetPnL != 420 || performance.Commission != 30 || performance.Fills != 20 ||
		performance.MarketCoverage == nil || performance.MarketCoverage.BookObservations != len(tape.OrderBook) ||
		performance.MarketCoverage.StalePositionPrices != 0 || performance.MarketCoverage.UnpricedPositionSeconds != 0 {
		t.Fatalf("the report lost money, fees or original coverage: %+v, %v", performance, err)
	}
	derived := draft
	derived.RecomputeEquity = true
	conflicting, err := json.Marshal(derived)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := MeasurePortfolioEvaluation(conflicting); err == nil || !strings.Contains(err.Error(), "без готового ряда") {
		t.Fatal("conflicting explicit marks were accepted", err)
	}
	derived.Equity = nil
	compact, err := MarshalPortfolioEvaluation(derived)
	if err != nil {
		t.Fatal(err)
	}
	rebuilt, err := MeasurePortfolioEvaluation(compact)
	if err != nil || rebuilt.MarketCoverage == nil || *rebuilt.MarketCoverage != *performance.MarketCoverage {
		t.Fatalf("reconstructing valuations changed coverage: %+v, %v", rebuilt, err)
	}
	if !reflect.DeepEqual(rebuilt, performance) {
		t.Fatalf("reconstructing valuations changed performance: %+v vs %+v", rebuilt, performance)
	}
	review := PortfolioReview{DefinitionSHA256: draft.DefinitionSHA256, DataSHA256: draft.DataSHA256,
		MarketTapeSHA256: performance.MarketTapeSHA256, EvaluationStart: performance.From, EvaluationEnd: performance.Until,
		InitialEquity: performance.InitialEquity, FinalEquity: performance.FinalEquity, Costs: performance.TradingCosts,
		MaxDrawdown: performance.MaxDrawdown}
	if _, err := draft.verify(review, x.Account); err != nil {
		t.Fatal("financial admission could not verify the compressed evidence", err)
	}
	t.Logf("sessions=10 quotes=%d raw-tape=%d compressed-input=%d full-report=%d net=%.2f worst-day=%s worst-month=%s",
		len(tape.OrderBook), len(rawTape), len(compressed), len(report), performance.NetPnL,
		performance.WorstDay.Period, performance.WorstMonth.Period)
}

func TestCompressedPortfolioTapeRejectsCorruptionAndExtraStreams(t *testing.T) {
	data := gzipTape(t, []byte(`{"schema":"tradertip-sandbox-portfolio-market-tape-v1","orderBook":[]}`))
	corrupt := slices.Clone(data)
	corrupt[len(corrupt)-8] ^= 1
	for _, invalid := range [][]byte{data[:len(data)-1], corrupt, append(slices.Clone(data), data...), append(slices.Clone(data), 0)} {
		stored := compressedMarketTapePrefix + base64.StdEncoding.EncodeToString(invalid)
		if _, err := expandMarketTape([]byte(stored)); err == nil {
			t.Fatal("invalid gzip payload was accepted")
		}
	}
}

func TestBuildPortfolioEvaluationFollowsReceiptAndRemainingShares(t *testing.T) {
	base := evaluationFixture()
	start := base.Ledger.Opening.At
	buy := base.Ledger.Operations[0].At
	sell := base.Ledger.Operations[2].At
	reduced := start.Add(2 * time.Hour)
	low := start.Add(time.Hour)
	const uid = "instrument-a"
	book := func(received time.Time, bid, ask int64) broker.EvidenceDocument {
		t.Helper()
		return evaluationBook(t, "A", uid, "A", received, bid, ask)
	}
	tape := PortfolioMarketTape{Schema: PortfolioMarketTapeSchema, OrderBook: []broker.EvidenceDocument{
		book(buy.Add(-time.Second), 99_500_000_000, 99_750_000_000),
		book(low, 90_000_000_000, 90_250_000_000),
		book(reduced.Add(-time.Second), 92_250_000_000, 92_500_000_000),
		book(sell.Add(-time.Second), 104_750_000_000, 105_000_000_000),
	}}
	x := base.Ledger
	partial := x.Operations[2]
	partial.ID, partial.At, partial.Quantity, partial.Price, partial.CashDelta = "partial", reduced, 4, "92", "368"
	x.Operations[2].Quantity, x.Operations[2].CashDelta = 6, "627"
	x.Operations = append(x.Operations, partial)
	x.LocalOrders[1].Notional = "995"
	x.Closing.Cash = "9992"
	build := func(x reconciliation.Export, tape PortfolioMarketTape) (PortfolioEvaluation, error) {
		t.Helper()
		ledgerJSON, err := json.Marshal(x)
		if err != nil {
			t.Fatal(err)
		}
		tapeJSON, err := json.Marshal(tape)
		if err != nil {
			t.Fatal(err)
		}
		return BuildPortfolioEvaluation(ledgerJSON, tapeJSON, base.DefinitionSHA256, base.DataSHA256)
	}
	draft, err := build(x, tape)
	if err != nil {
		t.Fatal(err)
	}
	point := map[time.Time]PortfolioEquityMark{}
	for _, mark := range draft.Equity {
		point[mark.At] = mark
	}
	if got := point[reduced.UTC()]; got.Equity != 9920.5 || got.Prices["A"].Price != "92.250000000" {
		t.Fatalf("partial sale failed to value remaining shares by last bid: %+v", got)
	}
	if got := point[buy.UTC()]; got.Equity != 9994 || !draft.FillReferences["b"].At.Equal(buy.Add(-2*time.Second)) {
		t.Fatalf("purchase valuation omitted its fee or used the wrong receipt: %+v", got)
	}
	if point[low.UTC()].Equity != 9899 {
		t.Fatal("in-holding price observation was skipped")
	}
	performance, err := draft.measure(x.Account)
	if err != nil || performance.Fills != 3 || performance.NetPnL != -8 || performance.Commission != 3 ||
		math.Abs(performance.MaxDrawdown-.0101) > 1e-12 {
		t.Fatalf("draft did not pass existing measurement: %+v, %v", performance, err)
	}
	if performance.MarketCoverage.StalePositionPrices != 0 || performance.MarketCoverage.UnpricedPositionSeconds <= 0 {
		t.Fatalf("fresh sampled marks concealed a gap while holding shares: %+v", performance.MarketCoverage)
	}
	t.Run("ledger uses broker UID", func(t *testing.T) {
		figiLedger := x
		x := figiLedger
		x.Operations = slices.Clone(x.Operations)
		x.LocalOrders = slices.Clone(x.LocalOrders)
		for i := range x.Operations {
			if x.Operations[i].Instrument != "" {
				x.Operations[i].Instrument = uid
			}
		}
		for i := range x.LocalOrders {
			x.LocalOrders[i].Instrument = uid
		}
		uidDraft, err := build(x, tape)
		if err != nil {
			t.Fatal(err)
		}
		measured, err := uidDraft.measure(x.Account)
		if err != nil || measured.NetPnL != performance.NetPnL || measured.MaxDrawdown != performance.MaxDrawdown ||
			*measured.MarketCoverage != *performance.MarketCoverage || uidDraft.FillReferences["b"].Instrument != uid {
			t.Fatalf("UID ledger changed cash, coverage or receipt identity: %+v %v", measured, err)
		}
		t.Run("requires the dip mark under UID", func(t *testing.T) {
			withoutDip := uidDraft
			withoutDip.Equity = slices.DeleteFunc(slices.Clone(uidDraft.Equity), func(mark PortfolioEquityMark) bool {
				return mark.At.Equal(low)
			})
			if _, err := withoutDip.measure(x.Account); err == nil || !strings.Contains(err.Error(), "пропущен стакан") {
				t.Fatal("UID ledger hid a received quote while holding shares", err)
			}
		})
		t.Run("does not infer UID from a later response", func(t *testing.T) {
			incomplete := tape
			incomplete.OrderBook = slices.Clone(tape.OrderBook)
			incomplete.OrderBook[0] = evaluationBook(t, "A", "", "A", buy.Add(-time.Second), 99_500_000_000, 99_750_000_000)
			if _, err := build(x, incomplete); err == nil || !strings.Contains(err.Error(), "стакана до сделки") {
				t.Fatal("builder assigned an earlier quote using a later UID", err)
			}
		})
		t.Run("rejects double identity within one ledger", func(t *testing.T) {
			mixed := figiLedger
			mixed.Operations = slices.Clone(mixed.Operations)
			mixed.LocalOrders = slices.Clone(mixed.LocalOrders)
			for _, op := range x.Operations {
				op.ID += "-uid"
				op.OrderID += "-uid"
				mixed.Operations = append(mixed.Operations, op)
			}
			for _, order := range x.LocalOrders {
				order.OrderID += "-uid"
				mixed.LocalOrders = append(mixed.LocalOrders, order)
			}
			mixed.Closing.Cash = "9984"
			if _, err := build(mixed, tape); err == nil || !strings.Contains(err.Error(), "и по FIGI, и по UID") {
				t.Fatal("one instrument was treated as two independent holdings", err)
			}
		})
	})
	tape.OrderBook[0] = book(buy.Add(time.Second), 99_500_000_000, 99_750_000_000)
	if _, err := build(x, tape); err == nil || !strings.Contains(err.Error(), "стакана до сделки") {
		t.Fatal("builder accepted a quote received after the purchase", err)
	}
}

func TestMarketTapeIdentifierConflicts(t *testing.T) {
	from := time.Date(2026, 1, 12, 10, 0, 0, 0, time.UTC)
	received := from.Add(2 * time.Second)
	for _, tc := range []struct {
		name, figi, uid, request, want string
	}{
		{"request uses exact UID", "B", "instrument-b", "instrument-b", ""},
		{"response has another identity", "B", "instrument-b", "instrument-else", "не связан с инструментом"},
		{"UID changes for FIGI", "A", "instrument-b", "A", "расходятся связи FIGI и UID"},
		{"one UID points to two FIGIs", "B", "instrument-a", "B", "расходятся связи FIGI и UID"},
		{"UID shadows another FIGI", "instrument-a", "", "instrument-a", "одним идентификатором"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tape := PortfolioMarketTape{Schema: PortfolioMarketTapeSchema, OrderBook: []broker.EvidenceDocument{
				evaluationBook(t, "A", "instrument-a", "A", received, 99_500_000_000, 99_750_000_000),
				evaluationBook(t, tc.figi, tc.uid, tc.request, received.Add(time.Second), 99_500_000_000, 99_750_000_000),
			}}
			raw, err := json.Marshal(tape)
			if err != nil {
				t.Fatal(err)
			}
			_, index, err := decodeMarketBooks(raw, from, from.Add(time.Minute))
			if tc.want == "" {
				if book, ok := index.latest(tc.uid, received.Add(time.Second)); err != nil || !ok || book.figi != tc.figi {
					t.Fatalf("request by UID lost the bound FIGI: %+v %v", book, err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected rejection with %q, got %v", tc.want, err)
			}
		})
	}
}

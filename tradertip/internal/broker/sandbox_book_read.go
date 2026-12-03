package broker

import (
	"context"
	"fmt"
	"math"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/protobuf/encoding/protojson"
)

const OrderBookEvidenceMethod = "/tinkoff.public.invest.api.contract.v1.MarketDataService/GetOrderBook"

type SandboxBookRead struct {
	Ticker      string           `json:"ticker"`
	Lot         int              `json:"lot"`
	TickNanoRub int64            `json:"tickNanoRub"`
	Document    EvidenceDocument `json:"document"`
}

// VerifiedQuote reconstructs a depth-one quote using only the original receipt.
// Callers still bind receipt times and instrument metadata to their own decision.
func (r SandboxBookRead) VerifiedQuote() (Quote, error) {
	d := r.Document
	if r.TickNanoRub < 1 ||
		d.Kind != OrderBookEvidenceMethod || d.RequestedAt.IsZero() || d.ReceivedAt.Before(d.RequestedAt) {
		return Quote{}, fmt.Errorf("invalid depth-one receipt")
	}
	var request pb.GetOrderBookRequest
	var response pb.GetOrderBookResponse
	if protojson.Unmarshal(d.Request, &request) != nil || protojson.Unmarshal(d.Response, &response) != nil ||
		request.GetInstrumentId() == "" || response.GetFigi() != request.GetInstrumentId() ||
		response.GetInstrumentUid() == "" || request.GetDepth() != 1 || response.GetDepth() != 1 ||
		len(response.Bids) != 1 || len(response.Asks) != 1 ||
		response.OrderbookTs == nil || response.OrderbookTs.CheckValid() != nil {
		return Quote{}, fmt.Errorf("invalid depth-one book")
	}
	at := response.OrderbookTs.AsTime()
	bid, ask := response.Bids[0], response.Asks[0]
	onTick := func(v *pb.Quotation) bool {
		return healthQuotation(v) && v.Units <= (math.MaxInt64-int64(v.Nano))/1_000_000_000 &&
			(v.Units*1_000_000_000+int64(v.Nano))%r.TickNanoRub == 0
	}
	if !onTick(bid.GetPrice()) || !onTick(ask.GetPrice()) {
		return Quote{}, fmt.Errorf("book price is outside the tick grid")
	}
	q := Quote{At: at, Bid: quotationToFloat(bid.GetPrice()), Ask: quotationToFloat(ask.GetPrice())}
	q.Book = &TopOfBook{Ticker: r.Ticker, FIGI: response.GetFigi(), InstrumentUID: response.GetInstrumentUid(),
		LotSize: r.Lot, Depth: 1, BidLevels: 1, AskLevels: 1, BidLots: bid.GetQuantity(), AskLots: ask.GetQuantity(),
		RequestedAt: d.RequestedAt, ReceivedAt: d.ReceivedAt}
	if issue := q.TopOfBookIssue(r.Ticker, d.ReceivedAt); issue != "" {
		return Quote{}, fmt.Errorf("depth-one quote: %s", issue)
	}
	return q, nil
}

// Preserve the original request and response even when the market sends an
// empty book. The research verifier decides whether a receipt supplies a price.
func (t *Tinkoff) SandboxBookContext(ctx context.Context, ticker string) (SandboxBookRead, error) {
	if t == nil || !t.sandbox || t.accID == "" {
		return SandboxBookRead{}, ErrNoLiveQuote
	}
	info, err := t.instrumentInfoContext(ctx, ticker, false, false)
	if err != nil {
		return SandboxBookRead{}, err
	}
	tick := math.Round(info.MinStep * 1e9)
	if info.Lot <= 0 || !finite(tick) || tick < 1 || tick >= float64(math.MaxInt64) {
		return SandboxBookRead{}, ErrNoLiveQuote
	}
	read, err := t.readDepthOneBook(ctx, info.Figi, true)
	if err != nil {
		return SandboxBookRead{}, err
	}
	request, err := protojson.Marshal(read.request)
	if err != nil {
		return SandboxBookRead{}, err
	}
	response, err := protojson.Marshal(read.response)
	if err != nil {
		return SandboxBookRead{}, err
	}
	return SandboxBookRead{Ticker: ticker, Lot: info.Lot, TickNanoRub: int64(tick),
		Document: EvidenceDocument{Kind: OrderBookEvidenceMethod, RequestedAt: read.requested.UTC(),
			ReceivedAt: read.received.UTC(), Request: request, Response: response}}, nil
}

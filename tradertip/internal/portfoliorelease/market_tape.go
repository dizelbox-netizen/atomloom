package portfoliorelease

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"fmt"
	"io"
	"math/big"
	"sort"
	"strings"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/protobuf/encoding/protojson"
	"tradertip/internal/broker"
	"tradertip/internal/reconciliation"
	"tradertip/internal/release"
	"tradertip/internal/strictjson"
)

const PortfolioMarketTapeSchema = "tradertip-sandbox-portfolio-market-tape-v1"
const orderBookMethod = broker.OrderBookEvidenceMethod
const compressedMarketTapePrefix = "gzip-base64:"
const maxExpandedMarketTapeBytes = 64 << 20

// PortfolioMarketTape contains the original depth-one observations in receipt
// order. The ledger can identify an instrument by its FIGI or its broker UID.
type PortfolioMarketTape struct {
	Schema    string                    `json:"schema"`
	OrderBook []broker.EvidenceDocument `json:"orderBook"`
}

type PortfolioMarketCoverage struct {
	BookObservations           int     `json:"bookObservations"`
	PositionPrices             int     `json:"positionPrices"`
	StalePositionPrices        int     `json:"stalePositionPrices"`
	MaxPositionPriceAgeSeconds float64 `json:"maxPositionPriceAgeSeconds"`
	MaxHeldBookGapSeconds      float64 `json:"maxHeldBookGapSeconds"`
	UnpricedPositionSeconds    float64 `json:"unpricedPositionSeconds"`
}

type marketBook struct {
	figi, uid    string
	at, received time.Time
	bid, ask     *big.Rat
}

type marketBookIndex struct {
	byFIGI    map[string][]marketBook
	figiByUID map[string]string
}

func (index marketBookIndex) figi(instrument string) string {
	if figi := index.figiByUID[instrument]; figi != "" {
		return figi
	}
	return instrument
}

func (index marketBookIndex) latest(instrument string, at time.Time) (marketBook, bool) {
	series := index.byFIGI[index.figi(instrument)]
	n := sort.Search(len(series), func(i int) bool { return series[i].received.After(at) })
	if n == 0 {
		return marketBook{}, false
	}
	book := series[n-1]
	return book, instrument == book.figi || instrument == book.uid
}

func portfolioMarketTapeID(tape string) string {
	return release.Hash([]byte(tape))
}

// The signed market tape hash still covers the exact stored string. Gzip
// changes its representation while keeping every original request and reply.
func expandMarketTape(raw []byte) ([]byte, error) {
	if len(raw) == 0 || len(raw) > PortfolioEvaluationMaxBytes {
		return nil, fmt.Errorf("архив стакана превышает допустимый размер или пуст")
	}
	encoded, compressed := bytes.CutPrefix(raw, []byte(compressedMarketTapePrefix))
	if !compressed {
		return raw, nil
	}
	data, err := base64.StdEncoding.Strict().DecodeString(string(encoded))
	if err != nil || base64.StdEncoding.EncodeToString(data) != string(encoded) {
		return nil, fmt.Errorf("некорректная запись сжатого архива стакана")
	}
	source := bytes.NewReader(data)
	reader, err := gzip.NewReader(source)
	if err != nil {
		return nil, fmt.Errorf("не удалось открыть gzip-архив стакана: %w", err)
	}
	defer reader.Close()
	reader.Multistream(false)
	decoded, err := io.ReadAll(io.LimitReader(reader, maxExpandedMarketTapeBytes+1))
	if err != nil {
		return nil, fmt.Errorf("повреждён gzip-архив стакана: %w", err)
	}
	if len(decoded) > maxExpandedMarketTapeBytes || source.Len() != 0 {
		return nil, fmt.Errorf("gzip-архив стакана превышает допустимый размер или содержит лишние данные")
	}
	return decoded, nil
}

func bookPrice(q *pb.Quotation) *big.Rat {
	if q == nil || q.Units < 0 || q.Units > 1<<53-1 || q.Nano < 0 || q.Nano >= 1e9 || q.Units == 0 && q.Nano == 0 {
		return nil
	}
	return new(big.Rat).Add(big.NewRat(q.Units, 1), big.NewRat(int64(q.Nano), 1e9))
}

func readMarketBook(doc broker.EvidenceDocument, from, until time.Time) (marketBook, error) {
	var req pb.GetOrderBookRequest
	var reply pb.GetOrderBookResponse
	if doc.Kind != orderBookMethod || doc.RequestedAt.Before(from) || doc.ReceivedAt.Before(doc.RequestedAt) || !doc.ReceivedAt.Before(until) ||
		strictjson.Check(doc.Request) != nil || strictjson.Check(doc.Response) != nil ||
		protojson.Unmarshal(doc.Request, &req) != nil || protojson.Unmarshal(doc.Response, &reply) != nil ||
		req.GetInstrumentId() == "" || reply.Figi == "" || strings.TrimSpace(reply.Figi) != reply.Figi ||
		strings.TrimSpace(reply.InstrumentUid) != reply.InstrumentUid ||
		req.GetInstrumentId() != reply.Figi && req.GetInstrumentId() != reply.InstrumentUid || req.GetFigi() != "" && req.GetFigi() != reply.Figi ||
		req.Depth != 1 || reply.Depth != 1 || len(reply.Bids) != 1 || len(reply.Asks) != 1 ||
		reply.OrderbookTs == nil || reply.OrderbookTs.CheckValid() != nil {
		return marketBook{}, fmt.Errorf("ответ стакана не связан с инструментом, запросом или периодом проверки")
	}
	at := reply.OrderbookTs.AsTime()
	bid, ask := bookPrice(reply.Bids[0].GetPrice()), bookPrice(reply.Asks[0].GetPrice())
	if at.After(doc.ReceivedAt) || doc.ReceivedAt.Sub(at) > broker.TopOfBookBenchmarkMaxAge || bid == nil || ask == nil ||
		ask.Cmp(bid) <= 0 || reply.Bids[0].GetQuantity() <= 0 || reply.Asks[0].GetQuantity() <= 0 {
		return marketBook{}, fmt.Errorf("в сохранённом стакане нет свежей двусторонней цены")
	}
	return marketBook{figi: reply.Figi, uid: reply.InstrumentUid, at: at, received: doc.ReceivedAt.UTC(), bid: bid, ask: ask}, nil
}

func decodeMarketBooks(raw []byte, from, until time.Time) ([]marketBook, marketBookIndex, error) {
	data, err := expandMarketTape(raw)
	if err != nil {
		return nil, marketBookIndex{}, err
	}
	var tape PortfolioMarketTape
	if decodePortfolio(data, &tape) != nil ||
		tape.Schema != PortfolioMarketTapeSchema || len(tape.OrderBook) == 0 || len(tape.OrderBook) > 200000 {
		return nil, marketBookIndex{}, fmt.Errorf("нужен архив исходных запросов и ответов стакана")
	}
	books := make([]marketBook, 0, len(tape.OrderBook))
	index := marketBookIndex{byFIGI: make(map[string][]marketBook), figiByUID: make(map[string]string)}
	uidByFIGI := make(map[string]string)
	for i, doc := range tape.OrderBook {
		book, err := readMarketBook(doc, from, until)
		if err != nil {
			return nil, marketBookIndex{}, fmt.Errorf("ответ стакана %d: %w", i+1, err)
		}
		if book.uid != "" {
			figi, uid := index.figiByUID[book.uid], uidByFIGI[book.figi]
			if figi != "" && figi != book.figi || uid != "" && uid != book.uid {
				return nil, marketBookIndex{}, fmt.Errorf("в ответах стакана расходятся связи FIGI и UID")
			}
			index.figiByUID[book.uid], uidByFIGI[book.figi] = book.figi, book.uid
		}
		previous := index.byFIGI[book.figi]
		if n := len(previous); i > 0 && book.received.Before(books[i-1].received) ||
			n > 0 && (!book.received.After(previous[n-1].received) || book.at.Before(previous[n-1].at)) {
			return nil, marketBookIndex{}, fmt.Errorf("ответы стакана повторены или записаны не по порядку")
		}
		books = append(books, book)
		index.byFIGI[book.figi] = append(previous, book)
	}
	for uid, figi := range index.figiByUID {
		if uid != figi && len(index.byFIGI[uid]) != 0 {
			return nil, marketBookIndex{}, fmt.Errorf("UID и FIGI обозначают разные инструменты одним идентификатором")
		}
	}
	return books, index, nil
}

func (e PortfolioEvaluation) verifyMarketTape(coverage *PortfolioMarketCoverage) error {
	books, byInstrument, err := decodeMarketBooks([]byte(e.MarketTape), e.Ledger.Opening.At, e.Ledger.Closing.At)
	if err != nil {
		return err
	}
	coverage.BookObservations = len(books)
	marks := make(map[time.Time]bool, len(e.Equity))
	for _, mark := range e.Equity {
		marks[mark.At.UTC()] = true
		for instrument, price := range mark.Prices {
			book, ok := byInstrument.latest(instrument, mark.At)
			value, decimal := new(big.Rat).SetString(price.Price)
			if !ok || !decimal || !book.at.Equal(price.At) || value.Cmp(book.bid) != 0 {
				return fmt.Errorf("цена позиции %s на %s не совпадает с последним полученным bid", instrument, mark.At.Format(time.RFC3339Nano))
			}
			age := mark.At.Sub(book.at)
			coverage.PositionPrices++
			coverage.MaxPositionPriceAgeSeconds = max(coverage.MaxPositionPriceAgeSeconds, age.Seconds())
			if age > broker.TopOfBookBenchmarkMaxAge {
				coverage.StalePositionPrices++
			}
		}
	}
	ledgerIDs := make(map[string]string)
	for _, op := range e.Ledger.Operations {
		if op.Kind != "BUY" && op.Kind != "SELL" {
			continue
		}
		figi := byInstrument.figi(op.Instrument)
		if previous := ledgerIDs[figi]; previous != "" && previous != op.Instrument {
			return fmt.Errorf("один инструмент указан в журнале и по FIGI, и по UID")
		}
		ledgerIDs[figi] = op.Instrument
		book, ok := byInstrument.latest(op.Instrument, op.At)
		ref, supplied := e.FillReferences[op.ID]
		if !ok || !supplied || !book.at.Equal(ref.At) || op.At.Sub(book.at) > broker.TopOfBookBenchmarkMaxAge {
			return fmt.Errorf("для исполнения %s нет последнего свежего стакана до сделки", op.ID)
		}
		bid, _ := book.bid.Float64()
		ask, _ := book.ask.Float64()
		if ref.Bid != bid || ref.Ask != ask {
			return fmt.Errorf("bid и ask исполнения %s расходятся с сохранённым ответом", op.ID)
		}
	}
	held, err := checkHeldMarketMarks(books, byInstrument, e.Ledger.Operations, marks)
	coverage.MaxHeldBookGapSeconds = held.longestGap.Seconds()
	coverage.UnpricedPositionSeconds = held.unpricedSeconds
	return err
}

type heldMarketCoverage struct {
	longestGap      time.Duration
	unpricedSeconds float64
}

// The accounting verifier has already reconciled the cash and share changes.
// Include each observed move while a position exists, with the same operation
// ordering and timestamp convention used by CheckWithValuations. Time without
// a fresh book is counted per open instrument, even between equity marks.
func checkHeldMarketMarks(books []marketBook, index marketBookIndex, operations []reconciliation.Operation, marks map[time.Time]bool) (heldMarketCoverage, error) {
	ops := append([]reconciliation.Operation(nil), operations...)
	sort.SliceStable(ops, func(i, j int) bool { return ops[i].At.Before(ops[j].At) })
	type holding struct {
		shares   int64
		since    time.Time // opening fill or last received book for this position
		freshTil time.Time
	}
	freshUntil := make(map[string]time.Time)
	held := make(map[string]holding)
	var coverage heldMarketCoverage
	record := func(position holding, until time.Time) {
		coverage.longestGap = max(coverage.longestGap, until.Sub(position.since))
		staleFrom := position.freshTil
		if staleFrom.Before(position.since) {
			staleFrom = position.since
		}
		if until.After(staleFrom) {
			coverage.unpricedSeconds += until.Sub(staleFrom).Seconds()
		}
	}
	apply := func(op reconciliation.Operation) {
		figi := index.figi(op.Instrument)
		switch op.Kind {
		case "BUY":
			position := held[figi]
			if position.shares == 0 {
				position.since = op.At
				position.freshTil = freshUntil[figi]
			}
			position.shares += op.Quantity
			held[figi] = position
		case "SELL":
			position := held[figi]
			position.shares -= op.Quantity
			if position.shares > 0 {
				held[figi] = position
				return
			}
			record(position, op.At)
			delete(held, figi)
		}
	}
	next := 0
	for _, book := range books {
		for next < len(ops) && !ops[next].At.After(book.received) {
			apply(ops[next])
			next++
		}
		freshUntil[book.figi] = book.at.Add(broker.TopOfBookBenchmarkMaxAge)
		position, open := held[book.figi]
		if !open {
			continue
		}
		if !marks[book.received] {
			return heldMarketCoverage{}, fmt.Errorf("в ряду капитала пропущен стакан открытой позиции %s на %s", book.figi, book.received.Format(time.RFC3339Nano))
		}
		record(position, book.received)
		position.since = book.received
		position.freshTil = freshUntil[book.figi]
		held[book.figi] = position
	}
	for _, op := range ops[next:] {
		apply(op)
	}
	return coverage, nil
}

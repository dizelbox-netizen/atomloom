package broker

// A bounded observation, not trading admission. This uses the evidence client's
// connection and existing account/order/pretrade decoders, with no disk cache,
// account administration or order transport exposed to the caller.
import (
	"context"
	"fmt"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const SandboxHealthMaxInstruments = 3

type SandboxInstrumentHealth struct {
	Ticker        string     `json:"ticker"`
	FIGI          string     `json:"figi"`
	Lot           int        `json:"lot"`
	Tick          float64    `json:"tick"`
	QuoteAt       time.Time  `json:"quoteAt"`
	Bid           float64    `json:"bid"`
	Ask           float64    `json:"ask"`
	BidLots       int64      `json:"bidLots"`
	AskLots       int64      `json:"askLots"`
	TradingStatus string     `json:"tradingStatus"`
	Book          *TopOfBook `json:"book,omitempty"`
}

type SandboxHealth struct {
	Schema              string                    `json:"schema"`
	Environment         string                    `json:"environment"`
	AccountID           string                    `json:"accountId"`
	StartedAt           time.Time                 `json:"startedAt"`
	FinishedAt          time.Time                 `json:"finishedAt"`
	ChecksPassed        bool                      `json:"checksPassed"`
	Failure             string                    `json:"failure,omitempty"`
	Decision            string                    `json:"decision"`
	ReadOnly            bool                      `json:"readOnly"`
	AtomicSnapshot      bool                      `json:"atomicSnapshot"`
	ExecutionAuthorized bool                      `json:"executionAuthorized"`
	LiveApproved        bool                      `json:"liveApproved"`
	Account             *AccountSnapshot          `json:"account,omitempty"`
	WorkingOrders       []Order                   `json:"workingOrders"`
	Instruments         []SandboxInstrumentHealth `json:"instruments"`
	HoldingsMetadata    []SandboxInstrumentHealth `json:"holdingsMetadata,omitempty"`
	Documents           []EvidenceDocument        `json:"documents"`
}

// Production is rejected before constructing the SDK, dialing or selecting an
// account. An explicit pre-existing account is still required by the client.
func NewSandboxEvidenceClient(ctx context.Context, cfg EvidenceConfig) (*EvidenceClient, error) {
	if cfg.Endpoint != "" && cfg.Endpoint != EndpointSandbox {
		return nil, fmt.Errorf("sandbox evidence requires the official sandbox endpoint")
	}
	cfg.Endpoint = EndpointSandbox
	return NewEvidenceClient(ctx, cfg)
}

func validHealthTicker(s string) bool {
	if len(s) == 0 || len(s) > 16 {
		return false
	}
	for _, c := range s {
		if (c < 'A' || c > 'Z') && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}

// ValidateSandboxHealthRefs can be used before connecting. This is a deliberately
// small diagnostic universe, not a new selection rule for trading strategies.
func ValidateSandboxHealthRefs(refs []Ref) error {
	if len(refs) == 0 || len(refs) > SandboxHealthMaxInstruments {
		return fmt.Errorf("sandbox health requires one to three explicit instruments")
	}
	seen, aliases := map[string]bool{}, map[string]bool{}
	for _, r := range refs {
		if !validHealthTicker(r.Ticker) || !validHealthTicker(r.Tinkoff) || seen[r.Ticker] || aliases[r.Tinkoff] {
			return fmt.Errorf("sandbox health instruments are invalid or duplicated")
		}
		seen[r.Ticker], aliases[r.Tinkoff] = true, true
	}
	return nil
}

// ValidateSandboxHealthSelection keeps the quote probe at three instruments.
// Up to three explicitly named additional holdings may be resolved for the
// account-wide reconciliation only. Unknown holdings are still rejected.
func ValidateSandboxHealthSelection(quotes, holdings []Ref) error {
	if err := ValidateSandboxHealthRefs(quotes); err != nil {
		return err
	}
	if len(holdings) > 0 {
		if err := ValidateSandboxHealthRefs(holdings); err != nil {
			return err
		}
	}
	seen, aliases := map[string]bool{}, map[string]bool{}
	for _, group := range [][]Ref{quotes, holdings} {
		for _, r := range group {
			if seen[r.Ticker] || aliases[r.Tinkoff] {
				return fmt.Errorf("sandbox quote and holdings selections overlap")
			}
			seen[r.Ticker], aliases[r.Tinkoff] = true, true
		}
	}
	return nil
}

// An exact transport allowlist is also applied under the generated GET clients.
// Even an accidental future call to a write method cannot reach the connection.
type sandboxHealthConnection struct {
	conn               grpc.ClientConnInterface
	documents          []EvidenceDocument
	calls              int
	bytes              int
	extraMetadataReads int
}

func healthReadMethod(method string) bool {
	const prefix = "/tinkoff.public.invest.api.contract.v1."
	switch method {
	case prefix + "SandboxService/GetSandboxAccounts",
		prefix + "SandboxService/GetSandboxPortfolio",
		prefix + "SandboxService/GetSandboxPositions",
		prefix + "SandboxService/GetSandboxOrders",
		prefix + "InstrumentsService/ShareBy",
		prefix + "MarketDataService/GetOrderBook",
		prefix + "MarketDataService/GetTradingStatus":
		return true
	}
	return false
}

func (c *sandboxHealthConnection) Invoke(ctx context.Context, method string, request, reply any, options ...grpc.CallOption) error {
	if !healthReadMethod(method) || c.extraMetadataReads < 0 || c.extraMetadataReads > SandboxHealthMaxInstruments || c.calls >= 13+c.extraMetadataReads {
		return fmt.Errorf("sandbox health RPC denied or read budget exhausted")
	}
	req, reqOK := request.(proto.Message)
	resp, respOK := reply.(proto.Message)
	if !reqOK || !respOK || ctx == nil {
		return fmt.Errorf("sandbox health read unavailable")
	}
	c.calls++
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	at := time.Now().UTC()
	options = append(options, grpc.MaxCallRecvMsgSize(8<<20))
	if err := c.conn.Invoke(ctx, method, request, reply, options...); err != nil || ctx.Err() != nil {
		return fmt.Errorf("sandbox health read failed")
	}
	if !resp.ProtoReflect().IsValid() || proto.Size(resp) > 8<<20 {
		return fmt.Errorf("sandbox health response invalid or oversized")
	}
	raw, err := protojson.Marshal(resp)
	if err != nil || len(raw) > 8<<20 || c.bytes+len(raw) > 16<<20 {
		return fmt.Errorf("sandbox health capture budget exhausted")
	}
	input, err := protojson.Marshal(req)
	if err != nil {
		return fmt.Errorf("sandbox health request encoding failed")
	}
	c.bytes += len(raw)
	c.documents = append(c.documents, EvidenceDocument{Kind: method, RequestedAt: at,
		ReceivedAt: time.Now().UTC(), Request: input, Response: raw})
	return nil
}

func (*sandboxHealthConnection) NewStream(context.Context, *grpc.StreamDesc, string, ...grpc.CallOption) (grpc.ClientStream, error) {
	return nil, fmt.Errorf("sandbox health streams denied")
}

func healthQuotation(q *pb.Quotation) bool {
	return q != nil && q.Units >= 0 && q.Units <= 1<<53-1 && q.Nano >= 0 && q.Nano < 1e9 && quotationToFloat(q) > 0
}

// On any failed or ambiguous observation the partial GET evidence is retained.
// A pass only means the listed observations met existing technical checks at
// retrieval. It never verifies risk limits, strategy edge, atomicity or fills.
func (c *EvidenceClient) ReadSandboxHealth(parent context.Context, refs []Ref) (result SandboxHealth, err error) {
	return c.ReadSandboxHealthWithHoldings(parent, refs, nil)
}

// ReadSandboxHealthWithHoldings resolves extra predeclared held instruments
// without fetching their quotes, permitting complete account reconciliation
// while retaining a small independent quote/session observation budget.
func (c *EvidenceClient) ReadSandboxHealthWithHoldings(parent context.Context, refs, holdings []Ref) (result SandboxHealth, err error) {
	result = SandboxHealth{Schema: "sandbox-health-v1", Environment: "SANDBOX", ReadOnly: true,
		Decision: "NO_TRADE", StartedAt: time.Now().UTC(), WorkingOrders: []Order{},
		Instruments: []SandboxInstrumentHealth{}, Documents: []EvidenceDocument{}}
	defer func() { result.FinishedAt = time.Now().UTC() }()
	fail := func(code string) (SandboxHealth, error) {
		result.Failure = code
		return result, fmt.Errorf("sandbox health: %s", code)
	}
	if c == nil || c.reader == nil || c.conn == nil || !c.reader.sandbox || c.reader.accID == "" {
		return fail("sandbox_reader_required")
	}
	if parent == nil || parent.Err() != nil {
		return fail("read_context_unavailable")
	}
	if ValidateSandboxHealthSelection(refs, holdings) != nil {
		return fail("invalid_instrument_selection")
	}
	result.AccountID = c.reader.accID
	ctx, stop := context.WithTimeout(parent, 30*time.Second)
	defer stop()
	transport := &sandboxHealthConnection{conn: c.conn, extraMetadataReads: len(holdings)}
	defer func() { result.Documents = append(result.Documents, transport.documents...) }()
	reads := newEvidenceReads(transport, true)
	t := &Tinkoff{accID: result.AccountID, sandbox: true, limiter: c.reader.limiter, lifetime: ctx,
		reads: newBrokerReadAccess(transport, true), operations: nativeAccountOperations{reads: reads},
		lookupTradingStatus: newTradingStatusLookup(transport), figis: map[string]figiInfo{}, byFigi: map[string]string{}}
	accounts, readErr := t.AccountsContext(ctx)
	if readErr != nil {
		return fail("account_list_unavailable")
	}
	found := false
	for _, account := range accounts {
		found = found || account.ID == result.AccountID
	}
	if !found {
		return fail("selected_account_not_open")
	}
	allRefs := append(append([]Ref{}, refs...), holdings...)
	for i, ref := range allRefs {
		class := "TQBR"
		response, readErr := brokerRead(t, ctx, func(ctx context.Context) (*pb.ShareResponse, error) {
			return t.reads.share(ctx, &pb.InstrumentRequest{IdType: pb.InstrumentIdType_INSTRUMENT_ID_TYPE_TICKER,
				ClassCode: &class, Id: ref.Tinkoff})
		})
		if readErr != nil || response == nil || response.Instrument == nil {
			return fail("instrument_metadata_unavailable")
		}
		s := response.Instrument
		if s.Ticker != ref.Tinkoff || s.ClassCode != class || s.Currency != "rub" ||
			s.Figi == "" || t.byFigi[s.Figi] != "" || s.Lot <= 0 || !healthQuotation(s.MinPriceIncrement) {
			return fail("instrument_metadata_invalid")
		}
		info := figiInfo{Figi: s.Figi, Lot: int(s.Lot), MinStep: quotationToFloat(s.MinPriceIncrement), Currency: s.Currency}
		t.figis[ref.Ticker], t.byFigi[s.Figi] = info, ref.Ticker
		metadata := SandboxInstrumentHealth{Ticker: ref.Ticker, FIGI: info.Figi, Lot: info.Lot, Tick: info.MinStep}
		if i < len(refs) {
			result.Instruments = append(result.Instruments, metadata)
		} else {
			result.HoldingsMetadata = append(result.HoldingsMetadata, metadata)
		}
	}
	snapshot, readErr := t.AccountSnapshotContext(ctx)
	if readErr != nil {
		return fail("account_snapshot_invalid_or_unreconciled")
	}
	result.Account = &snapshot
	if snapshot.Equity <= 0 || snapshot.AvailableCash <= 0 {
		return fail("no_positive_equity_or_spendable_cash")
	}
	orders, readErr := t.WorkingOrdersContext(ctx)
	if readErr != nil {
		return fail("working_orders_unavailable_or_unreconciled")
	}
	result.WorkingOrders = orders
	for i := range result.Instruments {
		instrument := &result.Instruments[i]
		q, readErr := t.readBookQuote(ctx, instrument.Ticker, t.figis[instrument.Ticker], false)
		if readErr != nil {
			return fail("order_book_unavailable_or_invalid")
		}
		instrument.Book = q.Book
		if q.Book.Depth != 1 || q.Book.BidLevels != 1 || q.Book.AskLevels != 1 || q.Book.BidLots <= 0 || q.Book.AskLots <= 0 {
			return fail("order_book_unavailable_or_invalid")
		}
		instrument.QuoteAt, instrument.Bid, instrument.Ask = q.At, q.Bid, q.Ask
		instrument.BidLots, instrument.AskLots = q.Book.BidLots, q.Book.AskLots
		if !ValidEntryQuote(q, time.Now()) {
			return fail("entry_quote_stale_or_spread_invalid")
		}
		status, readErr := brokerRead(t, ctx, func(ctx context.Context) (*pb.GetTradingStatusResponse, error) {
			return t.lookupTradingStatus(ctx, &pb.GetTradingStatusRequest{InstrumentId: &instrument.FIGI})
		})
		if readErr != nil || status == nil {
			return fail("trading_status_unavailable")
		}
		instrument.TradingStatus = status.TradingStatus.String()
		if validateTradingStatus(t.figis[instrument.Ticker], pb.OrderType_ORDER_TYPE_LIMIT, status) != nil {
			return fail("limit_trading_unavailable")
		}
	}
	if ctx.Err() != nil || snapshot.Validate(time.Now()) != nil {
		return fail("observation_expired")
	}
	for _, instrument := range result.Instruments {
		if !ValidEntryQuote(Quote{At: instrument.QuoteAt, Bid: instrument.Bid, Ask: instrument.Ask}, time.Now()) {
			return fail("observation_expired")
		}
	}
	result.ChecksPassed = true
	return result, nil
}

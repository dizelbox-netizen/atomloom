package broker

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/russianinvestments/invest-api-go-sdk/investgo"
	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"github.com/russianinvestments/invest-api-go-sdk/retry"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"tradertip/internal/datacenter"
)

type readLifetimeServer struct {
	pb.UnimplementedSandboxServiceServer
	pb.UnimplementedOperationsServiceServer
	pb.UnimplementedOrdersServiceServer
	pb.UnimplementedMarketDataServiceServer
	pb.UnimplementedInstrumentsServiceServer
	pb.UnimplementedUsersServiceServer
	handle func(context.Context, string, proto.Message) (proto.Message, error)
}

func readLifetimeReply[T proto.Message](s *readLifetimeServer, ctx context.Context, name string, r proto.Message) (T, error) {
	var zero T
	value, err := s.handle(ctx, name, r)
	if err != nil {
		return zero, err
	}
	typed, ok := value.(T)
	if !ok {
		return zero, status.Error(codes.Internal, "fixture response type")
	}
	return typed, nil
}
func (s *readLifetimeServer) GetPortfolio(c context.Context, r *pb.PortfolioRequest) (*pb.PortfolioResponse, error) {
	return readLifetimeReply[*pb.PortfolioResponse](s, c, "portfolio", r)
}
func (s *readLifetimeServer) GetSandboxPortfolio(c context.Context, r *pb.PortfolioRequest) (*pb.PortfolioResponse, error) {
	return readLifetimeReply[*pb.PortfolioResponse](s, c, "sandbox-portfolio", r)
}
func (s *readLifetimeServer) GetPositions(c context.Context, r *pb.PositionsRequest) (*pb.PositionsResponse, error) {
	return readLifetimeReply[*pb.PositionsResponse](s, c, "cash", r)
}
func (s *readLifetimeServer) GetSandboxPositions(c context.Context, r *pb.PositionsRequest) (*pb.PositionsResponse, error) {
	return readLifetimeReply[*pb.PositionsResponse](s, c, "sandbox-cash", r)
}
func (s *readLifetimeServer) GetOrders(c context.Context, r *pb.GetOrdersRequest) (*pb.GetOrdersResponse, error) {
	return readLifetimeReply[*pb.GetOrdersResponse](s, c, "orders", r)
}
func (s *readLifetimeServer) GetSandboxOrders(c context.Context, r *pb.GetOrdersRequest) (*pb.GetOrdersResponse, error) {
	return readLifetimeReply[*pb.GetOrdersResponse](s, c, "sandbox-orders", r)
}
func (s *readLifetimeServer) GetAccounts(c context.Context, r *pb.GetAccountsRequest) (*pb.GetAccountsResponse, error) {
	return readLifetimeReply[*pb.GetAccountsResponse](s, c, "accounts", r)
}
func (s *readLifetimeServer) GetSandboxAccounts(c context.Context, r *pb.GetAccountsRequest) (*pb.GetAccountsResponse, error) {
	return readLifetimeReply[*pb.GetAccountsResponse](s, c, "sandbox-accounts", r)
}
func (s *readLifetimeServer) GetOrderBook(c context.Context, r *pb.GetOrderBookRequest) (*pb.GetOrderBookResponse, error) {
	return readLifetimeReply[*pb.GetOrderBookResponse](s, c, "book", r)
}
func (s *readLifetimeServer) ShareBy(c context.Context, r *pb.InstrumentRequest) (*pb.ShareResponse, error) {
	return readLifetimeReply[*pb.ShareResponse](s, c, "share", r)
}
func (s *readLifetimeServer) GetCandles(c context.Context, r *pb.GetCandlesRequest) (*pb.GetCandlesResponse, error) {
	return readLifetimeReply[*pb.GetCandlesResponse](s, c, "candles", r)
}
func (s *readLifetimeServer) OpenSandboxAccount(c context.Context, r *pb.OpenSandboxAccountRequest) (*pb.OpenSandboxAccountResponse, error) {
	return readLifetimeReply[*pb.OpenSandboxAccountResponse](s, c, "open", r)
}
func (s *readLifetimeServer) SandboxPayIn(c context.Context, r *pb.SandboxPayInRequest) (*pb.SandboxPayInResponse, error) {
	return readLifetimeReply[*pb.SandboxPayInResponse](s, c, "fund", r)
}

func readLifetimeBroker(t *testing.T, sandbox bool, handler func(context.Context, string, proto.Message) (proto.Message, error)) *Tinkoff {
	t.Helper()
	listener := bufconn.Listen(1 << 20)
	s := &readLifetimeServer{handle: handler}
	server := grpc.NewServer()
	pb.RegisterSandboxServiceServer(server, s)
	pb.RegisterOperationsServiceServer(server, s)
	pb.RegisterOrdersServiceServer(server, s)
	pb.RegisterMarketDataServiceServer(server, s)
	pb.RegisterInstrumentsServiceServer(server, s)
	pb.RegisterUsersServiceServer(server, s)
	go func() { _ = server.Serve(listener) }()
	interceptor := retry.UnaryClientInterceptor(retry.WithMax(3), retry.WithCodes(codes.Unavailable), retry.WithBackoff(func(context.Context, uint) time.Duration { return 0 }))
	conn, err := grpc.DialContext(context.Background(), "passthrough:///in-memory-read-tests", grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return listener.Dial() }), grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithUnaryInterceptor(interceptor))
	if err != nil {
		server.Stop()
		listener.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(); server.Stop(); listener.Close() })
	return &Tinkoff{sandbox: sandbox, accID: "selected", lifetime: context.Background(), reads: newBrokerReadAccess(conn, sandbox),
		operations: nativeAccountOperations{newEvidenceReads(conn, sandbox)}, sandboxAdmin: newSandboxAdministration(conn),
		figis: map[string]figiInfo{"SBER": {Figi: "A", Lot: 10, MinStep: .01, Currency: "rub"}}, byFigi: map[string]string{"A": "SBER"}}
}
func invokeReadLifetime(b *Tinkoff, ctx context.Context, family string) error {
	switch family {
	case "portfolio":
		_, err := b.PositionsContext(ctx)
		return err
	case "cash":
		_, err := b.BalanceContext(ctx)
		return err
	case "snapshot":
		_, err := b.AccountSnapshotContext(ctx)
		return err
	case "orders":
		_, err := b.WorkingOrdersContext(ctx)
		return err
	case "book":
		_, err := b.QuoteContext(ctx, "SBER")
		return err
	case "share":
		_, err := b.resolveFigi(ctx, Ref{Ticker: "SBER", Tinkoff: "SBER"})
		return err
	case "accounts":
		_, err := b.AccountsContext(ctx)
		return err
	case "candles":
		_, err := b.Candles(ctx, "SBER", 1, time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2023, 1, 2, 0, 0, 0, 0, time.UTC))
		return err
	}
	panic("unknown test read family")
}

func TestSDKReadLifetimeCancellationReachesActualRPC(t *testing.T) {
	for _, sandbox := range []bool{false, true} {
		for _, family := range []string{"portfolio", "cash", "snapshot", "orders", "book", "share", "accounts", "candles"} {
			t.Run(fmt.Sprintf("sandbox=%v/%s", sandbox, family), func(t *testing.T) {
				entered, finished := make(chan struct{}, 1), make(chan struct{}, 1)
				var calls atomic.Int32
				b := readLifetimeBroker(t, sandbox, func(ctx context.Context, name string, r proto.Message) (proto.Message, error) {
					calls.Add(1)
					entered <- struct{}{}
					<-ctx.Done()
					finished <- struct{}{}
					return nil, ctx.Err()
				})
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				done := make(chan error, 1)
				go func() { done <- invokeReadLifetime(b, ctx, family) }()
				select {
				case <-entered:
				case <-time.After(2 * time.Second):
					t.Fatal("read RPC was not reached")
				}
				cancel()
				select {
				case err := <-done:
					if !errors.Is(err, context.Canceled) {
						t.Fatalf("read did not obey cancellation: %v", err)
					}
				case <-time.After(time.Second):
					t.Fatal("RPC did not return after cancellation")
				}
				select {
				case <-finished:
				case <-time.After(time.Second):
					t.Fatal("server context was not cancelled")
				}
				if calls.Load() != 1 {
					t.Fatalf("cancelled read repeated: %d", calls.Load())
				}
			})
		}
	}
}

func TestSDKReadLifetimeCancelledAndRateLimitedReadsNeverStartRPC(t *testing.T) {
	for _, phase := range []string{"cancelled", "limiter", "connection-shutdown"} {
		for _, family := range []string{"portfolio", "cash", "snapshot", "orders", "book", "share", "accounts", "candles"} {
			t.Run(phase+"/"+family, func(t *testing.T) {
				var calls atomic.Int32
				b := readLifetimeBroker(t, true, func(context.Context, string, proto.Message) (proto.Message, error) {
					calls.Add(1)
					return nil, status.Error(codes.Internal, "must not be called")
				})
				ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
				defer cancel()
				if phase == "cancelled" {
					cancel()
				}
				if phase == "connection-shutdown" {
					life, stop := context.WithCancel(context.Background())
					b.lifetime = life
					stop()
				}
				if phase == "limiter" {
					b.limiter = datacenter.NewRateLimiter(1)
					_ = b.limiter.Wait(context.Background())
				}
				err := invokeReadLifetime(b, ctx, family)
				if err == nil || calls.Load() != 0 {
					t.Fatalf("cancelled local read reached RPC: %v / %d", err, calls.Load())
				}
			})
		}
	}
}

func TestSDKReadLifetimePayloadsAndEnvironment(t *testing.T) {
	for _, sandbox := range []bool{false, true} {
		pf, ps, _ := snapshotFixture()
		var calls atomic.Int32
		b := readLifetimeBroker(t, sandbox, func(ctx context.Context, name string, r proto.Message) (proto.Message, error) {
			calls.Add(1)
			if _, ok := ctx.Deadline(); !ok {
				return nil, status.Error(codes.Internal, "unbounded read")
			}
			switch name {
			case "portfolio", "sandbox-portfolio":
				if (name == "sandbox-portfolio") != sandbox || r.(*pb.PortfolioRequest).AccountId != "selected" || r.(*pb.PortfolioRequest).GetCurrency() != pb.PortfolioRequest_RUB {
					return nil, status.Error(codes.InvalidArgument, "portfolio payload")
				}
				return pf, nil
			case "cash", "sandbox-cash":
				if (name == "sandbox-cash") != sandbox || r.(*pb.PositionsRequest).AccountId != "selected" {
					return nil, status.Error(codes.InvalidArgument, "cash payload")
				}
				return ps, nil
			case "orders", "sandbox-orders":
				if (name == "sandbox-orders") != sandbox || r.(*pb.GetOrdersRequest).AccountId != "selected" {
					return nil, status.Error(codes.InvalidArgument, "order payload")
				}
				return &pb.GetOrdersResponse{}, nil
			case "accounts", "sandbox-accounts":
				if (name == "sandbox-accounts") != sandbox {
					return nil, status.Error(codes.InvalidArgument, "account route")
				}
				return &pb.GetAccountsResponse{Accounts: []*pb.Account{{Id: "selected", Status: pb.AccountStatus_ACCOUNT_STATUS_OPEN}}}, nil
			case "book":
				req := r.(*pb.GetOrderBookRequest)
				if req.GetInstrumentId() != "A" || req.Depth != 1 {
					return nil, status.Error(codes.InvalidArgument, "book payload")
				}
				return &pb.GetOrderBookResponse{Figi: "A", OrderbookTs: timestamppb.Now(), Bids: []*pb.Order{{Price: &pb.Quotation{Units: 100}}}, Asks: []*pb.Order{{Price: &pb.Quotation{Units: 101}}}}, nil
			case "share":
				req := r.(*pb.InstrumentRequest)
				if req.Id != "SBER" || req.GetClassCode() != "TQBR" || req.IdType != pb.InstrumentIdType_INSTRUMENT_ID_TYPE_TICKER {
					return nil, status.Error(codes.InvalidArgument, "share payload")
				}
				return &pb.ShareResponse{Instrument: &pb.Share{Figi: "A", Ticker: "SBER", ClassCode: "TQBR", Lot: 10, MinPriceIncrement: &pb.Quotation{Nano: 10_000_000}, Currency: "rub"}}, nil
			case "candles":
				req := r.(*pb.GetCandlesRequest)
				if req.GetInstrumentId() != "A" || req.Interval != pb.CandleInterval_CANDLE_INTERVAL_1_MIN || req.GetLimit() != 2400 || req.From.AsTime().Year() != 2023 {
					return nil, status.Error(codes.InvalidArgument, "candle payload")
				}
				return &pb.GetCandlesResponse{}, nil
			}
			return nil, status.Error(codes.Unimplemented, "unexpected method")
		})
		for _, family := range []string{"portfolio", "cash", "snapshot", "orders", "book", "share", "accounts", "candles"} {
			if err := invokeReadLifetime(b, context.Background(), family); err != nil {
				t.Fatalf("%v/%s: %v", sandbox, family, err)
			}
		}
		if calls.Load() != 9 {
			t.Fatalf("read route coverage differs: %d", calls.Load())
		}
	}
}

type lateAccountRead struct{ cancel context.CancelFunc }

func (a lateAccountRead) GetPortfolioContext(context.Context, string, pb.PortfolioRequest_CurrencyRequest) (*investgo.PortfolioResponse, error) {
	a.cancel()
	pf, _, _ := snapshotFixture()
	return &investgo.PortfolioResponse{PortfolioResponse: pf}, nil
}
func (a lateAccountRead) GetPositionsContext(context.Context, string) (*investgo.PositionsResponse, error) {
	panic("late read must not advance to cash")
}
func TestSDKReadLifetimeRejectsLateSuccessAndWrongAccount(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	b := &Tinkoff{accID: "selected", operations: lateAccountRead{cancel}}
	if _, err := b.AccountSnapshotContext(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("late read promoted to fresh evidence", err)
	}
	positionsCtx, stop := context.WithCancel(context.Background())
	defer stop()
	b.operations = lateAccountRead{stop}
	if _, err := b.PositionsContext(positionsCtx); !errors.Is(err, context.Canceled) {
		t.Fatal("standalone late portfolio became position evidence", err)
	}
	pf, ps, names := snapshotFixture()
	pf.AccountId = "different"
	b = &Tinkoff{accID: "selected", operations: &fakeAccountOperations{pf: pf, ps: ps}, byFigi: names}
	if _, err := b.Positions(); err == nil {
		t.Fatal("position response from another account accepted")
	}
}

func TestSDKReadLifetimeDiscoveryNeverCreatesAfterFailedRead(t *testing.T) {
	for _, phase := range []string{"provided", "existing", "lookup failure", "malformed", "unknown status", "empty production", "empty sandbox", "cancelled"} {
		t.Run(phase, func(t *testing.T) {
			read, open, fund := 0, 0, 0
			b := &Tinkoff{sandbox: phase != "empty production"}
			b.reads.accounts = func(context.Context, *pb.GetAccountsRequest) (*pb.GetAccountsResponse, error) {
				read++
				switch phase {
				case "lookup failure":
					return nil, errors.New("synthetic unavailable")
				case "malformed":
					return &pb.GetAccountsResponse{Accounts: []*pb.Account{nil}}, nil
				case "unknown status":
					return &pb.GetAccountsResponse{Accounts: []*pb.Account{{Id: "known", Status: pb.AccountStatus_ACCOUNT_STATUS_UNSPECIFIED}}}, nil
				case "existing":
					return &pb.GetAccountsResponse{Accounts: []*pb.Account{{Id: "known", Status: pb.AccountStatus_ACCOUNT_STATUS_OPEN}}}, nil
				}
				return &pb.GetAccountsResponse{}, nil
			}
			b.sandboxAdmin.open = func(context.Context, *pb.OpenSandboxAccountRequest) (*pb.OpenSandboxAccountResponse, error) {
				open++
				return &pb.OpenSandboxAccountResponse{AccountId: "created"}, nil
			}
			b.sandboxAdmin.fund = func(context.Context, *pb.SandboxPayInRequest) (*pb.SandboxPayInResponse, error) {
				fund++
				return &pb.SandboxPayInResponse{Balance: rub(sandboxPayInRub)}, nil
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if phase == "cancelled" {
				cancel()
			}
			selected := ""
			if phase == "provided" {
				selected = "owner-selected"
			}
			err := b.selectAccountContext(ctx, selected)
			if phase == "provided" {
				if err != nil || b.accID != selected || read+open+fund != 0 {
					t.Fatal("explicit account caused discovery")
				}
				return
			}
			if phase == "existing" {
				if err != nil || b.accID != "known" || open+fund != 0 {
					t.Fatal("existing account replaced")
				}
				return
			}
			if phase == "empty sandbox" {
				if err != nil || open != 1 || fund != 1 || b.accID != "created" {
					t.Fatal("confirmed-empty sandbox policy differs", err)
				}
				return
			}
			if err == nil || open+fund != 0 {
				t.Fatal("failed/production/cancelled discovery created account", err)
			}
		})
	}
	if sdkConnectionAccount("") == "" || sdkConnectionAccount("owner-selected") != "owner-selected" {
		t.Fatal("SDK implicit account management not disabled")
	}
}

func TestSDKReadLifetimeSandboxMutationNeverAutoRetries(t *testing.T) {
	for _, funding := range []bool{false, true} {
		var calls atomic.Int32
		b := readLifetimeBroker(t, true, func(ctx context.Context, name string, r proto.Message) (proto.Message, error) {
			calls.Add(1)
			return nil, status.Error(codes.Unavailable, "synthetic uncertain sandbox mutation")
		})
		var err error
		if funding {
			err = b.SandboxTopUp(context.Background(), 12.34)
		} else {
			b.reads.accounts = func(context.Context, *pb.GetAccountsRequest) (*pb.GetAccountsResponse, error) {
				return &pb.GetAccountsResponse{}, nil
			}
			err = b.selectAccountContext(context.Background(), "")
		}
		var unknown *UncertainSandboxActionError
		if !errors.As(err, &unknown) || calls.Load() != 1 {
			t.Fatalf("sandbox mutation retried or lost uncertainty: %d %v", calls.Load(), err)
		}
	}
}

func TestSDKReadLifetimeSandboxFundingPreservesKopecksAndCancellation(t *testing.T) {
	for _, phase := range []string{"normal", "pre-cancel", "late-known", "nil-ack"} {
		ctx, cancel := context.WithCancel(context.Background())
		calls := 0
		b := &Tinkoff{sandbox: true, accID: "selected"}
		b.sandboxAdmin.fund = func(_ context.Context, r *pb.SandboxPayInRequest) (*pb.SandboxPayInResponse, error) {
			calls++
			if r.AccountId != "selected" || r.Amount.Currency != "rub" || r.Amount.Units != 12 || r.Amount.Nano != 340_000_000 {
				t.Fatal("funding amount truncated")
			}
			if phase == "late-known" {
				cancel()
			}
			if phase == "nil-ack" {
				return nil, nil
			}
			return &pb.SandboxPayInResponse{Balance: rub(100)}, nil
		}
		if phase == "pre-cancel" {
			cancel()
		}
		err := b.SandboxTopUp(ctx, 12.34)
		cancel()
		if phase == "pre-cancel" {
			if !errors.Is(err, context.Canceled) || calls != 0 {
				t.Fatal("cancelled funding sent")
			}
		} else if phase == "nil-ack" {
			var unknown *UncertainSandboxActionError
			if !errors.As(err, &unknown) {
				t.Fatal("missing funding acknowledgement accepted")
			}
		} else if err != nil || calls != 1 {
			t.Fatal("known funding reply lost", err)
		}
	}
	for _, amount := range []float64{0, -1, math.NaN(), math.Inf(1), .001, 1e20} {
		b := &Tinkoff{sandbox: true, accID: "selected"}
		calls := 0
		b.sandboxAdmin.fund = func(context.Context, *pb.SandboxPayInRequest) (*pb.SandboxPayInResponse, error) {
			calls++
			return &pb.SandboxPayInResponse{Balance: rub(100)}, nil
		}
		if err := b.SandboxTopUp(context.Background(), amount); err == nil || calls != 0 {
			t.Fatal("invalid funding amount accepted")
		}
	}
}

type legacyReadProbe struct {
	Broker
	calls  int
	cancel context.CancelFunc
}

func (b *legacyReadProbe) Positions() ([]Position, error) {
	b.calls++
	if b.cancel != nil {
		b.cancel()
	}
	return []Position{{Ticker: "A", Qty: 1, AvgPrice: 100}}, nil
}

type nativeReadProbe struct{ *legacyReadProbe }

func (*nativeReadProbe) PositionsContext(context.Context) ([]Position, error) {
	return nil, context.Canceled
}
func TestSDKReadLifetimeLegacyCompatibilityNeverFallsBackAfterNativeFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	legacy := &legacyReadProbe{cancel: cancel}
	if _, err := ReadPositions(ctx, legacy); !errors.Is(err, context.Canceled) || legacy.calls != 1 {
		t.Fatal("legacy late result accepted", err)
	}
	native := &nativeReadProbe{legacyReadProbe: &legacyReadProbe{}}
	if _, err := ReadPositions(context.Background(), native); !errors.Is(err, context.Canceled) || native.calls != 0 {
		t.Fatal("native error fell back to legacy")
	}
	if _, err := ReadPositions(nil, legacy); err == nil || legacy.calls != 1 {
		t.Fatal("nil context started a legacy read")
	}
}

func TestSDKReadLifetimeConnectionShutdownBlocksNewSubmission(t *testing.T) {
	b, calls := contextBroker(t, true)
	ctx, cancel := context.WithCancel(context.Background())
	b.lifetime = ctx
	cancel()
	_, err := b.SubmitOrderContext(context.Background(), contextRequest())
	var unsent *UnsentSubmissionError
	if !errors.As(err, &unsent) || !errors.Is(err, context.Canceled) || *calls != 0 || b.uncertainOrder != "" {
		t.Fatalf("SDK_CONNECTION_SHUTDOWN_BYPASSED: posts=%d error=%v", *calls, err)
	}
}

func TestSDKReadLifetimeRPCDeadlineAndSnapshotBudget(t *testing.T) {
	t.Run("actual deadline", func(t *testing.T) {
		entered := make(chan struct{}, 1)
		b := readLifetimeBroker(t, true, func(ctx context.Context, _ string, _ proto.Message) (proto.Message, error) {
			entered <- struct{}{}
			<-ctx.Done()
			return nil, ctx.Err()
		})
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		done := make(chan error, 1)
		go func() { _, err := b.PositionsContext(ctx); done <- err }()
		select {
		case <-entered:
		case <-time.After(2 * time.Second):
			t.Fatal("bounded RPC did not start")
		}
		select {
		case err := <-done:
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatal("RPC lost deadline identity", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("RPC exceeded parent deadline")
		}
	})
	t.Run("one snapshot budget", func(t *testing.T) {
		deadlines := make(chan time.Time, 2)
		pf, ps, _ := snapshotFixture()
		b := readLifetimeBroker(t, true, func(ctx context.Context, name string, _ proto.Message) (proto.Message, error) {
			deadline, ok := ctx.Deadline()
			if !ok {
				return nil, status.Error(codes.Internal, "missing deadline")
			}
			deadlines <- deadline
			if name == "sandbox-portfolio" {
				time.Sleep(25 * time.Millisecond)
				return pf, nil
			}
			return ps, nil
		})
		snapshot, err := b.AccountSnapshotContext(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		first, second := <-deadlines, <-deadlines
		if drift := first.Sub(snapshot.RetrievedAt.Add(AccountSnapshotTTL)); drift > 25*time.Millisecond || drift < -25*time.Millisecond {
			t.Fatal("RPC deadline differs from snapshot freshness", drift)
		}
		if second.Sub(first) > 10*time.Millisecond {
			t.Fatal("cash RPC renewed the snapshot's total budget", second.Sub(first))
		}
	})
}

func TestSDKReadLifetimeShutdownCoversCancellationLookupAndEvidence(t *testing.T) {
	b, _ := contextBroker(t, true)
	life, cancel := context.WithCancel(context.Background())
	b.lifetime = life
	cancel()
	calls := 0
	b.lifecycle.cancel = func(context.Context, *pb.CancelOrderRequest) (*pb.CancelOrderResponse, error) {
		calls++
		return &pb.CancelOrderResponse{Time: timestamppb.Now()}, nil
	}
	b.lookupOrderState = func(context.Context, *pb.GetOrderStateRequest) (*pb.OrderState, error) { calls++; return nil, nil }
	b.evidenceReads = evidenceReads{
		portfolio: func(context.Context, *pb.PortfolioRequest) (*pb.PortfolioResponse, error) { calls++; return nil, nil },
		positions: func(context.Context, *pb.PositionsRequest) (*pb.PositionsResponse, error) { calls++; return nil, nil },
		operations: func(context.Context, *pb.GetOperationsByCursorRequest) (*pb.GetOperationsByCursorResponse, error) {
			calls++
			return nil, nil
		},
	}
	var unsent *UnsentCancellationError
	if err := b.CancelOrderContext(context.Background(), "exchange"); !errors.As(err, &unsent) || !errors.Is(err, context.Canceled) {
		t.Fatal("shutdown cancellation reached exchange", err)
	}
	if _, err := b.OrderStateContext(context.Background(), "exchange"); !errors.Is(err, context.Canceled) {
		t.Fatal("state query ignored shutdown", err)
	}
	if _, err := b.LookupSubmission(context.Background(), contextRequest()); !errors.Is(err, context.Canceled) {
		t.Fatal("UUID lookup ignored shutdown", err)
	}
	value, err := b.ReadAccountEvidence(context.Background(), time.Now().Add(-time.Hour), time.Now())
	if err == nil || value.Complete {
		t.Fatal("evidence capture ignored shutdown")
	}
	if calls != 0 || len(b.uncertainCancels) != 0 {
		t.Fatal("shutdown started RPC or marked an unsent cancellation ambiguous")
	}
}

func TestSDKReadLifetimeConnectionShutdownCancelsRunningRead(t *testing.T) {
	entered, finished := make(chan struct{}, 1), make(chan struct{}, 1)
	b := readLifetimeBroker(t, true, func(ctx context.Context, _ string, _ proto.Message) (proto.Message, error) {
		entered <- struct{}{}
		<-ctx.Done()
		finished <- struct{}{}
		return nil, ctx.Err()
	})
	life, cancel := context.WithCancel(context.Background())
	defer cancel()
	b.lifetime = life
	done := make(chan error, 1)
	go func() { _, err := b.Positions(); done <- err }()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("legacy entry did not reach native RPC")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal("shutdown did not cancel active read", err)
		}
	case <-time.After(time.Second):
		t.Fatal("active read survived shutdown")
	}
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("server context survived shutdown")
	}
}

package broker

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/proto"
)

const provisionOldAccount = "00000000-0000-4000-8000-000000000001"
const provisionNewAccount = "00000000-0000-4000-8000-000000000002"

type provisioningFixture struct {
	methods         []string
	created, funded bool
	mode            string
	failAt          int
}

func (f *provisioningFixture) Invoke(ctx context.Context, method string, request, reply any, _ ...grpc.CallOption) error {
	index := len(f.methods)
	f.methods = append(f.methods, method)
	deadline, ok := ctx.Deadline()
	if !ok || time.Until(deadline) > 5*time.Second {
		return errors.New("unbounded RPC")
	}
	if index >= 8 || method != sandboxServicePrefix+testAccountRPCSequence[index] {
		return errors.New("unexpected or forbidden method")
	}
	if f.failAt == index+1 {
		return errors.New("fixture private-secret transport metadata")
	}
	var response proto.Message
	switch req := request.(type) {
	case *pb.GetAccountsRequest:
		a := []*pb.Account{{Id: provisionOldAccount, Name: "private-owner-name", Status: pb.AccountStatus_ACCOUNT_STATUS_OPEN}}
		if f.created {
			a = append(a, &pb.Account{Id: provisionNewAccount, Status: pb.AccountStatus_ACCOUNT_STATUS_OPEN})
		}
		if f.mode == "initial duplicate" && !f.created {
			a = append(a, a[0])
		}
		if f.mode == "unknown status" && !f.created {
			a[0].Status = pb.AccountStatus(12345)
		}
		if f.mode == "not open" && f.created {
			a[1].Status = pb.AccountStatus_ACCOUNT_STATUS_CLOSED
		}
		response = &pb.GetAccountsResponse{Accounts: a}
	case *pb.OpenSandboxAccountRequest:
		if req.Name == nil || !strings.Contains(*req.Name, "functional test") {
			return errors.New("missing test purpose")
		}
		f.created = true
		id := provisionNewAccount
		if f.mode == "existing identity" {
			id = provisionOldAccount
		}
		if f.mode == "invalid identity" {
			id = "private-secret"
		}
		if f.mode == "zero identity" {
			id = "00000000-0000-0000-0000-000000000000"
		}
		response = &pb.OpenSandboxAccountResponse{AccountId: id}
	case *pb.PositionsRequest:
		if req.AccountId != provisionNewAccount {
			return errors.New("existing account accessed")
		}
		r := &pb.PositionsResponse{AccountId: provisionNewAccount}
		if f.funded {
			r.Money = []*pb.MoneyValue{{Currency: "rub", Units: SandboxTestAccountFundingRUB}}
		}
		if f.mode == "prefunded" && !f.funded {
			r.Money = []*pb.MoneyValue{{Currency: "rub", Units: 10}}
		}
		if f.mode == "foreign cash" {
			r.Money = []*pb.MoneyValue{{Currency: "usd", Units: 0}}
		}
		if f.mode == "wrong account" {
			r.AccountId = provisionOldAccount
		}
		if f.mode == "limits loading" {
			r.LimitsLoadingInProgress = true
		}
		if f.mode == "exposure" {
			r.Securities = []*pb.PositionsSecurities{{Figi: "held", Balance: 1}}
		}
		if f.mode == "post cash" && f.funded {
			r.Money[0].Units--
		}
		response = r
	case *pb.GetOrdersRequest:
		if req.AccountId != provisionNewAccount {
			return errors.New("existing account orders accessed")
		}
		r := &pb.GetOrdersResponse{}
		if f.mode == "working order" || f.mode == "post order" && f.funded {
			r.Orders = []*pb.OrderState{{OrderId: "unexpected"}}
		}
		response = r
	case *pb.SandboxPayInRequest:
		if req.AccountId != provisionNewAccount || req.Amount == nil || req.Amount.Currency != "rub" || req.Amount.Units != SandboxTestAccountFundingRUB || req.Amount.Nano != 0 {
			return errors.New("existing account or changed funding")
		}
		f.funded = true
		r := &pb.SandboxPayInResponse{Balance: &pb.MoneyValue{Currency: "rub", Units: SandboxTestAccountFundingRUB}}
		if f.mode == "funding mismatch" {
			r.Balance.Units--
		}
		response = r
	default:
		return errors.New("unknown capability")
	}
	proto.Merge(reply.(proto.Message), response)
	return ctx.Err()
}

func (*provisioningFixture) NewStream(context.Context, *grpc.StreamDesc, string, ...grpc.CallOption) (grpc.ClientStream, error) {
	return nil, errors.New("stream forbidden")
}

func TestSandboxTestAccountCreatesDistinctEmptyVirtualAccountOnce(t *testing.T) {
	f := &provisioningFixture{}
	c := &SandboxTestAccountClient{conn: f}
	var events []SandboxProvisionEvent
	r, err := c.Prepare(context.Background(), func(e SandboxProvisionEvent) error { events = append(events, e); return nil })
	if err != nil || !r.Ready || !r.Created || !r.Funded || r.Uncertain || r.AccountID != provisionNewAccount || r.RPCAttempts != 8 || r.CreateAttempts != 1 || r.FundingAttempts != 1 || r.FundingRUB != sandboxPayInRub || r.ExecutionAuthorized || r.LiveApproved || len(r.RPCs) != 8 || r.Environment != "SANDBOX" || r.Endpoint != EndpointSandbox {
		t.Fatal("invalid provisioned account", r, err)
	}
	if !r.FinishedAt.After(r.StartedAt) || len(events) != 5 {
		t.Fatal("incomplete lifecycle evidence", events)
	}
	for i, want := range []string{"CREATE_PREPARED", "CREATE_ACKNOWLEDGED", "FUND_PREPARED", "FUND_ACKNOWLEDGED", "READY"} {
		if events[i].Phase != want || events[i].FundingRUB != sandboxPayInRub || i > 0 && events[i].AccountID != provisionNewAccount {
			t.Fatal("invalid durable event", events[i])
		}
	}
	raw, _ := json.Marshal(r)
	if strings.Contains(string(raw), provisionOldAccount) || strings.Contains(string(raw), "private-owner-name") {
		t.Fatal("other account disclosure")
	}
	for _, rpc := range r.RPCs {
		if len(rpc.ResponseSHA256) != 64 {
			t.Fatal("missing response identity")
		}
	}
	if again, err := c.Prepare(context.Background(), func(SandboxProvisionEvent) error { return nil }); err == nil || again.Ready || len(f.methods) != 8 {
		t.Fatal("provisioning repeated", again, err)
	}
}

func TestSandboxTestAccountInvalidOrUncertainEvidenceStopsWithoutRetry(t *testing.T) {
	for _, mode := range []string{"initial duplicate", "unknown status", "existing identity", "invalid identity", "zero identity", "not open", "prefunded", "foreign cash", "wrong account", "limits loading", "exposure", "working order", "funding mismatch", "post cash", "post order"} {
		t.Run(mode, func(t *testing.T) {
			f := &provisioningFixture{mode: mode}
			c := &SandboxTestAccountClient{conn: f}
			r, err := c.Prepare(context.Background(), func(SandboxProvisionEvent) error { return nil })
			if err == nil || r.Ready || r.Failure == "" || r.ExecutionAuthorized || r.LiveApproved || r.CreateAttempts > 1 || r.FundingAttempts > 1 || r.RPCAttempts > 8 {
				t.Fatal("invalid state accepted", r, err)
			}
			if mode != "funding mismatch" && mode != "post cash" && mode != "post order" && f.funded {
				t.Fatal("invalid precondition funded account")
			}
			if (mode == "existing identity" || mode == "invalid identity" || mode == "funding mismatch") && !r.Uncertain {
				t.Fatal("mutation uncertainty hidden", r)
			}
			if mode == "invalid identity" && r.AccountID != "" {
				t.Fatal("unvalidated server string persisted")
			}
			before := len(f.methods)
			if _, err := c.Prepare(context.Background(), func(SandboxProvisionEvent) error { return nil }); err == nil || len(f.methods) != before {
				t.Fatal("failed attempt retried")
			}
		})
	}
	for index := 1; index <= 8; index++ {
		t.Run("network phase "+string(rune('0'+index)), func(t *testing.T) {
			f := &provisioningFixture{failAt: index}
			c := &SandboxTestAccountClient{conn: f}
			r, err := c.Prepare(context.Background(), func(SandboxProvisionEvent) error { return nil })
			if err == nil || r.Ready || r.RPCAttempts != index || len(f.methods) != index || strings.Contains(err.Error(), "private-secret") {
				t.Fatal("outage did not stop finite sequence", r, err)
			}
			if (index == 2 || index == 6) && !r.Uncertain {
				t.Fatal("mutation timeout treated as known-unsent")
			}
		})
	}
}

func TestSandboxTestAccountDurableRecorderBeforeAndAfterEffects(t *testing.T) {
	for _, phase := range []string{"CREATE_PREPARED", "CREATE_ACKNOWLEDGED", "FUND_PREPARED", "FUND_ACKNOWLEDGED", "READY"} {
		t.Run(phase, func(t *testing.T) {
			f := &provisioningFixture{}
			c := &SandboxTestAccountClient{conn: f}
			r, err := c.Prepare(context.Background(), func(e SandboxProvisionEvent) error {
				if e.Phase == phase {
					return errors.New("private-secret disk unavailable")
				}
				return nil
			})
			if err == nil || r.Ready || strings.Contains(err.Error(), "private-secret") {
				t.Fatal("undurable account admitted", r, err)
			}
			if phase == "CREATE_PREPARED" && f.created {
				t.Fatal("created before durable intent")
			}
			if (phase == "CREATE_PREPARED" || phase == "CREATE_ACKNOWLEDGED" || phase == "FUND_PREPARED") && f.funded {
				t.Fatal("funded after recorder failure")
			}
		})
	}
	f := &provisioningFixture{}
	c := &SandboxTestAccountClient{conn: f}
	ctx, cancel := context.WithCancel(context.Background())
	_, err := c.Prepare(ctx, func(e SandboxProvisionEvent) error {
		if e.Phase == "CREATE_PREPARED" {
			cancel()
		}
		return nil
	})
	if err == nil || f.created || f.funded {
		t.Fatal("cancelled intent sent")
	}
}

func TestSandboxTestAccountRequiresContextRecorderAndExactCapabilitySequence(t *testing.T) {
	f := &provisioningFixture{}
	c := &SandboxTestAccountClient{conn: f}
	ctx, stop := context.WithCancel(context.Background())
	stop()
	for _, ctx := range []context.Context{nil, ctx} {
		if _, err := c.Prepare(ctx, func(SandboxProvisionEvent) error { return nil }); err == nil {
			t.Fatal("invalid context accepted")
		}
	}
	if _, err := c.Prepare(context.Background(), nil); err == nil || len(f.methods) != 0 {
		t.Fatal("missing recorder reached broker")
	}
	for _, token := range []string{"", "fixture-secret"} {
		if _, err := NewSandboxTestAccountClient(nil, token); err == nil {
			t.Fatal("invalid constructor context accepted")
		}
	}
	transport := &testAccountConnection{conn: f}
	for _, method := range []string{"PostSandboxOrder", "CloseSandboxAccount", "CancelSandboxOrder", "SandboxPayIn", "GetSandboxPortfolio", "GetSandboxOrders"} {
		if transport.Invoke(context.Background(), sandboxServicePrefix+method, &pb.GetAccountsRequest{}, &pb.GetAccountsResponse{}) == nil {
			t.Fatal("capability escaped", method)
		}
	}
	if len(f.methods) != 0 {
		t.Fatal("forbidden RPC reached connection")
	}
	if _, err := transport.NewStream(context.Background(), nil, "stream"); err == nil {
		t.Fatal("stream allowed")
	}
}

func TestSandboxTestAccountActualProtobufWire(t *testing.T) {
	f := &provisioningFixture{}
	listener := bufconn.Listen(1 << 20)
	server := grpc.NewServer(grpc.UnaryInterceptor(func(ctx context.Context, request any, info *grpc.UnaryServerInfo, _ grpc.UnaryHandler) (any, error) {
		var reply proto.Message
		switch request.(type) {
		case *pb.GetAccountsRequest:
			reply = &pb.GetAccountsResponse{}
		case *pb.OpenSandboxAccountRequest:
			reply = &pb.OpenSandboxAccountResponse{}
		case *pb.PositionsRequest:
			reply = &pb.PositionsResponse{}
		case *pb.GetOrdersRequest:
			reply = &pb.GetOrdersResponse{}
		case *pb.SandboxPayInRequest:
			reply = &pb.SandboxPayInResponse{}
		default:
			return nil, errors.New("unknown RPC")
		}
		return reply, f.Invoke(ctx, info.FullMethod, request, reply)
	}))
	pb.RegisterSandboxServiceServer(server, &pb.UnimplementedSandboxServiceServer{})
	go func() { _ = server.Serve(listener) }()
	defer server.Stop()
	defer listener.Close()
	ctx, stop := context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	conn, err := grpc.DialContext(ctx, "bufnet", grpc.WithBlock(), grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	c := &SandboxTestAccountClient{conn: conn}
	r, err := c.Prepare(ctx, func(SandboxProvisionEvent) error { return nil })
	if err != nil || !r.Ready || r.RPCAttempts != 8 || !f.created || !f.funded {
		t.Fatal("wire provisioning failed", r, err)
	}
}

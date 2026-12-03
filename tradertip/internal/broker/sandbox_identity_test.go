package broker

import (
	"context"
	"encoding/json"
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

func TestSandboxIdentityActualProtobufWire(t *testing.T) {
	f := &healthFixture{}
	listener := bufconn.Listen(1 << 20)
	server := grpc.NewServer(grpc.UnaryInterceptor(func(ctx context.Context, request any, info *grpc.UnaryServerInfo, _ grpc.UnaryHandler) (any, error) {
		reply := &pb.GetAccountsResponse{}
		return reply, f.Invoke(ctx, info.FullMethod, request, reply)
	}))
	pb.RegisterSandboxServiceServer(server, &pb.UnimplementedSandboxServiceServer{})
	go func() { _ = server.Serve(listener) }()
	defer server.Stop()
	defer listener.Close()
	ctx, stop := context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	conn, err := grpc.DialContext(ctx, "bufnet", grpc.WithBlock(), grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	c := &EvidenceClient{reader: &Tinkoff{accID: "fixture", sandbox: true}, conn: conn}
	r, err := c.ReadSandboxIdentity(ctx)
	if err != nil || !r.ChecksPassed || r.RPCAttempts != 1 || len(f.methods) != 1 {
		t.Fatal("wire identity check failed", r, err)
	}
}

func TestSandboxIdentitySingleReadAndNoAccountDisclosure(t *testing.T) {
	f := &healthFixture{mutate: func(_ string, p proto.Message) {
		r := p.(*pb.GetAccountsResponse)
		r.Accounts = append(r.Accounts, &pb.Account{Id: "other-private-account", Name: "private-owner-name", Status: pb.AccountStatus_ACCOUNT_STATUS_OPEN})
	}}
	r, err := healthClient(f).ReadSandboxIdentity(context.Background())
	if err != nil || !r.ChecksPassed || r.RPCAttempts != 1 || len(r.ResponseSHA256) != 64 || len(r.AccountIDSHA256) != 64 ||
		r.Environment != "SANDBOX" || r.Endpoint != EndpointSandbox || !r.ReadOnly || r.Decision != "NO_TRADE" ||
		r.LiveApproved || r.ExecutionAuthorized || !r.FinishedAt.After(r.StartedAt) || len(f.methods) != 1 || f.methods[0] != sandboxAccountsMethod {
		t.Fatal("invalid identity evidence", r, err)
	}
	raw, _ := json.Marshal(r)
	for _, secret := range []string{"fixture", "other-private-account", "private-owner-name", "portfolio", "bid", "ask"} {
		if strings.Contains(string(raw), secret) {
			t.Fatal("identity disclosure", secret)
		}
	}
}

func TestSandboxIdentityRefusesAmbiguousOrUnavailableAccount(t *testing.T) {
	for _, mode := range []string{"missing", "closed", "duplicate", "nil", "unknown status", "outage"} {
		t.Run(mode, func(t *testing.T) {
			f := &healthFixture{mode: mode, mutate: func(_ string, p proto.Message) {
				r := p.(*pb.GetAccountsResponse)
				switch mode {
				case "missing":
					r.Accounts = nil
				case "closed":
					r.Accounts[0].Status = pb.AccountStatus_ACCOUNT_STATUS_CLOSED
				case "duplicate":
					r.Accounts = append(r.Accounts, proto.Clone(r.Accounts[0]).(*pb.Account))
				case "nil":
					r.Accounts = append(r.Accounts, nil)
				case "unknown status":
					r.Accounts[0].Status = pb.AccountStatus(123456)
				}
			}}
			r, err := healthClient(f).ReadSandboxIdentity(context.Background())
			if err == nil || r.ChecksPassed || r.Failure == "" || r.ExecutionAuthorized || r.RPCAttempts != 1 || len(f.methods) != 1 || strings.Contains(err.Error(), "fixture-secret") {
				t.Fatal("unsafe account accepted or retried", r, err)
			}
		})
	}
}

func TestSandboxIdentityNoNetworkForInvalidReaderOrContext(t *testing.T) {
	f := &healthFixture{}
	for _, c := range []*EvidenceClient{nil, {}, {reader: &Tinkoff{accID: "fixture", sandbox: false}, conn: f}, {reader: &Tinkoff{sandbox: true}, conn: f}} {
		if r, err := c.ReadSandboxIdentity(context.Background()); err == nil || r.ChecksPassed {
			t.Fatal("unsafe reader accepted")
		}
	}
	c := healthClient(f)
	cancelled, stop := context.WithCancel(context.Background())
	stop()
	for _, ctx := range []context.Context{nil, cancelled} {
		if r, err := c.ReadSandboxIdentity(ctx); err == nil || r.RPCAttempts != 0 {
			t.Fatal("invalid context read")
		}
	}
	if len(f.methods) != 0 {
		t.Fatal("invalid preflight reached network")
	}
}

func TestSandboxIdentityTransportDeniesOtherReadsWritesStreamsAndRetry(t *testing.T) {
	f := &healthFixture{}
	c := &sandboxIdentityConnection{conn: f}
	for _, method := range []string{"GetSandboxPortfolio", "GetSandboxPositions", "GetSandboxOrders", "PostSandboxOrder", "CancelSandboxOrder", "OpenSandboxAccount", "SandboxPayIn"} {
		if c.Invoke(context.Background(), "/tinkoff.public.invest.api.contract.v1.SandboxService/"+method, &pb.GetAccountsRequest{}, &pb.GetAccountsResponse{}) == nil {
			t.Fatal("forbidden operation accepted", method)
		}
	}
	if _, err := c.NewStream(context.Background(), nil, "stream"); err == nil || len(f.methods) != 0 {
		t.Fatal("forbidden operation reached connection")
	}
	for i := 0; i < 2; i++ {
		err := c.Invoke(context.Background(), sandboxAccountsMethod, &pb.GetAccountsRequest{}, &pb.GetAccountsResponse{})
		if (err == nil) != (i == 0) {
			t.Fatal("single read budget not enforced", i, err)
		}
	}
	if len(f.methods) != 1 {
		t.Fatal("repeated network read")
	}
}

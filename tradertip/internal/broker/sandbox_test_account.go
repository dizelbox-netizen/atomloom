package broker

// This capability can only create a distinct virtual test account and fund it
// once with the application's existing default. It has no order/close API and
// cannot select or fund an existing account. It is never used by strategy code.
import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/russianinvestments/invest-api-go-sdk/investgo"
	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"github.com/russianinvestments/invest-api-go-sdk/retry"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"
)

const SandboxTestAccountFundingRUB = sandboxPayInRub

const sandboxServicePrefix = "/tinkoff.public.invest.api.contract.v1.SandboxService/"

var testAccountRPCSequence = [...]string{
	"GetSandboxAccounts", "OpenSandboxAccount", "GetSandboxAccounts",
	"GetSandboxPositions", "GetSandboxOrders", "SandboxPayIn",
	"GetSandboxPositions", "GetSandboxOrders",
}

type SandboxProvisionEvent struct {
	Phase      string    `json:"phase"`
	At         time.Time `json:"at"`
	AccountID  string    `json:"accountId,omitempty"`
	FundingRUB int64     `json:"fundingRUB"`
}

type SandboxProvisionRPC struct {
	Method         string `json:"method"`
	ResponseSHA256 string `json:"responseSHA256"`
}

type SandboxProvisionResult struct {
	Schema          string                `json:"schema"`
	Environment     string                `json:"environment"`
	Endpoint        string                `json:"endpoint"`
	StartedAt       time.Time             `json:"startedAt"`
	FinishedAt      time.Time             `json:"finishedAt"`
	AccountID       string                `json:"accountId,omitempty"`
	Ready           bool                  `json:"ready"`
	Created         bool                  `json:"created"`
	Funded          bool                  `json:"funded"`
	Uncertain       bool                  `json:"uncertain"`
	CreateAttempts  int                   `json:"createAttempts"`
	FundingAttempts int                   `json:"fundingAttempts"`
	FundingRUB      int64                 `json:"fundingRUB"`
	RPCAttempts     int                   `json:"rpcAttempts"`
	RPCs            []SandboxProvisionRPC `json:"rpcs"`
	Failure         string                `json:"failure,omitempty"`
	// Preparing a virtual account never permits an order or real trading.
	ExecutionAuthorized bool `json:"executionAuthorized"`
	LiveApproved        bool `json:"liveApproved"`
}

type SandboxTestAccountClient struct {
	conn  grpc.ClientConnInterface
	close func() error
	mu    sync.Mutex
	used  bool
}

// No endpoint/account/funding selectors exist. The nonempty sentinel prevents
// the SDK's automatic account discovery/creation during connection setup.
func NewSandboxTestAccountClient(ctx context.Context, token string) (*SandboxTestAccountClient, error) {
	if ctx == nil || ctx.Err() != nil || strings.TrimSpace(token) == "" {
		return nil, fmt.Errorf("Sandbox test connection requires an active context and credential")
	}
	c, err := investgo.NewClient(ctx, investgo.Config{Token: token, EndPoint: EndpointSandbox,
		AccountId: sdkConnectionAccount(""), AppName: "tradertip-sandbox-functional-test",
		DisableAllRetry: true, DisableResourceExhaustedRetry: true}, sdkLogger{})
	if err != nil {
		return nil, fmt.Errorf("Sandbox test connection unavailable")
	}
	return &SandboxTestAccountClient{conn: c.Conn, close: c.Conn.Close}, nil
}

func (c *SandboxTestAccountClient) Close() error {
	if c == nil || c.close == nil {
		return nil
	}
	return c.close()
}

type testAccountConnection struct {
	conn  grpc.ClientConnInterface
	calls int
	bytes int
	rpcs  []SandboxProvisionRPC
}

func (c *testAccountConnection) Invoke(ctx context.Context, method string, request, reply any, options ...grpc.CallOption) error {
	if ctx == nil || ctx.Err() != nil || c.conn == nil || c.calls >= len(testAccountRPCSequence) ||
		method != sandboxServicePrefix+testAccountRPCSequence[c.calls] {
		return fmt.Errorf("Sandbox provisioning RPC sequence denied")
	}
	response, ok := reply.(proto.Message)
	if !ok {
		return fmt.Errorf("Sandbox provisioning response unavailable")
	}
	c.calls++ // Never roll this back after a failed or uncertain invocation.
	ctx, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	options = append(options, grpc.MaxCallRecvMsgSize(8<<20))
	if err := c.conn.Invoke(ctx, method, request, reply, options...); err != nil || ctx.Err() != nil {
		return fmt.Errorf("Sandbox provisioning RPC failed")
	}
	if !response.ProtoReflect().IsValid() || proto.Size(response) > 8<<20 {
		return fmt.Errorf("Sandbox provisioning response invalid")
	}
	raw, err := (proto.MarshalOptions{Deterministic: true}).Marshal(response)
	if err != nil || c.bytes+len(raw) > 16<<20 {
		return fmt.Errorf("Sandbox provisioning response budget exhausted")
	}
	c.bytes += len(raw)
	c.rpcs = append(c.rpcs, SandboxProvisionRPC{method, fmt.Sprintf("%x", sha256.Sum256(raw))})
	return nil
}

func (*testAccountConnection) NewStream(context.Context, *grpc.StreamDesc, string, ...grpc.CallOption) (grpc.ClientStream, error) {
	return nil, fmt.Errorf("Sandbox provisioning streams denied")
}

func provisionAccountIDs(r *pb.GetAccountsResponse) (map[string]bool, error) {
	if r == nil {
		return nil, fmt.Errorf("account response unavailable")
	}
	ids := map[string]bool{}
	for _, a := range r.Accounts {
		if a == nil || a.Id == "" {
			return nil, fmt.Errorf("invalid account identity")
		}
		if _, exists := ids[a.Id]; exists {
			return nil, fmt.Errorf("duplicate account identity")
		}
		if _, known := pb.AccountStatus_name[int32(a.Status)]; !known || a.Status == pb.AccountStatus_ACCOUNT_STATUS_UNSPECIFIED {
			return nil, fmt.Errorf("unknown account status")
		}
		ids[a.Id] = a.Status == pb.AccountStatus_ACCOUNT_STATUS_OPEN
	}
	return ids, nil
}

func emptyTestAccount(r *pb.PositionsResponse, account string, want int64) bool {
	if r == nil || r.AccountId != account || r.LimitsLoadingInProgress || len(r.Securities) != 0 || len(r.Futures) != 0 || len(r.Options) != 0 {
		return false
	}
	if len(r.Money) == 0 {
		return want == 0 && len(r.Blocked) == 0
	}
	if len(r.Money) != 1 || r.Money[0] == nil || r.Money[0].Currency != "rub" || r.Money[0].Units != want || r.Money[0].Nano != 0 {
		return false
	}
	if len(r.Blocked) > 1 {
		return false
	}
	return len(r.Blocked) == 0 || r.Blocked[0] != nil && r.Blocked[0].Currency == "rub" && r.Blocked[0].Units == 0 && r.Blocked[0].Nano == 0
}

// The recorder must synchronously persist events before effects and after their
// acknowledgements. A recorder failure stops the workflow, including funding.
// Any uncertain mutation blocks a repeat; this object supports one attempt only.
func (c *SandboxTestAccountClient) Prepare(ctx context.Context, record func(SandboxProvisionEvent) error) (result SandboxProvisionResult, err error) {
	result = SandboxProvisionResult{Schema: "sandbox-test-account-v1", Environment: "SANDBOX", Endpoint: EndpointSandbox,
		StartedAt: time.Now().UTC(), FundingRUB: SandboxTestAccountFundingRUB, RPCs: []SandboxProvisionRPC{}}
	defer func() { result.FinishedAt = time.Now().UTC() }()
	fail := func(code string) (SandboxProvisionResult, error) {
		result.Failure = code
		return result, fmt.Errorf("Sandbox provisioning: %s", code)
	}
	if c == nil || ctx == nil || ctx.Err() != nil || record == nil || c.conn == nil {
		return fail("active_context_connection_and_durable_recorder_required")
	}
	if !c.mu.TryLock() {
		return fail("provisioning_busy")
	}
	defer c.mu.Unlock()
	if c.used {
		return fail("attempt_already_used")
	}
	c.used = true
	ctx, stop := context.WithTimeout(ctx, 30*time.Second)
	defer stop()
	transport := &testAccountConnection{conn: c.conn}
	defer func() { result.RPCAttempts = transport.calls; result.RPCs = transport.rpcs }()
	svc := pb.NewSandboxServiceClient(transport)
	save := func(phase string) error {
		return record(SandboxProvisionEvent{Phase: phase, At: time.Now().UTC(), AccountID: result.AccountID, FundingRUB: SandboxTestAccountFundingRUB})
	}
	before, e := svc.GetSandboxAccounts(ctx, &pb.GetAccountsRequest{}, retry.WithMax(0))
	old, e2 := provisionAccountIDs(before)
	if e != nil || e2 != nil {
		return fail("initial_accounts_unavailable_or_invalid")
	}
	if e = save("CREATE_PREPARED"); e != nil {
		return fail("create_intent_not_durable")
	}
	if ctx.Err() != nil {
		return fail("cancelled_before_create")
	}
	name := "tradertip isolated functional test"
	result.CreateAttempts = 1
	created, e := svc.OpenSandboxAccount(ctx, &pb.OpenSandboxAccountRequest{Name: &name}, retry.WithMax(0))
	if e != nil || created == nil {
		result.Uncertain = true
		return fail("create_outcome_uncertain")
	}
	id, parseErr := uuid.Parse(created.AccountId)
	_, existed := old[created.AccountId]
	if parseErr != nil || id == uuid.Nil || id.String() != created.AccountId || existed {
		result.Uncertain = true
		return fail("created_account_identity_not_new")
	}
	// Never persist an unvalidated server string as an account ID.
	result.AccountID = created.AccountId
	result.Created = true
	if e = save("CREATE_ACKNOWLEDGED"); e != nil {
		return fail("create_ack_not_durable")
	}
	after, e := svc.GetSandboxAccounts(ctx, &pb.GetAccountsRequest{}, retry.WithMax(0))
	ids, e2 := provisionAccountIDs(after)
	if e != nil || e2 != nil || !ids[result.AccountID] {
		return fail("created_account_not_confirmed_open")
	}
	positions, e := svc.GetSandboxPositions(ctx, &pb.PositionsRequest{AccountId: result.AccountID}, retry.WithMax(0))
	if e != nil || !emptyTestAccount(positions, result.AccountID, 0) {
		return fail("new_account_not_confirmed_empty")
	}
	orders, e := svc.GetSandboxOrders(ctx, &pb.GetOrdersRequest{AccountId: result.AccountID}, retry.WithMax(0))
	if e != nil || orders == nil || len(orders.Orders) != 0 {
		return fail("new_account_orders_not_empty_or_unknown")
	}
	if e = save("FUND_PREPARED"); e != nil {
		return fail("fund_intent_not_durable")
	}
	if ctx.Err() != nil {
		return fail("cancelled_before_funding")
	}
	result.FundingAttempts = 1
	funded, e := svc.SandboxPayIn(ctx, &pb.SandboxPayInRequest{AccountId: result.AccountID, Amount: &pb.MoneyValue{Currency: "rub", Units: SandboxTestAccountFundingRUB}}, retry.WithMax(0))
	if e != nil || funded == nil || funded.Balance == nil || funded.Balance.Currency != "rub" || funded.Balance.Units != SandboxTestAccountFundingRUB || funded.Balance.Nano != 0 {
		result.Uncertain = true
		return fail("funding_outcome_uncertain_or_unexpected")
	}
	result.Funded = true
	if e = save("FUND_ACKNOWLEDGED"); e != nil {
		return fail("fund_ack_not_durable")
	}
	positions, e = svc.GetSandboxPositions(ctx, &pb.PositionsRequest{AccountId: result.AccountID}, retry.WithMax(0))
	if e != nil || !emptyTestAccount(positions, result.AccountID, SandboxTestAccountFundingRUB) {
		return fail("funded_cash_or_exposure_unreconciled")
	}
	orders, e = svc.GetSandboxOrders(ctx, &pb.GetOrdersRequest{AccountId: result.AccountID}, retry.WithMax(0))
	if e != nil || orders == nil || len(orders.Orders) != 0 {
		return fail("funded_account_orders_not_empty_or_unknown")
	}
	if ctx.Err() != nil {
		return fail("provision_observation_expired")
	}
	if e = save("READY"); e != nil {
		return fail("ready_evidence_not_durable")
	}
	if ctx.Err() != nil {
		return fail("provision_observation_expired")
	}
	result.Ready = true
	return result, nil
}

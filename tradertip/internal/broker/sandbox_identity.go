package broker

// Identity preflight deliberately observes no prices, portfolio, orders or P&L.
// It can be used while an independent market experiment is still sealed.
import (
	"context"
	"crypto/sha256"
	"fmt"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"
)

const sandboxAccountsMethod = "/tinkoff.public.invest.api.contract.v1.SandboxService/GetSandboxAccounts"

type SandboxIdentity struct {
	Schema              string    `json:"schema"`
	Environment         string    `json:"environment"`
	Endpoint            string    `json:"endpoint"`
	AccountIDSHA256     string    `json:"accountIdSHA256"`
	StartedAt           time.Time `json:"startedAt"`
	FinishedAt          time.Time `json:"finishedAt"`
	ChecksPassed        bool      `json:"checksPassed"`
	Failure             string    `json:"failure,omitempty"`
	ReadOnly            bool      `json:"readOnly"`
	Decision            string    `json:"decision"`
	ExecutionAuthorized bool      `json:"executionAuthorized"`
	LiveApproved        bool      `json:"liveApproved"`
	RPCAttempts         int       `json:"rpcAttempts"`
	ResponseSHA256      string    `json:"responseSHA256,omitempty"`
}

type sandboxIdentityConnection struct {
	conn     grpc.ClientConnInterface
	attempts int
	digest   string
}

func (c *sandboxIdentityConnection) Invoke(ctx context.Context, method string, request, reply any, options ...grpc.CallOption) error {
	if ctx == nil || ctx.Err() != nil || c.conn == nil || method != sandboxAccountsMethod || c.attempts != 0 {
		return fmt.Errorf("identity probe RPC denied")
	}
	response, ok := reply.(proto.Message)
	if !ok {
		return fmt.Errorf("identity probe response unavailable")
	}
	c.attempts++
	ctx, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	options = append(options, grpc.MaxCallRecvMsgSize(8<<20))
	if err := c.conn.Invoke(ctx, method, request, reply, options...); err != nil || ctx.Err() != nil {
		return fmt.Errorf("identity probe read failed")
	}
	if !response.ProtoReflect().IsValid() || proto.Size(response) > 8<<20 {
		return fmt.Errorf("identity probe response invalid")
	}
	raw, err := (proto.MarshalOptions{Deterministic: true}).Marshal(response)
	if err != nil {
		return fmt.Errorf("identity probe response encoding failed")
	}
	// Retain a reproducible digest, never other account IDs or their names.
	c.digest = fmt.Sprintf("%x", sha256.Sum256(raw))
	return nil
}

func (*sandboxIdentityConnection) NewStream(context.Context, *grpc.StreamDesc, string, ...grpc.CallOption) (grpc.ClientStream, error) {
	return nil, fmt.Errorf("identity probe streams denied")
}

func (c *EvidenceClient) ReadSandboxIdentity(parent context.Context) (result SandboxIdentity, err error) {
	result = SandboxIdentity{Schema: "sandbox-identity-v1", Environment: "SANDBOX", Endpoint: EndpointSandbox,
		StartedAt: time.Now().UTC(), ReadOnly: true, Decision: "NO_TRADE"}
	defer func() { result.FinishedAt = time.Now().UTC() }()
	fail := func(code string) (SandboxIdentity, error) {
		result.Failure = code
		return result, fmt.Errorf("sandbox identity: %s", code)
	}
	if c == nil || c.reader == nil || c.conn == nil || !c.reader.sandbox || c.reader.accID == "" {
		return fail("sandbox_reader_required")
	}
	result.AccountIDSHA256 = fmt.Sprintf("%x", sha256.Sum256([]byte(c.reader.accID)))
	if parent == nil || parent.Err() != nil {
		return fail("read_context_unavailable")
	}
	transport := &sandboxIdentityConnection{conn: c.conn}
	defer func() { result.RPCAttempts, result.ResponseSHA256 = transport.attempts, transport.digest }()
	r := &Tinkoff{lifetime: parent, sandbox: true, reads: newBrokerReadAccess(transport, true), limiter: c.reader.limiter}
	accounts, readErr := r.AccountsContext(parent)
	if readErr != nil {
		return fail("account_list_unavailable_or_invalid")
	}
	for _, account := range accounts {
		if account.ID == c.reader.accID {
			if parent.Err() != nil {
				return fail("read_context_unavailable")
			}
			result.ChecksPassed = true
			return result, nil
		}
	}
	return fail("selected_account_not_open")
}

package broker

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Raw responses are observations, not a reconstructed historical opening
// balance. Operation IDs and fees may change: each capture is kept separately.
type EvidenceDocument struct {
	Kind        string          `json:"kind"`
	RequestedAt time.Time       `json:"requestedAt"`
	ReceivedAt  time.Time       `json:"receivedAt"`
	Request     json.RawMessage `json:"request"`
	Response    json.RawMessage `json:"response"`
}

type AccountEvidence struct {
	Version        int                `json:"version"`
	AccountID      string             `json:"accountId"`
	Environment    string             `json:"environment"`
	From           time.Time          `json:"from"`
	To             time.Time          `json:"to"`
	StartedAt      time.Time          `json:"startedAt"`
	FinishedAt     time.Time          `json:"finishedAt"`
	Complete       bool               `json:"complete"`          // all requested pages observed, not proof of historical completeness
	FeesFinal      bool               `json:"feesFinal"`         // never inferred from a successful read
	AtomicSnapshot bool               `json:"atomicSnapshot"`    // API endpoints are separate
	Failure        string             `json:"failure,omitempty"` // bounded code, never an RPC error containing request metadata
	Documents      []EvidenceDocument `json:"documents"`
}

type EvidenceReader interface {
	ReadAccountEvidence(context.Context, time.Time, time.Time) (AccountEvidence, error)
}

type evidenceReads struct {
	operations func(context.Context, *pb.GetOperationsByCursorRequest) (*pb.GetOperationsByCursorResponse, error)
	portfolio  func(context.Context, *pb.PortfolioRequest) (*pb.PortfolioResponse, error)
	positions  func(context.Context, *pb.PositionsRequest) (*pb.PositionsResponse, error)
}

func newEvidenceReads(conn grpc.ClientConnInterface, sandbox bool) evidenceReads {
	if sandbox {
		c := pb.NewSandboxServiceClient(conn)
		return evidenceReads{
			operations: func(ctx context.Context, r *pb.GetOperationsByCursorRequest) (*pb.GetOperationsByCursorResponse, error) {
				return c.GetSandboxOperationsByCursor(ctx, r)
			},
			portfolio: func(ctx context.Context, r *pb.PortfolioRequest) (*pb.PortfolioResponse, error) {
				return c.GetSandboxPortfolio(ctx, r)
			},
			positions: func(ctx context.Context, r *pb.PositionsRequest) (*pb.PositionsResponse, error) {
				return c.GetSandboxPositions(ctx, r)
			},
		}
	}
	c := pb.NewOperationsServiceClient(conn)
	return evidenceReads{
		operations: func(ctx context.Context, r *pb.GetOperationsByCursorRequest) (*pb.GetOperationsByCursorResponse, error) {
			return c.GetOperationsByCursor(ctx, r)
		},
		portfolio: func(ctx context.Context, r *pb.PortfolioRequest) (*pb.PortfolioResponse, error) {
			return c.GetPortfolio(ctx, r)
		},
		positions: func(ctx context.Context, r *pb.PositionsRequest) (*pb.PositionsResponse, error) {
			return c.GetPositions(ctx, r)
		},
	}
}

// Only generated read RPCs are reachable here. No convenience SDK operation
// capable of opening, funding, closing an account or changing an order is used.
func (t *Tinkoff) ReadAccountEvidence(ctx context.Context, from, to time.Time) (result AccountEvidence, err error) {
	result = AccountEvidence{Version: 1, From: from.UTC(), To: to.UTC(), StartedAt: time.Now().UTC(), Documents: []EvidenceDocument{}}
	defer func() { result.FinishedAt = time.Now().UTC() }()
	fail := func(code string) (AccountEvidence, error) {
		result.Failure = code
		return result, fmt.Errorf("account evidence: %s", code)
	}
	if t == nil || t.accID == "" || t.evidenceReads.operations == nil || t.evidenceReads.positions == nil || t.evidenceReads.portfolio == nil {
		return fail("reader_unavailable")
	}
	result.AccountID = t.accID
	result.Environment = "LIVE_READ_ONLY"
	if t.sandbox {
		result.Environment = "SANDBOX"
	}
	if from.IsZero() || !to.After(from) || to.Sub(from) > 31*24*time.Hour || to.After(time.Now().Add(time.Second)) {
		return fail("invalid_period_maximum_31_days")
	}
	ctx, cancel, contextErr := t.operationContextWithin(ctx, 90*time.Second)
	if contextErr != nil {
		return fail("reader_context_unavailable")
	}
	defer cancel()
	totalBytes := 0
	capture := func(kind string, request proto.Message, call func(context.Context) (proto.Message, error)) (proto.Message, error) {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("deadline_or_cancelled")
		}
		if err := t.waitRateLimit(ctx); err != nil {
			return nil, fmt.Errorf("rate_limit_deadline")
		}
		at := time.Now().UTC()
		callCtx, stop := context.WithTimeout(ctx, 5*time.Second)
		defer stop()
		response, err := call(callCtx)
		if err != nil {
			return nil, fmt.Errorf("read_rpc_failed")
		}
		if callCtx.Err() != nil {
			return nil, fmt.Errorf("read_rpc_deadline")
		}
		if response == nil || !response.ProtoReflect().IsValid() {
			return nil, fmt.Errorf("empty_response")
		}
		raw, err := protojson.Marshal(response)
		if err != nil {
			return nil, fmt.Errorf("response_encoding_failed")
		}
		requestRaw, err := protojson.Marshal(request)
		if err != nil {
			return nil, fmt.Errorf("request_encoding_failed")
		}
		if len(raw) > 8<<20 || totalBytes+len(raw) > 64<<20 {
			return nil, fmt.Errorf("capture_byte_budget_exhausted")
		}
		totalBytes += len(raw)
		result.Documents = append(result.Documents, EvidenceDocument{Kind: kind, RequestedAt: at, ReceivedAt: time.Now().UTC(), Request: requestRaw, Response: raw})
		return response, nil
	}
	snapshot := func(label string) error {
		currency := pb.PortfolioRequest_RUB
		pr := &pb.PortfolioRequest{AccountId: t.accID, Currency: &currency}
		value, err := capture("portfolio_"+label, pr, func(ctx context.Context) (proto.Message, error) { return t.evidenceReads.portfolio(ctx, pr) })
		if err != nil {
			return err
		}
		if value.(*pb.PortfolioResponse).AccountId != t.accID {
			return fmt.Errorf("portfolio_account_mismatch")
		}
		ps := &pb.PositionsRequest{AccountId: t.accID}
		value, err = capture("positions_"+label, ps, func(ctx context.Context) (proto.Message, error) { return t.evidenceReads.positions(ctx, ps) })
		if err != nil {
			return err
		}
		positions := value.(*pb.PositionsResponse)
		if positions.AccountId != "" && positions.AccountId != t.accID {
			return fmt.Errorf("positions_account_mismatch")
		}
		if positions.LimitsLoadingInProgress {
			return fmt.Errorf("position_limits_loading")
		}
		return nil
	}
	if err := snapshot("before"); err != nil {
		return fail(err.Error())
	}
	limit := int32(500)
	without := false
	cursor := ""
	seenCursors := map[string]bool{"": true}
	seenIDs := map[string]bool{}
	finished := false
	for page := 0; page < 20; page++ {
		req := &pb.GetOperationsByCursorRequest{AccountId: t.accID, From: timestamppb.New(from), To: timestamppb.New(to), Limit: &limit,
			WithoutCommissions: &without, WithoutTrades: &without, WithoutOvernights: &without}
		if cursor != "" {
			value := cursor
			req.Cursor = &value
		}
		value, err := capture("operations", req, func(ctx context.Context) (proto.Message, error) { return t.evidenceReads.operations(ctx, req) })
		if err != nil {
			return fail(err.Error())
		}
		response := value.(*pb.GetOperationsByCursorResponse)
		if len(response.Items) > int(limit) {
			return fail("operation_page_exceeds_limit")
		}
		for _, op := range response.Items {
			if op == nil || op.Id == "" || seenIDs[op.Id] || op.Date == nil || op.Date.CheckValid() != nil {
				return fail("invalid_or_duplicate_operation")
			}
			if op.BrokerAccountId != t.accID {
				return fail("operation_account_unverified")
			}
			if op.Date.AsTime().Before(from) || op.Date.AsTime().After(to) {
				return fail("operation_outside_requested_period")
			}
			seenIDs[op.Id] = true
		}
		if !response.HasNext {
			finished = true
			break
		}
		if response.NextCursor == "" || seenCursors[response.NextCursor] {
			return fail("pagination_did_not_advance")
		}
		cursor = response.NextCursor
		seenCursors[cursor] = true
	}
	if !finished {
		return fail("operation_page_budget_exhausted")
	}
	if err := snapshot("after"); err != nil {
		return fail(err.Error())
	}
	result.Complete = true
	return result, nil
}

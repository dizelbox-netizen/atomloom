package broker

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type evidenceConn struct {
	methods []string
	account string
	at      time.Time
	page    int
}

func (c *evidenceConn) Invoke(ctx context.Context, method string, args, reply any, _ ...grpc.CallOption) error {
	c.methods = append(c.methods, method)
	deadline, ok := ctx.Deadline()
	if !ok || time.Until(deadline) > 5*time.Second {
		return errors.New("missing bounded deadline")
	}
	switch req := args.(type) {
	case *pb.PortfolioRequest:
		if req.AccountId != c.account {
			return errors.New("wrong account")
		}
		proto.Merge(reply.(*pb.PortfolioResponse), &pb.PortfolioResponse{AccountId: c.account})
	case *pb.PositionsRequest:
		if req.AccountId != c.account {
			return errors.New("wrong account")
		}
	case *pb.GetOperationsByCursorRequest:
		if req.AccountId != c.account || req.GetLimit() != 500 || req.State != nil || len(req.OperationTypes) != 0 || req.GetWithoutCommissions() || req.GetWithoutTrades() || req.GetWithoutOvernights() {
			return errors.New("history narrowed or fees/trades omitted")
		}
		c.page++
		r := &pb.GetOperationsByCursorResponse{Items: []*pb.OperationItem{{Id: fmt.Sprintf("operation-%d", c.page), BrokerAccountId: c.account, Date: timestamppb.New(c.at)}}}
		if c.page == 1 {
			r.HasNext = true
			r.NextCursor = "next"
		} else if req.GetCursor() != "next" {
			return errors.New("wrong cursor")
		}
		proto.Merge(reply.(*pb.GetOperationsByCursorResponse), r)
	default:
		return errors.New("mutation RPC or unexpected call")
	}
	return ctx.Err()
}
func (*evidenceConn) NewStream(context.Context, *grpc.StreamDesc, string, ...grpc.CallOption) (grpc.ClientStream, error) {
	return nil, errors.New("stream not allowed")
}

func evidenceFixture() (*Tinkoff, time.Time, time.Time) {
	to := time.Now().UTC()
	from := to.Add(-24 * time.Hour)
	b := &Tinkoff{accID: "fixture", sandbox: true}
	b.evidenceReads = evidenceReads{
		operations: func(context.Context, *pb.GetOperationsByCursorRequest) (*pb.GetOperationsByCursorResponse, error) {
			return &pb.GetOperationsByCursorResponse{Items: []*pb.OperationItem{{Id: "op", BrokerAccountId: "fixture", Date: timestamppb.New(from.Add(time.Hour))}}}, nil
		},
		portfolio: func(context.Context, *pb.PortfolioRequest) (*pb.PortfolioResponse, error) {
			return &pb.PortfolioResponse{AccountId: "fixture"}, nil
		},
		positions: func(context.Context, *pb.PositionsRequest) (*pb.PositionsResponse, error) {
			return &pb.PositionsResponse{}, nil
		},
	}
	return b, from, to
}

func TestEvidenceUsesOnlyCorrectEnvironmentReadRPCsAndFullPagination(t *testing.T) {
	for _, sandbox := range []bool{true, false} {
		b, from, to := evidenceFixture()
		c := &evidenceConn{account: b.accID, at: from.Add(time.Hour)}
		b.sandbox = sandbox
		b.evidenceReads = newEvidenceReads(c, sandbox)
		r, err := b.ReadAccountEvidence(context.Background(), from, to)
		if err != nil || !r.Complete || r.AtomicSnapshot || r.FeesFinal || len(r.Documents) != 6 || c.page != 2 {
			t.Fatalf("bad capture %+v %v", r, err)
		}
		for _, m := range c.methods {
			if !strings.Contains(m, "/Get") || strings.Contains(m, "Post") {
				t.Fatal("non-read RPC", m)
			}
			if strings.Contains(m, "SandboxService") != sandbox {
				t.Fatal("wrong environment", m)
			}
		}
	}
}

func TestEvidenceRetainsPartialHistoryOnErrorsAndDoesNotExposeRPCErrors(t *testing.T) {
	b, from, to := evidenceFixture()
	calls := 0
	b.evidenceReads.operations = func(context.Context, *pb.GetOperationsByCursorRequest) (*pb.GetOperationsByCursorResponse, error) {
		calls++
		if calls == 1 {
			return &pb.GetOperationsByCursorResponse{HasNext: true, NextCursor: "next"}, nil
		}
		return nil, errors.New("private RPC metadata must not escape")
	}
	r, err := b.ReadAccountEvidence(context.Background(), from, to)
	if err == nil || r.Complete || r.Failure != "read_rpc_failed" || len(r.Documents) != 3 || calls != 2 {
		t.Fatal("partial failure hidden", r, err)
	}
	if strings.Contains(err.Error(), "private") {
		t.Fatal("RPC details exposed")
	}
}

func TestEvidenceRejectsForeignPositionSnapshotBeforeOrAfterHistory(t *testing.T) {
	for _, failAt := range []int{1, 2} {
		t.Run(fmt.Sprint(failAt), func(t *testing.T) {
			b, from, to := evidenceFixture()
			calls := 0
			b.evidenceReads.positions = func(context.Context, *pb.PositionsRequest) (*pb.PositionsResponse, error) {
				calls++
				account := b.accID
				if calls == failAt {
					account = "foreign"
				}
				return &pb.PositionsResponse{AccountId: account}, nil
			}
			r, err := b.ReadAccountEvidence(context.Background(), from, to)
			wantDocuments := 2
			if failAt == 2 {
				wantDocuments = 5
			}
			if err == nil || r.Complete || r.Failure != "positions_account_mismatch" ||
				len(r.Documents) != wantDocuments || calls != failAt {
				t.Fatalf("foreign reply treated as complete or not retained: %+v %v", r, err)
			}
		})
	}
}

func TestEvidenceStopsOnMalformedPagesAndBudget(t *testing.T) {
	for _, kind := range []string{"cursor", "duplicate", "wrong account", "missing time", "outside period", "budget", "nil"} {
		t.Run(kind, func(t *testing.T) {
			b, from, to := evidenceFixture()
			calls := 0
			b.evidenceReads.operations = func(context.Context, *pb.GetOperationsByCursorRequest) (*pb.GetOperationsByCursorResponse, error) {
				calls++
				r := &pb.GetOperationsByCursorResponse{HasNext: true, NextCursor: fmt.Sprint(calls), Items: []*pb.OperationItem{{Id: fmt.Sprint(calls), BrokerAccountId: b.accID, Date: timestamppb.New(from)}}}
				switch kind {
				case "cursor":
					r.NextCursor = ""
				case "duplicate":
					r.Items[0].Id = "same"
				case "wrong account":
					r.Items[0].BrokerAccountId = "other"
				case "missing time":
					r.Items[0].Date = nil
				case "outside period":
					r.Items[0].Date = timestamppb.New(from.Add(-time.Second))
				case "nil":
					return nil, nil
				}
				return r, nil
			}
			r, err := b.ReadAccountEvidence(context.Background(), from, to)
			if err == nil || r.Complete || r.Failure == "" || calls > 20 {
				t.Fatal("unbounded/invalid capture accepted", kind, r, err)
			}
			if kind == "budget" && (calls != 20 || r.Failure != "operation_page_budget_exhausted") {
				t.Fatal(r.Failure, calls)
			}
		})
	}
}

func TestEvidenceInvalidPeriodAndCancelledContextDoNotRead(t *testing.T) {
	b, from, to := evidenceFixture()
	calls := 0
	b.evidenceReads.portfolio = func(context.Context, *pb.PortfolioRequest) (*pb.PortfolioResponse, error) {
		calls++
		return nil, errors.New("unexpected")
	}
	for _, start := range []time.Time{time.Time{}, to, from.Add(-31 * 24 * time.Hour)} {
		if _, err := b.ReadAccountEvidence(context.Background(), start, to); err == nil {
			t.Fatal("invalid period accepted")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := b.ReadAccountEvidence(ctx, from, to); err == nil || calls != 0 {
		t.Fatal("cancelled capture made a call", err, calls)
	}
}

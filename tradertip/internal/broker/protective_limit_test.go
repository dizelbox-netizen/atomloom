package broker

import (
	"context"
	"math"
	"testing"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func protectiveBandFixture(now time.Time) *pb.GetOrderBookResponse {
	return &pb.GetOrderBookResponse{Figi: "LSRG-FIXTURE", Depth: 1, OrderbookTs: timestamppb.New(now), LimitDown: &pb.Quotation{Units: 772, Nano: 600000000}, LimitUp: &pb.Quotation{Units: 1082}}
}

func TestProtectivePriceBandHandCalculatedLimits(t *testing.T) {
	now := time.Now()
	info := figiInfo{Figi: "LSRG-FIXTURE", Lot: 1, MinStep: .2, Currency: "rub"}
	for _, tc := range []struct {
		name          string
		minimum, want float64
		mutate        func(*pb.GetOrderBookResponse)
	}{
		{"observed lower band", 727.6664, 772.6, nil},
		{"preserve tighter sell minimum", 800.01, 800.2, nil},
		{"off-grid lower rounds up", 700, 772.8, func(b *pb.GetOrderBookResponse) { b.LimitDown.Nano = 610000000 }},
		{"upper inclusive", 1082, 1082, nil},
		{"above upper", 1082.01, 0, nil},
		{"no tick in band", 700, 0, func(b *pb.GetOrderBookResponse) {
			b.LimitDown.Nano = 610000000
			b.LimitUp = &pb.Quotation{Units: 772, Nano: 750000000}
		}},
		{"invalid minimum", math.NaN(), 0, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := protectiveBandFixture(now)
			if tc.mutate != nil {
				tc.mutate(b)
			}
			got, err := protectiveSellLimit(info, tc.minimum, b, now)
			if tc.want == 0 {
				if err == nil {
					t.Fatal("invalid limit became executable", got)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatal("wrong tick/bound", got, tc.want, err)
			}
		})
	}
}

func TestProtectivePriceBandUnknownOrStaleDataCannotAuthorizeLimit(t *testing.T) {
	now := time.Now()
	info := figiInfo{Figi: "LSRG-FIXTURE", Lot: 1, MinStep: .2}
	for name, change := range map[string]func(*pb.GetOrderBookResponse){
		"wrong instrument": func(b *pb.GetOrderBookResponse) { b.Figi = "OTHER" },
		"wrong depth":      func(b *pb.GetOrderBookResponse) { b.Depth = 2 },
		"missing clock":    func(b *pb.GetOrderBookResponse) { b.OrderbookTs = nil },
		"stale": func(b *pb.GetOrderBookResponse) {
			b.OrderbookTs = timestamppb.New(now.Add(-EntryQuoteTTL - time.Nanosecond))
		},
		"future":             func(b *pb.GetOrderBookResponse) { b.OrderbookTs = timestamppb.New(now.Add(2 * time.Second)) },
		"missing lower":      func(b *pb.GetOrderBookResponse) { b.LimitDown = nil },
		"missing upper":      func(b *pb.GetOrderBookResponse) { b.LimitUp = nil },
		"noncanonical lower": func(b *pb.GetOrderBookResponse) { b.LimitDown.Nano = -1 },
		"inverted":           func(b *pb.GetOrderBookResponse) { b.LimitDown.Units = 2000 },
	} {
		t.Run(name, func(t *testing.T) {
			b := protectiveBandFixture(now)
			change(b)
			if price, err := protectiveSellLimit(info, 700, b, now); err == nil || price != 0 {
				t.Fatal("unknown band became a price", price, err)
			}
		})
	}
	if _, err := protectiveSellLimit(info, 700, nil, now); err == nil {
		t.Fatal("missing book accepted")
	}
}

func TestProtectivePriceBandExactNanoBounds(t *testing.T) {
	now := time.Now()
	b := protectiveBandFixture(now)
	b.LimitDown = &pb.Quotation{Units: 1, Nano: 1}
	b.LimitUp = &pb.Quotation{Units: 1, Nano: 2}
	i := figiInfo{Figi: b.Figi, MinStep: .000000001}
	if got, err := protectiveSellLimit(i, 1, b, now); err != nil || got != 1.000000001 {
		t.Fatal("nano bound lost", got, err)
	}
	b.LimitDown = &pb.Quotation{Units: 9007199254740990, Nano: 1}
	b.LimitUp = &pb.Quotation{Units: 9007199254740990, Nano: 2}
	if got, err := protectiveSellLimit(i, 1, b, now); err == nil || got != 0 {
		t.Fatal("unrepresentable float intent crossed exact lower bound", got, err)
	}
}

func TestProtectivePriceBandUsesReadOnlyNativeContext(t *testing.T) {
	calls := 0
	b := &Tinkoff{figis: map[string]figiInfo{"LSRG": {Figi: "LSRG-FIXTURE", Lot: 1, MinStep: .2}}, reads: brokerReadAccess{book: func(ctx context.Context, r *pb.GetOrderBookRequest) (*pb.GetOrderBookResponse, error) {
		calls++
		if _, ok := ctx.Deadline(); !ok || r.GetInstrumentId() != "LSRG-FIXTURE" || r.Depth != 1 {
			t.Fatal("unbounded or wrong read")
		}
		return proto.Clone(protectiveBandFixture(time.Now())).(*pb.GetOrderBookResponse), nil
	}}}
	got, err := b.ProtectiveSellLimitContext(context.Background(), "LSRG", 727.6664)
	if err != nil || got != 772.6 || calls != 1 {
		t.Fatal(got, calls, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := b.ProtectiveSellLimitContext(ctx, "LSRG", 700); err == nil || calls != 1 {
		t.Fatal("cancelled planning reached an RPC")
	}
}

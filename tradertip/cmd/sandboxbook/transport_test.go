package main

import (
	"context"
	"encoding/json"
	"net"
	"testing"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type fixtureMarket struct {
	pb.UnimplementedMarketDataServiceServer
}

func (fixtureMarket) GetOrderBook(_ context.Context, request *pb.GetOrderBookRequest) (*pb.GetOrderBookResponse, error) {
	return &pb.GetOrderBookResponse{
		Figi: request.GetInstrumentId(), InstrumentUid: "fixture-uid", Depth: request.Depth, OrderbookTs: timestamppb.Now(),
		Bids: []*pb.Order{{Price: &pb.Quotation{Units: 98, Nano: 10000000}, Quantity: 2}},
		Asks: []*pb.Order{{Price: &pb.Quotation{Units: 99}, Quantity: 3}},
	}, nil
}

func TestWireBookRetainsIDsPriceAndDepth(t *testing.T) {
	cfg := testPlan(t)
	listener := bufconn.Listen(1 << 20)
	server := grpc.NewServer()
	pb.RegisterMarketDataServiceServer(server, fixtureMarket{})
	go server.Serve(listener)
	t.Cleanup(server.Stop)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	conn, err := grpc.DialContext(ctx, "passthrough:///fixture", grpc.WithBlock(), grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return listener.Dial() }))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var received event
	if err := sample(ctx, cfg, 0, pb.NewMarketDataServiceClient(conn).GetOrderBook, func(v any) error {
		received = v.(event)
		return nil
	}); err != nil || received.Document == nil {
		t.Fatal("missing native response", err)
	}
	var body struct {
		Figi, InstrumentUid, OrderbookTs string
		Bids                             []struct {
			Quantity string
			Price    struct {
				Units string
				Nano  int32
			}
		}
	}
	if err := json.Unmarshal(received.Document.Response, &body); err != nil || body.Figi != cfg.FIGI ||
		body.InstrumentUid != "fixture-uid" || body.OrderbookTs == "" || len(body.Bids) != 1 || body.Bids[0].Quantity != "2" ||
		body.Bids[0].Price.Units != "98" || body.Bids[0].Price.Nano != 10000000 {
		t.Fatal("wire identity, exchange clock, price or size lost")
	}
}

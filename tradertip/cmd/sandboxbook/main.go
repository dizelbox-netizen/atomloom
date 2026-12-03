// sandboxbook samples only the Level 1 market-data method in the registered window.
package main

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/encoding/protojson"
	"tradertip/internal/broker"
)

//go:embed pilot.json
var protocol []byte

type plan struct {
	ID              string
	Endpoint        string
	FIGI            string
	FirstSlot       time.Time
	Slots           int
	IntervalSeconds int
	TimeoutSeconds  int
}

type readBook func(context.Context, *pb.GetOrderBookRequest, ...grpc.CallOption) (*pb.GetOrderBookResponse, error)

type event struct {
	Slot     int                      `json:"slot"`
	State    string                   `json:"state"`
	At       time.Time                `json:"at"`
	Document *broker.EvidenceDocument `json:"document,omitempty"`
}

func wait(ctx context.Context, deadline time.Time) error {
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ctx.Err()
	}
}

func sample(ctx context.Context, cfg plan, number int, get readBook, write func(any) error) error {
	slot := cfg.FirstSlot.Add(time.Duration(number*cfg.IntervalSeconds) * time.Second)
	cutoff := slot.Add(time.Duration(cfg.TimeoutSeconds) * time.Second)
	started := time.Now().UTC()
	if err := ctx.Err(); err != nil {
		return err
	}
	if started.Before(slot) {
		return errors.New("sample scheduled in the future")
	}
	if !started.Before(cutoff) {
		return write(event{Slot: number, State: "MISSED", At: started})
	}
	request := &pb.GetOrderBookRequest{InstrumentId: &cfg.FIGI, Depth: 1}
	input, err := protojson.Marshal(request)
	if err != nil {
		return err
	}
	if err := write(event{Slot: number, State: "STARTED", At: started}); err != nil {
		return err
	}
	call, cancel := context.WithDeadline(ctx, cutoff)
	defer cancel()
	if err := call.Err(); err != nil {
		return write(event{Slot: number, State: "FAILED", At: time.Now().UTC()})
	}
	response, rpcErr := get(call, request, grpc.MaxCallRecvMsgSize(64<<10))
	received := time.Now().UTC()
	if rpcErr != nil || response == nil || call.Err() != nil || !received.Before(cutoff) {
		return write(event{Slot: number, State: "FAILED", At: received})
	}
	raw, err := protojson.Marshal(response)
	if err != nil {
		return err
	}
	doc := broker.EvidenceDocument{Kind: "/tinkoff.public.invest.api.contract.v1.MarketDataService/GetOrderBook",
		RequestedAt: started, ReceivedAt: received, Request: input, Response: raw}
	return write(event{Slot: number, State: "RECEIVED", At: received, Document: &doc})
}

func collectionWindow(cfg plan, now time.Time) bool {
	end := cfg.FirstSlot.Add(time.Duration((cfg.Slots-1)*cfg.IntervalSeconds+cfg.TimeoutSeconds) * time.Second)
	return !now.Before(cfg.FirstSlot.Add(-time.Minute)) && now.Before(end)
}

func parsePlan(raw []byte) (plan, error) {
	var cfg plan
	if err := json.Unmarshal(raw, &cfg); err != nil || cfg.Endpoint != broker.EndpointSandbox || cfg.FIGI == "" || cfg.Slots < 1 ||
		cfg.Slots > 61 || cfg.TimeoutSeconds < 1 || cfg.TimeoutSeconds >= cfg.IntervalSeconds || cfg.IntervalSeconds > 60 {
		return plan{}, errors.New("invalid pilot configuration")
	}
	return cfg, nil
}

func record(ctx context.Context, declaration []byte, output string, get readBook) error {
	cfg, err := parsePlan(declaration)
	if err != nil {
		return err
	}
	if !collectionWindow(cfg, time.Now()) {
		return errors.New("outside registered collection window")
	}
	file, err := os.OpenFile(output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return errors.New("new output file required")
	}
	defer file.Close()
	digest := sha256.New()
	enc := json.NewEncoder(io.MultiWriter(file, digest))
	write := func(value any) error {
		if err := enc.Encode(value); err != nil {
			return err
		}
		return file.Sync()
	}
	if err := write(map[string]string{"schema": "sandbox-book-v1", "protocolSHA256": fmt.Sprintf("%x", sha256.Sum256(declaration))}); err != nil {
		return err
	}
	for i := 0; i < cfg.Slots; i++ {
		if err := wait(ctx, cfg.FirstSlot.Add(time.Duration(i*cfg.IntervalSeconds)*time.Second)); err != nil {
			return err
		}
		if err := sample(ctx, cfg, i, get, write); err != nil {
			return err
		}
	}
	// Publish a digest only after every recorded event has reached disk.
	seal, err := os.OpenFile(output+".sha256", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return errors.New("cannot publish archive digest")
	}
	defer seal.Close()
	if _, err := fmt.Fprintf(seal, "%x\n", digest.Sum(nil)); err != nil {
		return err
	}
	return seal.Sync()
}

func run(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("sandboxbook", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	output := flags.String("output", "", "new JSONL archive")
	if err := flags.Parse(args); err != nil || *output == "" || flags.NArg() != 0 {
		return errors.New("usage: sandboxbook --output NEW.jsonl")
	}
	cfg, err := parsePlan(protocol)
	if err != nil {
		return err
	}
	if !collectionWindow(cfg, time.Now()) {
		return errors.New("outside registered collection window")
	}
	token := os.Getenv("TINKOFF_TOKEN")
	if token == "" {
		return errors.New("sandbox market-data credential unavailable")
	}
	// A direct TLS channel avoids account autodiscovery and order services.
	conn, err := grpc.Dial(cfg.Endpoint, grpc.WithTransportCredentials(credentials.NewClientTLSFromCert(nil, "")), grpc.WithDisableRetry())
	if err != nil {
		return errors.New("sandbox market-data channel unavailable")
	}
	defer conn.Close()
	authorized := metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+token)
	return record(authorized, protocol, *output, pb.NewMarketDataServiceClient(conn).GetOrderBook)
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

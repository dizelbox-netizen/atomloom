package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/timestamppb"
	"tradertip/internal/broker"
)

func testPlan(t *testing.T) plan {
	t.Helper()
	var cfg plan
	if err := json.Unmarshal(protocol, &cfg); err != nil || cfg.FIGI != "BBG000QF1Q17" || cfg.Endpoint != broker.EndpointSandbox {
		t.Fatal("invalid pilot")
	}
	cfg.FirstSlot, cfg.Slots = time.Now().Add(-time.Millisecond), 1
	return cfg
}

func TestSamplerArchivesReadOnlyLevelOne(t *testing.T) {
	cfg := testPlan(t)
	path := filepath.Join(t.TempDir(), "books.jsonl")
	var calls int
	read := func(ctx context.Context, r *pb.GetOrderBookRequest, _ ...grpc.CallOption) (*pb.GetOrderBookResponse, error) {
		calls++
		deadline, ok := ctx.Deadline()
		if !ok || !deadline.Equal(cfg.FirstSlot.Add(4*time.Second)) || r.GetInstrumentId() != cfg.FIGI || r.Depth != 1 {
			t.Fatal("unexpected request or timeout")
		}
		return &pb.GetOrderBookResponse{Figi: cfg.FIGI, Depth: 1, OrderbookTs: timestamppb.Now()}, nil
	}
	declaration, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := record(context.Background(), declaration, path, read); err != nil {
		t.Fatal(err)
	}
	if err := record(context.Background(), declaration, path, read); err == nil || calls != 1 {
		t.Fatal("archive reused or request repeated")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.Split(bytes.TrimSpace(raw), []byte("\n"))
	seal, err := os.ReadFile(path + ".sha256")
	if err != nil || string(seal) != fmt.Sprintf("%x\n", sha256.Sum256(raw)) {
		t.Fatal("completed archive digest missing or invalid")
	}
	var head map[string]string
	var begin, end event
	if len(lines) != 3 || json.Unmarshal(lines[0], &head) != nil || json.Unmarshal(lines[1], &begin) != nil || json.Unmarshal(lines[2], &end) != nil {
		t.Fatal("incomplete capture")
	}
	if head["protocolSHA256"] != fmt.Sprintf("%x", sha256.Sum256(declaration)) || begin.State != "STARTED" || end.State != "RECEIVED" || end.Document == nil ||
		end.Document.ReceivedAt.Before(end.Document.RequestedAt) || !end.Document.RequestedAt.Equal(begin.At) || !end.Document.ReceivedAt.Equal(end.At) {
		t.Fatal("bad archive clocks")
	}
}

func TestMissedFailedAndInterruptedReads(t *testing.T) {
	for _, tc := range []struct {
		name   string
		states []string
		calls  int
	}{
		{"missed", []string{"MISSED"}, 0},
		{"cancelBefore", nil, 0},
		{"cancelInFlight", []string{"STARTED", "FAILED"}, 1},
		{"rpcError", []string{"STARTED", "FAILED"}, 1},
		{"storageFailure", []string{"STARTED"}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := testPlan(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tc.name == "missed" {
				cfg.FirstSlot = cfg.FirstSlot.Add(-time.Minute)
			}
			if tc.name == "cancelBefore" {
				cancel()
			}
			calls := 0
			var states []string
			read := func(context.Context, *pb.GetOrderBookRequest, ...grpc.CallOption) (*pb.GetOrderBookResponse, error) {
				calls++
				if tc.name == "cancelInFlight" {
					cancel()
					return &pb.GetOrderBookResponse{}, nil
				}
				return nil, errors.New("private RPC detail")
			}
			err := sample(ctx, cfg, 0, read, func(value any) error {
				states = append(states, value.(event).State)
				if tc.name == "storageFailure" {
					return errors.New("storage")
				}
				return nil
			})
			if (err != nil) != (tc.name == "storageFailure" || tc.name == "cancelBefore") || !reflect.DeepEqual(states, tc.states) || calls != tc.calls {
				t.Fatalf("states=%v calls=%d err=%v", states, calls, err)
			}
		})
	}
}

func TestRejectExpiredWindowAndCancelledWait(t *testing.T) {
	cfg := testPlan(t)
	cfg.FirstSlot = cfg.FirstSlot.Add(-time.Hour)
	dest := filepath.Join(t.TempDir(), "absent.jsonl")
	declaration, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := record(context.Background(), declaration, dest, nil); err == nil {
		t.Fatal("old window accepted")
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatal("created archive outside window")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := wait(ctx, time.Now().Add(time.Hour)); !errors.Is(err, context.Canceled) {
		t.Fatal("wait ignored cancellation")
	}
}

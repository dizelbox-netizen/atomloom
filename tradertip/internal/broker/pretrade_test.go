package broker

import (
	"errors"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"testing"
	"time"
)

func TestLiveBlockedBeforeAnyNetworkCall(t *testing.T) {
	for _, b := range []*Tinkoff{{}, {liveAuthorized: true}, {liveCapitalLimit: 10000}} {
		if _, err := b.Buy("SBER", 10, 100); err == nil {
			t.Fatal("unauthorised live order accepted")
		}
	}
}
func TestOrderRejectsFractionalLotsBeforeSubmission(t *testing.T) {
	b := &Tinkoff{sandbox: true, figis: map[string]figiInfo{"A": {Lot: 10, Figi: "A"}}}
	if _, err := b.Buy("A", 11, 100); err == nil {
		t.Fatal("quantity silently rounded to a lot")
	}
}
func TestUncertainTransportAndKnownRejections(t *testing.T) {
	for _, err := range []error{status.Error(codes.DeadlineExceeded, "timeout"), status.Error(codes.Unavailable, "transport"), errors.New("EOF")} {
		if !uncertainSubmission(err) {
			t.Fatal("uncertain request eligible for fresh resubmission")
		}
	}
	if uncertainSubmission(status.Error(codes.InvalidArgument, "invalid lot")) {
		t.Fatal("definite rejection misclassified")
	}
	b := &Tinkoff{sandbox: true, uncertainOrder: "stable-id"}
	_, err := b.Buy("A", 1, 100)
	var unknown *UncertainExecutionError
	if !errors.As(err, &unknown) || unknown.RequestID != "stable-id" {
		t.Fatal("request identity lost")
	}
}
func TestLiveEntryQuoteRequiresExchangeTimestamp(t *testing.T) {
	now := time.Now()
	q := Quote{Bid: 100, Ask: 100.1, At: now}
	if !validEntryQuote(q, now) {
		t.Fatal("fresh quote rejected")
	}
	for _, at := range []time.Time{{}, now.Add(-3 * time.Minute), now.Add(time.Minute)} {
		q.At = at
		if validEntryQuote(q, now) {
			t.Fatal("stale/future quote accepted")
		}
	}
}

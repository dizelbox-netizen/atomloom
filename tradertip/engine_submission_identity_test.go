package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"tradertip/internal/broker"
)

func TestSubmissionIntentUsesBrokerCompatibleID(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	request, err := e.beginSubmission(Action{Ticker: "A", IsBuy: true, Shares: 10}, 100)
	if err != nil {
		t.Fatal(err)
	}
	id := request.RequestID
	parsed, err := uuid.Parse(id)
	if err != nil || parsed == uuid.Nil || parsed.String() != id {
		t.Fatalf("durable ID cannot identify the broker request: %q (%v)", id, err)
	}
}

func readSubmissionEvents(t *testing.T, path string) []submissionEvent {
	t.Helper()
	f, err := os.Open(path + ".submissions.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var events []submissionEvent
	s := bufio.NewScanner(f)
	for s.Scan() {
		var ev submissionEvent
		if err := json.Unmarshal(s.Bytes(), &ev); err != nil {
			t.Fatal(err)
		}
		events = append(events, ev)
	}
	if err := s.Err(); err != nil {
		t.Fatal(err)
	}
	return events
}

// Its legacy Buy/Sell methods count accidental fallback calls. SubmitOrder reads
// the durable journal from disk before it produces any simulated broker effect.
type identityBroker struct {
	fakeBroker
	t        *testing.T
	path     string
	requests []broker.OrderRequest
	outcome  string
}

func (b *identityBroker) MarketOrderSupported() bool { return true }

func (b *identityBroker) SubmitOrder(r broker.OrderRequest) (*broker.Order, error) {
	events := readSubmissionEvents(b.t, b.path)
	if len(events) == 0 {
		b.t.Fatal("broker reached before durable intent")
	}
	ev := events[len(events)-1]
	if ev.Version != 1 || ev.Done || !ev.BrokerBound || ev.Request == nil || *ev.Request != r || ev.ID != r.RequestID {
		b.t.Fatalf("persisted request differs from broker input: %+v vs %+v", ev, r)
	}
	b.requests = append(b.requests, r)
	switch b.outcome {
	case "checkpoint failure":
		// Fail after the broker has received the request, not during preflight.
		// Preflight now durably reserves the attempt budget. Retain that valid
		// checkpoint before injecting a failure at the post-response write.
		if _, err := os.Stat(b.path); err == nil {
			if err := os.Rename(b.path, b.path+".before-failure"); err != nil {
				b.t.Fatal(err)
			}
		}
		if err := os.Mkdir(b.path, 0700); err != nil {
			b.t.Fatal(err)
		}
	case "crash":
		panic("simulated crash after broker acceptance")
	case "timeout":
		return nil, &broker.UncertainExecutionError{RequestID: r.RequestID, Cause: errors.New("timeout")}
	case "rejected":
		return nil, errors.New("definite simulated broker rejection")
	}
	return &broker.Order{ID: "exchange-" + r.RequestID, Ticker: r.Ticker, IsBuy: r.IsBuy, Shares: r.Shares, Price: r.Limit, Status: broker.StatusWorking}, nil
}

func TestSubmissionPersistsExactRequestBeforeBrokerCall(t *testing.T) {
	for _, buy := range []bool{true, false} {
		path := filepath.Join(t.TempDir(), "engine.json")
		b := &identityBroker{t: t, path: path}
		e := recoveryEngine(t, path, b, nil)
		if !buy {
			e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100}
		}
		a := Action{Ticker: "A", IsBuy: buy, Shares: 5, Price: 101}
		if err := e.place(context.Background(), a, nil); err != nil {
			t.Fatal(err)
		}
		if len(b.requests) != 1 || b.buys+b.sells != 0 {
			t.Fatal("client ID path was bypassed")
		}
		r := b.requests[0]
		if r.Ticker != a.Ticker || r.Shares != a.Shares || r.IsBuy != a.IsBuy || r.Limit != a.Price {
			t.Fatalf("intent changed: %+v", r)
		}
		events := readSubmissionEvents(t, path)
		if len(events) != 2 || !events[1].Done || events[1].ID != r.RequestID || events[1].BrokerOrderID != "exchange-"+r.RequestID {
			t.Fatalf("completion is unbound: %+v", events)
		}
		restored := recoveryEngine(t, path, b, nil)
		restored.restoreSubmissions()
		if len(restored.accountingIssues) != 0 {
			t.Fatal("settled journal created uncertainty", restored.accountingIssues)
		}
	}
}

func TestSubmissionMarketExitPersistsZeroBrokerPrice(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &identityBroker{t: t, path: path}
	e := recoveryEngine(t, path, b, nil)
	e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100}
	e.prevPrice["A"] = 100
	if err := e.place(context.Background(), Action{Ticker: "A", Shares: 5, Price: 0}, nil); err != nil {
		t.Fatal(err)
	}
	if len(b.requests) != 1 || b.requests[0].Limit != 0 {
		t.Fatal("accounting estimate replaced the market request", b.requests)
	}
}

func TestSubmissionDefiniteFailureIsDifferentFromCheckpointFailure(t *testing.T) {
	for _, kind := range []string{"rejected", "checkpoint failure"} {
		t.Run(kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "engine.json")
			b := &identityBroker{t: t, path: path, outcome: kind}
			e := recoveryEngine(t, path, b, nil)
			if err := e.place(context.Background(), Action{Ticker: "A", IsBuy: true, Shares: 5, Price: 100}, nil); err == nil {
				t.Fatal("failure was hidden")
			}
			if len(b.requests) != 1 {
				t.Fatal("expected one attempt")
			}
			events := readSubmissionEvents(t, path)
			if kind == "rejected" {
				if len(events) != 2 || !events[1].Done || events[1].BrokerOrderID != "" {
					t.Fatalf("definite rejection stayed pending: %+v", events)
				}
			} else if len(events) != 1 || events[0].Done {
				t.Fatalf("uncommitted checkpoint was acknowledged: %+v", events)
			}
			r := recoveryEngine(t, path, b, nil)
			r.restoreSubmissions()
			if r.uncertainTickers["A"] != (kind == "checkpoint failure") {
				t.Fatalf("incorrect recovery: %+v", r.uncertainTickers)
			}
		})
	}
}

func TestSubmissionCrashOrTimeoutRetainsBrokerIdentityAndBlocksRetry(t *testing.T) {
	for _, kind := range []string{"crash", "timeout"} {
		t.Run(kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "engine.json")
			b := &identityBroker{t: t, path: path, outcome: kind}
			e := recoveryEngine(t, path, b, nil)
			a := Action{Ticker: "A", IsBuy: true, Shares: 5, Price: 100}
			crashed := false
			func() {
				defer func() {
					if p := recover(); p != nil {
						if p != "simulated crash after broker acceptance" {
							panic(p)
						}
						crashed = true
					}
				}()
				err := e.place(context.Background(), a, nil)
				if kind == "timeout" {
					var unknown *broker.UncertainExecutionError
					if !errors.As(err, &unknown) {
						t.Fatalf("uncertainty lost: %v", err)
					}
				}
			}()
			if (kind == "crash") != crashed {
				t.Fatal("crash fixture did not execute")
			}
			if len(b.requests) != 1 {
				t.Fatal("wrong submission count")
			}
			events := readSubmissionEvents(t, path)
			if len(events) != 1 || events[0].Done || events[0].ID != b.requests[0].RequestID {
				t.Fatal("pending identity lost")
			}
			freshBroker := &identityBroker{t: t, path: path}
			r := recoveryEngine(t, path, freshBroker, nil)
			r.RestoreState()
			if !r.uncertainTickers["A"] {
				t.Fatal("restart lost pending request")
			}
			if err := r.place(context.Background(), a, nil); err == nil || len(freshBroker.requests) != 0 {
				t.Fatalf("restart sent a new request: %v", err)
			}
		})
	}
}

func TestSubmissionRequiresDurableJournalBeforeBrokerCall(t *testing.T) {
	for _, kind := range []string{"missing path", "unwritable intent"} {
		t.Run(kind, func(t *testing.T) {
			path := ""
			if kind == "unwritable intent" {
				path = filepath.Join(t.TempDir(), "engine.json")
				if err := os.Mkdir(path+".submissions.jsonl", 0700); err != nil {
					t.Fatal(err)
				}
			}
			b := &identityBroker{t: t, path: path}
			e := recoveryEngine(t, path, b, nil)
			if err := e.place(context.Background(), Action{Ticker: "A", IsBuy: true, Shares: 5, Price: 100}, nil); err == nil || len(b.requests) != 0 || b.buys+b.sells != 0 {
				t.Fatalf("sent without durable journal: %v", err)
			}
		})
	}
}

func TestSubmissionLegacyJournalRemainsReadable(t *testing.T) {
	for _, done := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "engine.json")
		start := submissionEvent{ID: "submission-legacy", Ticker: "A", At: time.Now()}
		if err := appendAccountingJSON(path+".submissions.jsonl", start); err != nil {
			t.Fatal(err)
		}
		if done {
			start.Done = true
			if err := appendAccountingJSON(path+".submissions.jsonl", start); err != nil {
				t.Fatal(err)
			}
		}
		e := recoveryEngine(t, path, &fakeBroker{}, nil)
		e.restoreSubmissions()
		if e.uncertainTickers["*"] || e.uncertainTickers["A"] == done {
			t.Fatalf("legacy recovery changed: %+v", e.uncertainTickers)
		}
	}
}

func TestSubmissionCorruptJournalBlocksEvenReductionAfterRestart(t *testing.T) {
	for _, kind := range []string{"wrong ticker", "truncated", "future version", "wrong request ID", "missing payload", "reused identity"} {
		t.Run(kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "engine.json")
			b := &identityBroker{t: t, path: path}
			e := recoveryEngine(t, path, b, nil)
			request, err := e.beginSubmission(Action{Ticker: "A", IsBuy: true, Shares: 5}, 100)
			if err != nil {
				t.Fatal(err)
			}
			event := submissionEvent{Version: 1, ID: request.RequestID, Ticker: "A", Request: &request, BrokerBound: true, At: time.Now()}
			switch kind {
			case "wrong ticker":
				event.Ticker = "B"
				event.Request = nil
				event.BrokerBound = false
				event.Done = true
			case "future version":
				event.Version = 99
			case "wrong request ID":
				request.RequestID = uuid.NewString()
			case "missing payload":
				event.Request = nil
			case "truncated":
				f, err := os.OpenFile(path+".submissions.jsonl", os.O_APPEND|os.O_WRONLY, 0600)
				if err != nil {
					t.Fatal(err)
				}
				_, err = f.WriteString("{\"id\":")
				closeErr := f.Close()
				if err != nil || closeErr != nil {
					t.Fatal(err, closeErr)
				}
			}
			if kind != "truncated" {
				if err := appendAccountingJSON(path+".submissions.jsonl", event); err != nil {
					t.Fatal(err)
				}
			}
			r := recoveryEngine(t, path, b, nil)
			r.RestoreState()
			r.ledger["A"] = &ledgerPos{qty: 10, avg: 100}
			if !r.uncertainTickers["*"] || r.checkAccountingOrder(Action{Ticker: "A", Shares: 5}) == nil {
				t.Fatal("unknown outstanding orders allowed reduction")
			}
			// The global uncertainty is durable independently of a checkpoint.
			r2 := recoveryEngine(t, path, b, nil)
			r2.restoreAccountingHolds()
			r2.ledger["A"] = &ledgerPos{qty: 10, avg: 100}
			if r2.checkAccountingOrder(Action{Ticker: "A", Shares: 5}) == nil {
				t.Fatal("global uncertainty did not survive restart")
			}
		})
	}
}

func TestSubmissionCompletionCannotEraseAnotherIntent(t *testing.T) {
	for _, kind := range []string{"wrong ticker", "orphan completion", "duplicate completion"} {
		t.Run(kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "engine.json")
			e := recoveryEngine(t, path, &fakeBroker{}, nil)
			id := "legacy-intent"
			if kind != "orphan completion" {
				if err := appendAccountingJSON(path+".submissions.jsonl", submissionEvent{ID: id, Ticker: "A", At: time.Now()}); err != nil {
					t.Fatal(err)
				}
			}
			ticker := "A"
			if kind == "wrong ticker" {
				ticker = "B"
			}
			done := submissionEvent{ID: id, Ticker: ticker, Done: true, At: time.Now()}
			if err := appendAccountingJSON(path+".submissions.jsonl", done); err != nil {
				t.Fatal(err)
			}
			if kind == "duplicate completion" {
				if err := appendAccountingJSON(path+".submissions.jsonl", done); err != nil {
					t.Fatal(err)
				}
			}
			e.restoreSubmissions()
			if len(e.accountingIssues) == 0 {
				t.Fatal("invalid completion accepted as a fully settled journal")
			}
		})
	}
}

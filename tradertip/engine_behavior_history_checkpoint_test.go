package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"tradertip/internal/behavior"
	"tradertip/internal/datacenter"
	"tradertip/internal/moex"
)

type behaviorCheckpointTransport func(*http.Request) (*http.Response, error)

func (f behaviorCheckpointTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestBehaviorHistoryCheckpointRestoresFirstCycle(t *testing.T) {
	at := behNow()
	stocks := []Stock{{Ticker: "SBER"}}
	account := filepath.Join(t.TempDir(), "engine.json")
	broker := &executionOriginBroker{workflowTestBroker: &workflowTestBroker{cash: 10_000}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	newSource := func(send behaviorCheckpointTransport) *sandboxTradingCandles {
		t.Helper()
		client, err := moex.NewUsingHTTPClient(&http.Client{Timeout: 2 * time.Second, Transport: send}, datacenter.RetryOpts{}, 30)
		if err != nil {
			t.Fatal(err)
		}
		return &sandboxTradingCandles{history: client}
	}
	newEngine := func(at time.Time) *Engine {
		e := recoveryEngine(t, "", broker, nil)
		e.statePath = account
		e.behHistory.clock = func() time.Time { return at }
		e.SetBehavior(map[string]*behavior.StockBehavior{"SBER": behaviorFixturePassport(at)})
		return e
	}
	var calls atomic.Int32
	var refreshMode atomic.Int32
	var refreshPath string
	source := newSource(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		if r.URL.Query().Get("interval") != "24" {
			return nil, errors.New("expected native daily candles")
		}
		mode := refreshMode.Load()
		if mode != 0 {
			if _, err := os.Stat(refreshPath); !os.IsNotExist(err) {
				t.Error("a restart during refresh could read an already superseded receipt")
			}
		}
		if mode == 1 {
			return nil, errors.New("daily source unavailable")
		}
		rows := [][]any{}
		if mode == 0 && r.URL.Query().Get("start") == "0" {
			for _, bar := range historyFixture(at, 20) {
				rows = append(rows, []any{bar.Open, bar.Close, bar.High, bar.Low, bar.Volume, bar.Begin.Format("2006-01-02 15:04:05")})
			}
		}
		raw, err := json.Marshal(map[string]any{"candles": map[string]any{
			"columns": []string{"open", "close", "high", "low", "volume", "begin"}, "data": rows,
		}})
		if err != nil {
			return nil, err
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(raw)), Request: r}, nil
	})

	first := newEngine(at)
	first.restoreBehaviorHistory(ctx, source, stocks, at)
	first.prefetchBehaviorHistory(ctx, source, stocks, at)
	waitHistory(t, &first.behHistory)
	before := first.behHistory.preparation(first.behConfigGeneration, at)["SBER"]
	if before.Issue != "" || before.Rows != 20 || calls.Load() == 0 {
		t.Fatalf("initial daily fetch failed: %+v, requests %d", before, calls.Load())
	}

	restartedAt := at.Add(time.Minute)
	restarted := newEngine(restartedAt)
	var unexpected atomic.Int32
	restartedSource := newSource(func(*http.Request) (*http.Response, error) {
		unexpected.Add(1)
		return nil, errors.New("unexpected request during restore")
	})
	restarted.restoreBehaviorHistory(ctx, restartedSource, stocks, restartedAt)
	if err := restarted.updateCycleBehavior(ctx, ctx, restartedSource, stocks, nil, restartedAt, 5); err != nil {
		t.Fatal(err)
	}
	if got := restarted.behaviorRuntimeAt(restartedAt)[0]; got.Issue != "behavior_current_day_closed_bar_missing" {
		t.Fatalf("a daily checkpoint must still require a current closed candle: %+v", got)
	}
	primary := map[string][]moex.Candle{"SBER": behaviorFixtureBars(restartedAt, 1, 103)}
	if err := restarted.updateCycleBehavior(ctx, ctx, restartedSource, stocks, primary, restartedAt, 5); err != nil {
		t.Fatal(err)
	}
	waitHistory(t, &restarted.behHistory)
	after := restarted.behaviorRuntimeAt(restartedAt)[0]
	if after.Status != "CONTEXT_READY" || after.Evidence == nil || after.contextIssue != "" || after.contextSnapshot == nil ||
		!reflect.DeepEqual(after.History, &before) || !after.Evidence.At.Equal(restartedAt) || unexpected.Load() != 0 || len(broker.requests) != 0 {
		t.Fatalf("refresh or context changed after reopening the same durable input: state=%s issue=%s requests=%d", after.Status, after.Issue, unexpected.Load())
	}

	refreshAt := at.Add(behaviorHistoryTTL - behaviorHistoryRefreshLead)
	first.behHistory.clock = func() time.Time { return refreshAt }
	refreshPath = filepath.Join(first.behHistory.checkpoint.dir, "SBER.json")
	refreshMode.Store(1)
	first.prefetchBehaviorHistory(ctx, source, stocks, refreshAt)
	waitHistory(t, &first.behHistory)
	if row, ok := first.behHistory.checkpoint.read("SBER", before.Source, before.MarketDay, refreshAt); !ok || !reflect.DeepEqual(row.info, before) {
		t.Fatalf("a transport failure may preserve the exact original unexpired receipt: %+v", row.info)
	}

	refreshAt = refreshAt.Add(behaviorHistoryRetry)
	refreshMode.Store(2)
	first.prefetchBehaviorHistory(ctx, source, stocks, refreshAt)
	waitHistory(t, &first.behHistory)
	if _, ok := first.behHistory.checkpoint.read("SBER", before.Source, before.MarketDay, refreshAt); ok {
		t.Fatal("a definitive invalid response resurrected the older history")
	}
	if got := first.behHistory.preparation(first.behConfigGeneration, refreshAt)["SBER"]; got.Issue != "behavior_history_empty" {
		t.Fatalf("invalid source outcome did not replace the old receipt: %+v", got)
	}
}

func TestBehaviorHistoryCheckpointRejectsInvalidReceipts(t *testing.T) {
	at := behNow()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const kind = "*main.sandboxTradingCandles"
	valid := validateBehaviorHistoryBars(kind, historyFixture(at, 20), at)
	valid.info.ObservedAt, valid.info.ValidUntil = at.UTC(), behaviorHistoryExpiry(at).UTC()
	store := &behaviorHistoryCheckpoint{dir: dir}
	path := filepath.Join(dir, "SBER.json")
	tests := []struct {
		name      string
		ticker    string
		readAt    time.Time
		edit      func(r *behaviorHistoryResult)
		corrupted bool
	}{
		{name: "expired", ticker: "SBER", readAt: valid.info.ValidUntil},
		{name: "day changed", ticker: "SBER", readAt: at.AddDate(0, 0, 1)},
		{name: "from future", ticker: "SBER", readAt: at.Add(-time.Second)},
		{name: "foreign ticker", ticker: "GAZP", readAt: at},
		{name: "foreign adapter", ticker: "SBER", readAt: at, edit: func(r *behaviorHistoryResult) { r.info.Source = "other" }},
		{name: "extended expiry", ticker: "SBER", readAt: at, edit: func(r *behaviorHistoryResult) { r.info.ValidUntil = r.info.ValidUntil.Add(time.Minute) }},
		{name: "changed payload", ticker: "SBER", readAt: at, corrupted: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			candidate := valid
			if test.edit != nil {
				test.edit(&candidate)
			}
			store.save(path, test.ticker, candidate)
			if test.corrupted {
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				mutated := bytes.Replace(raw, []byte(`"Open":100`), []byte(`"Open":101`), 1)
				if bytes.Equal(mutated, raw) {
					t.Fatal("fixture body was not changed")
				}
				if err := os.WriteFile(path, mutated, 0600); err != nil {
					t.Fatal(err)
				}
			}
			if _, ok := store.read("SBER", kind, behaviorMidnight(test.readAt).Format(time.DateOnly), test.readAt); ok {
				t.Fatal("unverified daily history was restored")
			}
		})
	}
}

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"tradertip/internal/filljournal"
	"tradertip/internal/trades"
)

// All inputs are synthetic. This helper declares an exact durable prefix; it
// never imports a trader's data or invokes the execution/accounting writer.
func orderHistoryFixture(t *testing.T, records ...fillJournalRecord) (*Engine, *fakeBroker, []byte) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "engine.json")
	var raw []byte
	for _, r := range records {
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		raw = append(append(raw, b...), '\n')
	}
	if err := os.WriteFile(path+".fills.jsonl", raw, 0600); err != nil {
		t.Fatal(err)
	}
	cursor := fillJournalCursor{Version: 1, Bytes: int64(len(raw)), SHA256: adaptiveSourceHash(raw)}
	st := engineStateJSON{AccountingVersion: 2, FillJournal: &cursor, SavedAt: time.Now().UTC()}
	b, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	br := &fakeBroker{}
	e := recoveryEngine(t, path, br, nil)
	return e, br, raw
}

func TestOrderHistoryHandCalculatedTotalsAndStates(t *testing.T) {
	a := evidenceRecord("full", 4, 4, 100, 400, 1, 1)
	b := evidenceRecord("full", 6, 10, 110, 1060, 2, 3)
	partial := evidenceRecord("partial", 3, 3, 90, 270, 0, 0)
	missing := evidenceRecord("missing", 6, 10, 110, 1060, 2, 3)
	over := evidenceRecord("over", 11, 11, 100, 1100, 1, 1)
	unknown := evidenceRecord("unknown", 10, 10, 100, 1000, 0, 0)
	unknown.FeeSource = "unknown"
	adjust1 := evidenceRecord("adjust", 4, 4, 100, 400, 1, 1)
	adjust2 := evidenceRecord("adjust", 6, 10, 100, 1000, -.5, .5)
	legacy := a
	legacy.Version, legacy.Order = 0, nil
	e, _, _ := orderHistoryFixture(t, a, partial, missing, over, unknown, adjust1, adjust2, b, legacy)
	v := e.recordedOrderHistory(context.Background())
	if v.Status != "ready" || len(v.Rows) != 6 || v.LegacyRecords != 1 || !v.ReadOnly {
		t.Fatalf("%+v", v)
	}
	rows := map[string]recordedOrderView{}
	for _, r := range v.Rows {
		rows[r.OrderID] = r
	}
	full := rows["full"]
	// 4*100+6*110=1060; 1060/10=106; 1+2=3 RUB.
	if full.FilledShares != 10 || full.AverageFillPrice != 106 || full.NotionalRUB != 1060 || full.ReportedCommissionRUB != 3 || !full.FeeConfirmed || full.RecordedDeltas != 2 || full.State != "full_recorded" || !full.ReadOnly {
		t.Fatalf("hand calculation: %+v", full)
	}
	if full.EntryDecisionID != "" || full.EntryStrategy != "" {
		t.Fatalf("old native record gained a decision: %+v", full)
	}
	if rows["partial"].State != "partial_recorded" || !rows["partial"].FeeConfirmed || rows["missing"].State != "incomplete_history" || rows["missing"].FeeConfirmed || rows["over"].State != "overfilled" || rows["unknown"].FeeConfirmed || rows["adjust"].FeeConfirmed || !strings.Contains(rows["adjust"].Issue, "fee_adjustment") {
		t.Fatalf("state or fee uncertainty lost: %+v", rows)
	}
}

func TestOrderHistoryRefusesConflictingDecisionsOnPartialFills(t *testing.T) {
	a := evidenceRecord("order", 4, 4, 100, 400, 1, 1)
	b := evidenceRecord("order", 6, 10, 100, 1000, 2, 3)
	for i, fill := range []*fillJournalRecord{&a, &b} {
		decision, err := trades.SealEntryDecision(trades.EntryDecision{
			Ticker: fill.Ticker, Buy: fill.Buy, ReferencePrice: fill.Price, At: a.At.Add(-time.Second),
			Strategy: "объёмы", Score: float64(i),
		})
		if err != nil {
			t.Fatal(err)
		}
		fill.Order.EntryDecision = decision
	}
	e, _, _ := orderHistoryFixture(t, a, b)
	if view := e.recordedOrderHistory(context.Background()); view.Status != "unavailable" ||
		view.Issue != "invalid_fill_history" || len(view.Rows) != 0 {
		t.Fatalf("conflicting decisions entered the history: %+v", view)
	}
}

func TestOrderHistoryRestartAfterTerminalPruningIsReadOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &partialThenFullBroker{}
	e := recoveryEngine(t, path, b, nil)
	if err := e.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100}, nil); err != nil {
		t.Fatal(err)
	}
	e.refreshWorking(context.Background())
	e.pruneOrders(time.Now().Add(pruneOrdersTTL + time.Hour))
	e.saveState()
	r := recoveryEngine(t, path, b, nil)
	r.RestoreState()
	if len(r.Orders()) != 0 {
		t.Fatal("terminal rows must not become execution pending")
	}
	paths := []string{path, path + ".fills.jsonl", path + ".holds.jsonl", path + ".submissions.jsonl"}
	before := map[string][]byte{}
	for _, p := range paths {
		before[p], _ = os.ReadFile(p)
	}
	stBefore, _ := LoadEngineState(path)
	var callbacks int
	r.onClosed = func(trades.Trade) { callbacks++ }
	for i := 0; i < 3; i++ {
		v := r.recordedOrderHistory(context.Background())
		if v.Status != "ready" || len(v.Rows) != 1 || v.Rows[0].FilledShares != 10 || v.Rows[0].AverageFillPrice != 100 {
			t.Fatalf("missing durable fill: %+v", v)
		}
	}
	for _, p := range paths {
		after, _ := os.ReadFile(p)
		if !bytes.Equal(before[p], after) {
			t.Fatal("history mutated", p)
		}
	}
	stAfter, _ := LoadEngineState(path)
	if !reflect.DeepEqual(stBefore, stAfter) || r.ledger["SBER"].qty != 10 || callbacks != 0 || len(r.Orders()) != 0 {
		t.Fatal("history replayed execution or learning")
	}
}

func TestOrderHistoryUsesDurablePrefixAndExcludesTail(t *testing.T) {
	e, _, raw := orderHistoryFixture(t, evidenceRecord("acknowledged", 4, 4, 100, 400, 1, 1))
	tail := []byte("unfinished or malformed unacknowledged data")
	f, err := os.OpenFile(e.statePath+".fills.jsonl", os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.Write(tail)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	e.fillCheckpoint.cursor = fillJournalCursor{Version: 1, Bytes: int64(len(raw) + len(tail)), SHA256: adaptiveSourceHash(append(raw, tail...))}
	e.fillCheckpoint.blocked = true
	v := e.recordedOrderHistory(context.Background())
	if v.Status != "ready" || len(v.Rows) != 1 || v.PrefixBytes != int64(len(raw)) || v.PrefixSHA256 != adaptiveSourceHash(raw) || v.BeyondCheckpointBytes != int64(len(tail)) || !v.RecoveryBlocked {
		t.Fatalf("in-flight cursor leaked into history: %+v", v)
	}
}

func TestOrderHistoryRejectsDamagedSourcesAndSameSizeCacheRewrite(t *testing.T) {
	for _, damage := range []string{"missing", "truncate", "rewrite", "symlink", "directory", "checkpoint symlink", "checkpoint corrupt", "checkpoint future"} {
		t.Run(damage, func(t *testing.T) {
			e, br, raw := orderHistoryFixture(t, evidenceRecord("acknowledged", 4, 4, 100, 400, 1, 1))
			if e.recordedOrderHistory(context.Background()).Status != "ready" {
				t.Fatal("fixture")
			}
			p := e.statePath + ".fills.jsonl"
			switch damage {
			case "missing":
				os.Remove(p)
			case "truncate":
				os.WriteFile(p, raw[:len(raw)-1], 0600)
			case "rewrite":
				os.WriteFile(p, bytes.Replace(raw, []byte(`"price":100`), []byte(`"price":101`), 1), 0600)
			case "symlink":
				target := filepath.Join(filepath.Dir(p), "other.jsonl")
				os.WriteFile(target, raw, 0600)
				os.Remove(p)
				os.Symlink(target, p)
			case "directory":
				os.Remove(p)
				os.Mkdir(p, 0700)
			case "checkpoint symlink":
				b, _ := os.ReadFile(e.statePath)
				target := e.statePath + ".copy"
				os.WriteFile(target, b, 0600)
				os.Remove(e.statePath)
				os.Symlink(target, e.statePath)
			case "checkpoint corrupt":
				os.WriteFile(e.statePath, []byte("{"), 0600)
			case "checkpoint future":
				b, _ := os.ReadFile(e.statePath)
				os.WriteFile(e.statePath, bytes.Replace(b, []byte(`"accountingVersion":2`), []byte(`"accountingVersion":9`), 1), 0600)
			}
			v := e.recordedOrderHistory(context.Background())
			if v.Status != "unavailable" || len(v.Rows) != 0 || br.buys+br.sells+br.cancels != 0 {
				t.Fatalf("damaged or cached history accepted: %+v", v)
			}
		})
	}
}

func TestOrderHistoryLegacyEmptyAndMalformedJournal(t *testing.T) {
	for _, kind := range []string{"legacy", "empty missing", "invalid record", "no checkpoint", "disabled"} {
		t.Run(kind, func(t *testing.T) {
			e, _, _ := orderHistoryFixture(t)
			want := "ready"
			switch kind {
			case "legacy":
				os.WriteFile(e.statePath, []byte(`{"accountingVersion":1}`), 0600)
				want = "unacknowledged"
			case "empty missing":
				os.Remove(e.statePath + ".fills.jsonl")
			case "no checkpoint":
				os.Remove(e.statePath)
				want = "unacknowledged"
			case "disabled":
				e.statePath = ""
				want = "disabled"
			case "invalid record":
				raw := []byte("{}\n")
				os.WriteFile(e.statePath+".fills.jsonl", raw, 0600)
				b, _ := json.Marshal(engineStateJSON{AccountingVersion: 2, FillJournal: &fillJournalCursor{Version: 1, Bytes: int64(len(raw)), SHA256: adaptiveSourceHash(raw)}})
				os.WriteFile(e.statePath, b, 0600)
				want = "unavailable"
			}
			if v := e.recordedOrderHistory(context.Background()); v.Status != want || len(v.Rows) != 0 {
				t.Fatalf("%+v", v)
			}
		})
	}
}

func TestOrderHistoryBoundedSortedAndCacheCopies(t *testing.T) {
	records := []fillJournalRecord{}
	for i := 0; i < 105; i++ {
		r := evidenceRecord(fmt.Sprintf("%03d", i), 4, 4, 100, 400, 1, 1)
		r.At = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		records = append(records, r)
	}
	e, _, _ := orderHistoryFixture(t, records...)
	v := e.recordedOrderHistory(context.Background())
	if !v.Truncated || v.TotalRecordedOrders != 105 || len(v.Rows) != 100 || v.Rows[0].OrderID != "000" || v.Rows[99].OrderID != "099" {
		t.Fatalf("%+v", v)
	}
	v.Rows[0].Ticker = "MUTATED"
	if e.recordedOrderHistory(context.Background()).Rows[0].Ticker == "MUTATED" {
		t.Fatal("cache exposed mutable aliases")
	}
}

func TestOrderHistoryPreservesMultipleIssuesAndFutureTime(t *testing.T) {
	a := evidenceRecord("missing-adjust", 4, 6, 100, 600, 1, 2)
	b := evidenceRecord("missing-adjust", 4, 10, 100, 1000, -.5, 1.5)
	b.At = time.Now().Add(time.Hour)
	e, _, _ := orderHistoryFixture(t, a, b)
	for i := 0; i < 2; i++ {
		v := e.recordedOrderHistory(context.Background())
		if v.Status != "ready" || v.Rows[0].FeeConfirmed || !strings.Contains(v.Rows[0].Issue, "missing_fill_prefix;fee_adjustment_requires_review;future_record_timestamp") {
			t.Fatalf("%+v", v)
		}
	}
}

func TestOrderHistoryCancellationAndExecutionLocks(t *testing.T) {
	e, _, _ := orderHistoryFixture(t, evidenceRecord("acknowledged", 4, 4, 100, 400, 1, 1))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if e.recordedOrderHistory(ctx).Issue != "request_canceled" {
		t.Fatal("canceled read accepted")
	}
	e.orderHistoryMu.Lock()
	ctx, cancel = context.WithTimeout(context.Background(), 20*time.Millisecond)
	if e.recordedOrderHistory(ctx).Issue != "request_canceled" {
		t.Fatal("wait not cancellable")
	}
	cancel()
	e.orderHistoryMu.Unlock()
	e.orderMu.Lock()
	e.fillMu.Lock()
	defer e.orderMu.Unlock()
	defer e.fillMu.Unlock()
	ctx, cancel = context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if v := e.recordedOrderHistory(ctx); v.Status != "ready" {
		t.Fatalf("history depends on execution locks: %+v", v)
	}
}

type historyActionContext struct {
	context.Context
	calls  int
	at     int
	action func()
}

func (c *historyActionContext) Err() error {
	c.calls++
	if c.calls == c.at {
		c.action()
	}
	return c.Context.Err()
}

func TestOrderHistoryAccountChangeAndCacheCancellation(t *testing.T) {
	e, _, _ := orderHistoryFixture(t, evidenceRecord("acknowledged", 4, 4, 100, 400, 1, 1))
	ctx := &historyActionContext{Context: context.Background(), at: 4, action: func() { e.mu.Lock(); e.statePath = ""; e.mu.Unlock() }}
	if v := e.recordedOrderHistory(ctx); v.Status != "unavailable" || v.Issue != "account_changed" {
		t.Fatalf("old account history: %+v", v)
	}
	e, _, _ = orderHistoryFixture(t, evidenceRecord("acknowledged", 4, 4, 100, 400, 1, 1))
	if e.recordedOrderHistory(context.Background()).Status != "ready" {
		t.Fatal("fixture")
	}
	parent, cancel := context.WithCancel(context.Background())
	defer cancel()
	ctx = &historyActionContext{Context: parent, at: 7, action: cancel}
	if v := e.recordedOrderHistory(ctx); v.Status != "unavailable" || v.Issue != "request_canceled" {
		t.Fatalf("cache ignored cancellation: %+v", v)
	}
}

func TestOrderHistoryAPICompatibilityAndNoMutationAuthority(t *testing.T) {
	e, br, _ := orderHistoryFixture(t, evidenceRecord("acknowledged", 4, 4, 100, 400, 1, 1))
	e.pending = []*PendingOrder{{ID: "current", Ticker: "A", Shares: 10, Price: 100, OrderID: "working", Status: statusWorking, Created: time.Now()}}
	d := &dashboard{eng: e, br: br}
	for _, damaged := range []bool{false, true} {
		if damaged {
			os.WriteFile(e.statePath+".fills.jsonl", []byte("broken"), 0600)
		}
		w := httptest.NewRecorder()
		d.apiOrdersHandler(w, httptest.NewRequest(http.MethodGet, "/api/orders", nil))
		var out ordersResp
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out.Orders) != 1 || out.Orders[0].ID != "current" || out.RecordedHistory == nil {
			t.Fatal(w.Body.String())
		}
		if (!damaged && out.RecordedHistory.Status != "ready") || (damaged && out.RecordedHistory.Status != "unavailable") {
			t.Fatal(w.Body.String())
		}
	}
	if e.Confirm(context.Background(), "history:acknowledged") == nil || e.CancelObservedContext(context.Background(), "history:acknowledged", "acknowledged", "") == nil {
		t.Fatal("display ID gained execution authority")
	}
	if br.buys+br.sells+br.cancels != 0 || len(e.pending) != 1 {
		t.Fatal("read-only history mutated broker or pending")
	}
}

func TestOrderHistoryPrefixBoundaryValidation(t *testing.T) {
	e, _, raw := orderHistoryFixture(t, evidenceRecord("acknowledged", 4, 4, 100, 400, 1, 1))
	good := fillJournalCursor{Version: 1, Bytes: int64(len(raw)), SHA256: adaptiveSourceHash(raw)}
	for _, bad := range []fillJournalCursor{{Version: 2, Bytes: good.Bytes, SHA256: good.SHA256}, {Version: 1, Bytes: -1, SHA256: good.SHA256}, {Version: 1, Bytes: 65 << 20, SHA256: good.SHA256}, {Version: 1, Bytes: good.Bytes, SHA256: "wrong"}} {
		if _, _, err := readOrderHistoryPrefix(context.Background(), e.statePath+".fills.jsonl", bad); err == nil {
			t.Fatal("bad source boundary accepted")
		}
	}
	// Parsing is independently strict even with a coherently declared hash.
	if _, err := filljournal.Parse(context.Background(), []byte("{}\n")); err == nil {
		t.Fatal("invalid record accepted")
	}
}

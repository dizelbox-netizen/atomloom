package main

// A display projection of acknowledged native fill bytes. Nothing here books a
// fill, creates PendingOrder, learns an outcome, contacts a broker or clears risk.
import (
	"context"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"tradertip/internal/filljournal"
)

const maxOrderHistoryRows = 100

type recordedOrderView struct {
	ID                    string    `json:"id"`
	ReadOnly              bool      `json:"readOnly"`
	OrderID               string    `json:"orderId"`
	Ticker                string    `json:"ticker"`
	IsBuy                 bool      `json:"isBuy"`
	RequestedShares       int       `json:"requestedShares"`
	FilledShares          int       `json:"filledShares"`
	AverageFillPrice      float64   `json:"averageFillPrice"`
	NotionalRUB           float64   `json:"notionalRUB"`
	ReportedCommissionRUB float64   `json:"reportedCommissionRUB"`
	FeeConfirmed          bool      `json:"feeConfirmed"`
	RecordedDeltas        int       `json:"recordedDeltas"`
	LastRecordedAt        time.Time `json:"lastRecordedAt"`
	State                 string    `json:"state"`
	Issue                 string    `json:"issue,omitempty"`
	EntryDecisionID       string    `json:"entryDecisionId,omitempty"`
	EntryStrategy         string    `json:"entryStrategy,omitempty"`
	PolicyID              string    `json:"policyId,omitempty"`
	PolicyContextID       string    `json:"policyContextId,omitempty"`
	ProactBranch          string    `json:"proactBranch,omitempty"`
	ProactMul             float64   `json:"proactMul,omitempty"`
	LastFillReason        string    `json:"lastFillReason,omitempty"`
}

type recordedOrderHistory struct {
	Schema                string              `json:"schema"`
	Status                string              `json:"status"`
	Issue                 string              `json:"issue,omitempty"`
	ReadOnly              bool                `json:"readOnly"`
	CapturedAt            time.Time           `json:"capturedAt"`
	CheckpointSavedAt     time.Time           `json:"checkpointSavedAt"`
	PrefixSHA256          string              `json:"prefixSHA256,omitempty"`
	PrefixBytes           int64               `json:"prefixBytes"`
	BeyondCheckpointBytes int64               `json:"beyondCheckpointBytes"`
	RecoveryBlocked       bool                `json:"recoveryBlocked"`
	LegacyRecords         int                 `json:"legacyRecords"`
	TotalRecordedOrders   int                 `json:"totalRecordedOrders"`
	Truncated             bool                `json:"truncated"`
	Rows                  []recordedOrderView `json:"rows"`
}

type orderHistoryCache struct {
	path   string
	cursor fillJournalCursor
	view   recordedOrderHistory
}

type historyContextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r historyContextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}

// Freeze only the declared prefix. A concurrent append is not a reason to read
// unacknowledged bytes or to lose already committed history. Replacements,
// truncation and hash mismatches fail the projection without mutating execution.
func readOrderHistoryPrefix(ctx context.Context, path string, cursor fillJournalCursor) ([]byte, int64, error) {
	if cursor.Version != 1 || cursor.Bytes < 0 || cursor.Bytes > 64<<20 || !decisionValidHash(cursor.SHA256) || !accountingOriginalPathOwned(path) {
		return nil, 0, fmt.Errorf("invalid history source boundary")
	}
	before, err := os.Lstat(path)
	if os.IsNotExist(err) && cursor.Bytes == 0 && cursor.SHA256 == adaptiveSourceHash(nil) {
		return []byte{}, 0, nil
	}
	if err != nil || !before.Mode().IsRegular() || before.Size() < cursor.Bytes {
		return nil, 0, fmt.Errorf("history source unavailable")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(before, opened) || opened.Size() < cursor.Bytes {
		return nil, 0, fmt.Errorf("history source changed")
	}
	raw, err := io.ReadAll(historyContextReader{ctx, io.NewSectionReader(f, 0, cursor.Bytes)})
	if err != nil || int64(len(raw)) != cursor.Bytes || adaptiveSourceHash(raw) != cursor.SHA256 {
		return nil, 0, fmt.Errorf("history prefix differs")
	}
	current, err := os.Lstat(path)
	if err != nil || !current.Mode().IsRegular() || !os.SameFile(opened, current) || current.Size() < cursor.Bytes {
		return nil, 0, fmt.Errorf("history source changed")
	}
	return raw, current.Size() - cursor.Bytes, nil
}

func projectOrderHistory(j filljournal.Journal) recordedOrderHistory {
	v := recordedOrderHistory{Schema: "acknowledged-native-order-history-v1", ReadOnly: true, Status: "ready", LegacyRecords: j.LegacyRecords, TotalRecordedOrders: len(j.Orders), Rows: []recordedOrderView{}}
	for _, f := range j.Orders {
		r := recordedOrderView{ID: "history:" + f.OrderID, ReadOnly: true, OrderID: f.OrderID, Ticker: f.Ticker, IsBuy: f.Buy, RequestedShares: f.RequestedShares, FilledShares: f.CumulativeShares,
			AverageFillPrice: f.CumulativeNotional / float64(f.CumulativeShares), NotionalRUB: f.CumulativeNotional, ReportedCommissionRUB: f.CumulativeCommission,
			FeeConfirmed: f.CoverageComplete && f.FeesConfirmed && !f.HasFeeAdjustments, RecordedDeltas: f.RecordedDeltas, LastRecordedAt: f.LastRecordedAt, State: "full_recorded"}
		r.PolicyID, r.PolicyContextID = f.PolicyID, f.PolicyContextID
		r.ProactBranch, r.ProactMul = f.ProactBranch, f.ProactMul
		r.LastFillReason = f.LastFillReason
		if decision := f.EntryDecision; decision != nil {
			r.EntryDecisionID, r.EntryStrategy = decision.ID, decision.Strategy
		}
		switch {
		case f.Overfilled:
			r.State, r.Issue = "overfilled", "quantity_exceeds_request"
		case !f.CoverageComplete:
			r.State, r.Issue = "incomplete_history", "missing_fill_prefix"
		case f.CumulativeShares < f.RequestedShares:
			r.State = "partial_recorded"
		}
		if f.HasFeeAdjustments {
			r.Issue = strings.Trim(r.Issue+";fee_adjustment_requires_review", ";")
		}
		v.Rows = append(v.Rows, r)
	}
	sort.Slice(v.Rows, func(i, j int) bool {
		if !v.Rows[i].LastRecordedAt.Equal(v.Rows[j].LastRecordedAt) {
			return v.Rows[i].LastRecordedAt.After(v.Rows[j].LastRecordedAt)
		}
		return v.Rows[i].OrderID < v.Rows[j].OrderID
	})
	v.Truncated = len(v.Rows) > maxOrderHistoryRows
	if v.Truncated {
		v.Rows = v.Rows[:maxOrderHistoryRows]
	}
	return v
}

func (e *Engine) recordedOrderHistory(ctx context.Context) recordedOrderHistory {
	v := recordedOrderHistory{Schema: "acknowledged-native-order-history-v1", ReadOnly: true, Status: "unavailable", Rows: []recordedOrderView{}}
	if ctx == nil || ctx.Err() != nil {
		v.Issue = "request_canceled"
		return v
	}
	if err := e.orderHistoryMu.LockContext(ctx); err != nil {
		v.Issue = "request_canceled"
		return v
	}
	defer e.orderHistoryMu.Unlock()
	e.mu.Lock()
	path, blocked := e.statePath, e.fillCheckpoint.blocked
	e.mu.Unlock()
	if path == "" {
		v.Status = "disabled"
		return v
	}
	if !accountingOriginalPathOwned(path) {
		v.Issue = "source_unavailable"
		return v
	}
	// Read the durable checkpoint, not the in-flight in-memory fill watermark.
	// No execution locks are acquired while reading or parsing history.
	st, err := LoadEngineState(path)
	if ctx.Err() != nil {
		v.Issue = "request_canceled"
		return v
	}
	if err != nil {
		v.Issue = "checkpoint_unavailable"
		return v
	}
	if st == nil || st.AccountingVersion < 2 || st.FillJournal == nil {
		v.Status = "unacknowledged"
		return v
	}
	cursor := *st.FillJournal
	raw, tail, err := readOrderHistoryPrefix(ctx, path+".fills.jsonl", cursor)
	if ctx.Err() != nil {
		v.Issue = "request_canceled"
		return v
	}
	if err != nil {
		v.Issue = "acknowledged_prefix_unavailable"
		return v
	}
	cache := e.orderHistoryCache
	if cache == nil || cache.path != path || cache.cursor != cursor {
		j, err := filljournal.Parse(ctx, raw)
		if err != nil {
			v.Issue = "invalid_fill_history"
			return v
		}
		cache = &orderHistoryCache{path: path, cursor: cursor, view: projectOrderHistory(j)}
	}
	if ctx.Err() != nil {
		v.Issue = "request_canceled"
		return v
	}
	e.orderHistoryCache = cache
	v = cache.view
	v.Rows = append([]recordedOrderView{}, cache.view.Rows...)
	v.CapturedAt = time.Now().UTC()
	v.CheckpointSavedAt = st.SavedAt
	v.PrefixSHA256 = cursor.SHA256
	v.PrefixBytes = cursor.Bytes
	v.BeyondCheckpointBytes = tail
	v.RecoveryBlocked = blocked
	for i := range v.Rows {
		if v.Rows[i].LastRecordedAt.After(v.CapturedAt.Add(time.Second)) {
			v.Rows[i].Issue = strings.Trim(v.Rows[i].Issue+";future_record_timestamp", ";")
		}
	}
	e.mu.Lock()
	samePath := e.statePath == path
	e.mu.Unlock()
	if !samePath {
		return recordedOrderHistory{Schema: v.Schema, ReadOnly: true, Status: "unavailable", Issue: "account_changed", Rows: []recordedOrderView{}}
	}
	return v
}

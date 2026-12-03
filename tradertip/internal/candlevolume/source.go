// Package candlevolume adapts declared lot observations for Sandbox consumers.
// It has no order, risk configuration, model selection or LIVE permission API.
package candlevolume

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"time"

	"tradertip/internal/marketmeta"
	"tradertip/internal/moex"
)

const Schema = "sandbox-candle-volume-receipt-v1"
const MaxReceiptBytes = 64 << 20
const maxRows = 500000
const maxMetadataSnapshots = 256

var tickerPattern = regexp.MustCompile(`^[A-Z0-9_-]{1,32}$`)
var identityPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Source reports the actual immutable connection environment, not a caller's
// proposed mode. broker.Tinkoff implements this without additional broker IO.
type Source interface {
	Candles(context.Context, string, int, time.Time, time.Time) ([]moex.Candle, error)
	Live() bool
}

// Recorder must durably retain the exact supplied bytes before returning their
// SHA256. There is no optional/unrecorded success path. Storage is supplied by
// application bootstrap; this package does not silently choose a data directory.
type Recorder func(context.Context, []byte) (string, error)

// Batch binds this call's candles to its exact persisted receipt. Consumers
// must not fetch provenance later from a mutable "last receipt" slot.
type Batch struct {
	Schema, ReceiptID, CodeID, PolicyID, Environment string
	ObservedAt                                       time.Time
	Candles                                          []moex.Candle
}

type Receipt struct {
	Schema, Scope, CodeID, PolicyID string
	Environment, Status, Reason     string
	Ticker                          string
	IntervalMinutes                 int
	From, Through                   time.Time
	RequestedAt, ReceivedAt         time.Time
	Original, Canonical             []moex.Candle
	Metadata                        []json.RawMessage
	Normalization                   *marketmeta.VolumeNormalization `json:",omitempty"`
	SourceIndependentlyAttested     bool
	EconomicsValidated              bool
	ExecutionAuthorized             bool
	LiveAuthorized                  bool
}

type Error struct {
	Reason, ReceiptID string
	cause             error
}

func (e *Error) Error() string { return "candle volume: " + e.Reason }
func (e *Error) Unwrap() error { return e.cause }

type Adapter struct {
	source    Source
	codeID    string
	policyID  string
	metadata  []*marketmeta.Snapshot
	artifacts []json.RawMessage
	record    Recorder
	clock     func() time.Time
}

func hash(raw []byte) string { sum := sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }

// NewSandbox never promotes a research declaration to historical source
// attestation. LIVE is refused even for already-canonical share inputs.
func NewSandbox(source Source, codeID string, metadata []*marketmeta.Snapshot, record Recorder) (*Adapter, error) {
	if source == nil || (reflect.ValueOf(source).Kind() == reflect.Pointer && reflect.ValueOf(source).IsNil()) ||
		!identityPattern.MatchString(codeID) || record == nil || len(metadata) > maxMetadataSnapshots {
		return nil, &Error{Reason: "sandbox_volume_configuration_invalid"}
	}
	if source.Live() {
		return nil, &Error{Reason: "sandbox_volume_live_forbidden"}
	}
	a := &Adapter{source: source, codeID: codeID, record: record, clock: time.Now}
	owned := map[string]*marketmeta.Snapshot{}
	bytes := 0
	for _, snapshot := range metadata {
		if snapshot == nil {
			return nil, &Error{Reason: "sandbox_volume_metadata_invalid"}
		}
		raw := snapshot.Artifact()
		bytes += len(raw)
		if bytes > MaxReceiptBytes {
			return nil, &Error{Reason: "sandbox_volume_metadata_budget"}
		}
		copy, err := marketmeta.Parse(raw)
		if err != nil || owned[copy.Info().ID] != nil {
			return nil, &Error{Reason: "sandbox_volume_metadata_invalid_or_duplicate"}
		}
		owned[copy.Info().ID] = copy
	}
	ids := make([]string, 0, len(owned))
	for id := range owned {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		a.metadata = append(a.metadata, owned[id])
		a.artifacts = append(a.artifacts, owned[id].Artifact())
	}
	policy, _ := json.Marshal(struct {
		Schema, Environment, CodeID string
		Metadata                    []string
	}{Schema, "SANDBOX", codeID, ids})
	a.policyID = hash(policy)
	return a, nil
}

func (a *Adapter) Candles(ctx context.Context, ticker string, minutes int, from, through time.Time) ([]moex.Candle, error) {
	return a.read(ctx, ticker, minutes, from, through, nil)
}

func (a *Adapter) ReadBatch(ctx context.Context, ticker string, minutes int, from, through time.Time) (Batch, error) {
	var id string
	var observedAt time.Time
	bars, err := a.read(ctx, ticker, minutes, from, through, func(saved string, received time.Time) {
		id, observedAt = saved, received
	})
	if err != nil {
		return Batch{}, err
	}
	return Batch{Schema: "sandbox-candle-volume-batch-v1", ReceiptID: id, CodeID: a.codeID,
		PolicyID: a.policyID, Environment: "SANDBOX", ObservedAt: observedAt, Candles: bars}, nil
}

func (a *Adapter) read(ctx context.Context, ticker string, minutes int, from, through time.Time, saved func(string, time.Time)) ([]moex.Candle, error) {
	if a == nil || ctx == nil || !tickerPattern.MatchString(ticker) || minutes <= 0 || minutes > 1440 ||
		from.IsZero() || through.IsZero() || !through.After(from) {
		return nil, &Error{Reason: "sandbox_volume_request_invalid"}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if a.source.Live() {
		return nil, &Error{Reason: "sandbox_volume_live_forbidden"}
	}
	started := a.clock().UTC().Round(0)
	bars, sourceErr := a.source.Candles(ctx, ticker, minutes, from, through)
	received := a.clock().UTC().Round(0)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(bars) > maxRows {
		return nil, &Error{Reason: "sandbox_volume_source_row_budget"}
	}
	// Freeze observations before any external recorder callback can run.
	input := append([]moex.Candle(nil), bars...)
	r := Receipt{Schema: Schema, Scope: "declared_sandbox_conversion_not_source_or_trading_approval",
		CodeID: a.codeID, PolicyID: a.policyID, Environment: "SANDBOX", Status: "REJECTED",
		Ticker: ticker, IntervalMinutes: minutes, From: from.UTC().Round(0), Through: through.UTC().Round(0),
		RequestedAt: started, ReceivedAt: received, Original: input, Metadata: a.artifacts}
	if started.IsZero() || received.Before(started) {
		r.Reason = "sandbox_volume_observation_clock_invalid"
	} else if errors.Is(sourceErr, moex.ErrUnverifiedCandleVenue) {
		r.Reason = "sandbox_volume_exchange_source_unverified"
	} else if sourceErr != nil {
		// Never copy arbitrary upstream errors, URLs or credentials to receipts.
		r.Reason = "sandbox_volume_source_failed"
	} else if a.source.Live() {
		r.Reason = "sandbox_volume_live_forbidden"
	} else {
		for _, snapshot := range a.metadata {
			if snapshot.Info().CapturedAt.After(started) {
				r.Reason = "sandbox_volume_metadata_not_captured_at_request"
				break
			}
		}
		cutoff := through
		if started.Before(cutoff) {
			cutoff = started
		}
		for _, bar := range input {
			if r.Reason != "" {
				break
			}
			if bar.Begin.Before(from) || bar.Begin.Add(time.Duration(minutes)*time.Minute).After(cutoff) {
				r.Reason = "sandbox_volume_source_outside_closed_window"
				break
			}
		}
		if r.Reason == "" && len(input) == 0 {
			r.Status = "EMPTY"
		} else if r.Reason == "" {
			canonical, normalization, err := marketmeta.NormalizeVolumes(ticker, minutes, input, a.metadata)
			if err != nil {
				failure, ok := err.(*marketmeta.VolumeNormalizationError)
				if !ok {
					r.Reason = "sandbox_volume_normalization_failed"
				} else {
					r.Reason = failure.Reason
				}
			} else {
				r.Status, r.Canonical, r.Normalization = "NORMALIZED", canonical, &normalization
			}
		}
	}
	raw, err := json.Marshal(r)
	if err != nil || len(raw) > MaxReceiptBytes {
		return nil, &Error{Reason: "sandbox_volume_receipt_encoding_or_budget"}
	}
	// The recorder receives its own bytes. Returning a wrong identity, mutating
	// the payload or failing persistence cannot release any canonical candle.
	owned := append([]byte(nil), raw...)
	id, err := a.record(ctx, owned)
	if errors.Is(err, context.DeadlineExceeded) || err == nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, &Error{Reason: "sandbox_volume_receipt_deadline", cause: context.DeadlineExceeded}
	}
	if errors.Is(err, context.Canceled) {
		return nil, context.Canceled
	}
	if errors.Is(err, ErrStoreCapacity) {
		return nil, &Error{Reason: "sandbox_volume_receipt_capacity", cause: ErrStoreCapacity}
	}
	if err != nil || id != hash(raw) || hash(owned) != id {
		return nil, &Error{Reason: "sandbox_volume_receipt_unavailable"}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if r.Status == "REJECTED" {
		return nil, &Error{Reason: r.Reason, ReceiptID: id}
	}
	if r.Status == "EMPTY" {
		if saved != nil {
			saved(id, r.ReceivedAt)
		}
		return nil, nil
	}
	if a.source.Live() {
		return nil, &Error{Reason: "sandbox_volume_live_forbidden", ReceiptID: id}
	}
	if saved != nil {
		saved(id, r.ReceivedAt)
	}
	return r.Canonical, nil
}

// String excludes metadata content, broker identity, account and configuration.
func (a *Adapter) String() string { return fmt.Sprintf("Sandbox candle-volume adapter (%s)", Schema) }

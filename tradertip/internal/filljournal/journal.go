// Package filljournal validates native execution evidence for both the engine
// and isolated reconciliation tools. It has no broker calls or replay authority.
package filljournal

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"strings"
	"time"
	"tradertip/internal/proactive"
	"tradertip/internal/strictjson"
	"tradertip/internal/trades"
)

func ValidProactive(branch string, multiplier float64) bool {
	return len(branch) <= 1024 && Finite(multiplier) && multiplier >= 0 && (branch == "" || multiplier > 0)
}

func ValidProactiveMCID(id string) bool {
	if id == "" {
		return true
	}
	raw, err := hex.DecodeString(id)
	return err == nil && len(raw) == 32 && hex.EncodeToString(raw) == id
}
func decisionID(d *trades.EntryDecision) string {
	if d == nil {
		return ""
	}
	return d.ID
}

// These are local consumed watermarks, not a new broker confirmation. The
// journal records before the ledger checkpoint and is not a recovery replay.
type OrderEvidence struct {
	ProactMCID      string                `json:"proactMcId,omitempty"`
	ProactExit      *proactive.EntryExit  `json:"proactExit,omitempty"`
	EntryDecision   *trades.EntryDecision `json:"entryDecision,omitempty"`
	PolicyID        string                `json:"policyId,omitempty"`
	PolicyContextID string                `json:"policyContextId,omitempty"`
	ProactBranch    string                `json:"proactBranch,omitempty"`
	ProactMul       float64               `json:"proactMul,omitempty"`

	OrderID              string  `json:"order_id"`
	Ticker               string  `json:"ticker"`
	Buy                  bool    `json:"buy"`
	RequestedShares      int     `json:"requested_shares"`
	CumulativeShares     int     `json:"cumulative_shares"`
	CumulativeNotional   float64 `json:"cumulative_notional"`
	CumulativeCommission float64 `json:"cumulative_commission"`
	SizingLimitPrice     float64 `json:"sizing_limit_price,omitempty"`
	SizingStopDist       float64 `json:"sizing_stop_dist,omitempty"`
}

type Record struct {
	Version   int            `json:"version,omitempty"`
	Ticker    string         `json:"ticker"`
	Buy       bool           `json:"buy"`
	Shares    int            `json:"shares"`
	Price     float64        `json:"price"`
	Fee       float64        `json:"fee"`
	FeeSource string         `json:"fee_source"`
	Reason    string         `json:"reason"`
	At        time.Time      `json:"at"`
	Order     *OrderEvidence `json:"order,omitempty"`
}

func Finite(x float64) bool { return !math.IsNaN(x) && !math.IsInf(x, 0) }

func SameAmount(a, b float64) bool {
	return Finite(a) && Finite(b) && math.Abs(a-b) <= math.Max(.000001, math.Max(math.Abs(a), math.Abs(b))*1e-12)
}

func (r Record) Validate() error {
	if strings.TrimSpace(r.Ticker) == "" || r.Shares <= 0 || r.At.IsZero() ||
		!Finite(r.Price) || r.Price <= 0 || !Finite(r.Price*float64(r.Shares)) || !Finite(r.Fee) {
		return fmt.Errorf("invalid fill evidence")
	}
	switch r.FeeSource {
	case "", "broker", "estimated", "unknown":
	default:
		return fmt.Errorf("unsupported fee source")
	}
	if r.Fee < 0 && r.FeeSource != "broker" {
		return fmt.Errorf("negative unconfirmed fill fee")
	}
	if r.Version == 0 && r.Order == nil {
		return nil // Old evidence remains explicitly unattributed.
	}
	if r.Version != 1 || r.Order == nil {
		return fmt.Errorf("unsupported fill evidence version")
	}
	o := r.Order
	if !ValidProactiveMCID(o.ProactMCID) {
		return fmt.Errorf("invalid MC fill reference")
	}
	if p := o.ProactExit; p != nil && (o.ProactMul <= 0 || !p.Matches(o.Ticker, o.ProactBranch, o.Buy, r.At)) {
		return fmt.Errorf("invalid original proactive exit fill evidence")
	}
	if (o.SizingLimitPrice != 0 || o.SizingStopDist != 0) &&
		(!Finite(o.SizingLimitPrice) || o.SizingLimitPrice <= 0 || !Finite(o.SizingStopDist) || o.SizingStopDist <= 0) {
		return fmt.Errorf("invalid fill sizing declaration")
	}
	if d := o.EntryDecision; d != nil {
		if o.ProactExit != nil && o.ProactExit.CapturedAt.After(d.At) {
			return fmt.Errorf("proactive exit plan captured after original entry decision")
		}
		if d.Validate() != nil || d.Ticker != o.Ticker || d.Buy != o.Buy || d.PolicyID != o.PolicyID || d.PolicyContextID != o.PolicyContextID || d.At.After(r.At) {
			return fmt.Errorf("invalid fill decision attribution")
		}
	}
	if !ValidProactive(o.ProactBranch, o.ProactMul) || strings.TrimSpace(o.OrderID) == "" || o.Ticker != r.Ticker || o.Buy != r.Buy || o.RequestedShares <= 0 ||
		o.CumulativeShares < r.Shares || !Finite(o.CumulativeNotional) || o.CumulativeNotional <= 0 ||
		!Finite(o.CumulativeCommission) || o.CumulativeCommission < 0 {
		return fmt.Errorf("invalid fill attribution")
	}
	return nil
}

type OrderTotals struct {
	OrderEvidence
	RecordedDeltas         int       `json:"recordedDeltas"`
	CoverageComplete       bool      `json:"coverageComplete"`
	SizingCoverageComplete bool      `json:"sizingCoverageComplete"`
	FeesConfirmed          bool      `json:"feesConfirmed"`
	HasFeeAdjustments      bool      `json:"hasFeeAdjustments"`
	Overfilled             bool      `json:"overfilled"`
	LastRecordedAt         time.Time `json:"lastRecordedAt"`
	EarliestRecordedAt     time.Time `json:"-"`
	LastFillReason         string    `json:"-"`
}

type Journal struct {
	Available         bool
	LegacyRecords     int
	Orders            map[string]OrderTotals
	SourceSHA256      string
	SourceBytes       int64
	OrderObservations map[string]OrderObservation
}

type OrderObservation struct {
	LatestThrough time.Time
	AfterThrough  bool
}

// Read-only audit, never guess associations by ticker/time or replay these
// records into the ledger. Validate the whole stream before returning evidence.
func Read(ctx context.Context, path string) (Journal, error) {
	return read(ctx, path, time.Time{})
}

// ReadThrough validates and hashes the same journal prefix as Read. It also
// records which orders have observations on either side of the inclusive cutoff.
func ReadThrough(ctx context.Context, path string, through time.Time) (Journal, error) {
	if through.IsZero() {
		return Journal{}, fmt.Errorf("fill observation cutoff is required")
	}
	return read(ctx, path, through)
}

func read(ctx context.Context, path string, through time.Time) (Journal, error) {
	var empty Journal
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	initial, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return empty, nil
	}
	if err != nil || !initial.Mode().IsRegular() {
		return empty, fmt.Errorf("fill journal must be a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return empty, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !os.SameFile(initial, info) {
		return empty, fmt.Errorf("fill journal changed while opening")
	}
	// Bound diagnostic work. A larger archive needs an explicit indexed reader;
	// truncation must never look like a successful complete reconciliation.
	if info.Size() > 64<<20 {
		return empty, fmt.Errorf("fill journal exceeds diagnostic size limit")
	}
	if info.Size() > 0 {
		last := []byte{0}
		if _, err := f.ReadAt(last, info.Size()-1); err != nil || last[0] != '\n' {
			return empty, fmt.Errorf("incomplete fill journal record")
		}
	}
	return parse(ctx, io.NewSectionReader(f, 0, info.Size()), info.Size(), through)
}

// Parse validates an explicitly captured bounded journal without filesystem or
// broker access. Empty captured bytes differ from a missing file (Available=true).
func Parse(ctx context.Context, raw []byte) (Journal, error) {
	if len(raw) > 64<<20 || len(raw) > 0 && raw[len(raw)-1] != '\n' {
		return Journal{}, fmt.Errorf("incomplete or oversized fill journal")
	}
	return parse(ctx, bytes.NewReader(raw), int64(len(raw)), time.Time{})
}

func parse(ctx context.Context, input io.Reader, size int64, through time.Time) (Journal, error) {
	var empty Journal
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	out := Journal{Available: true, Orders: map[string]OrderTotals{}}
	if !through.IsZero() {
		out.OrderObservations = map[string]OrderObservation{}
	}
	// Freeze and hash the initially observed prefix. A concurrent append must
	// neither extend the diagnostic budget nor change which snapshot is named.
	hash := sha256.New()
	counted := &countReader{reader: input}
	s := bufio.NewScanner(io.TeeReader(counted, hash))
	s.Buffer(make([]byte, 4096), 1<<20)
	for s.Scan() {
		if err := ctx.Err(); err != nil {
			return empty, err
		}
		var r Record
		d := json.NewDecoder(bytes.NewReader(s.Bytes()))
		d.DisallowUnknownFields()
		if strictjson.Check(s.Bytes()) != nil || d.Decode(&r) != nil || r.Validate() != nil {
			return empty, fmt.Errorf("invalid fill journal record")
		}
		if r.Order == nil {
			out.LegacyRecords++
			continue
		}
		o := r.Order
		prior, exists := out.Orders[o.OrderID]
		if exists {
			priorExit, newExit := "", ""
			if prior.ProactExit != nil {
				priorExit = prior.ProactExit.ID
			}
			if o.ProactExit != nil {
				newExit = o.ProactExit.ID
			}
			if priorExit != newExit {
				return empty, fmt.Errorf("inconsistent original proactive exit fill sequence")
			}
			if prior.ProactMCID != o.ProactMCID {
				return empty, fmt.Errorf("inconsistent MC fill reference")
			}
			if prior.SizingLimitPrice != 0 && (prior.SizingLimitPrice != o.SizingLimitPrice || prior.SizingStopDist != o.SizingStopDist) {
				return empty, fmt.Errorf("inconsistent order sizing declaration")
			}
			if (prior.PolicyID != "" && prior.PolicyID != o.PolicyID) || (prior.PolicyContextID != "" && prior.PolicyContextID != o.PolicyContextID) || decisionID(prior.EntryDecision) != decisionID(o.EntryDecision) || prior.ProactBranch != o.ProactBranch || prior.ProactMul != o.ProactMul || prior.Ticker != o.Ticker || prior.Buy != o.Buy || prior.RequestedShares != o.RequestedShares ||
				o.CumulativeShares <= prior.CumulativeShares || o.CumulativeShares-prior.CumulativeShares != r.Shares ||
				!SameAmount(o.CumulativeNotional-prior.CumulativeNotional, float64(r.Shares)*r.Price) ||
				!SameAmount(o.CumulativeCommission-prior.CumulativeCommission, r.Fee) {
				return empty, fmt.Errorf("inconsistent order fill sequence")
			}
		} else {
			prior.CoverageComplete = o.CumulativeShares == r.Shares
			prior.SizingCoverageComplete = prior.CoverageComplete && o.SizingLimitPrice > 0
			prior.FeesConfirmed = true
			if prior.CoverageComplete && (!SameAmount(o.CumulativeNotional, float64(r.Shares)*r.Price) || !SameAmount(o.CumulativeCommission, r.Fee)) {
				return empty, fmt.Errorf("inconsistent first order fill")
			}
			if !prior.CoverageComplete && (o.CumulativeNotional <= float64(r.Shares)*r.Price || o.CumulativeCommission < r.Fee) {
				return empty, fmt.Errorf("invalid missing fill prefix")
			}
		}
		prior.OrderEvidence = *o
		prior.RecordedDeltas++
		prior.FeesConfirmed = prior.FeesConfirmed && r.FeeSource == "broker"
		prior.HasFeeAdjustments = prior.HasFeeAdjustments || r.Fee < 0
		prior.Overfilled = o.CumulativeShares > o.RequestedShares
		prior.LastRecordedAt = r.At
		prior.LastFillReason = r.Reason
		if prior.EarliestRecordedAt.IsZero() || r.At.Before(prior.EarliestRecordedAt) {
			prior.EarliestRecordedAt = r.At
		}
		out.Orders[o.OrderID] = prior
		if out.OrderObservations != nil {
			observed := out.OrderObservations[o.OrderID]
			if r.At.After(through) {
				observed.AfterThrough = true
			} else if observed.LatestThrough.IsZero() || r.At.After(observed.LatestThrough) {
				observed.LatestThrough = r.At
			}
			out.OrderObservations[o.OrderID] = observed
		}
	}
	if err := s.Err(); err != nil {
		return empty, err
	}
	if counted.bytes != size {
		return empty, fmt.Errorf("fill journal prefix changed while reading")
	}
	out.SourceSHA256, out.SourceBytes = hex.EncodeToString(hash.Sum(nil)), size
	return out, nil
}

type countReader struct {
	reader io.Reader
	bytes  int64
}

func (r *countReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	r.bytes += int64(n)
	return n, err
}

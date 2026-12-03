package trades

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"
)

const LifecycleCashSchema = "observed-lifecycle-cash-v1"
const LifecycleCashConvention = "complete_entry_exit_notional_before_fees_net_return_on_entry_notional"
const LifecycleNotionalReturn = "lifecycle_entry_notional"
const LegacyUnverifiedReturn = "unverified_legacy_average"

// Aggregate source references are a rolling digest of consumed event facts.
// Full events remain in the native fill journal; this is not broker attestation.
type LifecycleCash struct {
	Schema, Convention, Ticker                 string
	Short                                      bool
	SeedShares, SeedOpened                     int
	SeedFeesRub                                float64
	EntryShares, ExitShares                    int
	EntryNotionalRub, ExitNotionalRub, FeesRub float64
	UnconfirmedFees                            bool
	Events, NativeEvents                       uint64
	EventDigest, FirstAt, LastAt               string
	Issue                                      string `json:",omitempty"`
	Digest                                     string
}

type LifecycleCashEvent struct {
	Entry                             bool
	Shares, OriginalShares            int
	Price, Fee, OriginalFee           float64
	FeeSource, At, OrderID            string
	RequestedShares, CumulativeShares int
	CumulativeNotional                float64
}

func cashFinite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
func CashAmountEqual(a, b float64) bool {
	return cashFinite(a) && cashFinite(b) && math.Abs(a-b) <= math.Max(1e-6, math.Max(math.Abs(a), math.Abs(b))*1e-12)
}
func cashHash(v any) (string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:]), nil
}
func cashHashValid(v string) bool {
	b, err := hex.DecodeString(v)
	return err == nil && len(b) == 32 && hex.EncodeToString(b) == v
}

func CopyLifecycleCash(c *LifecycleCash) *LifecycleCash {
	if c == nil {
		return nil
	}
	out := *c
	return &out
}

func NewLifecycleCash(ticker string, short bool, seedShares, seedOpened int) *LifecycleCash {
	c := &LifecycleCash{Schema: LifecycleCashSchema, Convention: LifecycleCashConvention, Ticker: ticker, Short: short, SeedShares: seedShares, SeedOpened: seedOpened}
	if seedShares != 0 || seedOpened != 0 {
		c.Issue = "prior_lifecycle_cash_unavailable"
	}
	_ = c.Seal()
	return c
}

func (c *LifecycleCash) Seal() error {
	if c == nil {
		return fmt.Errorf("lifecycle cash unavailable")
	}
	unsigned := *c
	unsigned.Digest = ""
	digest, err := cashHash(unsigned)
	if err != nil {
		return err
	}
	c.Digest = digest
	return nil
}

func (c *LifecycleCash) Integrity(ticker string, short bool, at time.Time) error {
	if c == nil || c.Schema != LifecycleCashSchema || c.Convention != LifecycleCashConvention || c.Ticker != ticker || c.Short != short || strings.TrimSpace(ticker) == "" ||
		c.SeedShares < 0 || c.SeedOpened < 0 || c.EntryShares < 0 || c.ExitShares < 0 || len(c.Issue) > 256 || c.NativeEvents > c.Events ||
		!cashFinite(c.SeedFeesRub) || !cashFinite(c.EntryNotionalRub) || !cashFinite(c.ExitNotionalRub) || !cashFinite(c.FeesRub) || c.EntryNotionalRub < 0 || c.ExitNotionalRub < 0 ||
		(c.EntryShares == 0) != (c.EntryNotionalRub == 0) || (c.ExitShares == 0) != (c.ExitNotionalRub == 0) {
		return fmt.Errorf("lifecycle cash metadata invalid")
	}
	unsigned := *c
	unsigned.Digest = ""
	digest, err := cashHash(unsigned)
	if err != nil || digest != c.Digest {
		return fmt.Errorf("lifecycle cash identity differs")
	}
	if c.Events == 0 {
		if c.EventDigest != "" || c.FirstAt != "" || c.LastAt != "" || c.EntryShares != 0 || c.ExitShares != 0 || c.FeesRub != 0 || c.UnconfirmedFees {
			return fmt.Errorf("empty cash source invented executions")
		}
	} else {
		first, err1 := time.Parse(time.RFC3339Nano, c.FirstAt)
		last, err2 := time.Parse(time.RFC3339Nano, c.LastAt)
		if !cashHashValid(c.EventDigest) || err1 != nil || err2 != nil || first.IsZero() || last.Before(first) || !at.IsZero() && last.After(at) {
			return fmt.Errorf("cash source clocks unavailable")
		}
	}
	if c.Issue == "" && (c.SeedShares != 0 || c.SeedOpened != 0 || c.SeedFeesRub != 0 || c.ExitShares > c.EntryShares) {
		return fmt.Errorf("cash source invented an unknown prefix")
	}
	return nil
}

func (c *LifecycleCash) Record(e LifecycleCashEvent) error {
	if c == nil {
		return fmt.Errorf("lifecycle cash unavailable")
	}
	at, err := time.Parse(time.RFC3339Nano, e.At)
	if err != nil || at.IsZero() || c.Integrity(c.Ticker, c.Short, at) != nil || e.Shares <= 0 || e.OriginalShares < e.Shares || !cashFinite(e.Price) || e.Price <= 0 ||
		!cashFinite(e.Fee) || !cashFinite(e.OriginalFee) || !CashAmountEqual(e.Fee, e.OriginalFee*float64(e.Shares)/float64(e.OriginalShares)) ||
		!cashFinite(e.Price*float64(e.Shares)) || e.Price*float64(e.Shares) <= 0 || c.Events == ^uint64(0) {
		return fmt.Errorf("cash execution source invalid")
	}
	if e.FeeSource != "broker" && e.FeeSource != "estimated" && e.FeeSource != "unknown" && e.FeeSource != "" {
		return fmt.Errorf("cash fee source invalid")
	}
	if e.OrderID != "" {
		if len(e.OrderID) > 1024 || e.RequestedShares <= 0 || e.CumulativeShares < e.OriginalShares || e.CumulativeShares > e.RequestedShares || !cashFinite(e.CumulativeNotional) || e.CumulativeNotional <= 0 {
			return fmt.Errorf("cash order watermark invalid")
		}
	} else if e.RequestedShares != 0 || e.CumulativeShares != 0 || e.CumulativeNotional != 0 {
		return fmt.Errorf("unattributed cash source invented order metadata")
	}
	next := *c
	if e.Entry {
		if e.Shares > int(^uint(0)>>1)-next.EntryShares {
			return fmt.Errorf("cash entry quantity overflow")
		}
		next.EntryShares += e.Shares
		next.EntryNotionalRub += e.Price * float64(e.Shares)
	} else {
		if e.Shares > int(^uint(0)>>1)-next.ExitShares {
			return fmt.Errorf("cash exit quantity overflow")
		}
		next.ExitShares += e.Shares
		next.ExitNotionalRub += e.Price * float64(e.Shares)
	}
	next.FeesRub += e.Fee
	next.UnconfirmedFees = next.UnconfirmedFees || e.FeeSource != "broker"
	next.Events++
	if e.OrderID != "" {
		next.NativeEvents++
	}
	if next.FirstAt == "" {
		next.FirstAt = e.At
	}
	next.LastAt = e.At
	next.EventDigest, err = cashHash(struct {
		Previous string
		Event    LifecycleCashEvent
	}{c.EventDigest, e})
	if err != nil || next.Seal() != nil || next.Integrity(c.Ticker, c.Short, at) != nil {
		return fmt.Errorf("cash aggregate invalid")
	}
	*c = next
	return nil
}

func (c *LifecycleCash) Position(ticker string, short bool, opened, remaining int, average, realized, commission float64, at time.Time) error {
	if err := c.Integrity(ticker, short, at); err != nil {
		return err
	}
	if opened < 0 || remaining < 0 || !cashFinite(average) || !cashFinite(realized) || !cashFinite(commission) ||
		remaining > 0 && average <= 0 || c.EntryShares > int(^uint(0)>>1)-c.SeedOpened || c.EntryShares > int(^uint(0)>>1)-c.SeedShares ||
		c.SeedOpened+c.EntryShares != opened || c.SeedShares+c.EntryShares-c.ExitShares != remaining || !CashAmountEqual(c.SeedFeesRub+c.FeesRub, commission) {
		return fmt.Errorf("cash quantities or fees differ from ledger")
	}
	if c.Issue == "" {
		gross := c.ExitNotionalRub - c.EntryNotionalRub + float64(remaining)*average
		if short {
			gross = c.EntryNotionalRub - c.ExitNotionalRub - float64(remaining)*average
		}
		if !CashAmountEqual(gross, realized) {
			return fmt.Errorf("cash conservation differs from position ledger")
		}
	}
	return nil
}

func (c *LifecycleCash) Closed(ticker string, short bool, opened int, realized, commission float64, at time.Time) (entryAverage, exitAverage, pct float64, err error) {
	if err = c.Position(ticker, short, opened, 0, 0, realized, commission, at); err != nil {
		return
	}
	if c.Issue != "" || c.Events == 0 || c.EntryShares <= 0 || c.EntryShares != c.ExitShares {
		err = fmt.Errorf("complete lifecycle cash unavailable")
		return
	}
	entryAverage, exitAverage = c.EntryNotionalRub/float64(c.EntryShares), c.ExitNotionalRub/float64(c.ExitShares)
	pct = (realized - commission) / c.EntryNotionalRub * 100
	if !cashFinite(entryAverage) || !cashFinite(exitAverage) || !cashFinite(pct) {
		err = fmt.Errorf("lifecycle averages or return overflow")
	}
	return
}

func VerifyLifecycleCash(t Trade, at time.Time) error {
	c := t.CashFlow
	if c == nil {
		return fmt.Errorf("lifecycle cash unavailable")
	}
	gross := c.ExitNotionalRub - c.EntryNotionalRub
	if t.IsShort {
		gross = -gross
	}
	entry, exit, pct, err := c.Closed(t.Ticker, t.IsShort, t.Qty, gross, t.Commission, at)
	if err != nil || t.PnLPctBasis != LifecycleNotionalReturn || !CashAmountEqual(t.PnL, gross-t.Commission) || !CashAmountEqual(t.EntryPrice, entry) || !CashAmountEqual(t.ExitPrice, exit) || !CashAmountEqual(t.PnLPct, pct) ||
		t.CommissionSource == "broker" && c.UnconfirmedFees {
		return fmt.Errorf("closed trade differs from captured lifecycle cash")
	}
	return nil
}

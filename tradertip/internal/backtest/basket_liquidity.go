package backtest

import (
	"math"
	"math/big"
	"math/bits"
	"strconv"
	"time"
)

const basketLiquidityModel = "basket-closed-window-capacity-v1"

// BasketLiquidity declares a conservative OHLCV scenario, not exchange depth.
// All fields are research inputs. No configuration grants execution authority.
// ExtraSignalDelayBars delays admission after a signal candle closes; unknown
// network/queue latency is not certified by this coarse window model.
type BasketLiquidity struct {
	Participation, Availability float64
	EntryPriceBoundPct          float64
	ExtraSignalDelayBars        int
	// Zero preserves the historical per-bar diagnostic. An explicit aligned
	// period separates the participation allowance from source granularity.
	ParticipationWindowMinutes int  `json:",omitempty"`
	ExecutionIntervalMinutes   int  `json:",omitempty"`
	EntryTTLMinutes            int  `json:",omitempty"`
	CompactParticipationAudit  bool `json:",omitempty"`
}

type BasketLiquidityRequest struct {
	ID                                   int
	ParentRequestID                      int
	Ticker, Side, Kind, Reason           string
	WindowBegin, WindowEnd, RequestAt    time.Time
	Requested, Submitted                 int
	PriceBound, Stop, Take, CashReserved float64
	LimitTick, LimitMetadataID           string `json:",omitempty"`
}

type BasketLiquidityAttempt struct {
	RequestID                                  int
	Ticker, Side, Kind, Reason                 string
	WindowBegin, AvailableAt                   time.Time
	ObservedVolume, WindowCapacity, UsedBefore int
	Submitted, Filled, Cancelled, Remaining    int
	Price                                      float64
}

type BasketLiquidityAudit struct {
	Model                                                                    string
	Enabled, CapacityCertified, EconomicsValidated                           bool
	Assumptions                                                              *BasketLiquidity `json:",omitempty"`
	Windows, RequestedOrders, ObservedAttempts, PartialEntries, PartialExits int
	MaximumReservedCash                                                      float64
	Requests                                                                 []BasketLiquidityRequest  `json:",omitempty"`
	Attempts                                                                 []BasketLiquidityAttempt  `json:",omitempty"`
	Participation                                                            *BasketParticipationAudit `json:",omitempty"`
}

func basketDeclaredLiquidityModel(c *BasketLiquidity) string {
	if basketHasExecutionClock(c) {
		return basketClockModel
	}
	if c != nil && c.ParticipationWindowMinutes > 0 {
		return basketParticipationModel
	}
	return basketLiquidityModel
}

func newBasketLiquidityAudit(cfg *BasketLiquidity) BasketLiquidityAudit {
	a := BasketLiquidityAudit{Model: "legacy_unbounded_open_diagnostic"}
	if cfg != nil {
		copy := *cfg
		a.Enabled = true
		a.Model = basketDeclaredLiquidityModel(cfg)
		a.Assumptions = &copy
	}
	return a
}

func validateBasketLiquidity(a *BasketInputAudit, stocks []BasketStock, p BasketParams) {
	c := p.Liquidity
	if c == nil {
		return
	}
	for _, v := range []float64{c.Participation, c.Availability} {
		if !finiteBasketValue(v) || v <= 0 || v > 1 {
			a.note("", -1, "invalid_liquidity_fraction", true)
		}
	}
	if !finiteBasketValue(c.EntryPriceBoundPct) || c.EntryPriceBoundPct < 0 || c.EntryPriceBoundPct >= 1 || c.ExtraSignalDelayBars < 0 || c.ExtraSignalDelayBars > 1440 {
		a.note("", -1, "invalid_liquidity_price_or_delay", true)
	}
	if c.ParticipationWindowMinutes < 0 || c.ParticipationWindowMinutes > 1440 || c.ParticipationWindowMinutes > 0 && 1440%c.ParticipationWindowMinutes != 0 {
		a.note("", -1, "invalid_participation_period", true)
	}
	if c.CompactParticipationAudit && (c.ParticipationWindowMinutes <= 0 || !p.EntryJournal) {
		a.note("", -1, "compact_participation_requires_period_and_journal", true)
	}
	if !finiteBasketValue(p.Initial) || p.Initial <= 0 {
		a.note("", -1, "liquidity_capital_required", true)
	}
	for _, v := range []float64{p.Risk.PerTradeRisk, p.Risk.MaxPosShare, p.Risk.MaxDailyLoss} {
		if !finiteBasketValue(v) || v <= 0 || v > 1 {
			a.note("", -1, "liquidity_risk_limits_required", true)
		}
	}
	if p.Short && (!finiteBasketValue(p.Risk.MaxShortShare) || p.Risk.MaxShortShare <= 0 || p.Risk.MaxShortShare > 1) {
		a.note("", -1, "liquidity_short_limit_required", true)
	}
	for _, s := range stocks {
		sourceMinutes := s.IntervalMinutes
		if basketHasExecutionClock(c) {
			sourceMinutes = c.ExecutionIntervalMinutes
		}
		if c.ParticipationWindowMinutes > 0 && (sourceMinutes <= 0 || sourceMinutes > c.ParticipationWindowMinutes || c.ParticipationWindowMinutes%sourceMinutes != 0) {
			a.note(s.Ticker, -1, "participation_source_interval_mismatch", true)
		}
		if s.IntervalMinutes <= 0 {
			a.note(s.Ticker, -1, "liquidity_known_interval_required", true)
		}
		for i, b := range s.Candles {
			if b.Volume > 1<<53 {
				a.note(s.Ticker, i, "liquidity_volume_not_exact", true)
			}
		}
	}
}

type basketVolumeLimit struct {
	numerator, denominator uint64
	wide                   *big.Rat
}

// Parse the declared decimal fractions once. Both representations are exact
// and immutable for the lifetime of the simulation or participation budget.
func newBasketVolumeLimit(participation, availability float64) basketVolumeLimit {
	if !(participation > 0 && participation <= 1 && availability > 0 && availability <= 1) {
		return basketVolumeLimit{}
	}
	var part, available big.Rat
	if _, ok := part.SetString(strconv.FormatFloat(participation, 'g', -1, 64)); !ok {
		return basketVolumeLimit{}
	}
	if _, ok := available.SetString(strconv.FormatFloat(availability, 'g', -1, 64)); !ok {
		return basketVolumeLimit{}
	}
	fraction := new(big.Rat).Mul(&part, &available)
	num, den := fraction.Num(), fraction.Denom()
	if num.IsUint64() && den.IsUint64() {
		return basketVolumeLimit{numerator: num.Uint64(), denominator: den.Uint64()}
	}
	return basketVolumeLimit{wide: fraction}
}

func (c basketVolumeLimit) shares(volume float64, lot int) int {
	if lot <= 0 || !(volume > 0 && volume <= float64(participationMaxVolume)) || volume != math.Trunc(volume) {
		return 0
	}
	var shares uint64
	if c.denominator != 0 {
		high, low := bits.Mul64(uint64(volume), c.numerator)
		// The fraction is at most one, so the quotient fits in uint64.
		shares, _ = bits.Div64(high, low, c.denominator)
	} else if c.wide != nil {
		var count, product big.Int
		product.Mul(count.SetUint64(uint64(volume)), c.wide.Num())
		shares = product.Quo(&product, c.wide.Denom()).Uint64()
	}
	shares -= shares % uint64(lot)
	if shares > uint64(^uint(0)>>1) {
		return 0
	}
	return int(shares)
}

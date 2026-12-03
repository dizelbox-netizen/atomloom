package backtest

// Resolution calibration re-prices sealed historical entry requests. It does
// not propagate changed fills through positions, exits or a capital account.
import (
	"fmt"
	"math"
	"sort"
	"time"

	"tradertip/internal/moex"
)

const BasketResolutionFirstMinute = "first_1m_ioc"
const BasketResolutionSameHorizon = "same_5m_horizon"

var resolutionMSK = time.FixedZone("MSK", 3*3600)

type BasketResolutionOrigin struct {
	Attempt    BasketAttempt
	ResultHash string
}
type BasketResolutionMinute struct {
	Begin, AvailableAt        time.Time
	Capacity, RemainingBefore int
	Shares                    int
	Price, QuotedPrice, Fee   float64
	Reason                    string
}
type BasketResolutionRow struct {
	Request                                  BasketLiquidityRequest
	Coarse                                   BasketLiquidityAttempt
	Minutes                                  []BasketResolutionMinute
	FineFilled, FineCancelled, MatchedShares int
	MatchedCoarseValue, MatchedFineValue     float64
	PairedPriceDifferenceRub                 float64
	FineCommission                           float64
}
type BasketResolutionReport struct {
	Schema, Scope, Mode, Error                                   string
	Origin                                                       BasketResolutionOrigin
	CoarseDataID, MinuteDataID, ParentConfigID                   string
	Requests, CoarseFilledRequests, FineFilledRequests           int
	CoarseFilledShares, FineFilledShares, MatchedShares          int
	CoarseUnfilledFineFilled, CoarseFilledFineUnfilled           int
	PairedPriceDifferenceRub, FineCommission                     float64
	Rows                                                         []BasketResolutionRow
	PortfolioReturnAvailable, EconomicsValidated, LiveAuthorized bool
}

func resolutionMetadataIDs(s BasketStock) []string {
	var ids []string
	for _, m := range s.Metadata {
		ids = append(ids, m.Info().ID)
	}
	sort.Strings(ids)
	return ids
}

func resolutionWindow(p BasketParams, limit basketVolumeLimit, ticker string, candle moex.Candle, end time.Time, lot int) (capacity int, reason string, cancel bool) {
	physical := basketExecutionWindow(p, ticker, candle.Begin, end)
	if physical.Allowed {
		capacity = limit.shares(float64(candle.Volume), lot)
	}
	if known := basketCalendarEntry(p, ticker, candle.Begin, end, end); !known.Allowed {
		return capacity, known.Reason, true
	}
	return capacity, physical.Reason, false
}

// CompareBasketEntryResolution is a conditional order diagnostic. Parent
// receipts are authenticated by the caller's durable store; these additional
// bindings reject changed parameters, data and execution claims. No authority
// can be obtained by fabricating a matching declaration and hashes.
func CompareBasketEntryResolution(origin BasketResolutionOrigin, parent *BasketResult, coarse, minutes []BasketStock, p BasketParams, mode string) (out *BasketResolutionReport) {
	out = &BasketResolutionReport{Schema: "basket-entry-resolution-v1", Scope: "conditional_sealed_entry_orders_not_portfolio_return", Mode: mode, Origin: origin}
	reject := func(reason string) *BasketResolutionReport {
		return &BasketResolutionReport{Schema: out.Schema, Scope: out.Scope, Mode: out.Mode, Origin: out.Origin,
			CoarseDataID: out.CoarseDataID, MinuteDataID: out.MinuteDataID, ParentConfigID: out.ParentConfigID, Error: reason}
	}
	if mode != BasketResolutionFirstMinute && mode != BasketResolutionSameHorizon {
		return reject("unsupported resolution mode")
	}
	if parent == nil || parent.Full.InputError != "" || parent.Full.Research == nil || len(parent.Full.ResearchArtifact) == 0 ||
		!origin.Attempt.Recorded || origin.Attempt.State != "TESTED" || origin.Attempt.ID == "" || !basketValidDigest(origin.Attempt.CodeID) || !basketValidDigest(origin.Attempt.TerminalHash) || !basketValidDigest(origin.ResultHash) {
		return reject("recorded parent execution evidence required")
	}
	profile, e := ParseBasketResearchProfile(parent.Full.ResearchArtifact)
	if e != nil || profile.Info().ID != parent.Full.Research.ID || parent.Full.Research.DeclaredCodeID != origin.Attempt.CodeID || parent.Full.Research.AttemptID != origin.Attempt.ID || !parent.Full.Research.BindingsConsistent {
		return reject("parent execution profile differs from receipt")
	}
	if p.Short || p.Leverage > 1 || p.EntryPolicy != nil || p.Liquidity == nil || basketDeclaredLiquidityModel(p.Liquidity) != basketLiquidityModel ||
		!p.EntryJournal || !p.RequireMetadataCoverage || !parent.LiquidityExecution.Enabled || parent.LiquidityExecution.Model != basketLiquidityModel {
		return reject("explicit baseline long-only execution declaration required")
	}
	liquidity := *p.Liquidity
	p.Liquidity = &liquidity
	volumeLimit := newBasketVolumeLimit(liquidity.Participation, liquidity.Availability)
	p.Signals = nil
	p.ResearchProfile = nil
	p.RequireResearchProfile = false
	parameters, e := basketResearchParameters(p)
	if e != nil || basketDigest(parameters) != profile.Info().ConfigID {
		return reject("calibration parameters differ from parent")
	}
	if a := ValidateBasketInputs(coarse, p); a.FatalCount > 0 {
		return reject(a.RejectionReason())
	}
	if a := ValidateBasketInputs(minutes, p); a.FatalCount > 0 {
		return reject(a.RejectionReason())
	}
	if len(coarse) == 0 || len(coarse) != len(minutes) || profile.Info().DataID != signalCacheDataID(coarse) {
		return reject("calibration parent data mismatch")
	}
	fine := map[string]BasketStock{}
	source := map[string]BasketStock{}
	byMinute := map[string]map[int64]moex.Candle{}
	byCoarse := map[string]map[int64]moex.Candle{}
	for _, s := range minutes {
		if s.IntervalMinutes != 1 || len(s.AI) != 0 || s.WarmupBars != 0 {
			return reject("explicit unmodified minute observations required")
		}
		fine[s.Ticker] = s
		byMinute[s.Ticker] = map[int64]moex.Candle{}
		for _, c := range s.Candles {
			if c.Begin.Second() != 0 || c.Begin.Nanosecond() != 0 {
				return reject("unaligned minute observations")
			}
			byMinute[s.Ticker][c.Begin.Unix()] = c
		}
	}
	for _, s := range coarse {
		f, ok := fine[s.Ticker]
		if !ok || s.IntervalMinutes != 5 || s.Lot != f.Lot || len(s.AI) != 0 || fmt.Sprint(resolutionMetadataIDs(s)) != fmt.Sprint(resolutionMetadataIDs(f)) {
			return reject("calibration units or metadata differ")
		}
		source[s.Ticker] = s
		byCoarse[s.Ticker] = map[int64]moex.Candle{}
		for _, c := range s.Candles {
			if c.Begin.In(resolutionMSK).Minute()%5 != 0 || c.Begin.Second() != 0 || c.Begin.Nanosecond() != 0 {
				return reject("parent source is not aligned five-minute data")
			}
			var agg moex.Candle
			for i := 0; i < 5; i++ {
				m, ok := byMinute[s.Ticker][c.Begin.Add(time.Duration(i)*time.Minute).Unix()]
				if !ok {
					return reject("minute source missing inside parent candle")
				}
				if i == 0 {
					agg = m
				} else {
					agg.High = math.Max(agg.High, m.High)
					agg.Low = math.Min(agg.Low, m.Low)
					agg.Close = m.Close
					if m.Volume > (1<<53)-agg.Volume {
						return reject("minute aggregate volume overflow")
					}
					agg.AddVolume(m)
				}
			}
			if agg.Open != c.Open || agg.High != c.High || agg.Low != c.Low || agg.Close != c.Close || agg.Volume != c.Volume {
				return reject("minute aggregation differs from parent OHLCV")
			}
			if p.ObservedTurnoverCurrency != "" && !moex.TurnoverValuesEqual(agg.TradedValue, c.TradedValue) {
				return reject("minute aggregate turnover differs from parent")
			}
			byCoarse[s.Ticker][c.Begin.Unix()] = c
		}
	}
	out.CoarseDataID = profile.Info().DataID
	out.MinuteDataID = signalCacheDataID(minutes)
	out.ParentConfigID = profile.Info().ConfigID
	coarsePrices := newBasketPrices(coarse, p)
	finePrices := newBasketPrices(minutes, p)
	attempts := map[int]BasketLiquidityAttempt{}
	for _, a := range parent.LiquidityExecution.Attempts {
		if a.Kind == "entry_ioc" {
			if _, ok := attempts[a.RequestID]; ok {
				return reject("duplicate parent entry attempt")
			}
			attempts[a.RequestID] = a
		}
	}
	seen := map[int]bool{}
	for _, r := range parent.LiquidityExecution.Requests {
		if r.ID <= 0 || seen[r.ID] {
			return reject("invalid parent request identity")
		}
		seen[r.ID] = true
		if r.Kind != "entry_ioc" {
			continue
		}
		s, ok := source[r.Ticker]
		c, covered := byCoarse[r.Ticker][r.WindowBegin.Unix()]
		a, measured := attempts[r.ID]
		if !ok || !covered || !measured || r.Side != "BUY" || !r.RequestAt.Equal(r.WindowBegin) || !r.WindowEnd.Equal(r.WindowBegin.Add(5*time.Minute)) || r.Submitted <= 0 || r.Submitted%s.Lot != 0 || r.Submitted > r.Requested || !finiteBasketValue(r.PriceBound) || r.PriceBound <= 0 || !finiteBasketValue(r.CashReserved) || r.CashReserved <= 0 {
			return reject("invalid or unsupported sealed entry request")
		}
		delete(attempts, r.ID)
		if d := basketCalendarEntry(p, r.Ticker, r.WindowBegin, r.WindowEnd, r.RequestAt); !d.Allowed {
			return reject("parent entry admission rejected: " + d.Reason)
		}
		if issue := coarsePrices.workingLimitIssue(r.Ticker, r.WindowBegin, r.PriceBound); issue != "" {
			return reject(issue)
		}
		quote, failure := coarsePrices.at(r.Ticker, r.WindowBegin, c.High, true)
		if failure != "" {
			return reject("parent price cannot be reconstructed")
		}
		if (r.LimitTick != "" || r.LimitMetadataID != "") && (r.LimitTick != quote.Tick || r.LimitMetadataID != quote.MetadataID) {
			return reject("parent limit metadata differs")
		}
		cap, calendarReason, _ := resolutionWindow(p, volumeLimit, r.Ticker, c, r.WindowEnd, s.Lot)
		q := r.Submitted
		if q > cap {
			q = cap
		}
		why := "filled"
		if calendarReason != "" {
			q = 0
			why = calendarReason
		} else if quote.Price > r.PriceBound {
			q = 0
			why = "entry_price_bound_not_met"
		} else if q == 0 {
			why = "window_capacity_exhausted"
		}
		price := quote.Price
		if q == 0 {
			price = 0
		}
		if a.Ticker != r.Ticker || a.Side != r.Side || a.Submitted != r.Submitted || a.ObservedVolume != c.Volume || a.WindowCapacity != cap || a.UsedBefore != 0 || a.Filled != q || a.Cancelled != r.Submitted-q || a.Remaining != 0 || a.Reason != why || a.Price != price || !a.WindowBegin.Equal(r.WindowBegin) || !a.AvailableAt.Equal(r.WindowEnd) {
			return reject("parent entry attempt cannot be reproduced or capacity is coupled")
		}
		if r.CashReserved+1e-6 < float64(r.Submitted)*r.PriceBound*(1+p.Cost.CommissionPct) {
			return reject("parent request cash reservation insufficient")
		}
		row := BasketResolutionRow{Request: r, Coarse: a}
		remaining := r.Submitted
		count := 5
		if mode == BasketResolutionFirstMinute {
			count = 1
		}
		calendarCancelled := false
		for i := 0; i < count; i++ {
			m := byMinute[r.Ticker][r.WindowBegin.Add(time.Duration(i)*time.Minute).Unix()]
			end := m.Begin.Add(time.Minute)
			quote, failure := finePrices.at(r.Ticker, m.Begin, m.High, true)
			if failure != "" {
				return reject("minute price cannot be reconstructed")
			}
			capacity, calendarReason, cancel := resolutionWindow(p, volumeLimit, r.Ticker, m, end, s.Lot)
			if d := basketCalendarEntry(p, r.Ticker, m.Begin, end, m.Begin); !d.Allowed {
				calendarReason, cancel = d.Reason, true
			}
			fill := remaining
			if fill > capacity {
				fill = capacity
			}
			reason := "filled"
			if remaining == 0 {
				fill = 0
				reason = "request_already_filled"
			} else if calendarCancelled {
				fill = 0
				reason = "request_cancelled_by_calendar"
			} else if calendarReason != "" {
				fill = 0
				reason = calendarReason
				calendarCancelled = cancel
			} else if quote.Price > r.PriceBound {
				fill = 0
				reason = "price_bound_not_met"
			} else if fill == 0 {
				reason = "capacity_exhausted"
			}
			actual := quote.Price
			if fill == 0 {
				actual = 0
			}
			fee := actual * float64(fill) * p.Cost.CommissionPct
			row.Minutes = append(row.Minutes, BasketResolutionMinute{Begin: m.Begin, AvailableAt: end, Capacity: capacity, RemainingBefore: remaining, Shares: fill, Price: actual, QuotedPrice: quote.Price, Fee: fee, Reason: reason})
			row.FineFilled += fill
			row.FineCommission += fee
			remaining -= fill
		}
		row.FineCancelled = remaining
		row.MatchedShares = row.FineFilled
		if row.MatchedShares > a.Filled {
			row.MatchedShares = a.Filled
		}
		needed := row.MatchedShares
		for _, m := range row.Minutes {
			n := m.Shares
			if n > needed {
				n = needed
			}
			row.MatchedFineValue += float64(n) * m.Price
			needed -= n
		}
		row.MatchedCoarseValue = float64(row.MatchedShares) * a.Price
		row.PairedPriceDifferenceRub = row.MatchedCoarseValue - row.MatchedFineValue
		out.Requests++
		out.CoarseFilledShares += a.Filled
		out.FineFilledShares += row.FineFilled
		out.MatchedShares += row.MatchedShares
		if a.Filled > 0 {
			out.CoarseFilledRequests++
		}
		if row.FineFilled > 0 {
			out.FineFilledRequests++
		}
		if a.Filled == 0 && row.FineFilled > 0 {
			out.CoarseUnfilledFineFilled++
		}
		if a.Filled > 0 && row.FineFilled == 0 {
			out.CoarseFilledFineUnfilled++
		}
		out.PairedPriceDifferenceRub += row.PairedPriceDifferenceRub
		out.FineCommission += row.FineCommission
		out.Rows = append(out.Rows, row)
	}
	if len(attempts) != 0 {
		return reject("parent entry request/attempt coverage differs")
	}
	return out
}

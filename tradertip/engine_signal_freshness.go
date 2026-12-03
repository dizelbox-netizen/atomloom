package main

import (
	"errors"
	"fmt"
	"math"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/moex"
	"tradertip/internal/openingrange"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

const entrySourceOutsideConfirmedSession = "entry_source_candle_outside_confirmed_session"

var errEntryCandleOutsideConfirmedSession = errors.New("закрытая свеча для входа не целиком в текущей непрерывной фазе торгов TQBR")

// Observe the primary response before secondary timeframe/AI calls. Returning
// old data now never changes its source bar timestamp into the receipt time.
func entryMarketFromCandles(candles []moex.Candle, interval int, received time.Time) (*trades.EntryMarketData, string) {
	if len(candles) == 0 {
		return nil, "entry_data_missing"
	}
	var previous time.Time
	for _, c := range candles {
		if c.Begin.IsZero() || c.Begin.After(received) || (!previous.IsZero() && !c.Begin.After(previous)) {
			return nil, "entry_data_noncausal_or_unordered"
		}
		for _, v := range []float64{c.Open, c.High, c.Low, c.Close} {
			if v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
				return nil, "entry_data_invalid_ohlcv"
			}
		}
		if c.Low > c.High || c.Open < c.Low || c.Open > c.High || c.Close < c.Low || c.Close > c.High || c.Volume < 0 {
			return nil, "entry_data_invalid_ohlcv"
		}
		previous = c.Begin
	}
	m := &trades.EntryMarketData{BarBegin: previous, ObservedAt: received, IntervalMinutes: interval}
	if err := m.ValidateFreshness(received); err != nil {
		return m, err.Error()
	}
	return m, ""
}

func recordEntryMarketDependency(market *trades.EntryMarketData, cs []moex.Candle, interval int, received time.Time, receiptID string, sourceErr error) string {
	if sourceErr != nil {
		return "entry_dependency_read_failed"
	}
	m, issue := entryMarketFromCandles(cs, interval, received)
	if issue != "" && !(issue == "entry_source_bar_expired" && interval == 15 && receiptID != "") {
		return "entry_dependency_" + issue
	}
	if market == nil {
		return "entry_market_data_missing"
	}
	d := trades.EntryTimeframeObservation{BarBegin: m.BarBegin, ObservedAt: m.ObservedAt, IntervalMinutes: interval, VolumeReceiptID: receiptID}
	if received.After(d.BarValidUntil()) {
		return "entry_dependency_entry_source_bar_expired"
	}
	market.Dependencies = append(market.Dependencies, d)
	return ""
}

func (e *Engine) rememberEntryMarkets(quotes []Quote) {
	markets := map[string]*trades.EntryMarketData{}
	seen := map[string]bool{}
	for _, q := range quotes {
		if seen[q.Ticker] {
			delete(markets, q.Ticker)
			continue
		}
		seen[q.Ticker] = true
		if q.Error == "" && q.EntryDataIssue == "" && !q.SanityBad && q.Price > 0 && q.EntryMarket != nil {
			markets[q.Ticker] = trades.CopyEntryMarketData(q.EntryMarket)
		}
	}
	e.mu.Lock()
	e.entryMarkets = markets // Never restore this current-data cache from a checkpoint.
	e.mu.Unlock()
}

func (e *Engine) entryFreshnessRequired() bool {
	if _, required := e.br.(broker.AccountSnapshotter); required {
		return true
	}
	// Unknown adapters fail closed. Only explicitly marked deterministic test
	// fixtures omit current market data; implementations live in _test.go.
	_, offlineFixture := e.br.(interface{ offlineEntryTimingFixture() })
	return !offlineFixture
}

func (e *Engine) checkEntryFreshness(a Action, now time.Time) error {
	if a.EntryDecision != nil && a.EntryDecision.Market != nil {
		hasSandboxVolume := a.EntryDecision.Market.VolumeReceiptID != ""
		for _, dependency := range a.EntryDecision.Market.Dependencies {
			hasSandboxVolume = hasSandboxVolume || dependency.VolumeReceiptID != ""
		}
		mode, ok := e.br.(interface{ Live() bool })
		if hasSandboxVolume && (!ok || mode.Live()) {
			return fmt.Errorf("Sandbox volume evidence cannot authorize a LIVE entry")
		}
	}
	required := e.entryFreshnessRequired()
	if a.EntryDecision == nil && !required {
		return nil
	}
	if err := a.EntryDecision.ValidateFreshness(now, required); err != nil {
		return fmt.Errorf("new entry denied by signal freshness: %w", err)
	}
	if a.EntryDecision != nil && !e.sessionSchedule.entryCandleAllowed(a.Ticker, a.EntryDecision.Market, now) {
		return errEntryCandleOutsideConfirmedSession
	}
	return nil
}

// Manual/API requests get the server receipt time, not lock-acquisition time.
// No model indicators are manufactured: these records cannot train a model
// that requires the original full feature vector.
func (e *Engine) stampRequestedEntry(a Action, received time.Time) (Action, error) {
	required := e.entryFreshnessRequired()
	e.mu.Lock()
	_, behaviorRequired := e.cfg.Behavior[a.Ticker]
	var behavioral *trades.EntryBehavior
	if r := e.behRuntime[a.Ticker]; r.Evidence != nil {
		behavioral = trades.CopyEntryBehavior(r.Evidence)
	}
	e.mu.Unlock()
	if !required && !behaviorRequired {
		return a, nil
	}
	e.mu.Lock()
	market := trades.CopyEntryMarketData(e.entryMarkets[a.Ticker])
	e.mu.Unlock()
	if market == nil && required {
		return a, fmt.Errorf("current source data unavailable for requested entry")
	}
	if market != nil {
		if err := market.ValidateFreshness(received); err != nil {
			return a, err
		}
	}
	if behaviorRequired && (behavioral == nil || behavioral.ValidateAt(a.Ticker, received) != nil) {
		return a, fmt.Errorf("current behavior context unavailable for requested entry")
	}
	price := a.Price
	if price <= 0 {
		return a, fmt.Errorf("requested entry requires a limit price")
	}
	strategy := "api-request"
	if isAgentReason(a.Reason) {
		strategy = agentReasonPrefix
	}
	d, err := trades.SealEntryDecision(trades.EntryDecision{At: received, Ticker: a.Ticker, Buy: a.IsBuy,
		ReferencePrice: price, Market: market, Behavior: behavioral, PolicyID: a.PolicyID, PolicyContextID: a.PolicyContextID, Strategy: strategy})
	a.EntryDecision = d
	return a, err
}

// Caller holds mu (as does cancelMatching). Classify the remaining exposure
// against the current position so a buy-to-cover is not expired as a long entry.
func (e *Engine) workingOrderEntryLocked(p *PendingOrder) bool {
	if p.Protect || p.Cover {
		return false
	}
	if !p.IsBuy && !p.Short {
		return false
	} // An unverified exit never becomes an entry intent.
	held := 0
	if lp := e.ledger[p.Ticker]; lp != nil {
		held = lp.qty
	}
	return manualEntry(Action{Ticker: p.Ticker, IsBuy: p.IsBuy, Shares: p.Shares - p.Filled}, held)
}

func (e *Engine) activeWorkingEntryLocked(p *PendingOrder) bool {
	return p != nil && (p.Status == statusWorking || p.Status == statusPartial) && p.OrderID != "" && e.workingOrderEntryLocked(p)
}

func (e *Engine) hasActiveWorkingEntries() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, p := range e.pending {
		if e.activeWorkingEntryLocked(p) {
			return true
		}
	}
	return false
}

func (e *Engine) workingEntryCancellationReasonLocked(p *PendingOrder, now time.Time, selectionErr error) string {
	if !e.activeWorkingEntryLocked(p) {
		return ""
	}
	if e.portfolioRoot != "" && (selectionErr != nil || p.PortfolioSelectionID != e.portfolioSelectionID()) {
		return "снята: торговый профиль заявки больше не подтверждён"
	}
	if profile := e.portfolioProfile; profile != nil {
		if err := profile.grant.CheckDefinition(profile.startup, now); err != nil {
			return "снята — " + err.Error()
		}
	}
	const expired = "снята: истёк срок решения/данных либо закрыто окно входов"
	venue := e.sessionSchedule.decision(e.iday, p.Ticker, now)
	if !venue.EntryAllowed || venue.configuredWindowReason(e.cfg, now) != "" ||
		e.sessionSchedule == nil && restingEntryCutoffReached(now) ||
		e.behaviorEntryIssueLocked(Action{Ticker: p.Ticker, IsBuy: p.IsBuy, EntryDecision: p.EntryDecision}, now) != "" {
		return expired
	}
	if d := p.EntryDecision; d != nil && strategy.IsOpeningRange(d.Strategy) {
		if deadline := e.orbWorkingEntryExpiryLocked(p); deadline.IsZero() || now.Before(d.At) || !now.Before(deadline) {
			return "снята по сроку или условиям лимитной заявки ORB"
		}
		if !e.sessionSchedule.openingRangePhaseAllowed(p.Ticker, d.Market, now) {
			return "снята: " + errOpeningRangeProfile.Error()
		}
		return ""
	}
	required := e.entryFreshnessRequired()
	if (p.EntryDecision != nil || required) && p.EntryDecision.ValidateFreshness(now, required) != nil {
		return expired
	}
	if p.EntryDecision != nil && !e.sessionSchedule.entryCandleAllowed(p.Ticker, p.EntryDecision.Market, now) {
		return "снята: " + errEntryCandleOutsideConfirmedSession.Error()
	}
	return ""
}

// An already accepted ORB limit can rest until the reviewed execution window
// ends. Creating or resubmitting a limit still requires fresh M1 data.
func (e *Engine) orbWorkingEntryExpiryLocked(p *PendingOrder) time.Time {
	if !e.activeWorkingEntryLocked(p) {
		return time.Time{}
	}
	d, profile := p.EntryDecision, e.portfolioProfile
	if d == nil || !strategy.IsOpeningRange(d.Strategy) ||
		!p.IsBuy || p.Short || p.Price <= 0 || p.ExecutionType != "limit" ||
		e.portfolioRoot == "" || profile == nil || profile.startup == nil || profile.grant == nil || profile.grant.RecoveryOnly() ||
		p.PortfolioSelectionID == "" || p.PortfolioSelectionID != profile.grant.selectionID ||
		e.checkPortfolioAccount(profile) != nil {
		return time.Time{}
	}
	variant, err := strategy.OpeningRangeSelection(profile.startup.TechnicalOnly())
	if err != nil || d.Strategy != variant || d.Ticker != p.Ticker || !d.Buy ||
		d.PolicyID != p.PolicyID || d.PolicyContextID != p.PolicyContextID ||
		d.ValidateFreshness(d.At, true) != nil || d.Market.VolumeReceiptID == "" ||
		d.Market.IntervalMinutes != 1 || !profile.startup.UsesMarket(p.Ticker, 1) {
		return time.Time{}
	}
	signalAt := d.Market.BarBegin.Add(time.Minute)
	if !signalAt.Equal(signalAt.Truncate(openingrange.ReviewedSignalMinutes * time.Minute)) {
		return time.Time{}
	}
	// The registered tape opens the first execution minute at the M5 close.
	// A delayed broker response or partial fill cannot extend that window.
	return signalAt.Add(openingrange.ReviewedEntryMinutes * time.Minute)
}

func (e *Engine) nextORBWorkingExpiry(now time.Time) time.Time {
	if e.portfolioProfile == nil {
		return time.Time{}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	var next time.Time
	for _, p := range e.pending {
		deadline := e.orbWorkingEntryExpiryLocked(p)
		if deadline.IsZero() {
			continue
		}
		venue := e.sessionSchedule.decision(e.iday, p.Ticker, now)
		approval := e.portfolioProfile.grant.Review()
		for _, bound := range []time.Time{venue.effectiveEntryDeadline(e.cfg, now), venue.ValidUntil, approval.ExpiresAt} {
			if !bound.IsZero() && bound.Before(deadline) {
				deadline = bound
			}
		}
		if next.IsZero() || deadline.Before(next) {
			next = deadline
		}
	}
	return next
}

func (e *Engine) hasExpiredWorkingEntries(now time.Time, selectionErr error) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, p := range e.pending {
		if e.workingEntryCancellationReasonLocked(p, now, selectionErr) != "" {
			return true
		}
	}
	return false
}

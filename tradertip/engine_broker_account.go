package main

import (
	"context"
	"fmt"
	"math"
	"time"

	"tradertip/internal/broker"
)

// Called under orderMu at the final submission boundary. The production broker
// implements AccountSnapshotter in both SANDBOX and LIVE. Legacy test/replay
// adapters retain their existing deterministic execution contract.
func (e *Engine) checkBrokerAccount(a Action, market bool) error {
	_, err := e.checkBrokerAccountEvidence(a, market)
	return err
}

func (e *Engine) checkBrokerAccountEvidence(a Action, market bool) (*brokerEntryEvidence, error) {
	return e.checkBrokerAccountEvidenceContext(context.Background(), a, market, positionObservationBasis{})
}

func (e *Engine) checkBrokerAccountEvidenceContext(ctx context.Context, a Action, market bool, beforeExitPreparation positionObservationBasis) (*brokerEntryEvidence, error) {
	ctx, cancel, err := boundedEngineContext(ctx, broker.AccountSnapshotTTL)
	if err != nil {
		return nil, reductionReadError(a, err)
	}
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, reductionReadError(a, err)
	}
	if _, ok := e.br.(broker.AccountSnapshotter); !ok {
		return nil, nil
	}
	e.mu.Lock()
	localLedger, ledgerErr := e.entryEvidenceLedgerLocked()
	epoch := e.positionEpoch
	runID, runReady := e.positionSigner.prefix, e.positionSigner.ready
	ledger := make(map[string]int, len(e.ledger))
	for ticker, p := range e.ledger {
		if p != nil && p.qty != 0 {
			ledger[ticker] = p.qty
		}
	}
	e.mu.Unlock()
	held := ledger[a.Ticker]
	if !manualEntry(a, held) {
		return nil, e.checkBrokerReductionContext(ctx, a, held, beforeExitPreparation)
	}
	if ledgerErr != nil {
		return nil, ledgerErr
	}
	if !runReady || !validPositionRunID(runID) {
		return nil, fmt.Errorf("native broker preflight runtime identity unavailable")
	}
	if market {
		return nil, fmt.Errorf("new exposure requires a limit price")
	}
	started := time.Now()
	observed := &entryPreflightObservation{Schema: entryPreflightRunSchema, StartedAt: started, Action: financialAction(a), PositionEpoch: epoch, PositionRunID: runID, Ledger: preflightLedger(localLedger)}
	snapshot, err := broker.ReadAccountSnapshotContext(ctx, e.br)
	if err != nil {
		return nil, err
	}
	observed.Account = snapshot
	if snapshot.Valuation != "broker_market" || snapshot.Equity <= 0 {
		return nil, fmt.Errorf("positive broker-valued equity required")
	}
	for _, p := range snapshot.Positions {
		if ledger[p.Ticker] != p.Qty {
			return nil, fmt.Errorf("position %s differs from ledger; reconcile first", p.Ticker)
		}
		delete(ledger, p.Ticker)
	}
	if len(ledger) != 0 {
		return nil, fmt.Errorf("ledger position missing at broker; reconcile first")
	}
	brokerReserved, err := e.checkBrokerWorkingOrdersContextObserved(ctx, &observed.Working)
	if err != nil {
		return nil, err
	}
	state, err := e.updateRiskCheckpointObserved(snapshot, time.Now(), &observed.RiskUpdate)
	if err != nil {
		return nil, err
	}
	if state.Halted {
		return nil, fmt.Errorf("entry blocked by current account equity: %s", state.HaltReason)
	}
	if err := e.checkEntryStopRiskObserved(a, snapshot.Equity, &observed.StopRisk); err != nil {
		return nil, err
	}
	q, err := broker.ReadQuote(ctx, e.br, a.Ticker)
	quoteCheckedAt := time.Now()
	if err != nil {
		return nil, fmt.Errorf("fresh two-sided broker quote required for entry: %w", err)
	}
	if !broker.ValidEntryQuote(q, quoteCheckedAt) {
		return nil, fmt.Errorf("fresh two-sided broker quote required for entry")
	}
	quotes := []broker.Quote{q}
	observed.Quotes = []entryQuoteObservation{{a.Ticker, q, quoteCheckedAt}}
	price := math.Max(a.Price, q.Ask)
	notional := price * float64(a.Shares)
	// Apply the owner concentration cap to the resulting position, including
	// manual/agent additions. PositionSize only protects strategy-generated sizes.
	observed.RiskConfig = e.rk.Config()
	observed.MaxOrderShare = e.cfg.MaxShare
	limit := observed.RiskConfig.MaxPosShare
	if !a.IsBuy {
		limit = observed.RiskConfig.MaxShortShare
	}
	if !validFractionFlag(limit, true) || !validFractionFlag(e.cfg.MaxShare, true) {
		return nil, fmt.Errorf("invalid position or order risk limit")
	}
	resulting := (math.Abs(float64(held)) + float64(a.Shares)) * price
	if math.IsNaN(resulting) || math.IsInf(resulting, 0) || (limit > 0 && resulting > snapshot.Equity*limit) {
		return nil, fmt.Errorf("resulting position exceeds risk concentration limit")
	}
	if e.cfg.MaxShare > 0 && notional > snapshot.Equity*e.cfg.MaxShare {
		return nil, fmt.Errorf("order exceeds per-order capital share limit")
	}
	_, cost := e.cost.TotalCost(price, a.Shares, a.IsBuy)
	reserve := math.Max(notional*.002, cost)
	shortPrices := make(map[string]float64)
	for _, p := range snapshot.Positions {
		if p.Qty >= 0 {
			continue
		}
		quote, err := broker.ReadQuote(ctx, e.br, p.Ticker)
		quoteCheckedAt := time.Now()
		if err != nil || !broker.ValidEntryQuote(quote, quoteCheckedAt) {
			return nil, fmt.Errorf("fresh quote required to reserve short collateral for %s", p.Ticker)
		}
		shortPrices[p.Ticker] = quote.Ask
		quotes = append(quotes, quote)
		observed.Quotes = append(observed.Quotes, entryQuoteObservation{p.Ticker, quote, quoteCheckedAt})
	}
	leverage := e.ShortLeverage()
	shortNotional, shortMargin := broker.ShortCollateral(snapshot.Positions, shortPrices, leverage)
	available := snapshot.Spendable(math.Max(e.reservedObserved(&observed.Reservations), brokerReserved), shortNotional, shortMargin)
	if math.IsNaN(notional+reserve) || math.IsInf(notional+reserve, 0) || available < notional+reserve {
		return nil, fmt.Errorf("insufficient verified RUB cash including cost reserve")
	}
	observed.AccountCheckedAt = time.Now()
	if err := snapshot.Validate(observed.AccountCheckedAt); err != nil {
		return nil, err
	}
	observed.ShortLeverage, observed.ShortNotional, observed.ShortMargin = leverage, shortNotional, shortMargin
	observed.UpperPrice, observed.Notional, observed.ResultingNotional, observed.CostReserve, observed.Spendable = price, notional, resulting, reserve, available
	base := entryCapitalFraction(e.cfg.MaxShare, limit)
	basis := &brokerEntryEvidence{owner: e, ticker: a.Ticker, buy: a.IsBuy, shares: a.Shares, price: a.Price, upperPrice: price,
		stopDist:     a.StopDist,
		baseFraction: base, startedAt: started, account: snapshot, quotes: quotes, positionEpoch: epoch, positionRunID: runID, ledger: localLedger, preflight: observed}
	if err := e.checkCurrentBrokerEntryEvidence(a, basis); err != nil {
		return nil, err
	}
	observed.CompletedAt = time.Now()
	return basis, nil
}

// Both SANDBOX and LIVE entries must account for orders created elsewhere, and
// for local orders that disappeared or filled since the last polling cycle.
// The caller holds orderMu; this is a check, not an automatic reconciliation.
func (e *Engine) checkBrokerWorkingOrders() (float64, error) {
	return e.checkBrokerWorkingOrdersContext(context.Background())
}

func (e *Engine) checkBrokerWorkingOrdersContext(ctx context.Context) (float64, error) {
	return e.checkBrokerWorkingOrdersContextObserved(ctx, nil)
}

func (e *Engine) checkBrokerWorkingOrdersContextObserved(ctx context.Context, observation *entryWorkingObservation) (float64, error) {
	started := time.Now()
	orders, err := broker.ReadWorkingOrders(ctx, e.br)
	if err != nil {
		return 0, fmt.Errorf("cannot verify working orders: %w", err)
	}
	if len(orders) > 4096 {
		return 0, fmt.Errorf("working-order observation exceeds bounded entry budget")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.pending) > 4096 {
		return 0, fmt.Errorf("local working-order observation exceeds bounded entry budget")
	}
	local := make([]entryWorkingOrder, 0, len(e.pending))
	for _, p := range e.pending {
		if p == nil {
			return 0, fmt.Errorf("invalid local working-order state")
		}
		local = append(local, entryWorkingOrder{p.OrderID, p.Ticker, p.Status, p.IsBuy, p.Short, p.Shares, p.Filled})
	}
	leverage := e.ShortLeverageLocked()
	value, err := entryWorkingReserve(local, orders, e.cost, leverage)
	if observation != nil {
		*observation = entryWorkingObservation{StartedAt: started, CheckedAt: time.Now(), Local: local, Costs: e.cost, Leverage: leverage, Reserve: value}
		for _, order := range orders {
			observation.Broker = append(observation.Broker, copyPreflightOrder(order))
		}
	}
	return value, err
}

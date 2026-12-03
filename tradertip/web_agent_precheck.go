package main

import (
	"context"
	"fmt"
	"math"
	"slices"
	"time"

	"tradertip/internal/adaptation"
	"tradertip/internal/broker"
)

// An explicit advisory request may use the Sandbox book between closed
// candles. Keep this quote out of the signal cache and the submission path.
func (d *dashboard) agentSandboxPrecheckQuote(ctx context.Context, ticker string) *broker.Quote {
	if executionEnvironment(d.br) != "SANDBOX" {
		return nil
	}
	if _, ok := d.br.(broker.ContextQuoteBroker); !ok {
		return nil
	}
	if !slices.ContainsFunc(d.tradingStocks(), func(stock Stock) bool { return stock.Ticker == ticker }) {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, sandboxBookReadTimeout)
	defer cancel()
	quote, err := broker.ReadQuote(ctx, d.br, ticker)
	if err != nil || quote.Book == nil || quote.Book.Ticker != ticker || !broker.ValidEntryQuote(quote, time.Now()) {
		return nil
	}
	return &quote
}

// Use the execution policy's pure evaluator without latching holds, appending
// journals, reading disk or clearing incidents during an advisory request.
// Raw incident text can contain private broker evidence, so return fixed copy.
func (e *Engine) agentAccountingPreview(a Action) (string, string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.workingSyncPending {
		return "working_order_sync_pending", errWorkingOrderSyncPending.Error()
	}
	if e.fillCheckpoint.blocked {
		return "checkpoint_denied", "журнал исполнений не подтверждён: заявки запрещены до сверки"
	}
	held := 0
	if p := e.ledger[a.Ticker]; p != nil {
		held = p.qty
	}
	issues, uncertain := e.accountingOrderViewLocked()
	code, err := evaluateAccountingOrder(a, held, issues, uncertain)
	if err == nil {
		return code, ""
	}
	if code == "uncertain_denied" {
		return code, "состояние заявки брокера не определено: требуется сверка до новой заявки"
	}
	return code, "требуется сверка учёта с брокером: новые входы запрещены"
}

// Publish zero as an explicitly disabled minimum and null for an invalid or
// unavailable value. Use the execution boundary's arithmetic for new entries;
// an entry minimum cannot prevent reducing an already verified position.
func (e *Engine) agentEntryMinimumPreview(a Action, enforce bool) (*float64, error) {
	e.mu.Lock()
	minimum := e.cfg.MinPositionValue
	e.mu.Unlock()
	var published *float64
	if nonnegativeEntryAmount(minimum) {
		published = &minimum
	}
	if !enforce {
		return published, nil
	}
	return published, checkEntryMinimumValue(a, minimum)
}

// Preview quantities never authorize an order. A reduction needs a current,
// validated broker position agreeing with the ledger, the outstanding order
// reservations, and a second unchanged position observation. No cached
// portfolio, balance fallback, cancellation or execution is performed here.
func (d *dashboard) agentPrecheckQuantity(ctx context.Context, ticker, side string, requested int, budget, price float64, lot int) (int, bool, error) {
	if d.eng == nil || d.br == nil || lot <= 0 || requested < 0 || budget < 0 || math.IsNaN(budget) || math.IsInf(budget, 0) {
		return 0, false, fmt.Errorf("недостаточно корректных данных для расчёта объёма")
	}
	started := time.Now()
	held, err := agentPrecheckPosition(ctx, d.br, ticker, started)
	if err != nil {
		return 0, false, err
	}
	if local, _ := d.eng.PositionOf(ticker); local != held {
		return 0, false, fmt.Errorf("позиция брокера и учёт движка не согласованы")
	}
	reductionDirection := side == "sell" && held > 0 || side == "buy" && held < 0
	if side == "sell" && held <= 0 || side == "short" && held > 0 {
		return 0, false, fmt.Errorf("направление не соответствует закрываемой позиции")
	}
	available := 0.0
	if !reductionDirection {
		available, err = broker.ReadBalance(ctx, d.br)
		if err != nil || math.IsNaN(available) || math.IsInf(available, 0) || available < 0 {
			return 0, false, fmt.Errorf("доступные средства не подтверждены")
		}
	}
	qty := requested
	if budget > 0 {
		amount := budget
		if !reductionDirection {
			amount = math.Min(amount, available)
		}
		shares := amount / price
		if math.IsInf(shares, 0) || math.IsNaN(shares) || shares >= float64(int(^uint(0)>>1)) {
			return 0, false, fmt.Errorf("объём превышает допустимое целое количество")
		}
		qty = int(shares)
	} else if qty == 0 && side == "sell" {
		qty = held
	}
	qty = roundToLot(lot, qty)
	if qty <= 0 {
		return 0, false, fmt.Errorf("нулевой объём после округления к лоту")
	}
	if !reductionDirection {
		if float64(qty)*price > available {
			return 0, false, fmt.Errorf("указанный объём превышает доступные средства")
		}
		return qty, false, nil
	}
	// A reversal is never inferred from an oversized close. Ownership still
	// matches the actual agent sell route; independent engine exits retain theirs.
	if side == "sell" && !d.eng.IsAgentOwned(ticker) {
		return 0, false, fmt.Errorf("позиция принадлежит движку: агент не может её продавать")
	}
	if manualEntry(Action{IsBuy: side == "buy", Shares: qty}, held) {
		return 0, false, fmt.Errorf("запрошенный объём превышает закрываемую позицию")
	}
	orders, err := broker.ReadWorkingOrders(ctx, d.br)
	if err != nil {
		return 0, false, fmt.Errorf("рабочие заявки не подтверждены")
	}
	latest, err := agentPrecheckPosition(ctx, d.br, ticker, started)
	if err != nil {
		return 0, false, err
	}
	local, _ := d.eng.PositionOf(ticker)
	if latest != held || local != held {
		return 0, false, fmt.Errorf("позиция изменилась во время предпроверки")
	}
	capacity, err := broker.ReductionCapacity(ticker, side == "buy", held, orders)
	if err != nil || qty > capacity {
		return 0, false, fmt.Errorf("количество не подтверждено с учётом рабочих заявок")
	}
	if err := ctx.Err(); err != nil {
		return 0, false, err
	}
	return qty, true, nil
}

func agentPrecheckPosition(ctx context.Context, b broker.Broker, ticker string, started time.Time) (int, error) {
	positions, err := broker.ReadPositions(ctx, b)
	if err != nil {
		return 0, fmt.Errorf("позиции брокера недоступны")
	}
	if err := (broker.AccountSnapshot{RetrievedAt: started, Positions: positions}).Validate(time.Now()); err != nil {
		return 0, fmt.Errorf("позиции брокера некорректны или устарели")
	}
	for _, p := range positions {
		if p.Ticker == ticker {
			return p.Qty, nil
		}
	}
	return 0, nil
}

func (e *Engine) agentAdaptiveEntryPreview(ctx context.Context, a Action) string {
	scale, reason := e.adaptivePreviewScale(a, time.Now())
	if reason != "" || scale == 1 {
		return reason
	}
	const unknownCapital = "капитал счёта для адаптивного лимита не подтверждён"
	if _, ok := e.br.(broker.AccountSnapshotter); !ok {
		return unknownCapital
	}
	ctx, cancel := context.WithTimeout(ctx, broker.AccountSnapshotTTL)
	defer cancel()
	account, err := broker.ReadAccountSnapshotContext(ctx, e.br)
	if err != nil || account.Valuation != "broker_market" || account.Equity <= 0 {
		return unknownCapital
	}
	if selected, ok := e.br.(interface{ SelectedAccountID() string }); ok && account.AccountID != selected.SelectedAccountID() {
		return unknownCapital
	}
	quote, err := broker.ReadQuote(ctx, e.br, a.Ticker)
	now := time.Now()
	if err != nil || !broker.ValidEntryQuote(quote, now) {
		return "свежая котировка брокера для адаптивного лимита недоступна"
	}
	if account.Validate(now) != nil {
		return unknownCapital
	}
	scale, reason = e.adaptivePreviewScale(a, now)
	if reason != "" || scale == 1 {
		return reason
	}
	config := e.rk.Config()
	positionLimit := config.MaxPosShare
	if !a.IsBuy {
		positionLimit = config.MaxShortShare
	}
	orderLimit := e.cfg.MaxShare
	if !validFractionFlag(orderLimit, true) || !validFractionFlag(positionLimit, true) {
		return "лимит суммы заявки или позиции задан неверно"
	}
	fraction := entryCapitalFraction(orderLimit, positionLimit)
	if fraction == 0 {
		return "для адаптации нужен лимит суммы заявки или позиции"
	}
	capacity := account.Equity * fraction * scale
	notional := math.Max(a.Price, quote.Ask) * float64(a.Shares)
	if !nonnegativeEntryAmount(notional) {
		return "стоимость заявки для адаптивного лимита не подтверждена"
	}
	if notional > capacity {
		return fmt.Sprintf("заявка на %.2f ₽ превышает адаптивный лимит %.2f ₽", notional, capacity)
	}
	return ""
}

// The feedback day is the latest admitted closing day or a later day already
// observed by the controller. A subsequent day starts with an empty streak.
// An advisory request computes that view without advancing the journal.
func (e *Engine) adaptivePreviewScale(a Action, now time.Time) (float64, string) {
	e.mu.Lock()
	required := e.adaptiveRequired
	e.mu.Unlock()
	source := e.adaptiveSource()
	const unavailable = "состояние адаптации недоступно для проверки нового входа"
	if source == nil {
		if required {
			return 0, unavailable
		}
		return 1, ""
	}
	if !source.mu.TryLock() {
		return 0, unavailable
	}
	values := source.entryValuesLocked(a.Ticker)
	if adaptation.FeedbackDay(now).After(source.day) {
		values.LossStreak = 0
	}
	source.mu.Unlock()
	control, outcome, err := evaluateAdaptiveEntryControl(a, required, 0, 0, values)
	if outcome == "trial_invalid" {
		return 0, fmt.Sprintf("бумага %s заблокирована адаптацией для новых входов", a.Ticker)
	}
	if err != nil {
		return 0, unavailable
	}
	return control.scale, ""
}

// Advisory only: inspect known entry holds without reloading forecasts, mutating
// risk/cache/incident state or recording an attempted order. Execution still
// repeats its full current checks; no_known_veto is never an authorization.
func (e *Engine) agentEntryAdmissionPreview(a Action, reduction bool, now time.Time) (string, string) {
	if reduction {
		return "not_applicable_reduction", ""
	}
	if reason := currentProactiveBudgetReason(e, now); reason != "" {
		return "proactive_budget", reason
	}
	definition, err := e.verifiedPortfolioDefinition(now)
	if err != nil {
		return "portfolio_profile", "выбранный торговый профиль не прошёл проверку"
	}
	if definition != nil {
		a, err = e.stampRequestedEntry(a, now)
		if err != nil {
			return "entry_data", err.Error()
		}
	}
	if err := e.checkResearchRelease(now, a, definition); researchEntryReleaseDenied(err) {
		return "independent_release", "исследовательские модули не прошли независимый допуск полного торгового профиля"
	} else if err != nil {
		return "behavior_context", err.Error()
	}
	if err := e.evaluateExecutionProfile(a, nil, now, func(string) {}); err != nil {
		return "execution_policy", err.Error()
	}
	if a.IsBuy && e.ai2Store != nil {
		store := e.ai2Store
		store.mu.Lock()
		var rec *AI2Rec
		if store.data != nil {
			if cached, ok := store.data.Tickers[a.Ticker]; ok {
				rec = &cached
			}
		}
		store.mu.Unlock()
		if historicalLongEntryVeto(a.Ticker, rec, now) != nil {
			return "historical_regime", "исторический режим запрещает новые покупки; перед входом нужен актуальный разрешённый прогноз"
		}
	}
	return "no_known_veto", ""
}

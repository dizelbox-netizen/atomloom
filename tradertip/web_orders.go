package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"time"

	"tradertip/internal/broker"
)

// Файл web_orders.go — заявки и режимы: список заявок, переключение авто/ручного,
// шорты, подтверждение/отмена/очистка заявок.

type ordersResp struct {
	FailureDiagnosticsDropped uint64                `json:"failureDiagnosticsDropped"`
	Cycle                     cycleObservation      `json:"cycle"`
	CycleMessage              string                `json:"cycleMessage"`
	Decision                  *cycleDecisionReport  `json:"decision,omitempty"`
	DecisionAudit             *decisionAuditStatus  `json:"decisionAudit,omitempty"`
	Rejects                   []RejLog              `json:"rejects"`
	ExitContinuations         []exitContinuation    `json:"exitContinuations"`
	Manual                    bool                  `json:"manual"` // подтверждать входы и сигнальные выходы вручную
	Short                     bool                  `json:"short"`  // разрешена маржинальная торговля (шорты)
	Live                      bool                  `json:"live"`
	TradeOn                   bool                  `json:"tradeOn"`    // автоторговля запущена (--trade)
	MarketOpen                bool                  `json:"marketOpen"` // базовое торговое окно движка по МСК
	Status                    string                `json:"status"`     // почему заявки (не) создаются
	EntryProfile              string                `json:"entryProfile,omitempty"`
	EntryProfileHold          string                `json:"entryProfileHold,omitempty"`
	BehaviorProfileHeld       int                   `json:"behaviorProfileHeld,omitempty"`
	Pending                   []*PendingOrder       `json:"pending"` // предложенные (ждут подтверждения)
	Orders                    []*orderView          `json:"orders"`  // заявки сессии + связка с портфелем
	Recent                    []broker.Entry        `json:"recent"`  // последние события журнала
	RecordedHistory           *recordedOrderHistory `json:"recordedHistory,omitempty"`
}

type orderView struct {
	*PendingOrder
	PfAvg              float64  `json:"pfAvg,omitempty"` // средняя цена покупки тикера в портфеле
	RemainingExitGross *float64 `json:"remainingExitGross,omitempty"`
	// DeltaTotal/DeltaPct без omitempty: при значении 0 поле не должно пропадать из JSON —
	// JS берёт их как числа (иначе undefined ломал рендер блока «Заявки» через fmtNum).
	DeltaTotal float64 `json:"deltaTotal"` // дельта общей суммы (цена заявки − портфель) × кол-во
	DeltaPct   float64 `json:"deltaPct"`   // относительная дельта к портфельной цене, %
	// ProtectPct — настроенная надбавка защитной продажи (доля): показывается в бейдже
	// защитной заявки, когда pfAvg недоступен на живом счёте.
	ProtectPct float64 `json:"protectPct,omitempty"`
}

func enrichOrders(orders []*PendingOrder, positions []Position, protectPct float64) []*orderView {
	byTicker := make(map[string]Position, len(positions))
	for _, position := range positions {
		byTicker[position.Ticker] = position
	}
	out := make([]*orderView, 0, len(orders))
	for _, p := range orders {
		v := &orderView{PendingOrder: p}
		if p.Protect {
			v.ProtectPct = protectPct
		}
		if p.Price > 0 && p.StateIssue == "" {
			position := byTicker[p.Ticker]
			avg := position.AvgPrice
			if avg > 0 {
				v.PfAvg = avg
				v.DeltaTotal = (p.Price - avg) * float64(p.Shares)
				v.DeltaPct = (p.Price/avg - 1) * 100
				remaining := p.Shares - p.Filled
				if !p.IsBuy && !p.Short && p.ExecutionType == "limit" &&
					(p.Status == statusWorking || p.Status == statusPartial) && p.Filled >= 0 &&
					remaining > 0 && remaining <= position.Qty {
					gross := (p.Price - avg) * float64(remaining)
					v.RemainingExitGross = &gross
				}
			}
		}
		out = append(out, v)
	}
	return out
}

func tradeStatus(eng *Engine, marketOpen bool) string {
	return tradeStatusObserved(eng, marketOpen, eng.CycleObservation(), time.Now())
}

func tradeStatusObserved(eng *Engine, marketOpen bool, cycle cycleObservation, now time.Time) string {
	status := tradeSessionStatus(eng, marketOpen, cycle, now)
	if eng != nil {
		eng.mu.Lock()
		held := eng.entryQuotaHoldLocked(now)
		lossRestriction := eng.dailyLossRestrictionLocked(now)
		eng.mu.Unlock()
		if held {
			status += ". Новые входы запрещены до сверки дневной истории заявок"
		}
		switch lossRestriction {
		case dailyLossClockBeforeHistory:
			status += ". Дата учёта убыточных закрытий опережает текущую"
		case dailyLosingTradesLimit:
			status += ". Достигнут дневной лимит убыточных закрытий"
		}
	}
	if reason := currentProactiveBudgetReason(eng, now); reason != "" {
		return status + ". Проактивный бюджет закрыл новые входы — " + reason
	}
	return status
}

// This is the loaded profile's selection and time window, not an entry
// approval. Actual entries also compare the account and effective settings.
func orderEntryProfileState(eng *Engine, at time.Time) string {
	if eng == nil || eng.portfolioRoot == "" {
		return ""
	}
	if err := eng.checkPortfolioSelection(); err != nil {
		if errors.Is(err, errPortfolioSelectionChanged) || errors.Is(err, errPortfolioProfileNotLoaded) {
			return "restart_required"
		}
		return "unavailable"
	}
	if eng.portfolioProfile == nil {
		return "unselected"
	}
	if eng.portfolioProfile.grant.CheckApproval(at) != nil {
		return "outside_approval_window"
	}
	return "loaded"
}

// Describe profile vetoes that are already known without reloading the full
// definition or reading the broker. An empty hold only permits further checks.
func entryProfileObservation(eng *Engine, at time.Time) (state, hold string, behaviorHeld []string) {
	state = orderEntryProfileState(eng, at)
	switch state {
	case "restart_required", "unavailable":
		return state, "PORTFOLIO_PROFILE_BLOCKED", nil
	case "outside_approval_window":
		return state, "PORTFOLIO_PROFILE_OUTSIDE_APPROVAL_WINDOW", nil
	}
	if eng == nil || eng.portfolioProfile != nil {
		return state, "", nil
	}
	if _, accountBacked := eng.br.(broker.AccountSnapshotter); !accountBacked {
		return state, "", nil
	}
	eng.modelMu.RLock()
	configured := eng.modelConfigured
	eng.modelMu.RUnlock()
	if configured {
		return state, "INDEPENDENT_EXPERIENCE_PROFILE_REQUIRED", nil
	}
	eng.mu.Lock()
	for ticker, covered := range eng.behCovered {
		if covered {
			behaviorHeld = append(behaviorHeld, ticker)
		}
	}
	eng.mu.Unlock()
	return state, "", behaviorHeld
}

// The submission path rolls accounting forward. A dashboard read must never
// advance the session or apply yesterday's loss limit to today's entries.
func currentProactiveBudgetReason(eng *Engine, now time.Time) string {
	_, reason := proactiveBudgetForDisplay(eng, now)
	return reason
}

func tradeSessionStatus(eng *Engine, marketOpen bool, cycle cycleObservation, now time.Time) string {
	switch {
	case eng == nil:
		return "автоторговля не запущена — добавьте --trade, чтобы заявки создавались"
	case eng.needsWorkingOrderSync():
		return "Движок ждёт повторной сверки рабочих заявок с брокером"
	case eng.requiresReconciliation():
		eng.mu.Lock()
		issues, uncertain := eng.accountingOrderViewLocked()
		pendingClose := len(issues) == 1 && issues["*"] == closedTradePublicationPendingReason && len(uncertain) == 0
		eng.mu.Unlock()
		if pendingClose {
			return "Новые входы ждут записи закрытой сделки в историю"
		}
		return "новые входы запрещены — требуется сверка заявок и учёта с брокером"
	}
	eng.mu.Lock()
	schedule, session := eng.sessionSchedule, eng.iday
	window := EngineConfig{NoEntryFirstMin: eng.cfg.NoEntryFirstMin, LastEntryMinute: eng.cfg.LastEntryMinute}
	eng.mu.Unlock()
	venue := schedule.decision(session, "", now)
	if !marketOpen {
		if schedule != nil && !venue.EntryAllowed {
			return "Новые входы закрыты · " + venue.displayEntryWindowReason(window, now)
		}
		return "Движок ожидает начала своего торгового окна"
	}
	if code, reason, _ := eng.entryRiskForDisplay(now, venue); code != "" {
		return "пауза по риску: " + reason
	}
	if reason := venue.displayEntryWindowReason(window, now); reason != "" {
		return "Новые входы закрыты · " + reason
	}
	if reason := restingLimitReason(schedule, session, now); reason != "" {
		return reason + " · " + cycleObservationText(cycle)
	}
	if eng.Manual() {
		return "режим «вручную»: входы и сигнальные выходы требуют подтверждения; срочные защиты выполняются автоматически. " + cycleObservationText(cycle)
	}
	return "движок включён: " + cycleObservationText(cycle)
}

func (d *dashboard) apiOrdersHandler(w http.ResponseWriter, r *http.Request) {
	cycle, decision := d.eng.cycleStatusSnapshot()
	resp := ordersResp{Live: d.liveBroker(), Cycle: cycle, CycleMessage: cycleObservationText(cycle),
		Decision: decision, FailureDiagnosticsDropped: d.eng.FailureDiagnosticsDropped()}
	if d.eng != nil {
		resp.TradeOn = true
		if audit := d.eng.decisionAudit; audit != nil && audit.journal != nil {
			status := audit.recordingStatus()
			resp.DecisionAudit = &status
		}
		resp.Manual = d.eng.Manual()
		resp.Short = d.eng.ShortEnabled()
		resp.Pending = d.eng.PendingOrders()
		resp.Rejects = d.eng.Rejections()
		resp.ExitContinuations = d.eng.ExitContinuations()
		// Active orders and bounded terminal history, newest first.
		// Use the same verified account contract as /api/portfolio, including
		// sandbox and alternate adapters. A persisted local portfolio cannot
		// supply a current average when the broker account is unavailable.
		visible := recentOrders(d.eng.Orders(), time.Now())
		var positions []Position
		if len(visible) > 0 {
			if account, err := d.readDashboardAccount(r.Context(), dashboardAccountPoll(r)); err == nil {
				positions = toMainPositions(account.snapshot.Positions)
			}
		}
		resp.Orders = enrichOrders(visible, positions, d.eng.ProtectPct())
		history := d.eng.recordedOrderHistory(r.Context())
		resp.RecordedHistory = &history
	}
	if d.jn != nil {
		resp.Recent = cleanEvents(d.jn.Snapshot(), 100)
	}
	// Display copies may discover invalid nested values while encoding. Include
	// the newly latched hold in this response, without a second broker request.
	at := time.Now()
	resp.MarketOpen = d.marketOpenAt(at)
	resp.Status = tradeStatusObserved(d.eng, resp.MarketOpen, cycle, at)
	profile, hold, behaviorHeld := entryProfileObservation(d.eng, at)
	resp.EntryProfile, resp.EntryProfileHold, resp.BehaviorProfileHeld = profile, hold, len(behaviorHeld)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(resp)
}

// cleanEvents includes failures and sorts before truncating; restored journals
// need not be ordered. The source slice is never mutated.
func cleanEvents(j []broker.Entry, n int) []broker.Entry {
	if n <= 0 {
		return []broker.Entry{}
	}
	out := append([]broker.Entry(nil), j...)
	sort.SliceStable(out, func(i, k int) bool { return out[i].Time.After(out[k].Time) })
	if n < len(out) {
		out = out[:n]
	}
	return out
}

// Keep every active/unknown order and at most 100 retained terminal orders.
// Older records pruned by the engine remain in the separately displayed journal.
func recentOrders(orders []*PendingOrder, _ time.Time) []*PendingOrder {
	sorted := make([]*PendingOrder, 0, len(orders))
	for _, p := range orders {
		if p != nil {
			sorted = append(sorted, p)
		}
	}
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].Created.After(sorted[j].Created)
	})
	out := make([]*PendingOrder, 0, len(sorted))
	terminal := 0
	for _, p := range sorted {
		if p.Status == statusFilled || p.Status == statusCanceled || p.Status == statusError {
			if terminal >= 100 {
				continue
			}
			terminal++
		}
		out = append(out, p)
	}
	return out
}

func (d *dashboard) apiModeHandler(w http.ResponseWriter, r *http.Request) {
	manual, ok := readRuntimeSwitch(w, r, "manual")
	if !ok {
		return
	}
	if d.eng == nil {
		http.Error(w, "автоторговля выключена (запустите с --trade)", http.StatusBadRequest)
		return
	}
	if err := d.eng.SetManualContext(r.Context(), manual); err != nil {
		status := http.StatusServiceUnavailable
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			status = http.StatusRequestTimeout
		}
		http.Error(w, "изменение не подтверждено; проверьте текущий режим и состояние хранилища", status)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write([]byte(`{"ok":true}`))
}

func (d *dashboard) apiShortHandler(w http.ResponseWriter, r *http.Request) {
	short, ok := readRuntimeSwitch(w, r, "short")
	if !ok {
		return
	}
	if d.eng == nil {
		http.Error(w, "автоторговля выключена (запустите с --trade)", http.StatusBadRequest)
		return
	}
	d.eng.SetShort(short)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write([]byte(`{"ok":true}`))
}

// A missing boolean is not an instruction to disable manual confirmation.
// These controls change execution state and must have one explicit field.
func readRuntimeSwitch(w http.ResponseWriter, r *http.Request, key string) (bool, bool) {
	noStore(w)
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "ожидается POST", http.StatusMethodNotAllowed)
		return false, false
	}
	if r.Context().Err() != nil {
		http.Error(w, "запрос отменён; режим не изменён", http.StatusRequestTimeout)
		return false, false
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 4097))
	var fields map[string]json.RawMessage
	if err != nil || decodePositionBody(body, &fields) != nil || len(fields) != 1 {
		http.Error(w, "требуется одно явное логическое значение режима", http.StatusBadRequest)
		return false, false
	}
	var value *bool
	if raw, exists := fields[key]; !exists || json.Unmarshal(raw, &value) != nil || value == nil {
		http.Error(w, "требуется одно явное логическое значение режима", http.StatusBadRequest)
		return false, false
	}
	if r.Context().Err() != nil {
		http.Error(w, "запрос отменён; режим не изменён", http.StatusRequestTimeout)
		return false, false
	}
	return *value, true
}

func (d *dashboard) apiOrderConfirmHandler(w http.ResponseWriter, r *http.Request) {
	d.handleOrderAction(w, r, false)
}

func (d *dashboard) apiOrderCancelHandler(w http.ResponseWriter, r *http.Request) {
	d.handleOrderAction(w, r, true)
}

// apiOrderClearHandler — отменяет все заявки «в работе», ещё не исполненные (кнопка
// «Очистить»). Неудачно снятые остаются в списке; частичный результат возвращается
// с ошибкой, чтобы UI не сообщал об успешной отмене всех заявок.
func (d *dashboard) apiOrderClearHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "ожидается POST", http.StatusMethodNotAllowed)
		return
	}
	if d.eng == nil {
		http.Error(w, "автоторговля выключена (запустите с --trade)", http.StatusBadRequest)
		return
	}
	n, err := d.eng.CancelAllWorkingContext(r.Context())
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err != nil {
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(struct {
			OK        bool   `json:"ok"`
			Cancelled int    `json:"cancelled"`
			Error     string `json:"error"`
		}{false, n, "Не все заявки отменены. Обновите список; неподтверждённое состояние требует сверки с брокером."})
		return
	}
	_ = json.NewEncoder(w).Encode(struct {
		OK        bool `json:"ok"`
		Cancelled int  `json:"cancelled"`
	}{true, n})
}

func (d *dashboard) handleOrderAction(w http.ResponseWriter, r *http.Request, cancel bool) {
	noStore(w)
	if r.Method != http.MethodPost {
		http.Error(w, "ожидается POST", http.StatusMethodNotAllowed)
		return
	}
	if d.eng == nil {
		http.Error(w, "автоторговля выключена (запустите с --trade)", http.StatusBadRequest)
		return
	}
	var in struct {
		ID            string `json:"id"`
		Revision      string `json:"revision"`
		BrokerOrderID string `json:"brokerOrderId"`
	}
	body, readErr := io.ReadAll(io.LimitReader(r.Body, 4097))
	if readErr != nil || decodePositionBody(body, &in) != nil || in.ID == "" {
		http.Error(w, "нужен id заявки", http.StatusBadRequest)
		return
	}
	var err error
	var outcome orderCancelResult
	if cancel {
		outcome, err = d.eng.cancelObservedContext(r.Context(), in.ID, &orderCancelObservation{
			BrokerID: in.BrokerOrderID, Revision: in.Revision,
		})
	} else {
		if len(in.Revision) != 64 {
			http.Error(w, "обновите список заявок: нужна версия показанного предложения", http.StatusBadRequest)
			return
		}
		err = d.eng.Confirm(r.Context(), in.ID, in.Revision)
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if cancel {
		_ = json.NewEncoder(w).Encode(struct {
			OK bool `json:"ok"`
			orderCancelResult
		}{true, outcome})
		return
	}
	_, _ = w.Write([]byte(`{"ok":true}`))
}

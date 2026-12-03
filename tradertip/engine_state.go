package main

// Файл engine_state.go — персистентность состояния движка: сохранение и
// восстановление открытых позиций, стопов, рабочих заявок (включая защитные)
// и «контроля прибыли» между запусками.

import (
	"fmt"
	"log"
	"math"
	"sort"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/proactive"
	"tradertip/internal/risk"
	"tradertip/internal/trades"
)

func (e *Engine) RestoreState() {
	// Lifecycle lock order: cycle -> order -> fill -> mu. Never clear source
	// observations/runtime capabilities while a cycle is still consuming them.
	e.cycleMu.Lock()
	defer e.cycleMu.Unlock()
	e.orderMu.Lock()
	defer e.orderMu.Unlock()
	e.fillMu.Lock()
	defer e.fillMu.Unlock()
	e.mu.Lock()
	e.invalidateKellyControlLocked()
	defer func() { e.mu.Lock(); e.invalidateKellyControlLocked(); e.mu.Unlock() }()
	e.entryMarkets = nil
	e.experienceDecisions = nil
	e.entryAIObservations = nil
	e.proactiveMCAdmissions = nil
	e.cfg.ProactExits = nil
	e.cfg.ProactBranches = nil
	e.resetPositionReferencesLocked()
	e.mu.Unlock()
	e.restoreCycleDecision(time.Now())
	e.restoreAccountingHolds()
	if e.statePath == "" {
		return
	}
	st, err := LoadEngineState(e.statePath)
	if err != nil {
		e.restoreSubmissions()
		log.Printf("[engine] восстановление состояния: %v", err)
		e.mu.Lock()
		_ = e.blockFillCheckpointLocked("cannot restore engine checkpoint: " + err.Error())
		e.mu.Unlock()
		return
	}
	e.mu.Lock()
	e.verifyRestoredStartupReadSourcesLocked()
	_ = e.restoreAccountingSafetyLocked(st)
	_ = e.restoreAccountingOriginLocked(st)
	_ = e.restoreFillCheckpointLocked(st)
	e.mu.Unlock()
	e.restoreSubmissions(st)
	if st == nil {
		return
	}
	e.mu.Lock()
	if st.ExecutionControl != nil {
		e.manual = e.manual || st.ExecutionControl.Manual
	}
	e.mu.Unlock()
	// A journal-based heuristic can detect a discrepancy, but cannot prove the
	// current broker position. Preserve the checkpoint and require reconciliation.
	if e.jn != nil {
		for _, tk := range phantomLedgerTickers(st, e.jn.Snapshot()) {
			e.mu.Lock()
			e.uncertainExecutionLocked(tk, "checkpoint/journal-discrepancy")
			e.mu.Unlock()
		}
	}
	e.mu.Lock()
	defer func() {
		e.mu.Unlock()
		// Replay only the idempotent financial intake from the committed outbox.
		if !e.fillRecoveryBlocked() {
			e.flushClosedOutboxOriginSerial("RECOVERY")
		}
	}()
	e.closedOutbox = st.ClosedOutbox
	e.adaptiveRequired = e.adaptiveRequired || st.AdaptiveRequired
	e.restoreEntryQuotaLocked(st.EntryQuota, time.Now())
	e.restorePilotQuotaLocked(st.PilotQuota, st.SavedAt, time.Now())
	if pl := e.cfg.Proactive; pl != nil {
		if err := pl.RestoreBudget(st.ProactiveBudget, time.Now().In(risk.MSK).Format("2006-01-02")); err != nil {
			e.accountingHaltLocked("*", err.Error())
		}
	}
	for t, j := range st.Ledger {
		// Атрибуция входов восстанавливается вместе с позицией: подстрока
		// «Купили: …» в портфеле должна жить и после рестарта (30.10.2026).
		var buyers []entryStamp
		for _, b := range j.Buyers {
			buyers = append(buyers, entryStamp{who: b.Who, strat: b.Strat, qty: b.Qty, at: b.At})
		}
		lp := &ledgerPos{
			cashFlow:      trades.CopyLifecycleCash(j.CashFlow),
			initialRisk:   trades.CopyInitialRisk(j.InitialRisk),
			proactExit:    proactive.CopyEntryExit(j.ProactExit),
			entryDecision: trades.CopyEntryDecision(j.EntryDecision), entryDecisionIssue: j.EntryDecisionIssue, entryPolicyID: j.EntryPolicyID, entryPolicyContextID: j.EntryPolicyContextID,
			entryVwap: j.EntryVwap, entryVwapPct: j.EntryVwapPct, entryBreadthOK: j.EntryBreadthOK,
			commissionEstimated: j.CommissionEstimated || st.AccountingVersion < 1,
			qty:                 j.Qty, opened: j.Opened, avg: j.Avg, entryTime: j.EntryTime,
			sizingStop: j.SizingStop,
			lastAdd:    j.LastAdd,
			realized:   j.Realized, commission: j.Commission,
			entryCaptured: j.EntryCaptured && j.EntryDecision != nil, entryTurnover: j.EntryTurnover, entryBreadth: j.EntryBreadth, entryTuneVer: j.EntryTuneVer,
			entryInd: j.EntryInd, entryVol: j.EntryVol,
			entryRegime: j.EntryRegime,
			entryRvol:   j.EntryRvol, entryDrop: j.EntryDrop,
			entryTrendOK: j.EntryTrendOK, entryHTFOK: j.EntryHTFOK, entryHTFDown: j.EntryHTFDown,
			entryGatePeak: j.EntryGatePeak, entryGateKnife: j.EntryGateKnife, entryGateWall: j.EntryGateWall,
			entryStrats: j.EntryStrats, entryStrat: j.EntryStrat,
			proactBranch: j.ProactBranch, proactMul: j.ProactMul,
			buyers: buyers,
		}
		// Позиция восстанавливается из состояния ВСЕГДА (и лонг, и шорт): в state лежат
		// признаки входа (entryCaptured-эквивалент: entryInd/entryStrats/entryTime/…),
		// потеря которых заставляла backfillEntry при закрытии подменять их признаками
		// МОМЕНТА ЗАКРЫТИЯ (VSEH 01.10: вход 14:19 от «ИИ-модуля» записался как
		// «моментум» последнего цикла, время входа — докупка 14:29).
		// Расхождение с брокером требует сверки: снимок не заменяет исполнения.
		// После рестарта короткая позиция может существовать у брокера, но trades.Store
		// содержит только закрытые сделки. В этом случае общий адаптивный контур не
		// может восстановить текущую серию; сохраненное per-account состояние —
		// единственный источник, поэтому разрешаем его восстановление для шортов.
		// Скользящие стопы восстанавливаем только по тикерам с открытой позицией,
		// чтобы не «оживлять» стопы закрытых позиций.
		if lp.qty != 0 {
			if v, ok := st.Stops[t]; ok && v > 0 {
				e.stops[t] = v
			}
			if v, ok := st.ShortStops[t]; ok && v > 0 {
				e.shortStops[t] = v
			}
			if v, ok := st.EntryStops[t]; ok && v > 0 {
				e.entryStops[t] = v
			}
		}
		e.validateRestoredEntryDecisionLocked(t, lp)
		if p := lp.proactExit; p != nil && !p.Matches(t, lp.proactBranch, lp.qty > 0, lp.entryTime) {
			e.accountingHaltLocked("*", "invalid original proactive exit checkpoint")
			lp.proactExit = nil
		}
		if lp.qty != 0 && lp.proactExit != nil {
			if e.cfg.ProactExits == nil {
				e.cfg.ProactExits = map[string]*proactive.EntryExit{}
			}
			e.cfg.ProactExits[t] = proactive.CopyEntryExit(lp.proactExit)
		}
		if lp.qty != 0 && lp.proactBranch != "" {
			if e.cfg.ProactBranches == nil {
				e.cfg.ProactBranches = map[string]string{}
			}
			e.cfg.ProactBranches[t] = lp.proactBranch
		}
		e.ledger[t] = lp
	}
	e.restoreExitContinuationsLocked(st.ExitContinuations)
	e.scaled = map[string]bool{}
	for _, t := range st.Scaled {
		// Каскадный тейк относится к конкретной жизни позиции. Если после
		// сохранения позиция закрылась и тикер открылся заново, stale scaled=true
		// не должен блокировать первую фиксацию прибыли.
		if lp := e.ledger[t]; lp != nil && lp.qty != 0 {
			e.scaled[t] = true
		}
	}
	// Контроль прибыли: восстанавливаем только по пикам с открытой позицией — как scaled.
	e.winPeak = map[string]float64{}
	for t, v := range st.WinPeak {
		if lp := e.ledger[t]; lp != nil && lp.qty != 0 {
			e.winPeak[t] = v
		}
	}
	// Scale-out защиты: восстанавливаем только для позиций с открытой позицией.
	e.protectScaled = map[string]bool{}
	for _, t := range st.ProtectScaled {
		if lp := e.ledger[t]; lp != nil && lp.qty != 0 {
			e.protectScaled[t] = true
		}
	}
	// Частичные выходы по проактивному правилу S2 (этап 3 ТЗ) — аналогично.
	e.proactScaled = map[string]bool{}
	for _, t := range st.ProactScaled {
		if lp := e.ledger[t]; lp != nil && lp.qty != 0 {
			e.proactScaled[t] = true
		}
	}
	// Restore attribution for current positions; ownership never exempts them
	// from the independent exit/protection pipeline.
	e.agentOwned = map[string]bool{}
	for _, t := range st.AgentOwned {
		if lp := e.ledger[t]; t != "" && lp != nil && lp.qty != 0 {
			e.agentOwned[t] = true
		}
	}
	e.restoreAgentProtectsLocked(st.AgentProtects)
	// Пик S2 (с момента входа) — только для живых позиций.
	e.s2Peak = map[string]float64{}
	for t, v := range st.ProactPeak {
		if lp := e.ledger[t]; lp != nil && lp.qty != 0 && v > 0 {
			e.s2Peak[t] = v
		}
	}
	// Ветки проактивного контура (живая интеграция): exit-правила позиции
	// применяются и после рестарта — только для живых позиций.
	if e.cfg.ProactBranches == nil {
		e.cfg.ProactBranches = map[string]string{}
	}
	for t, id := range st.ProactBranches {
		if lp := e.ledger[t]; lp != nil && lp.qty != 0 && id != "" {
			if lp.proactBranch != "" && lp.proactBranch != id {
				e.accountingHaltLocked("*", "conflicting original proactive branch checkpoint")
				continue
			}
			e.cfg.ProactBranches[t] = id
			// pending из state не восстанавливаем: заявка входа уже исполнилась.
			lp.proactBranch = id
		}
	}
	e.entryStops = map[string]float64{}
	for t, v := range st.EntryStops {
		if lp := e.ledger[t]; lp != nil && lp.qty != 0 && v > 0 {
			e.entryStops[t] = v
		}
	}
	e.lastTrade = map[string]time.Time{}
	e.restoreFilledSizingStopsLocked()
	e.restoreInitialRiskLocked()
	e.restoreLifecycleCashLocked()
	for t, tm := range st.LastTrade {
		e.lastTrade[t] = tm
	}
	// Cooldown после убыточного стопа тоже переживает рестарт: без этого новая
	// сессия могла сразу вернуться в тикер, который только что дал стоп.
	e.lastLoss = map[string]time.Time{}
	for t, tm := range st.LastLoss {
		e.lastLoss[t] = tm
	}
	e.lastLossPrice = copyFMap(st.LastLossPrice)
	e.dayLosers, e.dayLosersDay = st.DayLosers, st.DayLosersDay
	if e.cfg.MaxDailyLosers > 0 && (st.DayLosers != 0 || st.DayLosersDay != "") {
		day, err := time.Parse(time.DateOnly, st.DayLosersDay)
		if err != nil || day.Format(time.DateOnly) != st.DayLosersDay || st.DayLosers < 0 {
			e.accountingHaltLocked("*", "invalid daily losing-trade checkpoint")
		}
	}
	// The selected account's trade store supplies the current history. An old
	// checkpoint can still supply a restriction or a ticker reset.
	if st.RiskState != nil {
		e.rk.SetState(*st.RiskState)
	} else if e.rk.Config().MaxDrawdown > 0 {
		e.rk.SetState(risk.State{}) // a legacy checkpoint cannot establish a historical peak
	}
	if e.cfg.Proactive != nil {
		state := e.rk.State()
		e.updateProactiveBudgetBasis(state, state.DayStart+state.DayStart*state.DayPnL, time.Now())
	}
	repairedAdaptiveCheckpoint := e.adaptiveAttributionReady && adaptiveResolutionSupersedesCheckpoint(e.accountingOriginal, st)
	if ad := e.adaptiveSource(); ad != nil && st.Adaptive != nil {
		saved := *st.Adaptive
		if repairedAdaptiveCheckpoint {
			saved.NeedsRebuild = false
		}
		if e.adStoreLoaded {
			if ad.restoreResets(saved) {
				e.accountingHaltLocked("*", "adaptive trade history disagrees with confirmed checkpoint outcomes")
			}
		} else {
			ad.restore(saved)
		}
	}
	if st.Adaptive != nil && st.Adaptive.NeedsRebuild && !repairedAdaptiveCheckpoint {
		// A checkpointed financial restriction cannot become permission when
		// optional adaptive sizing is disabled or absent in the new process.
		e.holdAdaptiveReviewLocked()
	}
	// Рабочие заявки восстанавливаем как есть (с признаком Protect): syncOrders
	// подбирает с брокера только заявки, которых нет в pending по биржевому ID,
	// поэтому восстановленные записи не задвоятся. Эвристика опознания защиты по
	// цене в syncOrders остаётся запасным путём для заявок, не попавших в снапшот.
	restored := 0
	seenLocal, seenBroker := map[string]bool{}, map[string]bool{}
	for _, p := range e.pending {
		if p != nil {
			e.observePendingIDLocked(p.ID)
		}
	}
	for _, j := range st.Pending {
		e.observePendingIDLocked(j.ID)
	}
	for _, j := range st.Pending {
		duplicate := j.ID != "" && seenLocal[j.ID] || j.OrderID != "" && seenBroker[j.OrderID]
		if duplicate {
			e.pendingCheckpointIssue = "duplicate local or broker order identity in checkpoint"
			e.accountingHaltLocked("*", e.pendingCheckpointIssue)
		}
		if j.ID != "" {
			seenLocal[j.ID] = true
		}
		if j.OrderID != "" {
			seenBroker[j.OrderID] = true
		}
		dup := false
		for _, p := range e.pending {
			if p != nil && (j.OrderID != "" && p.OrderID == j.OrderID || j.ID != "" && p.ID == j.ID) {
				// Restore is idempotent only for the same financial/intent state.
				prior := pendingCheckpointRow(p)
				if j.ID == "" {
					prior.ID = ""
				} // legacy row: local display ID was allocated by restore
				if !samePendingCheckpointRow(prior, j) {
					e.pendingCheckpointIssue = "conflicting pending order checkpoint"
					e.accountingHaltLocked("*", e.pendingCheckpointIssue)
				}
				dup = true
				break
			}
		}
		if dup {
			continue
		}
		if d := j.EntryDecision; d != nil && (d.Validate() != nil || d.Ticker != j.Ticker || d.Buy != j.IsBuy || d.PolicyID != j.PolicyID || d.PolicyContextID != j.PolicyContextID) {
			e.accountingHaltLocked("*", "invalid pending entry decision checkpoint")
		}
		if p := j.ProactExit; p != nil && (j.ProactMul <= 0 || !p.Matches(j.Ticker, j.ProactBranch, j.IsBuy, j.Created)) {
			e.accountingHaltLocked("*", "invalid pending original proactive exit checkpoint")
		}
		if !validProactiveMCID(j.ProactMCID) {
			e.accountingHaltLocked("*", "invalid pending MC reference checkpoint")
		}
		id := j.ID
		if id == "" {
			id = e.nextPendingIDLocked()
		}
		e.pending = append(e.pending, &PendingOrder{
			pilotFlags: j.PilotFlags, statusReadPending: j.StatusReadPending,
			CycleID: j.CycleID, DecisionActionID: j.DecisionActionID,
			ProactExit:    proactive.CopyEntryExit(j.ProactExit),
			EntryDecision: trades.CopyEntryDecision(j.EntryDecision), PolicyID: j.PolicyID, PolicyContextID: j.PolicyContextID,
			PortfolioSelectionID: j.PortfolioSelectionID,
			ID:                   id, Created: j.Created,
			Ticker: j.Ticker, IsBuy: j.IsBuy, Short: j.Short, Cover: j.Cover,
			Shares: j.Shares, Price: j.Price, StopDist: j.StopDist, Reason: j.Reason, Filled: j.Filled, FilledNotional: j.FilledNotional,
			ExecutionType:  j.ExecutionType,
			ExitIntentID:   j.ExitIntentID,
			PositionLifeID: j.PositionLifeID, Trial: j.Trial,
			FilledCommission: j.FilledCommission, FeeSource: j.FeeSource,
			Status: j.Status, Protect: j.Protect, Updated: j.Updated,
			OrderID: j.OrderID, ErrMsg: j.ErrMsg, Strategy: j.Strategy, Strats: j.Strats,
			ProactMCID: j.ProactMCID, ProactBranch: j.ProactBranch, ProactMul: j.ProactMul,
		})
		p := e.pending[len(e.pending)-1]
		p.legacyPilotEntry = j.PilotFlags == 0 && p.Status == statusProposed && !localExitProposal(p)
		if !e.pendingUsableLocked(p) || j.Status == statusProposed && j.ID == "" {
			e.pendingCheckpointIssue = "invalid pending order checkpoint; original file preserved"
			e.accountingHaltLocked("*", e.pendingCheckpointIssue)
		}
		restored++
	}
	for _, p := range e.pending {
		if !e.pendingUsableLocked(p) {
			continue
		}
		if p.ExitIntentID != "" {
			if in, ok := e.exitContinuations[p.Ticker]; !ok || in.ID != p.ExitIntentID || in.IsBuy != p.IsBuy {
				e.uncertainExecutionLocked(p.Ticker, "orphaned exit continuation order "+p.OrderID)
			}
		}
	}
	debugf("[персистентность] состояние движка восстановлено: позиций %d, стопов %d, заявок %d — защищено от потери после рестарта", len(st.Ledger), len(st.Stops), restored)
}

// saveState сохраняет текущее внутреннее состояние движка на диск (no-op, если
// персистентность выключена). Вызывается вне e.mu и fillMu.

func (e *Engine) saveState() {
	e.fillMu.Lock()
	defer e.fillMu.Unlock()
	if e.saveStateSerial() == nil {
		e.flushClosedOutboxSerial()
	}
}

// Persist every accepted equity observation, including a rejected entry's risk
// halt. Saving only after a successful order would lose the peak/halt on restart.
func (e *Engine) updateRiskCheckpointObserved(snapshot broker.AccountSnapshot, now time.Time, observed *risk.UpdateObservation) (risk.State, error) {
	return e.updateRiskCheckpointWithClock(snapshot, now, observed, time.Now)
}

func (e *Engine) updateRiskCheckpointWithClock(snapshot broker.AccountSnapshot, now time.Time, observed *risk.UpdateObservation, clock func() time.Time) (risk.State, error) {
	e.fillMu.Lock()
	defer e.fillMu.Unlock()
	e.mu.Lock()
	defer e.mu.Unlock()
	// The snapshot can expire while waiting to update the engine state.
	checkedAt := clock()
	if err := snapshot.Validate(checkedAt); err != nil {
		return e.rk.State(), err
	}
	checkedDay := checkedAt.In(risk.MSK).Format(time.DateOnly)
	if snapshot.RetrievedAt.In(risk.MSK).Format(time.DateOnly) != checkedDay {
		return e.rk.State(), fmt.Errorf("account snapshot belongs to a different Moscow date")
	}
	if now.In(risk.MSK).Format(time.DateOnly) != checkedDay {
		return e.rk.State(), fmt.Errorf("risk decision belongs to a different Moscow date")
	}
	equity := snapshot.Equity
	var state risk.State
	if observed == nil {
		state = e.rk.Update(equity, now)
	} else {
		state, *observed = e.rk.UpdateObserved(equity, now)
	}
	if err := e.saveStateLocked(false, nil); err != nil {
		// Preserve any newly observed risk halt. Withhold the valuation from
		// the entry budget until the risk checkpoint is durable.
		e.updateProactiveBudgetBasis(state, 0, now)
		return state, err
	}
	e.updateProactiveBudgetBasis(state, equity, now)
	return state, nil
}

// Later equity gains cannot increase the realized loss allowance. A lower
// valuation can tighten it. The independent risk halt also applies at entry.
func (e *Engine) updateProactiveBudgetBasis(state risk.State, equity float64, now time.Time) {
	pl := e.cfg.Proactive
	if pl == nil {
		return
	}
	date := now.In(risk.MSK).Format(time.DateOnly)
	basis := 0.0
	if !state.Day.IsZero() && state.Day.In(risk.MSK).Format(time.DateOnly) == date &&
		nonnegativeEntryAmount(state.DayStart) && nonnegativeEntryAmount(equity) {
		basis = math.Min(state.DayStart, equity)
	}
	pl.SetSessionBudget(date, e.rk.Config().MaxDailyLoss, basis)
}

// Caller holds fillMu. The position and fill watermark belong to one checkpoint.
func (e *Engine) saveStateSerial() error {
	return e.saveStateSerialWithControl(false)
}

func (e *Engine) saveStateSerialWithControl(ownerModeRelease bool) error {
	if e.statePath == "" {
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.saveStateLocked(ownerModeRelease, nil)
}

// Caller holds fillMu and mu. A prepared adaptive reset is written before it
// becomes visible to the running controller, whose lock remains held.
func (e *Engine) saveStateLocked(ownerModeRelease bool, preparedReset *adaptiveStateJSON) error {
	if e.statePath == "" {
		return nil
	}
	if err := e.checkPendingStateLocked(); err != nil {
		return err
	}
	if err := e.ensureFillCheckpointLocked(); err != nil {
		return err
	}
	cursor := e.fillCheckpoint.cursor
	e.advanceEntryDayLocked(time.Now())
	manualCheckpoint := e.manual
	if ownerModeRelease {
		// Keep the in-memory gate restrictive until this explicit release has
		// committed. An automatic guard must never observe a tentative false.
		manualCheckpoint = false
	}
	st := engineStateJSON{
		PilotQuota:        e.pilotQuotaSnapshotLocked(time.Now()),
		ExecutionControl:  &executionControlState{Version: 1, Manual: manualCheckpoint},
		ExitContinuations: e.exitContinuations,
		EntryQuota:        &entryQuotaState{Version: 1, Day: e.entryCountDay, Count: e.entryCount, Unknown: e.entryCountUnknown, Attempts: e.entryAttempts, LastAttempt: e.lastEntryAttempt},
		FillJournal:       &cursor,
		LastLossPrice:     copyFMap(e.lastLossPrice), DayLosers: e.dayLosers, DayLosersDay: e.dayLosersDay,
		AccountingVersion: 3,
		ClosedOutbox:      e.closedOutbox,
		Ledger:            make(map[string]ledgerPosJSON, len(e.ledger)),
		Stops:             copyFMap(e.stops),
		ShortStops:        copyFMap(e.shortStops),
		EntryStops:        copyFMap(e.entryStops),
		Scaled:            make([]string, 0, len(e.scaled)),
		WinPeak:           copyFMap(e.winPeak),
		LastTrade:         make(map[string]time.Time, len(e.lastTrade)),
		LastLoss:          make(map[string]time.Time, len(e.lastLoss)),
	}
	if len(e.submissionRecovery) != 0 {
		st.SubmissionReceipts = make(map[string]checkpointedSubmission, len(e.submissionRecovery))
		for id, item := range e.submissionRecovery {
			st.SubmissionReceipts[id] = item.Receipt
		}
	}
	if pl := e.cfg.Proactive; pl != nil {
		pl.BeginSession(time.Now().In(risk.MSK).Format("2006-01-02"))
		budget := pl.BudgetState()
		st.ProactiveBudget = &budget
	}
	// Ветки проактивного контура: только позиции с открытой позицией.
	if len(e.cfg.ProactBranches) > 0 {
		st.ProactBranches = map[string]string{}
		for t, id := range e.cfg.ProactBranches {
			if lp := e.ledger[t]; lp != nil && lp.qty != 0 && id != "" {
				st.ProactBranches[t] = id
			}
		}
	}
	for t := range e.scaled {
		st.Scaled = append(st.Scaled, t)
	}
	st.ProtectScaled = make([]string, 0, len(e.protectScaled))
	for t := range e.protectScaled {
		st.ProtectScaled = append(st.ProtectScaled, t)
	}
	// Проактивные частичные выходы (этап 3 ТЗ): только для живых позиций.
	st.ProactScaled = make([]string, 0, len(e.proactScaled))
	for t := range e.proactScaled {
		if lp := e.ledger[t]; lp != nil && lp.qty != 0 {
			st.ProactScaled = append(st.ProactScaled, t)
		}
	}
	st.ProactPeak = copyFMap(e.s2Peak)
	// Persist attribution and optional conditions separately from risk policy.
	st.AgentOwned = make([]string, 0, len(e.agentOwned))
	for t, on := range e.agentOwned {
		if on {
			st.AgentOwned = append(st.AgentOwned, t)
		}
	}
	sort.Strings(st.AgentOwned)
	st.AgentProtects = make(map[string]agentProtect, len(e.agentProtects))
	for t, p := range e.agentProtects {
		st.AgentProtects[t] = p
	}
	for t, tm := range e.lastTrade {
		st.LastTrade[t] = tm
	}
	for t, tm := range e.lastLoss {
		st.LastLoss[t] = tm
	}
	for t, lp := range e.ledger {
		row := ledgerPosJSON{
			CashFlow:      trades.CopyLifecycleCash(lp.cashFlow),
			InitialRisk:   trades.CopyInitialRisk(lp.initialRisk),
			ProactExit:    proactive.CopyEntryExit(lp.proactExit),
			EntryDecision: trades.CopyEntryDecision(lp.entryDecision), EntryDecisionIssue: lp.entryDecisionIssue, EntryPolicyID: lp.entryPolicyID, EntryPolicyContextID: lp.entryPolicyContextID,
			EntryVwap: lp.entryVwap, EntryVwapPct: lp.entryVwapPct, EntryBreadthOK: lp.entryBreadthOK,
			CommissionEstimated: lp.commissionEstimated,
			Qty:                 lp.qty, Opened: lp.opened, Avg: lp.avg, EntryTime: lp.entryTime,
			SizingStop: lp.sizingStop,
			LastAdd:    lp.lastAdd,
			Realized:   lp.realized, Commission: lp.commission,
			EntryCaptured: lp.entryCaptured, EntryTurnover: lp.entryTurnover, EntryBreadth: lp.entryBreadth, EntryTuneVer: lp.entryTuneVer,
			EntryInd: lp.entryInd, EntryVol: lp.entryVol,
			EntryRegime: lp.entryRegime,
			EntryRvol:   lp.entryRvol, EntryDrop: lp.entryDrop,
			EntryTrendOK: lp.entryTrendOK, EntryHTFOK: lp.entryHTFOK, EntryHTFDown: lp.entryHTFDown,
			EntryGatePeak: lp.entryGatePeak, EntryGateKnife: lp.entryGateKnife, EntryGateWall: lp.entryGateWall,
			EntryStrats: lp.entryStrats, EntryStrat: lp.entryStrat,
			ProactBranch: lp.proactBranch, ProactMul: lp.proactMul,
		}
		// Атрибуция входов переживает рестарт: без этого после перезапуска
		// портфель показывал строки позиций без «Купили: …» (бага 30.10.2026).
		if len(lp.buyers) > 0 {
			buyers := make([]entryStampJSON, 0, len(lp.buyers))
			for _, b := range lp.buyers {
				buyers = append(buyers, entryStampJSON{Who: b.who, Strat: b.strat, Qty: b.qty, At: b.at})
			}
			row.Buyers = buyers
		}
		st.Ledger[t] = row
	}
	// Рабочие заявки («в работе»/«частично исполнена») сохраняем вместе с признаком
	// Protect/Short/Cover и стратегией: после рестарта движок сразу знает, что заявка
	// защитная, и не путает её с обычным выходом (иначе — см. engineStateJSON.Pending).
	for _, p := range e.pending {
		if p.Status != statusWorking && p.Status != statusPartial && p.Status != statusProposed {
			continue // исполненные/отменённые/ошибки — история, её не восстанавливаем
		}
		st.Pending = append(st.Pending, pendingCheckpointRow(p))
	}
	// An undated risk hold is still a durable restriction. Omitting it before
	// the first fresh valuation would turn the next restart into permission.
	if rs := e.rk.State(); !rs.Day.IsZero() || rs.Halted || rs.DrawdownHalted {
		st.RiskState = &rs
	}
	st.AdaptiveRequired = e.adaptiveRequired
	if preparedReset != nil {
		st.Adaptive = preparedReset
	} else if ad := e.adaptiveSource(); ad != nil {
		ad.mu.Lock()
		ad.bindSourceLocked(e.statePath)
		failed := ad.sourceErr
		ad.mu.Unlock()
		if failed {
			e.holdAdaptiveReviewLocked()
		}
		a := ad.stateJSON()
		st.Adaptive = &a
	}
	safety, err := e.accountingSafetyCheckpointLocked()
	if err != nil {
		e.accountingHaltLocked("*", "cannot checkpoint independent accounting restrictions")
		return err
	}
	st.AccountingSafety = safety
	if err := e.captureAccountingOriginLocked(&st); err != nil {
		e.accountingHaltLocked("*", "cannot retain independent accounting checkpoint origin")
		return err
	}
	if err := saveEngineStateIfChanged(e.statePath, st, &e.stateCache, ownerModeRelease); err != nil {
		log.Printf("[engine] сохранение состояния: %v", err)
		e.accountingHaltLocked("*", "cannot checkpoint executions: "+err.Error())
		return err
	} else if debugEnabled && len(e.ledger) > 0 {
		debugf("[персистентность] состояние движка сохранено (%d позиций), переживёт рестарт", len(e.ledger))
	}
	return nil
}

// copyFMap — копия карты float64-значений (для безопасного сохранения).

func copyFMap(m map[string]float64) map[string]float64 {
	out := make(map[string]float64, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// A bounded display journal can only suggest a discrepancy, never prove a
// broker execution. Compare distinct closing orders with the lifecycle's total
// opened quantity, not its remaining quantity: selling 3300 of 6400 leaves 3100.
// Missing lifecycle size/time or broker IDs cannot establish a full close.
// Independent broker/checkpoint reconciliation remains required in all cases.
func phantomLedgerTickers(st *engineStateJSON, entries []broker.Entry) []string {
	var out []string
	if st == nil {
		return out
	}
	for tk, lp := range st.Ledger {
		if lp.Qty <= 0 || lp.Opened < lp.Qty || lp.EntryTime.IsZero() {
			continue
		}
		lastBuy := lp.EntryTime
		for _, en := range entries {
			if en.Ticker == tk && en.Status == statusFilled && en.IsBuy && en.Time.After(lastBuy) {
				lastBuy = en.Time
			}
		}
		sold := make(map[string]int)
		for _, en := range entries {
			if en.Ticker == tk && en.Status == statusFilled && !en.IsBuy && !en.Short && en.OrderID != "" && en.Shares > 0 && en.Time.After(lastBuy) {
				// Repeated journal observations of one order are not new fills.
				sold[en.OrderID] = max(sold[en.OrderID], en.Shares)
			}
		}
		remaining := lp.Opened
		for _, qty := range sold {
			// Saturating subtraction also avoids integer overflow on bad inputs.
			remaining -= min(remaining, qty)
		}
		if remaining == 0 {
			out = append(out, tk) // suspicion only; RestoreState latches a hold
		}
	}
	sort.Strings(out)
	return out
}

// busyTrading — есть ли у движка «живая» работа: открытая позиция или
// заявка в работе. Используется ночным пропуском холостых циклов (runTrade):
// без позиций и заявок при закрытой бирже полный Cycle бессмысленен.
func (e *Engine) busyTrading() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, lp := range e.ledger {
		if lp != nil && lp.qty != 0 {
			return true
		}
	}
	for _, p := range e.pending {
		if p != nil && (p.Status == statusWorking || p.Status == statusPartial) {
			return true
		}
	}
	return false
}

// SetModel подключает самообучаемый анализатор (nil — выключен).

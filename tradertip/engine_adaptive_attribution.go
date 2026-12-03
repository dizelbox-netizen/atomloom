package main

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"time"

	"tradertip/internal/adaptation"
	"tradertip/internal/broker"
	"tradertip/internal/filljournal"
	"tradertip/internal/reconciliation"
	"tradertip/internal/trades"
)

const adaptiveReviewReason = "adaptive financial admission requires independent review"

// adaptiveAttributionResolution proves the narrow agent attribution incident
// for a fully closed Sandbox account. The observed trade and journals remain
// the inputs. Only the derived adaptive outcome receives the sealed label.
type adaptiveAttributionResolution struct {
	Account      string                         `json:"account"`
	Original     trades.Trade                   `json:"original"`
	StartedAt    time.Time                      `json:"startedAt"`
	CompletedAt  time.Time                      `json:"completedAt"`
	Before       broker.AccountSnapshot         `json:"before"`
	OrdersBefore quantityOrderSet               `json:"ordersBefore"`
	Observations []broker.SubmissionObservation `json:"observations"`
	OrdersAfter  quantityOrderSet               `json:"ordersAfter"`
	After        broker.AccountSnapshot         `json:"after"`
	Submissions  string                         `json:"submissions"`
	Fills        string                         `json:"fills"`
}

func (r adaptiveAttributionResolution) correctedTrade() trades.Trade {
	out := trades.CopyTrade(r.Original)
	out.Strategy = out.EntryDecision.Strategy
	return out
}

func (r adaptiveAttributionResolution) verify(ctx context.Context) error {
	original := r.Original
	if original.EntryDecision == nil || original.Strategy != "ИИ-агент" || original.EntryDecision.Strategy != "api-request" ||
		original.IsShort || original.CashFlow == nil || original.CashFlow.Events != 2 ||
		trades.LearningOutcomeExclusion(original, r.StartedAt) != "invalid_entry_decision" {
		return fmt.Errorf("нет исходной сделки с ошибкой атрибуции агента")
	}
	if r.Account == "" || r.StartedAt.IsZero() || r.CompletedAt.Before(r.StartedAt) ||
		r.CompletedAt.Sub(r.StartedAt) > broker.AccountSnapshotTTL ||
		len(r.Submissions)+len(r.Fills) > maxQuantitySourceBytes || len(r.Observations) > maxSubmissionLookups {
		return fmt.Errorf("некорректные границы сверки адаптации")
	}
	for _, s := range []broker.AccountSnapshot{r.Before, r.After} {
		if s.AccountID != r.Account || s.RetrievedAt.Before(r.StartedAt) || s.RetrievedAt.After(r.CompletedAt) ||
			!s.ReconcileMarkedEquity() || len(s.Positions) != 0 || s.BlockedCash != 0 || !sameFillAmount(s.Cash, s.AvailableCash) {
			return fmt.Errorf("не подтверждён пустой портфель Sandbox на выбранном счёте")
		}
	}
	if r.Before.RetrievedAt.After(r.OrdersBefore.At) || r.OrdersBefore.At.After(r.OrdersAfter.At) ||
		r.OrdersAfter.At.After(r.After.RetrievedAt) || r.OrdersBefore.Orders == nil || r.OrdersAfter.Orders == nil ||
		len(r.OrdersBefore.Orders) != 0 || len(r.OrdersAfter.Orders) != 0 || !sameFillAmount(r.Before.Cash, r.After.Cash) {
		return fmt.Errorf("портфель или заявки изменились во время сверки адаптации")
	}

	history, err := parseSubmissionHistory([]byte(r.Submissions))
	if err != nil || len(history) != len(r.Observations) {
		return fmt.Errorf("нет полной истории отправок для сверки адаптации")
	}
	journal, err := filljournal.Parse(ctx, []byte(r.Fills))
	if err != nil || journal.LegacyRecords != 0 || len(journal.Orders) != 2 {
		return fmt.Errorf("нужны два исходных исполнения покупки и продажи")
	}
	local := summarizeOrderFillJournal(journal)
	accountHash := adaptiveSourceHash([]byte(r.Account))
	orders := make(map[string]bool, len(history))
	filled := 0
	for i, row := range history {
		intent, observed := row.Intent, r.Observations[i]
		order := observed.Order
		if intent.Version != 1 || !intent.BrokerBound || intent.Request == nil || intent.AccountSHA256 != accountHash ||
			intent.Ticker != original.Ticker || row.Completion == nil || row.Completion.At.After(r.StartedAt) ||
			row.Completion.BrokerOrderID != order.ID || orders[order.ID] || observed.AccountID != r.Account ||
			observed.RetrievedAt.Before(r.OrdersBefore.At) || observed.RetrievedAt.After(r.OrdersAfter.At) ||
			observed.Validate(*intent.Request, r.CompletedAt) != nil {
			return fmt.Errorf("заявка не совпадает с исходным поручением на выбранном счёте")
		}
		orders[order.ID] = true
		fill, hasFill := local.Orders[order.ID]
		if !hasFill {
			if order.Status != statusCanceled && order.Status != broker.StatusRejected ||
				order.FilledShares != 0 || order.Commission == nil || *order.Commission != 0 {
				return fmt.Errorf("заявка без записи исполнения не подтверждена как завершённая без расходов")
			}
			continue
		}
		if order.Status != broker.StatusFilled || order.FilledShares != original.Qty || fill.RecordedDeltas != 1 ||
			fill.LastRecordedAt.Before(intent.At) || fill.LastRecordedAt.After(r.StartedAt) ||
			compareOrderFills(fill, order) != "quantities_prices_fees_match_snapshot" {
			return fmt.Errorf("не совпали исполнение, сумма или комиссия брокера")
		}
		filled++
	}
	if filled != len(local.Orders) {
		return fmt.Errorf("есть исполнение без подтверждённого поручения брокера")
	}
	// The journal replay reconstructs LifecycleCash and compares the exact
	// digest and original execution decision to the corrected projection.
	audit, err := reconciliation.AuditOutcomeEvidence(ctx, []trades.Trade{r.correctedTrade()}, []byte(r.Fills), r.StartedAt)
	if err != nil || audit.Eligible != 1 || audit.OpenObservedPositions != 0 || audit.FutureFillRecords != 0 ||
		audit.Evidence.FinancialAndDecisionEligible != 1 {
		return fmt.Errorf("кассовый цикл или запечатанное решение не совпали с исполнениями")
	}
	return nil
}

func isolatedAdaptiveCheckpoint(st *engineStateJSON) bool {
	if st == nil || st.Adaptive == nil || st.AccountingSafety == nil {
		return false
	}
	a := st.Adaptive
	return a.NeedsRebuild && a.AdmissionVersion == trades.LearningPolicyVersion &&
		a.FeedbackVersion == adaptation.FeedbackPolicyVersion && a.Wins == 0 && a.Losses == 0 && a.LossStreak == 0 &&
		len(a.History) == 0 && len(a.Tickers) == 0 && len(a.TickerResets) == 0 &&
		len(st.AccountingSafety.Issues) == 1 && st.AccountingSafety.Issues["*"] == adaptiveReviewReason &&
		len(st.AccountingSafety.Uncertain) == 0 && st.AccountingSafety.AdaptiveResolution == 0
}

func adaptiveResolutionSupersedesCheckpoint(j *accountingOriginalJournal, st *engineStateJSON) bool {
	return j != nil && j.adaptiveResolution != nil && isolatedAdaptiveCheckpoint(st) &&
		quantityCheckpointSource(j, st) && st.AccountingOrigin.Source.Records == j.state.AdaptiveResolution-1
}

func (e *Engine) adaptiveRepairAccountMatches(account string) bool {
	return executionEnvironment(e.br) == "SANDBOX" && account != "" && e.statePath != "" &&
		filepath.Base(filepath.Dir(e.statePath)) == account &&
		submissionAccountSHA256(e.br) == adaptiveSourceHash([]byte(account)) &&
		e.trades != nil && filepath.Clean(e.trades.Dir()) == filepath.Dir(e.statePath)
}

// A later journal may contain further executions. Recovery requires the
// complete originally reviewed prefix, plus the unchanged stored trade.
func (e *Engine) checkAdaptiveRepairSources(r adaptiveAttributionResolution) error {
	if !e.adaptiveRepairAccountMatches(r.Account) {
		return fmt.Errorf("сверка адаптации предназначена для другого счёта Sandbox")
	}
	for suffix, prefix := range map[string]string{".submissions.jsonl": r.Submissions, ".fills.jsonl": r.Fills} {
		actual, err := readEngineCheckpoint(e.statePath + suffix)
		if err != nil || !bytes.HasPrefix(actual, []byte(prefix)) {
			return fmt.Errorf("исходный журнал сверки адаптации изменился")
		}
	}
	exit, err := time.Parse(time.RFC3339Nano, r.Original.ExitTime)
	if err != nil {
		return err
	}
	rows, err := e.trades.Range(exit, exit.Add(time.Nanosecond))
	if err != nil || len(rows) != 1 || !trades.SameLearningRecord(rows[0], r.Original) {
		return fmt.Errorf("исходная сделка в хранилище изменилась")
	}
	return nil
}

type adaptiveAttributionRebuildInput struct {
	From       time.Time
	Rows       []trades.Trade
	Resolution adaptiveAttributionResolution
}

func (a *adaptive) canRepairAttributionLocked() bool {
	return !a.configInvalid && !a.sourceErr && (!a.needsRebuild ||
		a.admission.InputRecords == 1 && a.admission.Accepted == 0 &&
			len(a.admission.Excluded) == 1 && a.admission.Excluded["invalid_entry_decision"] == 1 &&
			len(a.history) == 0 && len(a.tickerResets) == 0)
}

func (a *adaptive) applyAttributionRebuildLocked(input adaptiveAttributionRebuildInput, at time.Time) bool {
	r := input.Resolution
	if !a.canRepairAttributionLocked() || input.From.IsZero() || len(input.Rows) > 10000 ||
		r.CompletedAt.After(at) || r.verify(context.Background()) != nil {
		return false
	}
	exit, err := time.Parse(time.RFC3339Nano, r.Original.ExitTime)
	if err != nil {
		return false
	}
	projected := append([]trades.Trade(nil), input.Rows...)
	found := false
	for i, row := range projected {
		if row.ID != r.Original.ID {
			continue
		}
		if found || !trades.SameLearningRecord(row, r.Original) {
			return false
		}
		projected[i], found = r.correctedTrade(), true
	}
	inWindow := !exit.Before(input.From)
	if found != inWindow {
		return false
	}
	a.needsRebuild = false
	ok := a.applyRebuildLocked(projected, false, at)
	if ok {
		a.storeHistoryFrom = input.From
	}
	return ok
}

func (a *adaptive) rebuildAttributionLocked(input adaptiveAttributionRebuildInput, at time.Time) bool {
	event := a.beginSourceLocked("ATTRIBUTION_REBUILD", input, at, "SANDBOX_RECONCILIATION")
	ok := event != nil && a.applyAttributionRebuildLocked(input, at)
	a.endSourceLocked(event, adaptiveAttributionResult(ok))
	return ok && !a.sourceErr
}

func adaptiveAttributionResult(ok bool) string {
	if ok {
		return "attribution_rebuilt"
	}
	return "attribution_rejected"
}

func (e *Engine) loadResolvedAdaptiveAttribution(a *adaptive, r adaptiveAttributionResolution, from time.Time) bool {
	if e.checkAdaptiveRepairSources(r) != nil {
		return false
	}
	rows, err := e.trades.Range(from, time.Time{})
	if err != nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.rebuildAttributionLocked(adaptiveAttributionRebuildInput{From: from, Rows: rows, Resolution: r}, time.Now())
}

// ReconcileAdaptiveAttribution only repairs the known, isolated Sandbox
// admission failure. It has no order or portfolio mutation path.
func (e *Engine) ReconcileAdaptiveAttribution(parent context.Context, account, tradeID string) error {
	if parent == nil || tradeID == "" || !e.adaptiveRepairAccountMatches(account) {
		return fmt.Errorf("укажите выбранный счёт Sandbox и идентификатор исходной сделки")
	}
	ctx, cancel := context.WithTimeout(parent, 12*time.Second)
	defer cancel()
	if !e.cycleMu.TryLock() {
		return errSubmissionInspectionBusy
	}
	defer e.cycleMu.Unlock()
	if !e.orderMu.TryLock() {
		return errSubmissionInspectionBusy
	}
	defer e.orderMu.Unlock()
	if !e.fillMu.TryLock() {
		return errSubmissionInspectionBusy
	}
	defer e.fillMu.Unlock()
	ad := e.adaptiveSource()
	if ad == nil {
		return fmt.Errorf("адаптивная связь недоступна")
	}
	checkpoint, err := LoadEngineState(e.statePath)
	if err != nil {
		return err
	}
	e.mu.Lock()
	j := e.ensureAccountingOriginalLocked()
	prior := j.adaptiveResolution
	ready := e.adaptiveAttributionReady
	prefix := adaptiveSourceHash(j.raw)
	eligible := e.adaptiveRepairStateLocked(j) && isolatedAdaptiveCheckpoint(checkpoint) &&
		quantityCheckpointSource(j, checkpoint) && checkpoint.AccountingOrigin.Source.PrefixSHA256 == prefix
	e.mu.Unlock()
	if ready && prior != nil && prior.Original.ID == tradeID {
		return e.checkAdaptiveRepairSources(*prior)
	}
	if !eligible {
		return fmt.Errorf("нужна единственная зафиксированная ошибка атрибуции без других ограничений")
	}
	from := time.Now().AddDate(0, 0, -14)
	rows, err := e.trades.Range(from, time.Time{})
	if err != nil || len(rows) != 1 || rows[0].ID != tradeID {
		return fmt.Errorf("сверка ожидает одну исходную сделку с указанным идентификатором")
	}
	r, err := e.readAdaptiveAttributionEvidence(ctx, account, rows[0])
	if err != nil {
		return err
	}
	if err := r.verify(ctx); err != nil {
		return err
	}
	if err := e.checkAdaptiveRepairSources(r); err != nil {
		return err
	}

	e.mu.Lock()
	if err := ctx.Err(); err != nil {
		e.mu.Unlock()
		return err
	}
	if !e.adaptiveRepairStateLocked(e.accountingOriginal) || adaptiveSourceHash(e.accountingOriginal.raw) != prefix ||
		e.fillCheckpoint.cursor.SHA256 != adaptiveSourceHash([]byte(r.Fills)) {
		e.mu.Unlock()
		return fmt.Errorf("состояние изменилось во время сверки адаптации")
	}
	ad.mu.Lock()
	if !ad.needsRebuild || !ad.canRepairAttributionLocked() {
		ad.mu.Unlock()
		e.mu.Unlock()
		return fmt.Errorf("текущая блокировка адаптации отличается от проверенной причины")
	}
	at := time.Now().UTC()
	err = e.appendOriginalAccountingLocked(accountingHold{Ticker: "*", Reason: adaptiveReviewReason, At: at, AdaptiveResolution: &r})
	if err == nil {
		input := adaptiveAttributionRebuildInput{From: from, Rows: rows, Resolution: r}
		if ad.rebuildAttributionLocked(input, at) && !ad.needsRebuild {
			e.adaptiveAttributionReady = true
			delete(e.accountingIssues, "*")
		} else {
			err = fmt.Errorf("разрешение записано, адаптивное состояние требует восстановления при запуске")
		}
	} else {
		e.latchAccountingSourceUnknownLocked()
	}
	ad.mu.Unlock()
	e.mu.Unlock()
	if err != nil {
		return err
	}
	return e.saveStateSerial()
}

func (e *Engine) adaptiveRepairStateLocked(j *accountingOriginalJournal) bool {
	if j == nil || j.failed || !j.exists || j.native != 1 || j.records != 1 ||
		e.checkPendingStateLocked() != nil || e.ensureFillCheckpointLocked() != nil ||
		len(e.closedOutbox) != 0 || len(e.submissionRecovery) != 0 ||
		len(e.accountingIssues) != 1 || e.accountingIssues["*"] != adaptiveReviewReason || len(e.uncertainTickers) != 0 {
		return false
	}
	for _, position := range e.ledger {
		if position != nil && position.qty != 0 {
			return false
		}
	}
	for _, order := range e.pending {
		if order != nil && (order.Status == statusWorking || order.Status == statusPartial || order.Status == statusProposed) {
			return false
		}
	}
	return true
}

func (e *Engine) readAdaptiveAttributionEvidence(ctx context.Context, account string, original trades.Trade) (adaptiveAttributionResolution, error) {
	r := adaptiveAttributionResolution{Account: account, Original: original, StartedAt: time.Now().UTC()}
	reader, ok := e.br.(broker.SubmissionReader)
	if !ok {
		return r, fmt.Errorf("адресная проверка заявок брокером недоступна")
	}
	submissions, err := readEngineCheckpoint(e.statePath + ".submissions.jsonl")
	if err != nil {
		return r, err
	}
	fills, err := readEngineCheckpoint(e.statePath + ".fills.jsonl")
	if err != nil {
		return r, err
	}
	if len(submissions)+len(fills) > maxQuantitySourceBytes {
		return r, fmt.Errorf("исходные журналы превышают бюджет сверки")
	}
	r.Submissions, r.Fills = string(submissions), string(fills)
	history, err := parseSubmissionHistory(submissions)
	if err != nil || len(history) > maxSubmissionLookups {
		return r, fmt.Errorf("не удалось прочитать полный список поручений")
	}
	r.Before, err = broker.ReadAccountSnapshotContext(ctx, e.br)
	if err != nil {
		return r, err
	}
	readOrders := func() (quantityOrderSet, error) {
		orders, err := broker.ReadWorkingOrders(ctx, e.br)
		return quantityOrderSet{At: time.Now().UTC(), Orders: append([]broker.Order{}, orders...)}, err
	}
	r.OrdersBefore, err = readOrders()
	if err != nil || len(r.OrdersBefore.Orders) != 0 {
		return r, fmt.Errorf("брокер не подтвердил отсутствие рабочих заявок")
	}
	for _, row := range history {
		if row.Intent.Request == nil || row.Completion == nil ||
			row.Intent.AccountSHA256 != adaptiveSourceHash([]byte(account)) {
			return r, fmt.Errorf("есть незавершённое или неподтверждённое поручение")
		}
		o, err := reader.LookupSubmission(ctx, *row.Intent.Request)
		if err != nil {
			return r, err
		}
		r.Observations = append(r.Observations, o)
	}
	r.OrdersAfter, err = readOrders()
	if err != nil {
		return r, err
	}
	r.After, err = broker.ReadAccountSnapshotContext(ctx, e.br)
	r.CompletedAt = time.Now().UTC()
	return r, err
}

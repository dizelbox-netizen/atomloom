package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"tradertip/internal/broker"
)

const rejectionHistoryLimit = 50

// Diagnostics describe the returned error, never an execution acknowledgement,
// an idempotency decision, or permission to retry. Raw causes stay private.
type executionFailureObservation struct {
	Version int
	Code    string
}

var errHistoricalLongEntryVeto = errors.New("historical long entry veto")

type historicalLongEntryVetoError struct{ cause error }

func (e *historicalLongEntryVetoError) Error() string { return e.cause.Error() }
func (e *historicalLongEntryVetoError) Unwrap() error { return errHistoricalLongEntryVeto }

func executionFailureFrom(err error) *executionFailureObservation {
	if err == nil {
		return nil
	}
	code := "execution_unconfirmed"
	var uncertain *broker.UncertainExecutionError
	var unsent *broker.UnsentSubmissionError
	var schedule *sessionEntryRefusal
	switch {
	case errors.As(err, &uncertain):
		code = "broker_outcome_unknown"
	case errors.As(err, &schedule):
		code = "session_schedule"
	case errors.Is(err, errReductionVenueUnavailable):
		code = "reduce_venue_unavailable"
	case errors.Is(err, errReductionReadUnavailable):
		code = "reduce_read_unavailable"
	case errors.Is(err, errReductionOrderSettled):
		code = "reduce_order_settled"
	case errors.Is(err, errReductionNotSent):
		code = "reduce_not_sent"
	case errors.Is(err, errOpeningRangeNotSent):
		code = "orb_not_sent"
	case errors.As(err, &unsent):
		code = "adapter_guard_refused"
	case researchEntryReleaseDenied(err):
		code = "independent_release"
	case errors.Is(err, errHistoricalLongEntryVeto):
		code = "historical_regime"
	case errors.Is(err, context.DeadlineExceeded):
		code = "operation_deadline"
	case errors.Is(err, context.Canceled):
		code = "operation_cancelled"
	}
	return &executionFailureObservation{Version: 1, Code: code}
}

func executionFailureReason(code string) string {
	switch code {
	case "session_schedule":
		return "расписание закрыло вход по этой заявке"
	case "reduce_venue_unavailable":
		return errReductionVenueUnavailable.Error()
	case "reduce_read_unavailable":
		return errReductionReadUnavailable.Error()
	case "reduce_order_settled":
		return errReductionOrderSettled.Error()
	case "reduce_not_sent":
		return errReductionNotSent.Error()
	case "orb_not_sent":
		return errOpeningRangeNotSent.Error()
	case "historical_regime":
		return "исторический режим запрещает новую покупку"
	case "independent_release":
		return "исследовательский источник не прошёл независимый допуск полного торгового профиля"
	case "adapter_guard_refused":
		return "финальная проверка адаптера запретила отправку этой заявки"
	case "broker_outcome_unknown":
		return "результат заявки у брокера неизвестен; требуется сверка до новых операций"
	case "operation_deadline":
		return "срок операции истёк; результат заявки нужно проверить"
	case "operation_cancelled":
		return "операция отменена; результат заявки нужно проверить"
	case "execution_unconfirmed":
		return "исполнение не подтверждено; проверьте состояние заявки и журнал"
	}
	return ""
}

func validateExecutionFailureRecord(r decisionAuditRecord) error {
	f := r.Failure
	if f == nil {
		return nil
	} // Historical records without a reason stay unknown.
	if f.Version != 1 || executionFailureReason(f.Code) == "" || r.Stage != "execution_outcome" || r.ActionIndex < 0 || len(r.Actions) != 1 || (r.Outcome != "placement_returned_error" && r.Outcome != "proposal_unavailable") {
		return fmt.Errorf("invalid execution failure observation scope or code")
	}
	return nil
}

func (e *Engine) appendRejection(row RejLog) {
	if e == nil {
		return
	}
	e.rejMu.Lock()
	e.appendRejectionLocked(row)
	e.rejMu.Unlock()
}

// Caller owns rejMu. Legacy decision notices and returned-error observations
// share the same bounded storage and display-copy contract.
func (e *Engine) appendRejectionLocked(row RejLog) {
	e.rejections = append(e.rejections, row)
	if len(e.rejections) > rejectionHistoryLimit {
		e.rejections = e.rejections[len(e.rejections)-rejectionHistoryLimit:]
	}
}

// Missing a transient row must be visible, but diagnostics cannot keep a
// canceled command waiting. Saturation preserves the fact of lost observations.
func (e *Engine) noteExecutionDiagnosticDrop() {
	for {
		previous := e.executionFailureDrops.Load()
		if previous == ^uint64(0) || e.executionFailureDrops.CompareAndSwap(previous, previous+1) {
			return
		}
	}
}

func (e *Engine) tryAppendExecutionFailure(row RejLog) {
	if e == nil {
		return
	}
	if !e.rejMu.TryLock() {
		e.noteExecutionDiagnosticDrop()
		return
	}
	defer e.rejMu.Unlock()
	e.appendRejectionLocked(row)
}

func (e *Engine) FailureDiagnosticsDropped() uint64 {
	if e == nil {
		return 0
	}
	return e.executionFailureDrops.Load()
}

// Called after operation locks have been released. No broker/state/control IO,
// new order, risk transition or error parsing belongs to this observer.
func (e *Engine) observeExecutionFailure(ctx context.Context, a Action, phase string, err error) {
	f := executionFailureFrom(err)
	if f == nil || (phase != "proposal" && phase != "placement") {
		return
	}
	link := decisionLink(ctx)
	if !validDecisionCorrelation(link) {
		link = decisionCorrelation{}
	}
	ticker := a.Ticker
	if len(ticker) == 0 || len(ticker) > 32 {
		ticker = ""
	}
	for _, ch := range ticker {
		if !(ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '.' || ch == '_' || ch == '-') {
			ticker = ""
			break
		}
	}
	dir := "покупка"
	if !a.IsBuy {
		dir = "продажа"
	}
	e.tryAppendExecutionFailure(RejLog{At: time.Now().UTC(), Ticker: ticker, Dir: dir, Reason: executionFailureReason(f.Code), Code: f.Code, Phase: phase, CycleID: link.CycleID, ActionID: link.ActionID})
}

func (c *decisionCycleAudit) actionFailure(index int, a Action, outcome string, err error) {
	if c != nil {
		record := decisionAuditRecord{Cycle: c.id, Stage: "execution_outcome", ActionIndex: index, Actions: []Action{a}, Outcome: outcome, Failure: executionFailureFrom(err)}
		var schedule *sessionEntryRefusal
		if record.Failure != nil && record.Failure.Code == "session_schedule" && errors.As(err, &schedule) {
			record.SessionClocks = map[string]sessionClockDecision{a.Ticker: schedule.clock}
		}
		_ = c.journal.write(record)
	}
}

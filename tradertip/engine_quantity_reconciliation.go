package main

// Explicit repair of one non-execution heuristic incident. It never settles
// missing entry costs/fees, changes positions or sends/cancels broker orders.
import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"reflect"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/filljournal"
)

const journalDiscrepancyCause = "uncertain broker submission checkpoint/journal-discrepancy; reconcile orders and positions"
const maxQuantitySourceBytes = 32 << 10

type quantityOrderSet struct {
	At     time.Time      `json:"at"`
	Orders []broker.Order `json:"orders"`
}

type quantityReconciliation struct {
	Version      int                            `json:"version"`
	Account      string                         `json:"account"`
	Quantity     int                            `json:"quantity"`
	Opened       int                            `json:"opened"`
	EntryTime    time.Time                      `json:"entryTime"`
	Average      float64                        `json:"average"`
	StartedAt    time.Time                      `json:"startedAt"`
	CompletedAt  time.Time                      `json:"completedAt"`
	Before       broker.AccountSnapshot         `json:"before"`
	OrdersBefore quantityOrderSet               `json:"ordersBefore"`
	Observations []broker.SubmissionObservation `json:"observations"`
	OrdersAfter  quantityOrderSet               `json:"ordersAfter"`
	After        broker.AccountSnapshot         `json:"after"`
	// Complete captured local journals, replayed without broker/file reads.
	// This bounded repair refuses larger inputs instead of truncating them.
	Submissions string `json:"submissions"`
	Fills       string `json:"fills"`
	// Version 2 verifies only a current imported holding. It never attests a
	// historical execution, original entry time, cash flow or fee.
	OriginalFinanceUnknown bool `json:"originalFinanceUnknown,omitempty"`
}

func copyQuantityResolutions(in map[string]int) map[string]int {
	out := make(map[string]int, len(in))
	for ticker, seq := range in {
		out[ticker] = seq
	}
	return out
}

// A financial reason may precede uncertainty and must not be mistaken for its
// cause. Legacy uncertainty without a native cause is deliberately ineligible.
func quantityResolutionCausesMatch(raw []byte, ticker string) bool {
	return quantityResolutionCausesMatchVersion(raw, ticker, 1)
}

func quantityResolutionCausesMatchVersion(raw []byte, ticker string, version int) bool {
	found, eligible := false, true
	legacy := false
	for _, line := range bytes.Split(raw, []byte{'\n'}) {
		if len(line) == 0 {
			continue
		}
		var row accountingHold
		if json.Unmarshal(line, &row) != nil {
			return false
		}
		if row.Ticker != ticker {
			continue
		}
		if row.Version == 2 {
			found, eligible, legacy = false, true, false
		}
		if row.Uncertain {
			found = true
			nativeCause := row.Version == 1 && row.Cause == journalDiscrepancyCause
			legacyHeuristic := version == 2 && row.Version == 0 && row.Reason == journalDiscrepancyCause && !row.At.IsZero()
			eligible = eligible && (nativeCause || legacyHeuristic)
			legacy = legacy || legacyHeuristic
		}
	}
	return ticker != "*" && found && eligible && (version == 1 || version == 2 && legacy)
}

func validateQuantityReconciliation(r quantityReconciliation, ticker string, eventAt time.Time) error {
	bad := func() error { return fmt.Errorf("quantity reconciliation evidence unavailable or inconsistent") }
	partialExit := r.Version == 1 && !r.OriginalFinanceUnknown && r.Opened > r.Quantity && len(r.Observations) > 0
	imported := r.Version == 2 && r.OriginalFinanceUnknown && r.Opened == r.Quantity && r.EntryTime.IsZero() && r.Observations != nil && len(r.Observations) == 0
	if (!partialExit && !imported) || ticker == "" || ticker == "*" || r.Account == "" || r.Quantity <= 0 ||
		r.EntryTime.After(r.StartedAt) ||
		r.Average <= 0 || !fillNumber(r.Average) || r.StartedAt.IsZero() || r.CompletedAt.Before(r.StartedAt) ||
		r.CompletedAt.After(eventAt) || eventAt.Sub(r.StartedAt) > broker.AccountSnapshotTTL ||
		len(r.Submissions)+len(r.Fills) > maxQuantitySourceBytes || len(r.Observations) > maxSubmissionLookups {
		return bad()
	}
	for _, s := range []broker.AccountSnapshot{r.Before, r.After} {
		if s.Validate(r.CompletedAt) != nil || s.AccountID != r.Account || s.Valuation != "broker_market" ||
			s.RetrievedAt.Before(r.StartedAt) || s.RetrievedAt.After(r.CompletedAt) {
			return bad()
		}
		matched := false
		for _, p := range s.Positions {
			if p.Ticker == ticker {
				matched = p.Qty == r.Quantity && math.Abs(p.AvgPrice-r.Average) <= .01
			}
		}
		if !matched {
			return bad()
		}
	}
	if r.Before.RetrievedAt.After(r.OrdersBefore.At) || r.OrdersBefore.At.After(r.OrdersAfter.At) ||
		r.OrdersAfter.At.After(r.After.RetrievedAt) {
		return bad()
	}
	for _, set := range []quantityOrderSet{r.OrdersBefore, r.OrdersAfter} {
		if set.At.Before(r.StartedAt) || set.At.After(r.CompletedAt) || set.Orders == nil || len(set.Orders) != 0 {
			return bad() // conservative: no working orders anywhere on this account
		}
	}
	history, err := parseSubmissionHistory([]byte(r.Submissions))
	if err != nil {
		return bad()
	}
	local, err := filljournal.Parse(context.Background(), []byte(r.Fills))
	if err != nil {
		return bad()
	}
	if imported && !importedQuantitySourcesMatch(ticker, history, local) {
		return bad()
	}
	observations := map[string]broker.SubmissionObservation{}
	for _, o := range r.Observations {
		if _, exists := observations[o.RequestID]; exists || o.AccountID != r.Account ||
			o.RetrievedAt.Before(r.OrdersBefore.At) || o.RetrievedAt.After(r.OrdersAfter.At) {
			return bad()
		}
		observations[o.RequestID] = o
	}
	matched := 0
	remaining := r.Opened
	for _, row := range history {
		if row.Completion == nil || row.Intent.At.After(r.StartedAt) || row.Completion.At.After(r.StartedAt) {
			return bad() // absence from the current order set cannot reject an intent
		}
		if row.Intent.Ticker != ticker {
			continue
		}
		i := row.Intent
		o, exists := observations[i.ID]
		if !exists || i.Version != 1 || !i.BrokerBound || i.Request == nil || row.Completion.BrokerOrderID != o.Order.ID ||
			o.Validate(*i.Request, r.CompletedAt) != nil ||
			(o.Order.Status != broker.StatusFilled && o.Order.Status != broker.StatusRejected && o.Order.Status != statusCanceled) {
			return bad()
		}
		if o.Order.FilledShares > 0 {
			f, ok := local.Orders[o.Order.ID]
			if !ok || f.LastRecordedAt.After(r.StartedAt) || compareOrderFills(localOrderFills{
				orderFillEvidence: f.OrderEvidence, RecordedDeltas: f.RecordedDeltas,
				CoverageComplete: f.CoverageComplete, SizingCoverageComplete: f.SizingCoverageComplete,
				FeesConfirmed: f.FeesConfirmed, HasFeeAdjustments: f.HasFeeAdjustments, Overfilled: f.Overfilled,
				LastRecordedAt: f.LastRecordedAt}, o.Order) != "quantities_prices_fees_match_snapshot" {
				return bad()
			}
			// This repair explains a partial scale-out of a known lifecycle.
			// Re-entry, averaging and unknown earlier fills need another audit.
			// Imported holdings may have an explicitly unknown entry time. In
			// that case the COMPLETE native journal still has to explain every
			// reduction from Opened; no historical entry time/fee is invented.
			if i.Request.IsBuy || !r.EntryTime.IsZero() && i.At.Before(r.EntryTime) || o.Order.FilledShares > remaining {
				return bad()
			}
			remaining -= o.Order.FilledShares
		} else if f, ok := local.Orders[o.Order.ID]; ok && f.CumulativeShares != 0 {
			return bad()
		}
		matched++
	}
	if matched != len(observations) || remaining != r.Quantity {
		return bad()
	}
	return nil
}

// An exact source boundary is required; checkpoint-only restrictions can never
// be erased by pointing to an otherwise valid journal with different inputs.
func quantityCheckpointSource(j *accountingOriginalJournal, st *engineStateJSON) bool {
	if j == nil || j.failed || st == nil || st.AccountingOrigin == nil || st.AccountingOrigin.SourceIssue != "" ||
		st.AccountingSafety == nil || accountingBoundaryPrefix(j.raw, j.exists, st.AccountingOrigin.Source) != nil {
		return false
	}
	return accountingJSONHash(st.AccountingSafety) == st.AccountingOrigin.Source.StateSHA256
}

func (e *Engine) quantityResolutionSupersedesCheckpointLocked(st *engineStateJSON, ticker string) bool {
	j := e.accountingOriginal
	return j != nil && !j.state.Uncertain[ticker] &&
		j.state.QuantityResolutions[ticker] > st.AccountingSafety.QuantityResolutions[ticker] &&
		quantityCheckpointSource(j, st) && j.state.QuantityResolutions[ticker] > st.AccountingOrigin.Source.Records
}

func checkAccountingResolutionCheckpoint(path string, previous, next *engineStateJSON) error {
	bad := func() error {
		return fmt.Errorf("checkpoint restriction change has no matching durable resolution")
	}
	j, err := readAccountingOriginal(path + ".holds.jsonl")
	if err != nil || !quantityCheckpointSource(j, previous) || !quantityCheckpointSource(j, next) ||
		next.AccountingOrigin.Source.Bytes > len(j.raw) {
		return bad()
	}
	resolved, err := parseAccountingOriginal(j.raw[:next.AccountingOrigin.Source.Bytes])
	if err != nil || !reflect.DeepEqual(resolved.state, next.AccountingSafety) {
		return bad()
	}
	adaptiveResolved := adaptiveResolutionSupersedesCheckpoint(j, previous) &&
		resolved.state.AdaptiveResolution == j.state.AdaptiveResolution
	startupResolved := startupReadResolutionSupersedesCheckpoint(j, previous) &&
		resolved.state.StartupReadResolution == j.state.StartupReadResolution
	for ticker, reason := range previous.AccountingSafety.Issues {
		if ticker == "*" && (reason == adaptiveReviewReason && adaptiveResolved || startupResolved) {
			continue
		}
		if next.AccountingSafety.Issues[ticker] != reason {
			return bad()
		}
	}
	if previous.AccountingSafety.AdaptiveResolution != 0 &&
		previous.AccountingSafety.AdaptiveResolution != next.AccountingSafety.AdaptiveResolution {
		return bad()
	}
	if previous.AccountingSafety.StartupReadResolution != 0 &&
		previous.AccountingSafety.StartupReadResolution != next.AccountingSafety.StartupReadResolution && !startupResolved {
		return bad()
	}
	for ticker, seq := range previous.AccountingSafety.QuantityResolutions {
		if next.AccountingSafety.QuantityResolutions[ticker] < seq {
			return bad()
		}
	}
	for ticker := range previous.AccountingSafety.Uncertain {
		if ticker == "*" && startupResolved {
			continue
		}
		if !next.AccountingSafety.Uncertain[ticker] &&
			next.AccountingSafety.QuantityResolutions[ticker] <= previous.AccountingOrigin.Source.Records {
			return bad()
		}
	}
	return nil
}

// This first bounded repair is Sandbox-only and long-only. A generic financial
// or unknown-request reconciliation needs a separately reviewed procedure.
func (e *Engine) ReconcileJournalQuantity(parent context.Context, ticker, account string) error {
	return e.reconcileJournalQuantity(parent, ticker, account, 1)
}

func (e *Engine) reconcileJournalQuantity(parent context.Context, ticker, account string, version int) error {
	identity, ok := e.br.(interface{ Live() bool })
	if !ok || identity.Live() || account == "" || ticker == "" || ticker == "*" || e.statePath == "" ||
		filepath.Base(filepath.Dir(e.statePath)) != account {
		return fmt.Errorf("явная сверка количества доступна только для указанного Sandbox-счёта")
	}
	if parent == nil {
		return fmt.Errorf("контекст сверки обязателен")
	}
	ctx, cancel := context.WithTimeout(parent, 12*time.Second)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return err
	}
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
	reader, ok := e.br.(broker.SubmissionReader)
	if !ok {
		return fmt.Errorf("проверка исходных заявок брокером недоступна")
	}
	e.mu.Lock()
	pendingErr := e.checkPendingStateLocked()
	j := e.ensureAccountingOriginalLocked()
	state, stateErr := e.accountingSafetyCheckpointLocked()
	p := e.ledger[ticker]
	eligible := pendingErr == nil && stateErr == nil && !j.failed && j.path != "" && !e.uncertainTickers["*"] &&
		e.uncertainTickers[ticker] && p != nil && p.qty > 0 &&
		accountingJSONHash(state) == accountingJSONHash(j.state) && quantityResolutionCausesMatchVersion(j.raw, ticker, version) &&
		(version == 1 || version == 2 && importedQuantityPositionEligible(p))
	for _, order := range e.pending {
		if order != nil && (order.Status == statusWorking || order.Status == statusPartial) {
			eligible = false
		}
	}
	var quantity int
	var opened int
	var entryTime time.Time
	var average float64
	if p != nil {
		quantity, average = p.qty, p.avg
		opened, entryTime = p.opened, p.entryTime
	}
	prefix := adaptiveSourceHash(j.raw)
	if eligible && e.ensureFillCheckpointLocked() != nil {
		eligible = false
	}
	e.mu.Unlock()
	if !eligible {
		return fmt.Errorf("сверка отклонена: требуется единственная подтверждённая причина checkpoint/journal-discrepancy без рабочих или неопределённых заявок")
	}
	r := quantityReconciliation{Version: version, Account: account, Quantity: quantity, Opened: opened, EntryTime: entryTime, Average: average, StartedAt: time.Now().UTC(), Observations: []broker.SubmissionObservation{}, OriginalFinanceUnknown: version == 2}
	submissions, err := readEngineCheckpoint(e.statePath + ".submissions.jsonl")
	if err != nil {
		return err
	}
	fills, err := readEngineCheckpoint(e.statePath + ".fills.jsonl")
	if err != nil {
		return err
	}
	if len(submissions)+len(fills) > maxQuantitySourceBytes {
		return fmt.Errorf("исходные журналы превышают бюджет явной сверки")
	}
	r.Submissions, r.Fills = string(submissions), string(fills)
	history, err := parseSubmissionHistory(submissions)
	if err != nil {
		return err
	}
	for _, row := range history {
		if row.Completion == nil || row.Intent.Ticker == ticker && (row.Intent.Version != 1 || !row.Intent.BrokerBound || row.Intent.Request == nil) {
			return fmt.Errorf("сверка отклонена: есть незавершённое или неподтверждаемое поручение")
		}
	}
	if version == 2 {
		local, err := filljournal.Parse(ctx, fills)
		if err != nil || !importedQuantitySourcesMatch(ticker, history, local) {
			return fmt.Errorf("импортированная позиция содержит native-историю; требуется отдельная сверка исполнений")
		}
	}
	r.Before, err = broker.ReadAccountSnapshotContext(ctx, e.br)
	if err != nil {
		return err
	}
	readOrders := func() (quantityOrderSet, error) {
		set := quantityOrderSet{At: time.Now().UTC(), Orders: []broker.Order{}}
		orders, err := broker.ReadWorkingOrders(ctx, e.br)
		if err == nil {
			set.Orders = append(set.Orders, orders...)
		}
		return set, err
	}
	r.OrdersBefore, err = readOrders()
	if err != nil || len(r.OrdersBefore.Orders) != 0 {
		return fmt.Errorf("рабочие заявки не подтверждены как пустые: %v", err)
	}
	for _, row := range history {
		if row.Intent.Ticker != ticker {
			continue
		}
		if len(r.Observations) >= maxSubmissionLookups {
			return fmt.Errorf("превышен бюджет проверок поручений")
		}
		o, err := reader.LookupSubmission(ctx, *row.Intent.Request)
		if err != nil {
			return err
		}
		r.Observations = append(r.Observations, o)
	}
	r.OrdersAfter, err = readOrders()
	if err != nil {
		return err
	}
	r.After, err = broker.ReadAccountSnapshotContext(ctx, e.br)
	if err != nil {
		return err
	}
	r.CompletedAt = time.Now().UTC()
	if err := validateQuantityReconciliation(r, ticker, r.CompletedAt); err != nil {
		return err
	}
	for name, expected := range map[string][]byte{".submissions.jsonl": submissions, ".fills.jsonl": fills} {
		actual, err := readEngineCheckpoint(e.statePath + name)
		if err != nil || !bytes.Equal(actual, expected) {
			return fmt.Errorf("исходный журнал изменился во время сверки")
		}
	}
	e.mu.Lock()
	if err := ctx.Err(); err != nil {
		e.mu.Unlock()
		return err
	}
	j = e.ensureAccountingOriginalLocked()
	current, err := e.accountingSafetyCheckpointLocked()
	if err != nil || j.failed || adaptiveSourceHash(j.raw) != prefix || !reflect.DeepEqual(current, state) ||
		e.ledger[ticker] == nil || e.ledger[ticker].qty != quantity || e.ledger[ticker].avg != average ||
		e.ledger[ticker].opened != opened || !e.ledger[ticker].entryTime.Equal(entryTime) {
		e.mu.Unlock()
		return fmt.Errorf("состояние изменилось во время сверки")
	}
	err = e.appendOriginalAccountingLocked(accountingHold{Ticker: ticker, Reason: e.accountingIssues[ticker], At: time.Now().UTC(), Resolution: &r})
	if err != nil {
		e.latchAccountingSourceUnknownLocked()
		e.mu.Unlock()
		return err
	}
	delete(e.uncertainTickers, ticker)
	e.positionChangedLocked(ticker, quantity, quantity)
	e.mu.Unlock()
	if err := e.saveStateSerial(); err != nil {
		e.mu.Lock()
		e.uncertainExecutionLocked(ticker, "quantity-reconciliation-checkpoint")
		e.mu.Unlock()
		return err
	}
	return nil
}

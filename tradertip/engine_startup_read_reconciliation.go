package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"tradertip/internal/broker"
	"tradertip/internal/trades"
)

type startupReadResolution struct {
	IncidentDigest string                        `json:"incidentDigest"`
	Evidence       adaptiveAttributionResolution `json:"evidence"`
}

const sandboxWorkingReadFailureCode = "70001"
const sandboxWorkingReadHold = "uncertain broker submission working-order reconciliation: rpc error: code = Internal desc = " +
	sandboxWorkingReadFailureCode + "; reconcile orders and positions"

func sandboxWorkingReadUnavailable(b broker.Broker, err error) bool {
	return executionEnvironment(b) == "SANDBOX" && status.Code(err) == codes.Internal &&
		status.Convert(err).Message() == sandboxWorkingReadFailureCode
}

// This spelling comes from the old SyncWorking failure handler. Match the
// read operation and the DNS failure before any response could be received.
func legacyStartupDNSHold(reason string) bool {
	host, _, _ := strings.Cut(broker.EndpointSandbox, ":")
	prefix := `uncertain broker submission working-order reconciliation: rpc error: code = Unavailable desc = connection error: desc = "transport: Error while dialing: dial tcp: lookup ` + host + ": "
	for _, failure := range []string{"i/o timeout", "no such host"} {
		if reason == prefix+failure+`"; reconcile orders and positions` {
			return true
		}
	}
	return false
}

func startupReadHoldReason(reason string) bool {
	return reason == sandboxWorkingReadHold || legacyStartupDNSHold(reason)
}

func startupReadIncident(j *accountingOriginalJournal, raw []byte) (accountingHold, bool) {
	var row accountingHold
	complete := bytes.TrimSuffix(raw, []byte{'\n'})
	line := complete[bytes.LastIndexByte(complete, '\n')+1:]
	if json.Unmarshal(line, &row) != nil || row.Version != 1 || row.Ticker != "*" || !row.Uncertain ||
		row.Cause != row.Reason || !startupReadHoldReason(row.Cause) {
		return row, false
	}
	if row.Reason != sandboxWorkingReadHold {
		return row, j.state.StartupReadResolution == 0
	}
	// Reconciling a read failure must never clear a different incident that
	// reused the account-wide latched reason between two failed reads.
	previous := max(j.state.AdaptiveResolution, j.state.StartupReadResolution)
	lines := bytes.Split(complete, []byte{'\n'})
	if previous == 0 || previous >= len(lines) {
		return row, false
	}
	for _, line := range lines[previous:] {
		var incident accountingHold
		if json.Unmarshal(line, &incident) != nil || incident.Version != 1 || incident.Ticker != "*" ||
			!incident.Uncertain || incident.Reason != sandboxWorkingReadHold || incident.Cause != sandboxWorkingReadHold {
			return row, false
		}
	}
	return row, true
}

func startupReadMatchesPrefix(j *accountingOriginalJournal, prefix []byte, row accountingHold) bool {
	incident, ok := startupReadIncident(j, prefix)
	baseline, resolution := j.adaptiveResolution, row.StartupReadResolution
	if !ok || baseline == nil || resolution == nil || incident.Digest != resolution.IncidentDigest || row.Reason != incident.Reason {
		return false
	}
	fresh := resolution.Evidence
	return !incident.At.Before(baseline.CompletedAt) && !fresh.StartedAt.Before(incident.At) &&
		fresh.Account == baseline.Account && fresh.Submissions == baseline.Submissions && fresh.Fills == baseline.Fills &&
		trades.SameLearningRecord(fresh.Original, baseline.Original) && sameFillAmount(fresh.After.Cash, baseline.After.Cash)
}

func startupReadResolutionSupersedesCheckpoint(j *accountingOriginalJournal, st *engineStateJSON) bool {
	return j != nil && j.startupReadResolution != nil && j.state.StartupReadResolution > 0 &&
		quantityCheckpointSource(j, st) && st.AccountingOrigin.Source.Records == j.state.StartupReadResolution-1 &&
		len(st.AccountingSafety.Issues) == 1 && len(st.AccountingSafety.Uncertain) == 1 &&
		st.AccountingSafety.Uncertain["*"] && startupReadHoldReason(st.AccountingSafety.Issues["*"])
}

func (e *Engine) verifyRestoredStartupReadSourcesLocked() {
	j := e.accountingOriginal
	if j != nil && j.startupReadResolution != nil && e.checkAdaptiveRepairSources(j.startupReadResolution.Evidence) != nil {
		j.failed = true
		e.latchAccountingSourceUnknownLocked()
	}
}

// Legacy read holds require a flat Sandbox account whose verified balance,
// original journals and fresh addressed broker observations still agree.
func (e *Engine) ReconcileStartupRead(parent context.Context, account string) error {
	if parent == nil || !e.adaptiveRepairAccountMatches(account) {
		return fmt.Errorf("укажите выбранный счёт Sandbox")
	}
	if !e.cycleMu.TryLock() {
		return errSubmissionInspectionBusy
	}
	defer e.cycleMu.Unlock()
	if !e.orderMu.TryLock() {
		return errSubmissionInspectionBusy
	}
	defer e.orderMu.Unlock()
	_, err := e.reconcileStartupReadSerial(parent, account)
	return err
}

// Caller holds orderMu throughout the reconciliation.
func (e *Engine) reconcileStartupReadSerial(parent context.Context, account string) (broker.AccountSnapshot, error) {
	empty := broker.AccountSnapshot{}
	if !e.adaptiveRepairAccountMatches(account) {
		return empty, fmt.Errorf("укажите выбранный счёт Sandbox")
	}
	ctx, cancel := context.WithTimeout(parent, 12*time.Second)
	defer cancel()
	if !e.fillMu.TryLock() {
		return empty, errSubmissionInspectionBusy
	}
	defer e.fillMu.Unlock()
	checkpoint, err := LoadEngineState(e.statePath)
	if err != nil {
		return empty, err
	}

	e.mu.Lock()
	j := e.ensureAccountingOriginalLocked()
	incident, eligible := startupReadIncident(j, j.raw)
	baseline := j.adaptiveResolution
	prefix := adaptiveSourceHash(j.raw)
	eligible = eligible && baseline != nil && baseline.Account == account && e.startupReadStateMatchesLocked(incident) &&
		quantityCheckpointSource(j, checkpoint) && checkpoint.AccountingOrigin.Source.PrefixSHA256 == prefix
	e.mu.Unlock()
	if !eligible {
		return empty, fmt.Errorf("не найдена изолированная запись сбоя чтения с подтверждённой исходной сверкой")
	}

	fresh, err := e.readAdaptiveAttributionEvidence(ctx, account, baseline.Original)
	if err != nil {
		return empty, err
	}
	if err := fresh.verify(ctx); err != nil {
		return empty, err
	}
	if err := e.checkAdaptiveRepairSources(fresh); err != nil {
		return empty, err
	}
	resolution := &startupReadResolution{IncidentDigest: incident.Digest, Evidence: fresh}
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	row := accountingHold{Ticker: "*", Reason: incident.Reason, At: time.Now().UTC(), StartupReadResolution: resolution}
	if !e.startupReadStateMatchesLocked(incident) || adaptiveSourceHash(j.raw) != prefix || j != e.accountingOriginal ||
		e.fillCheckpoint.cursor.SHA256 != adaptiveSourceHash([]byte(fresh.Fills)) || !startupReadMatchesPrefix(j, j.raw, row) {
		return empty, fmt.Errorf("остаток, журналы или причина блокировки отличаются от подтверждённой сверки")
	}
	if err := e.appendOriginalAccountingLocked(row); err != nil {
		e.latchAccountingSourceUnknownLocked()
		return empty, err
	}
	delete(e.accountingIssues, "*")
	delete(e.uncertainTickers, "*")
	return fresh.After, e.saveStateLocked(false, nil)
}

func (e *Engine) startupReadStateMatchesLocked(incident accountingHold) bool {
	if e.workingSyncPending || len(e.pending) != 0 || len(e.closedOutbox) != 0 ||
		len(e.accountingIssues) != 1 || len(e.uncertainTickers) != 1 || !e.uncertainTickers["*"] ||
		e.accountingIssues["*"] != incident.Reason || e.ensureFillCheckpointLocked() != nil {
		return false
	}
	for _, recovery := range e.submissionRecovery {
		if recovery.Pending != nil {
			return false
		}
	}
	for _, position := range e.ledger {
		if position == nil || position.qty != 0 {
			return false
		}
	}
	return true
}

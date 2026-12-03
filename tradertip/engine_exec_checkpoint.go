package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"tradertip/internal/durablefile"
	"tradertip/internal/executionprofile"
	"tradertip/internal/researchstore"
	"tradertip/internal/strategy"
)

const (
	confirmationRestartExpired              = "confirmation_restart_expired"
	confirmationRestartConfigurationChanged = "confirmation_restart_configuration_changed"
	confirmationHandoffMaxBytes             = 128 << 10
)

type confirmationHandoffScope struct {
	Account, Code, Configuration, Pipeline, Selection string
}

type confirmationHandoffRow struct {
	Ticker, Kind, Strategy, PolicyID          string
	Since, LastBar, PhaseUntil, EntryDeadline time.Time
	Step                                      time.Duration
	Streak                                    int
}

type confirmationHandoffState struct {
	Version int
	Scope   confirmationHandoffScope
	At      time.Time
	Rows    []confirmationHandoffRow
}

type confirmationHandoffFile struct {
	State  confirmationHandoffState
	SHA256 string
}

// Only the audited native Sandbox pipeline supplies a stable code identity and
// confirmed candle clocks across launches. This handoff never stores an order.
func (e *Engine) confirmationHandoff(src CandleSource, indicators any, stocks []Stock, interval, days int, buy, sell float64) (string, confirmationHandoffScope) {
	if e.statePath == "" || executionEnvironment(e.br) != "SANDBOX" {
		return "", confirmationHandoffScope{}
	}
	account := submissionAccountSHA256(e.br)
	if account == "" {
		return "", confirmationHandoffScope{}
	}
	path := e.statePath + ".entry-confirmations.json"
	scope := confirmationHandoffScope{Account: account}
	if _, ok := src.(*sandboxTradingCandles); !ok || !e.execLayerEnabled() {
		return path, scope
	}
	audit := e.decisionAudit.activeSegment()
	set, ok := indicators.(*strategy.Set)
	if audit == nil || audit.journal == nil || !decisionValidHash(audit.journal.codeID) || !ok {
		return path, scope
	}
	cfg, err := e.captureConfiguration()
	if err != nil {
		return path, scope
	}
	definition, err := set.SnapshotDefinition()
	if err != nil {
		return path, scope
	}
	pipeline, err := json.Marshal(struct {
		Pipeline   executionprofile.Pipeline
		Strategies json.RawMessage
	}{portfolioPipeline(stocks, interval, days, buy, sell), definition.Artifact()})
	if err != nil {
		return path, scope
	}
	return path, confirmationHandoffScope{
		Account: account, Code: audit.journal.codeID, Configuration: cfg.id,
		Pipeline: researchstore.Hash(pipeline), Selection: e.portfolioSelectionID(),
	}
}

func (r confirmationHandoffRow) validAt(at time.Time) bool {
	return behaviorTickerPattern.MatchString(r.Ticker) && r.Ticker != "*" &&
		(r.Kind == "enterLong" || r.Kind == "enterShort") && strings.TrimSpace(r.Strategy) != "" &&
		(r.PolicyID == "" || decisionValidHash(r.PolicyID)) &&
		(r.Step == time.Minute || r.Step == sandboxConfirmationInterval) && r.Streak > 0 && r.Streak <= 24*60 &&
		!r.Since.IsZero() && !r.Since.After(at) && decisionAuditDate(r.Since) == decisionAuditDate(r.LastBar) &&
		!r.LastBar.IsZero() && r.LastBar.Equal(r.LastBar.Truncate(r.Step)) && !r.LastBar.Add(r.Step).After(at) &&
		!r.Since.Before(r.LastBar.Add(time.Duration(2-r.Streak)*r.Step)) &&
		r.EntryDeadline.After(r.LastBar.Add(r.Step)) && !r.EntryDeadline.After(r.PhaseUntil)
}

func confirmationHandoffDigest(state confirmationHandoffState) string {
	raw, err := json.Marshal(state)
	if err != nil {
		return ""
	}
	return researchstore.Hash(raw)
}

func (e *Engine) saveConfirmationHandoff(path string, scope confirmationHandoffScope, at time.Time) {
	if path == "" || scope.Configuration == "" {
		return
	}
	state := confirmationHandoffState{Version: 1, Scope: scope, At: at.UTC()}
	e.obsMu.RLock()
	for key, c := range e.obs {
		ticker, kind := splitObsKey(key)
		row := confirmationHandoffRow{Ticker: ticker, Kind: kind, Strategy: c.strategy, PolicyID: c.policyID,
			Since: c.since.UTC(), LastBar: c.lastBar.UTC(), PhaseUntil: c.phaseUntil.UTC(), EntryDeadline: c.entryDeadline.UTC(), Step: c.step, Streak: c.streak}
		if c.restartRefusal == "" && row.validAt(at) && at.Before(row.EntryDeadline) && !at.After(sandboxNextConfirmationDeadline(row.LastBar, row.Step)) {
			state.Rows = append(state.Rows, row)
		}
	}
	e.obsMu.RUnlock()
	if len(state.Rows) == 0 {
		return
	}
	sort.Slice(state.Rows, func(i, j int) bool {
		a, b := state.Rows[i], state.Rows[j]
		return a.Ticker < b.Ticker || a.Ticker == b.Ticker && a.Kind < b.Kind
	})
	raw, err := json.Marshal(confirmationHandoffFile{State: state, SHA256: confirmationHandoffDigest(state)})
	if err != nil || len(raw) > confirmationHandoffMaxBytes || durablefile.Write(path, raw, 0600) != nil {
		log.Print("[engine] не удалось сохранить подтверждения перед остановкой")
	}
}

// Retire the handoff before admitting any row. An interrupted next launch
// cannot consume the same confirmations again.
func (e *Engine) restoreConfirmationHandoff(path string, scope confirmationHandoffScope, at time.Time) {
	if path == "" {
		return
	}
	raw, err := researchstore.ReadFile(path, confirmationHandoffMaxBytes)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if os.Remove(path) != nil || durablefile.SyncDir(filepath.Dir(path)) != nil {
		log.Print("[engine] не удалось завершить передачу подтверждений между запусками")
		return
	}
	if scope.Configuration == "" {
		return
	}
	var file confirmationHandoffFile
	if err != nil || json.Unmarshal(raw, &file) != nil || !decisionValidHash(file.SHA256) || confirmationHandoffDigest(file.State) != file.SHA256 {
		log.Print("[engine] контрольная сумма подтверждений входа не совпала")
		return
	}
	canonical, err := json.Marshal(file)
	state := file.State
	if err != nil || !bytes.Equal(canonical, raw) || state.Version != 1 || state.Scope.Account != scope.Account || state.At.IsZero() ||
		state.At.After(at) || decisionAuditDate(state.At) != decisionAuditDate(at) {
		return
	}
	restored := make(map[string]*obsCandidate, len(state.Rows))
	for _, row := range state.Rows {
		key := row.Ticker + "|" + row.Kind
		if restored[key] != nil || !row.validAt(state.At) {
			return
		}
		c := &obsCandidate{streak: row.Streak, strategy: row.Strategy, since: row.Since, lastBar: row.LastBar, phaseUntil: row.PhaseUntil,
			entryDeadline: row.EntryDeadline, step: row.Step, policyID: row.PolicyID, resumed: true, needsNewBar: true}
		if state.Scope != scope {
			c.restartRefusal = confirmationRestartConfigurationChanged
		}
		restored[key] = c
	}
	e.obsMu.Lock()
	defer e.obsMu.Unlock()
	if len(e.obs) == 0 {
		e.obs = restored
	}
}

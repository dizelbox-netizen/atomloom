package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"time"

	"tradertip/internal/durablefile"
	"tradertip/internal/researchstore"
)

const cycleDecisionCheckpointMaxBytes = 2 << 20
const cycleDecisionCheckpointSchema = "last-completed-cycle-v1"

type savedCycleDecision struct {
	Schema        string               `json:"schema"`
	AccountSHA256 string               `json:"accountSHA256"`
	Environment   string               `json:"environment"`
	Report        *cycleDecisionReport `json:"report"`
}

type cycleDecisionFile struct {
	Data   savedCycleDecision `json:"data"`
	SHA256 string             `json:"sha256"`
}

func (e *Engine) cycleDecisionCheckpoint() (string, savedCycleDecision) {
	if e.statePath == "" {
		return "", savedCycleDecision{}
	}
	env := executionEnvironment(e.br)
	if env != "SANDBOX" && env != "LIVE" {
		return "", savedCycleDecision{}
	}
	account := submissionAccountSHA256(e.br)
	if account == "" {
		return "", savedCycleDecision{}
	}
	return filepath.Clean(e.statePath + ".last-cycle.json"), savedCycleDecision{
		Schema: cycleDecisionCheckpointSchema, AccountSHA256: account, Environment: env,
	}
}

func (s savedCycleDecision) encode() ([]byte, error) {
	payload, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	return json.Marshal(cycleDecisionFile{Data: s, SHA256: researchstore.Hash(payload)})
}

func validSavedCycleDecision(report *cycleDecisionReport, now time.Time) bool {
	if report == nil || report.Restored || report.At.IsZero() || report.CompletedAt.Before(report.At) ||
		report.CompletedAt.After(now) || report.Observation == nil || report.Symbols == nil {
		return false
	}
	observation := report.Observation
	if observation.State != "completed" || observation.StartedAt.IsZero() ||
		observation.StartedAt.After(report.CompletedAt) || !observation.FinishedAt.Equal(report.CompletedAt) {
		return false
	}
	previous := ""
	for _, row := range report.Symbols {
		if row.Ticker <= previous || row.Ticker == "*" || restrictionScope(row.Ticker) != row.Ticker {
			return false
		}
		previous = row.Ticker
	}
	return true
}

// The cycle lock serializes the publisher with the next cycle and startup.
// This artifact is display history, separate from the financial checkpoint.
func (e *Engine) saveCycleDecision(report *cycleDecisionReport) {
	path, file := e.cycleDecisionCheckpoint()
	if path == "" || !validSavedCycleDecision(report, time.Now()) {
		return
	}
	file.Report = report
	raw, err := file.encode()
	if err != nil || len(raw) > cycleDecisionCheckpointMaxBytes {
		log.Print("[engine] снимок завершённого цикла не удалось подготовить")
		return
	}
	if err := durablefile.Write(path, raw, 0600); err != nil {
		log.Print("[engine] снимок завершённого цикла не удалось сохранить")
	}
}

func (e *Engine) restoreCycleDecision(now time.Time) {
	path, scope := e.cycleDecisionCheckpoint()
	if path == "" {
		return
	}
	raw, err := researchstore.ReadFile(path, cycleDecisionCheckpointMaxBytes)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	var file cycleDecisionFile
	if err != nil || json.Unmarshal(raw, &file) != nil || file.Data.Schema != scope.Schema ||
		file.Data.AccountSHA256 != scope.AccountSHA256 || file.Data.Environment != scope.Environment ||
		!validSavedCycleDecision(file.Data.Report, now) {
		log.Print("[engine] снимок завершённого цикла не подтверждён")
		return
	}
	canonical, err := file.Data.encode()
	if err != nil || !bytes.Equal(canonical, raw) {
		log.Print("[engine] контрольная сумма завершённого цикла не подтверждена")
		return
	}
	report := file.Data.Report
	report.Restored = true
	e.mu.Lock()
	if e.lastCycleDecisions == nil {
		e.lastCycleDecisions = report
	}
	e.mu.Unlock()
}

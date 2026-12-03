package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"time"

	"tradertip/internal/filljournal"
	"tradertip/internal/proactive"
	"tradertip/internal/researchstore"
	"tradertip/internal/trades"
)

func validProactiveMCID(id string) bool { return filljournal.ValidProactiveMCID(id) }

type proactiveMCSettings struct {
	Simulations int
	Threshold   float64
	Scale       bool
}

// This is a declaration of the exact candidate, not a broker permission. The
// independent position, capital, session, profile and freshness gates still run.
type proactiveMCCandidate struct {
	Ticker                                                string
	Buy, Short, Cover                                     bool
	Shares                                                int
	Price, StopDistance, Multiplier                       float64
	Branch, ExitID, DecisionID, PolicyID, PolicyContextID string
}

type proactiveMCBinding struct {
	Version      int                  `json:"version"`
	RuntimeScope string               `json:"runtimeScope"`
	ID           string               `json:"id"`
	ReportID     string               `json:"reportId"`
	DataID       string               `json:"dataId"`
	ObservedAt   time.Time            `json:"observedAt"`
	Settings     proactiveMCSettings  `json:"settings"`
	Candidate    proactiveMCCandidate `json:"candidate"`
}

type proactiveMCAdmission struct {
	Binding   proactiveMCBinding
	RequestID string // runtime-only, one durable request per candidate
}

func mcCandidate(a Action) proactiveMCCandidate {
	exit := ""
	if a.ProactExit != nil {
		exit = a.ProactExit.ID
	}
	return proactiveMCCandidate{a.Ticker, a.IsBuy, a.Short, a.Cover, a.Shares, a.Price, a.StopDist, a.ProactMul, a.ProactBranch, exit, entryDecisionID(a.EntryDecision), a.PolicyID, a.PolicyContextID}
}

func mcDigest(value any) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:]), nil
}

// Caller holds mu. No capability is restored from a checkpoint or an audit ID.
func (e *Engine) proactiveMCSettingsLocked() (proactiveMCSettings, bool) {
	if e.cfg.Proactive == nil || e.cfg.ProactiveCfg == nil || e.cfg.ProactiveCfg.MCSim == 0 {
		return proactiveMCSettings{}, false
	}
	c := e.cfg.ProactiveCfg
	return proactiveMCSettings{c.MCSim, c.MCMaxPStop, c.MCScale}, true
}

func compactMCReport(report proactive.MCGate) proactive.MCGate {
	report.Input.Bars = nil
	report.Input.Increments = nil
	return report
}

// Register only after final sizing, price lift and cash capping. Recompute once
// before caching; the final native guard uses bounded immutable comparisons,
// never a slow simulation/network request or an updated receipt clock.
func (e *Engine) bindProactiveMC(a Action, report proactive.MCGate, at time.Time) (string, error) {
	if e.statePath == "" || at.IsZero() || a.Shares <= 0 || a.Price <= 0 || a.StopDist <= 0 || a.ProactMul <= 0 || a.Cover || a.Protect {
		return "", fmt.Errorf("MC candidate or durable audit unavailable")
	}
	if err := e.validateProactiveExitAction(a, at); err != nil {
		return "", err
	}
	e.mu.Lock()
	settings, on := e.proactiveMCSettingsLocked()
	scope := fmt.Sprintf("%s:%d", e.positionSigner.prefix, e.positionEpoch)
	e.mu.Unlock()
	if !on || report.Status != "EVALUATED" || report.Reason != "" || !report.Result.Available || report.Price != a.Price || report.Long != a.IsBuy || report.Input.Observation.Ticker != a.Ticker {
		return "", fmt.Errorf("MC evaluation does not match candidate")
	}
	cfg := proactive.Cfg{MCSim: settings.Simulations, MCMaxPStop: settings.Threshold, MCScale: settings.Scale}
	stop, take := proactive.MCBarrierFractions(a.Price, a.ProactExit.Branch(), a.StopDist)
	replayed := proactive.EvaluateMC(cfg, report.Input, a.Price, stop, take, a.IsBuy, report.BaseSeed)
	if !reflect.DeepEqual(replayed, report) {
		return "", fmt.Errorf("MC evaluation differs from independently recomputed candidate input")
	}
	observed := report.Input.Observation.ObservedAt
	d := a.EntryDecision
	if d == nil || d.Validate() != nil || d.Market == nil || !d.Market.ObservedAt.Equal(observed) || d.Market.IntervalMinutes != report.Input.Observation.IntervalMinutes {
		return "", fmt.Errorf("MC observation differs from original entry market receipt")
	}
	if observed.IsZero() || report.Input.Observation.AsOf.After(at) || at.Before(observed) || at.Sub(observed) > trades.EntrySignalTTL {
		return "", fmt.Errorf("MC observation expired before binding")
	}
	raw, err := report.Input.DataArtifact()
	if err != nil {
		return "", err
	}
	stored, err := researchstore.ReadFile(filepath.Join(e.statePath+".mc-data", report.Input.DataID+".json"), 1<<20)
	if err != nil || !bytes.Equal(stored, raw) {
		return "", fmt.Errorf("MC closed data audit unavailable or changed")
	}
	compact := compactMCReport(report)
	reportID, err := mcDigest(compact)
	if err != nil {
		return "", err
	}
	binding := proactiveMCBinding{Version: 1, RuntimeScope: scope, ReportID: reportID, DataID: report.Input.DataID, ObservedAt: observed, Settings: settings, Candidate: mcCandidate(a)}
	id, err := mcDigest(binding)
	if err != nil {
		return "", err
	}
	binding.ID = id
	e.mu.Lock()
	defer e.mu.Unlock()
	current, active := e.proactiveMCSettingsLocked()
	if !active || current != settings || scope != fmt.Sprintf("%s:%d", e.positionSigner.prefix, e.positionEpoch) {
		return "", fmt.Errorf("MC settings changed during evaluation")
	}
	for key, v := range e.proactiveMCAdmissions {
		if at.Sub(v.Binding.ObservedAt) > trades.EntrySignalTTL {
			delete(e.proactiveMCAdmissions, key)
		}
	}
	if existing, ok := e.proactiveMCAdmissions[id]; ok {
		if existing.RequestID != "" {
			return "", fmt.Errorf("MC candidate already used")
		}
		return id, nil
	}
	if len(e.proactiveMCAdmissions) >= 256 {
		return "", fmt.Errorf("MC candidate cache budget exhausted")
	}
	path := e.statePath + ".mc-candidates.jsonl"
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() || info.Size() >= 64<<20 {
			return "", fmt.Errorf("MC binding journal budget exhausted or invalid")
		}
	} else if !os.IsNotExist(err) {
		return "", err
	}
	if err := appendAccountingJSON(path, struct {
		Schema  string             `json:"schema"`
		Binding proactiveMCBinding `json:"binding"`
		Report  proactive.MCGate   `json:"report"`
	}{"mc-entry-binding-v1", binding, compact}); err != nil {
		return "", err
	}
	if e.proactiveMCAdmissions == nil {
		e.proactiveMCAdmissions = map[string]proactiveMCAdmission{}
	}
	e.proactiveMCAdmissions[id] = proactiveMCAdmission{Binding: binding}
	return id, nil
}

func (e *Engine) checkProactiveMCEntryLocked(a Action, at time.Time) error {
	settings, on := e.proactiveMCSettingsLocked()
	if !on && a.ProactMCID == "" {
		return nil
	}
	admission, ok := e.proactiveMCAdmissions[a.ProactMCID]
	if !on || !ok || admission.Binding.Settings != settings || proactive.MCSettingsIssue(proactive.Cfg{MCSim: settings.Simulations, MCMaxPStop: settings.Threshold, MCScale: settings.Scale}) != "" {
		return fmt.Errorf("вход запрещён: оценка MC отсутствует или изменилась; дождитесь нового сигнала")
	}
	b := admission.Binding
	if b.Candidate != mcCandidate(a) || at.Before(b.ObservedAt) || at.Sub(b.ObservedAt) > trades.EntrySignalTTL {
		return fmt.Errorf("вход запрещён: параметры заявки изменились или данные MC устарели; дождитесь нового сигнала")
	}
	if admission.RequestID != a.proactMCRequestID {
		return fmt.Errorf("вход запрещён: оценка MC уже закреплена за другой заявкой")
	}
	return nil
}

func (e *Engine) checkProactiveMCEntry(a Action, at time.Time) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.checkProactiveMCEntryLocked(a, at)
}

// Reserve before writing the intent. Failure never refunds a candidate for
// another request. The current local request can still repeat its own guards.
func (e *Engine) claimProactiveMC(a Action, requestID string, at time.Time) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	held := 0
	if lp := e.ledger[a.Ticker]; lp != nil {
		held = lp.qty
	}
	if !manualEntry(a, held) {
		return nil
	}
	if err := e.checkProactiveMCEntryLocked(a, at); err != nil {
		return err
	}
	if a.ProactMCID == "" {
		return nil
	}
	if requestID == "" {
		return fmt.Errorf("MC entry requires a durable request identity")
	}
	v := e.proactiveMCAdmissions[a.ProactMCID]
	v.RequestID = requestID
	e.proactiveMCAdmissions[a.ProactMCID] = v
	return nil
}

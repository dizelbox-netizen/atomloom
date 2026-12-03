package main

import (
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"sort"
	"strings"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/risk"
)

type localExecutionRestriction struct {
	Scope string `json:"scope"`
	Code  string `json:"code"`
}

type localExecutionWindow struct {
	NoEntryFirstMin  int                  `json:"noEntryFirstMin"`
	LastEntryMinute  int                  `json:"lastEntryMinute"`
	Open             bool                 `json:"open"`
	Opening          string               `json:"opening,omitempty"`
	EffectiveCutoff  string               `json:"effectiveCutoff,omitempty"`
	ConfiguredReason string               `json:"configuredReason,omitempty"`
	ScheduleReason   string               `json:"scheduleReason,omitempty"`
	ContinuousPhase  *localExecutionPhase `json:"continuousPhase,omitempty"`
}

type localExecutionPhase struct {
	From       time.Time `json:"from"`
	Until      time.Time `json:"until"`
	ValidUntil time.Time `json:"validUntil"`
}

type executionStatusView struct {
	Schema                string                      `json:"schema"`
	At                    time.Time                   `json:"at"`
	ReadOnly              bool                        `json:"readOnly"`
	ExecutionAuthorized   bool                        `json:"executionAuthorized"`
	Environment           string                      `json:"environment"`
	EngineAvailable       bool                        `json:"engineAvailable"`
	Manual                bool                        `json:"manual"`
	Ticker                string                      `json:"ticker,omitempty"`
	Status                string                      `json:"status"`
	Restrictions          []localExecutionRestriction `json:"restrictions"`
	TotalRestrictions     int                         `json:"totalRestrictions"`
	Truncated             bool                        `json:"truncated"`
	EntryWindow           *localExecutionWindow       `json:"entryWindow,omitempty"`
	EntryProfile          string                      `json:"entryProfile,omitempty"`
	BehaviorProfileHeld   int                         `json:"behaviorProfileHeld,omitempty"`
	ProactiveBudgetReason string                      `json:"proactiveBudgetReason,omitempty"`
	SourceSHA256          string                      `json:"sourceSHA256,omitempty"`
}

func executionEnvironment(b broker.Broker) string {
	if b == nil || reflect.ValueOf(b).Kind() == reflect.Pointer && reflect.ValueOf(b).IsNil() {
		return "DISCONNECTED"
	}
	if source, ok := b.(interface{ Live() bool }); ok {
		if source.Live() {
			return "LIVE"
		}
		return "SANDBOX"
	}
	return "UNVERIFIED"
}

func restrictionScope(scope string) string {
	if scope == "*" {
		return scope
	}
	if len(scope) < 1 || len(scope) > 32 {
		return "UNKNOWN"
	}
	for _, c := range scope {
		if (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '.' && c != '_' && c != '-' {
			return "UNKNOWN"
		}
	}
	return scope
}

func accountingRestrictionCode(reason string) string {
	switch {
	case reason == closedTradePublicationPendingReason:
		return "CLOSED_TRADE_PUBLICATION_PENDING"
	case strings.Contains(reason, "adaptive financial admission"):
		return "ADAPTIVE_REVIEW_REQUIRED"
	case strings.Contains(reason, "imported holding"):
		return "ENTRY_HISTORY_UNVERIFIED"
	case reason == submissionRecoveryReason || strings.Contains(reason, "uncertain broker submission"):
		return "ORDER_HISTORY_RECONCILIATION"
	default:
		return "ACCOUNTING_RECONCILIATION"
	}
}

// A snapshot of local restrictions, without refreshing broker balances or prices.
func (d *dashboard) executionStatus() executionStatusView {
	return d.executionStatusAt(time.Now())
}

func (d *dashboard) executionStatusAt(now time.Time) executionStatusView {
	return d.executionStatusFor(now, "")
}

func (e *Engine) entryRiskForDisplay(now time.Time, venue sessionClockDecision) (risk.EntryRestriction, string, risk.State) {
	if e.rk == nil {
		return "", "", risk.State{}
	}
	result, restriction, state := e.rk.CheckEntry(now, venue.ReviewedOpen != nil)
	if restriction == risk.EntryMarketClosed && !venue.EntryAllowed {
		// Present the venue's closure reason when both clocks reject the entry.
		return "", "", state
	}
	return restriction, strings.TrimPrefix(result.Reason, "робот остановлен: "), state
}

func (d *dashboard) executionStatusFor(now time.Time, ticker string) executionStatusView {
	v := executionStatusView{Schema: "local-execution-status-v1", At: now.UTC(), ReadOnly: true,
		Environment: executionEnvironment(d.br), Ticker: ticker, Status: "UNAVAILABLE", Restrictions: []localExecutionRestriction{}}
	if d.eng == nil {
		return v
	}
	e := d.eng
	add := func(scope, code string) {
		if ticker == "" || scope == "*" || scope == ticker {
			v.Restrictions = append(v.Restrictions, localExecutionRestriction{restrictionScope(scope), code})
		}
	}
	e.mu.Lock()
	v.EngineAvailable, v.Manual = true, e.manual
	if audit := e.decisionAudit; audit != nil && audit.journal != nil && decisionValidHash(audit.journal.codeID) {
		v.SourceSHA256 = audit.journal.codeID
	}
	window := EngineConfig{NoEntryFirstMin: e.cfg.NoEntryFirstMin, LastEntryMinute: e.cfg.LastEntryMinute}
	schedule, session := e.sessionSchedule, e.iday
	if e.cfg.Cooldown < 0 {
		add("*", "ENTRY_COOLDOWN_INVALID")
	} else if e.cfg.Cooldown > 0 {
		for ticker, at := range e.lastTrade {
			if configuredEntryCooldownReason(e.cfg.Cooldown, at, true, v.At) != "" {
				code := "ENTRY_COOLDOWN_ACTIVE"
				if at.IsZero() {
					code = "ENTRY_COOLDOWN_UNKNOWN"
				}
				add(ticker, code)
			}
		}
	}
	issues, uncertainOrders := e.accountingOrderViewLocked()
	if e.workingSyncPending {
		add("*", "WORKING_ORDER_SYNC_PENDING")
	}
	for scope, reason := range issues {
		add(scope, accountingRestrictionCode(reason))
	}
	for scope, uncertain := range uncertainOrders {
		if uncertain {
			add(scope, "ORDER_OUTCOME_UNCERTAIN")
		}
	}
	if e.entryQuotaHoldLocked(v.At) {
		add("*", "ENTRY_QUOTA_HISTORY_UNKNOWN")
	} else if e.cfg.MaxEntriesDay > 0 && e.entryCountDay == v.At.In(risk.MSK).Format(time.DateOnly) && e.entryCount >= e.cfg.MaxEntriesDay {
		add("*", "ENTRY_QUOTA_EXHAUSTED")
	}
	if code := e.dailyLossRestrictionLocked(v.At); code != "" {
		add("*", code)
	}
	if e.fillCheckpoint.blocked {
		add("*", "FILL_JOURNAL_BLOCKED")
	}
	e.mu.Unlock()
	profile, profileHold, behaviorHeld := entryProfileObservation(e, v.At)
	v.EntryProfile = profile
	if profileHold != "" {
		add("*", profileHold)
	}
	for _, held := range behaviorHeld {
		if ticker == "" || ticker == held {
			add(held, "INDEPENDENT_BEHAVIOR_PROFILE_REQUIRED")
			v.BehaviorProfileHeld++
		}
	}
	v.ProactiveBudgetReason = currentProactiveBudgetReason(e, v.At)
	if v.ProactiveBudgetReason != "" {
		add("*", "PROACTIVE_BUDGET_BLOCKED")
	}
	venue := schedule.decision(session, ticker, v.At)
	if code, _, _ := e.entryRiskForDisplay(v.At, venue); code != "" {
		add("*", string(code))
	}
	windowReason := venue.configuredWindowReason(window, v.At)
	if schedule != nil && !venue.EntryAllowed && venue.displayEntryWindowReason(window, v.At) != windowReason {
		windowReason = ""
	}
	v.EntryWindow = &localExecutionWindow{NoEntryFirstMin: window.NoEntryFirstMin, LastEntryMinute: window.LastEntryMinute, Open: windowReason == "", ConfiguredReason: windowReason}
	if venue.ReviewedOpen != nil {
		v.EntryWindow.Opening = venue.ReviewedOpen.In(risk.MSK).Format("15:04")
	}
	if deadline := venue.effectiveEntryDeadline(window, v.At); !deadline.IsZero() {
		v.EntryWindow.EffectiveCutoff = deadline.In(risk.MSK).Format("15:04:05")
	}
	if !venue.continuousFrom.IsZero() {
		v.EntryWindow.ContinuousPhase = &localExecutionPhase{
			From: venue.continuousFrom.UTC(), Until: venue.PhaseUntil.UTC(), ValidUntil: venue.ValidUntil.UTC(),
		}
	}
	if !venue.EntryAllowed {
		v.EntryWindow.Open = false
		v.EntryWindow.ScheduleReason = venue.entryError().Error()
		if schedule == nil {
			add("*", "INTRADAY_WINDOW_CLOSED")
		} else {
			scope := ticker
			if scope == "" {
				scope = "*"
			}
			add(scope, "SESSION_SCHEDULE_CLOSED")
		}
	}
	if windowReason != "" {
		add("*", "ENTRY_WINDOW_CLOSED")
	}
	sort.Slice(v.Restrictions, func(i, j int) bool {
		if v.Restrictions[i].Scope == v.Restrictions[j].Scope {
			return v.Restrictions[i].Code < v.Restrictions[j].Code
		}
		return v.Restrictions[i].Scope < v.Restrictions[j].Scope
	})
	v.TotalRestrictions = len(v.Restrictions)
	v.Status = "PRECHECK_REQUIRED"
	if v.TotalRestrictions > 0 {
		v.Status = "BLOCKED"
	}
	if len(v.Restrictions) > 100 {
		v.Truncated = true
		v.Restrictions = v.Restrictions[:100]
	}
	return v
}

func (d *dashboard) apiExecutionStatusHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "GET required", http.StatusMethodNotAllowed)
		return
	}
	if r.Context().Err() != nil {
		http.Error(w, "observation cancelled", http.StatusRequestTimeout)
		return
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		http.Error(w, "Некорректные параметры запроса.", http.StatusBadRequest)
		return
	}
	ticker := ""
	if values, supplied := query["ticker"]; supplied {
		if len(values) != 1 || values[0] == "*" || restrictionScope(values[0]) != values[0] ||
			!slices.ContainsFunc(d.tradingStocks(), func(stock Stock) bool { return stock.Ticker == values[0] }) {
			http.Error(w, "Укажите один тикер из рабочего списка.", http.StatusBadRequest)
			return
		}
		ticker = values[0]
	}
	writeJSON(w, d.executionStatusFor(time.Now(), ticker))
}

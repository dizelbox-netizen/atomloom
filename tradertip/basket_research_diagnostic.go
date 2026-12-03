package main

import (
	"encoding/json"

	"tradertip/internal/backtest"
	"tradertip/internal/researchstore"
)

func diagnoseBasketResearch(ind interface{}, stocks []backtest.BasketStock, p backtest.BasketParams, horizon int) *backtest.DiagReport {
	r, _ := diagnoseFullBasketResearch(ind, stocks, p, horizon)
	return r
}
func diagnoseFullBasketResearch(ind interface{}, stocks []backtest.BasketStock, p backtest.BasketParams, horizon int) (*backtest.DiagReport, []backtest.DiagPoint) {
	if e := requireBasketResearchDeclaration(); e != nil {
		return &backtest.DiagReport{InputError: e.Error(), Warn: []string{e.Error()}}, nil
	}
	return diagnoseDeclaredBasketResearch(basketResearchSession.Snapshot(), basketResearchConfig.Snapshot(), ind, stocks, p, horizon)
}
func diagnoseDeclaredBasketResearch(store *researchstore.Store, raw []byte, ind interface{}, stocks []backtest.BasketStock, p backtest.BasketParams, horizon int) (report *backtest.DiagReport, points []backtest.DiagPoint) {
	rejected := func(reason string) *backtest.DiagReport {
		return &backtest.DiagReport{InputError: reason, Warn: []string{reason}, Scope: "signal_forward_change_diagnostic_not_portfolio_return"}
	}
	if store == nil {
		return rejected("recorded diagnostic session required"), nil
	}
	attempt, e := store.Begin("BASKET_DIAGNOSTIC")
	if e != nil {
		return rejected("diagnostic STARTED persistence failed"), nil
	}
	finish := func(r *backtest.DiagReport, pts []backtest.DiagPoint, status string) (*backtest.DiagReport, []backtest.DiagPoint) {
		encoded, e := json.Marshal(struct {
			Report *backtest.DiagReport
			Points []backtest.DiagPoint
		}{r, pts})
		if e != nil {
			r = rejected("diagnostic result serialization failed")
			pts = nil
			encoded = nil
			status = "FAILED"
		}
		reason := ""
		if status != "TESTED" {
			reason = "diagnostic rejected or failed"
		}
		terminal, e := attempt.Finish(status, encoded, reason)
		if e != nil {
			r = rejected("diagnostic terminal persistence failed")
			pts = nil
			r.Attempt = &backtest.BasketAttempt{ID: attempt.ID(), CodeID: store.CodeID(), State: "INCOMPLETE"}
			return r, pts
		}
		r.Attempt = &backtest.BasketAttempt{ID: attempt.ID(), CodeID: store.CodeID(), State: status, TerminalHash: terminal, Recorded: true}
		return r, pts
	}
	defer func() {
		if recover() != nil {
			report, points = finish(rejected("diagnostic strategy or snapshot exception"), nil, "FAILED")
		}
	}()
	p.Signals = precomputeDeclaredBasketSignals(store, raw, ind, stocks, p)
	p.RequireMetadataCoverage = true
	parts, e := basketAttemptParts(raw, ind, stocks, p)
	if e != nil {
		return finish(rejected(e.Error()), nil, "FAILED")
	}
	h, _ := json.Marshal(horizon)
	parts["horizon"] = h
	if e = attempt.Capture(parts); e != nil {
		return finish(rejected("diagnostic input persistence failed"), nil, "FAILED")
	}
	if p.Signals.InputError != "" {
		return finish(rejected(p.Signals.InputError), nil, "REJECTED")
	}
	frozen, params, e := frozenBasketAttempt(parts)
	if e != nil {
		return finish(rejected("diagnostic input reconstruction failed"), nil, "FAILED")
	}
	if e = verifyBasketCacheDependency(store, params.Signals); e != nil {
		return finish(rejected(e.Error()), nil, "REJECTED")
	}
	d, e := parseBasketResearchDeclaration(parts["declaration"])
	if e != nil {
		return finish(rejected(e.Error()), nil, "REJECTED")
	}
	params, e = bindBasketCalendar(d, params)
	if e != nil {
		return finish(rejected(e.Error()), nil, "REJECTED")
	}
	prepared, e := prepareBasketSources(d, frozen)
	if e != nil {
		return finish(rejected(e.Error()), nil, "REJECTED")
	}
	report, points = backtest.DiagnoseFull(ind, prepared, params, horizon)
	if report.InputError != "" {
		return finish(report, points, "REJECTED")
	}
	return finish(report, points, "TESTED")
}

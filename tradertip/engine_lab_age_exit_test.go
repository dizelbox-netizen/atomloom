package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/strategyformula"
	"tradertip/internal/trades"
)

func TestLabAgeExitWhenVolumeReceiptMissing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "calendar.json")
	end, known := scheduleTestDay(18, 55), scheduleTestDay(9, 0)
	scheduleTestPublish(t, path, known, end, scheduleTestRecord("", end), scheduleTestRecord("MAGN", end))
	schedule := newRuntimeSessionSchedule(path)
	schedule.refreshAt(known)
	orig := trades.StrategyOrigin{Number: 135, RevisionID: "IDEA-" + strings.Repeat("a", 64)}
	for _, scenario := range []string{"elapsed", "short", "strict", "still_forming", "conjunction", "new_revision", "unknown_fill", "qty", "stale", "prior_book", "wrong_side", "source_bar", "halt", "opening", "live", "duplicate", "pending", "manual", "continuation", "no_lifecycle", "ordinary"} {
		t.Run(scenario, func(t *testing.T) {
			expression := "position.net_return > 0.02 or position.net_return < -0.02 or position.age_seconds >= 14400"
			if scenario == "conjunction" {
				expression = "position.age_seconds >= 14400 and position.net_return > 0.02"
			}
			if scenario == "strict" {
				expression = "position.age_seconds > 14400"
			}
			s, err := strategyformula.Compile(strategyformula.Rules{UniverseFormula: `bars(15,"MAGN")`, EntryFormula: "bars.close > bars.open", ExitFormula: expression})
			if err != nil {
				t.Fatal(err)
			}
			rule := labFormulaRule{origin: orig, formula: s, title: "M15"}
			c := &labFormulaCycle{exits: map[string]labFormulaRule{"MAGN": rule}}
			qty := 2610
			at, opened := scheduleTestDay(14, 16), scheduleTestDay(10, 15)
			mark := positionPriceObservation{Price: 18.9, At: at.Add(-time.Second), Basis: "broker_l1_bid"}
			if scenario == "short" {
				qty = -qty
				mark.Basis = "broker_l1_ask"
			}
			decisionOrigin := orig
			pos := &ledgerPos{qty: qty, entryCaptured: true, entryTime: opened, entryDecision: &trades.EntryDecision{Buy: qty > 0, StrategyOrigin: &decisionOrigin}}
			e := &Engine{br: &cycleCheckpointBroker{live: scenario == "live"}, sessionSchedule: schedule, positionSigner: newPositionReferenceSigner(),
				ledger: map[string]*ledgerPos{"MAGN": pos}, manual: scenario == "manual"}
			positions := map[string]int{"MAGN": qty}
			var acts []Action
			switch scenario {
			case "still_forming":
				pos.entryTime = opened.Add(time.Second)
			case "new_revision":
				decisionOrigin.RevisionID = "IDEA-" + strings.Repeat("b", 64)
			case "unknown_fill":
				pos.entryCaptured = false
			case "qty":
				pos.qty--
			case "stale":
				mark.At = at.Add(-time.Hour)
			case "prior_book":
				at = scheduleTestDay(14, 15)
				mark.At = at.Add(-time.Millisecond)
			case "wrong_side":
				mark.Basis = "broker_l1_ask"
			case "source_bar":
				mark.Basis = "source_bar"
			case "halt":
				e.sessionSchedule = newRuntimeSessionSchedule("")
			case "opening":
				at = scheduleTestDay(10, 5)
				mark.At = at
				pos.entryTime = at.Add(-time.Hour * 12)
			case "duplicate":
				acts = []Action{{Ticker: "MAGN", Shares: qty, Reason: "stop"}}
			case "pending":
				e.pending = []*PendingOrder{{Ticker: "MAGN", Status: statusWorking}}
			case "continuation":
				e.exitContinuations = map[string]exitContinuation{"MAGN": {}}
			case "no_lifecycle":
				e.positionReferenceBroken = true
			}
			quotes := []Quote{{Ticker: "MAGN", EntryDataIssue: "entry_source_volume_receipt_unavailable"}}
			e.applyLabFormulaQuotes(c, quotes, positions)
			if quotes[0].FormulaExit || quotes[0].labScan.ExitState != "market_unavailable" {
				t.Fatal("unexpected candle evaluation")
			}
			if scenario == "ordinary" {
				quotes[0].labScan.ExitState = "monitoring"
			}
			got := e.labAgeExits(at, c, quotes, positions, map[string]positionPriceObservation{"MAGN": mark}, acts)
			if scenario != "elapsed" && scenario != "short" {
				if len(got) != len(acts) || len(got) > 0 && got[0].Reason != "stop" {
					t.Fatalf("unexpected reduction %+v", got)
				}
				return
			}
			if len(got) != 1 || !automaticRiskReduction(got[0], qty) || !urgentMarketExit(got[0]) || got[0].Shares != 2610 ||
				got[0].IsBuy != (qty < 0) || e.checkPositionAction(got[0]) != nil || quotes[0].labScan.ExitState != "matched" {
				t.Fatalf("invalid reduction %+v", got)
			}
			e.positionChangedLocked("MAGN", qty, 0)
			if e.checkPositionAction(got[0]) == nil {
				t.Fatal("exit was reusable after closing the position")
			}
		})
	}
}

type ageExitSandboxBroker struct{ urgentExitBroker }

func (*ageExitSandboxBroker) Live() bool { return false }

func TestLabAgeExitUsesAutomaticReductionOnce(t *testing.T) {
	b := &ageExitSandboxBroker{}
	b.positions = []broker.Position{{Ticker: "MAGN", Qty: 2610, AvgPrice: 19.09}}
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), b, nil)
	p := filepath.Join(t.TempDir(), "calendar.json")
	end, known := scheduleTestDay(18, 55), scheduleTestDay(9, 0)
	scheduleTestPublish(t, p, known, end, scheduleTestRecord("", end), scheduleTestRecord("MAGN", end))
	e.sessionSchedule = newRuntimeSessionSchedule(p)
	e.sessionSchedule.refreshAt(known)
	s, err := strategyformula.Compile(strategyformula.Rules{UniverseFormula: `bars(15,"MAGN")`, EntryFormula: "bars.close > bars.open", ExitFormula: "position.net_return > 0.02 or position.net_return < -0.02 or position.age_seconds >= 14400"})
	if err != nil {
		t.Fatal(err)
	}
	origin := trades.StrategyOrigin{Number: 135, RevisionID: "IDEA-" + strings.Repeat("a", 64)}
	cycle := &labFormulaCycle{exits: map[string]labFormulaRule{"MAGN": {origin: origin, formula: s}}}
	at := scheduleTestDay(10, 16)
	e.ledger["MAGN"] = &ledgerPos{qty: 2610, opened: 2610, avg: 19.09, entryTime: scheduleTestDay(21, 16).AddDate(0, 0, -1), entryCaptured: true,
		entryDecision: &trades.EntryDecision{Buy: true, StrategyOrigin: &origin}}
	positions := map[string]int{"MAGN": 2610}
	marks := map[string]positionPriceObservation{"MAGN": {Basis: "broker_l1_bid", Price: 19.01, At: at.Add(-time.Second)}}
	quotes := []Quote{{Ticker: "MAGN", EntryDataIssue: "entry_source_volume_receipt_unavailable"}}
	e.applyLabFormulaQuotes(cycle, quotes, positions)
	actions := e.labAgeExits(at, cycle, quotes, positions, marks, nil)
	if len(actions) != 1 {
		t.Fatalf("actions: %+v", actions)
	}
	if err := e.placeAutomatic(context.Background(), actions[0]); err != nil {
		t.Fatal(err)
	}
	e.applyLabFormulaQuotes(cycle, quotes, positions)
	if got := e.labAgeExits(at, cycle, quotes, positions, marks, nil); len(got) != 0 {
		t.Fatal("duplicate age exit")
	}
	if len(b.submitted) != 1 || b.submitted[0].Shares != 2610 || b.submitted[0].IsBuy || b.submitted[0].Price != 0 {
		t.Fatalf("wrong mock orders: %+v", b.submitted)
	}
}

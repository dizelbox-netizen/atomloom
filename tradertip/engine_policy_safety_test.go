package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/trades"
	"tradertip/internal/tune"
)

func TestPolicySafetyFinalBoundaryRejectsKnownFailure(t *testing.T) {
	for _, mode := range []string{tune.ModeOff, tune.ModeObserve, tune.ModeApply} {
		t.Run(mode, func(t *testing.T) {
			b := &fakeBroker{}
			e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), b, nil)
			p, err := tune.NewLiveProvider(t.TempDir(), mode, false)
			if err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			e.SetParamProvider(p)
			a := Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}
			if err := e.checkSubmissionRisk(a, nil, time.Now()); err != nil {
				t.Fatalf("invalid positive control: %v", err)
			}
			// The numeric legacy report cannot establish financial provenance.
			p.Report(time.Now(), 1000, 2)
			if err := e.place(context.Background(), a, nil); err == nil || b.buys != 0 || b.sells != 0 {
				t.Fatalf("held entry reached broker: %v", err)
			}
			if e.accountingIssues["*"] == "" {
				t.Fatal("final execution gate did not latch the safety failure")
			}
		})
	}
}

func TestPolicySafetyDetachingProviderCannotClearHold(t *testing.T) {
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), &fakeBroker{}, nil)
	p, err := tune.NewLiveProvider(t.TempDir(), tune.ModeOff, false)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	e.SetParamProvider(p)
	p.Report(time.Now(), 100, 1)
	e.SetParamProvider(nil)
	if err := e.checkSubmissionRisk(Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, nil, time.Now()); err == nil || !strings.Contains(err.Error(), "policy safety") {
		t.Fatalf("detachment cleared safety hold: %v", err)
	}
}

func TestPolicySafetyHoldSurvivesRestartAndDayRollover(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	a := Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}
	if err := e.checkSubmissionRisk(a, nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	e.saveState()
	e.HoldNewEntries("test policy initialization failure")
	r := recoveryEngine(t, path, &fakeBroker{}, nil)
	r.RestoreState()
	if err := r.checkSubmissionRisk(a, nil, time.Now().AddDate(0, 0, 1)); err == nil || !strings.Contains(err.Error(), "policy initialization failure") {
		t.Fatalf("restart/day change cleared hold: %v", err)
	}
}

func TestPolicySafetyAllowsPositionReduction(t *testing.T) {
	for _, held := range []int{10, -10} {
		t.Run(fmt.Sprint(held), func(t *testing.T) {
			e := recoveryEngine(t, "", &fakeBroker{}, nil)
			e.ledger["A"] = &ledgerPos{qty: held}
			e.HoldNewEntries("unreconciled policy")
			a := Action{Ticker: "A", Shares: 5, Price: 100, IsBuy: held < 0, Cover: held < 0}
			if err := e.checkAccountingOrder(a); err != nil {
				t.Fatalf("safety hold blocked reduction: %v", err)
			}
			if err := e.checkSubmissionRisk(a, nil, time.Now()); err != nil {
				t.Fatalf("final gate blocked reduction: %v", err)
			}
		})
	}
}

type policyReporterSpy struct {
	fakeTuneProvider
	fail bool
}

func (p *policyReporterSpy) ReportTrade(trades.Trade, time.Time) error {
	if p.fail {
		return fmt.Errorf("test rejected financial checkpoint")
	}
	return nil
}

func TestPolicySafetyRejectedReporterCannotFeedBandit(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprint(fail), func(t *testing.T) {
			p := &policyReporterSpy{fail: fail}
			e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), &fakeBroker{}, nil)
			e.SetParamProvider(p)
			e.fillMu.Lock()
			entryAt := time.Now().Add(-time.Hour)
			e.fixtureNativeFill("A", true, 10, 100, 1, "entry", "", nil, entryAt, true, e.fixtureEntryDecision("A", true, 100, "", nil, entryAt))
			e.fillMu.Unlock()
			e.fillMu.Lock()
			e.fixtureNativeFill("A", false, 10, 110, 1, "exit", "", nil, time.Now(), true, nil)
			e.fillMu.Unlock()
			if fail {
				if len(p.observes) != 0 || e.accountingIssues["*"] == "" {
					t.Fatal("rejected report still trained or failed to hold entries")
				}
			} else if len(p.observes) != 1 || p.observes[0].Ticker != "A" {
				t.Fatal("accepted outcome lost ticker attribution")
			}
		})
	}
}

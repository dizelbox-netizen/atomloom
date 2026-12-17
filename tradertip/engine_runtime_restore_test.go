package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/proactive"
	"tradertip/internal/risk"
)

func TestDashboardRiskRecoveryUsesEffectiveLimitsBeforeCheckpoint(t *testing.T) {
	for _, tc := range []struct {
		name                        string
		launch, saved, pnl          float64
		priorHalt, pinned, wantHalt bool
	}{
		{"15 December Sandbox", .001, .05, -.0010082072663090658, false, false, false},
		{"saved limit crossed", .05, .001, -.0011, false, false, true},
		{"exact threshold", .001, .05, -.05, false, false, true},
		{"latched before recovery", .001, .05, -.0001, true, false, true},
		{"profile binding pending", .001, .05, -.002, false, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "engine.json")
			e := recoveryEngine(t, path, &labSandboxPolicyBroker{}, nil)
			e.rk.SetRuntimeLimits(.008, .05, .05, tc.launch, time.Now())
			settings := e.currentRuntimeSettings()
			settings.MaxDailyLoss = tc.saved
			raw, err := json.Marshal(settings)
			if err != nil {
				t.Fatal(err)
			}
			if err := writeJSONAtomic(e.runtimeSettingsPath(), runtimeSettingsFile{Version: runtimeSettingsVersion, Settings: raw}); err != nil {
				t.Fatal(err)
			}
			st := risk.State{Day: behaviorMidnight(time.Now()), DayStart: 999525.651793, DayPnL: tc.pnl, Halted: tc.priorHalt, DrawdownVersion: 1, PeakEquity: 1000011.9806}
			if tc.priorHalt {
				st.HaltReason = "existing restriction"
			}
			e.cfg.Proactive = proactive.NewIsolated(proactive.Cfg{Enabled: true})
			budget := proactive.BudgetState{Version: 1, Date: st.Day.In(risk.MSK).Format(time.DateOnly), Entries: 1, PnL: -1236.779025}
			if err := SaveEngineState(path, engineStateJSON{RiskState: &st, ProactiveBudget: &budget}); err != nil {
				t.Fatal(err)
			}
			if early := e.restoreDashboardState(tc.pinned); early == tc.pinned {
				t.Fatalf("early load = %v", early)
			}
			want := tc.saved
			if tc.pinned {
				want = tc.launch
			}
			got := e.rk.State()
			financial, reason := e.cfg.Proactive.BudgetStatus()
			if financial != budget || (reason != "") != (want == .001) {
				t.Fatalf("budget after restart %+v, reason %q", financial, reason)
			}
			if e.RiskConfig().MaxDailyLoss != want || got.Halted != tc.wantHalt || got.DayPnL != st.DayPnL || got.DayStart != st.DayStart || tc.priorHalt && got.HaltReason != st.HaltReason {
				t.Fatalf("limit %g, state %+v", e.RiskConfig().MaxDailyLoss, got)
			}
		})
	}
}

func TestDashboardRiskRecoveryInvalidSettingsHoldEntries(t *testing.T) {
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), &labSandboxPolicyBroker{}, nil)
	if err := os.WriteFile(e.runtimeSettingsPath(), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if !e.restoreDashboardState(false) || e.runtimeSettings.Load() != nil || e.accountingIssues["*"] == "" {
		t.Fatal("unreadable Sandbox limits must block entries")
	}
}
